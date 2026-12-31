package live

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/gorilla/websocket"
)

// Nenhum teste deste pacote chama o kubectl: o token vem de onde o teste disser
func TestMain(m *testing.M) {
	// Os textos e os caminhos conferidos aqui são os do português, qualquer que seja
	// o idioma de quem roda os testes
	common.SetLanguage("pt")
	clusterToken = func() string { return "" }
	forgetClusterToken = func() {}
	os.Exit(m.Run())
}

const testToken = "tK3n-de_teste-0123456789abcdefghijklmnopqrs"

// secret faz o CLI ter um token, como se o Secret existisse no cluster. Devolve
// quantas vezes o token guardado foi descartado.
func secret(t *testing.T, tokens ...string) *atomic.Int32 {
	t.Helper()
	var forgotten atomic.Int32
	oldToken, oldForget := clusterToken, forgetClusterToken
	clusterToken = func() string { return tokens[min(int(forgotten.Load()), len(tokens)-1)] }
	forgetClusterToken = func() { forgotten.Add(1) }
	t.Cleanup(func() { clusterToken, forgetClusterToken = oldToken, oldForget })
	return &forgotten
}

// girus é um backend de mentira que confere a prova do token como o de verdade:
// entrega desafios, que valem uma vez, e confere a assinatura de cada chamada com
// uma conta à parte da do CLI.
type girus struct {
	token string
	old   bool // anterior ao token: não tem desafio para dar
	serve func(w http.ResponseWriter, r *http.Request, body []byte, state string)

	mu     sync.Mutex
	nonces map[string]bool
	lose   int      // quantos dos próximos desafios o backend esquece logo depois de entregar
	calls  []string // "MÉTODO caminho estado", sem os pedidos de desafio
	asked  int      // pedidos de desafio
	wire   []string // cada requisição como chegou
}

const (
	signed   = "assinada"
	unsigned = "sem assinatura"
	wrong    = "assinatura errada"
)

func randomText(t *testing.T, size int) string {
	t.Helper()
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func fakeGirus(t *testing.T, token string, serve func(w http.ResponseWriter, r *http.Request, body []byte, state string)) *girus {
	t.Helper()
	g := &girus{token: token, serve: serve, nonces: map[string]bool{}}
	backend(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		dump, _ := httputil.DumpRequest(r, false)
		g.mu.Lock()
		g.wire = append(g.wire, string(dump)+string(body))
		g.mu.Unlock()
		if r.URL.Path == challengePath {
			g.mu.Lock()
			g.asked++
			g.mu.Unlock()
			if g.old || r.Method != http.MethodGet || r.Header.Get(AuthHeader) != "" {
				http.NotFound(w, r)
				return
			}
			nonce := randomText(t, 24)
			g.mu.Lock()
			if g.lose > 0 {
				g.lose--
			} else {
				g.nonces[nonce] = true
			}
			g.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce})
			return
		}
		state := g.check(r, body)
		g.mu.Lock()
		g.calls = append(g.calls, r.Method+" "+r.URL.RequestURI()+" "+state)
		g.mu.Unlock()
		g.serve(w, r, body, state)
	})
	return g
}

// check confere a assinatura e gasta o desafio, valha ou não
func (g *girus) check(r *http.Request, body []byte) string {
	header := r.Header.Get(AuthHeader)
	if header == "" {
		return unsigned
	}
	parts := strings.Split(header, ".")
	if len(parts) != 3 || parts[0] != "v2" {
		return wrong
	}
	g.mu.Lock()
	known := g.nonces[parts[1]]
	delete(g.nonces, parts[1])
	g.mu.Unlock()
	sum := sha256.Sum256(body)
	mac := hmac.New(sha256.New, []byte(g.token))
	mac.Write([]byte("v2\n" + parts[1] + "\n" + r.Method + "\n" + r.URL.RequestURI() + "\n" + hex.EncodeToString(sum[:])))
	if known && hmac.Equal([]byte(parts[2]), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		return signed
	}
	return wrong
}

