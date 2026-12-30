package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/helpers"
	"github.com/badtuxx/girus-cli/internal/live"
	"github.com/badtuxx/girus-cli/internal/mesa"
	"github.com/badtuxx/girus-cli/internal/tui"
	"github.com/spf13/cobra"
)

func cliVersion() string {
	if common.Version == "" {
		return "dev"
	}
	return common.Version
}

func account(p mesa.Profile) string {
	line := p.Nick
	if p.Tier != "" {
		line += ", " + p.Tier
	}
	if p.XP > 0 {
		line += fmt.Sprintf(", %d XP", p.XP)
	}
	return line
}

// publish mostra o perfil na interface web do Girus, se ela estiver no ar
func publish(ctx context.Context, p *mesa.Profile) {
	if !live.Healthy(ctx) {
		return
	}
	if p == nil {
		_ = live.ShowProfile(ctx, nil)
		return
	}
	_ = live.ShowProfile(ctx, map[string]any{"nick": p.Nick, "name": p.Name, "tier": p.Tier, "xp": p.XP, "profileUrl": p.ProfileURL})
}

// syncPractice envia para a MESA os labs concluídos que ainda não foram
func syncPractice(ctx context.Context, session *mesa.Session) (int, error) {
	if !live.Healthy(ctx) {
		return 0, nil
	}
	done, err := live.Progress(ctx)
	if err != nil {
		return 0, nil // backend anterior ao progresso no servidor: nada a enviar
	}
	labs := make([]mesa.Practice, 0, len(done))
	for _, d := range done {
		labs = append(labs, mesa.Practice{Name: d.Name, Title: d.Title, Category: d.Category, CompletedAt: d.CompletedAt,
			DurationSeconds: d.DurationSeconds, Tasks: d.Tasks, Hints: d.Hints})
	}
	return session.Send(ctx, labs)
}

var trackNames = []struct{ id, name string }{
	{"linux", "Linux"}, {"git", "Git"}, {"docker", "Docker"}, {"kubernetes", "Kubernetes"}, {"terraform", "Terraform"},
	{"aws", "AWS"}, {"ansible", "Ansible"}, {"observabilidade", "Observabilidade"},
}

var labName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

var levels = map[string]int{"iniciante": 0, "intermediario": 1, "avancado": 2}

// buildAccount junta o perfil da MESA com o progresso neste Girus: trilhas e o próximo
// lab, que é o mais simples ainda não feito na tecnologia em que o aluno parou.
func buildAccount(ctx context.Context, p mesa.Profile) *tui.Account {
	account := &tui.Account{Nick: p.Nick, Tier: p.Tier, XP: p.XP, NextTier: p.NextTier, NextTierXP: p.NextTierXP}
	labs, err := live.Labs(ctx)
	if err != nil {
		return account
	}
	done, last := map[string]bool{}, ""
	if progress, err := live.Progress(ctx); err == nil {
		for _, d := range progress {
			done[d.Name], last = true, d.Category
		}
	}
	for _, track := range trackNames {
		entry := tui.Track{Name: track.name}
		for _, lab := range labs {
			if lab.Category == track.id {
				entry.Total++
				if done[lab.Name] {
					entry.Done++
				}
			}
		}
		if entry.Total > 0 {
			account.Tracks = append(account.Tracks, entry)
		}
	}
	rank := func(lab live.LabInfo) [3]int {
		other := 1
		if lab.Category == last || last == "" {
			other = 0
		}
		track := len(trackNames)
		for i, t := range trackNames {
			if t.id == lab.Category {
				track = i
			}
		}
		return [3]int{other, levels[lab.Level], track}
	}
	var best *live.LabInfo
	for i, lab := range labs {
		if done[lab.Name] || lab.Category == "" {
			continue
		}
		if a, b := rank(lab), [3]int{9, 9, 99}; best == nil || func() bool {
			b = rank(*best)
			return a[0] < b[0] || (a[0] == b[0] && (a[1] < b[1] || (a[1] == b[1] && (a[2] < b[2] || (a[2] == b[2] && lab.Name < best.Name)))))
		}() {
			best = &labs[i]
		}
	}
	// O nome vai para o endereço que o navegador abre: só o formato de nome de lab
	if best != nil && labName.MatchString(best.Name) {
		account.NextLab, account.NextLabTitle = best.Name, best.Title
	}
	return account
}

