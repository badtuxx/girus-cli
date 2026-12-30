package repo

import (
	"fmt"
	"os"
	"strings"

	"github.com/badtuxx/girus-cli/internal/common"
	"sigs.k8s.io/yaml"
)

// Estrutura para o arquivo index.yaml
type IndexFile struct {
	Labs []Lab `yaml:"labs"`
}

// Estrutura para cada laboratório no index.yaml
type Lab struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	Version     string   `yaml:"version"`
	Duration    string   `yaml:"duration"`
	Tags        []string `yaml:"tags,omitempty"`
	URL         string   `yaml:"url"`
	// Digest é o sha256 do arquivo do laboratório. Quando existe, é conferido.
	Digest string `yaml:"digest,omitempty"`
}

// URL padrão do index.yaml
var DefaultIndexURL = "https://raw.githubusercontent.com/badtuxx/girus-labs/main/index.yaml"

// GetIndexURL retorna a URL do index.yaml, considerando variáveis de ambiente
func GetIndexURL() string {
	// Verificar variável de ambiente
	if url := os.Getenv("GIRUS_REPO_URL"); url != "" {
		return url
	}
	return DefaultIndexURL
}

// GetLabsIndex baixa e parseia o index.yaml remoto
func GetLabsIndex(indexURL string) (*IndexFile, error) {
	// Se não for fornecida uma URL, usar a URL padrão
	if indexURL == "" {
		indexURL = GetIndexURL()
	}

	// Só por HTTPS, ou de um arquivo local
	data, err := fetch(indexURL)
	if err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao acessar o repositório: %w"), err)
	}

	// Parsear o YAML
	var index IndexFile
	if err := yaml.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao parsear o arquivo index.yaml: %w"), err)
	}

	// Filtrar labs de acordo com o idioma selecionado
	lang := common.Lang()
	filtered := make([]Lab, 0, len(index.Labs))
	for _, lab := range index.Labs {
		if lang == "es" {
			if strings.HasSuffix(lab.ID, "-es") || strings.Contains(lab.URL, "_es.yaml") {
				filtered = append(filtered, lab)
			}
		} else { // pt ou padrão
			if !strings.HasSuffix(lab.ID, "-es") && !strings.Contains(lab.URL, "_es.yaml") {
				filtered = append(filtered, lab)
			}
		}
	}
	for i := range filtered {
		filtered[i].clean()
	}
	index.Labs = filtered

	return &index, nil
}

// FindLabByID busca um laboratório pelo ID no index.yaml
func FindLabByID(id string, indexURL string) (*Lab, error) {
	index, err := GetLabsIndex(indexURL)
	if err != nil {
		return nil, err
	}

	for _, lab := range index.Labs {
		if lab.ID == id {
			return &lab, nil
		}
	}

	return nil, fmt.Errorf(common.Tr("laboratório com ID '%s' não encontrado no repositório"), id)
}

// DownloadLabYAML baixa o arquivo lab.yaml para um arquivo temporário
func DownloadLabYAML(url, digest string) (string, error) {
	data, err := fetch(url)
	if err != nil {
		return "", fmt.Errorf(common.Tr("erro ao baixar o arquivo lab.yaml: %w"), err)
	}
	if err := verifyDigest(data, digest); err != nil {
		return "", err
	}
	tempFile, err := os.CreateTemp("", "girus-lab-*.yaml")
	if err != nil {
		return "", fmt.Errorf(common.Tr("erro ao criar arquivo temporário: %w"), err)
	}
	defer tempFile.Close()
	if _, err := tempFile.Write(data); err != nil {
		os.Remove(tempFile.Name())
		return "", fmt.Errorf(common.Tr("erro ao salvar o arquivo lab.yaml: %w"), err)
	}
	return tempFile.Name(), nil
}

// FormatTags retorna as tags formatadas como string
func FormatTags(tags []string) string {
	if len(tags) == 0 {
		return common.Tr("Nenhuma")
	}
	return strings.Join(tags, ", ")
}
