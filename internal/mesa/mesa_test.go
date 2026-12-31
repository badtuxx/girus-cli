package mesa

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
		json.NewEncoder(w).Encode(map[string]int{"accepted": len(body.Labs), "rejected": 0})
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
	session.Profile.Sharing.Learning = true
	if sent, err := session.SendInsights(context.Background(), attempts); err != nil || sent != 1 {
		t.Fatalf("não enviou: %v %d", err, sent)
	}
	raw, _ := json.Marshal(bodies[0])
	if strings.Contains(string(raw), "docker login") {
		t.Fatalf("comandos saíram sem consentimento: %s", raw)
	}
	if sent, _ := session.SendInsights(context.Background(), attempts); sent != 0 {
		t.Fatal("reenviou a mesma tentativa")
	}
	session.Profile.Sharing.Commands, session.Sent = true, nil
	if _, err := session.SendInsights(context.Background(), attempts); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(bodies[1])
	if !strings.Contains(string(raw), "docker login -p ***") || strings.Contains(string(raw), "segredo") {
		t.Fatalf("comando não foi mascarado: %s", raw)
	}
}

func TestTokenNeverFollowsARedirect(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
	}))
	defer other.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer redirecting.Close()
	t.Setenv("HOME", t.TempDir())
	session := &Session{URL: redirecting.URL, Token: "mesa_girus_abc", Confirmed: true}
	if _, err := session.Me(context.Background()); err == nil {
		t.Error("um redirecionamento foi tratado como resposta válida")
	}
	if _, err := session.Send(context.Background(), []Practice{{Name: "lab", CompletedAt: "2026-12-30T13:00:00Z"}}); err == nil {
		t.Error("a prática foi dada como enviada depois de um redirecionamento")
	}
	if leaked.Load() {
		t.Fatal("o token seguiu o redirecionamento para outro endereço")
	}
}

func TestLoginOnlyOpensAddressesOfTheSameMesa(t *testing.T) {
	answer := func(uri, complete, code string, interval int) (*httptest.Server, func()) {
		var server *httptest.Server
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fix := func(s string) string { return strings.ReplaceAll(s, "SELF", server.URL) }
			json.NewEncoder(w).Encode(Device{DeviceCode: "segredo", UserCode: code, VerificationURI: fix(uri), CompleteURI: fix(complete), ExpiresIn: 60, Interval: interval})
		}))
		return server, server.Close
	}
	for name, c := range map[string]struct {
		uri, complete, code string
		ok                  bool
	}{
		"mesma MESA":           {"SELF/dispositivo", "SELF/dispositivo?codigo=WDJB-MJHT", "WDJB-MJHT", true},
		"outro site":           {"https://phishing.example.com/dispositivo", "", "WDJB-MJHT", false},
		"completo em outro":    {"SELF/dispositivo", "https://phishing.example.com/x", "WDJB-MJHT", false},
		"variável de ambiente": {"SELF/dispositivo?k=%TOKEN%", "", "WDJB-MJHT", false},
		"código com escape":    {"SELF/dispositivo", "", "WD\x1b]52;c;eA==\x07", false},
		"código minúsculo":     {"SELF/dispositivo", "", "wdjb-mjht", false},
	} {
		server, done := answer(c.uri, c.complete, c.code, 9223372037)
		t.Setenv("GIRUS_MESA_URL", server.URL)
		_, device, err := Start(context.Background(), "1.0.0")
		done()
		if (err == nil) != c.ok {
			t.Errorf("%s: aceito = %v", name, err == nil)
		}
		if err == nil && device.Interval != 5 {
			t.Errorf("%s: intervalo absurdo não foi corrigido: %d", name, device.Interval)
		}
	}
	if !sameSite("https://api-mesa.linuxtips.io/auth", "https://mesa.linuxtips.io/dispositivo") || sameSite("https://api-mesa.linuxtips.io/auth", "https://mesa.linuxtips.io.evil.example/dispositivo") {
		t.Error("regra de mesmo site errada para linuxtips.io")
	}
}

func TestCleanRemovesTerminalControl(t *testing.T) {
	// Sem o ESC, o resto da sequência é só texto e não comanda o terminal
	if got := Clean("gi\x1b[2Jro\u202epops\x07\n", 60); got != "gi[2Jropops" {
		t.Fatalf("Clean = %q", got)
	}
	if got := Clean(strings.Repeat("a", 500), 60); len(got) != 60 {
		t.Fatalf("limite ignorado: %d", len(got))
	}
}