// syncInsights envia, se o aluno autorizou, como foi cada passagem pelos labs
func syncInsights(ctx context.Context, session *mesa.Session) (int, error) {
	if !session.Consent.Learning || !live.Healthy(ctx) {
		return 0, nil
	}
	attempts, err := live.Attempts(ctx)
	if err != nil {
		return 0, nil // backend anterior ao registro de tentativas
	}
	out := make([]mesa.Attempt, 0, len(attempts))
	for _, a := range attempts {
		item := mesa.Attempt{Name: a.Name, Category: a.Category, EndedAt: a.EndedAt, DurationSeconds: a.DurationSeconds, Finished: a.Finished}
		for _, task := range a.Tasks {
			item.Tasks = append(item.Tasks, mesa.TaskInsight{Name: task.Name, Seconds: task.Seconds, Hints: task.Hints, Commands: task.Commands, Done: task.Done})
		}
		for _, c := range a.Commands {
			item.Commands = append(item.Commands, mesa.CommandInsight{Task: c.Task, Text: c.Text})
		}
		out = append(out, item)
	}
	return session.SendInsights(ctx, out)
}

// askConsent pergunta, uma vez, o que o aluno aceita compartilhar além da conclusão
// dos labs. As duas respostas começam em não, e sem terminal ninguém responde por ele.
func askConsent(session *mesa.Session) {
	if !interactive() {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	yes := func(question string) bool {
		fmt.Print(question + " [s/N] ")
		answer, _ := reader.ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(answer))
		return answer == "s" || answer == "sim" || answer == "si" || answer == "sí" || answer == "y"
	}
	fmt.Println(common.T("\nDuas escolhas, que você muda quando quiser com girus privacy:", "\nDos elecciones, que cambia cuando quiera con girus privacy:"))
	session.Consent.Learning = yes(common.T("Compartilhar como foi cada tarefa (tempo, dicas e onde você parou), para a LINUXtips melhorar os labs e apontar o que revisar?",
		"¿Compartir cómo fue cada tarea (tiempo, pistas y dónde se detuvo), para que LINUXtips mejore los labs e indique qué repasar?"))
	if session.Consent.Learning {
		session.Consent.Commands = yes(common.T("Compartilhar também os comandos que você digita nos labs? Senhas e tokens são mascarados antes de sair, mas confira o que você digita.",
			"¿Compartir también los comandos que escribe en los labs? Contraseñas y tokens se ocultan antes de salir, pero revise lo que escribe."))
	}
}

