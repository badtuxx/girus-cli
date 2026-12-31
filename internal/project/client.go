package project

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/live"
)

// Chapter é um capítulo de um projeto instalado
type Chapter struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Image      string   `json:"image"`
	Privileged bool     `json:"privileged"`
	Timeout    int      `json:"timeout"`
	Network    string   `json:"network"`
	Include    []string `json:"include"`
	Requires   Requires `json:"requires"`
}

// Project é um projeto instalado
type Project struct {
	Slug     string    `json:"slug"`
	Title    string    `json:"title"`
	Training string    `json:"training"`
	Version  int       `json:"version"`
	Contract int       `json:"contract"`
	Digest   string    `json:"digest"`
	Chapters []Chapter `json:"chapters"`
}

// Chapter procura um capítulo pelo id
func (p *Project) Chapter(id string) (Chapter, bool) {
	for _, chapter := range p.Chapters {
		if chapter.ID == id {
			return chapter, true
		}
	}
	return Chapter{}, false
}

// Situações de uma execução
const (
	StatusWaiting  = "waiting"
	StatusRunning  = "running"
	StatusPassed   = "passed"
	StatusFailed   = "failed"
	StatusError    = "error"
	StatusTimeout  = "timeout"
	StatusCanceled = "canceled"
)

// Resultados de um check
const (
	CheckOK   = "ok"
	CheckFail = "fail"
	CheckSkip = "skip"
)

type Check struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
	MS      int64  `json:"ms"`
}

type Metrics struct {
	MemoryPeakBytes int64   `json:"memoryPeakBytes"`
	CPUSeconds      float64 `json:"cpuSeconds"`
}

// Machine descreve esta máquina, para o resultado dizer onde foi obtido
type Machine struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	CPUs      int    `json:"cpus"`
	MemoryGiB int    `json:"memoryGiB"`
}

// Run é uma execução dos checks de um capítulo
type Run struct {
	ID              string  `json:"id"`
	Project         string  `json:"project"`
	Chapter         string  `json:"chapter"`
	Path            string  `json:"path"`
	Namespace       string  `json:"namespace"`
	Pod             string  `json:"pod"`
	PodReady        bool    `json:"podReady,omitempty"`
	Status          string  `json:"status"`
	Stage           string  `json:"stage"`
	PackageVersion  int     `json:"packageVersion"`
	PackageDigest   string  `json:"packageDigest"`
	Contract        int     `json:"contract"`
	Image           string  `json:"image"`
	CommitSHA       string  `json:"commitSha"`
	Dirty           bool    `json:"dirty"`
	SnapshotSHA256  string  `json:"snapshotSha256"`
	SnapshotBytes   int64   `json:"snapshotBytes"`
	Files           int     `json:"files"`
	CLIVersion      string  `json:"cliVersion"`
	Machine         Machine `json:"machine"`
	StartedAt       string  `json:"startedAt"`
	FinishedAt      string  `json:"finishedAt"`
	DurationSeconds float64 `json:"durationSeconds"`
	Checks          []Check `json:"checks"`
	OK              int     `json:"ok"`
	Failed          int     `json:"failed"`
	Skipped         int     `json:"skipped"`
	Score           int     `json:"score"`
	Metrics         Metrics `json:"metrics"`
	Error           string  `json:"error"`

	Log     []string `json:"log,omitempty"`
	NextLog int      `json:"nextLog,omitempty"`
}

// Finished diz se a execução acabou, com qualquer resultado
func (r *Run) Finished() bool {
	return r.Status != StatusWaiting && r.Status != StatusRunning
}

// ErrUnsupported indica um backend anterior aos projetos
var ErrUnsupported = errors.New(common.Tr("este cluster do Girus é anterior aos projetos. Atualize com girus update e recrie o cluster com girus delete cluster e girus create cluster"))

const api = "/api/v1/projects"

// List lista os projetos instalados neste Girus
func List(ctx context.Context) ([]Project, error) {
	var out struct {
		Projects []Project `json:"projects"`
	}
	if err := live.Call(ctx, http.MethodGet, api, nil, &out); err != nil {
		return nil, unsupported(err)
	}
	return out.Projects, nil
}

// Runs lista as execuções guardadas no cluster, da mais nova para a mais antiga. Com
// slug ou chapter vazio, não filtra por ele.
func Runs(ctx context.Context, slug, chapter string) ([]Run, error) {
	query := url.Values{}
	if slug != "" {
		query.Set("project", slug)
	}
	if chapter != "" {
		query.Set("chapter", chapter)
	}
	target := api + "/runs"
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var out struct {
		Runs []Run `json:"runs"`
	}
	if err := live.Call(ctx, http.MethodGet, target, nil, &out); err != nil {
		return nil, unsupported(err)
	}
	return out.Runs, nil
}

// Cancel interrompe uma execução
func Cancel(ctx context.Context, id string) error {
	return live.Call(ctx, http.MethodPost, api+"/runs/"+url.PathEscape(id)+"/cancel", nil, nil)
}

// Busy devolve o id da execução em andamento quando o erro é o de juiz ocupado
func Busy(err error) (string, bool) {
	var refusal *live.APIError
	if errors.As(err, &refusal) && refusal.Status == http.StatusConflict && refusal.Reason == "run_in_progress" {
		return refusal.RunID, true
	}
	return "", false
}

// unsupported troca o 404 das rotas que todo backend com projetos tem
func unsupported(err error) error {
	var refusal *live.APIError
	if errors.As(err, &refusal) && refusal.Status == http.StatusNotFound {
		return ErrUnsupported
	}
	return err
}

// startRequest é o pedido de uma execução. O código não vai aqui: segue pelo kubectl.
type startRequest struct {
	Path           string  `json:"path"`
	CommitSHA      string  `json:"commitSha"`
	Dirty          bool    `json:"dirty"`
	SnapshotSHA256 string  `json:"snapshotSha256"`
	SnapshotBytes  int64   `json:"snapshotBytes"`
	Files          int     `json:"files"`
	CLIVersion     string  `json:"cliVersion"`
	Machine        Machine `json:"machine"`
}

func start(ctx context.Context, slug, chapter string, body startRequest) (*Run, error) {
	run := &Run{}
	target := api + "/" + url.PathEscape(slug) + "/chapters/" + url.PathEscape(chapter) + "/runs"
	if err := live.Call(ctx, http.MethodPost, target, body, run); err != nil {
		return nil, err
	}
	return run, nil
}

func get(ctx context.Context, id string, logFrom int) (*Run, error) {
	run := &Run{}
	err := live.Call(ctx, http.MethodGet, api+"/runs/"+url.PathEscape(id)+"?logFrom="+strconv.Itoa(logFrom), nil, run)
	return run, err
}

// thisMachine descreve a máquina. Memória que não deu para ler fica em zero.
func thisMachine(ctx context.Context) Machine {
	return Machine{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), MemoryGiB: int((memoryBytes(ctx) + 1<<29) >> 30)}
}

func memoryBytes(ctx context.Context) int64 {
	switch runtime.GOOS {
	case "linux":
		raw, _ := os.ReadFile("/proc/meminfo")
		for line := range strings.Lines(string(raw)) {
			if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "MemTotal:" {
				kib, _ := strconv.ParseInt(fields[1], 10, 64)
				return kib << 10
			}
		}
	case "darwin":
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize").Output()
		total, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
		return total
	}
	return 0
}
