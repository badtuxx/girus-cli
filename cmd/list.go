package cmd

import (
	"fmt"
	"github.com/badtuxx/girus-cli/internal/k8s"
	"os"
	"os/exec"
	"strings"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/live"
	"github.com/badtuxx/girus-cli/internal/repo"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

var (
	listRepoIndexURL string
)

var listCmd = &cobra.Command{
	Use:   "list [subcommand]",
	Short: common.T("Comandos para listar recursos", "Comandos para listar recursos"),
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Help()
	},
}

var listClustersCmd = &cobra.Command{
	Use:   "clusters",
	Short: common.T("Lista os clusters Kind disponíveis", "Lista los clústeres Kind disponibles"),
	Long:  common.T("Lista todos os clusters Kind disponíveis no sistema, destacando os que executam o Girus.", "Lista todos los clústeres Kind disponibles en el sistema, destacando los que ejecutan Girus."),
	Run: func(cmd *cobra.Command, args []string) {

		fmt.Println(headerColor(common.T("CLUSTERS KIND", "CLÚSTERES KIND")))
		fmt.Println(strings.Repeat("─", 80))
		fmt.Println(common.T("Obtendo lista de clusters Kind...", "Obteniendo la lista de clústeres Kind..."))

		getCmd := exec.Command("kind", "get", "clusters")
		output, err := getCmd.Output()
		if err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("%s %s: %v\n"), red(common.T("ERRO:", "ERROR:")), common.T("Erro ao obter clusters Kind", "Error al obtener los clústeres Kind"), err)
			os.Exit(1)
		}

		clusters := strings.Split(strings.TrimSpace(string(output)), "\n")

		if len(clusters) == 0 || (len(clusters) == 1 && clusters[0] == "") {
			fmt.Println(common.T("Nenhum cluster Kind encontrado.", "No se encontró ningún clúster Kind."))
			return
		}

		fmt.Println("\n" + headerColor(common.T("Clusters Kind disponíveis:", "Clústeres Kind disponibles:")))

		for _, cluster := range clusters {
			if cluster == "" {
				continue
			}

			// Consulta cada cluster pelo contexto dele, sem trocar o contexto atual do aluno
			clusterContext := fmt.Sprintf("kind-%s", cluster)

			// Verificar se o namespace girus existe
			checkCmd := exec.Command("kubectl", "--context", clusterContext, "get", "namespace", "girus", "--no-headers", "--ignore-not-found")
			checkOutput, _ := checkCmd.Output()

			isGirus := strings.Contains(string(checkOutput), "girus")

			if isGirus {
				fmt.Printf(common.Tr("%s Cluster %s (%s)\n"), green(common.T("ATIVO", "ACTIVO")), magenta(cluster), common.Tr("cluster Girus"))

				// Verificar o status dos pods no namespace girus
				podsCmd := exec.Command("kubectl", "--context", clusterContext, "get", "pods", "-n", "girus", "-o", "custom-columns=NAME:.metadata.name,STATUS:.status.phase,READY:.status.containerStatuses[0].ready", "--no-headers")
				podsOutput, _ := podsCmd.Output()

				if len(podsOutput) > 0 {
					fmt.Println("   " + cyan(common.T("Pods:", "Pods:")))
					podLines := strings.Split(strings.TrimSpace(string(podsOutput)), "\n")
					for _, podLine := range podLines {
						if podLine != "" {
							fmt.Printf("   └─ %s\n", podLine)
						}
					}
				}
			} else {
				fmt.Printf(common.Tr("%s Cluster %s (%s)\n"), red(common.T("INATIVO", "INACTIVO")), magenta(cluster), common.Tr("cluster não-Girus"))
			}
		}
	},
}

// Para compatibilidade, mantemos o comando singular, mas ele chamará o plural
var listClusterCmd = &cobra.Command{
	Use:    "cluster",
	Short:  common.T("Lista os clusters Kind disponíveis (alias para 'clusters')", "Lista los clústeres Kind disponibles (alias de 'clusters')"),
	Hidden: true,
	Run: func(cmd *cobra.Command, args []string) {
		listClustersCmd.Run(cmd, args)
	},
}

// Estrutura para processar o JSON dos templates de laboratório
type LabTemplate struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Duration    string `json:"duration"`
}