func TestOnlyWhatCameAfterConsentIsSent(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		w.Write([]byte(`{"accepted":1,"rejected":0}`))
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	command := []CommandInsight{{Task: 0, Text: "docker ps"}}
	attempts := []Attempt{
		{Name: "antes-de-tudo", EndedAt: "2026-12-01T10:00:00Z", Commands: command},
		{Name: "depois-do-aprendizado", EndedAt: "2026-12-10T10:00:00Z", Commands: command},
		{Name: "depois-dos-comandos", EndedAt: "2026-12-20T10:00:00Z", Commands: command},
		// Terminou depois da autorização, mas começou antes: fica de fora inteira
		{Name: "em-andamento-ao-autorizar", EndedAt: "2026-12-05T00:10:00Z", DurationSeconds: 1800, Commands: command},
		// Começou depois do aprendizado e antes dos comandos: vai sem os comandos
		{Name: "em-andamento-ao-ligar-comandos", EndedAt: "2026-12-15T00:10:00Z", DurationSeconds: 1800, Commands: command},
	}
	session := &Session{URL: server.URL, Token: "mesa_girus_abc", Sent: map[string]bool{"tentativa|que-sumiu|2026-01-01T00:00:00Z": true, "lab|2026-01-01T00:00:00Z": true}}
	session.Profile.Sharing = Sharing{Learning: true, Commands: true, LearningSince: "2026-12-05T00:00:00Z", CommandsSince: "2026-12-15T00:00:00Z"}
	if sent, err := session.SendInsights(context.Background(), attempts); err != nil || sent != 3 {
		t.Fatalf("enviou %d: %v", sent, err)
	}
	body := strings.Join(bodies, "")
	if strings.Contains(body, "antes-de-tudo") || strings.Contains(body, "em-andamento-ao-autorizar") {
		t.Error("enviou uma passagem que começou antes da autorização")
	}
	if !strings.Contains(body, "em-andamento-ao-ligar-comandos") {
		t.Error("deixou de fora uma passagem que começou depois da autorização de aprendizado")
	}
	if strings.Count(body, "docker ps") != 1 || !strings.Contains(body, "depois-do-aprendizado") {
		t.Errorf("os comandos anteriores à autorização de comandos não foram retirados: %s", body)
	}
	if session.Sent["tentativa|que-sumiu|2026-01-01T00:00:00Z"] || !session.Sent["lab|2026-01-01T00:00:00Z"] {
		t.Errorf("poda errada do histórico de envios: %v", session.Sent)
	}

	// A recusa local vale mais que a autorização da conta
	bodies, session.Sent, session.NoCommands = nil, nil, true
	if _, err := session.SendInsights(context.Background(), attempts); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(bodies, ""), "docker ps") {
		t.Error("enviou comandos com a recusa local ligada")
	}
}

func TestStoredFindsTheTokenOfAnotherAddress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIRUS_MESA_URL", "https://uma.example.com")
	if err := (&Session{URL: "https://uma.example.com", Token: "mesa_girus_abc"}).Save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIRUS_MESA_URL", "https://outra.example.com")
	if _, err := Load(); err != ErrLoggedOut {
		t.Fatalf("Load devolveu a conta de outro endereço: %v", err)
	}
	stored, err := Stored()
	if err != nil || stored.URL != "https://uma.example.com" {
		t.Fatalf("o token que ficou para trás não foi achado: %v", err)
	}
}

