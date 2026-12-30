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

// Check é o resultado de uma verificação. Fix diz o que fazer quando falha. Note é
// uma observação em uma verificação que passou: algo que vale saber, mas não é erro.
type Check struct {
	Name string
	OK   bool
	Fix  string
	Note string
}

// tokenCheck diz se a API deste cluster exige o token do cluster. Não exigir não é
// erro: é o caso do cluster criado antes de o token existir, que segue funcionando.
func tokenCheck(access live.Access) Check {
	name := common.T("Token exigido", "Token exigido")
	switch {
	case !access.Known || !access.Required:
		return Check{Name: common.T("Sem token", "Sin token"), OK: true, Note: common.T(
			"A API deste cluster responde sem o token do cluster: ele foi criado antes dessa proteção. Para ligar, recrie com: girus delete cluster e girus create cluster",
			"La API de este clúster responde sin el token del clúster: fue creado antes de esa protección. Para activarla, recréelo con: girus delete cluster y girus create cluster")}
	case access.Authenticated:
		return Check{Name: name, OK: true}
	}
	return Check{Name: name, Fix: common.T(
		"A API exige o token do cluster, mas o girus não conseguiu usá-lo. Confira se o kubectl alcança o cluster: kubectl --context kind-girus get secret girus-api-token -n girus",
		"La API exige el token del clúster, pero girus no logró usarlo. Verifique si kubectl alcanza el clúster: kubectl --context kind-girus get secret girus-api-token -n girus")}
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
	reconnect := common.T("Rode: girus plantao, que refaz a conexão", "Ejecute: girus plantao, que restablece la conexión")
	simple := func(name string, test func() bool, fix string) func() Check {
		return func() Check { return Check{Name: name, OK: test(), Fix: fix} }
	}
	steps := []func() Check{
		simple("Docker", func() bool { return succeeds(ctx, "docker", "info") }, common.T("Instale ou abra o Docker", "Instale o abra Docker")),
		simple("kind", func() bool { return installed("kind") }, common.T("Instale o kind: https://kind.sigs.k8s.io", "Instale kind: https://kind.sigs.k8s.io")),
		simple("kubectl", func() bool { return installed("kubectl") }, common.T("Instale o kubectl: https://kubernetes.io/docs/tasks/tools", "Instale kubectl: https://kubernetes.io/docs/tasks/tools")),
		simple(common.T("Cluster girus", "Clúster girus"), func() bool {
			out, err := exec.CommandContext(ctx, "kind", "get", "clusters").Output()
			return err == nil && slices.Contains(strings.Fields(string(out)), "girus")
		}, create),
		simple("Backend", func() bool { return live.Healthy(ctx) }, reconnect),
		// Antes das verificações que chamam a API: sem o token, elas falhariam por outro motivo
		func() Check { return tokenCheck(live.TokenAccess(ctx)) },
		simple("Web", func() bool {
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
		}, reconnect),
		simple(common.T("Lab de plantão", "Laboratorio de guardia"), func() bool { return live.Supported(ctx) },
			common.T("Este cluster é anterior à 1.0. Recrie com: girus delete cluster e girus create cluster",
				"Este clúster es anterior a la 1.0. Recréelo con: girus delete cluster y girus create cluster")),
	}
	var checks []Check
	for _, step := range steps {
		check := step()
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
