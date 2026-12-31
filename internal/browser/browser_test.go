package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Um código de uso único, como o backend entrega
const secret = "c0d1go-de_uso-unico-0123456789abcdefghijklm"

// stub troca o que fala com o sistema: as páginas vão para uma pasta do teste e
// nada é aberto de verdade. Devolve a pasta e o registro do que seria aberto.
func stub(t *testing.T) (root string, opened *[]string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "raiz")
	opened = &[]string{}
	oldAddress, oldPage, oldRoots := openAddress, openPage, roots
	openAddress = func(address string) error { *opened = append(*opened, "endereço "+address); return nil }
	openPage = func(path string) error { *opened = append(*opened, "página "+path); return nil }
	roots = func() []string { return []string{root} }
	t.Cleanup(func() { openAddress, openPage, roots = oldAddress, oldPage, oldRoots })
	return root, opened
}

func pages(t *testing.T, root string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(root, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAddress(t *testing.T) {
	for path, want := range map[string]string{
		"":                            "http://localhost:8000",
		"/":                           "http://localhost:8000",
		"/labs":                       "http://localhost:8000/labs",
		"/plantao":                    "http://localhost:8000/plantao",
		"/lab/linux-comandos-basicos": "http://localhost:8000/lab/linux-comandos-basicos",
		"/lab/kubernetes_1.30":        "http://localhost:8000/lab/kubernetes_1.30",
	} {
		if got, err := Address(path); err != nil || got != want {
			t.Errorf("%q: %q, erro %v", path, got, err)
		}
	}
	for _, path := range []string{
		"labs", "/labs/", "/outra", "/lab/", "/lab/x/y", "/lab/../labs", "/lab/x#k=1", "/lab/x?y=1", "/lab/x y",
		"/lab/-x", "/lab/X", "/lab/x\n", "/lab/x\"", "/lab/<script>", "/lab/%2e%2e", "//evil.example", "/@evil.example",
		"http://evil.example", "javascript:alert(1)", "/lab/" + strings.Repeat("a", 81), "/labs#k=x", "/#k=x",
	} {
		if got, err := Address(path); err == nil {
			t.Errorf("%q devia ser recusado, virou %q", path, got)
		}
	}
	if _, err := LabPath("linux-x"); err != nil {
		t.Error(err)
	}
	if _, err := LabPath("../x"); err == nil {
		t.Error("nome de lab com barra devia ser recusado")
	}
}

// Sem código (cluster sem token), o endereço abre direto, como sempre foi, e nada vai para o disco
func TestOpenWithoutCode(t *testing.T) {
	root, opened := stub(t)
	wrote, err := Open("/labs", "")
	if err != nil || wrote {
		t.Fatalf("wrote=%v erro=%v", wrote, err)
	}
	if len(*opened) != 1 || (*opened)[0] != "endereço http://localhost:8000/labs" {
		t.Errorf("aberto: %q", *opened)
	}
	if found := pages(t, root); len(found) != 0 {
		t.Errorf("sem código nada devia ser gravado: %q", found)
	}
}

// Com código, o que vai para a linha de comando do navegador é só o caminho de uma
// página local. O código fica dentro dela, em um arquivo que só o dono lê.
func TestOpenWithCodeWritesPrivatePage(t *testing.T) {
	root, opened := stub(t)
	wrote, err := Open("/lab/linux-x", secret)
	if err != nil || !wrote {
		t.Fatalf("wrote=%v erro=%v", wrote, err)
	}
	if len(*opened) != 1 || !strings.HasPrefix((*opened)[0], "página "+root+string(filepath.Separator)) {
		t.Fatalf("aberto: %q", *opened)
	}
	path := strings.TrimPrefix((*opened)[0], "página ")
	if strings.Contains((*opened)[0], secret) || strings.Contains(path, "localhost") {
		t.Errorf("o código ou o endereço foram para a linha de comando: %q", *opened)
	}
	if filepath.Base(path) != pageName || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), dirPrefix) || filepath.Dir(filepath.Dir(path)) != root {
		t.Errorf("caminho inesperado: %s", path)
	}

	if runtime.GOOS != "windows" {
		for name, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			info, err := os.Lstat(name)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != want {
				t.Errorf("%s: permissão %o, esperava %o", name, info.Mode().Perm(), want)
			}
		}
		if info, _ := os.Lstat(path); !info.Mode().IsRegular() {
			t.Errorf("a página devia ser um arquivo comum")
		}
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<script>location.replace("http://localhost:8000/lab/linux-x#c=` + secret + `");</script>`; !strings.Contains(string(content), want) {
		t.Errorf("a página devia só levar ao Girus com o código no fragmento:\n%s", content)
	}
	// Nada na página manda o código a outro lugar
	for _, forbidden := range []string{"?c=", "?code", "#k=", "fetch(", "XMLHttpRequest", "<img", "<a ", "<form", "https://", "src="} {
		if strings.Contains(string(content), forbidden) {
			t.Errorf("a página não devia ter %q:\n%s", forbidden, content)
		}
	}
	if strings.Count(string(content), "http://") != 1 || strings.Count(string(content), secret) != 1 {
		t.Errorf("a página devia ter um único endereço e o código uma única vez:\n%s", content)
	}

	// Duas aberturas não dividem a mesma pasta nem o mesmo arquivo
	if _, err := Open("/", secret); err != nil {
		t.Fatal(err)
	}
	if found := pages(t, root); len(found) != 2 {
		t.Errorf("páginas: %q", found)
	}
}

// O código vem do backend. Se viesse fora do formato esperado, não conseguiria fechar
// a tag script nem mudar o endereço
func TestPageEscapesCode(t *testing.T) {
	hostile := `"</script><script>alert(1)</script>&x=1#y z+w\` + "\n\u2028"
	content := string(page("http://localhost:8000", hostile))
	if strings.Count(content, "</script>") != 1 || strings.Count(content, "<script>") != 1 || strings.Contains(content, "alert(1)<") {
		t.Errorf("o código escapou da página:\n%s", content)
	}
	want := `location.replace("http://localhost:8000#c=%22%3C%2Fscript%3E%3Cscript%3Ealert%281%29%3C%2Fscript%3E%26x%3D1%23y%20z%2Bw%5C%0A%E2%80%A8");`
	if !strings.Contains(content, want) {
		t.Errorf("fragmento inesperado:\n%s", content)
	}
}

