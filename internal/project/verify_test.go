package project

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/live"
)

// fakeDir, quando está no ambiente, faz este binário de teste se comportar como o kubectl
const fakeDir = "GIRUS_TEST_KUBECTL_DIR"

func TestMain(m *testing.M) {
	if dir := os.Getenv(fakeDir); dir != "" && strings.HasPrefix(filepath.Base(os.Args[0]), "kubectl") {
		os.Exit(actAsKubectl(dir, strings.Join(os.Args[1:], " ")))
	}
	// Se um teste escapar para o kubectl de verdade, ele não acha cluster nenhum
	if err := os.Setenv("KUBECONFIG", filepath.Join(os.TempDir(), "girus-teste-sem-cluster")); err != nil {
		panic(err)
	}
	common.SetLanguage("pt")
	os.Exit(m.Run())
}

func actAsKubectl(dir, args string) int {
	calls, err := os.OpenFile(filepath.Join(dir, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 2
	}
	_, _ = io.WriteString(calls, args+"\n")
	_ = calls.Close()
	if strings.Contains(args, "get secret") {
		_, _ = io.WriteString(os.Stdout, "dG9rZW4tZGUtdGVzdGU=")
		return 0
	}
	for _, kind := range []string{"apply", "tar", "touch"} {
		if _, err := os.Stat(filepath.Join(dir, "fail-"+kind)); err == nil && strings.Contains(" "+args+" ", " "+kind+" ") {
			_, _ = io.WriteString(os.Stderr, "falha de teste\n")
			return 1
		}
	}
	save := func(name string, from io.Reader) int {
		content, err := io.ReadAll(from)
		if err != nil || os.WriteFile(filepath.Join(dir, name), content, 0o600) != nil {
			return 2
		}
		return 0
	}
	switch {
	case strings.Contains(args, " apply "):
		return save("applied", os.Stdin)
	case strings.HasSuffix(args, " -- tar -xf - -C /work"):
		return save("snapshot.tar", os.Stdin)
	case strings.HasSuffix(args, " -- touch /girus/ready"):
		return save("ready", strings.NewReader(""))
	}
	return 0
}

// kubectlFake é um kubectl de mentira, na frente no PATH: anota as chamadas e guarda o
// que recebe pela entrada padrão. É o próprio binário de teste com outro nome, porque um
// script de shell não roda no Windows.
type kubectlFake struct{ dir string }

func fakeKubectl(t *testing.T) kubectlFake {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "kubectl")
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	// No Windows precisa ser uma cópia: ele não apaga um link para um programa que está
	// rodando. Nos outros, o link só falha se a pasta temporária estiver em outro disco.
	if runtime.GOOS == "windows" || os.Link(self, name) != nil {
		content, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(fakeDir, dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if found, err := exec.LookPath("kubectl"); err != nil || found != name {
		t.Fatalf("o kubectl de mentira devia vir primeiro no PATH: %s, %v", found, err)
	}
	return kubectlFake{dir}
}

func (k kubectlFake) calls(t *testing.T) []string {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(k.dir, "calls"))
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(string(raw)), "\n"), func(line string) bool { return strings.Contains(line, "get secret") })
}

