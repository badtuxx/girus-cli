package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/badtuxx/girus-cli/internal/common"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Laboratórios rodam comandos no cluster do aluno com privilégios. Por isso o que
// vem de um repositório só entra por HTTPS, com tamanho limitado, e com o sha256
// conferido quando o índice traz um.

const (
	maxDownload   = 1 << 20
	officialLabs  = "https://raw.githubusercontent.com/badtuxx/girus-labs/"
	officialIndex = "https://raw.githubusercontent.com/badtuxx/girus-labs/main"
)

// Official diz se o endereço é do repositório oficial de laboratórios do Girus
func Official(address string) bool {
	return address == officialIndex || strings.HasPrefix(address, officialLabs)
}

// CheckSource recusa endereços que não sejam HTTPS. HTTP só vale para a própria
// máquina, e file:// para arquivos locais.
func CheckSource(address string) error {
	if strings.HasPrefix(address, "file://") {
		return nil
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf(common.Tr("endereço inválido: %q"), address)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	if ip := net.ParseIP(host); parsed.Scheme == "http" && (host == "localhost" || (ip != nil && ip.IsLoopback())) {
		return nil
	}
	return fmt.Errorf(common.Tr("o endereço precisa usar https: %q"), address)
}

var sourceClient = &http.Client{
	Timeout: 30 * time.Second,
	// Um redirecionamento não pode rebaixar o download para HTTP
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New(common.Tr("redirecionamentos demais"))
		}
		return CheckSource(req.URL.String())
	},
}

// fetch baixa um arquivo pequeno de um endereço permitido
func fetch(address string) ([]byte, error) {
	if err := CheckSource(address); err != nil {
		return nil, err
	}
	if strings.HasPrefix(address, "file://") {
		return os.ReadFile(strings.TrimPrefix(address, "file://"))
	}
	resp, err := sourceClient.Get(address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(common.Tr("o servidor respondeu %d"), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, errors.New(common.Tr("o arquivo passa de 1 MiB"))
	}
	return data, nil
}

// verifyDigest confere o sha256 que o índice declara para o laboratório
func verifyDigest(data []byte, digest string) error {
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(digest)), "sha256:")
	if want == "" {
		return nil
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf(common.Tr("o laboratório baixado não confere com o sha256 do índice (esperado %s, recebido %s)"), want, got)
	}
	return nil
}

// cleanText tira dos campos de um índice o que poderia comandar o terminal: eles vêm
// de um repositório de terceiros e são impressos em listas
func cleanText(text string, limit int) string { return common.Clean(text, limit) }

func (e *LabEntry) clean() {
	e.ID, e.Title, e.Description = cleanText(e.ID, 120), cleanText(e.Title, 200), cleanText(e.Description, 600)
	e.Version, e.Duration = cleanText(e.Version, 40), cleanText(e.Duration, 40)
	for i := range e.Tags {
		e.Tags[i] = cleanText(e.Tags[i], 40)
	}
}

func (l *Lab) clean() {
	l.ID, l.Title, l.Description = cleanText(l.ID, 120), cleanText(l.Title, 200), cleanText(l.Description, 600)
	l.Version, l.Duration = cleanText(l.Version, 40), cleanText(l.Duration, 40)
	for i := range l.Tags {
		l.Tags[i] = cleanText(l.Tags[i], 40)
	}
}