func TestOpenFailures(t *testing.T) {
	root, opened := stub(t)
	if _, err := Open("/lab/../x", secret); err == nil || len(*opened) != 0 || len(pages(t, root)) != 0 {
		t.Errorf("um caminho inválido não pode abrir nem gravar nada: %v %q", err, *opened)
	}
	// O navegador não abriu: a página não fica para trás
	openPage = func(string) error { return errors.New("sem navegador") }
	if wrote, err := Open("/", secret); err == nil || wrote {
		t.Errorf("a falha do navegador devia virar erro: wrote=%v", wrote)
	}
	if left, _ := filepath.Glob(filepath.Join(root, "*")); len(left) != 0 {
		t.Errorf("a página sobrou depois da falha: %q", left)
	}
	// Sem pasta onde gravar, o erro não leva o código
	roots = func() []string { return []string{filepath.Join(root, "arquivo", "x")} }
	if err := os.WriteFile(filepath.Join(root, "arquivo"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open("/", secret); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("erro inesperado: %v", err)
	}
}

func TestSweepRemovesOnlyOldPages(t *testing.T) {
	root, _ := stub(t)
	for range 2 {
		if _, err := Open("/", secret); err != nil {
			t.Fatal(err)
		}
	}
	found := pages(t, root)
	old, fresh := filepath.Dir(found[0]), filepath.Dir(found[1])
	past := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	// O que não é do Girus fica como está, mesmo antigo e com nome parecido
	mine := filepath.Join(root, dirPrefix+"minhas-notas")
	other := filepath.Join(root, "outra-pasta")
	for _, dir := range []string{mine, other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "notas.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(other, pageName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Um atalho com o nome de uma pasta de abertura não é seguido
	target := filepath.Join(t.TempDir(), "alvo")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, pageName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	linked := runtime.GOOS != "windows" && os.Symlink(target, filepath.Join(root, dirPrefix+"atalho")) == nil
	for _, dir := range []string{mine, other, target} {
		if err := os.Chtimes(dir, past, past); err != nil {
			t.Fatal(err)
		}
	}

	Sweep(time.Minute)

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("a página antiga devia ter sido apagada com a pasta: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fresh, pageName)); err != nil {
		t.Errorf("a página recente devia continuar: %v", err)
	}
	for _, kept := range []string{filepath.Join(mine, "notas.txt"), filepath.Join(other, "notas.txt"), filepath.Join(other, pageName)} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s não é do Girus e foi apagado: %v", kept, err)
		}
	}
	if linked {
		if _, err := os.Stat(filepath.Join(target, pageName)); err != nil {
			t.Errorf("o atalho foi seguido: %v", err)
		}
	}

	Sweep(0)
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Errorf("com idade zero tudo o que é do Girus sai: %v", err)
	}
}

func TestPageRoots(t *testing.T) {
	found := pageRoots()
	if len(found) == 0 {
		t.Skip("máquina sem pasta pessoal nem de cache")
	}
	// Nunca a pasta temporária do sistema, que no Linux é dividida entre os usuários
	for _, root := range found {
		if !filepath.IsAbs(root) || root == filepath.Clean(os.TempDir()) {
			t.Errorf("pasta inesperada: %s", root)
		}
	}
}
