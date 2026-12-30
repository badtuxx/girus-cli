// Package doctor confere tudo o que o Girus precisa para funcionar.
package doctor

import (
	"context"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/live"
)

// Check é o resultado de uma verificação. Fix diz o que fazer quando falha.
type Check struct {
	Name string
	OK   bool
	Fix  string
}

func succeeds(ctx context.Context, name string, args ...string) bool {
	return exec.CommandContext(ctx, name, args...).Run() == nil
}

func installed(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Run faz as verificações na ordem em que uma depende da outra e para na
// primeira camada quebrada, porque o resto falharia pelo mesmo motivo.
func Run(ctx context.Context) []Check {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	create := common.T("Rode: girus create cluster", "Ejecute: girus create cluster")
	steps := []struct {
		name string
		test func() bool
		fix  string
	}{
		{"Docker", func() bool { return succeeds(ctx, "docker", "info") }, common.T("Instale ou abra o Docker", "Instale o abra Docker")},
		{"kind", func() bool { return installed("kind") }, common.T("Instale o kind: https://kind.sigs.k8s.io", "Instale kind: https://kind.sigs.k8s.io")},
		{"kubectl", func() bool { return installed("kubectl") }, common.T("Instale o kubectl: https://kubernetes.io/docs/tasks/tools", "Instale kubectl: https://kubernetes.io/docs/tasks/tools")},
		{common.T("Cluster girus", "Clúster girus"), func() bool {
			out, err := exec.CommandContext(ctx, "kind", "get", "clusters").Output()
			return err == nil && slices.Contains(strings.Fields(string(out)), "girus")
		}, create},
		{"Backend", func() bool { return live.Healthy(ctx) }, common.T("Rode: girus plantao, que refaz a conexão", "Ejecute: girus plantao, que rehace la conexión")},
		{"Web", func() bool {
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://localhost:8000", nil)
			if err != nil {
				return false
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return false
			}
			resp.Body.Close()
			return resp.StatusCode < 500
		}, common.T("Rode: girus plantao, que refaz a conexão", "Ejecute: girus plantao, que rehace la conexión")},
		{common.T("Lab de plantão", "Lab de guardia"), func() bool { return live.Supported(ctx) },
			common.T("Este cluster é anterior à 1.0. Recrie com: girus delete cluster e girus create cluster",
				"Este clúster es anterior a la 1.0. Recréelo con: girus delete cluster y girus create cluster")},
	}
	var checks []Check
	for _, step := range steps {
		check := Check{Name: step.name, OK: step.test(), Fix: step.fix}
		checks = append(checks, check)
		if !check.OK {
			break
		}
	}
	return checks
}

// Healthy diz se todas as verificações passaram
func Healthy(checks []Check) bool {
	return !slices.ContainsFunc(checks, func(c Check) bool { return !c.OK })
}
