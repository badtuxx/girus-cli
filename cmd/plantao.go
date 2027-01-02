package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/badtuxx/girus-cli/internal/browser"
	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/doctor"
	"github.com/badtuxx/girus-cli/internal/k8s"
	"github.com/badtuxx/girus-cli/internal/live"
	"github.com/badtuxx/girus-cli/internal/tui"
)

var replaceLab bool

func interactive() bool {
	return isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
}

// labShell abre o terminal do laboratório pelo cluster do Girus, mesmo que o
// contexto atual do kubectl seja outro
func labShell(ctx context.Context, namespace, pod string) *exec.Cmd {
	// Os nomes vêm do backend: só o formato de nome do Kubernetes chega ao kubectl,
	// e sempre no cluster do Girus
	if !k8sName.MatchString(namespace) || !k8sName.MatchString(pod) {
		return exec.CommandContext(ctx, "false")
	}
	return exec.CommandContext(ctx, "kubectl", "--context", "kind-girus", "exec", "-it", "-n", namespace, pod, "--", "bash")
}

var k8sName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

func ensureBackend(ctx context.Context) error {
	if live.Healthy(ctx) {
		return nil
	}
	if exists, _ := checkClusterExists(); !exists {
		return errors.New(common.T("o Girus não está no ar. Rode: girus create cluster", "Girus no está en ejecución. Ejecute: girus create cluster"))
	}
	fmt.Println(common.T("Reconectando ao Girus...", "Reconectando con Girus..."))
	return k8s.SetupPortForward("girus")
}

// webAnswers diz se a interface responde no endereço. Serve para trocar por outra nos
// testes.
var webAnswers = func(ctx context.Context, address string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < http.StatusInternalServerError
}

// forwardPorts refaz os port-forwards do Girus. Serve para trocar por outra nos testes.
var forwardPorts = func() error { return k8s.SetupPortForward("girus") }

// ensureWeb garante que a interface responde antes de mandar alguém ao navegador. O
// backend pode estar no ar com o port-forward da interface caído: sem isto, girus
// open abriria uma página morta, e o código de girus open --codigo não teria onde
// ser colado.
func ensureWeb(ctx context.Context) error {
	if !live.Local() || webAnswers(ctx, browser.Frontend) {
		return nil
	}
	fmt.Println(common.T("Reconectando ao Girus...", "Reconectando con Girus..."))
	return forwardPorts()
}

func ensureOnCallLab(ctx context.Context) error {
	if !live.Supported(ctx) {
		return errors.New(common.T("este cluster é anterior à 1.0 e não tem o plantão. Recrie com: girus delete cluster e girus create cluster",
			"este clúster es anterior a la 1.0 y no tiene la guardia. Recréelo con: girus delete cluster y girus create cluster"))
	}
	lab, err := live.CurrentLab(ctx)
	switch {
	case errors.Is(err, live.ErrNoLab):
	case err != nil:
		return err
	case lab.TemplateID == live.LabID:
		return nil
	default:
		if !replaceLab {
			fmt.Printf(common.T("O laboratório %s está aberto e será encerrado. Continuar? [s/N] ", "El laboratorio %s está abierto y se cerrará. ¿Continuar? [s/N] "), color.YellowString(lab.TemplateID))
			var answer string
			_, _ = fmt.Scanln(&answer)
			if !common.Yes(strings.ToLower(answer)) {
				return errors.New(common.T("plantão cancelado, o laboratório continua aberto", "guardia cancelada, el laboratorio sigue abierto"))
			}
		}
		if err := live.CloseLab(ctx); err != nil {
			return err
		}
		time.Sleep(time.Second)
	}
	return live.OpenLab(ctx)
}

func runOnCall(ctx context.Context) error {
	if !interactive() {
		return errors.New(common.T("o plantão precisa de um terminal interativo", "la guardia necesita una terminal interactiva"))
	}
	if err := ensureBackend(ctx); err != nil {
		return err
	}
	if err := ensureOnCallLab(ctx); err != nil {
		return err
	}
	err := tui.OnCall(ctx, func(s live.State) *exec.Cmd { return labShell(ctx, s.Namespace, s.Pod) })
	if err != nil {
		return err
	}
	fmt.Println(common.T("O laboratório continua aberto. Volte com girus plantao ou acompanhe no navegador com girus open.",
		"El laboratorio sigue abierto. Vuelva con girus plantao o sígalo en el navegador con girus open."))
	return nil
}

