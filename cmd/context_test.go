package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/badtuxx/girus-cli/internal/k8s"
	"github.com/spf13/cobra"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

// fakeCluster é um cluster sem pods que recusa criar qualquer coisa e conta as chamadas
func fakeCluster(t *testing.T) (*httptest.Server, *atomic.Int32) {
	calls := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/pods") {
			_, _ = io.WriteString(w, `{"kind":"PodList","apiVersion":"v1","items":[]}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`)
	}))
	t.Cleanup(server.Close)
	return server, calls
}

// useContexts escreve um kubeconfig com os contextos dados e seleciona o primeiro
func useContexts(t *testing.T, current string, servers map[string]string) {
	config := api.NewConfig()
	for name, url := range servers {
		config.Clusters[name] = &api.Cluster{Server: url}
		config.Contexts[name] = &api.Context{Cluster: name}
	}
	config.CurrentContext = current
	file := filepath.Join(t.TempDir(), "config")
	if err := clientcmd.WriteToFile(*config, file); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", file)
}

// answer responde "s" à confirmação do comando
func answer(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = writer.WriteString("s\n")
	_ = writer.Close()
	previous := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() { os.Stdin = previous; _ = reader.Close() })
}

// O kubectl do aluno pode estar apontado para outro cluster, até de produção
func TestStopAndStartOnlyTouchTheGirusCluster(t *testing.T) {
	for name, command := range map[string]*cobra.Command{"stop": stopCmd, "start": startCmd} {
		t.Run(name, func(t *testing.T) {
			other, otherCalls := fakeCluster(t)
			girus, girusCalls := fakeCluster(t)
			useContexts(t, "producao", map[string]string{"producao": other.URL, k8s.Context: girus.URL})
			answer(t)
			command.Run(command, nil)
			if otherCalls.Load() != 0 {
				t.Errorf("%d chamadas foram para o cluster selecionado no kubectl", otherCalls.Load())
			}
			if girusCalls.Load() == 0 {
				t.Error("o cluster do Girus não foi consultado")
			}
		})
	}
}

// Sem o cluster do Girus, o comando para: não cai no que estiver selecionado
func TestStopAndStartRefuseWithoutTheGirusCluster(t *testing.T) {
	for name, command := range map[string]*cobra.Command{"stop": stopCmd, "start": startCmd} {
		t.Run(name, func(t *testing.T) {
			other, calls := fakeCluster(t)
			useContexts(t, "producao", map[string]string{"producao": other.URL})
			if _, err := k8s.NewKubernetesClient(); err == nil {
				t.Error("o cliente foi criado sem o contexto do Girus")
			}
			answer(t)
			command.Run(command, nil)
			if calls.Load() != 0 {
				t.Errorf("%d chamadas foram para outro cluster", calls.Load())
			}
		})
	}
}
