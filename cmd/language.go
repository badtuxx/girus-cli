package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/badtuxx/girus-cli/internal/common"
)

var languageCmd = &cobra.Command{
	Use:   "language " + common.Tr("[idioma]"),
	Short: common.Tr("Mostra ou troca o idioma do Girus"),
	Long: common.Tr(`Sem argumento, mostra o idioma em uso e os idiomas disponíveis. Com um idioma, grava
a escolha em ~/.girus/config.yaml:

  girus language
  girus language en

Para uma execução só, use a flag --lang ou a variável GIRUS_LANG. A ordem é: --lang,
GIRUS_LANG, o arquivo de configuração e, por fim, o português. O idioma do sistema
não troca o idioma do Girus.`),
	Args:         cobra.MaximumNArgs(1),
	ValidArgs:    common.Languages,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			printLanguages()
			return nil
		}
		lang, ok := common.ParseLanguage(args[0])
		if !ok {
			return fmt.Errorf(common.Tr("idioma desconhecido: %q. Os idiomas disponíveis são: %s"), args[0], strings.Join(common.LanguageCodes(), ", "))
		}
		if err := common.SaveLanguage(lang); err != nil {
			return fmt.Errorf(common.Tr("não foi possível gravar o idioma: %v"), err)
		}
		// A confirmação já sai no idioma escolhido
		common.SetLanguage(lang)
		fmt.Printf(common.Tr("O idioma do Girus agora é %s (%s).\n"), common.LanguageName(lang), common.LanguageCode(lang))
		if other, set := common.ParseLanguage(os.Getenv("GIRUS_LANG")); set && other != lang {
			fmt.Printf(common.Tr("A variável GIRUS_LANG está definida como %s e vale antes do arquivo de configuração.\n"), other)
		}
		return nil
	},
}

// printLanguages mostra o idioma em uso e os disponíveis
func printLanguages() {
	current := common.Lang()
	fmt.Printf(common.Tr("Idioma em uso: %s (%s)\n"), common.LanguageName(current), common.LanguageCode(current))
	fmt.Println(common.Tr("Idiomas disponíveis:"))
	for _, lang := range common.Languages {
		mark := " "
		if lang == current {
			mark = "*"
		}
		fmt.Printf("  %s %-5s  %s\n", mark, common.LanguageCode(lang), common.LanguageName(lang))
	}
	fmt.Println(common.Tr("Para trocar: girus language <idioma>"))
}

// executed é o comando que rodou nesta execução
var executed *cobra.Command

// LanguageHint mostra, uma vez só, como trocar o idioma do Girus, quando o idioma do
// sistema é um dos outros que o Girus fala e o aluno ainda não escolheu nenhum. A
// dica sai no idioma do sistema e vai para a saída de erro, para não entrar no que
// um script lê. Sem terminal ninguém a leria: ela fica para a próxima vez.
func LanguageHint() {
	if executed != nil {
		switch executed.Name() {
		// Quem está no comando de idioma já achou o caminho; os outros são comandos
		// internos, que ninguém lê
		case languageCmd.Name(), cleanOpenCmd.Name(), cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd, "completion":
			return
		}
		if parent := executed.Parent(); parent != nil && parent.Name() == "completion" {
			return
		}
	}
	if !isatty.IsTerminal(os.Stderr.Fd()) && !isatty.IsCygwinTerminal(os.Stderr.Fd()) {
		return
	}
	common.ShowLanguageHint(os.Stderr, os.Getenv)
}

func init() {
	rootCmd.AddCommand(languageCmd)
}
