package common

import (
	"fmt"
	"io"
	"strings"
)

// DefaultLanguage é o idioma em que o Girus foi escrito, e o que vale quando nada
// foi escolhido
const DefaultLanguage = "pt"

// Languages são os idiomas do terminal, na ordem em que girus language os mostra
var Languages = []string{"pt", "es", "en", "fr", "zh"}

// languageNames é o nome de cada idioma, escrito nele mesmo
var languageNames = map[string]string{
	"pt": "Português do Brasil",
	"es": "Español",
	"en": "English",
	"fr": "Français",
	"zh": "简体中文",
}

// LanguageName devolve o nome de um idioma, escrito nele mesmo
func LanguageName(lang string) string { return languageNames[lang] }

// LanguageCode é o código que o terminal mostra para um idioma. O português do
// Girus é o do Brasil, e o código diz isso; por dentro, e no arquivo de
// configuração, ele continua "pt", que ParseLanguage também aceita como "pt-BR".
func LanguageCode(lang string) string {
	if lang == "pt" {
		return "pt-BR"
	}
	return lang
}

// LanguageCodes são os códigos de Languages, como o terminal os mostra
func LanguageCodes() []string {
	codes := make([]string, len(Languages))
	for i, lang := range Languages {
		codes[i] = LanguageCode(lang)
	}
	return codes
}

var language = DefaultLanguage

// ParseLanguage reconhece um idioma do Girus em um valor como "en", "en-US" ou
// "zh_CN.UTF-8". O segundo retorno é false quando o valor não é um dos idiomas.
func ParseLanguage(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if i := strings.IndexAny(value, "-_.@"); i > 0 {
		value = value[:i]
	}
	if _, known := languageNames[value]; known {
		return value, true
	}
	return "", false
}

// SetLanguage define o idioma atual do CLI. Um valor desconhecido vale o português.
func SetLanguage(lang string) {
	if lang == "" {
		return
	}
	if parsed, ok := ParseLanguage(lang); ok {
		language = parsed
		return
	}
	language = DefaultLanguage
}

// Lang retorna o idioma atual
func Lang() string { return language }

// flagLanguage procura a flag global --lang na linha de comando. O idioma precisa
// estar decidido antes de o cobra montar os comandos, porque os textos de ajuda são
// traduzidos nesse momento.
func flagLanguage(args []string) (string, bool) {
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if value, found := strings.CutPrefix(arg, "--lang="); found {
			return value, true
		}
		if arg == "--lang" && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// ResolveLanguage escolhe o idioma: a flag --lang, depois a variável GIRUS_LANG,
// depois o language do arquivo de configuração e, por fim, o português. A primeira
// fonte preenchida decide, e um valor desconhecido nela vale o português. O locale do
// sistema não entra: muita gente usa o terminal em en_US e quer o Girus em português.
//
// chosen diz se o idioma veio de uma escolha válida. Um valor desconhecido não conta
// como escolha: o instalador antigo, rodado por "curl | bash", deixa no arquivo de
// configuração um language que não é idioma nenhum.
func ResolveLanguage(args []string, getenv func(string) string, configured string) (lang string, chosen bool) {
	value, found := flagLanguage(args)
	if !found || strings.TrimSpace(value) == "" {
		value = getenv("GIRUS_LANG")
	}
	if strings.TrimSpace(value) == "" {
		value = configured
	}
	if parsed, ok := ParseLanguage(value); ok {
		return parsed, true
	}
	return DefaultLanguage, false
}

// LocaleLanguage devolve o idioma que o locale do sistema indica, quando é um dos
// idiomas do Girus além do português. Vale a primeira variável preenchida, na ordem
// do POSIX: LC_ALL, LC_MESSAGES, LANG.
func LocaleLanguage(getenv func(string) string) string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		value := strings.TrimSpace(getenv(name))
		if value == "" {
			continue
		}
		if lang, ok := ParseLanguage(value); ok && lang != DefaultLanguage {
			return lang
		}
		return ""
	}
	return ""
}

// languageHints é a dica de cada idioma, escrita nele mesmo: quem a lê ainda está
// com o Girus em português
var languageHints = map[string]string{
	"en": "Tip: run `girus language en` to use Girus in English.",
	"es": "Sugerencia: ejecute `girus language es` para usar Girus en español.",
	"fr": "Astuce : lancez `girus language fr` pour utiliser Girus en français.",
	"zh": "提示：运行 `girus language zh`，即可使用中文版 Girus。",
}

// LanguageHint devolve a linha que sugere trocar de idioma, ou vazio quando não há o
// que sugerir: o aluno já escolheu um idioma, o locale não indica outro, ou a dica
// já foi mostrada uma vez.
func LanguageHint(chosen bool, getenv func(string) string, cfg *Config) string {
	if chosen || cfg == nil || cfg.LanguageHintShown {
		return ""
	}
	return languageHints[LocaleLanguage(getenv)]
}

// ShowLanguageHint escreve a dica de idioma em w, se houver uma para mostrar, e
// devolve se escreveu. A dica só sai depois de gravado no arquivo de configuração que
// ela já foi mostrada: se não der para gravar, é melhor não mostrar do que repetir a
// cada comando.
func ShowLanguageHint(w io.Writer, getenv func(string) string) bool {
	hint := LanguageHint(languageChosen, getenv, LoadConfig())
	if hint == "" || MarkLanguageHintShown() != nil {
		return false
	}
	fmt.Fprintln(w, hint)
	return true
}
