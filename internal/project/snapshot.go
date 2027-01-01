package project

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
)

// maxSnapshot é o teto do tar que vai para o juiz. É uma variável para os testes.
var maxSnapshot int64 = 50 << 20

// apiPath é o que a API aceita como caminho da pasta do capítulo
var apiPath = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// snapshotTime é a data de todo arquivo do snapshot: o mesmo código dá sempre o mesmo
// sha256, seja qual for a hora em que os arquivos foram gravados.
var snapshotTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// diskKeepsModes diz se o disco guarda o bit de execução. O do Windows não guarda, e ali
// vale o que está no git. É uma variável para os testes.
var diskKeepsModes = runtime.GOOS != "windows"

// Snapshot é o código do capítulo como está no disco, em um tar temporário
type Snapshot struct {
	File      string
	SHA256    string
	Bytes     int64
	Files     int
	Path      string // pasta do capítulo dentro do tar
	CommitSHA string
	Dirty     bool

	Repository bool     // a pasta está em um repositório git
	NoIgnore   bool     // sem o git na máquina, o .gitignore não foi considerado
	Missing    []string // caminhos de include em que não há nada
	Skipped    []string // links que apontam para fora do que é enviado
}

// Close apaga o tar temporário
func (s *Snapshot) Close() { _ = os.Remove(s.File) }

// entry é um arquivo ou link do snapshot
type entry struct {
	disk string // caminho a partir da raiz no disco, com barras
	name string // caminho no tar
	link string
	size int64
	mode int64
}

// Take monta o snapshot da pasta do capítulo e dos includes dele. Entra o que está no
// disco, com ou sem commit, menos o que o .gitignore exclui.
func Take(ctx context.Context, folder string, chapter Chapter) (*Snapshot, error) {
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{}
	base, scope, err := repository(ctx, folder)
	if err != nil {
		return nil, err
	}
	s.Repository = base != ""
	// prefix é onde a raiz do disco fica dentro do tar. Quando a pasta do capítulo é a
	// própria raiz, ela não tem um caminho: usa o id do capítulo.
	prefix, scopes := "", []string{scope}
	if base == "" {
		base = folder
	}
	if scope == "" {
		prefix, s.Path = chapter.ID, chapter.ID
	} else {
		s.Path = scope
	}
	if !apiPath.MatchString(s.Path) {
		return nil, fmt.Errorf(common.Tr("o caminho da pasta do capítulo dentro do repositório tem espaço, acento ou símbolo: %q. Renomeie para letras sem acento, números, ponto, hífen e sublinhado"), s.Path)
	}

	var names []string
	if s.Repository {
		for _, include := range chapter.Include {
			if !safePath(include) {
				return nil, fmt.Errorf(common.Tr("caminho inválido em verify.include: %q"), include)
			}
			scopes = append(scopes, strings.TrimSuffix(include, "/"))
		}
		if names, err = tracked(ctx, base, scopes); err != nil {
			return nil, err
		}
		for _, include := range scopes[1:] {
			if !slices.ContainsFunc(names, func(name string) bool { return within(name, []string{include}) }) {
				s.Missing = append(s.Missing, include)
			}
		}
		s.CommitSHA = commit(ctx, base)
		status, err := git(ctx, folder, "status", "--porcelain", "--", ".")
		if err != nil {
			return nil, err
		}
		s.Dirty = len(bytes.TrimSpace(status)) > 0
	} else {
		// Sem repositório não há raiz a que os includes se refiram
		s.Missing = chapter.Include
		if names, s.NoIgnore, err = loose(ctx, base); err != nil {
			return nil, err
		}
	}

	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := s.collect(root, base, prefix, names, scopes)
	if err != nil {
		return nil, err
	}
	if s.Repository && !diskKeepsModes {
		runnable, err := executables(ctx, base, scopes)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if runnable[entries[i].disk] {
				entries[i].mode = 0o755
			}
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf(common.Tr("não há nenhum arquivo para usar em %s. Confira a pasta e o .gitignore"), folder)
	}
	if err := s.write(root, entries); err != nil {
		return nil, err
	}
	return s, nil
}

// git roda um comando do git que só lê. As variáveis GIT_* de quem chamou o girus (um
// hook, por exemplo) apontariam para outro repositório, e o fsmonitor do repositório é
// um programa que o git rodaria.
func git(ctx context.Context, folder string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", folder, "--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false"}, args...)...)
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "GIT_") {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf(common.Tr("o git não conseguiu ler o repositório: %s"), common.Clean(cmp.Or(stderr.String(), err.Error()), 500))
	}
	return out, nil
}

