package cmd

import (
	"context"
	"errors"
	"testing"
)

// girus open só manda alguém ao navegador com a interface respondendo: se ela não
// responde, os port-forwards são refeitos antes.
func TestEnsureWebRebuildsThePortForwardsOnlyWhenTheInterfaceIsDown(t *testing.T) {
	t.Setenv("GIRUS_BACKEND_URL", "")
	answers, forward := webAnswers, forwardPorts
	t.Cleanup(func() { webAnswers, forwardPorts = answers, forward })

	rebuilt := 0
	forwardPorts = func() error { rebuilt++; return nil }

	webAnswers = func(context.Context, string) bool { return true }
	if err := ensureWeb(context.Background()); err != nil || rebuilt != 0 {
		t.Fatalf("com a interface no ar não há o que refazer: erro %v, refeitos %d", err, rebuilt)
	}

	asked := ""
	webAnswers = func(_ context.Context, address string) bool { asked = address; return false }
	if err := ensureWeb(context.Background()); err != nil || rebuilt != 1 {
		t.Fatalf("com a interface fora do ar os port-forwards são refeitos: erro %v, refeitos %d", err, rebuilt)
	}
	if asked != "http://localhost:8000" {
		t.Errorf("a interface foi procurada em %q", asked)
	}

	forwardPorts = func() error { return errors.New("porta ocupada") }
	if err := ensureWeb(context.Background()); err == nil {
		t.Error("a falha ao refazer os port-forwards precisa aparecer")
	}

	// Com o Girus em outra máquina, o girus não tem port-forward para refazer
	t.Setenv("GIRUS_BACKEND_URL", "http://girus.exemplo.test:8080")
	forwardPorts = func() error { t.Error("não deveria refazer port-forward de um Girus remoto"); return nil }
	if err := ensureWeb(context.Background()); err != nil {
		t.Errorf("com um Girus remoto não há erro: %v", err)
	}
}
