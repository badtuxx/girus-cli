package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badtuxx/girus-cli/internal/common"
)

// O nome antigo segue na raiz, escondido, com as mesmas flags e o aviso na saída de erro
func TestOldNamesStillWork(t *testing.T) {
	home(t)
	common.SetLanguage("pt")
	for _, name := range []string{"login", "logout", "whoami", "sync", "privacy"} {
		moved, _, err := rootCmd.Find([]string{"mesa", name})
		if err != nil || moved.Parent() != mesaCmd || moved.Hidden {
			t.Fatalf("girus mesa %s: %v", name, err)
		}
		old, _, err := rootCmd.Find([]string{name})
		if err != nil || old.Parent() != rootCmd || !old.Hidden {
			t.Fatalf("girus %s devia existir, escondido: %v", name, err)
		}
	}
	old, _, _ := rootCmd.Find([]string{"privacy"})
	if old.Flags().Lookup("comandos") == nil || old.Flags().Lookup("apagar") == nil {
		t.Error("girus privacy perdeu as flags")
	}
	whoami, _, _ := rootCmd.Find([]string{"whoami"})
	var stderr bytes.Buffer
	whoami.SetErr(&stderr)
	defer whoami.SetErr(nil)
	out := capture(t, func() {
		if err := whoami.RunE(whoami, nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(stderr.String(), "girus mesa whoami") || strings.Contains(out, "Aviso") || !strings.Contains(out, "girus mesa login") {
		t.Errorf("saída %q, erro %q", out, stderr.String())
	}
}

// projectBackend tem um projeto instalado e termina toda execução com o status pedido
func projectBackend(t *testing.T, status string) {
	t.Helper()
	run := map[string]any{"id": "r1", "project": "giropops-status", "chapter": "fase-3-cap-01", "namespace": "girus-juiz", "pod": "juiz-r1",
		"status": status, "startedAt": "2026-12-30T10:00:00Z", "durationSeconds": 92, "commitSha": "0123456789abcdef", "dirty": true,
		"checks": []map[string]any{{"id": "dockerfile", "status": "ok", "message": "Dockerfile presente"}, {"id": "from_tag", "status": "fail", "message": "imagem sem tag"}},
		"ok":     1, "failed": 1, "score": 50, "metrics": map[string]any{"memoryPeakBytes": 300 << 20}, "log": []string{"última linha"}, "nextLog": 1}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/projects":
			_, _ = w.Write([]byte(`{"projects":[{"slug":"giropops-status","title":"Giropops Status","version":3,"contract":1,"chapters":[
				{"id":"fase-3-cap-01","title":"Primeiro container","timeout":480,"requires":{"cpu":2,"memory":"2Gi","disk":"5Gi"}}]}]}`))
		case r.URL.Path == "/api/v1/projects/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{"runs": []any{run}})
		default:
			_ = json.NewEncoder(w).Encode(run)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("GIRUS_BACKEND_URL", server.URL)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestVerifyCommand(t *testing.T) {
	config := home(t)
	common.SetLanguage("pt")
	folder := filepath.Join(t.TempDir(), "fase-3-cap-01")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "Dockerfile"), []byte("FROM alpine"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(folder)
	projectBackend(t, "failed")
	var err error
	out := capture(t, func() { err = runVerify(t.Context(), "") })
	if err == nil || !Explained(err) {
		t.Fatalf("um capítulo que não passa precisa sair com código 1, já explicado: %v", err)
	}
	for _, want := range []string{"Giropops Status, capítulo fase-3-cap-01", "ok      dockerfile", "falhou  from_tag  imagem sem tag", "Não passou", "última linha",
		"Nota: 50 de 100", "Tempo: 1min32s", "300.0 MiB", "quem aprova o capítulo é a MESA", filepath.Join(filepath.Dir(config), "projetos", "giropops-status", "fase-3-cap-01", "r1.json")} {
		if !strings.Contains(out, want) {
			t.Errorf("faltou %q em:\n%s", want, out)
		}
	}
	projectBackend(t, "passed")
	out = capture(t, func() { err = runVerify(t.Context(), "fase-3-cap-01") })
	if err != nil || !strings.Contains(out, "Passou neste ensaio") || !strings.Contains(out, "quem aprova o capítulo é a MESA") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestProjectsAndHistory(t *testing.T) {
	home(t)
	common.SetLanguage("pt")
	projectBackend(t, "passed")
	run := func(args ...string) string {
		return capture(t, func() {
			cmd, rest, err := mesaCmd.Find(args)
			if err != nil {
				t.Fatal(err)
			}
			cmd.SetContext(t.Context())
			if err := cmd.RunE(cmd, rest); err != nil {
				t.Error(err)
			}
		})
	}
	if out := run("projects"); !strings.Contains(out, "Giropops Status (giropops-status), versão 3") || !strings.Contains(out, "2 CPU, 2Gi de memória, 5Gi de disco") {
		t.Errorf("projects:\n%s", out)
	}
	if out := run("history"); !strings.Contains(out, "passou") || !strings.Contains(out, "0123456+") {
		t.Errorf("history:\n%s", out)
	}
	// Sem o Girus no ar, e sem nenhuma cópia, a tela diz como começar
	t.Setenv("GIRUS_BACKEND_URL", "http://127.0.0.1:1")
	if out := run("history"); !strings.Contains(out, "girus mesa verify") {
		t.Errorf("history sem nada:\n%s", out)
	}
}
