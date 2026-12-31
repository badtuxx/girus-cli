package lab

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/helpers"
	"github.com/badtuxx/girus-cli/internal/k8s"
	"github.com/schollz/progressbar/v3"
	"gopkg.in/yaml.v3"
)

// labIdentity lê o ID e o título do laboratório a partir do manifesto.
// Retorna strings vazias quando o conteúdo não pode ser interpretado.
func labIdentity(manifest []byte) (id, title string) {
	var configMap struct {
		Data map[string]string `yaml:"data"`
	}
	if err := yaml.Unmarshal(manifest, &configMap); err != nil {
		return "", ""
	}
	var definition struct {
		Name  string `yaml:"name"`
		Title string `yaml:"title"`
	}
	if err := yaml.Unmarshal([]byte(configMap.Data["lab.yaml"]), &definition); err != nil {
		return "", ""
	}
	return definition.Name, definition.Title
}

// addLabFromFile adiciona um novo template de laboratório a partir de um arquivo
func AddLabFromFile(labFile string, verboseMode bool) {
	// Verificar se o arquivo existe
	if _, err := os.Stat(labFile); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, common.Tr("❌ Erro: arquivo '%s' não encontrado\n"), labFile)
		os.Exit(1)
	}

	fmt.Println(common.Tr("🔍 Verificando ambiente Girus..."))

	// Verificar se há um cluster Girus ativo
	checkCmd := kubectl("get", "namespace", "girus", "--no-headers", "--ignore-not-found")
	checkOutput, err := checkCmd.Output()
	if err != nil || !strings.Contains(string(checkOutput), "girus") {
		fmt.Fprint(os.Stderr, common.Tr("❌ Nenhum cluster Girus ativo encontrado\n"))
		fmt.Println(common.Tr("   Use 'girus create cluster' para criar um cluster ou 'girus list clusters' para ver os disponíveis."))
		os.Exit(1)
	}

	// Verificar o pod do backend (silenciosamente, só mostra mensagem em caso de erro)
	backendCmd := kubectl("get", "pods", "-n", "girus", "-l", "app=girus-backend", "-o", "jsonpath={.items[0].status.phase}")
	backendOutput, err := backendCmd.Output()
	if err != nil || string(backendOutput) != "Running" {
		fmt.Fprint(os.Stderr, common.Tr("❌ O backend do Girus não está em execução\n"))
		fmt.Println(common.Tr("   Verifique o status dos pods com 'kubectl get pods -n girus'"))
		os.Exit(1)
	}

	// Ler o arquivo para verificar se é um ConfigMap válido
	content, err := os.ReadFile(labFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, common.Tr("❌ Erro ao ler o arquivo '%s': %v\n"), labFile, err)
		os.Exit(1)
	}

	// O arquivo pode ter vindo de terceiros: só um ConfigMap de laboratório, conferido
	// e reescrito, chega ao cluster
	fileContent := string(content)
	manifest, err := ParseManifest(content)
	if err != nil {
		fmt.Fprintf(os.Stderr, common.Tr("❌ O arquivo não é um laboratório válido: %v\n"), err)
		fmt.Println(common.Tr("   Um laboratório é um único ConfigMap, no namespace girus, com a label 'app: girus-lab-template'"))
		os.Exit(1)
	}
	applyFile, err := manifest.writeTemp()
	if err != nil {
		fmt.Fprintf(os.Stderr, common.Tr("❌ Erro ao preparar o laboratório: %v\n"), err)
		os.Exit(1)
	}
	defer os.Remove(applyFile)

	// Verificar se está instalando o lab do Docker e se o Docker está disponível
	if strings.Contains(fileContent, "docker-basics") {
		fmt.Println(common.Tr("🐳 Detectado laboratório de Docker, verificando dependências..."))

		// Verificar se o Docker está instalado
		dockerCmd := exec.Command("docker", "--version")
		dockerInstalled := dockerCmd.Run() == nil

		// Verificar se o serviço está rodando
		dockerRunning := false
		if dockerInstalled {
			infoCmd := exec.Command("docker", "info")
			dockerRunning = infoCmd.Run() == nil
		}

		if !dockerInstalled || !dockerRunning {
			fmt.Println(common.Tr("⚠️  Aviso: Docker não está instalado ou não está em execução"))
			fmt.Println(common.Tr("   O laboratório de Docker será instalado, mas requer Docker para funcionar corretamente."))
			fmt.Println(common.Tr("   Para instalar o Docker:"))

			switch runtime.GOOS {
			case "darwin":
				fmt.Println(common.Tr("\n   📦 macOS (via Colima):"))
				fmt.Println("      brew install colima docker")
				fmt.Println("      colima start")
			case "linux":
				fmt.Println("\n   📦 Linux:")
				fmt.Println("      curl -fsSL https://get.docker.com | bash")
				fmt.Println("      sudo usermod -aG docker $USER")
				fmt.Println("      sudo systemctl start docker")
			default:
				fmt.Println(common.Tr("\n   📦 Visite: https://www.docker.com/products/docker-desktop"))
			}

			fmt.Println(common.Tr("\n   Você deseja continuar com a instalação do template? [s/N]"))
			reader := bufio.NewReader(os.Stdin)
			response, _ := reader.ReadString('\n')
			response = strings.ToLower(strings.TrimSpace(response))

			if !common.Yes(response) {
				fmt.Println(common.T("Instalação cancelada.", "Instalación cancelada."))
				os.Exit(0)
			}

			fmt.Println(common.Tr("Continuando com a instalação do template Docker..."))
		} else {
			fmt.Println(common.Tr("✅ Docker detectado e funcionando"))
		}
	}

	fmt.Printf(common.Tr("📦 Processando laboratório: %s\n"), labFile)

	// Aplicar o ConfigMap no cluster usando kubectl apply
	if verboseMode {
		fmt.Println(common.Tr("   Aplicando ConfigMap no cluster..."))
	}

	// Aplicar o ConfigMap no cluster
	if verboseMode {
		// Executar normalmente mostrando o output
		applyCmd := kubectl("apply", "-f", applyFile)
		applyCmd.Stdout = os.Stdout
		applyCmd.Stderr = os.Stderr
		if err := applyCmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("❌ Erro ao aplicar o laboratório: %v\n"), err)
			os.Remove(applyFile)
			os.Exit(1)
		}
	} else {
		// Usar barra de progresso
		bar := progressbar.NewOptions(100,
			progressbar.OptionSetDescription(common.Tr("   Aplicando laboratório")),
			progressbar.OptionSetWidth(80),
			progressbar.OptionShowBytes(false),
			progressbar.OptionSetPredictTime(false),
			progressbar.OptionThrottle(65*time.Millisecond),
			progressbar.OptionSetRenderBlankState(true),
			progressbar.OptionSpinnerType(14),
			progressbar.OptionFullWidth(),
		)

		// Executar comando sem mostrar saída
		applyCmd := kubectl("apply", "-f", applyFile)
		var stderr bytes.Buffer
		applyCmd.Stderr = &stderr

		// Iniciar o comando
		err := applyCmd.Start()
		if err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("❌ Erro ao iniciar o comando: %v\n"), err)
			os.Exit(1)
		}

		// Atualizar a barra de progresso enquanto o comando está em execução
		done := make(chan struct{})
		go func() {
			for {
				select {
				case <-done:
					return
				default:
					bar.Add(1)
					time.Sleep(50 * time.Millisecond)
				}
			}
		}()

		// Aguardar o final do comando
		err = applyCmd.Wait()
		close(done)
		bar.Finish()

		if err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("\n❌ Erro ao aplicar o laboratório: %v\n"), err)
			if verboseMode {
				fmt.Fprintf(os.Stderr, common.Tr("   Detalhes: %s\n"), stderr.String())
			}
			os.Exit(1)
		}
	}

	// Extrair o ID e o título do lab para mostrar na mensagem
	labID, labTitle := labIdentity(content)

	fmt.Println(common.Tr("\n🔄 Reiniciando backend para carregar o template..."))

	// O backend apenas carrega os templates na inicialização
	if verboseMode {
		// Mostrar o output da reinicialização
		fmt.Println(common.Tr("   (O backend do Girus carrega os templates apenas na inicialização)"))
		restartCmd := kubectl("rollout", "restart", "deployment/girus-backend", "-n", "girus")
		restartCmd.Stdout = os.Stdout
		restartCmd.Stderr = os.Stderr
		if err := restartCmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, common.Tr("⚠️  Erro ao reiniciar o backend: %v\n"), err)
			fmt.Println(common.Tr("   O template foi aplicado, mas pode ser necessário reiniciar o backend manualmente:"))
			fmt.Println("   kubectl rollout restart deployment/girus-backend -n girus")
		}

		// Aguardar o reinício completar
		fmt.Println(common.T("   Aguardando o reinício do backend completar...", "   Esperando a que el backend se reinicie..."))
		waitCmd := kubectl("rollout", "status", "deployment/girus-backend", "-n", "girus", "--timeout=60s")
		// Redirecionar saída para não exibir detalhes do rollout
		var waitOutput bytes.Buffer
		waitCmd.Stdout = &waitOutput
		waitCmd.Stderr = &waitOutput

		// Iniciar indicador de progresso simples
		spinChars := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		spinIdx := 0
		done := make(chan struct{})
		go func() {
			for {
				select {
				case <-done:
					return
				default:
					fmt.Printf(common.Tr("\r   %s Aguardando... "), spinChars[spinIdx])
					spinIdx = (spinIdx + 1) % len(spinChars)
					time.Sleep(100 * time.Millisecond)
				}
			}
		}()

		// Executar e aguardar
		waitCmd.Run()
		close(done)
		fmt.Println(common.Tr("\r   ✅ Backend reiniciado com sucesso!            "))
	} else {
		// Usar barra de progresso
		bar := progressbar.NewOptions(100,
			progressbar.OptionSetDescription(common.Tr("   Reiniciando backend")),
			progressbar.OptionSetWidth(80),
			progressbar.OptionShowBytes(false),
			progressbar.OptionSetPredictTime(false),
			progressbar.OptionThrottle(65*time.Millisecond),
			progressbar.OptionSetRenderBlankState(true),
			progressbar.OptionSpinnerType(14),
			progressbar.OptionFullWidth(),
		)

		// Reiniciar o deployment do backend
		restartCmd := kubectl("rollout", "restart", "deployment/girus-backend", "-n", "girus")
		var stderr bytes.Buffer
		restartCmd.Stderr = &stderr

		err := restartCmd.Run()
		if err != nil {
			bar.Finish()
			fmt.Fprintf(os.Stderr, common.Tr("\n⚠️  Erro ao reiniciar o backend: %v\n"), err)
			if verboseMode {
				fmt.Fprintf(os.Stderr, common.Tr("   Detalhes: %s\n"), stderr.String())
			}
			fmt.Println(common.Tr("   O template foi aplicado, mas pode ser necessário reiniciar o backend manualmente:"))
			fmt.Println("   kubectl rollout restart deployment/girus-backend -n girus")
		} else {
			// Aguardar o reinício completar
			waitCmd := kubectl("rollout", "status", "deployment/girus-backend", "-n", "girus", "--timeout=60s")

			// Redirecionar saída para não exibir detalhes do rollout
			var waitOutput bytes.Buffer
			waitCmd.Stdout = &waitOutput
			waitCmd.Stderr = &waitOutput

			// Iniciar o comando
			err = waitCmd.Start()
			if err != nil {
				bar.Finish()
				fmt.Fprintf(os.Stderr, common.Tr("\n⚠️  Erro ao verificar status do reinício: %v\n"), err)
			} else {
				// Atualizar a barra de progresso enquanto o comando está em execução
				done := make(chan struct{})
				go func() {
					for {
						select {
						case <-done:
							return
						default:
							bar.Add(1)
							time.Sleep(100 * time.Millisecond)
						}
					}
				}()

				// Aguardar o final do comando
				waitCmd.Wait()
				close(done)
				fmt.Println(common.Tr("\r   ✅ Backend reiniciado com sucesso!            "))
			}
			bar.Finish()
		}
	}

	// Aguardar mais alguns segundos para que o backend reinicie completamente
	fmt.Println(common.T("   Aguardando inicialização completa...", "   Esperando a que termine la inicialización..."))
	time.Sleep(3 * time.Second)

	// Após reiniciar o backend, verificar se precisamos recriar o port-forward
	portForwardStatus := helpers.CheckPortForwardNeeded()

	// Se port-forward é necessário, configurá-lo corretamente
	if portForwardStatus {
		fmt.Println(common.Tr("\n🔌 Reconfigurando port-forwards após reinício do backend..."))

		// Usar a função setupPortForward para garantir que ambos os serviços estejam acessíveis
		err := k8s.SetupPortForward("girus")
		if err != nil {
			fmt.Println(common.Tr("⚠️ Aviso:"), err)
			fmt.Println(common.Tr("   Para configurar manualmente, execute:"))
			fmt.Println("   kubectl port-forward -n girus svc/girus-backend 8080:8080")
			fmt.Println("   kubectl port-forward -n girus svc/girus-frontend 8000:80")
		} else {
			fmt.Println(common.Tr("✅ Port-forwards configurados com sucesso!"))
			fmt.Println(common.Tr("   🔹 Para abrir no navegador: girus open"))
		}
	} else {
		// Verificar conexão com o frontend mesmo que o port-forward não seja necessário
		checkCmd := exec.Command("curl", "-s", "--max-time", "1", "-o", "/dev/null", "-w", "%{http_code}", "http://localhost:8000")
		var out bytes.Buffer
		checkCmd.Stdout = &out

		if checkCmd.Run() != nil || !strings.Contains(strings.TrimSpace(out.String()), "200") {
			fmt.Println(common.Tr("\n⚠️ Detectado problema na conexão com o frontend."))
			fmt.Println(common.Tr("   Reconfigurando port-forwards para garantir acesso..."))

			// Forçar reconfiguração de port-forwards
			err := k8s.SetupPortForward("girus")
			if err != nil {
				fmt.Println("   ⚠️", err)
				fmt.Println(common.Tr("   Configure manualmente: kubectl port-forward -n girus svc/girus-frontend 8000:80"))
			} else {
				fmt.Println(common.Tr("   ✅ Port-forwards reconfigurados com sucesso!"))
			}
		}
	}

	// Desenhar uma linha separadora
	fmt.Println("\n" + strings.Repeat("─", 60))

	// Exibir informações sobre o laboratório adicionado
	fmt.Println(common.Tr("✅ LABORATÓRIO ADICIONADO COM SUCESSO!"))

	if labTitle != "" && labID != "" {
		fmt.Printf(common.Tr("\n📚 Título: %s\n"), labTitle)
		fmt.Printf(common.Tr("🏷️  ID: %s\n"), labID)
	} else if labID != "" {
		fmt.Printf(common.Tr("\n🏷️  ID do Laboratório: %s\n"), labID)
	}

	fmt.Println(common.Tr("\n📋 PRÓXIMOS PASSOS:"))
	fmt.Println(common.Tr("  • Abra o Girus no navegador para usar o novo laboratório:"))
	fmt.Println("    girus open")

	fmt.Println(common.Tr("\n  • Para ver todos os laboratórios disponíveis via CLI:"))
	fmt.Println("    girus list labs")

	fmt.Println(common.Tr("\n  • Para verificar detalhes do template adicionado:"))
	if labID != "" {
		fmt.Printf("    kubectl describe configmap -n girus | grep -A20 %s\n", labID)
	} else {
		fmt.Println("    kubectl get configmaps -n girus -l app=girus-lab-template")
		fmt.Println(common.Tr("    kubectl describe configmap <nome-do-configmap> -n girus"))
	}

	// Linha final
	fmt.Println(strings.Repeat("─", 60))
}
