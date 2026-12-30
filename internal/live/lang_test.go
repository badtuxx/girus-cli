package live

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/gorilla/websocket"
)

// speak troca o idioma do terminal durante um teste
func speak(t *testing.T, lang string) {
	t.Helper()
	old := common.Lang()
	common.SetLanguage(lang)
	t.Cleanup(func() { common.SetLanguage(old) })
}

func TestLocalizedPath(t *testing.T) {
	for lang, want := range map[string]string{
		"pt": "/api/v1/templates",
		"en": "/api/v1/templates?lang=en",
		"es": "/api/v1/templates?lang=es",
		"fr": "/api/v1/templates?lang=fr",
		"zh": "/api/v1/templates?lang=zh",
	} {
		speak(t, lang)
		if got := localized("/api/v1/templates"); got != want {
			t.Errorf("%s: caminho %q, esperava %q", lang, got, want)
		}
	}
	speak(t, "fr")
	if got := localized("/api/v1/labs?origem=teste"); got != "/api/v1/labs?origem=teste&lang=fr" {
		t.Errorf("com outra query, o idioma entra depois dela: %q", got)
	}
}

// As chamadas que trazem laboratórios pedem os textos no idioma do terminal, e a
// assinatura cobre o caminho já com o idioma: o backend confere a assinatura contra
// o caminho com a query, e recusaria uma feita sem ela.
func TestLabsAreRequestedInTheTerminalLanguage(t *testing.T) {
	for _, lang := range []string{"en", "es", "fr", "zh"} {
		speak(t, lang)
		secret(t, testToken)
		g := fakeGirus(t, testToken, strict(`{"templates":[{"name":"linux-x","title":"Linux"}],"live":{},"labs":[]}`))
		ctx := context.Background()
		labs, err := Labs(ctx)
		if err != nil || len(labs) != 1 {
			t.Fatalf("%s: a lista de laboratórios devia chegar: %v %v", lang, labs, err)
		}
		if !Supported(ctx) {
			t.Fatalf("%s: o laboratório de plantão devia ser lido", lang)
		}
		// O que não traz texto de laboratório segue sem idioma
		_, _ = Progress(ctx)
		want := []string{
			"GET /api/v1/templates?lang=" + lang + " " + signed,
			"GET /api/v1/templates/" + LabID + "?lang=" + lang + " " + signed,
			"GET /api/v1/progress " + signed,
		}
		if got := g.list(); !slices.Equal(got, want) {
			t.Errorf("%s: chamadas %q, esperava %q", lang, got, want)
		}
	}
}

// Em português nada é acrescentado: é o idioma em que o backend já responde
func TestPortugueseSendsNoLanguage(t *testing.T) {
	speak(t, "pt")
	secret(t, testToken)
	g := fakeGirus(t, testToken, strict(`{"templates":[],"live":{}}`))
	ctx := context.Background()
	_, _ = Labs(ctx)
	Supported(ctx)
	want := []string{"GET /api/v1/templates " + signed, "GET /api/v1/templates/" + LabID + " " + signed}
	if got := g.list(); !slices.Equal(got, want) {
		t.Errorf("chamadas %q, esperava %q", got, want)
	}
	for _, dump := range g.wire {
		if strings.Contains(dump, "lang=") {
			t.Errorf("em português o idioma não vai na requisição:\n%s", dump)
		}
	}
}

// Um valor de idioma que não é do Girus vira português antes de chegar aqui, e
// português não manda nada
func TestUnknownLanguageSendsNoLanguage(t *testing.T) {
	speak(t, "klingon")
	if got := localized("/ws/cluster"); got != "/ws/cluster" {
		t.Errorf("idioma desconhecido não devia ir para o backend: %q", got)
	}
}

// A sessão ao vivo conecta dizendo o idioma, e o handshake é assinado com a query
func TestSessionConnectsInTheTerminalLanguage(t *testing.T) {
	for _, lang := range []string{"en", "es", "fr", "zh"} {
		speak(t, lang)
		secret(t, testToken)
		upgrader := websocket.Upgrader{}
		connected := make(chan string, 4)
		g := fakeGirus(t, testToken, func(w http.ResponseWriter, r *http.Request, _ []byte, state string) {
			if state != signed {
				connected <- "recusado: " + state
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			connected <- r.URL.RawQuery
			_ = conn.WriteJSON(map[string]any{"type": "hello", "now": 1000, "state": State{Status: "ready"}})
			_, _, _ = conn.ReadMessage()
		})

		session := &Session{}
		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan struct{})
		go func() {
			session.Run(ctx)
			close(stopped)
		}()
		select {
		case got := <-connected:
			if got != "lang="+lang {
				t.Errorf("%s: a conexão chegou com %q, esperava lang=%s com assinatura válida", lang, got, lang)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: a sessão não conectou", lang)
		}
		// A sessão para antes de o próximo idioma trocar o backend e o token do teste
		cancel()
		<-stopped
		if seen := g.list(); len(seen) == 0 || seen[0] != "GET /ws/cluster?lang="+lang+" "+signed {
			t.Errorf("%s: handshakes %q", lang, seen)
		}
	}
}