// repository devolve a raiz do repositório e o caminho da pasta nele. A raiz vem vazia
// quando a pasta não está em um repositório, ou quando a máquina não tem o git.
func repository(ctx context.Context, folder string) (root, scope string, err error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", "", nil
	}
	out, err := git(ctx, folder, "rev-parse", "--show-toplevel")
	if err != nil {
		// Com um .git no caminho o problema é outro, e o aluno precisa vê-lo: um
		// repositório de outro dono, por exemplo
		for dir := folder; ; dir = filepath.Dir(dir) {
			if _, statErr := os.Lstat(filepath.Join(dir, ".git")); statErr == nil {
				return "", "", err
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		return "", "", ctx.Err()
	}
	prefix, err := git(ctx, folder, "rev-parse", "--show-prefix")
	if err != nil {
		return "", "", err
	}
	root = filepath.FromSlash(strings.TrimRight(string(out), "\r\n"))
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", "", err
	}
	return root, strings.TrimSuffix(strings.TrimRight(string(prefix), "\r\n"), "/"), nil
}

// commit devolve o commit atual, ou vazio em um repositório que ainda não tem nenhum
func commit(ctx context.Context, root string) string {
	out, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// tracked lista os arquivos dos caminhos pedidos: os do git e os novos, menos os
// ignorados. Um repositório dentro do outro (submódulo ou clone) entra pelo que ele
// mesmo lista.
func tracked(ctx context.Context, root string, scopes []string) ([]string, error) {
	args := []string{"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"}
	for _, scope := range scopes {
		args = append(args, cmp.Or(scope, "."))
	}
	out, err := git(ctx, root, args...)
	if err != nil {
		return nil, err
	}
	return expand(ctx, root, split(out))
}

// executables lista os arquivos que o git guarda com o bit de execução
func executables(ctx context.Context, root string, scopes []string) (map[string]bool, error) {
	args := []string{"ls-files", "-z", "--stage", "--"}
	for _, scope := range scopes {
		args = append(args, cmp.Or(scope, "."))
	}
	out, err := git(ctx, root, args...)
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, line := range split(out) {
		// "<modo> <objeto> <estágio>\t<caminho>"
		if data, name, ok := strings.Cut(line, "\t"); ok && strings.HasPrefix(data, "100755 ") {
			files[name] = true
		}
	}
	return files, nil
}

func split(out []byte) []string {
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
}

func expand(ctx context.Context, root string, names []string) ([]string, error) {
	var files []string
	for _, name := range names {
		name = strings.TrimSuffix(name, "/")
		inner := filepath.Join(root, filepath.FromSlash(name))
		if info, err := os.Lstat(inner); err != nil || !info.IsDir() {
			files = append(files, name)
			continue
		}
		// Sem .git é um submódulo que não foi baixado: não há o que listar
		if _, err := os.Lstat(filepath.Join(inner, ".git")); err != nil {
			continue
		}
		nested, err := tracked(ctx, inner, []string{""})
		if err != nil {
			return nil, err
		}
		for _, file := range nested {
			files = append(files, name+"/"+file)
		}
	}
	return files, nil
}

// loose lista os arquivos de uma pasta que não é um repositório. O git, com um
// repositório vazio em uma pasta temporária, aplica o .gitignore sem tocar na pasta do
// aluno. Sem o git, vai tudo.
func loose(ctx context.Context, folder string) (names []string, noIgnore bool, err error) {
	if _, err := exec.LookPath("git"); err == nil {
		temp, err := os.MkdirTemp("", "girus-git-*")
		if err != nil {
			return nil, false, err
		}
		defer os.RemoveAll(temp)
		if _, err := git(ctx, temp, "init", "--quiet"); err != nil {
			return nil, false, err
		}
		out, err := git(ctx, folder, "--git-dir="+filepath.Join(temp, ".git"), "--work-tree="+folder,
			"ls-files", "-z", "--others", "--exclude-standard")
		if err != nil {
			return nil, false, err
		}
		names, err = expand(ctx, folder, split(out))
		return names, false, err
	}
	err = filepath.WalkDir(folder, func(file string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if item.Name() == ".git" && file != folder {
			if item.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !item.IsDir() {
			name, err := filepath.Rel(folder, file)
			if err != nil {
				return err
			}
			names = append(names, filepath.ToSlash(name))
		}
		return ctx.Err()
	})
	return names, true, err
}

// within diz se o caminho está em um dos escopos. O escopo vazio é a raiz inteira.
func within(name string, scopes []string) bool {
	return slices.ContainsFunc(scopes, func(scope string) bool {
		return scope == "" || scope == "." || name == scope || strings.HasPrefix(name, scope+"/")
	})
}

// collect confere cada caminho no disco. root não deixa nenhuma leitura sair da raiz.
func (s *Snapshot) collect(root *os.Root, base, prefix string, names, scopes []string) ([]entry, error) {
	slices.Sort(names)
	linked := map[string]bool{}
	var behindLink func(name string) bool
	behindLink = func(name string) bool {
		dir := path.Dir(name)
		if dir == "." {
			return false
		}
		known, seen := linked[dir]
		if !seen {
			info, err := root.Lstat(filepath.FromSlash(dir))
			known = err != nil || !info.IsDir() || behindLink(dir)
			linked[dir] = known
		}
		return known
	}
	var entries []entry
	for _, name := range slices.Compact(names) {
		// Uma pasta que virou link desde o último commit ainda tem os arquivos antigos
		// na lista do git: eles estariam atrás do link
		if !safeParts(name) || behindLink(name) {
			continue
		}
		info, err := root.Lstat(filepath.FromSlash(name))
		if errors.Is(err, fs.ErrNotExist) {
			continue // apagado do disco, mas ainda no git
		}
		if err != nil {
			return nil, err
		}
		item := entry{disk: name, name: path.Join(prefix, name), mode: 0o644}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := root.Readlink(filepath.FromSlash(name))
			if err != nil {
				return nil, err
			}
			if !s.inside(base, name, target, scopes) {
				s.Skipped = append(s.Skipped, name)
				continue
			}
			item.link = filepath.ToSlash(target)
		case info.Mode().IsRegular():
			item.size = info.Size()
			if info.Mode()&0o111 != 0 {
				item.mode = 0o755
			}
		default:
			continue // socket, dispositivo: não é código
		}
		entries = append(entries, item)
	}
	return entries, nil
}

// inside diz se um link fica dentro do que é enviado, tanto pelo texto dele quanto pelo
// lugar em que ele de fato chega
func (s *Snapshot) inside(base, name, target string, scopes []string) bool {
	// No Windows, "\etc" não é absoluto para o filepath, mas é para o juiz
	target = filepath.ToSlash(target)
	if filepath.IsAbs(target) || strings.HasPrefix(target, "/") {
		return false
	}
	allowed := func(dest string) bool {
		return dest == "." && within("", scopes) || safeParts(dest) && within(dest, scopes)
	}
	if !allowed(path.Join(path.Dir(name), target)) {
		return false
	}
	real, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(name)))
	if err != nil {
		return errors.Is(err, fs.ErrNotExist) // link quebrado, mas que aponta para dentro
	}
	dest, err := filepath.Rel(base, real)
	return err == nil && allowed(filepath.ToSlash(dest))
}