// refreshAccount atualiza perfil e prática sem atrapalhar quem só quer usar o girus.
// Devolve a conta para o painel, ou nil se ninguém está logado.
func refreshAccount(ctx context.Context) *tui.Account {
	session, err := mesa.Load()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	profile, err := session.Me(ctx)
	if errors.Is(err, mesa.ErrLoggedOut) {
		// O token foi revogado na MESA: a máquina esquece a conta
		_ = mesa.Forget()
		publish(ctx, nil)
		return nil
	}
	if err == nil {
		session.Profile = profile
		_ = session.Save()
		publish(ctx, &profile)
		_, _ = syncPractice(ctx, session)
		_, _ = syncInsights(ctx, session)
	}
	return buildAccount(ctx, session.Profile)
}

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: common.T("Liga o Girus à sua conta de aluno na MESA", "Conecta Girus a su cuenta de alumno en MESA"),
	Long: common.T(`Liga o Girus desta máquina à sua conta na MESA, a plataforma dos treinamentos da LINUXtips.

Você confirma o acesso no navegador, já na sua conta: a senha nunca passa pelo terminal.
Depois do login, os laboratórios que você concluir aqui entram no seu perfil como prática:
vão o nome do laboratório, a tecnologia, quando terminou, a duração e quantas tarefas e dicas.
Como foi cada tarefa e os comandos digitados só vão se você aceitar, e o login pergunta.
Veja e mude suas escolhas com girus privacy.`,
		`Conecta Girus de esta máquina a su cuenta en MESA, la plataforma de los entrenamientos de LINUXtips.

Usted confirma el acceso en el navegador, ya en su cuenta: la contraseña nunca pasa por la terminal.
Después del login, los laboratorios que concluya aquí entran en su perfil como práctica:
se envían el nombre del laboratorio, la tecnología, cuándo terminó, la duración y cuántas tareas y pistas.
Cómo fue cada tarea y los comandos escritos solo se envían si usted acepta, y el login pregunta.
Vea y cambie sus elecciones con girus privacy.`),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if session, err := mesa.Load(); err == nil {
			fmt.Printf(common.T("Você já está ligado como %s. Para trocar de conta, rode girus logout antes.\n", "Ya está conectado como %s. Para cambiar de cuenta, ejecute girus logout antes.\n"), account(session.Profile))
			return nil
		}
		base, device, err := mesa.Start(ctx, cliVersion())
		if err != nil {
			return err
		}
		fmt.Println(common.T("\nConfirme este código na MESA:", "\nConfirme este código en MESA:"))
		fmt.Printf("\n    %s\n\n", device.UserCode)
		fmt.Println("  " + device.VerificationURI)
		target := device.CompleteURI
		if target == "" {
			target = device.VerificationURI
		}
		if interactive() && helpers.OpenBrowser(target) == nil {
			fmt.Println(common.T("\nAbri a página no navegador. Só autorize se o código for o mesmo.", "\nAbrí la página en el navegador. Autorice solo si el código es el mismo."))
		}
		fmt.Println(common.T("Esperando a confirmação...", "Esperando la confirmación..."))

		token, err := mesa.Wait(ctx, base, device)
		switch {
		case errors.Is(err, mesa.ErrDenied):
			return errors.New(common.T("o pedido foi negado na MESA. Nada foi ligado", "la solicitud fue rechazada en MESA. No se conectó nada"))
		case errors.Is(err, mesa.ErrExpired):
			return errors.New(common.T("o código venceu. Rode girus login de novo", "el código venció. Ejecute girus login de nuevo"))
		case err != nil:
			return err
		}
		session := &mesa.Session{URL: base, Token: token}
		if session.Profile, err = session.Me(ctx); err != nil {
			return err
		}
		if err := session.Save(); err != nil {
			return err
		}
		fmt.Printf(common.T("\nPronto. Girus ligado à conta %s.\n", "\nListo. Girus conectado a la cuenta %s.\n"), account(session.Profile))
		askConsent(session)
		if err := session.Save(); err != nil {
			return err
		}
		publish(ctx, &session.Profile)
		if sent, err := syncPractice(ctx, session); err == nil && sent > 0 {
			fmt.Printf(common.T("%d laboratórios já concluídos entraram no seu perfil.\n", "%d laboratorios ya concluidos entraron en su perfil.\n"), sent)
		}
		_, _ = syncInsights(ctx, session)
		if !interactive() || !live.Healthy(ctx) {
			return nil
		}
		summary := buildAccount(ctx, session.Profile)
		open, err := tui.Welcome(ctx, *summary)
		if err != nil || !open {
			return err
		}
		return helpers.OpenBrowser("http://localhost:8000/lab/" + summary.NextLab)
	},
}

var logoutCmd = &cobra.Command{
	Use:          "logout",
	Short:        common.T("Desliga o Girus da sua conta na MESA", "Desconecta Girus de su cuenta en MESA"),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		session, err := mesa.Load()
		if errors.Is(err, mesa.ErrLoggedOut) {
			fmt.Println(common.T("Nenhuma conta ligada.", "Ninguna cuenta conectada."))
			return nil
		}
		if err != nil {
			return err
		}
		// A cópia local sai mesmo que a MESA não responda: o aluno pediu para desligar
		revokeErr := session.Revoke(ctx)
		if err := mesa.Forget(); err != nil {
			return err
		}
		publish(ctx, nil)
		if revokeErr != nil {
			fmt.Println(common.T("Conta removida desta máquina, mas a MESA não respondeu. Revogue o acesso também nas configurações da sua conta.", "Cuenta eliminada de esta máquina, pero MESA no respondió. Revoque el acceso también en la configuración de su cuenta."))
			return nil
		}
		fmt.Println(common.T("Conta desligada. O acesso foi revogado na MESA.", "Cuenta desconectada. El acceso fue revocado en MESA."))
		return nil
	},
}

var whoamiCmd = &cobra.Command{
	Use:          "whoami",
	Short:        common.T("Mostra a conta da MESA ligada a este Girus", "Muestra la cuenta de MESA conectada a este Girus"),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		session, err := mesa.Load()
		if errors.Is(err, mesa.ErrLoggedOut) {
			fmt.Println(common.T("Nenhuma conta ligada. Aluno da LINUXtips? Rode: girus login", "Ninguna cuenta conectada. ¿Alumno de LINUXtips? Ejecute: girus login"))
			return nil
		}
		if err != nil {
			return err
		}
		profile, err := session.Me(cmd.Context())
		if errors.Is(err, mesa.ErrLoggedOut) {
			_ = mesa.Forget()
			publish(cmd.Context(), nil)
			return errors.New(common.T("o acesso foi revogado na MESA. Rode girus login de novo", "el acceso fue revocado en MESA. Ejecute girus login de nuevo"))
		}
		if err != nil {
			return err
		}
		session.Profile = profile
		_ = session.Save()
		fmt.Println(account(profile))
		if profile.ProfileURL != "" {
			fmt.Println(profile.ProfileURL)
		}
		return nil
	},
}

