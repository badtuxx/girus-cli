package common

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// Estes testes leem o código do girus-cli e conferem que todo texto passado a T e a
// Tr existe nos catálogos, com os mesmos verbos de formatação. Texto novo sem
// tradução, tradução com %s a mais ou a menos e chave que sobrou no catálogo
// reprovam aqui, e não na tela de um aluno.

// message é uma chamada de T ou de Tr encontrada no código
type message struct {
	where string // arquivo:linha
	kind  string // "T" ou "Tr"
	pt    string
	es    string // só nas chamadas de T
}

const repositoryRoot = "../.."

// goFiles devolve os arquivos Go do repositório que não são de teste
func goFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(repositoryRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != repositoryRoot && (strings.HasPrefix(name, ".") || name == "dist" || name == "vendor" || name == "labs") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 30 {
		t.Fatalf("só %d arquivos Go encontrados a partir de %s: o teste está olhando para o lugar errado", len(files), repositoryRoot)
	}
	return files
}

// stringLiteral devolve o valor de um literal de texto, ou de literais somados
func stringLiteral(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(e.Value)
		return value, err == nil
	case *ast.ParenExpr:
		return stringLiteral(e.X)
	case *ast.BinaryExpr:
		left, okLeft := stringLiteral(e.X)
		right, okRight := stringLiteral(e.Y)
		return left + right, e.Op == token.ADD && okLeft && okRight
	}
	return "", false
}

// translator diz se a expressão é common.T ou common.Tr, vista de fora do pacote
func translator(expr ast.Expr) string {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "common" && (selector.Sel.Name == "T" || selector.Sel.Name == "Tr") {
		return selector.Sel.Name
	}
	return ""
}

// parsedSource guarda os arquivos lidos: os testes deste arquivo leem o mesmo código
type parsedSource struct {
	fset  *token.FileSet
	files map[string]*ast.File
	// aliases são os nomes curtos que um pacote dá às funções de tradução, como
	// "var t, tr = common.T, common.Tr" no pacote tui
	aliases map[string]map[string]string
}

func parseSource(t *testing.T) *parsedSource {
	t.Helper()
	source := &parsedSource{fset: token.NewFileSet(), files: map[string]*ast.File{}, aliases: map[string]map[string]string{}}
	for _, path := range goFiles(t) {
		file, err := parser.ParseFile(source.fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		source.files[path] = file
		pkg := file.Name.Name
		if source.aliases[pkg] == nil {
			source.aliases[pkg] = map[string]string{}
		}
		if pkg == "common" {
			source.aliases[pkg]["T"], source.aliases[pkg]["Tr"] = "T", "Tr"
		}
		for _, decl := range file.Decls {
			general, ok := decl.(*ast.GenDecl)
			if !ok || general.Tok != token.VAR {
				continue
			}
			for _, spec := range general.Specs {
				value := spec.(*ast.ValueSpec)
				for i, name := range value.Names {
					if i < len(value.Values) {
						if kind := translator(value.Values[i]); kind != "" {
							source.aliases[pkg][name.Name] = kind
						}
					}
				}
			}
		}
	}
	return source
}

// callKind diz se a chamada é de T ou de Tr, pelo nome completo ou por um apelido
func (s *parsedSource) callKind(pkg string, call *ast.CallExpr) string {
	if kind := translator(call.Fun); kind != "" {
		return kind
	}
	if name, ok := call.Fun.(*ast.Ident); ok {
		return s.aliases[pkg][name.Name]
	}
	return ""
}

// messages devolve todas as chamadas de T e de Tr do código. Um argumento que não é
// um literal reprova o teste: o catálogo não tem como conhecer um texto montado em
// tempo de execução.
func (s *parsedSource) messages(t *testing.T) []message {
	t.Helper()
	var found []message
	for path, file := range s.files {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			kind := s.callKind(file.Name.Name, call)
			if kind == "" {
				return true
			}
			position := s.fset.Position(call.Pos())
			where := fmt.Sprintf("%s:%d", strings.TrimPrefix(filepath.ToSlash(path), repositoryRoot+"/"), position.Line)
			want := map[string]int{"T": 2, "Tr": 1}[kind]
			if len(call.Args) != want {
				t.Errorf("%s: %s recebe %d argumentos, e não %d", where, kind, want, len(call.Args))
				return true
			}
			m := message{where: where, kind: kind}
			okES := true
			var okPT bool
			m.pt, okPT = stringLiteral(call.Args[0])
			if kind == "T" {
				m.es, okES = stringLiteral(call.Args[1])
			}
			if !okPT || !okES {
				t.Errorf("%s: o texto passado a %s precisa ser um literal. Para juntar um valor, use um verbo de formatação (%%s) e fmt.Sprintf", where, kind)
				return true
			}
			found = append(found, m)
			return true
		})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].where < found[j].where })
	if len(found) < 500 {
		t.Fatalf("só %d chamadas de T e Tr encontradas: o teste deixou de enxergar o código", len(found))
	}
	return found
}

