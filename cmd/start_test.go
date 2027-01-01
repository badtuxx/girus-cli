package cmd

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// O start só termina depois de o Girus responder, e diz o que fazer em seguida.
func TestWaitUntilStartedWaitsBeforeSayingItIsReady(t *testing.T) {
	original := waitForGirus
	defer func() { waitForGirus = original }()

	var out bytes.Buffer
	waited := false
	waitForGirus = func() error {
		if out.Len() != 0 {
			t.Fatalf("falou antes de esperar: %q", out.String())
		}
		waited = true
		return nil
	}
	if err := waitUntilStarted(&out); err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if !waited {
		t.Fatal("não esperou o Girus ficar pronto")
	}
	if !strings.Contains(out.String(), "girus open") {
		t.Fatalf("não disse como abrir o Girus: %q", out.String())
	}
}

// Se os pods não sobem, o start avisa e devolve o erro: não diz que está pronto.
func TestWaitUntilStartedReportsWhenGirusDoesNotComeUp(t *testing.T) {
	original := waitForGirus
	defer func() { waitForGirus = original }()

	waitForGirus = func() error { return errors.New("os pods não subiram") }
	var out bytes.Buffer
	err := waitUntilStarted(&out)
	if err == nil {
		t.Fatal("devolveu sucesso com os pods fora do ar")
	}
	if !strings.Contains(out.String(), "os pods não subiram") || !strings.Contains(out.String(), "kubectl get pods -n girus") {
		t.Fatalf("não explicou a falha: %q", out.String())
	}
	if strings.Contains(out.String(), "girus open") {
		t.Fatalf("mandou abrir o Girus com ele fora do ar: %q", out.String())
	}
}
