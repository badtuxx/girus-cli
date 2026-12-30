package common

import (
	"errors"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config é o que o girus guarda em ~/.girus/config.yaml
type Config struct {
	// Language é o idioma escolhido pelo aluno; vazio quando ele não escolheu
	Language string `yaml:"language"`
	// LanguageHintShown diz que a dica de trocar de idioma já foi mostrada uma vez
	LanguageHintShown bool `yaml:"language_hint_shown"`
}

var configPath string

// ConfigPath devolve o caminho do arquivo de configuração, ~/.girus/config.yaml
func ConfigPath() (string, error) {
	if configPath != "" {
		return configPath, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".girus", "config.yaml"), nil
}

// LoadConfig lê o arquivo de configuração padrão ~/.girus/config.yaml. Sem arquivo,
// ou com um arquivo ilegível, devolve a configuração vazia.
func LoadConfig() *Config {
	cfg := &Config{}
	path, err := ConfigPath()
	if err != nil {
		return cfg
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return &Config{}
	}
	return cfg
}

// updateConfig muda chaves do arquivo de configuração e preserva as que o girus não
// conhece. O arquivo é trocado de uma vez, para nunca ficar pela metade.
func updateConfig(change func(values map[string]any)) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	values := map[string]any{}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && yaml.Unmarshal(data, &values) != nil {
		// Um arquivo ilegível não é lido por LoadConfig: é reescrito só com o que muda
		values = map[string]any{}
	}
	if values == nil {
		values = map[string]any{}
	}
	change(values)
	out, err := yaml.Marshal(values)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(out); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// SaveLanguage grava o idioma escolhido no arquivo de configuração
func SaveLanguage(lang string) error {
	return updateConfig(func(values map[string]any) { values["language"] = lang })
}

// MarkLanguageHintShown grava que a dica de idioma já foi mostrada
func MarkLanguageHintShown() error {
	return updateConfig(func(values map[string]any) { values["language_hint_shown"] = true })
}