type LabListResponse struct {
	Templates []LabTemplate `json:"templates"`
}

var listLabsCmd = &cobra.Command{
	Use:   "labs",
	Short: common.T("Lista os laboratórios disponíveis no Girus", "Lista los laboratorios disponibles en Girus"),
	Long:  common.T("Lista todos os laboratórios disponíveis no cluster Girus ativo.", "Lista todos los laboratorios disponibles en el clúster Girus activo."),
	Run: func(cmd *cobra.Command, args []string) {
		// Criar formatadores de cores
		red := color.New(color.FgRed).SprintFunc()
		cyan := color.New(color.FgCyan).SprintFunc()
		magenta := color.New(color.FgMagenta).SprintFunc()
		yellow := color.New(color.FgYellow).SprintFunc()
		headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()
		bold := color.New(color.Bold).SprintFunc()

		fmt.Println(headerColor(common.T("LABORATÓRIOS DISPONÍVEIS", "LABORATORIOS DISPONIBLES")))
		fmt.Println(strings.Repeat("─", 80))
		fmt.Println(common.T("Obtendo lista de laboratórios do Girus...", "Obteniendo la lista de laboratorios de Girus..."))

		// Verificar se há um cluster Girus ativo
		checkCmd := k8s.Kubectl("get", "namespace", "girus", "--no-headers", "--ignore-not-found")
		checkOutput, err := checkCmd.Output()
		if err != nil || !strings.Contains(string(checkOutput), "girus") {
			fmt.Fprintf(os.Stderr, "%s %s\n", red(common.T("ERRO:", "ERROR:")), common.T("Nenhum cluster Girus ativo encontrado", "No se encontró ningún clúster Girus activo"))
			fmt.Println(common.T("Use 'girus create cluster' para criar um cluster ou 'girus list clusters' para ver os clusters disponíveis.", "Use 'girus create cluster' para crear un clúster o 'girus list clusters' para ver los clústeres disponibles."))
			os.Exit(1)
		}

		// Verificar o pod do backend
		backendCmd := k8s.Kubectl("get", "pods", "-n", "girus", "-l", "app=girus-backend", "-o", "jsonpath={.items[0].status.phase}")
		backendOutput, err := backendCmd.Output()
		if err != nil || string(backendOutput) != "Running" {
			fmt.Fprintf(os.Stderr, "%s %s\n", red(common.T("ERRO:", "ERROR:")), common.T("O backend do Girus não está em execução", "El backend de Girus no está en ejecución"))
			fmt.Println(common.T("Verifique o status dos pods com 'kubectl get pods -n girus'", "Verifique el estado de los pods con 'kubectl get pods -n girus'"))
			os.Exit(1)
		}

		// A lista vem da API, pelo mesmo cliente do resto do CLI: é ele quem assina as
		// chamadas com o token do cluster. Se a conexão com o Girus caiu, ela é refeita antes.
		ctx := commandContext(cmd)
		if err := ensureBackend(ctx); err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("%s %s: %v\n"), red(common.T("ERRO:", "ERROR:")), common.T("Erro ao obter a lista de laboratórios", "Error al obtener la lista de laboratorios"), err)
			os.Exit(1)
		}
		installed, err := live.Labs(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("%s %s: %v\n"), red(common.T("ERRO:", "ERROR:")), common.T("Erro ao obter a lista de laboratórios", "Error al obtener la lista de laboratorios"), err)
			fmt.Println(common.T("Verifique se o serviço do backend está respondendo.", "Verifique si el servicio del backend está respondiendo."))
			os.Exit(1)
		}
		var response LabListResponse
		for _, lab := range installed {
			response.Templates = append(response.Templates, LabTemplate{Name: lab.Name, Title: lab.Title, Description: lab.Description, Duration: lab.Duration})
		}

		// Exibir a lista de laboratórios
		if len(response.Templates) == 0 {
			fmt.Printf("\n%s %s\n", yellow(common.T("AVISO:", "AVISO:")), common.T("Nenhum laboratório disponível.", "Ningún laboratorio disponible."))
			return
		}

		fmt.Println("\n" + headerColor(common.T("Laboratórios disponíveis:", "Laboratorios disponibles:")))

		for i, lab := range response.Templates {
			fmt.Printf("%d. %s", i+1, bold(lab.Title))
			if lab.Duration != "" {
				fmt.Printf(" (%s)", lab.Duration)
			}
			fmt.Println()
			fmt.Printf(common.Tr("   %s: %s\n"), cyan("ID"), magenta(lab.Name))
			if lab.Description != "" {
				fmt.Printf("   %s\n", lab.Description)
			}
			fmt.Println()
		}

		fmt.Println("\n" + common.T("Para criar um laboratório, use:", "Para crear un laboratorio, use:"))
		fmt.Println("  " + magenta("girus create lab <lab-id>"))
	},
}