func (g *girus) list() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.calls...)
}

func (g *girus) challenges() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.asked
}

// leaks diz se o token aparece em alguma requisição, puro ou codificado
func (g *girus) leaks(token string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, dump := range g.wire {
		for _, form := range []string{token, base64.StdEncoding.EncodeToString([]byte(token)), base64.RawURLEncoding.EncodeToString([]byte(token)), hex.EncodeToString([]byte(token))} {
			if strings.Contains(dump, form) {
				return strings.ReplaceAll(dump, token, "<TOKEN>")
			}
		}
	}
	return ""
}

const refusal = `{"error":"Este Girus só abre para quem tem o cluster. Rode girus open no terminal.","auth":"required"}`

// strict responde como o backend de verdade: sem a prova, 401
func strict(reply string) func(w http.ResponseWriter, r *http.Request, body []byte, state string) {
	return func(w http.ResponseWriter, r *http.Request, _ []byte, state string) {
		if state != signed && r.URL.Path != healthPath {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(refusal))
			return
		}
		_, _ = w.Write([]byte(reply))
	}
}

// O formato da assinatura é um contrato com o backend. Estes valores foram calculados
// fora do Go, com openssl, e o teste do backend confere os mesmos:
//
//	printf 'v2\nZGVzYWZpby1kZS10ZXN0ZS0wMTIzNDU2\nPOST\n/api/v1/labs?origem=teste\n<sha256 do corpo>' | openssl dgst -sha256 -hmac 'chave-de-teste'
//
// O corpo é {"templateId":"linux-x"} seguido de uma quebra de linha, como o CLI manda.
func TestSignatureFormat(t *testing.T) {
	const nonce = "ZGVzYWZpby1kZS10ZXN0ZS0wMTIzNDU2"
	got := sign("chave-de-teste", nonce, "POST", "/api/v1/labs?origem=teste", []byte("{\"templateId\":\"linux-x\"}\n"))
	if want := "v2." + nonce + ".3721c53d1912d33dc65bbf1994e47c428422b0f072c1c469cc6d09d4e981bf87"; got != want {
		t.Errorf("assinatura com corpo: %s", got)
	}
	// O handshake do WebSocket é assinado com o hash do corpo vazio
	got = sign("chave-de-teste", nonce, "GET", "/ws/cluster", nil)
	if want := "v2." + nonce + ".4798d235bd320ff24129d394c3582ff14dafd4e850f78a93eb34705604f7cb73"; got != want {
		t.Errorf("assinatura do handshake: %s", got)
	}
}

// O formato do código cifrado é um contrato com o backend. O valor foi calculado fora
// do Go, com o módulo crypto do Node (aes-256-gcm, chave = HMAC-SHA256(token, "girus
// session code v1"), iv 000102030405060708090a0b, o desafio como dado associado), e o
// teste do backend confere o mesmo.
func TestSealedCodeFormat(t *testing.T) {
	const nonce = "ZGVzYWZpby1kZS10ZXN0ZS0wMTIzNDU2"
	const code = "c0d1go-de_uso-unico-0123456789abcdefghijklm"
	const sealed = "AAECAwQFBgcICQoLhyLDHpLnmX9Iw6f_SlhSJsnd-HcMqasZBopy70jgH-AU-n7B6HZLq3tOJyilNQTMxGxHdr_kAGXHG80"
	if got, err := unseal("chave-de-teste", nonce, sealed); err != nil || got != code {
		t.Fatalf("o código cifrado pelo backend não abriu: %q %v", got, err)
	}
	// Sem o token, com outro desafio ou com um byte trocado, não abre
	if _, err := unseal("chave-de-testf", nonce, sealed); err == nil {
		t.Error("abriu com outro token")
	}
	for _, other := range []string{"", "ZGVzYWZpby1kZS10ZXN0ZS0wMTIzNDU3", nonce + "x", strings.ToLower(nonce)} {
		if _, err := unseal("chave-de-teste", other, sealed); err == nil {
			t.Errorf("abriu com o desafio %q", other)
		}
	}
	raw, _ := base64.RawURLEncoding.DecodeString(sealed)
	for i := range raw {
		tampered := append([]byte(nil), raw...)
		tampered[i] ^= 0x01
		if _, err := unseal("chave-de-teste", nonce, base64.RawURLEncoding.EncodeToString(tampered)); err == nil {
			t.Fatalf("abriu com o byte %d trocado", i)
		}
	}
	for name, broken := range map[string]string{"cortado": sealed[:len(sealed)-4], "só o iv": sealed[:16], "curto": "AAEC", "vazio": "", "fora do base64": "!!!", "o código em claro": code} {
		if got, err := unseal("chave-de-teste", nonce, broken); err == nil {
			t.Errorf("texto %s abriu: %q", name, got)
		}
	}
}

