package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/helpers"
	"github.com/badtuxx/girus-cli/internal/lab"
	"github.com/badtuxx/girus-cli/internal/repo"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

var labCmd = &cobra.Command{
	Use:   "lab",
	Short: common.T("Gerencia laboratórios", "Gestiona laboratorios"),
	Long:  common.T(`Gerencia laboratórios, permitindo listar, instalar e remover laboratórios dos repositórios configurados.`, `Gestiona laboratorios, permitiendo listar, instalar y eliminar laboratorios de los repositorios configurados.`),
}

var labListCmd = &cobra.Command{
	Use:   "list",
	Short: common.T("Lista todos os laboratórios disponíveis", "Lista todos los laboratorios disponibles"),
	Long:  common.T(`Lista todos os laboratórios disponíveis em todos os repositórios configurados.`, `Lista todos los laboratorios disponibles en todos los repositorios configurados.`),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Criar formatadores de cores
		red := color.New(color.FgRed).SprintFunc()
		cyan := color.New(color.FgCyan).SprintFunc()
		magenta := color.New(color.FgMagenta).SprintFunc()
		headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()

		rm, err := repo.NewRepositoryManager()
		if err != nil {
			return fmt.Errorf("%s %v", red(common.T("ERRO:", "ERROR:")), err)
		}

		lm, err := repo.NewLabManager(rm)
		if err != nil {
			return fmt.Errorf("%s %v", red(common.T("ERRO:", "ERROR:")), err)
		}

		labs, err := lm.ListLabs()
		if err != nil {
			return fmt.Errorf("%s %v", red(common.T("ERRO:", "ERROR:")), err)
		}

		fmt.Println(headerColor(common.T("LABORATÓRIOS DISPONÍVEIS", "LABORATORIOS DISPONIBLES")))
		fmt.Println(strings.Repeat("─", 80))

		if len(labs) == 0 {
			fmt.Println(common.T("Nenhum laboratório disponível.", "Ningún laboratorio disponible."))
			return nil
		}

		rows := [][]string{labTableHeader(cyan)}
		for repoName, entries := range labs {
			for _, entry := range entries {
				rows = append(rows, []string{magenta(entry.ID), entry.Version, repoName, entry.Description})
			}
		}
		helpers.Table(os.Stdout, 3, rows)

		return nil
	},
}

var labInstallCmd = &cobra.Command{
	Use:   "install " + common.Tr("[repositório] [laboratório]"),
	Short: common.T("Instala um laboratório", "Instala un laboratorio"),
	Long:  common.T(`Instala um laboratório específico de um repositório.`, `Instala un laboratorio específico de un repositorio.`),
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Criar formatadores de cores
		red := color.New(color.FgRed).SprintFunc()
		magenta := color.New(color.FgMagenta).SprintFunc()
		headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()

		repoName := args[0]
		labName := args[1]
		version, _ := cmd.Flags().GetString("version")
		verbose, _ := cmd.Flags().GetBool("verbose")

		rm, err := repo.NewRepositoryManager()
		if err != nil {
			return fmt.Errorf("%s %v", red(common.T("ERRO:", "ERROR:")), err)
		}

		lm, err := repo.NewLabManager(rm)
		if err != nil {
			return fmt.Errorf("%s %v", red(common.T("ERRO:", "ERROR:")), err)
		}

		fmt.Println(headerColor(common.T("INSTALANDO LABORATÓRIO", "INSTALANDO LABORATORIO")))
		fmt.Println(strings.Repeat("─", 80))
		fmt.Printf(common.T("Instalando laboratório %s do repositório %s...\n", "Instalando el laboratorio %s del repositorio %s...\n"), magenta(labName), magenta(repoName))

		if source, err := rm.GetRepository(repoName); err == nil && !repo.Official(source.URL) && !confirmUnofficial(source.URL) {
			return errors.New(common.T("instalação cancelada", "instalación cancelada"))
		}

		labFile, err := lm.DownloadLab(repoName, labName, version)
		if err != nil {
			return fmt.Errorf("%s %v", red(common.T("ERRO:", "ERROR:")), err)
		}

		// Aplica o template no cluster e reinicia o backend para carregá-lo.
		// Em caso de falha, AddLabFromFile mostra o erro e encerra com código 1.
		lab.AddLabFromFile(labFile, verbose)

		return nil
	},
}

