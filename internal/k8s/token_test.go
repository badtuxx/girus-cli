package k8s

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// fakeKubectl põe no PATH um kubectl de mentira, que guarda o Secret em um arquivo.
// Cada chamada fica registrada com os argumentos, um por linha em calls.
func fakeKubectl(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("o kubectl simulado é um script de shell")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
state="` + dir + `"
echo "$*" >> "$state/calls"
case "$*" in
*"get secret"*)
	[ -f "$state/fail-get" ] && { echo "Unable to connect to the server" >&2; exit 1; }
	[ -f "$state/secret" ] && cat "$state/secret"
	exit 0 ;;
*"apply -f -"*)
	cat > "$state/namespace.json" ;;
*"create -f -"*)
	cat > "$state/received.json"
	if [ -f "$state/fail-create" ]; then
		echo "error: unable to decode: $(cat "$state/received.json")" >&2
		exit 1
	fi
	if [ -f "$state/secret" ] || [ -f "$state/race" ]; then
		[ -f "$state/race" ] && cp "$state/race" "$state/secret"
		echo 'Error from server (AlreadyExists): secrets "girus-api-token" already exists' >&2
		exit 1
	fi
	sed -n 's/.*"token":"\([^"]*\)".*/\1/p' "$state/received.json" | tr -d '\n' | base64 | tr -d '\n' > "$state/secret" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ForgetAPIToken()
	t.Cleanup(ForgetAPIToken)
	return dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return string(data)
}

func calls(t *testing.T, dir string) []string {
	t.Helper()
	return strings.Split(strings.TrimSpace(read(t, dir, "calls")), "\n")
}

var tokenFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func TestNewAPIToken(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		token, err := NewAPIToken()
		if err != nil || !tokenFormat.MatchString(token) || seen[token] {
			t.Fatalf("token inesperado: %q, erro %v", token, err)
		}
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != 32 {
			t.Fatalf("o token devia ter 32 bytes: %d, erro %v", len(raw), err)
		}
		seen[token] = true
	}
}

func TestEnsureAPITokenCreatesSecret(t *testing.T) {
	dir := fakeKubectl(t)
	if err := EnsureAPIToken(); err != nil {
		t.Fatal(err)
	}

	var secret struct {
		Kind     string `json:"kind"`
		Metadata struct {
			Name, Namespace string
			Annotations     map[string]string
		} `json:"metadata"`
		StringData map[string]string `json:"stringData"`
	}
	if err := json.Unmarshal([]byte(read(t, dir, "received.json")), &secret); err != nil {
		t.Fatalf("o manifesto do Secret não é JSON: %v", err)
	}
	token := secret.StringData["token"]
	if secret.Kind != "Secret" || secret.Metadata.Name != "girus-api-token" || secret.Metadata.Namespace != "girus" || !tokenFormat.MatchString(token) {
		t.Fatalf("Secret inesperado: %+v", secret)
	}
	if !strings.Contains(read(t, dir, "namespace.json"), `"kind":"Namespace"`) || !strings.Contains(read(t, dir, "namespace.json"), `"name":"girus"`) {
		t.Errorf("o namespace devia ser criado antes do Secret: %q", read(t, dir, "namespace.json"))
	}

	// O token nunca vai na linha de comando, e todo comando roda no cluster do Girus
	log := calls(t, dir)
	for _, call := range log {
		if strings.Contains(call, token) || strings.Contains(call, base64.StdEncoding.EncodeToString([]byte(token))) {
			t.Errorf("o token foi para a linha de comando: %s", call)
		}
		if !strings.HasPrefix(call, "--context kind-girus ") {
			t.Errorf("comando fora do cluster do Girus: %s", call)
		}
	}
	// create, e não apply: o apply guardaria o token em uma anotação do Secret
	if len(log) != 3 || !strings.Contains(log[0], "get secret girus-api-token -n girus") || !strings.HasSuffix(log[1], "apply -f -") || !strings.HasSuffix(log[2], "create -f -") {
		t.Errorf("sequência de comandos inesperada: %q", log)
	}

	// Quem criou já sabe o token: não volta ao kubectl para ler
	if got := APIToken(); got != token {
		t.Errorf("APIToken devolveu outro valor")
	}
	if len(calls(t, dir)) != 3 {
		t.Errorf("o token devia estar em memória: %q", calls(t, dir))
	}
}