func TestRequestsAreSignedOnLocalhost(t *testing.T) {
	secret(t, testToken)
	g := fakeGirus(t, testToken, strict(`{"templates":[],"labs":[],"attempts":[]}`))
	ctx := context.Background()
	_, _ = Labs(ctx)
	_, _ = Progress(ctx)
	_, _ = Attempts(ctx)
	_ = ClearAttempts(ctx)
	_ = OpenLab(ctx)
	_ = CloseLab(ctx)
	_ = ShowProfile(ctx, map[string]string{"nick": "x"})
	_ = ShowProfile(ctx, nil)
	_, _ = CurrentLab(ctx)
	Supported(ctx)
	TokenAccess(ctx)
	_, _ = SessionCode(ctx, 5*time.Minute)

	seen := g.list()
	if len(seen) != 12 {
		t.Fatalf("chamadas: %q", seen)
	}
	for _, call := range seen {
		if !strings.HasSuffix(call, " "+signed) {
			t.Errorf("chamada sem assinatura válida: %s", call)
		}
	}
	// Um desafio para cada chamada assinada, nem mais nem menos
	if g.challenges() != 12 {
		t.Errorf("desafios pedidos: %d", g.challenges())
	}
	// O token é só a chave: ele nunca vai na requisição, em nenhum lugar dela
	if dump := g.leaks(testToken); dump != "" {
		t.Errorf("o token trafegou:\n%s", dump)
	}

	// A rota de saúde responde sem prova e é a primeira a ser chamada: nada é assinado
	// para ela, e nem desafio é pedido
	if !Healthy(ctx) {
		t.Error("a rota de saúde devia responder")
	}
	if last := g.list()[12]; last != "GET /api/v1/health "+unsigned || g.challenges() != 12 {
		t.Errorf("a rota de saúde não devia ser assinada: %q, %d desafios", last, g.challenges())
	}
	// Mesmo que algo na porta peça a prova para a rota de saúde, ela não é assinada
	g.serve = func(w http.ResponseWriter, _ *http.Request, _ []byte, _ string) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(refusal))
	}
	if Healthy(ctx) || len(g.list()) != 14 || g.challenges() != 12 {
		t.Errorf("a rota de saúde foi tentada de novo com assinatura: %q, %d desafios", g.list()[13:], g.challenges())
	}
}

