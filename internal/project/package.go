// Package project roda, no Girus desta máquina, os checks dos projetos dos
// treinamentos: confere e instala o pacote de um projeto, manda o código do capítulo
// para o juiz e acompanha a execução. O resultado daqui é ensaio: quem aprova é a MESA.
package project

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/k8s"
	"gopkg.in/yaml.v3"
)

// Contract é a versão do contrato entre pacote, girus-cli e backend
const Contract = 1

const (
	maxPackageSize = 1 << 20
	packageFile    = "project.yaml"
	packageLabel   = "girus-project"
	namespace      = "girus"
	minTimeout     = 60
	maxTimeout     = 1800
	defaultTimeout = 480
)

var (
	slugFormat   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	keyFormat    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)
	imageFormat  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,254}$`)
	amountFormat = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([mkKMGT]i?)?$`)
)

// kubeContext é o contexto do kubectl do cluster do Girus. É uma variável para os testes.
var kubeContext = k8s.Context

// kubectl roda sempre no cluster do Girus, qualquer que seja o contexto atual do kubectl
func kubectl(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--context", kubeContext}, args...)...)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// Amount é uma quantidade de recurso. O pacote e a API podem escrevê-la como número
// (2) ou como texto ("2Gi").
type Amount string

func (a *Amount) UnmarshalJSON(raw []byte) error {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		*a = Amount(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return err
	}
	*a = Amount(number.String())
	return nil
}

// Requires é o que o capítulo precisa da máquina
type Requires struct {
	CPU    Amount `yaml:"cpu" json:"cpu"`
	Memory Amount `yaml:"memory" json:"memory"`
	Disk   Amount `yaml:"disk" json:"disk"`
}

// definition é o conteúdo de project.yaml
type definition struct {
	Kind     string `yaml:"kind"`
	Contract int    `yaml:"contract"`
	Project  struct {
		Slug     string `yaml:"slug"`
		Title    string `yaml:"title"`
		Training string `yaml:"training"`
		Version  int    `yaml:"version"`
	} `yaml:"project"`
	Chapters []struct {
		ID     string `yaml:"id"`
		Title  string `yaml:"title"`
		Verify struct {
			Image      string   `yaml:"image"`
			Privileged bool     `yaml:"privileged"`
			Timeout    int      `yaml:"timeout"`
			Script     string   `yaml:"script"`
			Network    string   `yaml:"network"`
			Include    []string `yaml:"include"`
		} `yaml:"verify"`
		Requires Requires `yaml:"requires"`
		Checks   []string `yaml:"checks"`
	} `yaml:"chapters"`
}

// Package é um pacote de projeto conferido e pronto para instalar
type Package struct {
	Project
	Data map[string]string
}

// Parse confere o arquivo de um pacote. Como nos laboratórios, o arquivo pode vir de
// terceiros: só um ConfigMap de projeto passa, e o que vai para o cluster é reescrito
// a partir do que foi lido.
func Parse(content []byte) (*Package, error) {
	if len(content) > maxPackageSize {
		return nil, errors.New(common.Tr("o arquivo do projeto passa de 1 MiB"))
	}
	document, err := singleDocument(content)
	if err != nil {
		return nil, err
	}
	for key := range document {
		if key != "apiVersion" && key != "kind" && key != "metadata" && key != "data" {
			return nil, fmt.Errorf(common.Tr("campo que um projeto não usa: %s"), key)
		}
	}
	if document["kind"] != "ConfigMap" || document["apiVersion"] != "v1" {
		return nil, errors.New(common.Tr("o arquivo precisa ser um ConfigMap (apiVersion v1)"))
	}
	metadata, _ := document["metadata"].(map[string]any)
	if target, set := metadata["namespace"]; set && target != namespace {
		return nil, fmt.Errorf(common.Tr("o projeto só pode ir para o namespace girus, não para %v"), target)
	}
	labels, _ := metadata["labels"].(map[string]any)
	if labels["app"] != packageLabel {
		return nil, errors.New(common.Tr("o ConfigMap precisa da label app: girus-project"))
	}
	raw, _ := document["data"].(map[string]any)
	data, size := make(map[string]string, len(raw)), 0
	for key, value := range raw {
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf(common.Tr("o conteúdo de data.%s precisa ser texto"), key)
		}
		if !keyFormat.MatchString(key) {
			return nil, fmt.Errorf(common.Tr("nome de arquivo inválido no pacote: %q"), key)
		}
		data[key], size = text, size+len(key)+len(text)
	}
	if size > maxPackageSize {
		return nil, errors.New(common.Tr("o arquivo do projeto passa de 1 MiB"))
	}
	project, err := parseDefinition(data)
	if err != nil {
		return nil, err
	}
	if name, _ := metadata["name"].(string); name != "projeto-"+project.Slug {
		return nil, fmt.Errorf(common.Tr("o ConfigMap precisa se chamar projeto-%s"), project.Slug)
	}
	project.Digest = Digest(data)
	return &Package{Project: *project, Data: data}, nil
}

func singleDocument(content []byte) (map[string]any, error) {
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
	return documents[0], nil
}

