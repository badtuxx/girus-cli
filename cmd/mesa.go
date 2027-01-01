package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/helpers"
	"github.com/badtuxx/girus-cli/internal/live"
	"github.com/badtuxx/girus-cli/internal/project"
)

var mesaCmd = &cobra.Command{
	Use:   "mesa",
	Short: common.Tr("Conta da MESA e projetos dos treinamentos"),
	Long: common.Tr(`Liga este Girus à MESA, a plataforma dos treinamentos da LINUXtips, e ensaia aqui os
projetos dos treinamentos.

A conta: login, logout, whoami, sync e privacy.
Os projetos: install, projects, verify e history. O ensaio roda na sua máquina, sem
login, e nada dele é enviado. Quem aprova um capítulo é a MESA.`),
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
}

// movedToMesa mantém na raiz o nome antigo de um comando que foi para girus mesa. Ele
// não aparece na ajuda, avisa do nome novo na saída de erro e roda o mesmo código, com
// as mesmas flags.
func movedToMesa(target *cobra.Command) *cobra.Command {
	old := &cobra.Command{
		Use: target.Use, Short: target.Short, Long: target.Long, Args: target.Args,
		Hidden: true, SilenceUsage: target.SilenceUsage,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(cmd.ErrOrStderr(), common.Tr("Aviso: girus %s agora é girus mesa %s. O nome antigo ainda funciona.\n"), target.Name(), target.Name())
			return target.RunE(cmd, args)
		},
	}
	old.Flags().AddFlagSet(target.Flags())
	return old
}

// errNotPassed é o fim de um ensaio que não passou. O resumo já disse tudo: o main só
// sai com código 1, sem outra mensagem.
var errNotPassed = errors.New("not passed")

// Explained diz se o motivo do erro já foi mostrado na tela
func Explained(err error) bool { return errors.Is(err, errNotPassed) }

func warn(text string) {
	fmt.Fprintln(os.Stderr, color.YellowString(common.T("AVISO:", "AVISO:")), text)
}

// clean prepara um texto do pacote ou do backend para a tela
func clean(text string) string { return common.Clean(text, 400) }

var packageFile string

var mesaInstallCmd = &cobra.Command{
	Use:   "install -f pacote.yaml",
	Short: common.Tr("Instala o pacote de um projeto neste Girus"),
	Long: common.Tr(`Confere o pacote de um projeto e o instala no cluster do Girus. O pacote é um único
ConfigMap com os capítulos e os scripts de verificação. Instalar de novo atualiza.

Os scripts rodam no seu cluster, alguns em um container privilegiado. Instale só
pacotes de fontes em que você confia.`),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		content, err := os.ReadFile(packageFile)
		if err != nil {
			return err
		}
		pack, err := project.Parse(content)
		if err != nil {
			return fmt.Errorf(common.Tr("o arquivo não é um projeto válido: %w"), err)
		}
		for _, chapter := range pack.Chapters {
			if chapter.Privileged {
				warn(common.Tr("este projeto roda capítulos em container privilegiado. Use só pacotes em que você confia."))
				break
			}
		}
		if err := pack.Install(ctx); err != nil {
			return err
		}
		fmt.Printf(common.Tr("Projeto %s instalado: versão %d, capítulos: %d.\n"), clean(pack.Title), pack.Version, len(pack.Chapters))
		fmt.Printf("sha256:%s\n", pack.Digest)
		// O pacote está no cluster de qualquer forma; aqui é só para avisar cedo de um
		// backend que não o enxerga
		if live.Healthy(ctx) {
			if _, err := project.List(ctx); errors.Is(err, project.ErrUnsupported) {
				warn(err.Error())
			}
		}
		fmt.Println(common.Tr("Para ensaiar, entre na pasta de um capítulo e rode: girus mesa verify"))
		return nil
	},
}