// Cada assinatura vale para uma requisição: o desafio, o método, o caminho, a query e
// o corpo entram nela. A hora, não: nada depende de relógio.
func TestSignatureIsBoundToTheRequest(t *testing.T) {
	const nonce = "ZGVzYWZpby1kZS10ZXN0ZS0wMTIzNDU2"
	body := []byte(`{"nick":"aluno"}`)
	base := sign(testToken, nonce, "PUT", "/api/v1/profile", body)
	for name, other := range map[string]string{
		"outro método":  sign(testToken, nonce, "DELETE", "/api/v1/profile", body),
		"outro caminho": sign(testToken, nonce, "PUT", "/api/v1/attempts", body),
		"com query":     sign(testToken, nonce, "PUT", "/api/v1/profile?x=1", body),
		"outro corpo":   sign(testToken, nonce, "PUT", "/api/v1/profile", []byte(`{"nick":"outro"}`)),
		"sem corpo":     sign(testToken, nonce, "PUT", "/api/v1/profile", nil),
		"outro desafio": sign(testToken, nonce[:31]+"7", "PUT", "/api/v1/profile", body),
		"outro token":   sign(testToken+"x", nonce, "PUT", "/api/v1/profile", body),
	} {
		if strings.Split(other, ".")[2] == strings.Split(base, ".")[2] {
			t.Errorf("a assinatura não muda com %s", name)
		}
	}
	if strings.Contains(base, testToken) || len(strings.Split(base, ".")) != 3 || !strings.HasPrefix(base, "v2."+nonce+".") {
		t.Errorf("formato inesperado: %s", strings.ReplaceAll(base, testToken, "<TOKEN>"))
	}
	// A mesma requisição dá a mesma assinatura, a qualquer hora
	if again := sign(testToken, nonce, "PUT", "/api/v1/profile", body); again != base {
		t.Error("a assinatura mudou sem a requisição mudar")
	}

	// A query e o corpo de uma chamada de verdade entram na conta
	secret(t, testToken)
	g := fakeGirus(t, testToken, strict(`{}`))
	if _, err := call(context.Background(), http.MethodDelete, "/api/v1/labs/current?force=true", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := call(context.Background(), http.MethodPut, "/api/v1/profile", map[string]string{"nick": "aluno"}, nil); err != nil {
		t.Fatal(err)
	}
	if seen := g.list(); len(seen) != 2 || seen[0] != "DELETE /api/v1/labs/current?force=true "+signed || seen[1] != "PUT /api/v1/profile "+signed {
		t.Errorf("chamadas com query e com corpo: %q", seen)
	}
}

// Com GIRUS_BACKEND_URL apontando para outro lugar, nada é assinado, nenhum desafio é
// pedido e o Secret nem é lido
func TestNothingIsSignedForRemoteBackend(t *testing.T) {
	forgotten := secret(t, testToken)
	asked := 0
	clusterToken = func() string { asked++; return testToken }
	g := fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, _ []byte, _ string) {
		switch r.URL.Path {
		case "/api/v1/attempts", codePath:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(refusal))
		case "/ws/cluster":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			_, _ = w.Write([]byte(`{"templates":[]}`))
		}
	})
	// O mesmo servidor, alcançado por um nome que não é desta máquina
	local := os.Getenv("GIRUS_BACKEND_URL")
	remote := strings.Replace(local, "127.0.0.1", "girus.exemplo.test", 1)
	target := strings.TrimSuffix(strings.TrimPrefix(local, "http://"), "/")
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	oldTransport, oldDial := httpClient.Transport, websocket.DefaultDialer.NetDialContext
	httpClient.Transport, websocket.DefaultDialer.NetDialContext = &http.Transport{DialContext: dial}, dial
	t.Cleanup(func() { httpClient.Transport, websocket.DefaultDialer.NetDialContext = oldTransport, oldDial })

	for _, address := range []string{remote, "http://192.168.0.10:8080", "http://localhost.evil.example:8080", "http://127.0.0.1.evil.example"} {
		t.Setenv("GIRUS_BACKEND_URL", address)
		if Local() {
			t.Fatalf("%s não é esta máquina", address)
		}
		if signingKey() != "" {
			t.Errorf("uma assinatura seria enviada a %s", address)
		}
	}
	t.Setenv("GIRUS_BACKEND_URL", remote)
	ctx := context.Background()
	if _, err := Labs(ctx); err != nil {
		t.Fatalf("a chamada ao backend remoto devia funcionar sem assinatura: %v", err)
	}
	// Um backend remoto que pede a prova não a recebe, nem na segunda tentativa
	if _, err := Attempts(ctx); !errors.Is(err, ErrAuth) {
		t.Errorf("esperava ErrAuth, veio %v", err)
	}
	if _, err := SessionCode(ctx, 0); err == nil {
		t.Errorf("um backend remoto não devia entregar código de acesso")
	}
	(&Session{}).connect(ctx)
	seen := g.list()
	if len(seen) != 4 || !strings.Contains(seen[3], "/ws/cluster") {
		t.Fatalf("chamadas: %q", seen)
	}
	for _, call := range seen {
		if !strings.HasSuffix(call, " "+unsigned) {
			t.Errorf("uma assinatura saiu desta máquina: %s", call)
		}
	}
	if g.challenges() != 0 {
		t.Errorf("desafios pedidos a um backend remoto: %d", g.challenges())
	}
	if dump := g.leaks(testToken); dump != "" {
		t.Errorf("o token trafegou:\n%s", dump)
	}
	if asked != 0 || forgotten.Load() != 0 {
		t.Errorf("com backend remoto o Secret nem devia ser lido: %d leituras, %d descartes", asked, forgotten.Load())
	}

	for _, address := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080", ""} {
		t.Setenv("GIRUS_BACKEND_URL", address)
		if !Local() || signingKey() != testToken {
			t.Errorf("%q é esta máquina e devia receber chamadas assinadas", address)
		}
	}
}

