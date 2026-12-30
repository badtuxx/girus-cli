package live

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func backend(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("GIRUS_BACKEND_URL", server.URL+"/")
}

func TestSupportedOnlyWithLiveTemplate(t *testing.T) {
	body := `{"name":"kubernetes-loja-no-ar","live":{"namespace":"loja"}}`
	backend(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	if !Supported(context.Background()) {
		t.Fatal("o backend 1.0 devia ser aceito")
	}
	body = `{"name":"kubernetes-loja-no-ar"}`
	if Supported(context.Background()) {
		t.Fatal("um backend sem acompanhamento ao vivo devia ser recusado")
	}
}

func TestCurrentLabAndErrors(t *testing.T) {
	backend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"sem espaço"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	if _, err := CurrentLab(context.Background()); err != ErrNoLab {
		t.Fatalf("esperava ErrNoLab, veio %v", err)
	}
	if err := OpenLab(context.Background()); err == nil || err.Error() != "sem espaço" {
		t.Fatalf("o erro do backend devia chegar ao aluno, veio %v", err)
	}
}

func TestSessionReconnectsAndRingsOnce(t *testing.T) {
	var connections atomic.Int32
	upgrader := websocket.Upgrader{}
	actions := make(chan Action, 1)
	backend(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		first := connections.Add(1) == 1
		_ = conn.WriteJSON(map[string]any{"type": "hello", "now": 5000, "state": State{Status: "ready"}, "marks": []Mark{{Kind: "alert", Text: "antigo"}}})
		if first {
			return
		}
		_ = conn.WriteJSON(map[string]any{"type": "mark", "now": 6000, "mark": Mark{T: 6000, Kind: "alert", Text: "novo"}})
		var a Action
		if conn.ReadJSON(&a) == nil {
			actions <- a
		}
	})

	rang := make(chan Mark, 4)
	session := &Session{OnAlert: func(m Mark) { rang <- m }}
	session.Send(Action{Action: "ack"})
	if session.View().Notice == "" {
		t.Fatal("sem conexão, a tela devia avisar")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go session.Run(ctx)

	select {
	case m := <-rang:
		if m.Text != "novo" {
			t.Fatalf("o histórico não devia tocar o pager: %q", m.Text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("não reconectou")
	}
	if v := session.View(); len(v.Marks) != 2 || v.Now < 6000 {
		t.Fatalf("estado inesperado: %+v", v)
	}
	session.Send(Action{Action: "ack"})
	select {
	case a := <-actions:
		if a.Action != "ack" {
			t.Fatalf("ação errada: %+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a ação não chegou")
	}
}

func TestReport(t *testing.T) {
	inc := &Incident{Alert: "LojaForaDoAr", OpenedAt: 60000, AckAt: 65000, MitigatedAt: 125000, Cause: "causa real", Postmortem: &Postmortem{Impact: "fora do ar"}}
	text := Report(inc, []Mark{
		{T: 1000, Kind: "command", Text: "antes"}, {T: 60000, Kind: "alert", Text: "pager"}, {T: 70000, Kind: "command", Text: "kubectl get\n pods"},
		{T: 80000, Kind: "postmortem", Text: "entregue"}, {T: 90000, Kind: "command", Text: "depois"},
	})
	for _, want := range []string{"Tempo até mitigar: 01:05", "Tempo até resolver: não registrado", "- 00:10 `kubectl get pods`", "causa real", "fora do ar"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou %q em:\n%s", want, text)
		}
	}
	if strings.Contains(text, "antes") || strings.Contains(text, "depois") {
		t.Error("a linha do tempo devia ter só o incidente")
	}
}