func (s *Snapshot) write(root *os.Root, entries []entry) (err error) {
	var total int64
	largest := entries[0]
	for _, item := range entries {
		total += 512 + (item.size+511)/512*512
		if item.size > largest.size {
			largest = item
		}
	}
	tooBig := func(size int64) error {
		return fmt.Errorf(common.Tr("o código do capítulo tem %d MiB, e o limite é %d MiB. O maior arquivo é %s, com %d MiB. Ponha no .gitignore o que não é código"),
			(size+1<<20-1)>>20, maxSnapshot>>20, largest.disk, (largest.size+1<<20-1)>>20)
	}
	if total > maxSnapshot {
		return tooBig(total)
	}
	file, err := os.CreateTemp("", "girus-projeto-*.tar")
	if err != nil {
		return err
	}
	defer func() {
		if err = errors.Join(err, file.Close()); err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	hash := sha256.New()
	out := tar.NewWriter(io.MultiWriter(file, hash))
	// A pasta do capítulo entra mesmo que só os includes tenham arquivos. O formato GNU
	// é o que o tar do BusyBox, comum nas imagens, lê com nome longo ou com acento.
	if err := out.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: s.Path + "/", Mode: 0o755, ModTime: snapshotTime, Format: tar.FormatGNU}); err != nil {
		return err
	}
	for _, item := range entries {
		header := &tar.Header{Typeflag: tar.TypeReg, Name: item.name, Mode: item.mode, Size: item.size, ModTime: snapshotTime, Format: tar.FormatGNU}
		if item.link != "" {
			header.Typeflag, header.Linkname, header.Mode = tar.TypeSymlink, item.link, 0o777
		}
		if err := out.WriteHeader(header); err != nil {
			return err
		}
		if item.link == "" {
			if err := copyFile(out, root, item); err != nil {
				return err
			}
			s.Files++
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if size > maxSnapshot {
		return tooBig(size)
	}
	s.File, s.Bytes, s.SHA256 = file.Name(), size, hex.EncodeToString(hash.Sum(nil))
	return nil
}

func copyFile(out io.Writer, root *os.Root, item entry) error {
	source, err := root.Open(filepath.FromSlash(item.disk))
	if err != nil {
		return err
	}
	defer source.Close()
	if _, err := io.CopyN(out, source, item.size); err != nil {
		return fmt.Errorf(common.Tr("o arquivo %s mudou durante a leitura. Tente de novo"), item.disk)
	}
	return nil
}
