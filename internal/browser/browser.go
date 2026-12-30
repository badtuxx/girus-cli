// Package browser abre o Girus no navegador do aluno, já autenticado quando o
// cluster tem token. O que vai para o navegador é um código de uso único, pedido ao
// backend: o token do cluster nunca sai do girus.
package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/helpers"
)

// Frontend é onde a interface do Girus atende na máquina do aluno
const Frontend = "http://localhost:8000"

// PageLife é quanto tempo a página de abertura fica no disco. Precisa dar tempo de
// um navegador fechado abrir em uma máquina lenta.
const PageLife = 30 * time.Second

const (
	dirPrefix = "girus-abrir-"
	pageName  = "abrir.html"
)

// labName é o formato de nome de laboratório. O nome vai para o endereço que o
// navegador abre.
var labName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

// Os caminhos da interface que o CLI abre. Nada além deles entra no endereço.
var screens = map[string]bool{"/": true, "/labs": true, "/plantao": true, "/sandbox": true}

// LabPath devolve o caminho da tela de um laboratório
func LabPath(name string) (string, error) {
	if !labName.MatchString(name) {
		return "", fmt.Errorf(common.Tr("nome de laboratório inválido: %q"), name)
	}
	return "/lab/" + name, nil
}

// Address monta o endereço do Girus para um caminho da interface
func Address(path string) (string, error) {
	if path == "" {
		path = "/"
	}
	if lab, ok := strings.CutPrefix(path, "/lab/"); ok {
		if _, err := LabPath(lab); err != nil {
			return "", err
		}
	} else if !screens[path] {
		return "", fmt.Errorf(common.Tr("caminho que não é uma tela do Girus: %q"), path)
	}
	return Frontend + strings.TrimSuffix(path, "/"), nil
}

// As funções que falam com o sistema são variáveis para os testes não abrirem nada
var (
	openAddress = helpers.OpenBrowser
	openPage    = helpers.OpenLocalPage
	roots       = pageRoots
)

// pageRoots devolve as pastas em que a página de abertura pode ser gravada, na ordem
// de preferência. No Linux a primeira é a pasta pessoal: navegadores instalados por
// snap não leem pastas ocultas nem /tmp, e a pasta criada ali some em instantes.
func pageRoots() []string {
	var found []string
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "linux" {
		found = append(found, home)
	}
	if cache, err := os.UserCacheDir(); err == nil {
		found = append(found, filepath.Join(cache, "girus"))
	}
	return found
}

// pageLanguages é o atributo lang da página de abertura em cada idioma do terminal
var pageLanguages = map[string]string{"pt": "pt-BR", "es": "es", "en": "en", "fr": "fr", "zh": "zh-CN"}

// page é o HTML que leva o navegador ao Girus com o código de uso único no fragmento
// do endereço. O fragmento não é enviado ao servidor nem a outros sites: quem o lê é
// a interface do Girus, que o troca pela sessão e o tira da barra de endereços.
func page(address, code string) []byte {
	target := address + "#c=" + strings.ReplaceAll(url.QueryEscape(code), "+", "%20")
	// O JSON do Go escapa <, > e &: o endereço não fecha a tag script
	quoted, _ := json.Marshal(target)
	return []byte(`<!doctype html>
<html lang="` + pageLanguages[common.Lang()] + `">
<head>
<meta charset="utf-8">
<meta name="referrer" content="no-referrer">
<title>Girus</title>
</head>
<body>
<p>` + html.EscapeString(common.Tr("Abrindo o Girus...")) + `</p>
<script>location.replace(` + string(quoted) + `);</script>
</body>
</html>
`)
}

// writePage grava a página em uma pasta nova, que só o próprio usuário abre (0700),
// em um arquivo que só ele lê (0600). Devolve o caminho do arquivo.
func writePage(address, code string) (string, error) {
	var last error = errors.New(common.Tr("nenhuma pasta disponível"))
	for _, root := range roots() {
		if err := os.MkdirAll(root, 0o700); err != nil {
			last = err
			continue
		}
		dir, err := os.MkdirTemp(root, dirPrefix)
		if err != nil {
			last = err
			continue
		}
		path := filepath.Join(dir, pageName)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, err = file.Write(page(address, code))
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}
		if err != nil {
			remove(dir)
			last = err
			continue
		}
		return path, nil
	}
	return "", fmt.Errorf(common.Tr("não foi possível gravar a página de abertura: %v"), last)
}

// remove apaga a página de uma pasta de abertura e a pasta, se ficar vazia. Nunca
// apaga outra coisa: a pasta pode estar na pasta pessoal do aluno.
func remove(dir string) {
	_ = os.Remove(filepath.Join(dir, pageName))
	_ = os.Remove(dir)
}

// Sweep apaga as páginas de abertura gravadas há mais de age. Roda alguns segundos
// depois de cada abertura e no começo de cada execução do girus, para o caso de
// alguma ter sobrado.
func Sweep(age time.Duration) {
	for _, root := range roots() {
		dirs, _ := filepath.Glob(filepath.Join(root, dirPrefix+"*"))
		for _, dir := range dirs {
			info, err := os.Lstat(dir)
			if err != nil || !info.IsDir() || time.Since(info.ModTime()) < age {
				continue
			}
			remove(dir)
		}
	}
}

// Open abre o Girus no navegador, no caminho pedido. Com um código de acesso, o
// endereço não vai para a linha de comando do navegador, que outros usuários da
// máquina conseguem ver: vai dentro de uma página local, apagada em seguida por
// Sweep. Devolve true quando gravou essa página.
func Open(path, code string) (wrotePage bool, err error) {
	address, err := Address(path)
	if err != nil {
		return false, err
	}
	if code == "" {
		return false, openAddress(address)
	}
	file, err := writePage(address, code)
	if err != nil {
		return false, err
	}
	if err := openPage(file); err != nil {
		remove(filepath.Dir(file))
		return false, err
	}
	return true, nil
}
