package project

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/badtuxx/girus-cli/internal/common"
)

// storeFolder é onde ficam as cópias locais dos resultados, ~/.girus/projetos
func storeFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".girus", "projetos"), nil
}

// Save guarda uma cópia do resultado em ~/.girus/projetos/<slug>/<capítulo>/<id>.json,
// que só o dono lê, e devolve o caminho.
func Save(run *Run) (string, error) {
	// Os nomes viram caminho: só o formato do contrato passa
	if !slugFormat.MatchString(run.Project) || !slugFormat.MatchString(run.Chapter) || !slugFormat.MatchString(run.ID) {
		return "", errors.New(common.Tr("o Girus devolveu um resultado com nomes inválidos"))
	}
	root, err := storeFolder()
	if err != nil {
		return "", err
	}
	folder := filepath.Join(root, run.Project, run.Chapter)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	content, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return "", err
	}
	// CreateTemp já cria com 0600, e a troca é de uma vez: nunca fica pela metade
	temp, err := os.CreateTemp(folder, ".run-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(append(content, '\n'))
	if err := errors.Join(err, temp.Close()); err != nil {
		return "", err
	}
	file := filepath.Join(folder, run.ID+".json")
	return file, os.Rename(temp.Name(), file)
}

// Saved lista as cópias locais, da mais nova para a mais antiga
func Saved(slug, chapter string) ([]Run, error) {
	root, err := storeFolder()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(root, "*", "*", "*.json"))
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, file := range files {
		raw, err := os.ReadFile(file)
		var run Run
		if err != nil || json.Unmarshal(common.CleanJSON(raw), &run) != nil {
			continue
		}
		if (slug == "" || run.Project == slug) && (chapter == "" || run.Chapter == chapter) {
			run.Log = nil
			runs = append(runs, run)
		}
	}
	slices.SortFunc(runs, func(a, b Run) int { return strings.Compare(b.StartedAt, a.StartedAt) })
	return runs, nil
}