// verb reconhece os verbos de formatação do pacote fmt, com as suas opções
var verb = regexp.MustCompile(`%(?:\[\d+\])?[-+# 0]*(?:\d+|\*)?(?:\.(?:\d+|\*))?[a-zA-Z%]`)

func verbs(text string) []string { return verb.FindAllString(text, -1) }

func hasDash(text string) bool { return strings.ContainsAny(text, "—–") }

// layout é o que uma tradução não pode mudar: os espaços e as quebras de linha do
// começo, e as quebras de linha do fim. As telas contam com eles.
func layout(text string) (lead string, trailingBreaks int) {
	lead = text[:len(text)-len(strings.TrimLeft(text, " \n\r\t"))]
	return lead, len(text) - len(strings.TrimRight(text, "\n"))
}

var translated = []string{"en", "es", "fr", "zh"}

// check confere uma tradução contra o original em português
func check(t *testing.T, where, lang, pt, text string) {
	t.Helper()
	if !slices.Equal(verbs(pt), verbs(text)) {
		t.Errorf("%s [%s]: os verbos de formatação mudaram: %q no português, %q na tradução de %q", where, lang, verbs(pt), verbs(text), pt)
	}
	if hasDash(text) {
		t.Errorf("%s [%s]: a tradução de %q usa travessão", where, lang, pt)
	}
	leadPT, breaksPT := layout(pt)
	lead, breaks := layout(text)
	if lead != leadPT || breaks != breaksPT {
		t.Errorf("%s [%s]: a tradução de %q mudou os espaços do começo ou as quebras de linha do fim", where, lang, pt)
	}
	if strings.TrimSpace(pt) != "" && strings.TrimSpace(text) == "" {
		t.Errorf("%s [%s]: a tradução de %q está vazia", where, lang, pt)
	}
}

func TestEveryMessageIsTranslated(t *testing.T) {
	for _, m := range parseSource(t).messages(t) {
		for _, lang := range translated {
			if lang == "es" && m.kind == "T" {
				check(t, m.where, lang, m.pt, m.es)
				continue
			}
			text, ok := catalogs[lang][m.pt]
			if !ok {
				t.Errorf("%s: falta a tradução em %s de %q (internal/common/catalog_%s.go)", m.where, lang, m.pt, lang)
				continue
			}
			check(t, m.where, lang, m.pt, text)
		}
	}
}

// Uma chave que nenhum código usa mais é tradução morta: sai do catálogo junto com a
// mensagem.
func TestCatalogsHaveNoUnusedKeys(t *testing.T) {
	used := map[string]map[string]bool{"T": {}, "Tr": {}}
	for _, m := range parseSource(t).messages(t) {
		used[m.kind][m.pt] = true
	}
	for _, lang := range translated {
		if len(catalogs[lang]) == 0 {
			t.Errorf("o catálogo de %s está vazio", lang)
		}
		for pt := range catalogs[lang] {
			switch {
			case lang == "es" && !used["Tr"][pt]:
				// O espanhol das chamadas de T vem na própria chamada
				t.Errorf("catalog_es.go: nenhuma chamada de Tr usa a chave %q", pt)
			case !used["T"][pt] && !used["Tr"][pt]:
				t.Errorf("catalog_%s.go: nenhum código usa a chave %q", lang, pt)
			}
		}
	}
}

// A mesma mensagem tem uma tradução só em espanhol, apareça ela em uma chamada de T,
// em várias, ou em T e em Tr.
func TestSameMessageHasOneSpanish(t *testing.T) {
	spanish := map[string]message{}
	for _, m := range parseSource(t).messages(t) {
		es := m.es
		if m.kind == "Tr" {
			es = catalogES[m.pt]
		}
		if first, seen := spanish[m.pt]; seen && first.es != es {
			t.Errorf("%q tem dois espanhóis: %q em %s e %q em %s", m.pt, first.es, first.where, es, m.where)
			continue
		}
		spanish[m.pt] = message{where: m.where, es: es}
	}
}

