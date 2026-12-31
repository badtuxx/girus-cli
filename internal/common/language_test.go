package common

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

// A ordem é: flag --lang, variável GIRUS_LANG, language do arquivo de configuração e,
// por fim, o português. O locale do sistema nunca troca o idioma.
func TestLanguageOrder(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		env        map[string]string
		configured string
		want       string
		chosen     bool
	}{
		{name: "nada escolhido", want: "pt"},
		{name: "só o arquivo", configured: "es", want: "es", chosen: true},
		{name: "variável vence o arquivo", env: map[string]string{"GIRUS_LANG": "fr"}, configured: "es", want: "fr", chosen: true},
		{name: "flag vence a variável e o arquivo", args: []string{"status", "--lang", "zh"}, env: map[string]string{"GIRUS_LANG": "fr"}, configured: "es", want: "zh", chosen: true},
		{name: "flag com igual", args: []string{"--lang=en", "list", "labs"}, configured: "es", want: "en", chosen: true},
		{name: "flag depois do comando", args: []string{"lab", "list", "--lang=fr"}, want: "fr", chosen: true},
		{name: "depois de -- não é flag", args: []string{"lab", "search", "--", "--lang", "en"}, want: "pt"},
		{name: "flag sem valor cai na próxima fonte", args: []string{"status", "--lang"}, env: map[string]string{"GIRUS_LANG": "en"}, want: "en", chosen: true},
		{name: "flag vazia cai na próxima fonte", args: []string{"--lang="}, configured: "fr", want: "fr", chosen: true},
		{name: "valor desconhecido na flag vale o português", args: []string{"--lang", "de"}, env: map[string]string{"GIRUS_LANG": "en"}, configured: "es", want: "pt"},
		{name: "valor desconhecido na variável vale o português", env: map[string]string{"GIRUS_LANG": "klingon"}, configured: "es", want: "pt"},
		{name: "valor desconhecido no arquivo vale o português", configured: "xx", want: "pt"},
		// O instalador antigo, rodado por "curl | bash", grava isto no arquivo: não é
		// uma escolha, e a dica de idioma ainda pode aparecer
		{name: "lixo deixado pelo instalador", configured: "CLI_LANG=${CLI_LANG:-pt}", want: "pt"},
		{name: "região e maiúsculas", env: map[string]string{"GIRUS_LANG": "ZH_CN.UTF-8"}, want: "zh", chosen: true},
		{name: "en-US", args: []string{"--lang", "en-US"}, want: "en", chosen: true},
		{name: "português escolhido", configured: "pt", want: "pt", chosen: true},
		{name: "o locale não troca o idioma", env: map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "fr_FR.UTF-8", "LC_MESSAGES": "zh_CN"}, want: "pt"},
	}
	for _, c := range cases {
		got, chosen := ResolveLanguage(c.args, env(c.env), c.configured)
		if got != c.want || chosen != c.chosen {
			t.Errorf("%s: veio %q (escolhido: %v), esperava %q (escolhido: %v)", c.name, got, chosen, c.want, c.chosen)
		}
	}
}

func TestSetLanguageFallsBackToPortuguese(t *testing.T) {
	defer SetLanguage(Lang())
	for value, want := range map[string]string{"en": "en", "es": "es", "fr": "fr", "zh": "zh", "pt": "pt", "pt_BR": "pt", "de": "pt", "inglês": "pt"} {
		SetLanguage("en")
		SetLanguage(value)
		if Lang() != want {
			t.Errorf("SetLanguage(%q): idioma %q, esperava %q", value, Lang(), want)
		}
	}
	SetLanguage("fr")
	SetLanguage("")
	if Lang() != "fr" {
		t.Errorf("SetLanguage vazio não devia mudar o idioma, virou %q", Lang())
	}
}

