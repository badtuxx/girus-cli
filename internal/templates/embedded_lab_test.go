package templates_test

import (
	"embed"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

//go:embed manifests/*.yaml manifests_es/*.yaml
var allManifests embed.FS

type configMap struct {
	Kind string            `yaml:"kind"`
	Data map[string]string `yaml:"data"`
}

// TestEmbeddedLabYAMLIsValid garante que o lab.yaml embutido em cada ConfigMap
// também é YAML válido. O ConfigMap externo pode ser válido mesmo quando o
// conteúdo de data.lab.yaml está quebrado, e nesse caso o girus-backend ignora
// o laboratório silenciosamente (veja a issue #209).
func TestEmbeddedLabYAMLIsValid(t *testing.T) {
	err := fs.WalkDir(allManifests, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".yaml" {
			return nil
		}

		data, err := allManifests.ReadFile(path)
		if err != nil {
			t.Errorf("erro ao ler %s: %v", path, err)
			return nil
		}

		var cm configMap
		if err := yaml.Unmarshal(data, &cm); err != nil {
			t.Errorf("YAML inválido em %s: %v", path, err)
			return nil
		}
		if cm.Kind != "ConfigMap" {
			return nil
		}

		for key, content := range cm.Data {
			if !strings.HasSuffix(key, ".yaml") && !strings.HasSuffix(key, ".yml") {
				continue
			}
			var node yaml.Node
			if err := yaml.Unmarshal([]byte(content), &node); err != nil {
				t.Errorf("YAML inválido em %s (data.%s): %v", path, key, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("erro ao percorrer manifests: %v", err)
	}
}