// A MESA diz quanto esperar (Retry-After), e o terminal repete esse tempo em vez de
// um minuto fixo
func TestTooManyAttemptsUsesTheServerWait(t *testing.T) {
	cases := []struct{ header, want string }{
		{"600", "10 minutos"},
		{"60", "1 minuto"},
		{"45", "45 segundos"},
		{"61", "1 minuto"},
		{"91", "2 minutos"},
		{"7200", "2 horas"},
		{"", "alguns minutos"},
		{"abc", "alguns minutos"},
		{"-5", "alguns minutos"},
		{"99999999999999999999", "alguns minutos"},
	}
	for _, c := range cases {
		limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.header != "" {
				w.Header().Set("Retry-After", c.header)
			}
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"slow_down"}`))
		}))
		t.Setenv("GIRUS_MESA_URL", limited.URL)
		_, _, err := Start(context.Background(), "1.1.0")
		limited.Close()
		if err == nil || !strings.Contains(err.Error(), "Espere "+c.want+" e tente de novo") {
			t.Errorf("Retry-After %q: esperava %q, veio %v", c.header, c.want, err)
		}
		if err != nil && strings.Contains(err.Error(), "um minuto") {
			t.Errorf("Retry-After %q: a mensagem ainda diz um minuto fixo: %v", c.header, err)
		}
	}
	// Uma data também vale, e o servidor não manda esperar mais de um dia
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	if got := retryAfter(now.Add(10*time.Minute).Format(http.TimeFormat), now); got != 10*time.Minute {
		t.Errorf("data: %v", got)
	}
	if got := retryAfter("999999", now); got != 24*time.Hour {
		t.Errorf("teto: %v", got)
	}
	if got := retryAfter(now.Add(-time.Minute).Format(http.TimeFormat), now); got != 0 {
		t.Errorf("data no passado: %v", got)
	}
}

// Sem nome nem apelido, o perfil não ganha um nome genérico: fica marcado como sem
// nome, com um rótulo que não se passa por identificação
func TestProfileWithoutNameIsNotGivenAGenericOne(t *testing.T) {
	answer := `{"nick":null,"name":null,"tier":"Pinguim-azul","xp":0,"profile_url":null,"profile_public":false,"sharing":{"learning":false,"commands":false,"identity":false}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(answer)) }))
	defer server.Close()
	session := &Session{URL: server.URL, Token: "mesa_girus_abc"}
	profile, err := session.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !profile.Unnamed || profile.Nick != "[nome não informado pela MESA]" || strings.Contains(profile.Nick, "Aluno") {
		t.Fatalf("perfil sem nome: %+v", profile)
	}
	if profile.ProfilePublic == nil || *profile.ProfilePublic || profile.Sharing.Identity {
		t.Fatalf("o perfil privado e a autorização não foram lidos: %+v", profile)
	}
	// Com a autorização da conta, a MESA manda o nome mesmo com o perfil privado
	answer = `{"nick":null,"name":"Fulano de Tal","tier":"Pinguim-azul","xp":40,"profile_url":null,"profile_public":false,"sharing":{"identity":true}}`
	profile, err = session.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if profile.Unnamed || profile.Nick != "Fulano de Tal" || !profile.Sharing.Identity {
		t.Fatalf("perfil com o nome autorizado: %+v", profile)
	}
	// O servidor não decide que o perfil tem nome: quem marca é o terminal
	answer = `{"nick":"","name":"","unnamed":false,"tier":"Pinguim-azul"}`
	if profile, _ = session.Me(context.Background()); !profile.Unnamed {
		t.Fatalf("o servidor desligou a marca de sem nome: %+v", profile)
	}
	// MESA antiga, que não diz se o perfil é público
	answer = `{"nick":"giropops","tier":"Pinguim-azul"}`
	if profile, _ = session.Me(context.Background()); profile.Unnamed || profile.ProfilePublic != nil {
		t.Fatalf("perfil com nick: %+v", profile)
	}
}

// O que a MESA recusa (por exemplo, o que foi concluído antes de o aluno apagar a
// prática na conta) não conta como enviado, e não é reenviado para sempre
func TestSendCountsOnlyWhatMesaAccepted(t *testing.T) {
	var calls atomic.Int32
	answer := `{"accepted":1,"rejected":2}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(answer))
	}))
	defer server.Close()
	t.Setenv("GIRUS_MESA_URL", server.URL)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	session := &Session{URL: server.URL, Token: "mesa_girus_abc"}
	labs := []Practice{{Name: "a", CompletedAt: "2026-12-30T10:00:00Z"}, {Name: "b", CompletedAt: "2026-12-30T11:00:00Z"}, {Name: "c", CompletedAt: "2026-12-30T12:00:00Z"}}
	sent, err := session.Send(context.Background(), labs)
	if err != nil || sent != 1 || session.Refused != 2 {
		t.Fatalf("esperava 1 aceito e 2 recusados: %d %d %v", sent, session.Refused, err)
	}
	// Os recusados não voltam no envio seguinte
	if sent, err = session.Send(context.Background(), labs); err != nil || sent != 0 || calls.Load() != 1 {
		t.Fatalf("reenviou o que a MESA recusou: %d %v, %d chamadas", sent, err, calls.Load())
	}
	if session.Refused != 0 {
		t.Fatalf("a conta de recusados não zerou no envio seguinte: %d", session.Refused)
	}
	// MESA antiga, sem o campo: vale o lote. Número torto também não aumenta a conta.
	for _, old := range []string{`{}`, `{"accepted":99}`, `{"accepted":-1}`} {
		answer = old
		fresh := &Session{URL: server.URL, Token: "mesa_girus_abc"}
		if sent, err = fresh.Send(context.Background(), labs); err != nil || sent != 3 {
			t.Fatalf("resposta %s: %d %v", old, sent, err)
		}
	}
}
