package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/badtuxx/girus-cli/internal/common"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"regexp"
	"time"
)

const cliRepo = "badtuxx/girus-cli"

// Endereços do GitHub. São variáveis para os testes apontarem para um servidor local.
var (
	githubAPI  = "https://api.github.com/repos"
	githubSite = "https://github.com"
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: common.T("Atualiza o GIRUS CLI para a última versão", "Actualiza GIRUS CLI a la última versión"),
	Long: common.T(`Verifica e atualiza o GIRUS CLI para a última versão disponível.
Após a atualização, mostra como levar as novidades ao cluster que já existe
e oferece a opção de recriá-lo.`,
		`Verifica y actualiza GIRUS CLI a la última versión disponible.
Después de la actualización, muestra cómo llevar las novedades al clúster que ya existe
y ofrece la opción de recrearlo.`),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Criar formatadores de cores
		green := color.New(color.FgGreen).SprintFunc()
		red := color.New(color.FgRed).SprintFunc()
		bold := color.New(color.Bold).SprintFunc()
		magenta := color.New(color.FgMagenta).SprintFunc() // Para informações importantes
		yellow := color.New(color.FgYellow).SprintFunc()

		// Criar formatador para títulos
		headerColor := color.New(color.FgCyan, color.Bold).SprintFunc()

		// Exibir cabeçalho
		fmt.Println(strings.Repeat("─", 80))
		fmt.Println(headerColor("GIRUS UPDATE"))
		fmt.Println(strings.Repeat("─", 80))

		// Verificar versão atual da CLI
		currentVersion := common.Version
		fmt.Printf(common.Tr("%s: %s\n"), bold(common.T("Versão atual da CLI", "Versión actual de la CLI")), magenta(currentVersion))

		// Obter última versão do GitHub
		fmt.Println("\n" + headerColor(common.T("Verificando atualizações...", "Verificando actualizaciones...")))
		latestCliVersion, err := GetLatestGitHubVersion(cliRepo)
		if err != nil {
			return fmt.Errorf(common.Tr("%s %s: %v"), red(common.T("ERRO:", "ERROR:")), common.T("erro ao verificar última versão da CLI", "error al verificar la última versión de la CLI"), err)
		}

		fmt.Printf(common.Tr("%s: %s\n"), bold(common.T("Última versão disponível", "Última versión disponible")), magenta(latestCliVersion))

		// Verificar se já está na versão mais recente
		isLatest := !IsNewerVersion(latestCliVersion, currentVersion)

		if isLatest {
			fmt.Println("\n" + green(common.T("Você já está usando a última versão do GIRUS CLI!", "¡Ya está usando la última versión de GIRUS CLI!")))
			return nil
		}

		// Confirmar atualização
		fmt.Printf("\n%s (%s). %s ",
			yellow(common.T("Nova versão disponível", "Nueva versión disponible")), magenta(latestCliVersion), common.T("Deseja atualizar? (S/n):", "¿Desea actualizar? (S/n):"))
		var response string
		fmt.Scanln(&response)
		if response != "" && !common.Yes(strings.ToLower(response)) {
			fmt.Println(yellow(common.T("Atualização cancelada.", "Actualización cancelada.")))
			return nil
		}

		// Atualizar CLI
		fmt.Println("\n" + headerColor(common.T("Atualizando CLI...", "Actualizando la CLI...")))
		if err := downloadAndInstall(latestCliVersion); err != nil {
			return fmt.Errorf(common.Tr("%s %s: %v"), red(common.T("ERRO:", "ERROR:")), common.T("erro ao atualizar CLI", "error al actualizar la CLI"), err)
		}
		fmt.Printf(common.T("%s CLI atualizada com sucesso para a versão %s !\n", "%s ¡CLI actualizada con éxito a la versión %s!\n"),
			green(common.T("SUCESSO:", "ÉXITO:")), magenta(latestCliVersion))

		// Recriar apaga tudo o que existe no cluster, então o padrão é não e o caminho
		// que não apaga aparece antes da pergunta.
		clusterExists, _ := checkClusterExists()
		if clusterExists {
			fmt.Println("\n" + keepClusterHint())
		}
		fmt.Print("\n" + yellow(common.Tr("Deseja recriar o cluster do zero? Os labs em andamento e os templates adicionados serão perdidos. (s/N): ")))
		response = ""
		fmt.Scanln(&response)
		if common.Yes(strings.ToLower(response)) {
			fmt.Println("\n" + headerColor(common.T("Recriando o cluster...", "Recreando el clúster...")))

			// O binário atual já foi substituído, então este caminho é o da nova versão
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			for _, step := range recreateClusterSteps(clusterExists) {
				stepCmd := exec.Command(binary, step...)
				stepCmd.Stdin = os.Stdin
				stepCmd.Stdout = os.Stdout
				stepCmd.Stderr = os.Stderr
				if err := stepCmd.Run(); err != nil {
					return fmt.Errorf(common.Tr("%s %s 'girus %s': %v"), red(common.T("ERRO:", "ERROR:")), common.T("erro ao executar", "error al ejecutar"), strings.Join(step, " "), err)
				}
			}

			fmt.Println("\n" + green(common.T("Cluster recriado com sucesso!", "¡Clúster recreado con éxito!")))
		} else {
			fmt.Println("\n" + yellow(nextStepWithoutRecreating(clusterExists)))
		}

		return nil
	},
}