// Comando para listar laboratórios do repositório remoto
var listRepoLabsCmd = &cobra.Command{
	Use:   "repo-labs",
	Short: common.T("Lista os laboratórios disponíveis no repositório remoto", "Lista los laboratorios disponibles en el repositorio remoto"),
	Long:  common.T("Lista todos os laboratórios disponíveis no repositório remoto do GIRUS.", "Lista todos los laboratorios disponibles en el repositorio remoto de GIRUS."),
	Run: func(cmd *cobra.Command, args []string) {
		// Criar formatadores de cores
		red := color.New(color.FgRed).SprintFunc()
		cyan := color.New(color.FgCyan).SprintFunc()
		magenta := color.New(color.FgMagenta).SprintFunc()
		yellow := color.New(color.FgYellow).SprintFunc()
		headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()
		bold := color.New(color.Bold).SprintFunc()

		fmt.Println(headerColor(common.T("LABORATÓRIOS DO REPOSITÓRIO", "LABORATORIOS DEL REPOSITORIO")))
		fmt.Println(strings.Repeat("─", 80))
		fmt.Println(common.T("Buscando laboratórios no repositório remoto...", "Buscando laboratorios en el repositorio remoto..."))

		// Obter o index.yaml
		index, err := repo.GetLabsIndex(listRepoIndexURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s %v\n", red(common.T("ERRO:", "ERROR:")), err)
			os.Exit(1)
		}

		if len(index.Labs) == 0 {
			fmt.Printf("\n%s %s\n", yellow(common.T("AVISO:", "AVISO:")), common.T("Nenhum laboratório disponível no repositório.", "Ningún laboratorio disponible en el repositorio."))
			return
		}

		fmt.Println("\n" + headerColor(common.T("Laboratórios disponíveis no GIRUS Hub:", "Laboratorios disponibles en GIRUS Hub:")))
		fmt.Println(strings.Repeat("─", 60))

		for i, lab := range index.Labs {
			if i > 0 {
				// Separador entre os laboratórios
				fmt.Println(strings.Repeat("─", 60))
			}

			fmt.Printf(common.Tr("%s: %s\n"), cyan("ID"), magenta(lab.ID))
			fmt.Printf(common.Tr("%s: %s\n"), cyan(common.Tr("Título")), bold(lab.Title))

			if lab.Description != "" {
				fmt.Printf(common.Tr("%s: %s\n"), cyan(common.Tr("Descrição")), lab.Description)
			}

			if lab.Duration != "" {
				fmt.Printf(common.Tr("%s: %s\n"), cyan(common.Tr("Duração")), lab.Duration)
			}

			if lab.Version != "" {
				fmt.Printf(common.Tr("%s: %s\n"), cyan(common.Tr("Versão")), lab.Version)
			}

			fmt.Printf(common.Tr("%s: %s\n"), cyan(common.Tr("Tags")), repo.FormatTags(lab.Tags))
		}

		fmt.Println(strings.Repeat("─", 60))
		fmt.Println("\n" + common.T("Para instalar um laboratório, use:", "Para instalar un laboratorio, use:"))
		fmt.Println("  " + magenta("girus create lab <lab-id>"))
	},
}

func init() {
	listCmd.AddCommand(listClustersCmd)
	listCmd.AddCommand(listClusterCmd) // Para compatibilidade
	listCmd.AddCommand(listLabsCmd)

	// Adicionar o novo comando repo-labs
	listCmd.AddCommand(listRepoLabsCmd)

	// Flags para o comando repo-labs
	listRepoLabsCmd.Flags().StringVarP(&listRepoIndexURL, "url", "u", "", common.Tr("URL do arquivo index.yaml (opcional)"))
}
