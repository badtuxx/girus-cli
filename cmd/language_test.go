package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badtuxx/girus-cli/internal/common"
)

// capture devolve o que a função escreveu na saída padrão
func capture(t *testing.T, run func()) string {
	t.Helper()
	old := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	done := make(chan string)
	go func() {
		out, _ := io.ReadAll(reader)
		done <- string(out)
	}()
	run()
	os.Stdout = old
	writer.Close()
	return <-done
}

// home dá ao teste uma pasta pessoal só dele: o arquivo de configuração de quem roda
// os testes nunca é lido nem gravado
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("GIRUS_LANG", "")
	old := common.Lang()
	t.Cleanup(func() { common.SetLanguage(old) })
	return filepath.Join(dir, ".girus", "config.yaml")
}

func TestLanguageCommandShowsCurrentAndAvailable(t *testing.T) {
	home(t)
	common.SetLanguage("pt")
	out := capture(t, func() {
		if err := languageCmd.RunE(languageCmd, nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "Idioma em uso: Português do Brasil (pt-BR)") || !strings.Contains(out, "girus language <idioma>") {
		t.Errorf("saída inesperada:\n%s", out)
	}
	for _, lang := range common.Languages {
		if !strings.Contains(out, fmt.Sprintf(" %-5s  %s", common.LanguageCode(lang), common.LanguageName(lang))) {
			t.Errorf("faltou o idioma %s em:\n%s", lang, out)
		}
	}
	if strings.Count(out, "* ") != 1 || !strings.Contains(out, "* pt-BR  Português do Brasil") {
		t.Errorf("só o idioma em uso leva a marca:\n%s", out)
	}
	// Em outro idioma, a mesma tela sai nele
	common.SetLanguage("zh")
	out = capture(t, func() { _ = languageCmd.RunE(languageCmd, nil) })
	if !strings.Contains(out, "当前语言：简体中文（zh）") || !strings.Contains(out, "* zh     简体中文") {
		t.Errorf("saída em chinês inesperada:\n%s", out)
	}
}

func TestLanguageCommandSavesTheChoice(t *testing.T) {
	path := home(t)
	common.SetLanguage("pt")
	for _, c := range []struct{ arg, lang, confirmation string }{
		{"en", "en", "The Girus language is now English (en)."},
		{"FR", "fr", "La langue de Girus est maintenant Français (fr)."},
		{"zh_CN", "zh", "Girus 的语言现在是 简体中文（zh）。"},
		{"es", "es", "El idioma de Girus ahora es Español (es)."},
		{"pt", "pt", "O idioma do Girus agora é Português do Brasil (pt-BR)."},
		{"pt-BR", "pt", "O idioma do Girus agora é Português do Brasil (pt-BR)."},
	} {
		out := capture(t, func() {
			if err := languageCmd.RunE(languageCmd, []string{c.arg}); err != nil {
				t.Errorf("%s: %v", c.arg, err)
			}
		})
		// A confirmação já sai no idioma escolhido
		if strings.TrimSpace(out) != c.confirmation {
			t.Errorf("%s: confirmação %q, esperava %q", c.arg, out, c.confirmation)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), "language: "+c.lang+"\n") {
			t.Errorf("%s: o arquivo de configuração devia guardar %s: %q (%v)", c.arg, c.lang, raw, err)
		}
		if cfg := common.LoadConfig(); cfg.Language != c.lang {
			t.Errorf("%s: idioma lido de volta: %q", c.arg, cfg.Language)
		}
	}
}

func TestLanguageCommandRefusesUnknownLanguage(t *testing.T) {
	path := home(t)
	common.SetLanguage("pt")
	err := languageCmd.RunE(languageCmd, []string{"klingon"})
	if err == nil || !strings.Contains(err.Error(), "klingon") || !strings.Contains(err.Error(), "pt-BR, es, en, fr, zh") {
		t.Fatalf("um idioma desconhecido devia ser recusado, dizendo os disponíveis: %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Error("nada devia ser gravado para um idioma desconhecido")
	}
	if common.Lang() != "pt" {
		t.Errorf("o idioma em uso não devia mudar: %q", common.Lang())
	}
}

// Quando GIRUS_LANG aponta para outro idioma, a escolha é gravada, mas o aluno fica
// sabendo que a variável vale antes do arquivo
func TestLanguageCommandWarnsAboutTheVariable(t *testing.T) {
	home(t)
	common.SetLanguage("pt")
	t.Setenv("GIRUS_LANG", "en")
	out := capture(t, func() { _ = languageCmd.RunE(languageCmd, []string{"fr"}) })
	if !strings.Contains(out, "GIRUS_LANG") || strings.Count(strings.TrimSpace(out), "\n") != 1 {
		t.Errorf("faltou o aviso sobre GIRUS_LANG:\n%s", out)
	}
}

// A flag global --lang existe em todos os comandos, e o comando language está na raiz
func TestLanguageFlagIsGlobal(t *testing.T) {
	if flag := rootCmd.PersistentFlags().Lookup("lang"); flag == nil || flag.Shorthand != "" {
		t.Fatal("a raiz precisa da flag persistente --lang")
	}
	for _, args := range [][]string{{"status"}, {"list", "labs"}, {"lab", "install"}, {"language"}} {
		found, _, err := rootCmd.Find(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if err := found.ParseFlags([]string{"--lang", "fr"}); err != nil {
			t.Errorf("%v: --lang devia ser aceita: %v", args, err)
		}
	}
	found, _, err := rootCmd.Find([]string{"language"})
	if err != nil || found != languageCmd {
		t.Fatalf("girus language não está na raiz: %v", err)
	}
}

// A descrição de --help é dada pelo cobra em inglês e passa pelo catálogo: em
// português fica como sempre foi
func TestHelpFlagKeepsItsTextInPortuguese(t *testing.T) {
	old := common.Lang()
	defer common.SetLanguage(old)
	common.SetLanguage("pt")
	localizeHelpFlags(rootCmd)
	for _, cmd := range []string{"girus", "status", "language"} {
		target := rootCmd
		if cmd != "girus" {
			target, _, _ = rootCmd.Find([]string{cmd})
		}
		flag := target.Flags().Lookup("help")
		if flag == nil || flag.Shorthand != "h" || flag.Usage != "help for "+cmd {
			t.Errorf("%s: flag de ajuda inesperada: %+v", cmd, flag)
		}
	}
}

func TestMain(m *testing.M) {
	// Os textos conferidos nos testes deste pacote são os do português
	common.SetLanguage("pt")
	os.Exit(m.Run())
}
