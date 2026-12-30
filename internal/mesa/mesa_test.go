package mesa

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeMesa responde como a MESA, seguindo docs/login-mesa.md
func fakeMesa(t *testing.T, polls int32) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var asked, practiced atomic.Int32
	mux := http.NewServeMux()
	var server *httptest.Server
	mux.HandleFunc("POST /girus/device/code", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Device{DeviceCode: "segredo", UserCode: "WDJB-MJHT", VerificationURI: server.URL + "/dispositivo",
			CompleteURI: server.URL + "/dispositivo?codigo=WDJB-MJHT", ExpiresIn: 60, Interval: 1})
	})
	mux.HandleFunc("POST /girus/device/token", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["device_code"] != "segredo" || asked.Add(1) <= polls {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"authorization_pending"}`))
			return
		}
		w.Write([]byte(`{"access_token":"mesa_girus_abc","token_type":"Bearer"}`))
	})
	authed := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer mesa_girus_abc" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /girus/me", authed(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"nick":"giropops","name":"Giro Pops","tier":"Pinguim-azul","xp":1234,"profile_url":"javascript:alert(1)"}`))
	}))
	mux.HandleFunc("POST /girus/practice", authed(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Labs []Practice }
		json.NewDecoder(r.Body).Decode(&body)
		if len(body.Labs) > batchSize {
			t.Errorf("lote com %d labs", len(body.Labs))
		}
		practiced.Add(int32(len(body.Labs)))
		w.Write([]byte(`{"accepted":1}`))
	}))
	mux.HandleFunc("POST /girus/device/revoke", authed(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	server = httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Setenv("GIRUS_MESA_URL", server.URL)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	return server, &practiced
}

func TestLoginWaitsForApprovalAndKeepsTokenPrivate(t *testing.T) {
	_, practiced := fakeMesa(t, 1)
	ctx := context.Background()
	base, device, err := Start(ctx, "1.1.0")
	if err != nil || device.UserCode != "WDJB-MJHT" {
		t.Fatalf("pedido: %v %+v", err, device)
	}
	token, err := Wait(ctx, base, device)
	if err != nil || token != "mesa_girus_abc" {
		t.Fatalf("token: %v %q", err, token)
	}
	session := &Session{URL: base, Token: token}
	if session.Profile, err = session.Me(ctx); err != nil || session.Profile.Nick != "giropops" {
		t.Fatalf("perfil: %v %+v", err, session.Profile)
	}
	if session.Profile.ProfileURL != "" {
		t.Fatalf("endereço perigoso aceito: %q", session.Profile.ProfileURL)
	}
	if err := session.Save(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(os.Getenv("HOME"), ".girus", "mesa.json")
	if info, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("permissão do arquivo: %v %v", err, info.Mode())
	}

	labs := make([]Practice, 120)
	for i := range labs {
		labs[i] = Practice{Name: "lab", CompletedAt: strings.Repeat("x", i+1)}
	}
	if sent, err := session.Send(ctx, labs); err != nil || sent != 120 {
		t.Fatalf("envio: %v %d", err, sent)
	}
	again, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := again.Send(ctx, labs); err != nil || sent != 0 || practiced.Load() != 120 {
		t.Fatalf("reenviou o que já tinha ido: %v %d %d", err, sent, practiced.Load())
	}
	if err := again.Revoke(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestTokenNeverGoesToAnotherAddress(t *testing.T) {
	server, _ := fakeMesa(t, 0)
	if err := (&Session{URL: server.URL, Token: "mesa_girus_abc"}).Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIRUS_MESA_URL", "https://outro.example.com")
	if _, err := Load(); err != ErrLoggedOut {
		t.Fatalf("o token seria enviado para outro endereço: %v", err)
	}
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIRUS_MESA_URL", server.URL)
	if _, err := Load(); err != ErrLoggedOut {
		t.Fatalf("conta não foi apagada: %v", err)
	}
}

func TestOnlySafeAddressesAreTrusted(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://mesa.example.com/dispositivo?codigo=WDJB-MJHT": true,
		"http://localhost:8080/x":                               true,
		"http://127.0.0.1:9/x":                                  true,
		"http://mesa.example.com":                               false,
		"https://mesa.example.com/x&calc.exe":                   false,
		"https://user:senha@mesa.example.com":                   false,
		"file:///etc/passwd":                                    false,
		"https://":                                              false,
	} {
		if trusted(raw) != want {
			t.Errorf("trusted(%q) = %v", raw, !want)
		}
	}
	t.Setenv("GIRUS_MESA_URL", "http://mesa.example.com")
	if _, err := BaseURL(); err == nil {
		t.Error("aceitou MESA sem https")
	}
}

func TestDeniedAndUnavailable(t *testing.T) {
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"access_denied"}`))
	}))
	defer denied.Close()
	if _, err := Wait(context.Background(), denied.URL, Device{DeviceCode: "x", Interval: 0, ExpiresIn: 5}); err != ErrDenied {
		t.Fatalf("esperava negado: %v", err)
	}
	off := httptest.NewServer(http.NotFoundHandler())
	defer off.Close()
	t.Setenv("GIRUS_MESA_URL", off.URL)
	if _, _, err := Start(context.Background(), "1.1.0"); err != ErrUnavailable {
		t.Fatalf("esperava indisponível: %v", err)
	}
}

func TestRedactHidesSecretsAndKeepsTheCommandReadable(t *testing.T) {
	for command, want := range map[string]string{
		"kubectl get pods -n loja":                                           "kubectl get pods -n loja",
		"docker run -e DB_PASSWORD=giropops123 nginx":                        "docker run -e DB_PASSWORD=*** nginx",
		"export AWS_SECRET_ACCESS_KEY='abc def'":                             "export AWS_SECRET_ACCESS_KEY=***",
		"aws configure set aws_access_key_id AKIAABCDEFGHIJKLMNOP":           "aws configure set aws_access_key_id ***",
		"curl -H 'Authorization: Bearer abc.def.ghi' https://api.exemplo.io": "curl -H 'Authorization: Bearer ***' https://api.exemplo.io",
		"git clone https://fulano:s3nh4@github.com/x/y.git":                  "git clone https://***@github.com/x/y.git",
		"mysql -uroot -pSuperSecreta loja":                                   "mysql -uroot -p*** loja",
		"docker login --password minhasenha -u fulano":                       "docker login --password *** -u fulano",
		"docker run -d -p 8080:80 --name site nginx":                         "docker run -d -p 8080:80 --name site nginx",
		"mkdir -p ~/loja/config":                                             "mkdir -p ~/loja/config",
		"aws secretsmanager list-secrets":                                    "aws secretsmanager list-secrets",
		"git config user.email fulano@exemplo.com":                           "git config user.email ***@***",
		"kubectl create secret generic db --from-literal=senha=abc123":       "kubectl create secret generic db --from-literal=senha=***",
		"echo c2VuaGEtbXVpdG8tc2VjcmV0YS1kZS12ZXJkYWRlLTEyMzQ1Ng== | base64": "echo *** | base64",
	} {
		if got := Redact(command); got != want {
			t.Errorf("Redact(%q)\n   = %q\nquero %q", command, got, want)
		}
	}
}

func TestInsightsRespectConsent(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		w.Write([]byte(`{"accepted":1}`))
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	attempts := []Attempt{{Name: "docker-fundamentos", EndedAt: "2026-12-30T13:00:00Z", Tasks: []TaskInsight{{Name: "t1", Seconds: 30}},
		Commands: []CommandInsight{{Task: 0, Text: "docker login -p segredo"}}}}

	session := &Session{URL: server.URL, Token: "mesa_girus_abc"}
	if sent, err := session.SendInsights(context.Background(), attempts); err != nil || sent != 0 || len(bodies) != 0 {
		t.Fatalf("enviou sem consentimento: %v %d %v", err, sent, bodies)
	}
	session.Consent.Learning = true
	if sent, err := session.SendInsights(context.Background(), attempts); err != nil || sent != 1 {
		t.Fatalf("não enviou: %v %d", err, sent)
	}
	raw, _ := json.Marshal(bodies[0])
	if strings.Contains(string(raw), "docker login") || bodies[0]["commands_consent"] != false {
		t.Fatalf("comandos saíram sem consentimento: %s", raw)
	}
	if sent, _ := session.SendInsights(context.Background(), attempts); sent != 0 {
		t.Fatal("reenviou a mesma tentativa")
	}
	session.Consent.Commands, session.Sent = true, nil
	if _, err := session.SendInsights(context.Background(), attempts); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(bodies[1])
	if !strings.Contains(string(raw), "docker login -p ***") || strings.Contains(string(raw), "segredo") {
		t.Fatalf("comando não foi mascarado: %s", raw)
	}
}
