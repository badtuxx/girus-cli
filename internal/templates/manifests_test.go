package templates_test

import (
	"embed"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"io/fs"

	"github.com/badtuxx/girus-cli/internal/templates"
	"gopkg.in/yaml.v3"
)

//go:embed manifests/*.yaml manifests_es/*.yaml
var manifests embed.FS

func TestYAMLFilesAreValid(t *testing.T) {
	err := fs.WalkDir(manifests, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !d.IsDir() && filepath.Ext(path) == ".yaml" {
			data, err := manifests.ReadFile(path)
			if err != nil {
				t.Errorf("Erro ao ler %s: %v", path, err)
				return nil
			}

			var node yaml.Node
			if err := yaml.Unmarshal(data, &node); err != nil {
				t.Errorf("YAML inválido em %s: %v", path, err)
			}
		}

		return nil
	})

	if err != nil {
		t.Fatalf("Erro ao percorrer diretório de manifests: %v", err)
	}
}

func TestListAndGetManifests(t *testing.T) {
	entries, err := fs.ReadDir(manifests, "manifests")
	if err != nil {
		t.Fatalf("erro ao ler diretório embed: %v", err)
	}

	var expected []string
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".yaml" {
			expected = append(expected, entry.Name())
		}
	}

	names, err := templates.ListManifests()
	if err != nil {
		t.Fatalf("ListManifests retornou erro: %v", err)
	}

	if !reflect.DeepEqual(expected, names) {
		t.Errorf("nomes esperados %v, obtidos %v", expected, names)
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			data, err := templates.GetManifest(name)
			if err != nil {
				t.Fatalf("erro ao obter %s: %v", name, err)
			}

			if len(data) == 0 {
				t.Fatalf("%s retornou dados vazios", name)
			}

			var node yaml.Node
			if err := yaml.Unmarshal(data, &node); err != nil {
				t.Errorf("YAML inválido em %s: %v", name, err)
			}
		})
	}
}

// O backend ignora um lab cujo YAML interno não abre: o aluno simplesmente não o vê.
func TestEveryLabLoadsInTheBackend(t *testing.T) {
	for _, dir := range []string{"manifests", "manifests_es"} {
		entries, err := fs.ReadDir(manifests, dir)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]string{}
		for _, entry := range entries {
			file := dir + "/" + entry.Name()
			data, err := manifests.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var configMap struct {
				Kind string            `yaml:"kind"`
				Data map[string]string `yaml:"data"`
			}
			// Arquivos com vários documentos, como o do deploy, não são labs
			if yaml.Unmarshal(data, &configMap) != nil || configMap.Kind != "ConfigMap" || configMap.Data["lab.yaml"] == "" {
				continue
			}
			var lab struct {
				Name  string        `yaml:"name"`
				Title string        `yaml:"title"`
				Image string        `yaml:"image"`
				Tasks []interface{} `yaml:"tasks"`
			}
			if err := yaml.Unmarshal([]byte(configMap.Data["lab.yaml"]), &lab); err != nil {
				t.Errorf("%s: o lab não abre: %v", file, err)
				continue
			}
			if lab.Name == "" || lab.Title == "" || lab.Image == "" || len(lab.Tasks) == 0 {
				t.Errorf("%s: faltam nome, título, imagem ou tarefas", file)
			}
			if other, repeated := names[lab.Name]; repeated {
				t.Errorf("%s e %s têm o mesmo nome de lab", file, other)
			}
			names[lab.Name] = file
		}
	}
}

// O que o cluster do aluno roda é a versão testada com este CLI, nunca latest
func TestGirusImagesArePinnedToTheRelease(t *testing.T) {
	for _, dir := range []string{"manifests", "manifests_es"} {
		data, err := manifests.ReadFile(dir + "/defaultDeployment.yaml")
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, image := range []string{"linuxtips/girus-backend:", "linuxtips/girus-frontend:"} {
			if !strings.Contains(text, "image: "+image+templates.ImageTag+"\n") {
				t.Errorf("%s: %s%s não está no manifesto", dir, image, templates.ImageTag)
			}
		}
		if !strings.Contains(text, `X-Frame-Options "DENY"`) {
			t.Errorf("%s: o nginx precisa recusar ser aberto em um quadro", dir)
		}
	}
}