// O cluster foi recriado com o painel aberto: o backend recusa a assinatura feita com
// o token antigo, o CLI lê o Secret de novo e tenta mais uma vez, com outro desafio
func TestStaleTokenIsReadAgainOnce(t *testing.T) {
	forgotten := secret(t, "token-antigo", testToken)
	g := fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, body []byte, state string) {
		if state != signed {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(refusal))
			return
		}
		if r.Method == http.MethodPost {
			var sent struct{ TemplateID string }
			if err := json.Unmarshal(body, &sent); err != nil || sent.TemplateID != LabID {
				t.Errorf("a segunda tentativa perdeu o corpo: %q %v", body, err)
			}
		}
		_, _ = w.Write([]byte(`{"templates":[{"name":"linux-x"}]}`))
	})
	labs, err := Labs(context.Background())
	if err != nil || len(labs) != 1 {
		t.Fatalf("depois de reler o token a chamada devia passar: %v %v", labs, err)
	}
	if seen := g.list(); len(seen) != 2 || seen[0] != "GET /api/v1/templates "+wrong || seen[1] != "GET /api/v1/templates "+signed || forgotten.Load() != 1 || g.challenges() != 2 {
		t.Errorf("esperava duas chamadas, dois desafios e uma releitura: %q, %d desafios, %d releituras", seen, g.challenges(), forgotten.Load())
	}
	if err := OpenLab(context.Background()); err != nil {
		t.Errorf("POST com o token novo: %v", err)
	}
	for _, token := range []string{"token-antigo", testToken} {
		if dump := g.leaks(token); dump != "" {
			t.Errorf("um token trafegou:\n%s", dump)
		}
	}
}