func init() {
	rootCmd.AddCommand(updateCmd)
}

// keepClusterHint mostra o caminho que não recria o cluster. Da 1.0 em diante só mudam
// as imagens do backend e da interface, e o girus start as traz. Um cluster anterior
// não tem o token nem as permissões de hoje.
func keepClusterHint() string {
	return common.Tr("O seu cluster ainda roda o backend e a interface de antes. Para trocar os dois sem recriar o cluster,\nresponda não e rode girus stop e girus start. Um cluster criado antes da 1.0 precisa ser recriado.")
}

// nextStepWithoutRecreating diz o que rodar quando a recriação é recusada
func nextStepWithoutRecreating(clusterExists bool) string {
	if !clusterExists {
		return common.Tr("Nenhum cluster do Girus foi encontrado. Para criar, rode: girus create cluster")
	}
	return common.Tr("Cluster mantido. Para receber as novidades, rode:") + "\n  girus stop\n  girus start"
}

// recreateClusterSteps retorna os comandos do girus que recriam o cluster.
// O delete usa --force porque o usuário já confirmou a recriação.
func recreateClusterSteps(clusterExists bool) [][]string {
	var steps [][]string
	if clusterExists {
		steps = append(steps, []string{"delete", "cluster", "--force"})
	}
	return append(steps, []string{"create", "cluster"})
}

// GetLatestGitHubVersion obtém a última versão publicada. O endereço
// /releases/latest do GitHub redireciona para a tag, sem a cota que a API impõe a
// quem não se identifica: atrás de um endereço compartilhado (faculdade, empresa, CI)
// a API recusa, e o girus diria que não há versão nova. A API fica como reserva.
func GetLatestGitHubVersion(repo string) (string, error) {
	version, err := latestFromRedirect(repo)
	if err == nil {
		return version, nil
	}
	fromAPI, apiErr := latestFromAPI(repo)
	if apiErr != nil {
		return "", fmt.Errorf("%v; %v", err, apiErr)
	}
	return fromAPI, nil
}

var releaseTag = regexp.MustCompile(`/releases/tag/v?([0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*)$`)

// latestFromRedirect lê a tag no destino de /releases/latest, sem seguir o redirecionamento
func latestFromRedirect(repo string) (string, error) {
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Head(fmt.Sprintf("%s/%s/releases/latest", githubSite, repo))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	found := releaseTag.FindStringSubmatch(resp.Header.Get("Location"))
	if found == nil {
		return "", fmt.Errorf(common.Tr("o GitHub não informou a última versão (%s)"), resp.Status)
	}
	return found[1], nil
}

func latestFromAPI(repo string) (string, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(fmt.Sprintf("%s/%s/releases/latest", githubAPI, repo))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return "", err
	}
	if release.TagName == "" {
		return "", fmt.Errorf(common.Tr("o GitHub não informou a última versão (%s)"), resp.Status)
	}

	return strings.TrimPrefix(release.TagName, "v"), nil
}

// IsNewerVersion compara duas versões semânticas
// retorna TRUE se v1 é MAIS NOVA que v2
func IsNewerVersion(v1, v2 string) bool {
	// Remove prefixo 'v' se existir e divide as versões
	v1 = strings.TrimPrefix(v1, "v")
	v2 = strings.TrimPrefix(v2, "v")
	parts1 := strings.Split(v1, ".")
	parts2 := strings.Split(v2, ".")

	// Comparar cada parte como inteiro (major, minor, patch)
	for i := 0; i < 3; i++ {
		var p1, p2 int
		if i < len(parts1) {
			p1, _ = strconv.Atoi(parts1[i])
		}
		if i < len(parts2) {
			p2, _ = strconv.Atoi(parts2[i])
		}
		if p1 > p2 {
			return true
		}
		if p1 < p2 {
			return false
		}
	}

	// São iguais
	return false
}