var mesaProjectsCmd = &cobra.Command{
	Use:          "projects",
	Short:        common.Tr("Lista os projetos e capítulos instalados"),
	Long:         common.Tr("Lista os projetos instalados neste Girus, com os capítulos de cada um."),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if err := ensureBackend(ctx); err != nil {
			return err
		}
		projects, err := project.List(ctx)
		if err != nil {
			return err
		}
		if len(projects) == 0 {
			fmt.Println(common.Tr("Nenhum projeto instalado. Instale um com: girus mesa install -f pacote.yaml"))
			return nil
		}
		for i, p := range projects {
			if i > 0 {
				fmt.Println()
			}
			fmt.Printf(common.Tr("%s (%s), versão %d\n"), color.CyanString(clean(p.Title)), clean(p.Slug), p.Version)
			if p.Training != "" {
				fmt.Printf(common.Tr("Treinamento: %s\n"), clean(p.Training))
			}
			rows := [][]string{{"  " + common.Tr("CAPÍTULO"), common.Tr("TÍTULO"), common.Tr("TEMPO MÁXIMO"), common.Tr("PRECISA DE")}}
			for _, c := range p.Chapters {
				rows = append(rows, []string{"  " + color.MagentaString(clean(c.ID)), clean(c.Title), duration(float64(c.Timeout)), needs(c.Requires)})
			}
			helpers.Table(os.Stdout, 3, rows)
		}
		return nil
	},
}

func needs(r project.Requires) string {
	var parts []string
	if r.CPU != "" {
		parts = append(parts, clean(string(r.CPU))+" CPU")
	}
	if r.Memory != "" {
		parts = append(parts, fmt.Sprintf(common.Tr("%s de memória"), clean(string(r.Memory))))
	}
	if r.Disk != "" {
		parts = append(parts, fmt.Sprintf(common.Tr("%s de disco"), clean(string(r.Disk))))
	}
	return strings.Join(parts, ", ")
}

var (
	verifyProject string
	verifyPath    string
	verifyVerbose bool
)

var mesaVerifyCmd = &cobra.Command{
	Use:   "verify " + common.Tr("[capítulo]"),
	Short: common.Tr("Ensaia os checks de um capítulo com o código do seu disco"),
	Long: common.Tr(`Roda neste Girus os checks de um capítulo, com o código que está no seu disco, mesmo
sem commit. Sem dizer o capítulo, vale o que tem o nome da pasta atual ou da pasta mãe:

  cd fase-3-cap-01
  girus mesa verify

Vai para o cluster do Girus o que está na pasta do capítulo, menos o que o .gitignore
exclui, até 50 MiB. Ctrl+C cancela. O comando sai com código 1 se o capítulo não passar.

É um ensaio: nada é enviado, e quem aprova o capítulo é a MESA.`),
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Fechar o terminal também cancela: o juiz roda uma execução por vez, e uma
		// esquecida travaria a próxima
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		// Depois do primeiro Ctrl+C, o segundo encerra o girus na hora
		context.AfterFunc(ctx, stop)
		id := ""
		if len(args) > 0 {
			id = args[0]
		}
		return runVerify(ctx, id)
	},
}

