package repo

import (
	"encoding/json"
	"fmt"
	"github.com/badtuxx/girus-cli/internal/common"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"strings"
)

// Repository representa um repositório de laboratórios
type Repository struct {
	Name        string `yaml:"name"`
	URL         string `yaml:"url"`
	Description string `yaml:"description"`
	Version     string `yaml:"version"`
}

// Index representa o arquivo de índice de um repositório
type Index struct {
	APIVersion string     `yaml:"apiVersion"`
	Generated  string     `yaml:"generated"`
	Labs       []LabEntry `yaml:"labs"`
}

// LabEntry representa um laboratório no índice
type LabEntry struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	Version     string   `yaml:"version"`
	Duration    string   `yaml:"duration"`
	Tags        []string `yaml:"tags"`
	URL         string   `yaml:"url"`
	// Digest é o sha256 do arquivo do laboratório. Quando existe, é conferido.
	Digest string `yaml:"digest"`
}

// RepositoryManager gerencia os repositórios de laboratórios
type RepositoryManager struct {
	configPath string
	repos      map[string]Repository
}

// NewRepositoryManager cria uma nova instância do gerenciador de repositórios
func NewRepositoryManager() (*RepositoryManager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao obter diretório home: %v"), err)
	}

	configPath := filepath.Join(homeDir, ".girus", "repositories.json")
	rm := &RepositoryManager{
		configPath: configPath,
		repos:      make(map[string]Repository),
	}

	// Carrega repositórios existentes
	if err := rm.loadRepositories(); err != nil {
		return nil, err
	}

	// Se não houver repositórios configurados, adiciona o repositório oficial
	if len(rm.repos) == 0 {
		defaultRepo := Repository{
			Name:        "girus-labs",
			URL:         "https://raw.githubusercontent.com/badtuxx/girus-labs/main",
			Description: common.Tr("Repositório oficial de labs do GIRUS"),
			Version:     "v1",
		}
		rm.repos[defaultRepo.Name] = defaultRepo
		if err := rm.saveRepositories(); err != nil {
			return nil, fmt.Errorf(common.Tr("erro ao salvar repositório padrão: %v"), err)
		}
	}

	return rm, nil
}

// AddRepository adiciona um novo repositório
func (rm *RepositoryManager) AddRepository(name, url, description string) error {
	// Verifica se o repositório já existe
	if _, exists := rm.repos[name]; exists {
		return fmt.Errorf(common.Tr("repositório '%s' já existe"), name)
	}

	// Valida o repositório
	if err := rm.validateRepository(url); err != nil {
		return fmt.Errorf(common.Tr("repositório inválido: %v"), err)
	}

	// Adiciona o repositório
	rm.repos[name] = Repository{
		Name:        name,
		URL:         url,
		Description: description,
		Version:     "v1",
	}

	// Salva as alterações
	return rm.saveRepositories()
}

// RemoveRepository remove um repositório
func (rm *RepositoryManager) RemoveRepository(name string) error {
	if _, exists := rm.repos[name]; !exists {
		return fmt.Errorf(common.Tr("repositório '%s' não encontrado"), name)
	}

	delete(rm.repos, name)
	return rm.saveRepositories()
}

// ListRepositories lista todos os repositórios
func (rm *RepositoryManager) ListRepositories() []Repository {
	repos := make([]Repository, 0, len(rm.repos))
	for _, repo := range rm.repos {
		repos = append(repos, repo)
	}
	return repos
}

// GetRepository obtém um repositório específico
func (rm *RepositoryManager) GetRepository(name string) (Repository, error) {
	repo, exists := rm.repos[name]
	if !exists {
		return Repository{}, fmt.Errorf(common.Tr("repositório '%s' não encontrado"), name)
	}
	return repo, nil
}

// UpdateRepository atualiza um repositório existente
func (rm *RepositoryManager) UpdateRepository(name, url, description string) error {
	if _, exists := rm.repos[name]; !exists {
		return fmt.Errorf(common.Tr("repositório '%s' não encontrado"), name)
	}

	// Valida o repositório
	if err := rm.validateRepository(url); err != nil {
		return fmt.Errorf(common.Tr("repositório inválido: %v"), err)
	}

	rm.repos[name] = Repository{
		Name:        name,
		URL:         url,
		Description: description,
		Version:     "v1",
	}

	return rm.saveRepositories()
}

// loadRepositories carrega os repositórios do arquivo de configuração
func (rm *RepositoryManager) loadRepositories() error {
	// Cria o diretório se não existir
	dir := filepath.Dir(rm.configPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf(common.Tr("erro ao criar diretório de configuração: %v"), err)
	}

	// Verifica se o arquivo existe
	if _, err := os.Stat(rm.configPath); os.IsNotExist(err) {
		return nil
	}

	// Lê o arquivo
	data, err := os.ReadFile(rm.configPath)
	if err != nil {
		return fmt.Errorf(common.Tr("erro ao ler arquivo de configuração: %v"), err)
	}

	// Decodifica o JSON
	if err := json.Unmarshal(data, &rm.repos); err != nil {
		return fmt.Errorf(common.Tr("erro ao decodificar arquivo de configuração: %v"), err)
	}

	return nil
}

// saveRepositories salva os repositórios no arquivo de configuração
func (rm *RepositoryManager) saveRepositories() error {
	// Codifica para JSON
	data, err := json.MarshalIndent(rm.repos, "", "  ")
	if err != nil {
		return fmt.Errorf(common.Tr("erro ao codificar configuração: %v"), err)
	}

	// Salva no arquivo
	if err := os.WriteFile(rm.configPath, data, 0o600); err != nil {
		return fmt.Errorf(common.Tr("erro ao salvar arquivo de configuração: %v"), err)
	}

	return nil
}

// validateRepository valida se um repositório é acessível e válido
func (rm *RepositoryManager) validateRepository(url string) error {
	_, err := fetchAndParseIndex(url)
	if err != nil {
		return fmt.Errorf(common.Tr("falha ao validar repositório: %v"), err)
	}
	return nil
}

// fetchAndParseIndex baixa e parseia o arquivo index.yaml de um repositório
func fetchAndParseIndex(url string) (*Index, error) {
	address := url
	if !strings.HasPrefix(url, "file://") {
		address = fmt.Sprintf("%s/index.yaml", url)
	}
	data, err := fetch(address)
	if err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao acessar repositório: %v"), err)
	}
	var index Index
	if err := yaml.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf(common.Tr("erro ao decodificar índice: %v"), err)
	}
	for i := range index.Labs {
		index.Labs[i].clean()
	}
	return &index, nil
}

// ListLabs lista todos os laboratórios disponíveis em todos os repositórios
func (lm *LabManager) ListLabs() (map[string][]LabEntry, error) {
	allLabs := make(map[string][]LabEntry)

	for _, repo := range lm.repoManager.ListRepositories() {
		index, err := lm.getIndex(repo)
		if err != nil {
			return nil, fmt.Errorf(common.Tr("erro ao obter índice do repositório %s: %v"), repo.Name, err)
		}

		allLabs[repo.Name] = index.Labs
	}

	return allLabs, nil
}
