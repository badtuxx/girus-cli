package helpers

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/schollz/progressbar/v3"
)

type ProgressBarConfig struct {
	Total            int
	Description      string
	Width            int
	ShowBytes        bool
	SetPredictTime   bool
	Throttle         time.Duration
	RenderBlankState bool
	SpinnerType      int
}

// portInUse verifica se uma porta está em uso
func PortInUse(port int) bool {
	checkCmd := exec.Command("lsof", "-i", fmt.Sprintf(":%d", port))
	return checkCmd.Run() == nil
}

// openBrowser abre o navegador com a URL especificada
func OpenBrowser(url string) error {
	var cmd *exec.Cmd

	// Só páginas web: nada de file:, de esquemas de aplicativos nem de opções
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return fmt.Errorf(common.Tr("endereço que não é http nem https: %q"), url)
	}

	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		// Sem passar pelo cmd, que expandiria %VARIAVEL% e interpretaria & no endereço
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return errors.New(common.Tr("não foi possível abrir o navegador (sistema operacional não suportado)"))
	}

	return cmd.Start()
}

// OpenLocalPage abre no navegador uma página HTML gravada nesta máquina. É separada
// de OpenBrowser de propósito: aquela só aceita endereços web, e esta só aceita o
// caminho completo de um arquivo .html comum, nunca um endereço ou um atalho.
func OpenLocalPage(path string) error {
	address, err := localPageAddress(path)
	if err != nil {
		return err
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", address)
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		return errors.New(common.Tr("não foi possível abrir o navegador (sistema operacional não suportado)"))
	}
	return cmd.Start()
}

// localPageAddress confere o caminho de uma página local e devolve o endereço file:
// dela. Só confere: não abre nada.
func localPageAddress(path string) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Ext(path) != ".html" {
		return "", fmt.Errorf(common.Tr("caminho que não é o de uma página local: %q"), path)
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf(common.Tr("a página local não existe ou não é um arquivo comum: %q"), path)
	}
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // C:/pasta vira /C:/pasta
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String(), nil
}

// checkPortForwardNeeded verifica se o port-forward para o backend precisa ser reconfigurado
func CheckPortForwardNeeded() bool {
	backendNeeded := false
	frontendNeeded := false

	// Verificar se a porta 8080 (backend) está em uso
	backendPortCmd := exec.Command("lsof", "-i", ":8080")
	if backendPortCmd.Run() != nil {
		// Porta 8080 não está em uso, precisamos de port-forward
		backendNeeded = true
	} else {
		// Porta está em uso, mas precisamos verificar se é o kubectl port-forward e se está funcional
		// Verificar se o processo é kubectl port-forward
		backendProcessCmd := exec.Command("sh", "-c", "ps -eo pid,cmd | grep 'kubectl port-forward' | grep '8080' | grep -v grep")
		if backendProcessCmd.Run() != nil {
			// Não encontrou processo de port-forward ativo ou válido
			backendNeeded = true
		} else {
			// Verificar se a conexão com o backend está funcionando
			backendHealthCmd := exec.Command("curl", "-s", "--head", "--max-time", "2", "http://localhost:8080/api/v1/health")
			backendNeeded = backendHealthCmd.Run() != nil // Retorna true (precisa de port-forward) se o comando falhar
		}
	}

	// Verificar se a porta 8000 (frontend) está em uso
	frontendPortCmd := exec.Command("lsof", "-i", ":8000")
	if frontendPortCmd.Run() != nil {
		// Porta 8000 não está em uso, precisamos de port-forward
		frontendNeeded = true
	} else {
		// Porta está em uso, mas precisamos verificar se é o kubectl port-forward e se está funcional
		// Verificar se o processo é kubectl port-forward
		frontendProcessCmd := exec.Command("sh", "-c", "ps -eo pid,cmd | grep 'kubectl port-forward' | grep '8000' | grep -v grep")
		if frontendProcessCmd.Run() != nil {
			// Não encontrou processo de port-forward ativo ou válido
			frontendNeeded = true
		} else {
			// Verificar se a conexão com o frontend está funcionando
			frontendCheckCmd := exec.Command("curl", "-s", "--max-time", "2", "-o", "/dev/null", "-w", "%{http_code}", "http://localhost:8000")
			var out bytes.Buffer
			frontendCheckCmd.Stdout = &out
			if frontendCheckCmd.Run() != nil {
				frontendNeeded = true
			} else {
				statusCode := strings.TrimSpace(out.String())
				frontendNeeded = (statusCode != "200" && statusCode != "301" && statusCode != "302")
			}
		}
	}

	// Se qualquer um dos serviços precisar de port-forward, retorne true
	return backendNeeded || frontendNeeded
}

func CreateProgressBar(config ProgressBarConfig) *progressbar.ProgressBar {
	return progressbar.NewOptions(
		config.Total,
		progressbar.OptionSetDescription(config.Description),
		progressbar.OptionSetWidth(config.Width),
		progressbar.OptionShowBytes(config.ShowBytes),
		progressbar.OptionSetPredictTime(config.SetPredictTime),
		progressbar.OptionThrottle(config.Throttle*time.Millisecond),
		progressbar.OptionShowCount(),
		progressbar.OptionSpinnerType(config.SpinnerType),
		progressbar.OptionSetRenderBlankState(config.RenderBlankState),
		progressbar.OptionFullWidth(),
	)
}