func runVerify(ctx context.Context, id string) error {
	if err := ensureBackend(ctx); err != nil {
		return err
	}
	projects, err := project.List(ctx)
	if err != nil {
		return err
	}
	target, err := project.Locate(projects, id, verifyProject, verifyPath)
	if err != nil {
		return err
	}
	fmt.Printf(common.Tr("%s, capítulo %s: %s\n"), color.CyanString(clean(target.Project.Title)), color.MagentaString(target.Chapter.ID), clean(target.Chapter.Title))
	snapshot, err := project.Take(ctx, target.Folder, target.Chapter)
	if err != nil {
		return err
	}
	defer snapshot.Close()
	fmt.Printf(common.Tr("Código de %s (arquivos: %d, tamanho: %s)\n"), target.Folder, snapshot.Files, bytesText(snapshot.Bytes))
	snapshotWarnings(snapshot, target.Chapter)

	view := &verifyView{verbose: verifyVerbose}
	fmt.Println(common.Tr("Preparando o juiz. Na primeira vez, baixar a imagem pode levar alguns minutos."))
	run, err := project.Verify(ctx, target, snapshot, cliVersion(), view.update)
	if busy, ok := project.Busy(err); ok {
		run, err = afterBusy(ctx, busy, err, func() (*project.Run, error) {
			return project.Verify(ctx, target, snapshot, cliVersion(), view.update)
		})
	}
	var file string
	var saveErr error
	if run != nil && run.Finished() {
		file, saveErr = project.Save(run)
	}
	if errors.Is(err, project.ErrCanceled) {
		fmt.Fprintf(os.Stderr, "\n%s\n", err)
		return errNotPassed
	}
	if err != nil {
		return err
	}
	view.summary(run)
	if saveErr != nil {
		warn(fmt.Sprintf(common.Tr("não foi possível guardar a cópia do resultado: %v"), saveErr))
	} else {
		fmt.Printf(common.Tr("Cópia do resultado: %s\n"), file)
	}
	if run.Status != project.StatusPassed {
		return errNotPassed
	}
	return nil
}

func snapshotWarnings(s *project.Snapshot, chapter project.Chapter) {
	switch {
	case s.NoIgnore:
		warn(common.Tr("o git não está instalado: o .gitignore não foi considerado, e foi tudo o que está na pasta."))
	case !s.Repository:
		warn(common.Tr("esta pasta não está em um repositório git. O ensaio funciona, mas a MESA avalia o que está no GitHub."))
	case s.Dirty:
		warn(common.Tr("há alterações sem commit. O ensaio usa o que está no disco, e a MESA avalia o que está no GitHub."))
	}
	if len(s.Missing) > 0 {
		warn(fmt.Sprintf(common.Tr("o capítulo também usa estes caminhos do repositório, e não há nada neles: %s"), clean(strings.Join(s.Missing, ", "))))
	}
	if len(s.Skipped) > 0 {
		warn(fmt.Sprintf(common.Tr("ficaram de fora links que apontam para fora da pasta do capítulo: %s"), clean(strings.Join(s.Skipped, ", "))))
	}
	if chapter.Network == "required" {
		fmt.Println(common.Tr("Este capítulo precisa de internet."))
	}
}

// afterBusy oferece cancelar a execução que ocupa o juiz, que só faz uma por vez. Ela
// pode ser de outra janela, ou de um girus que morreu no meio.
func afterBusy(ctx context.Context, id string, busy error, again func() (*project.Run, error)) (*project.Run, error) {
	if !interactive() || id == "" {
		return nil, fmt.Errorf(common.Tr("já há um ensaio em andamento (%s). Espere ele terminar e tente de novo"), clean(id))
	}
	if !askYes(fmt.Sprintf(common.Tr("Já há um ensaio em andamento (%s). Cancelar e começar este? [s/N] "), clean(id)), false) {
		return nil, busy
	}
	if err := project.Cancel(ctx, id); err != nil {
		return nil, err
	}
	// O juiz fica livre quando o pod anterior sai do cluster
	for range 30 {
		run, err := again()
		if _, still := project.Busy(err); !still {
			return run, err
		}
		select {
		case <-ctx.Done():
			return nil, project.ErrCanceled
		case <-time.After(time.Second):
		}
	}
	return nil, busy
}

// verifyView mostra uma execução conforme ela anda
type verifyView struct {
	verbose bool
	running bool
	stage   string
	shown   int
}