var syncCmd = &cobra.Command{
	Use:          "sync",
	Short:        common.T("Envia para a MESA os laboratórios concluídos", "Envía a MESA los laboratorios concluidos"),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		session, err := mesa.Load()
		if errors.Is(err, mesa.ErrLoggedOut) {
			return errors.New(common.T("nenhuma conta ligada. Rode: girus login", "ninguna cuenta conectada. Ejecute: girus login"))
		}
		if err != nil {
			return err
		}
		if !live.Healthy(cmd.Context()) {
			return errors.New(common.T("o Girus não está no ar. Rode: girus create cluster", "Girus no está en línea. Ejecute: girus create cluster"))
		}
		sent, err := syncPractice(cmd.Context(), session)
		if err != nil {
			return err
		}
		if _, err := syncInsights(cmd.Context(), session); err != nil {
			return err
		}
		fmt.Printf(common.T("%d laboratórios enviados. %s\n", "%d laboratorios enviados. %s\n"), sent, strings.TrimSpace(common.T("O resto já estava no seu perfil.", "El resto ya estaba en su perfil.")))
		return nil
	},
}

var privacyLearning, privacyCommands string

var privacyCmd = &cobra.Command{
	Use:   "privacy",
	Short: common.T("Mostra e muda o que este Girus compartilha com a MESA", "Muestra y cambia lo que este Girus comparte con MESA"),
	Long: common.T(`Mostra o que este Girus envia para a MESA e deixa você mudar.

Sempre, depois do login: nome do laboratório concluído, tecnologia, quando terminou, duração,
número de tarefas e de dicas.
Só se você ligar: como foi cada tarefa (--aprendizado on) e os comandos digitados, com
senhas e tokens mascarados (--comandos on). Para parar tudo, use girus logout.`,
		`Muestra lo que este Girus envía a MESA y le permite cambiarlo.

Siempre, después del login: nombre del laboratorio concluido, tecnología, cuándo terminó, duración,
número de tareas y de pistas.
Solo si lo activa: cómo fue cada tarea (--aprendizado on) y los comandos escritos, con
contraseñas y tokens ocultos (--comandos on). Para detener todo, use girus logout.`),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		session, err := mesa.Load()
		if errors.Is(err, mesa.ErrLoggedOut) {
			fmt.Println(common.T("Nenhuma conta ligada: este Girus não envia nada para a MESA.", "Ninguna cuenta conectada: este Girus no envía nada a MESA."))
			return nil
		}
		if err != nil {
			return err
		}
		for _, change := range []struct {
			value  string
			target *bool
		}{{privacyLearning, &session.Consent.Learning}, {privacyCommands, &session.Consent.Commands}} {
			switch change.value {
			case "":
			case "on":
				*change.target = true
			case "off":
				*change.target = false
			default:
				return errors.New(common.T("use on ou off", "use on u off"))
			}
		}
		// Os comandos são parte do aprendizado: sem ele, não vão
		if !session.Consent.Learning {
			session.Consent.Commands = false
		}
		if err := session.Save(); err != nil {
			return err
		}
		state := func(on bool) string {
			if on {
				return common.T("ligado", "activado")
			}
			return common.T("desligado", "desactivado")
		}
		fmt.Println(common.T("Conclusão dos laboratórios:        ligado (faz parte do login)", "Conclusión de los laboratorios:    activado (es parte del login)"))
		fmt.Println(common.T("Como foi cada tarefa:              ", "Cómo fue cada tarea:               ") + state(session.Consent.Learning))
		fmt.Println(common.T("Comandos digitados, mascarados:    ", "Comandos escritos, ocultos:        ") + state(session.Consent.Commands))
		return nil
	},
}

func init() {
	privacyCmd.Flags().StringVar(&privacyLearning, "aprendizado", "", "on ou off")
	privacyCmd.Flags().StringVar(&privacyCommands, "comandos", "", "on ou off")
	rootCmd.AddCommand(loginCmd, logoutCmd, whoamiCmd, syncCmd, privacyCmd)
}