// Regras de texto de cada idioma que dá para conferir sem ler: o francês leva espaço
// antes de : ; ? !, e o chinês leva espaço entre ideogramas e letras latinas ou
// números. Comandos e exemplos entre aspas simples ou crases ficam de fora.
var (
	quoted        = regexp.MustCompile("'[^'\n]*'|`[^`\n]*`")
	address       = regexp.MustCompile(`https?://\S+`)
	frenchMissing = regexp.MustCompile(`\S[:;?!](\s|$)`)
	chineseTight  = regexp.MustCompile(`\p{Han}[A-Za-z0-9%]|[A-Za-z0-9]\p{Han}`)
)

func TestLanguageTypography(t *testing.T) {
	for pt, text := range catalogFR {
		plain := address.ReplaceAllString(quoted.ReplaceAllString(text, "''"), "")
		if found := frenchMissing.FindString(plain); found != "" {
			t.Errorf("catalog_fr.go: falta o espaço antes da pontuação em %q, na tradução de %q", found, pt)
		}
	}
	for pt, text := range catalogZH {
		if found := chineseTight.FindString(text); found != "" {
			t.Errorf("catalog_zh.go: falta o espaço entre chinês e latim em %q, na tradução de %q", found, pt)
		}
	}
	for lang, hint := range languageHints {
		if hasDash(hint) {
			t.Errorf("a dica de idioma em %s usa travessão", lang)
		}
	}
}

// Sem tradução no idioma, vale o inglês; sem o inglês, o português
func TestMissingTranslationFallsBack(t *testing.T) {
	defer SetLanguage(Lang())
	const onlyEnglish, nowhere = "mensagem de teste só com inglês", "mensagem de teste sem tradução"
	catalogEN[onlyEnglish] = "test message"
	defer delete(catalogEN, onlyEnglish)
	for _, lang := range []string{"es", "fr", "zh"} {
		SetLanguage(lang)
		if got := Tr(onlyEnglish); got != "test message" {
			t.Errorf("%s: sem tradução devia cair no inglês, veio %q", lang, got)
		}
		if got := Tr(nowhere); got != nowhere {
			t.Errorf("%s: sem inglês devia cair no português, veio %q", lang, got)
		}
	}
	for _, lang := range []string{"fr", "zh"} {
		SetLanguage(lang)
		if got := T(onlyEnglish, "mensaje"); got != "test message" {
			t.Errorf("%s: T sem tradução devia cair no inglês, veio %q", lang, got)
		}
	}
	SetLanguage("es")
	if got := T(onlyEnglish, "mensaje"); got != "mensaje" {
		t.Errorf("em espanhol, T devolve o espanhol da chamada, veio %q", got)
	}
	SetLanguage("pt")
	if T(onlyEnglish, "mensaje") != onlyEnglish || Tr(onlyEnglish) != onlyEnglish {
		t.Error("em português, vale o texto do código")
	}
}

// portuguese reconhece um texto em português pelos acentos e por palavras que só o
// português tem. É uma rede: pega a mensagem nova que alguém esqueceu de passar por
// Tr, não todo texto possível.
var portuguese = regexp.MustCompile(`(?i)[áàâãéêíóôõúç]|\b(erro|falha|nenhum|nenhuma|aguardando|verificando|sucesso|arquivo|aviso)\b`)

// untranslated são os textos em português que ficam fora do catálogo de propósito
var untranslated = map[string]string{
	"plantão":                            "apelido do comando girus plantao: nomes de comando não se traduzem",
	"sí":                                 "resposta de sim em espanhol, aceita nas confirmações",
	"falha ao buscar pelo deploy %s: %w": "erro descartado em internal/k8s, nunca chega à tela",
	"falha ao atualizar o deploy %s: %w": "erro descartado em internal/k8s, nunca chega à tela",
	"texto cifrado curto demais":         "erro interno de internal/live, trocado por outra mensagem antes de chegar à tela",
	"Português":                          "nome do idioma, escrito nele mesmo",
	"Español":                            "nome do idioma, escrito nele mesmo",
	"Français":                           "nome do idioma, escrito nele mesmo",
}

