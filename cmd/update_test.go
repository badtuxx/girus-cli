package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestRecreateClusterSteps(t *testing.T) {
	create := []string{"create", "cluster"}
	remove := []string{"delete", "cluster", "--force"}

	if got := recreateClusterSteps(true); !reflect.DeepEqual(got, [][]string{remove, create}) {
		t.Errorf("com cluster existente: %v", got)
	}
	if got := recreateClusterSteps(false); !reflect.DeepEqual(got, [][]string{create}) {
		t.Errorf("sem cluster: %v", got)
	}

	// Cada passo precisa resolver para um comando que faz algo, não para o grupo que só mostra ajuda
	for _, step := range recreateClusterSteps(true) {
		found, rest, err := rootCmd.Find(step)
		if err != nil {
			t.Fatalf("%v: %v", step, err)
		}
		if found.Name() != "cluster" {
			t.Errorf("%v resolveu para %q", step, found.CommandPath())
		}
		if err := found.ParseFlags(rest); err != nil {
			t.Errorf("%v: %v", step, err)
		}
	}
}

func TestFindChecksumOnlyAcceptsTheExactBinary(t *testing.T) {
	const sum = "ea031217a1ca038c7a34311e3affe9a03e809edf099c03371fd1c109834c183d"
	list := "863ed832d1b64156bf59a104238861f3a046f04eeb58b6eecbba337c996cfd3e  girus-cli-darwin-amd64\n" +
		"f7be4b6f9bff031956682ef1158d0a06bc3e6ec0749fd387a51c4bb3853f5837  girus-cli-darwin-arm64_1.0.0_darwin_arm64.sbom.json\n" +
		sum + "  girus-cli-darwin-arm64\n"
	got, err := findChecksum(list, "girus-cli-darwin-arm64")
	if err != nil || got != sum {
		t.Fatalf("checksum errado: %v %q", err, got)
	}
	if _, err := findChecksum(list, "girus-cli-linux-amd64"); err == nil {
		t.Fatal("aceitou um binário que não está na lista")
	}
	if _, err := findChecksum("abc  girus-cli-linux-amd64\n", "girus-cli-linux-amd64"); err == nil {
		t.Fatal("aceitou um checksum malformado")
	}
}

// Sem terminal, ninguém responde à pergunta: o create cluster não pode atualizar o
// CLI e encerrar o comando por conta de uma resposta vazia
func TestUpdateFirstOnlyAsksOnATerminal(t *testing.T) {
	cases := []struct {
		name     string
		answer   string
		terminal bool
		want     bool
	}{
		{"sem terminal e sem resposta", "", false, false},
		{"sem terminal, mesmo com sim na entrada", "s\n", false, false},
		{"terminal, Enter", "\n", true, true},
		{"terminal, sim", "s\n", true, true},
		{"terminal, yes", "y\n", true, true},
		{"terminal, não", "n\n", true, false},
		{"terminal, outra coisa", "talvez\n", true, false},
	}
	for _, c := range cases {
		if got := updateFirst(strings.NewReader(c.answer), c.terminal); got != c.want {
			t.Errorf("%s: veio %v, esperado %v", c.name, got, c.want)
		}
	}
}