var onCallCmd = &cobra.Command{
	Use:     "plantao",
	Aliases: []string{"plantão", "guardia", "oncall"},
	Short:   common.T("Atende um incidente real no seu cluster", "Atiende un incidente real en su clúster"),
	Long: common.T(`Coloca você de plantão em uma loja que roda de verdade no cluster do Girus.
Algo quebra sem aviso, o pager toca e você assume, investiga, conserta e escreve
o post mortem. Quem diz se a loja voltou é a medição, não um botão.`,
		`Lo pone de guardia en una tienda que funciona de verdad en el clúster de Girus.
Algo se rompe sin aviso, suena el pager y usted asume, investiga, corrige y escribe
el post mortem. Quien dice si la tienda volvió es la medición, no un botón.`),
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE:          func(cmd *cobra.Command, _ []string) error { return runOnCall(cmd.Context()) },
}

var terminalCmd = &cobra.Command{
	Use:   "terminal",
	Short: common.T("Abre o terminal do laboratório em outra janela", "Abre la terminal del laboratorio en otra ventana"),
	Long: common.T("Abre o terminal do laboratório que está em andamento. Use em outra janela, ao lado de girus plantao.",
		"Abre la terminal del laboratorio en curso. Úsela en otra ventana, junto a girus plantao."),
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if !interactive() {
			return errors.New(common.T("este comando precisa de um terminal interativo", "este comando necesita una terminal interactiva"))
		}
		lab, err := live.CurrentLab(cmd.Context())
		if errors.Is(err, live.ErrNoLab) {
			return errors.New(common.T("nenhum laboratório aberto. Comece com: girus plantao", "ningún laboratorio abierto. Comience con: girus plantao"))
		}
		if err != nil {
			return err
		}
		shell := labShell(cmd.Context(), lab.Namespace, lab.Pod)
		shell.Stdin, shell.Stdout, shell.Stderr = os.Stdin, os.Stdout, os.Stderr
		var exit *exec.ExitError
		if err := shell.Run(); err != nil && !errors.As(err, &exit) {
			return err
		}
		return nil
	},
}

func printChecks(checks []doctor.Check) {
	for _, c := range checks {
		if c.OK && c.Note != "" {
			fmt.Printf("  %s %s\n    %s\n", color.YellowString("●"), c.Name, c.Note)
		} else if c.OK {
			fmt.Printf("  %s %s\n", color.GreenString("●"), c.Name)
		} else {
			fmt.Printf("  %s %s\n    %s\n", color.RedString("●"), c.Name, color.YellowString(c.Fix))
		}
	}
}

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: common.T("Confere o ambiente e diz como resolver", "Verifica el entorno y dice cómo resolver lo que falle"),
	Long: common.T("Confere Docker, kind, kubectl, cluster, backend, token do cluster, interface e lab de plantão, nessa ordem, e diz como resolver o primeiro problema.",
		"Verifica Docker, kind, kubectl, clúster, backend, token del clúster, interfaz y laboratorio de guardia, en ese orden, y dice cómo resolver el primer problema."),
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		checks := doctor.Run(cmd.Context())
		printChecks(checks)
		if !doctor.Healthy(checks) {
			return errors.New(common.T("há um problema no ambiente", "hay un problema en el entorno"))
		}
		fmt.Println(common.T("Tudo pronto.", "Todo listo."))
		if line, _ := linked(); line != "" {
			fmt.Println(line)
		}
		return nil
	},
}

func init() {
	onCallCmd.Flags().BoolVarP(&replaceLab, "yes", "y", false, common.T("Encerra outro laboratório aberto sem perguntar", "Cierra otro laboratorio abierto sin preguntar"))
	rootCmd.AddCommand(onCallCmd, terminalCmd, doctorCmd)
}