func TestEnsureAPITokenKeepsExistingSecret(t *testing.T) {
	dir := fakeKubectl(t)
	existing := "token-que-ja-estava-no-cluster"
	if err := os.WriteFile(filepath.Join(dir, "secret"), []byte(base64.StdEncoding.EncodeToString([]byte(existing))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureAPIToken(); err != nil {
		t.Fatal(err)
	}
	if got := APIToken(); got != existing {
		t.Errorf("o Secret que já existia devia valer")
	}
	if log := calls(t, dir); len(log) != 1 {
		t.Errorf("com o Secret no cluster, nada devia ser criado: %q", log)
	}
}

// Dois girus create cluster ao mesmo tempo: quem perde a corrida usa o token do outro
func TestEnsureAPITokenLosesRace(t *testing.T) {
	dir := fakeKubectl(t)
	other := "token-do-outro-processo"
	if err := os.WriteFile(filepath.Join(dir, "race"), []byte(base64.StdEncoding.EncodeToString([]byte(other))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureAPIToken(); err != nil {
		t.Fatal(err)
	}
	if got := APIToken(); got != other {
		t.Errorf("devia valer o token que ficou no cluster")
	}
}

// A mensagem de erro vai para a tela: mesmo que o kubectl repita o manifesto, o token não aparece
func TestEnsureAPITokenErrorHidesToken(t *testing.T) {
	dir := fakeKubectl(t)
	if err := os.WriteFile(filepath.Join(dir, "fail-create"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := EnsureAPIToken()
	if err == nil {
		t.Fatal("a falha do kubectl devia virar erro")
	}
	var secret struct {
		StringData map[string]string `json:"stringData"`
	}
	_ = json.Unmarshal([]byte(read(t, dir, "received.json")), &secret)
	token := secret.StringData["token"]
	if token == "" || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "***") {
		t.Errorf("o erro devia esconder o token: %v", strings.ReplaceAll(err.Error(), token, "<TOKEN>"))
	}
	if APIToken() != "" {
		t.Error("um token que não foi gravado não pode ficar em memória")
	}
}

func TestAPITokenReadsAndCaches(t *testing.T) {
	dir := fakeKubectl(t)
	// Cluster antigo, sem o Secret: token vazio, e a resposta vale por alguns segundos
	if got := APIToken(); got != "" {
		t.Fatalf("sem Secret o token devia ser vazio: %q", got)
	}
	APIToken()
	if log := calls(t, dir); len(log) != 1 {
		t.Errorf("a falta de token devia ficar em memória: %q", log)
	}
	if log := calls(t, dir); !strings.Contains(log[0], "--ignore-not-found") || !strings.Contains(log[0], "jsonpath={.data.token}") {
		t.Errorf("leitura inesperada: %q", log)
	}

	token := "tK3n_do-cluster"
	if err := os.WriteFile(filepath.Join(dir, "secret"), []byte(base64.StdEncoding.EncodeToString([]byte(token+"\n"))), 0o600); err != nil {
		t.Fatal(err)
	}
	ForgetAPIToken()
	if got := APIToken(); got != token {
		t.Fatalf("token lido: %q", got)
	}
	for range 5 {
		APIToken()
	}
	if log := calls(t, dir); len(log) != 2 {
		t.Errorf("o token devia ser lido uma vez por execução: %d chamadas", len(log))
	}

	// O kubectl falhando ou o Secret corrompido não derrubam o CLI: token vazio
	ForgetAPIToken()
	if err := os.WriteFile(filepath.Join(dir, "fail-get"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := APIToken(); got != "" {
		t.Errorf("com o kubectl falhando o token devia ser vazio: %q", got)
	}
	os.Remove(filepath.Join(dir, "fail-get"))
	ForgetAPIToken()
	if err := os.WriteFile(filepath.Join(dir, "secret"), []byte("!!! não é base64 !!!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := APIToken(); got != "" {
		t.Errorf("Secret corrompido devia dar token vazio: %q", got)
	}
}

func TestAPITokenWithoutKubectl(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ForgetAPIToken()
	t.Cleanup(ForgetAPIToken)
	if got := APIToken(); got != "" {
		t.Errorf("sem kubectl o token devia ser vazio: %q", got)
	}
}

// O Deployment criado por girus start leva a mesma variável do manifesto
func TestTokenEnvVar(t *testing.T) {
	env := TokenEnvVar()
	ref := env.ValueFrom.SecretKeyRef
	if env.Name != "GIRUS_API_TOKEN" || env.Value != "" || ref.Name != "girus-api-token" || ref.Key != "token" || ref.Optional == nil || !*ref.Optional {
		t.Errorf("variável inesperada: %+v", env)
	}
}