// O desafio se perdeu (o backend reiniciou entre o pedido e a chamada, ou a lista dele
// encheu): a mesma chamada passa na segunda tentativa, com outro desafio
func TestLostChallengeIsRetriedOnce(t *testing.T) {
	forgotten := secret(t, testToken)
	g := fakeGirus(t, testToken, strict(`{"templates":[{"name":"linux-x"}]}`))
	g.lose = 1
	labs, err := Labs(context.Background())
	if err != nil || len(labs) != 1 {
		t.Fatalf("a segunda tentativa devia passar: %v %v", labs, err)
	}
	if seen := g.list(); len(seen) != 2 || seen[0] != "GET /api/v1/templates "+wrong || seen[1] != "GET /api/v1/templates "+signed || g.challenges() != 2 || forgotten.Load() != 1 {
		t.Errorf("chamadas: %q, %d desafios, %d releituras", seen, g.challenges(), forgotten.Load())
	}
	// Se o desafio se perde sempre, são duas tentativas e o erro, não um laço
	g.lose = 99
	if _, err := Labs(context.Background()); !errors.Is(err, ErrAuth) {
		t.Errorf("esperava ErrAuth, veio %v", err)
	}
	if seen := g.list(); len(seen) != 4 {
		t.Errorf("tentativas com o desafio sempre perdido: %q", seen[2:])
	}
}

func TestRefusedSignatureBecomesErrAuth(t *testing.T) {
	// Com um token em mãos o CLI tenta duas vezes; sem token, uma só, e nem pede desafio
	for name, c := range map[string]struct {
		tokens            []string
		calls, challenges int
	}{
		"token errado": {[]string{"errado"}, 2, 2},
		"outro errado": {[]string{"errado", "também errado"}, 2, 2},
		"sem token":    {[]string{""}, 1, 0},
	} {
		forgotten := secret(t, c.tokens...)
		g := fakeGirus(t, testToken, strict(`{}`))
		_, err := Labs(context.Background())
		if !errors.Is(err, ErrAuth) {
			t.Errorf("%s: esperava ErrAuth, veio %v", name, err)
		}
		if strings.Contains(err.Error(), "girus open") {
			t.Errorf("%s: a mensagem do navegador não serve no terminal: %v", name, err)
		}
		if len(g.list()) != c.calls || g.challenges() != c.challenges || forgotten.Load() != 1 {
			t.Errorf("%s: %d chamadas, %d desafios, %d releituras", name, len(g.list()), g.challenges(), forgotten.Load())
		}
	}
	// Um 401 que não é o do token do cluster segue sendo o erro do backend
	secret(t, testToken)
	fakeGirus(t, testToken, func(w http.ResponseWriter, _ *http.Request, _ []byte, _ string) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"outro motivo"}`))
	})
	if _, err := Labs(context.Background()); err == nil || errors.Is(err, ErrAuth) || err.Error() != "outro motivo" {
		t.Errorf("401 sem auth=required: %v", err)
	}
}

// Backend anterior ao token: não tem desafio nem rota de sessão, e segue servindo.
// Sem desafio não há assinatura, e o CLI chama como sempre chamou.
func TestOldBackendGetsNoSignature(t *testing.T) {
	forgotten := secret(t, testToken)
	g := fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, _ []byte, _ string) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/session") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"templates":[{"name":"linux-x","title":"Linux","description":"d","duration":"30m"}]}`))
	})
	g.old = true
	ctx := context.Background()
	if access := TokenAccess(ctx); access.Known || access.Required || access.Authenticated {
		t.Errorf("backend antigo: %+v", access)
	}
	labs, err := Labs(ctx)
	if err != nil || len(labs) != 1 || labs[0].Description != "d" || labs[0].Duration != "30m" {
		t.Errorf("o backend antigo devia seguir respondendo: %+v %v", labs, err)
	}
	if code, err := SessionCode(ctx, 0); err == nil || code != "" {
		t.Errorf("backend antigo não tem código para dar: %q %v", code, err)
	}
	if !Healthy(ctx) || forgotten.Load() != 0 {
		t.Errorf("nada devia mudar com o backend antigo")
	}
	for _, call := range g.list() {
		if !strings.HasSuffix(call, " "+unsigned) {
			t.Errorf("chamada assinada sem desafio: %s", call)
		}
	}
	if dump := g.leaks(testToken); dump != "" {
		t.Errorf("o token trafegou:\n%s", dump)
	}
}