func TestLocaleLanguage(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANG": "en_US.UTF-8"}, "en"},
		{map[string]string{"LANG": "es_AR.UTF-8"}, "es"},
		{map[string]string{"LANG": "fr_CA"}, "fr"},
		{map[string]string{"LANG": "zh_CN.UTF-8"}, "zh"},
		{map[string]string{"LANG": "pt_BR.UTF-8"}, ""},
		{map[string]string{"LANG": "C.UTF-8"}, ""},
		{map[string]string{"LANG": "POSIX"}, ""},
		{map[string]string{"LANG": "de_DE.UTF-8"}, ""},
		{map[string]string{}, ""},
		// LC_ALL vale antes de LC_MESSAGES, que vale antes de LANG
		{map[string]string{"LC_ALL": "fr_FR.UTF-8", "LC_MESSAGES": "en_US", "LANG": "zh_CN"}, "fr"},
		{map[string]string{"LC_MESSAGES": "en_US", "LANG": "zh_CN"}, "en"},
		{map[string]string{"LC_ALL": "pt_BR.UTF-8", "LANG": "en_US.UTF-8"}, ""},
		{map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, ""},
	} {
		if got := LocaleLanguage(env(c.env)); got != c.want {
			t.Errorf("%v: veio %q, esperava %q", c.env, got, c.want)
		}
	}
}

// useConfig faz o teste usar um arquivo de configuração só dele
func useConfig(t *testing.T, content string) string {
	t.Helper()
	old := configPath
	configPath = filepath.Join(t.TempDir(), ".girus", "config.yaml")
	t.Cleanup(func() { configPath = old })
	if content != "" {
		if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return configPath
}

// A dica aparece uma vez só, no idioma do sistema, para quem ainda não escolheu
func TestLanguageHintIsShownOnce(t *testing.T) {
	path := useConfig(t, "")
	oldChosen := languageChosen
	languageChosen = false
	defer func() { languageChosen = oldChosen }()

	french := env(map[string]string{"LANG": "fr_FR.UTF-8"})
	var out bytes.Buffer
	if !ShowLanguageHint(&out, french) {
		t.Fatal("com o sistema em francês e nada escolhido, a dica devia aparecer")
	}
	if got := out.String(); got != languageHints["fr"]+"\n" || !strings.Contains(got, "girus language fr") || strings.Count(got, "\n") != 1 {
		t.Fatalf("a dica devia ser uma linha, em francês: %q", got)
	}
	if !LoadConfig().LanguageHintShown {
		t.Fatal("o arquivo de configuração devia guardar que a dica já foi mostrada")
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "language_hint_shown: true") || strings.Contains(string(raw), "language:") {
		t.Fatalf("mostrar a dica não escolhe um idioma pelo aluno: %q", raw)
	}
	out.Reset()
	for range 3 {
		if ShowLanguageHint(&out, french) || out.Len() != 0 {
			t.Fatalf("a dica apareceu de novo: %q", out.String())
		}
	}
	// Nem em outro idioma do sistema ela volta
	if ShowLanguageHint(&out, env(map[string]string{"LANG": "zh_CN.UTF-8"})) {
		t.Fatal("a dica apareceu de novo em outro idioma")
	}
}

func TestLanguageHintOnlyWhenNothingWasChosen(t *testing.T) {
	english := env(map[string]string{"LANG": "en_US.UTF-8"})
	for lang, want := range languageHints {
		got := LanguageHint(false, env(map[string]string{"LC_MESSAGES": lang + "_XX.UTF-8"}), &Config{})
		if got != want || !strings.Contains(got, "girus language "+lang) {
			t.Errorf("%s: dica errada: %q", lang, got)
		}
	}
	if len(languageHints) != len(Languages)-1 {
		t.Errorf("cada idioma além do português tem a sua dica: há %d", len(languageHints))
	}
	for name, hint := range map[string]string{
		"idioma já escolhido":     LanguageHint(true, english, &Config{}),
		"dica já mostrada":        LanguageHint(false, english, &Config{LanguageHintShown: true}),
		"sistema em português":    LanguageHint(false, env(map[string]string{"LANG": "pt_BR.UTF-8"}), &Config{}),
		"sistema em outro idioma": LanguageHint(false, env(map[string]string{"LANG": "de_DE.UTF-8"}), &Config{}),
		"sem locale":              LanguageHint(false, env(nil), &Config{}),
	} {
		if hint != "" {
			t.Errorf("%s: não devia haver dica, veio %q", name, hint)
		}
	}
}

// Sem conseguir gravar que a dica foi mostrada, ela não aparece: melhor do que
// repetir a cada comando
func TestLanguageHintNeedsToBeRemembered(t *testing.T) {
	old := configPath
	blocked := filepath.Join(t.TempDir(), "arquivo")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// O "diretório" do arquivo de configuração é um arquivo: nada pode ser gravado nele
	configPath = filepath.Join(blocked, "config.yaml")
	defer func() { configPath = old }()
	oldChosen := languageChosen
	languageChosen = false
	defer func() { languageChosen = oldChosen }()
	var out bytes.Buffer
	if ShowLanguageHint(&out, env(map[string]string{"LANG": "en_US.UTF-8"})) || out.Len() != 0 {
		t.Fatalf("sem poder gravar, a dica não devia aparecer: %q", out.String())
	}
}

func TestSaveLanguageKeepsTheRestOfTheConfig(t *testing.T) {
	path := useConfig(t, "language: es\nlanguage_hint_shown: true\noutra_chave: 42\nlista:\n  - a\n")
	if cfg := LoadConfig(); cfg.Language != "es" || !cfg.LanguageHintShown {
		t.Fatalf("configuração lida errada: %+v", cfg)
	}
	if err := SaveLanguage("zh"); err != nil {
		t.Fatal(err)
	}
	if cfg := LoadConfig(); cfg.Language != "zh" || !cfg.LanguageHintShown {
		t.Fatalf("depois de gravar o idioma: %+v", cfg)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"language: zh", "outra_chave: 42", "- a"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("faltou %q no arquivo de configuração:\n%s", want, raw)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".config-*")); len(leftovers) != 0 {
		t.Errorf("sobrou arquivo temporário: %v", leftovers)
	}
}