// A troca do binário não depende de a pasta temporária estar no mesmo disco, e não
// deixa sobra ao lado do girus
func TestReplaceBinary(t *testing.T) {
	current := filepath.Join(t.TempDir(), "girus")
	fresh := filepath.Join(t.TempDir(), "baixado")
	if err := os.WriteFile(current, []byte("versão antiga"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fresh, []byte("versão nova"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := replaceBinary(fresh, current); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(current)
	if err != nil || string(got) != "versão nova" {
		t.Fatalf("o binário não foi trocado: %q, %v", got, err)
	}
	if _, err := os.Stat(current + ".new"); !os.IsNotExist(err) {
		t.Fatal("ficou um arquivo .new ao lado do girus")
	}
	if runtime.GOOS == "windows" {
		old, err := os.ReadFile(current + ".old")
		if err != nil || string(old) != "versão antiga" {
			t.Fatalf("no Windows o binário anterior deveria ficar como .old: %q, %v", old, err)
		}
		return
	}
	info, err := os.Stat(current)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("o binário novo não ficou executável: %v, %v", info.Mode(), err)
	}
}

// Se o binário novo não pode ser lido, o atual continua onde estava
func TestReplaceBinaryKeepsTheCurrentOneOnFailure(t *testing.T) {
	current := filepath.Join(t.TempDir(), "girus")
	if err := os.WriteFile(current, []byte("versão antiga"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceBinary(filepath.Join(t.TempDir(), "nao-existe"), current); err == nil {
		t.Fatal("trocou por um binário que não existe")
	}
	got, err := os.ReadFile(current)
	if err != nil || string(got) != "versão antiga" {
		t.Fatalf("o binário atual foi perdido: %q, %v", got, err)
	}
	if _, err := os.Stat(current + ".new"); !os.IsNotExist(err) {
		t.Fatal("ficou um arquivo .new ao lado do girus")
	}
}

// A última versão vem do redirecionamento de /releases/latest, que não tem a cota da
// API. Se ele não informar, vale a API; se nenhum dos dois informar, é erro, e não
// "você já está na última versão".
func TestLatestVersionSurvivesTheAPIQuota(t *testing.T) {
	site, api := githubSite, githubAPI
	t.Cleanup(func() { githubSite, githubAPI = site, api })

	redirect := "/badtuxx/girus-cli/releases/tag/v1.2.3"
	apiBody, apiCode := `{"message":"API rate limit exceeded"}`, http.StatusForbidden
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/badtuxx/girus-cli/releases/latest":
			if redirect == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			http.Redirect(w, r, redirect, http.StatusFound)
		case "/api/badtuxx/girus-cli/releases/latest":
			w.WriteHeader(apiCode)
			_, _ = w.Write([]byte(apiBody))
		default:
			t.Errorf("pedido inesperado: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	githubSite, githubAPI = server.URL, server.URL+"/api"

	if got, err := GetLatestGitHubVersion(cliRepo); err != nil || got != "1.2.3" {
		t.Fatalf("com a API recusando, esperado 1.2.3 pelo redirecionamento; veio %q, %v", got, err)
	}

	redirect, apiBody, apiCode = "", `{"tag_name":"v2.0.0"}`, http.StatusOK
	if got, err := GetLatestGitHubVersion(cliRepo); err != nil || got != "2.0.0" {
		t.Fatalf("sem redirecionamento, esperado 2.0.0 pela API; veio %q, %v", got, err)
	}

	apiBody, apiCode = `{"message":"API rate limit exceeded"}`, http.StatusForbidden
	if got, err := GetLatestGitHubVersion(cliRepo); err == nil {
		t.Fatalf("sem resposta de nenhum dos dois deveria ser erro; veio %q", got)
	}

	// Um destino que não é uma tag de versão não vira versão
	redirect = "/login?return_to=/badtuxx/girus-cli/releases/tag/v9.9.9%0Aruim"
	if got, err := GetLatestGitHubVersion(cliRepo); err == nil {
		t.Fatalf("destino estranho virou versão: %q", got)
	}
}

// Recriar apaga os labs: quem recusa precisa saber que stop e start bastam
func TestNextStepWithoutRecreating(t *testing.T) {
	kept := nextStepWithoutRecreating(true)
	for _, command := range []string{"girus stop", "girus start"} {
		if !strings.Contains(kept, command) || !strings.Contains(keepClusterHint(), command) {
			t.Errorf("falta %q na orientação: %q", command, kept)
		}
	}
	missing := nextStepWithoutRecreating(false)
	if !strings.Contains(missing, "girus create cluster") || strings.Contains(missing, "girus stop") {
		t.Errorf("sem cluster, a orientação deveria ser criar um: %q", missing)
	}
}