func (v *verifyView) update(run *project.Run, lines []string) {
	if !v.running && run.Status != project.StatusWaiting {
		v.running = true
		if !run.Finished() {
			fmt.Println(common.Tr("Código entregue. Rodando os checks."))
		}
	}
	if run.Stage != v.stage {
		v.stage = run.Stage
		if name := stageName(v.stage); name != "" {
			fmt.Println(color.CyanString("> " + name))
		}
	}
	if v.verbose {
		for _, line := range lines {
			// Os checks e as etapas já têm a linha deles
			if !strings.HasPrefix(line, "::") {
				fmt.Println(color.HiBlackString("    " + line))
			}
		}
	}
	for ; v.shown < len(run.Checks); v.shown++ {
		check := run.Checks[v.shown]
		mark := map[string]string{
			project.CheckOK:   color.GreenString(common.Tr("ok")),
			project.CheckFail: color.RedString(common.Tr("falhou")),
			project.CheckSkip: color.YellowString(common.Tr("pulado")),
		}[check.Status]
		fmt.Printf("  %s %s  %s\n", helpers.Pad(mark, 7), clean(check.ID), clean(check.Message))
	}
}

// scoreText só mostra nota de ensaio que chegou ao fim: a de um cancelado contaria só os
// checks que deram tempo de rodar, e pareceria um resultado
func scoreText(run project.Run) string {
	if run.Status == "passed" || run.Status == "failed" {
		return strconv.Itoa(run.Score)
	}
	return "-"
}

// stageName dá nome às etapas do próprio juiz. As de um script saem como ele escreveu.
func stageName(stage string) string {
	switch stage {
	case "pod", "imagem", "codigo":
		return "" // a preparação do juiz e a espera pelo código já foram anunciadas
	case "preparo":
		return common.Tr("preparando o ambiente")
	case "docker":
		return common.Tr("ligando o Docker")
	case "verificacao":
		return common.Tr("verificando o capítulo")
	}
	return clean(stage)
}

const logTail = 15

func (v *verifyView) summary(run *project.Run) {
	fmt.Println()
	switch run.Status {
	case project.StatusPassed:
		fmt.Println(color.GreenString(common.Tr("Passou neste ensaio.")))
	case project.StatusFailed:
		fmt.Println(color.RedString(common.Tr("Não passou neste ensaio.")))
	case project.StatusTimeout:
		fmt.Println(color.RedString(common.Tr("O tempo do capítulo acabou antes de os checks terminarem.")))
	case project.StatusCanceled:
		fmt.Println(color.YellowString(common.Tr("O ensaio foi cancelado.")))
	default:
		fmt.Println(color.RedString(common.Tr("O ensaio não chegou ao fim por um problema no Girus, e não no seu código.")))
	}
	if run.Error != "" {
		fmt.Println(clean(run.Error))
	}
	if run.Status != project.StatusPassed && !v.verbose {
		var tail []string
		for _, line := range run.Log {
			if !strings.HasPrefix(line, "::") {
				tail = append(tail, line)
			}
		}
		if tail = tail[max(0, len(tail)-logTail):]; len(tail) > 0 {
			fmt.Println(common.Tr("\nFim do log (o log inteiro sai com --verbose):"))
			for _, line := range tail {
				fmt.Println(color.HiBlackString("    " + line))
			}
			fmt.Println()
		}
	}
	fmt.Printf(common.Tr("Nota: %d de 100 (%d ok, %d com falha, %d pulados)\n"), run.Score, run.OK, run.Failed, run.Skipped)
	fmt.Printf(common.Tr("Tempo: %s\n"), duration(run.DurationSeconds))
	if run.Metrics.MemoryPeakBytes > 0 {
		fmt.Printf(common.Tr("Memória no pico: %s\n"), bytesText(run.Metrics.MemoryPeakBytes))
	}
	fmt.Println(common.Tr("Este resultado é um ensaio: quem aprova o capítulo é a MESA. Nada foi enviado."))
}

var historyProject string