func TestTokenAccess(t *testing.T) {
	secret(t, testToken)
	body := ""
	fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, _ []byte, state string) {
		if r.URL.Path != "/api/v1/session" || r.Method != http.MethodGet || state != signed {
			t.Errorf("chamada inesperada: %s %s %s", r.Method, r.URL.Path, state)
		}
		_, _ = w.Write([]byte(body))
	})
	for response, want := range map[string]Access{
		`{"required":true,"authenticated":true}`:  {Known: true, Required: true, Authenticated: true},
		`{"required":true,"authenticated":false}`: {Known: true, Required: true},
		`{"required":false,"authenticated":true}`: {Known: true, Authenticated: true},
		`{"status":"healthy"}`:                    {},
		`<html>não é o Girus</html>`:              {},
	} {
		body = response
		if got := TokenAccess(context.Background()); got != want {
			t.Errorf("%s: %+v", response, got)
		}
	}
}

// sealFor cifra um código como o backend cifra, em uma conta à parte da do CLI
func sealFor(t *testing.T, token, nonce, code string) string {
	t.Helper()
	key := hmac.New(sha256.New, []byte(token))
	key.Write([]byte("girus session code v1"))
	block, err := aes.NewCipher(key.Sum(nil))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(gcm.Seal(iv, iv, []byte(code), []byte(nonce)))
}

// O código de uso único é pedido com uma chamada assinada e volta cifrado: só quem
// tem o token e fez a chamada o abre
func TestSessionCode(t *testing.T) {
	secret(t, testToken)
	const code = "c0d1go-de_uso-unico-0123456789abcdefghijklm"
	var bodies []string
	// reply monta a resposta a partir do desafio que a chamada gastou
	reply := func(nonce string) string {
		return `{"sealed":"` + sealFor(t, testToken, nonce, code) + `","ttlSeconds":120}`
	}
	g := fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, body []byte, state string) {
		if state != signed {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(refusal))
			return
		}
		bodies = append(bodies, strings.TrimSpace(string(body)))
		_, _ = w.Write([]byte(reply(strings.Split(r.Header.Get(AuthHeader), ".")[1])))
	})
	ctx := context.Background()
	if value, err := SessionCode(ctx, 0); err != nil || value != code {
		t.Fatalf("código: %q %v", value, err)
	}
	if value, err := SessionCode(ctx, 5*time.Minute); err != nil || value != code {
		t.Fatalf("código de cinco minutos: %q %v", value, err)
	}
	if seen := g.list(); len(seen) != 2 || seen[0] != "POST /api/v1/session/code "+signed || seen[1] != seen[0] {
		t.Errorf("chamadas: %q", seen)
	}
	if bodies[0] != "" || bodies[1] != `{"ttlSeconds":300}` {
		t.Errorf("corpos: %q", bodies)
	}
	if dump := g.leaks(testToken); dump != "" {
		t.Errorf("o token trafegou:\n%s", dump)
	}

	// Um texto que não foi cifrado para esta chamada, com este token, não vira código.
	// É o que sobra para quem só repassa a chamada ao backend.
	for name, forge := range map[string]func(nonce string) string{
		"cifrado para outra chamada": func(string) string {
			return `{"sealed":"` + sealFor(t, testToken, "ZGVzYWZpby1kZS10ZXN0ZS0wMTIzNDU2", code) + `"}`
		},
		"cifrado com outro token":   func(n string) string { return `{"sealed":"` + sealFor(t, "outro-token", n, code) + `"}` },
		"código em claro":           func(string) string { return `{"code":"` + code + `"}` },
		"em claro no campo cifrado": func(string) string { return `{"sealed":"` + code + `"}` },
		"sem nada":                  func(string) string { return `{}` },
		"vazio":                     func(string) string { return `{"sealed":""}` },
		"um byte trocado": func(n string) string {
			raw, _ := base64.RawURLEncoding.DecodeString(sealFor(t, testToken, n, code))
			raw[len(raw)-1] ^= 0x01
			return `{"sealed":"` + base64.RawURLEncoding.EncodeToString(raw) + `"}`
		},
		// Cifrado certo, mas o que está dentro não tem o formato de um código: ele vai
		// para a tela e para o endereço do navegador
		"curto": func(n string) string { return `{"sealed":"` + sealFor(t, testToken, n, "curto") + `"}` },
		"com espaço": func(n string) string {
			return `{"sealed":"` + sealFor(t, testToken, n, "com espaço no meio 0123456789abcdef") + `"}`
		},
		"com script": func(n string) string {
			return `{"sealed":"` + sealFor(t, testToken, n, "<script>alert(1)</script>0123456789") + `"}`
		},
		"com controle": func(n string) string {
			return `{"sealed":"` + sealFor(t, testToken, n, "\x1b[31mvermelho0123456789abcdef") + `"}`
		},
	} {
		reply = forge
		if value, err := SessionCode(ctx, 0); err == nil || value != "" {
			t.Errorf("resposta com %s virou código: %q", name, value)
		}
	}
}

