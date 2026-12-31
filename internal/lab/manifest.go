package lab

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"

	"github.com/badtuxx/girus-cli/internal/common"
	"gopkg.in/yaml.v3"
)

// Um laboratório é um único ConfigMap, no namespace girus. O arquivo pode vir de
// um repositório de terceiros, então nada dele vai para o cluster como chegou: o
// conteúdo é lido, conferido e reescrito só com o que um laboratório precisa. Um
// segundo documento no arquivo, como um DaemonSet, é motivo de recusa.

const maxManifestSize = 1 << 20

var manifestName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// Manifest é um laboratório conferido e pronto para instalar
type Manifest struct {
	Name string
	Data map[string]string
}

// ParseManifest confere o arquivo de um laboratório e devolve só o que será instalado
func ParseManifest(content []byte) (*Manifest, error) {
	if len(content) > maxManifestSize {
		return nil, errors.New(common.Tr("o arquivo do laboratório passa de 1 MiB"))
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var documents []map[string]any
	for {
		var document map[string]any
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf(common.Tr("YAML inválido: %v"), err)
		}
		if document != nil {
			documents = append(documents, document)
		}
	}
	if len(documents) != 1 {
		return nil, fmt.Errorf(common.Tr("o arquivo precisa ter um único ConfigMap, e tem %d documentos"), len(documents))
	}
	document := documents[0]
	for key := range document {
		if key != "apiVersion" && key != "kind" && key != "metadata" && key != "data" {
			return nil, fmt.Errorf(common.Tr("campo que um laboratório não usa: %s"), key)
		}
	}
	if document["kind"] != "ConfigMap" || document["apiVersion"] != "v1" {
		return nil, errors.New(common.Tr("o arquivo precisa ser um ConfigMap (apiVersion v1)"))
	}
	metadata, _ := document["metadata"].(map[string]any)
	name, _ := metadata["name"].(string)
	if !manifestName.MatchString(name) {
		return nil, errors.New(common.Tr("o ConfigMap precisa de um nome válido em metadata.name"))
	}
	if namespace, set := metadata["namespace"]; set && namespace != "girus" {
		return nil, fmt.Errorf(common.Tr("o laboratório só pode ir para o namespace girus, não para %v"), namespace)
	}
	labels, _ := metadata["labels"].(map[string]any)
	if labels["app"] != "girus-lab-template" {
		return nil, errors.New(common.Tr("o ConfigMap precisa da label app: girus-lab-template"))
	}
	raw, _ := document["data"].(map[string]any)
	data := make(map[string]string, len(raw))
	for key, value := range raw {
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf(common.Tr("o conteúdo de data.%s precisa ser texto"), key)
		}
		data[key] = text
	}
	manifest := &Manifest{Name: name, Data: data}
	clean, err := manifest.YAML()
	if err != nil {
		return nil, err
	}
	if id, _ := labIdentity(clean); id == "" {
		return nil, errors.New(common.Tr("o ConfigMap não traz um laboratório em data.lab.yaml"))
	}
	return manifest, nil
}

// YAML devolve o ConfigMap reescrito: só nome, namespace, label e conteúdo
func (m *Manifest) YAML() ([]byte, error) {
	return yaml.Marshal(map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      m.Name,
			"namespace": "girus",
			"labels":    map[string]string{"app": "girus-lab-template"},
		},
		"data": m.Data,
	})
}

// writeTemp grava o ConfigMap reescrito em um arquivo que só o dono lê
func (m *Manifest) writeTemp() (string, error) {
	clean, err := m.YAML()
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp("", "girus-lab-*.yaml")
	if err != nil {
		return "", err
	}
	defer file.Close()
	if _, err := file.Write(clean); err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

// kubectl roda sempre no cluster do Girus, qualquer que seja o contexto atual do aluno
func kubectl(args ...string) *exec.Cmd {
	return exec.Command("kubectl", append([]string{"--context", "kind-girus"}, args...)...)
}