func TestConfigWithoutFile(t *testing.T) {
	path := useConfig(t, "")
	if cfg := LoadConfig(); cfg.Language != "" || cfg.LanguageHintShown {
		t.Fatalf("sem arquivo, a configuração é vazia: %+v", cfg)
	}
	// O arquivo e a pasta são criados na primeira gravação
	if err := SaveLanguage("fr"); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || strings.TrimSpace(string(raw)) != "language: fr" {
		t.Fatalf("arquivo criado errado: %q (%v)", raw, err)
	}
	// Um arquivo ilegível é tratado como vazio, e a gravação o conserta
	if err := os.WriteFile(path, []byte("language: [quebrado"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := LoadConfig(); cfg.Language != "" {
		t.Fatalf("arquivo ilegível devia valer como vazio: %+v", cfg)
	}
	if err := SaveLanguage("en"); err != nil || LoadConfig().Language != "en" {
		t.Fatalf("a gravação devia consertar o arquivo: %v, %+v", err, LoadConfig())
	}
}

func TestLanguageNames(t *testing.T) {
	for _, lang := range Languages {
		if LanguageName(lang) == "" {
			t.Errorf("o idioma %q não tem nome", lang)
		}
		if parsed, ok := ParseLanguage(lang); !ok || parsed != lang {
			t.Errorf("ParseLanguage(%q) = %q, %v", lang, parsed, ok)
		}
	}
	if Languages[0] != DefaultLanguage || len(Languages) != 5 {
		t.Errorf("os idiomas são cinco, com o português na frente: %v", Languages)
	}
	if _, ok := ParseLanguage("de"); ok {
		t.Error("alemão não é um idioma do Girus")
	}
}

func TestYes(t *testing.T) {
	for _, answer := range []string{"s", "sim", "si", "sí", "y", "yes", "o", "oui", "是"} {
		if !Yes(answer) {
			t.Errorf("%q devia valer como sim", answer)
		}
	}
	for _, answer := range []string{"", "n", "não", "no", "non", "否", "talvez"} {
		if Yes(answer) {
			t.Errorf("%q não devia valer como sim", answer)
		}
	}
}
