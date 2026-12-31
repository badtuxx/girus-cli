package cmd

import (
	"fmt"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/badtuxx/girus-cli/internal/browser"
	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/tui"
)

var rootCmd = &cobra.Command{
	Use:   "girus",
	Short: common.T("GIRUS - Plataforma de Laboratórios Interativos", "GIRUS - Plataforma de laboratorios interactivos"),
	Long: common.T(`GIRUS é uma plataforma open-source de laboratórios interativos que permite a criação,
gerenciamento e execução de ambientes de aprendizado prático para tecnologias como Linux,
Docker, Kubernetes, Terraform e outras ferramentas essenciais para profissionais de DevOps,
SRE, Dev e Platform Engineering.`,
		`GIRUS es una plataforma de código abierto para laboratorios interactivos que permite crear,
gestionar y ejecutar entornos de aprendizaje práctico para tecnologías como Linux,
Docker, Kubernetes, Terraform y otras herramientas esenciales para profesionales de DevOps,
SRE, Dev y Platform Engineering.`),
	Args:          cobra.NoArgs,
	SilenceErrors: true,
}

// runHome abre o painel. Em scripts e pipes, girus sem argumentos segue mostrando a ajuda.
func runHome(cmd *cobra.Command, _ []string) error {
	if !interactive() {
		return cmd.Help()
	}
	cmd.SilenceUsage = true
	ctx := cmd.Context()
	version := common.Version
	if version == "" {
		version = "dev"
	}
	account := refreshAccount(ctx)
	choice, err := tui.Home(ctx, version, account)
	if err != nil {
		return err
	}
	switch choice {
	case tui.ChoiceOnCall:
		return runOnCall(ctx)
	case tui.ChoiceNext:
		if err := ensureBackend(ctx); err != nil {
			return err
		}
		// O nome já foi conferido por buildAccount, e openGirus confere de novo
		return openGirus(ctx, "/lab/"+account.NextLab)
	case tui.ChoiceBrowser:
		if err := ensureBackend(ctx); err != nil {
			return err
		}
		return openGirus(ctx, "/labs")
	case tui.ChoiceCreate:
		createClusterCmd.Run(createClusterCmd, nil)
	case tui.ChoiceDoctor:
		return doctorCmd.RunE(cmd, nil)
	case tui.ChoiceHelp:
		return cmd.Help()
	}
	return nil
}

// localizeHelpFlags dá à flag --help de cada comando a descrição no idioma em uso. O
// cobra a escreve em inglês ("help for girus"), e é esse texto que serve de chave no
// catálogo: em português nada muda.
func localizeHelpFlags(cmd *cobra.Command) {
	if cmd.Flags().Lookup("help") == nil {
		cmd.Flags().BoolP("help", "h", false, fmt.Sprintf(common.Tr("help for %s"), cmd.Name()))
	}
	for _, sub := range cmd.Commands() {
		localizeHelpFlags(sub)
	}
}

// Execute executa o comando raiz
func Execute() error {
	// Uma página de abertura que sobrou de outra execução não fica no disco
	browser.Sweep(time.Minute)
	localizeHelpFlags(rootCmd)
	var err error
	executed, err = rootCmd.ExecuteC()
	return err
}

func init() {
	rootCmd.RunE = runHome

	// Criar formatadores de cores
	magenta := color.New(color.FgMagenta).SprintFunc()
	cyan := color.New(color.FgCyan).SprintFunc()
	headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()

	// Customizar templates de help
	cobra.AddTemplateFunc("magenta", func(s string) string {
		return magenta(s)
	})

	cobra.AddTemplateFunc("cyan", func(s string) string {
		return cyan(s)
	})

	cobra.AddTemplateFunc("header", func(s string) string {
		return headerColor(s)
	})

	// Template personalizado para o help principal
	rootCmd.SetUsageTemplate(fmt.Sprintf(`{{header "%s"}}

{{.Long}}

{{header "%s"}}
  {{magenta .Use}}

{{header "%s"}}{{range .Commands}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{magenta .Name | printf "%%-12s"}} {{.Short}}{{end}}{{end}}

{{header "%s"}}
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}

%s`,
		common.T("GIRUS - Plataforma de Laboratórios Interativos", "GIRUS - Plataforma de laboratorios interactivos"),
		common.T("Usage:", "Uso:"),
		common.T("Available Commands:", "Comandos disponibles:"),
		common.T("Flags:", "Opciones:"),
		common.T("Use \"girus [command] --help\" for more information about a command.", "Use \"girus [command] --help\" para obtener más información sobre un comando.")))

	// Template personalizado para o help de comandos
	rootCmd.SetHelpTemplate(fmt.Sprintf(`{{header .Name}} - {{.Short}}

{{.Long}}

{{header "%s"}}
  {{magenta .UseLine}}

{{if .HasAvailableSubCommands}}{{header "%s"}}{{range .Commands}}{{if .IsAvailableCommand}}
  {{magenta .Name | printf "%%-12s"}} {{.Short}}{{end}}{{end}}
{{end}}

{{if .HasAvailableLocalFlags}}{{header "%s"}}
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}

{{if .HasAvailableInheritedFlags}}{{header "%s"}}
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}
`,
		common.T("Usage:", "Uso:"),
		common.T("Available Commands:", "Comandos disponibles:"),
		common.T("Flags:", "Opciones:"),
		common.T("Global Flags:", "Opciones globales:")))

	// Adiciona os comandos
	rootCmd.AddCommand(createCmd)
	rootCmd.AddCommand(deleteCmd)
	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(labCmd)
	rootCmd.AddCommand(repoCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.AddCommand(startCmd)

	// Não adicionar updateCmd aqui, pois já é adicionado no update.go

	// Configura flags globais
	rootCmd.PersistentFlags().StringP("config", "c", "", common.T("arquivo de configuração (padrão: $HOME/.girus/config.yaml)", "archivo de configuración (predeterminado: $HOME/.girus/config.yaml)"))
	// O valor é lido antes, na carga do pacote common: os textos de ajuda dos comandos
	// já são montados no idioma pedido. A flag existe aqui para o cobra aceitá-la e
	// mostrá-la na ajuda.
	rootCmd.PersistentFlags().String("lang", "", common.Tr("idioma do Girus nesta execução: pt, es, en, fr ou zh"))
}