var labSearchCmd = &cobra.Command{
	Use:   "search " + common.Tr("[termo]"),
	Short: common.T("Busca laboratórios por termo", "Busca laboratorios por término"),
	Long:  common.T(`Busca laboratórios por termo, procurando em nomes, descrições e tags`, `Busca laboratorios por término, buscando en nombres, descripciones y etiquetas`),
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Criar formatadores de cores
		red := color.New(color.FgRed).SprintFunc()
		cyan := color.New(color.FgCyan).SprintFunc()
		magenta := color.New(color.FgMagenta).SprintFunc()
		headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()

		term := strings.ToLower(args[0])

		rm, err := repo.NewRepositoryManager()
		if err != nil {
			return fmt.Errorf(common.Tr("%s %s: %v"), red(common.T("ERRO:", "ERROR:")), common.T("Erro ao criar gerenciador de repositórios", "Error al crear el gestor de repositorios"), err)
		}

		lm, err := repo.NewLabManager(rm)
		if err != nil {
			return fmt.Errorf(common.Tr("%s %s: %v"), red(common.T("ERRO:", "ERROR:")), common.T("Erro ao criar gerenciador de laboratórios", "Error al crear el gestor de laboratorios"), err)
		}

		labs, err := lm.ListLabs()
		if err != nil {
			return fmt.Errorf(common.Tr("%s %s: %v"), red(common.T("ERRO:", "ERROR:")), common.T("Erro ao listar laboratórios", "Error al listar laboratorios"), err)
		}

		fmt.Println(headerColor(common.T("BUSCA DE LABORATÓRIOS", "BÚSQUEDA DE LABORATORIOS")))
		fmt.Println(strings.Repeat("─", 80))
		fmt.Printf(common.T("Buscando por: %s\n\n", "Buscando por: %s\n\n"), magenta(term))

		rows := [][]string{labTableHeader(cyan)}

		found := false
		for repoName, entries := range labs {
			for _, entry := range entries {
				// Verifica se o termo está no título, descrição ou tags
				if containsCaseInsensitive(entry.Title, term) ||
					containsCaseInsensitive(entry.Description, term) ||
					containsCaseInsensitive(entry.Tags, term) {
					rows = append(rows, []string{magenta(entry.ID), entry.Version, repoName, entry.Description})
					found = true
				}
			}
		}

		helpers.Table(os.Stdout, 3, rows)

		if !found {
			fmt.Printf("\n%s %s '%s'\n",
				red(common.T("AVISO:", "AVISO:")), common.T("Nenhum laboratório encontrado para o termo", "No se encontró ningún laboratorio para el término"), magenta(term))
		}

		return nil
	},
}

func init() {
	labCmd.AddCommand(labListCmd, labInstallCmd, labSearchCmd)

	// Flags para os comandos
	labInstallCmd.Flags().String("version", "", common.T("Versão específica do laboratório", "Versión específica del laboratorio"))
	labInstallCmd.Flags().BoolP("verbose", "v", false, common.T("Modo detalhado com output completo", "Modo detallado con salida completa"))
}

// labTableHeader é o cabeçalho das tabelas de laboratórios. As colunas são alinhadas
// pela largura de exibição, para os idiomas e as cores não desalinharem a tabela.
func labTableHeader(paint func(a ...interface{}) string) []string {
	return []string{paint(common.Tr("NOME")), paint(common.Tr("VERSÃO")), paint(common.Tr("REPOSITÓRIO")), paint(common.Tr("DESCRIÇÃO"))}
}

// containsCaseInsensitive verifica se uma string está contida em outra, ignorando maiúsculas/minúsculas
func containsCaseInsensitive(s interface{}, term string) bool {
	switch v := s.(type) {
	case string:
		return strings.Contains(strings.ToLower(v), term)
	case []string:
		for _, str := range v {
			if strings.Contains(strings.ToLower(str), term) {
				return true
			}
		}
	}
	return false
}
