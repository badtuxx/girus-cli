package project

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, root, name, target string) {
	t.Helper()
	if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(name))); err != nil {
		t.Skipf("sem links nesta máquina: %v", err)
	}
}

func runGit(t *testing.T, folder string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=teste", "-c", "user.email=teste@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// contents lê o tar: arquivo com o conteúdo, link com "-> destino", pasta com "/"
func contents(t *testing.T, s *Snapshot) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(s.File)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if s.SHA256 != hex.EncodeToString(sum[:]) || s.Bytes != int64(len(raw)) {
		t.Error("o sha256 ou o tamanho não são os do tar")
	}
	files := map[string]string{}
	reader := tar.NewReader(strings.NewReader(string(raw)))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		// O tar do BusyBox não lê nomes em cabeçalhos PAX
		if header.Format != tar.FormatGNU {
			t.Errorf("%s: formato %v", header.Name, header.Format)
		}
		content, _ := io.ReadAll(reader)
		switch header.Typeflag {
		case tar.TypeDir:
			files[header.Name] = "/"
		case tar.TypeSymlink:
			files[header.Name] = "-> " + header.Linkname
		default:
			files[header.Name] = string(content)
		}
	}
}

func names(files map[string]string) []string { return slices.Sorted(maps.Keys(files)) }

