package repo

import (
	"fmt"
	"github.com/badtuxx/girus-cli/internal/common"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LabManager gerencia os laboratórios
type LabManager struct {
	repoManager *RepositoryManager
	cachePath   string
}

// NewLabManager cria uma nova instância do gerenciador de laboratórios
func NewLabManager(repoManager *RepositoryManager) (*LabManager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao obter diretório home: %v"), err)
	}

	cachePath := filepath.Join(homeDir, ".girus", "cache")
	if err := os.MkdirAll(cachePath, 0755); err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao criar diretório de cache: %v"), err)
	}

	return &LabManager{
		repoManager: repoManager,
		cachePath:   cachePath,
	}, nil
}

// GetLab obtém um laboratório específico
func (lm *LabManager) GetLab(repoName, labName, version string) (*LabEntry, error) {
	repo, err := lm.repoManager.GetRepository(repoName)
	if err != nil {
		return nil, err
	}

	index, err := lm.getIndex(repo)
	if err != nil {
		return nil, err
	}

	// Procura o laboratório pelo ID
	for _, lab := range index.Labs {
		if lab.ID == labName {
			// Se a versão não for especificada, retorna o laboratório encontrado
			if version == "" {
				return &lab, nil
			}

			// Procura a versão específica
			if lab.Version == version {
				return &lab, nil
			}
		}
	}

	return nil, fmt.Errorf(common.Tr("laboratório '%s' não encontrado no repositório '%s'"), labName, repoName)
}

// DownloadLab baixa um laboratório específico para o cache e retorna o caminho do arquivo
func (lm *LabManager) DownloadLab(repoName, labName, version string) (string, error) {
	lab, err := lm.GetLab(repoName, labName, version)
	if err != nil {
		return "", err
	}

	// Os nomes vêm do índice remoto: não podem apontar para fora do cache
	for _, part := range []string{repoName, labName, lab.Version} {
		if part == ".." || strings.ContainsAny(part, `/\`) {
			return "", fmt.Errorf(common.Tr("nome ou versão de laboratório inválido: %q"), part)
		}
	}

	// Cria o diretório do laboratório
	labPath := filepath.Join(lm.cachePath, repoName, labName, lab.Version)
	if err := os.MkdirAll(labPath, 0755); err != nil {
		return "", fmt.Errorf(common.Tr("erro ao criar diretório do laboratório: %v"), err)
	}

	// Baixa o arquivo do laboratório, só por HTTPS, e confere o sha256 do índice
	data, err := fetch(lab.URL)
	if err != nil {
		return "", fmt.Errorf(common.Tr("erro ao baixar laboratório: %v"), err)
	}
	if err := verifyDigest(data, lab.Digest); err != nil {
		return "", err
	}
	labFile := filepath.Join(labPath, "lab.yaml")
	if err := os.WriteFile(labFile, data, 0o600); err != nil {
		return "", fmt.Errorf(common.Tr("erro ao salvar laboratório: %v"), err)
	}

	return labFile, nil
}

// getIndex obtém o índice de um repositório
func (lm *LabManager) getIndex(repo Repository) (*Index, error) {
	// Tenta obter do cache primeiro
	cacheFile := filepath.Join(lm.cachePath, repo.Name, "index.yaml")
	fmt.Printf(common.Tr("Verificando cache em: %s\n"), cacheFile)

	// Verifica se o arquivo de cache existe e não está expirado
	if info, err := os.Stat(cacheFile); err == nil {
		// Verifica se o arquivo tem menos de 7 dias
		if time.Since(info.ModTime()) < 7*24*time.Hour {
			fmt.Println(common.Tr("Usando índice do cache"))
			data, err := os.ReadFile(cacheFile)
			if err == nil {
				var index Index
				if err := yaml.Unmarshal(data, &index); err == nil {
					for i := range index.Labs {
						index.Labs[i].clean()
					}
					return &index, nil
				}
			}
		} else {
			fmt.Println(common.Tr("Cache expirado, baixando novo índice"))
		}
	}

	// Se não estiver em cache ou estiver expirado, baixa do repositório
	indexURL := fmt.Sprintf("%s/index.yaml", repo.URL)
	fmt.Printf(common.Tr("Buscando índice em: %s\n"), indexURL)
	data, err := fetch(indexURL)
	if err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao acessar índice do repositório: %v"), err)
	}

	var index Index
	if err := yaml.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao decodificar índice do repositório: %v"), err)
	}
	for i := range index.Labs {
		index.Labs[i].clean()
	}

	// Salva no cache
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0755); err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao criar diretório de cache: %v"), err)
	}

	if err := os.WriteFile(cacheFile, data, 0644); err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao salvar índice em cache: %v"), err)
	}

	return &index, nil
}