var mesaHistoryCmd = &cobra.Command{
	Use:   "history " + common.Tr("[capítulo]"),
	Short: common.Tr("Mostra os ensaios anteriores"),
	Long: common.Tr(`Mostra os ensaios guardados neste Girus, do mais novo para o mais antigo. Se o Girus não
está no ar, ou não tem nenhum guardado, mostra as cópias de ~/.girus/projetos.`),
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, chapter := cmd.Context(), ""
		if len(args) > 0 {
			chapter = args[0]
		}
		var runs []project.Run
		if live.Healthy(ctx) {
			var err error
			if runs, err = project.Runs(ctx, historyProject, chapter); err != nil && !errors.Is(err, project.ErrUnsupported) {
				return err
			}
		}
		if len(runs) == 0 {
			var err error
			if runs, err = project.Saved(historyProject, chapter); err != nil {
				return err
			}
			if len(runs) == 0 {
				fmt.Println(common.Tr("Nenhum ensaio ainda. Entre na pasta de um capítulo e rode: girus mesa verify"))
				return nil
			}
			fmt.Fprintln(os.Stderr, common.Tr("Mostrando as cópias guardadas nesta máquina."))
		}
		rows := [][]string{{common.Tr("QUANDO"), common.Tr("PROJETO"), common.Tr("CAPÍTULO"), common.Tr("RESULTADO"), common.Tr("NOTA"), common.Tr("TEMPO"), "COMMIT"}}
		for _, run := range runs {
			when := clean(run.StartedAt)
			if at, err := time.Parse(time.RFC3339, run.StartedAt); err == nil {
				when = at.Local().Format("2006-01-02 15:04")
			}
			revision := clean(run.CommitSHA)
			if len(revision) > 7 {
				revision = revision[:7]
			}
			if run.Dirty && revision != "" {
				revision += "+"
			}
			rows = append(rows, []string{when, clean(run.Project), clean(run.Chapter), statusName(run.Status), scoreText(run), duration(run.DurationSeconds), revision})
		}
		helpers.Table(os.Stdout, 3, rows)
		fmt.Println(common.Tr("\nEnsaios são desta máquina: quem aprova um capítulo é a MESA."))
		return nil
	},
}

func statusName(status string) string {
	switch status {
	case project.StatusWaiting:
		return common.Tr("preparando")
	case project.StatusRunning:
		return common.Tr("rodando")
	case project.StatusPassed:
		return color.GreenString(common.Tr("passou"))
	case project.StatusFailed:
		return color.RedString(common.Tr("não passou"))
	case project.StatusTimeout:
		return color.RedString(common.Tr("tempo esgotado"))
	case project.StatusCanceled:
		return color.YellowString(common.Tr("cancelado"))
	case project.StatusError:
		return color.RedString(common.Tr("erro"))
	}
	return clean(status)
}

// duration escreve segundos como 45s ou 2min05s
func duration(seconds float64) string {
	total := int(max(seconds, 0) + 0.5)
	if total < 60 {
		return fmt.Sprintf("%ds", total)
	}
	return fmt.Sprintf("%dmin%02ds", total/60, total%60)
}

// bytesText escreve um tamanho em KiB, ou em MiB a partir de 1 MiB
func bytesText(size int64) string {
	if size < 1<<20 {
		return fmt.Sprintf("%d KiB", (size+1023)>>10)
	}
	return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
}

func init() {
	mesaInstallCmd.Flags().StringVarP(&packageFile, "file", "f", "", common.Tr("arquivo do pacote do projeto"))
	_ = mesaInstallCmd.MarkFlagRequired("file")
	mesaVerifyCmd.Flags().StringVar(&verifyProject, "project", "", common.Tr("projeto do capítulo, quando mais de um tem o mesmo nome de capítulo"))
	mesaVerifyCmd.Flags().StringVar(&verifyPath, "path", "", common.Tr("pasta do capítulo (padrão: a pasta atual)"))
	mesaVerifyCmd.Flags().BoolVarP(&verifyVerbose, "verbose", "v", false, common.Tr("mostra o log inteiro da execução"))
	mesaHistoryCmd.Flags().StringVar(&historyProject, "project", "", common.Tr("mostra só os ensaios deste projeto"))
	mesaCmd.AddCommand(mesaInstallCmd, mesaProjectsCmd, mesaVerifyCmd, mesaHistoryCmd)
	rootCmd.AddCommand(mesaCmd)
}