// Todo texto que o aluno lê passa por T ou por Tr. Um literal em português fora
// deles é uma mensagem que ficaria sem tradução.
func TestNoPortugueseOutsideTheCatalog(t *testing.T) {
	source := parseSource(t)
	for path, file := range source.files {
		name := strings.TrimPrefix(filepath.ToSlash(path), repositoryRoot+"/")
		// Os catálogos são as traduções, e o mascaramento tem palavras em vários
		// idiomas dentro de expressões regulares
		if strings.HasPrefix(name, "internal/common/catalog_") || name == "internal/mesa/redact.go" {
			continue
		}
		inside := map[ast.Node]bool{}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.ImportSpec:
				inside[n.Path] = true
			case *ast.Field:
				if n.Tag != nil {
					inside[n.Tag] = true
				}
			case *ast.CallExpr:
				if source.callKind(file.Name.Name, n) != "" {
					for _, arg := range n.Args {
						ast.Inspect(arg, func(child ast.Node) bool {
							if child != nil {
								inside[child] = true
							}
							return true
						})
					}
				}
			}
			return true
		})
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING || inside[literal] {
				return true
			}
			text, err := strconv.Unquote(literal.Value)
			if err != nil || !portuguese.MatchString(text) {
				return true
			}
			if _, expected := untranslated[text]; expected {
				return true
			}
			// As dicas de idioma são escritas em cada idioma, fora do catálogo
			if name == "internal/common/language.go" && !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) && slices.Contains(mapValues(languageHints), text) {
				return true
			}
			t.Errorf("%s:%d: texto em português fora de T e de Tr: %q", name, source.fset.Position(literal.Pos()).Line, text)
			return true
		})
	}
}

func mapValues(m map[string]string) []string {
	values := make([]string, 0, len(m))
	for _, value := range m {
		values = append(values, value)
	}
	return values
}

// As três linhas de girus privacy formam uma tabela: o rótulo de cada uma termina na
// mesma coluna da tela, em qualquer idioma. Em chinês cada ideograma ocupa duas.
func TestPrivacyLabelsAlign(t *testing.T) {
	labels := []string{
		"Como foi cada tarefa:              ",
		"Comandos digitados, mascarados:    ",
	}
	const first, value = "Conclusão dos laboratórios:        ligado (faz parte do login)", "ligado"
	columns := func(text string) int {
		total := 0
		for _, r := range text {
			total++
			if unicode.Is(unicode.Han, r) || (r >= 0xFF00 && r <= 0xFFEF) || (r >= 0x3000 && r <= 0x303F) {
				total++
			}
		}
		return total
	}
	defer SetLanguage(Lang())
	for _, lang := range Languages {
		SetLanguage(lang)
		line := T(first, "")
		if lang == "es" {
			line = spanishOf(t, first)
		}
		on := T(value, "")
		if lang == "es" {
			on = spanishOf(t, value)
		}
		// O valor começa depois dos espaços que completam o rótulo
		gap := regexp.MustCompile(` {2,}`).FindStringIndex(line)
		if gap == nil || !strings.HasPrefix(line[gap[1]:], on) {
			t.Errorf("%s: a primeira linha do privacy não traz o rótulo, os espaços e %q: %q", lang, on, line)
			continue
		}
		want := columns(line[:gap[1]])
		for _, label := range labels {
			text := T(label, "")
			if lang == "es" {
				text = spanishOf(t, label)
			}
			if got := columns(text); got != want {
				t.Errorf("%s: %q ocupa %d colunas, e a primeira linha põe o valor na coluna %d", lang, text, got, want)
			}
		}
	}
}

// spanishOf devolve o espanhol que o código traz para uma mensagem escrita com T
func spanishOf(t *testing.T, pt string) string {
	t.Helper()
	for _, m := range parseSource(t).messages(t) {
		if m.pt == pt && m.kind == "T" {
			return m.es
		}
	}
	if text, ok := catalogES[pt]; ok {
		return text
	}
	t.Fatalf("nenhuma chamada de T ou de Tr usa %q", pt)
	return ""
}

// A linha de comando e os arquivos de fora não mudam o idioma dos outros testes
func TestMain(m *testing.M) {
	SetLanguage(DefaultLanguage)
	os.Exit(m.Run())
}
