package helpers

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A página local só é aceita pelo caminho completo de um arquivo .html comum. O teste
// confere só a validação, que não abre nada: nenhum navegador é chamado aqui.
func TestLocalPageAddress(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "abrir.html")
	text := filepath.Join(dir, "notas.txt")
	for _, file := range []string{page, text} {
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := filepath.Join(dir, "pasta.html")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	address, err := localPageAddress(page)
	if err != nil || !strings.HasPrefix(address, "file:///") || !strings.HasSuffix(address, "/abrir.html") || strings.ContainsAny(address, "#? ") {
		t.Errorf("endereço da página: %q, erro %v", address, err)
	}

	refused := []string{
		"", "abrir.html", "./abrir.html", "http://localhost:8000", "https://exemplo.test/x.html", "file://" + page,
		"--ajuda.html", text, folder, filepath.Join(dir, "nao-existe.html"), dir + "/pasta.html/../abrir.html",
		page + "#k=x", page + "?x.html",
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "atalho.html")
		if err := os.Symlink(page, link); err == nil {
			refused = append(refused, link)
		}
	}
	for _, path := range refused {
		if address, err := localPageAddress(path); err == nil {
			t.Errorf("%q devia ser recusado, virou %q", path, address)
		}
	}
}