// O WebSocket do plantão pede um desafio e leva a assinatura no handshake
func TestSessionSignsHandshake(t *testing.T) {
	forgotten := secret(t, "token-antigo", testToken)
	upgrader := websocket.Upgrader{}
	connected := make(chan string, 4)
	g := fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, _ []byte, state string) {
		if r.URL.RawQuery != "" || r.Header.Get("Sec-WebSocket-Protocol") != "" {
			t.Errorf("a prova só pode ir no cabeçalho da assinatura: %s", r.URL.RawQuery)
		}
		if state != signed {
			connected <- "recusado"
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		connected <- "aceito"
		_ = conn.WriteJSON(map[string]any{"type": "hello", "now": 1000, "state": State{Status: "ready"}})
		_, _, _ = conn.ReadMessage()
	})

	session := &Session{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go session.Run(ctx)

	for _, want := range []string{"recusado", "aceito"} {
		select {
		case got := <-connected:
			if got != want {
				t.Fatalf("esperava %s, veio %s", want, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("o handshake %s não aconteceu", want)
		}
	}
	// Recusado, o token guardado é descartado: a tentativa seguinte já assina com o novo
	if forgotten.Load() != 1 {
		t.Errorf("releituras: %d", forgotten.Load())
	}
	deadline := time.Now().Add(5 * time.Second)
	for !session.View().Connected && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if v := session.View(); !v.Connected || v.Notice != "" {
		t.Errorf("a sessão devia estar conectada e sem aviso: %+v", v)
	}
	if seen := g.list(); len(seen) != 2 || seen[0] != "GET /ws/cluster "+wrong || seen[1] != "GET /ws/cluster "+signed || g.challenges() != 2 {
		t.Errorf("handshakes: %q, %d desafios", seen, g.challenges())
	}
	for _, token := range []string{"token-antigo", testToken} {
		if dump := g.leaks(token); dump != "" {
			t.Errorf("um token trafegou no handshake:\n%s", dump)
		}
	}
}

// Um redirecionamento para outro endereço não é seguido
func TestRedirectIsNotFollowedElsewhere(t *testing.T) {
	secret(t, testToken)
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		_, _ = w.Write([]byte(`{"templates":[{"name":"de-fora"}],"nonce":"ZGVzYWZpby1kZS1mb3JhLTAxMjM0NTY3"}`))
	}))
	t.Cleanup(other.Close)
	// Nem o pedido de desafio, nem a chamada
	fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, _ []byte, _ string) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}).old = true
	backend(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	})
	labs, err := Labs(context.Background())
	if elsewhere.Load() != 0 {
		t.Errorf("o CLI seguiu o redirecionamento %d vezes", elsewhere.Load())
	}
	if err == nil || len(labs) != 0 {
		t.Errorf("a resposta de outro endereço não devia valer: %v %v", labs, err)
	}
}
