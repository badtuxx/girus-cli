package doctor

import (
	"strings"
	"testing"

	"github.com/badtuxx/girus-cli/internal/live"
)

func TestTokenCheck(t *testing.T) {
	// A API exige o token e aceita o do CLI: tudo certo, sem observação
	if c := tokenCheck(live.Access{Known: true, Required: true, Authenticated: true}); !c.OK || c.Note != "" || c.Name != "Token exigido" {
		t.Errorf("token exigido e aceito: %+v", c)
	}
	// Cluster criado antes do token, ou backend que nem conhece a rota de sessão: não
	// é erro, mas o aluno fica sabendo como ligar a proteção
	for name, access := range map[string]live.Access{
		"backend sem token":  {Known: true, Authenticated: true},
		"backend antigo":     {},
		"backend sem sessão": {Known: false, Required: true},
	} {
		c := tokenCheck(access)
		if !c.OK || c.Name != "Sem token" || !strings.Contains(c.Note, "girus delete cluster") || !strings.Contains(c.Note, "girus create cluster") {
			t.Errorf("%s: %+v", name, c)
		}
		if !Healthy([]Check{c}) {
			t.Errorf("%s: a falta de token não pode contar como problema", name)
		}
	}
	// A API exige e o CLI não consegue provar: aí sim é problema, com o que conferir
	c := tokenCheck(live.Access{Known: true, Required: true})
	if c.OK || !strings.Contains(c.Fix, "kind-girus") || Healthy([]Check{c}) {
		t.Errorf("token exigido e recusado: %+v", c)
	}
}