// parseDefinition lê e confere data["project.yaml"]
func parseDefinition(data map[string]string) (*Project, error) {
	if data[packageFile] == "" {
		return nil, errors.New(common.Tr("o ConfigMap não traz um projeto em data.project.yaml"))
	}
	var d definition
	if err := yaml.Unmarshal([]byte(data[packageFile]), &d); err != nil {
		return nil, fmt.Errorf(common.Tr("project.yaml inválido: %v"), err)
	}
	if d.Kind != packageLabel {
		return nil, errors.New(common.Tr("project.yaml precisa ter kind: girus-project"))
	}
	if d.Contract != Contract {
		return nil, fmt.Errorf(common.Tr("este pacote usa o contrato %d, e este girus conhece o %d. Atualize com: girus update"), d.Contract, Contract)
	}
	if !slugFormat.MatchString(d.Project.Slug) {
		return nil, fmt.Errorf(common.Tr("project.slug inválido: %q. Use letras minúsculas, números e hífen"), d.Project.Slug)
	}
	if strings.TrimSpace(d.Project.Title) == "" {
		return nil, errors.New(common.Tr("falta project.title"))
	}
	if d.Project.Version < 1 {
		return nil, errors.New(common.Tr("project.version precisa ser um número inteiro a partir de 1"))
	}
	if len(d.Chapters) == 0 {
		return nil, errors.New(common.Tr("o projeto não tem nenhum capítulo"))
	}
	project := &Project{Slug: d.Project.Slug, Title: d.Project.Title, Training: d.Project.Training, Version: d.Project.Version, Contract: d.Contract}
	for _, c := range d.Chapters {
		if !slugFormat.MatchString(c.ID) {
			return nil, fmt.Errorf(common.Tr("id de capítulo inválido: %q. Use letras minúsculas, números e hífen"), c.ID)
		}
		if _, repeated := project.Chapter(c.ID); repeated {
			return nil, fmt.Errorf(common.Tr("o capítulo %s aparece mais de uma vez"), c.ID)
		}
		fail := func(problem string) error { return fmt.Errorf(common.Tr("capítulo %s: %s"), c.ID, problem) }
		if strings.TrimSpace(c.Title) == "" {
			return nil, fail(common.Tr("falta o título"))
		}
		v := c.Verify
		if !imageFormat.MatchString(v.Image) {
			return nil, fail(common.Tr("verify.image não é uma imagem válida"))
		}
		// Os padrões são os mesmos do backend
		v.Timeout, v.Network = cmp.Or(v.Timeout, defaultTimeout), cmp.Or(v.Network, "required")
		if v.Timeout < minTimeout || v.Timeout > maxTimeout {
			return nil, fail(fmt.Sprintf(common.Tr("verify.timeout precisa ficar entre %d e %d segundos"), minTimeout, maxTimeout))
		}
		if v.Script == "" || v.Script == packageFile || strings.TrimSpace(data[v.Script]) == "" {
			return nil, fail(fmt.Sprintf(common.Tr("o script %q não está no pacote"), v.Script))
		}
		if !slices.Contains([]string{"required", "optional", "none"}, v.Network) {
			return nil, fail(common.Tr("verify.network precisa ser required, optional ou none"))
		}
		for _, include := range v.Include {
			// O backend deixa o pacote inteiro fora da lista por um caminho que ele recusa
			if !safePath(include) || !apiPath.MatchString(include) {
				return nil, fail(fmt.Sprintf(common.Tr("caminho inválido em verify.include: %q"), include))
			}
		}
		for _, amount := range []Amount{c.Requires.CPU, c.Requires.Memory, c.Requires.Disk} {
			if amount != "" && !amountFormat.MatchString(string(amount)) {
				return nil, fail(fmt.Sprintf(common.Tr("quantidade inválida em requires: %q"), string(amount)))
			}
		}
		for _, id := range c.Checks {
			if !keyFormat.MatchString(id) {
				return nil, fail(fmt.Sprintf(common.Tr("id de check inválido: %q"), id))
			}
		}
		project.Chapters = append(project.Chapters, Chapter{ID: c.ID, Title: c.Title, Image: v.Image, Privileged: v.Privileged,
			Timeout: v.Timeout, Network: v.Network, Include: v.Include, Requires: c.Requires})
	}
	return project, nil
}

// safePath aceita só um caminho relativo, já limpo, que não sai da raiz nem entra em .git
func safePath(name string) bool {
	return name != "" && !path.IsAbs(name) && path.Clean(name) == strings.TrimSuffix(name, "/") &&
		!strings.ContainsAny(name, "\\\x00\n") && safeParts(name)
}

func safeParts(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// Digest identifica o conteúdo de um pacote: o sha256 do JSON de data com as chaves em
// ordem, sem escapar HTML e sem quebra de linha no fim. O backend calcula igual.
func Digest(data map[string]string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(data) // um map[string]string sempre vira JSON
	sum := sha256.Sum256(bytes.TrimSuffix(out.Bytes(), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

// Manifest devolve o ConfigMap reescrito: só nome, namespace, label e conteúdo. É JSON,
// que o kubectl também lê, para os scripts chegarem ao cluster byte a byte iguais.
func (p *Package) Manifest() ([]byte, error) {
	return json.Marshal(map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      "projeto-" + p.Slug,
			"namespace": namespace,
			"labels":    map[string]string{"app": packageLabel},
		},
		"data": p.Data,
	})
}

// Install grava o pacote no cluster do Girus. O apply é feito no servidor porque o do
// cliente guarda uma cópia do conteúdo em uma anotação, que não passa de 256 KiB.
func (p *Package) Install(ctx context.Context) error {
	manifest, err := p.Manifest()
	if err != nil {
		return err
	}
	cmd := kubectl(ctx, "apply", "--server-side", "--force-conflicts", "--field-manager=girus", "-f", "-")
	cmd.Stdin = bytes.NewReader(manifest)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf(common.Tr("não foi possível instalar o projeto: %v %s"), err, common.Clean(string(output), 500))
	}
	return nil
}
