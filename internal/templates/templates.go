package templates

import (
	"embed"
	"io/fs"
	"path"
	"path/filepath"
)

// ImageTag é a linha de versão das imagens do Girus que este CLI instala, a mesma
// das imagens dos laboratórios. O cluster do aluno roda a linha 1.0, e não o que
// estiver publicado como latest no dia.
const ImageTag = "1.0"

// Os manifestos são os mesmos em qualquer idioma do terminal. Cada laboratório é
// escrito em português e traz as traduções no próprio ConfigMap, nas chaves
// i18n.<idioma>: quem escolhe o texto é o backend, pelo idioma pedido em cada chamada.
//
//go:embed manifests/*.yaml
var ManifestFS embed.FS

const manifestDir = "manifests"

func GetManifest(name string) ([]byte, error) {
	// embed.FS sempre usa "/" como separador, independente do SO.
	// Usar path.Join (não filepath.Join) garante o caminho correto no Windows.
	return fs.ReadFile(ManifestFS, path.Join(manifestDir, name))
}

// ListManifests retorna uma lista de nomes de todos os arquivos YAML no diretório de manifests
func ListManifests() ([]string, error) {
	entries, err := fs.ReadDir(ManifestFS, manifestDir)
	if err != nil {
		return nil, err
	}

	var manifests []string
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".yaml" {
			manifests = append(manifests, entry.Name())
		}
	}

	return manifests, nil
}
