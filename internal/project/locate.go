package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/badtuxx/girus-cli/internal/common"
)

// Target é o capítulo escolhido e a pasta em que está o código dele
type Target struct {
	Project Project
	Chapter Chapter
	Folder  string
}

// Locate descobre que capítulo rodar e em que pasta. Sem id, o capítulo é o que tem o
// nome da pasta, ou o da pasta mãe. folder vazio é a pasta atual.
func Locate(projects []Project, id, slug, folder string) (*Target, error) {
	if len(projects) == 0 {
		return nil, errors.New(common.Tr("nenhum projeto instalado. Instale um com: girus mesa install -f pacote.yaml"))
	}
	chosen := folder != ""
	base, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(base); err != nil || !info.IsDir() {
		return nil, fmt.Errorf(common.Tr("a pasta %s não existe"), base)
	}
	if slug != "" {
		var only []Project
		for _, project := range projects {
			if project.Slug == slug {
				only = []Project{project}
			}
		}
		if only == nil {
			return nil, fmt.Errorf(common.Tr("o projeto %s não está instalado. Veja os que estão com: girus mesa projects"), slug)
		}
		projects = only
	}
	parent := filepath.Dir(base)
	if id == "" {
		for _, candidate := range []string{base, parent} {
			target, err := find(projects, filepath.Base(candidate))
			if err != nil {
				return nil, err
			}
			if target != nil {
				target.Folder = candidate
				return target, nil
			}
		}
		return nil, fmt.Errorf(common.Tr("nenhum capítulo tem o nome da pasta %s. Entre na pasta do capítulo ou diga qual é, como em: girus mesa verify %s"),
			filepath.Base(base), projects[0].firstChapter())
	}
	target, err := find(projects, id)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, fmt.Errorf(common.Tr("o capítulo %s não está instalado. Veja os que estão com: girus mesa projects"), id)
	}
	// Com o capítulo dito, a pasta dele pode ser a mãe ou estar logo abaixo. Uma pasta
	// pedida com --path é usada como veio.
	target.Folder = base
	if !chosen && filepath.Base(base) != id {
		inside := filepath.Join(base, id)
		if filepath.Base(parent) == id {
			target.Folder = parent
		} else if info, err := os.Stat(inside); err == nil && info.IsDir() {
			target.Folder = inside
		}
	}
	return target, nil
}

func (p *Project) firstChapter() string {
	if len(p.Chapters) == 0 {
		return "fase-1-cap-01"
	}
	return p.Chapters[0].ID
}

// find procura o capítulo em todos os projetos. O mesmo id em mais de um é ambíguo.
func find(projects []Project, id string) (*Target, error) {
	var target *Target
	var slugs []string
	for _, project := range projects {
		if chapter, ok := project.Chapter(id); ok {
			target = &Target{Project: project, Chapter: chapter}
			slugs = append(slugs, project.Slug)
		}
	}
	if len(slugs) > 1 {
		return nil, fmt.Errorf(common.Tr("o capítulo %s existe em mais de um projeto (%s). Escolha um com --project"), id, strings.Join(slugs, ", "))
	}
	return target, nil
}