func take(t *testing.T, folder string, chapter Chapter) *Snapshot {
	t.Helper()
	s, err := Take(t.Context(), folder, chapter)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

var chapterOne = Chapter{ID: "fase-3-cap-01", Timeout: 480}

func TestSnapshotOfARepository(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "core.longpaths", "true") // no Windows, o git para em 260 caracteres
	const chapter = "projetos/docker/fase-3-cap-01"
	long := "pasta com espaço/" + strings.Repeat("nome-comprido-", 12) + "açaí.txt"
	write(t, root, ".gitignore", "*.log\nnode_modules/\n")
	write(t, root, "segredo.txt", "fora do capítulo")
	write(t, root, "compartilhado/base.env", "A=1")
	write(t, root, chapter+"/Dockerfile", "FROM alpine")
	write(t, root, chapter+"/apagado.txt", "x")
	write(t, root, chapter+"/"+long, "olá")
	write(t, root, chapter+"/build.log", "ignorado")
	write(t, root, chapter+"/node_modules/a.js", "ignorado")
	write(t, root, chapter+"/run.sh", "#!/bin/sh")
	if err := os.Chmod(filepath.Join(root, chapter, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, root, chapter+"/atalho", "Dockerfile")
	link(t, root, chapter+"/comum", "../../../compartilhado")
	link(t, root, chapter+"/vizinho", "../../../segredo.txt")
	link(t, root, chapter+"/absoluto", "/etc/hosts")
	link(t, root, chapter+"/config", "../../../.git/config")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-qm", "inicial")
	if err := os.Remove(filepath.Join(root, chapter, "apagado.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, root, chapter+"/novo.txt", "sem commit")

	in := chapterOne
	in.Include = []string{"compartilhado", "nao-existe"}
	s := take(t, filepath.Join(root, chapter), in)
	files := contents(t, s)
	want := []string{"compartilhado/base.env", chapter + "/", chapter + "/Dockerfile", chapter + "/atalho", chapter + "/comum",
		chapter + "/novo.txt", chapter + "/" + long, chapter + "/run.sh"}
	slices.Sort(want)
	if got := names(files); !slices.Equal(got, want) {
		t.Errorf("arquivos no tar:\n%s\nesperava:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if files[chapter+"/"+long] != "olá" || files[chapter+"/atalho"] != "-> Dockerfile" {
		t.Error("conteúdo ou link errado")
	}
	if s.Path != chapter || !s.Repository || !s.Dirty || s.CommitSHA != runGit(t, root, "rev-parse", "HEAD") || s.Files != 5 {
		t.Errorf("dados do snapshot: %+v", s)
	}
	if !slices.Equal(s.Missing, []string{"nao-existe"}) {
		t.Errorf("includes sem nada: %q", s.Missing)
	}
	if want := []string{chapter + "/absoluto", chapter + "/config", chapter + "/vizinho"}; !slices.Equal(s.Skipped, want) {
		t.Errorf("links recusados: %q", s.Skipped)
	}
	// O mesmo código dá o mesmo sha256, e com tudo no commit não há alteração pendente
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-qm", "tudo")
	again := take(t, filepath.Join(root, chapter), in)
	if again.SHA256 != s.SHA256 || again.Dirty {
		t.Errorf("o snapshot devia ser igual e sem alteração: %+v", again)
	}
	file := s.File
	s.Close()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("o tar temporário devia ser apagado")
	}
}

// O disco do Windows não guarda o bit de execução: sem o do git, um run.sh chegaria ao
// juiz sem poder ser executado, e o ensaio reprovaria o que a MESA aprova
func TestSnapshotTakesModesFromGit(t *testing.T) {
	old := diskKeepsModes
	diskKeepsModes = false
	defer func() { diskKeepsModes = old }()
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	write(t, root, "cap/meu run.sh", "#!/bin/sh")
	write(t, root, "cap/app.py", "print()")
	runGit(t, root, "add", ".")
	runGit(t, root, "update-index", "--chmod=+x", "cap/meu run.sh")
	s := take(t, filepath.Join(root, "cap"), chapterOne)
	file, err := os.Open(s.File)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	modes := map[string]int64{}
	for reader := tar.NewReader(file); ; {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		modes[header.Name] = header.Mode
	}
	if modes["cap/meu run.sh"] != 0o755 || modes["cap/app.py"] != 0o644 {
		t.Errorf("modos no tar: %v", modes)
	}
}

// Uma pasta do git trocada por um link para fora não leva o que há do outro lado, e um
// link que só parece ficar dentro também não passa
func TestSnapshotDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "chave.pem", "SEGREDO")
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	write(t, root, "cap/app/chave.pem", "exemplo")
	write(t, root, "cap/d/x", "1")
	write(t, root, "x", "fora do capítulo")
	runGit(t, root, "add", ".")
	if err := os.RemoveAll(filepath.Join(root, "cap/app")); err != nil {
		t.Fatal(err)
	}
	link(t, root, "cap/app", outside)
	link(t, root, "cap/d/volta", "..")
	link(t, root, "cap/truque", "d/volta/../x")
	s := take(t, filepath.Join(root, "cap"), chapterOne)
	files := contents(t, s)
	if got, want := names(files), []string{"cap/", "cap/d/volta", "cap/d/x"}; !slices.Equal(got, want) {
		t.Errorf("arquivos no tar: %q, esperava %q", got, want)
	}
	if !slices.Equal(s.Skipped, []string{"cap/app", "cap/truque"}) || s.CommitSHA != "" {
		t.Errorf("snapshot: %+v", s)
	}
}

// A pasta do capítulo que é a raiz do repositório entra no tar com o id do capítulo, e
// um repositório dentro dela entra pelo que ele mesmo lista
func TestSnapshotWhenTheChapterIsTheRoot(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	write(t, root, "Dockerfile", "FROM alpine")
	runGit(t, root, "init", "-q", "clone")
	write(t, root, "clone/.gitignore", "lixo")
	write(t, root, "clone/lixo", "x")
	write(t, root, "clone/app.py", "print()")
	s := take(t, root, chapterOne)
	want := []string{"fase-3-cap-01/", "fase-3-cap-01/Dockerfile", "fase-3-cap-01/clone/.gitignore", "fase-3-cap-01/clone/app.py"}
	if got := names(contents(t, s)); !slices.Equal(got, want) || s.Path != "fase-3-cap-01" {
		t.Errorf("arquivos no tar: %q", got)
	}
}

func TestSnapshotWithoutARepository(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Dockerfile", "FROM alpine")
	write(t, root, ".gitignore", ".env\n")
	write(t, root, ".env", "SENHA=1")
	in := chapterOne
	in.Include = []string{"compartilhado"}
	s := take(t, root, in)
	if got := names(contents(t, s)); !slices.Equal(got, []string{"fase-3-cap-01/", "fase-3-cap-01/.gitignore", "fase-3-cap-01/Dockerfile"}) {
		t.Errorf("arquivos no tar: %q", got)
	}
	if s.Repository || s.CommitSHA != "" || s.Dirty || s.NoIgnore || len(s.Missing) != 1 {
		t.Errorf("snapshot: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); !os.IsNotExist(err) {
		t.Error("a pasta não devia ganhar um repositório")
	}
	// Sem o git na máquina, vai tudo, menos um .git que exista
	write(t, root, ".git/config", "x")
	t.Setenv("PATH", t.TempDir())
	s = take(t, root, in)
	if got := names(contents(t, s)); len(got) != 4 || !slices.Contains(got, "fase-3-cap-01/.env") || !s.NoIgnore {
		t.Errorf("sem git: %q, %+v", got, s)
	}
}

func TestSnapshotRefusals(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	write(t, root, "meu projeto/fase-3-cap-01/a", "x")
	if _, err := Take(t.Context(), filepath.Join(root, "meu projeto", "fase-3-cap-01"), chapterOne); err == nil || !strings.Contains(err.Error(), "Renomeie") {
		t.Errorf("um caminho que a API recusa devia ser explicado antes: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "vazio"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Take(t.Context(), filepath.Join(root, "vazio"), chapterOne); err == nil || !strings.Contains(err.Error(), "nenhum arquivo") {
		t.Errorf("uma pasta vazia devia ser recusada: %v", err)
	}
	old := maxSnapshot
	maxSnapshot = 1 << 20
	defer func() { maxSnapshot = old }()
	write(t, root, "cap/grande.bin", strings.Repeat("x", 1<<20+1))
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	if _, err := Take(t.Context(), filepath.Join(root, "cap"), chapterOne); err == nil || !strings.Contains(err.Error(), "grande.bin") {
		t.Errorf("acima do teto, o erro devia dizer o maior arquivo: %v", err)
	}
	if left, _ := os.ReadDir(temp); len(left) > 0 {
		t.Errorf("sobrou arquivo temporário: %v", left)
	}
}
