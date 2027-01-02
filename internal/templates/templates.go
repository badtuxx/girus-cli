package templates

import (
	"embed"
	"io/fs"
	"path"
	"path/filepath"
)

// BackendImage e FrontendImage são as imagens do Girus que este CLI instala. O cluster
// do aluno roda estas versões, e não o que estiver publicado como latest no dia. Uma tag
// publicada não muda de conteúdo: imagem nova sai com tag nova. O backend 1.0.0 trouxe o
// juiz de projetos; o 1.0.1 e o frontend 1.0.0, a tela de projetos.
const (
	BackendImage  = "linuxtips/girus-backend:1.0.1"
	FrontendImage = "linuxtips/girus-frontend:1.0.0"
)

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