func (k kubectlFake) fail(t *testing.T, kind string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(k.dir, "fail-"+kind), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (k kubectlFake) ready() bool {
	_, err := os.Stat(filepath.Join(k.dir, "ready"))
	return err == nil
}

// judge é um backend de mentira com uma execução só
type judge struct {
	t       *testing.T
	kubectl kubectlFake

	mu       sync.Mutex
	started  startRequest
	polls    int
	after    int // consultas depois de o código chegar
	canceled bool
	unsigned int
	step     func(j *judge, run map[string]any) // muda a resposta de cada consulta
}

const runID = "abc123"

func (j *judge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if r.URL.Path == "/api/v1/session/challenge" {
		_, _ = w.Write([]byte(`{"nonce":"nonce-de-teste-1234567890"}`))
		return
	}
	if r.Header.Get(live.AuthHeader) == "" {
		j.unsigned++
	}
	run := map[string]any{"id": runID, "project": "giropops-status", "chapter": "fase-3-cap-01", "namespace": "girus-juiz", "pod": "juiz-" + runID, "status": "waiting"}
	switch r.Method + " " + r.URL.Path {
	case "POST /api/v1/projects/giropops-status/chapters/fase-3-cap-01/runs":
		if err := json.NewDecoder(r.Body).Decode(&j.started); err != nil {
			j.t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
	case "POST /api/v1/projects/runs/" + runID + "/cancel":
		j.canceled = true
		w.WriteHeader(http.StatusNoContent)
		return
	case "GET /api/v1/projects/runs/" + runID:
		j.polls++
		if j.polls > 1 {
			run["podReady"] = true
		}
		if j.kubectl.ready() {
			j.after++
		}
		run["logFrom"] = r.URL.Query().Get("logFrom")
		j.step(j, run)
		delete(run, "logFrom")
	default:
		j.t.Errorf("rota fora do contrato: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
	}
	_ = json.NewEncoder(w).Encode(run)
}

func newJudge(t *testing.T, step func(j *judge, run map[string]any)) *judge {
	t.Helper()
	oldPoll := pollEvery
	pollEvery = time.Millisecond
	t.Cleanup(func() { pollEvery = oldPoll })
	j := &judge{t: t, kubectl: fakeKubectl(t), step: step}
	server := httptest.NewServer(j)
	t.Cleanup(server.Close)
	t.Setenv("GIRUS_BACKEND_URL", server.URL)
	return j
}

func testTarget() (*Target, *Snapshot, func()) {
	file, _ := os.CreateTemp("", "girus-teste-*.tar")
	_, _ = io.WriteString(file, "conteúdo do tar")
	_ = file.Close()
	snapshot := &Snapshot{File: file.Name(), SHA256: "abc", Bytes: 16, Files: 1, Path: "projetos/fase-3-cap-01", CommitSHA: "f00", Dirty: true}
	return &Target{Project: Project{Slug: "giropops-status"}, Chapter: Chapter{ID: "fase-3-cap-01", Timeout: 60}}, snapshot, snapshot.Close
}

func TestVerifyDeliversAndFollows(t *testing.T) {
	checks := []map[string]any{{"id": "pasta", "status": "ok", "message": "achei"}, {"id": "from_tag", "status": "fail", "message": "sem tag", "ms": 12}}
	j := newJudge(t, func(j *judge, run map[string]any) {
		switch j.after {
		case 0:
			run["log"], run["nextLog"] = []string{}, 0
		case 1:
			if run["logFrom"] != "0" {
				j.t.Errorf("logFrom devia começar em 0: %v", run["logFrom"])
			}
			run["status"], run["checks"], run["log"], run["nextLog"] = "running", checks[:1], []string{"um", "export SENHA=abracadabra"}, 2
		default:
			if run["logFrom"] != "2" {
				j.t.Errorf("logFrom devia seguir do que já veio: %v", run["logFrom"])
			}
			run["status"], run["checks"], run["log"], run["nextLog"] = "failed", checks, []string{"três"}, 3
			run["score"], run["ok"], run["failed"], run["durationSeconds"] = 50, 1, 1, 61
			run["metrics"] = map[string]any{"memoryPeakBytes": 1 << 28, "cpuSeconds": 1.5}
		}
	})
	target, snapshot, done := testTarget()
	defer done()
	var seen []int
	run, err := Verify(t.Context(), target, snapshot, "1.2.3", func(run *Run, _ []string) { seen = append(seen, len(run.Checks)) })
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != StatusFailed || run.Score != 50 || run.Metrics.CPUSeconds != 1.5 || len(run.Log) != 3 || !slices.Contains(seen, 1) || seen[len(seen)-1] != 2 {
		t.Errorf("resultado: %+v, checks vistos: %v", run, seen)
	}
	if strings.Contains(strings.Join(run.Log, " "), "abracadabra") {
		t.Errorf("o log guardado devia ir mascarado: %q", run.Log)
	}
	want := []string{
		"--context kind-girus -n girus-juiz exec -i juiz-abc123 -c juiz -- tar -xf - -C /work",
		"--context kind-girus -n girus-juiz exec juiz-abc123 -c juiz -- touch /girus/ready",
	}
	if calls := j.kubectl.calls(t); !slices.Equal(calls, want) {
		t.Errorf("chamadas ao kubectl:\n%s", strings.Join(calls, "\n"))
	}
	if sent, _ := os.ReadFile(filepath.Join(j.kubectl.dir, "snapshot.tar")); string(sent) != "conteúdo do tar" {
		t.Errorf("o tar chegou diferente: %q", sent)
	}
	if s := j.started; s.Path != snapshot.Path || !s.Dirty || s.CommitSHA != "f00" || s.CLIVersion != "1.2.3" || s.Machine.CPUs < 1 || s.Machine.OS == "" {
		t.Errorf("pedido: %+v", s)
	}
	if j.unsigned > 0 || j.canceled {
		t.Errorf("%d chamadas sem assinatura, cancelado: %v", j.unsigned, j.canceled)
	}
}

func TestVerifyCancels(t *testing.T) {
	// A causa é a que o signal.NotifyContext deixa em um Ctrl+C
	ctx, cancelCause := context.WithCancelCause(t.Context())
	cancel := func() { cancelCause(errors.New("interrupt signal received")) }
	defer cancel()
	j := newJudge(t, func(j *judge, run map[string]any) {
		if j.after > 0 {
			run["status"] = "running"
			cancel()
		}
	})
	target, snapshot, done := testTarget()
	defer done()
	run, err := Verify(ctx, target, snapshot, "", func(*Run, []string) {})
	if !errors.Is(err, ErrCanceled) || !j.canceled || run == nil || run.Status != StatusCanceled {
		t.Errorf("Ctrl+C devia cancelar no backend: %+v, %v, cancelado: %v", run, err, j.canceled)
	}
}

func TestVerifyOverdue(t *testing.T) {
	j := newJudge(t, func(*judge, map[string]any) {})
	old := graceAfter
	graceAfter = -58 * time.Second // com os 60 segundos do capítulo, sobram 2: dá tempo de entregar o código
	defer func() { graceAfter = old }()
	target, snapshot, done := testTarget()
	defer done()
	if _, err := Verify(t.Context(), target, snapshot, "", func(*Run, []string) {}); !errors.Is(err, errOverdue) || !j.canceled {
		t.Errorf("uma execução que não acaba devia ser cancelada: %v, cancelado: %v", err, j.canceled)
	}
}

func TestVerifyWhenDeliveryFails(t *testing.T) {
	j := newJudge(t, func(*judge, map[string]any) {})
	j.kubectl.fail(t, "tar")
	target, snapshot, done := testTarget()
	defer done()
	_, err := Verify(t.Context(), target, snapshot, "", func(*Run, []string) {})
	if err == nil || !strings.Contains(err.Error(), "falha de teste") || !j.canceled || j.kubectl.ready() {
		t.Errorf("sem o código inteiro, a execução devia ser cancelada: %v, cancelado: %v", err, j.canceled)
	}
}

// O código do aluno só vai para o juiz, diga o backend o que disser
func TestVerifyRefusesAnotherPod(t *testing.T) {
	j := newJudge(t, func(_ *judge, run map[string]any) { run["namespace"] = "kube-system" })
	target, snapshot, done := testTarget()
	defer done()
	if _, err := Verify(t.Context(), target, snapshot, "", func(*Run, []string) {}); err == nil || !j.canceled {
		t.Errorf("outro namespace devia ser recusado: %v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(j.kubectl.dir, "calls")); strings.Contains(string(raw), "exec") {
		t.Error("o kubectl exec não devia ser chamado")
	}
}

func TestBusyAndOldBackend(t *testing.T) {
	fakeKubectl(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"ocupado","reason":"run_in_progress","runId":"zzz"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	t.Setenv("GIRUS_BACKEND_URL", server.URL)
	target, snapshot, done := testTarget()
	defer done()
	_, err := Verify(t.Context(), target, snapshot, "", nil)
	if id, busy := Busy(err); !busy || id != "zzz" || err.Error() != "ocupado" {
		t.Errorf("juiz ocupado: %q %v %v", id, busy, err)
	}
	if _, err := List(t.Context()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("um backend sem projetos devia ser reconhecido: %v", err)
	}
}

func TestAPIReadsAmountsBothWays(t *testing.T) {
	var r Requires
	if err := json.Unmarshal([]byte(`{"cpu":2,"memory":"2Gi","disk":null}`), &r); err != nil || r.CPU != "2" || r.Memory != "2Gi" || r.Disk != "" {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestSaveIsPrivate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	old := &Run{ID: "a1", Project: "p", Chapter: "c", StartedAt: "2026-12-30T10:00:00Z", Status: StatusFailed}
	file, err := Save(old)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".girus", "projetos", "p", "c", "a1.json"); file != want {
		t.Errorf("caminho %s, esperava %s", file, want)
	}
	if info, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("só o dono devia ler: %v, %v", info, err)
	}
	if _, err := Save(&Run{ID: "a2", Project: "p", Chapter: "c", StartedAt: "2026-12-31T10:00:00Z", Status: StatusPassed}); err != nil {
		t.Fatal(err)
	}
	if runs, err := Saved("p", "c"); err != nil || len(runs) != 2 || runs[0].ID != "a2" {
		t.Errorf("cópias: %+v, %v", runs, err)
	}
	if runs, _ := Saved("outro", ""); len(runs) != 0 {
		t.Errorf("o filtro de projeto não valeu: %+v", runs)
	}
	for _, bad := range []*Run{{ID: "../x", Project: "p", Chapter: "c"}, {ID: "x", Project: "..", Chapter: "c"}, {ID: "x", Project: "p", Chapter: ""}} {
		if _, err := Save(bad); err == nil {
			t.Errorf("nome que sai da pasta devia ser recusado: %+v", bad)
		}
	}
}
