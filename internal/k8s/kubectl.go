package k8s

import "os/exec"

// Context é o contexto do kubectl do cluster que o Girus cria
const Context = "kind-girus"

// Kubectl monta um comando do kubectl que roda sempre no cluster do Girus. O
// contexto atual do aluno pode ser o de outro cluster, até de produção: nenhum
// comando do Girus deve ir para lá.
func Kubectl(args ...string) *exec.Cmd {
	return exec.Command("kubectl", append([]string{"--context", Context}, args...)...)
}