// downloadAndInstall baixa e instala a nova versão da CLI
func downloadAndInstall(version string) error {
	// Determinar sistema operacional e arquitetura
	osName := runtime.GOOS
	arch := runtime.GOARCH

	// Construir URL do binário
	binaryName := fmt.Sprintf("girus-cli-%s-%s", osName, arch)
	if osName == "windows" {
		binaryName += ".exe"
	}
	url := fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s", cliRepo, version, binaryName)

	// Criar diretório temporário
	tempDir, err := os.MkdirTemp("", "girus-update")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	// O binário novo vai substituir este, às vezes com sudo: antes de baixar, o
	// sha256 publicado na mesma release
	want, err := releaseChecksum(version, binaryName)
	if err != nil {
		return err
	}

	// Baixar binário
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf(common.Tr("erro ao baixar binário: %s"), resp.Status)
	}

	// Salvar binário
	binaryPath := filepath.Join(tempDir, "girus")
	if osName == "windows" {
		binaryPath += ".exe"
	}
	out, err := os.Create(binaryPath)
	if err != nil {
		return err
	}
	defer out.Close()

	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(resp.Body, 500<<20)); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return fmt.Errorf(common.Tr("o binário baixado não confere com o sha256 da release (esperado %s, recebido %s). Nada foi instalado"), want, got)
	}

	// Tornar binário executável
	if err := os.Chmod(binaryPath, 0755); err != nil {
		return err
	}

	// Obter caminho do binário atual
	currentBinary, err := os.Executable()
	if err != nil {
		return err
	}

	// Se estiver instalado globalmente, usar sudo
	if strings.HasPrefix(currentBinary, "/usr/local/bin/") || strings.HasPrefix(currentBinary, "/usr/bin/") {
		cmd := exec.Command("sudo", "mv", binaryPath, currentBinary)
		if err := cmd.Run(); err != nil {
			return err
		}
	} else if err := replaceBinary(binaryPath, currentBinary); err != nil {
		return err
	}

	return nil
}

// replaceBinary põe o binário novo no lugar do atual. Mover direto da pasta
// temporária só funciona dentro do mesmo disco, e ela muitas vezes fica em outro (um
// /tmp em memória, por exemplo): o binário é copiado para a pasta de destino e
// trocado de lá, em um passo só. No Windows o executável em uso não pode ser
// sobrescrito, mas pode ser renomeado: o atual vira .old antes de o novo entrar.
func replaceBinary(newPath, currentPath string) error {
	staged := currentPath + ".new"
	if err := copyFile(newPath, staged); err != nil {
		_ = os.Remove(staged)
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Rename(staged, currentPath); err != nil {
			_ = os.Remove(staged)
			return err
		}
		return nil
	}
	old := currentPath + ".old"
	_ = os.Remove(old) // sobra de uma atualização anterior
	if err := os.Rename(currentPath, old); err != nil {
		_ = os.Remove(staged)
		return err
	}
	if err := os.Rename(staged, currentPath); err != nil {
		// Sem o novo no lugar, o atual volta: o girus não pode sumir
		_ = os.Rename(old, currentPath)
		_ = os.Remove(staged)
		return err
	}
	return nil
}

// copyFile copia o binário e o deixa executável
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// releaseChecksum lê o sha256 de um binário no arquivo de checksums da release
func releaseChecksum(version, binaryName string) (string, error) {
	address := fmt.Sprintf("https://github.com/%s/releases/download/v%s/girus-cli_checksums.txt", cliRepo, version)
	resp, err := http.Get(address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf(common.Tr("a release v%s não publicou o arquivo de checksums (%s). Atualização cancelada"), version, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return findChecksum(string(raw), binaryName)
}

// findChecksum acha a linha "<sha256>  <arquivo>" do binário pedido
func findChecksum(checksums, binaryName string) (string, error) {
	for _, line := range strings.Split(checksums, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == binaryName && len(fields[0]) == 64 {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf(common.Tr("o arquivo de checksums da release não lista %s. Atualização cancelada"), binaryName)
}
