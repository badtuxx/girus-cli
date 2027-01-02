package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/browser"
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

// whyUnnamed explica por que a MESA não informou o nome da conta e o que o aluno
// pode fazer para ele aparecer. Vazio quando o nome veio.
func whyUnnamed(p mesa.Profile) string {
	if !p.Unnamed {
		return ""
	}
	// Perfil público, ou conta que já autorizou mostrar o nome: falta o nome no perfil
	if (p.ProfilePublic != nil && *p.ProfilePublic) || p.Sharing.Identity {
		return common.Tr("A MESA não informou um nome para esta conta: o perfil dela não tem nome nem apelido preenchidos.\nPara aparecer, preencha o nome do seu perfil na plataforma da LINUXtips.")
	}
	text := common.Tr("A MESA não informou o nome desta conta: o perfil dela é privado e a conta ainda não autorizou o Girus a mostrar o nome.\nPara o nome aparecer, há dois caminhos: autorizar \"mostrar o meu nome e o meu XP\" na página do Girus na sua conta (uma vez só, e o perfil continua privado), ou deixar o perfil público na plataforma da LINUXtips.")
	if p.SettingsURL != "" {
		text += "\n" + common.Tr("Página do Girus na sua conta: ") + p.SettingsURL
	}
	return text
}

// level resume o nível e o XP da conta, que a MESA informa sempre
func level(p mesa.Profile) string {
	if p.Tier == "" {
		return fmt.Sprintf("%d XP", p.XP)
	}
	return fmt.Sprintf("%s, %d XP", p.Tier, p.XP)
}

// labsSent diz quantos laboratórios a MESA aceitou neste envio e, se ela recusou
// algum, por quê: o motivo que o aluno pode ter causado é ter apagado a prática na conta
func labsSent(sent, refused int) string {
	if refused > 0 {
		note := common.Tr("A MESA não aceitou parte do envio: o que foi concluído antes de você apagar a prática na sua conta não entra de novo.\n")
		switch {
		case sent <= 0:
			return common.Tr("Nenhum laboratório novo entrou no seu perfil.\n") + note
		case sent == 1:
			return common.Tr("1 laboratório enviado.\n") + note
		}
		return fmt.Sprintf(common.Tr("%d laboratórios enviados.\n"), sent) + note
	}
	switch {
	case sent <= 0:
		return common.Tr("Nenhum laboratório novo para enviar.\n")
	case sent == 1:
		return common.Tr("1 laboratório enviado. O resto já estava no seu perfil.\n")
	}
	return fmt.Sprintf(common.Tr("%d laboratórios enviados. O resto já estava no seu perfil.\n"), sent)
}

// labsEntered diz quantos laboratórios já concluídos entraram no perfil logo depois do login
func labsEntered(sent int) string {
	if sent == 1 {
		return common.Tr("1 laboratório já concluído neste cluster entrou no seu perfil.\n")
	}
	return fmt.Sprintf(common.Tr("%d laboratórios já concluídos neste cluster entraram no seu perfil.\n"), sent)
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
	// Só o que a tela mostra, e só para o Girus desta máquina
	_ = live.ShowProfile(ctx, map[string]any{"nick": p.Nick, "tier": p.Tier, "xp": p.XP, "profileUrl": p.ProfileURL, "unnamed": p.Unnamed})
}

// linked resume, em uma linha, a conta da MESA ligada a esta máquina, como o login
// a guardou: não chama a MESA. Vazio se ninguém fez login ou se a conta ainda não
// foi confirmada. Sem nome informado, reconhece o aluno sem inventar um nome.
func linked() (string, *mesa.Profile) {
	session, err := mesa.Load()
	if err != nil || !session.Confirmed {
		return "", nil
	}
	p := session.Profile
	return linkedLine(p), &p
}

// linkedLine é a frase do linked para um perfil
func linkedLine(p mesa.Profile) string {
	if p.Unnamed || p.Nick == "" {
		return fmt.Sprintf(common.T("Conta da LINUXtips ligada, %s", "Cuenta de LINUXtips conectada, %s"), level(p))
	}
	return fmt.Sprintf(common.T("Ligado à MESA como %s", "Conectado a MESA como %s"), account(p))
}

// askYes pergunta no terminal e devolve a resposta; Enter vale o padrão
func askYes(question string, fallback bool) bool {
	fmt.Print(question)
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer == "" {
		return fallback
	}
	return common.Yes(answer)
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
	{"aws", "AWS"}, {"ansible", "Ansible"}, {"observabilidade", common.Tr("Observabilidade")},
}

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
	if best != nil {
		if _, err := browser.LabPath(best.Name); err == nil {
			account.NextLab, account.NextLabTitle = best.Name, best.Title
		}
	}
	return account
}

// syncInsights envia, se o aluno autorizou, como foi cada passagem pelos labs
func syncInsights(ctx context.Context, session *mesa.Session) (int, error) {
	if !session.Profile.Sharing.Learning || !live.Healthy(ctx) {
		return 0, nil
	}
	attempts, err := live.Attempts(ctx)
	if err != nil {
		return 0, nil // backend anterior ao registro de tentativas
	}
	out := make([]mesa.Attempt, 0, len(attempts))
	for _, a := range attempts {
		item := mesa.Attempt{Name: a.Name, Title: a.Title, Category: a.Category, EndedAt: a.EndedAt, DurationSeconds: a.DurationSeconds, Finished: a.Finished}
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
		// Sem a conta confirmada pelo aluno, nada sai desta máquina
		if session.Confirmed {
			_, _ = syncPractice(ctx, session)
			_, _ = syncInsights(ctx, session)
		}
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
Os laboratórios que você já concluiu neste cluster antes do login também entram, no
primeiro envio.
Como foi cada tarefa e os comandos digitados só vão se você marcar isso na página de
confirmação. Veja o que vale com girus mesa privacy.`,
		`Conecta el Girus de esta máquina a su cuenta en MESA, la plataforma de formación de LINUXtips.

Usted confirma el acceso en el navegador, ya en su cuenta: la contraseña nunca pasa por la terminal.
Después del login, los laboratorios que concluya aquí entran en su perfil como práctica:
se envían el nombre del laboratorio, la tecnología, cuándo terminó, la duración y cuántas tareas y pistas.
Los laboratorios que ya concluyó en este clúster antes del login también entran, en el
primer envío.
Cómo fue cada tarea y los comandos escritos solo se envían si usted lo marca en la página de
confirmación. Vea lo que se aplica con girus mesa privacy.`),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if session, err := mesa.Load(); err == nil {
			fmt.Printf(common.T("Você já está ligado como %s. Para trocar de conta, rode girus mesa logout antes.\n", "Ya está conectado como %s. Para cambiar de cuenta, ejecute girus mesa logout antes.\n"), account(session.Profile))
			return nil
		}
		// Um token de outro endereço da MESA não fica para trás, valendo sem ninguém ver
		if old, err := mesa.Stored(); err == nil {
			_ = old.Revoke(ctx)
			_ = mesa.Forget()
		}
		base, device, err := mesa.Start(ctx, cliVersion())
		if err != nil {
			return err
		}
		if !mesa.Official(base) {
			fmt.Printf(common.T("\nAVISO: este login não usa o endereço oficial da MESA, e sim %s\n", "\nAVISO: este login no usa la dirección oficial de MESA, sino %s\n"), base)
		}
		target := device.CompleteURI
		if target == "" {
			target = device.VerificationURI
		}
		fmt.Println(common.T("\nConfirme este código na MESA:", "\nConfirme este código en MESA:"))
		fmt.Printf("\n    %s\n\n", device.UserCode)
		fmt.Println("  " + target)
		fmt.Println(common.T("\nSó autorize se o código na página for este e se foi você quem pediu.\nNão mostre o código em tela compartilhada: quem o vê pode ligar este Girus à conta dele.",
			"\nAutorice solo si el código en la página es este y si fue usted quien lo pidió.\nNo muestre el código en pantalla compartida: quien lo vea puede conectar este Girus a su propia cuenta."))
		if interactive() && helpers.OpenBrowser(target) == nil {
			fmt.Println(common.T("Abri esse endereço no navegador.", "Se abrió esa dirección en el navegador."))
		}
		fmt.Println(common.T("Esperando a confirmação...", "Esperando la confirmación..."))

		token, err := mesa.Wait(ctx, base, device)
		switch {
		case errors.Is(err, mesa.ErrDenied):
			return errors.New(common.T("o pedido foi negado na MESA. Nada foi ligado", "la solicitud fue rechazada en MESA. No se conectó nada"))
		case errors.Is(err, mesa.ErrExpired):
			return errors.New(common.T("o código venceu. Rode girus mesa login de novo", "el código venció. Ejecute girus mesa login de nuevo"))
		case err != nil:
			return err
		}
		session := &mesa.Session{URL: base, Token: token}
		if session.Profile, err = session.Me(ctx); err != nil {
			_ = session.Revoke(ctx)
			return err
		}
		named := !session.Profile.Unnamed
		if named {
			fmt.Printf(common.T("\nEste Girus foi ligado à conta %s.\n", "\nEste Girus fue conectado a la cuenta %s.\n"), account(session.Profile))
		} else {
			// Sem nome não há como reconhecer a conta: o terminal diz isso, em vez de
			// mostrar um nome genérico como se identificasse alguém
			fmt.Printf(common.Tr("\nEste Girus foi ligado a uma conta da MESA, mas não dá para dizer aqui de quem ela é.\nO que a MESA informou: %s.\n"), level(session.Profile))
			fmt.Println(whyUnnamed(session.Profile))
		}
		if !interactive() {
			// Sem terminal não há quem confirme a conta: fica ligada, mas nada é enviado
			if err := session.Save(); err != nil {
				return err
			}
			publish(ctx, &session.Profile)
			fmt.Println(common.T("Para enviar seus laboratórios, confirme a conta rodando: girus mesa sync", "Para enviar sus laboratorios, confirme la cuenta ejecutando: girus mesa sync"))
			return nil
		}
		// Quem viu o código na tela pode ter confirmado com a conta dele: o aluno confere
		// antes de qualquer envio
		fmt.Println(common.Tr("Se você confirmar, os laboratórios que já concluiu neste cluster também entram no seu perfil."))
		// Com o nome na tela, Enter confirma. Sem nome, a pergunta é outra e só um
		// "s" digitado confirma: quem viu o código pode ter autorizado com a conta dele
		question, fallback := common.T("É a sua conta? [S/n] ", "¿Es su cuenta? [S/n] "), true
		if !named {
			question, fallback = fmt.Sprintf(common.Tr("Foi você quem autorizou o código %s na MESA agora, com a sua conta? [s/N] "), device.UserCode), false
		}
		if !askYes(question, fallback) {
			_ = session.Revoke(ctx)
			fmt.Println(common.T("Login desfeito: o acesso foi revogado e nada foi enviado.", "Login deshecho: el acceso fue revocado y no se envió nada."))
			return nil
		}
		session.Confirmed = true
		if err := session.Save(); err != nil {
			return err
		}
		publish(ctx, &session.Profile)
		if sent, err := syncPractice(ctx, session); err == nil && sent > 0 {
			fmt.Print(labsEntered(sent))
		}
		_, _ = syncInsights(ctx, session)
		if !live.Healthy(ctx) {
			return nil
		}
		summary := buildAccount(ctx, session.Profile)
		open, err := tui.Welcome(ctx, *summary)
		if err != nil || !open {
			return err
		}
		return openGirus(ctx, "/lab/"+summary.NextLab)
	},
}

var logoutCmd = &cobra.Command{
	Use:          "logout",
	Short:        common.T("Desliga o Girus da sua conta na MESA", "Desconecta Girus de su cuenta en MESA"),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		// Vale a conta que está no disco, mesmo ligada por outro endereço da MESA: o
		// token é revogado em quem o emitiu, e nunca fica para trás
		session, err := mesa.Stored()
		if errors.Is(err, mesa.ErrLoggedOut) {
			_ = mesa.Forget()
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
			fmt.Println(common.T("Nenhuma conta ligada. Aluno da LINUXtips? Rode: girus mesa login", "Ninguna cuenta conectada. ¿Alumno de LINUXtips? Ejecute: girus mesa login"))
			return nil
		}
		if err != nil {
			return err
		}
		profile, err := session.Me(cmd.Context())
		if errors.Is(err, mesa.ErrLoggedOut) {
			_ = mesa.Forget()
			publish(cmd.Context(), nil)
			return errors.New(common.T("o acesso foi revogado na MESA. Rode girus mesa login de novo", "el acceso fue revocado en MESA. Ejecute girus mesa login de nuevo"))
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
		if why := whyUnnamed(profile); why != "" {
			fmt.Println(why)
		}
		return nil
	},
}

var syncCmd = &cobra.Command{
	Use:          "sync",
	Short:        common.T("Envia para a MESA os laboratórios concluídos", "Envía a MESA los laboratorios concluidos"),
	Long:         common.Tr("Envia para a MESA os laboratórios concluídos neste cluster que ainda não estão no seu perfil,\ninclusive os que você concluiu antes do login. O que você apagou na página do Girus na\nsua conta não volta: a MESA só aceita o que foi concluído depois de você apagar."),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		session, err := mesa.Load()
		if errors.Is(err, mesa.ErrLoggedOut) {
			return errors.New(common.T("nenhuma conta ligada. Rode: girus mesa login", "ninguna cuenta conectada. Ejecute: girus mesa login"))
		}
		if err != nil {
			return err
		}
		// O que pode ser enviado é o que a conta autoriza agora, não o que estava
		// guardado em disco: sem resposta da MESA, nada sai
		profile, err := session.Me(ctx)
		if errors.Is(err, mesa.ErrLoggedOut) {
			_ = mesa.Forget()
			publish(ctx, nil)
			return errors.New(common.T("o acesso foi revogado na MESA. Rode girus mesa login de novo", "el acceso fue revocado en MESA. Ejecute girus mesa login de nuevo"))
		}
		if err != nil {
			return err
		}
		session.Profile = profile
		if !live.Healthy(ctx) {
			return errors.New(common.T("o Girus não está no ar. Rode: girus create cluster", "Girus no está en ejecución. Ejecute: girus create cluster"))
		}
		fmt.Printf(common.T("Enviando para a conta %s.\n", "Enviando a la cuenta %s.\n"), account(profile))
		// Pedir o envio, vendo a conta, é a confirmação de que ela é a do aluno
		session.Confirmed = true
		if err := session.Save(); err != nil {
			return err
		}
		sent, err := syncPractice(ctx, session)
		if err != nil {
			return err
		}
		if _, err := syncInsights(ctx, session); err != nil {
			return err
		}
		fmt.Print(labsSent(sent, session.Refused))
		return nil
	},
}

var (
	privacyCommands string
	privacyErase    bool
)

var privacyCmd = &cobra.Command{
	Use:   "privacy",
	Short: common.T("Mostra e limita o que este Girus guarda e compartilha", "Muestra y limita lo que este Girus guarda y comparte"),
	Long: common.T(`Mostra o que este Girus guarda nesta máquina e o que envia para a MESA.

Nesta máquina, com ou sem login: os comandos digitados nas últimas passagens pelos
laboratórios ficam no cluster do Girus, com senhas e tokens mascarados. Apague com
--apagar. Um comando digitado com um espaço na frente não é registrado.

Para a MESA, sempre depois do login: nome e título do laboratório concluído, tecnologia,
quando terminou, duração, número de tarefas e de dicas. Isso vale também para os
laboratórios que você já tinha concluído neste cluster antes do login.
Para a MESA, só se você autorizou na sua conta: como foi cada tarefa (nome da tarefa,
tempo, dicas, onde parou) e, à parte, os comandos digitados. Só vai o que aconteceu
depois da autorização. O mascaramento é uma rede de proteção, não uma garantia.

--comandos off faz este computador nunca enviar comandos, qualquer que seja a
autorização da conta. Para parar tudo, use girus mesa logout.`,
		`Muestra lo que este Girus guarda en esta máquina y lo que envía a MESA.

En esta máquina, con o sin login: los comandos escritos en los últimos intentos en los
laboratorios quedan en el clúster de Girus, con contraseñas y tokens enmascarados. Bórrelos con
--apagar. Un comando escrito con un espacio delante no se registra.

A MESA, siempre después del login: nombre y título del laboratorio concluido, tecnología,
cuándo terminó, duración, número de tareas y de pistas. Esto vale también para los
laboratorios que ya había concluido en este clúster antes del login.
A MESA, solo si lo autorizó en su cuenta: cómo fue cada tarea (nombre de la tarea,
tiempo, pistas, dónde se detuvo) y, aparte, los comandos escritos. Solo se envía lo que
ocurrió después de la autorización. El enmascaramiento es una red de protección, no una garantía.

--comandos off hace que este equipo nunca envíe comandos, sea cual sea la
autorización de la cuenta. Para detener todo, use girus mesa logout.`),
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if privacyCommands != "" && privacyCommands != "on" && privacyCommands != "off" {
			return errors.New(common.T("use --comandos on ou --comandos off", "use --comandos on o --comandos off"))
		}
		if privacyErase {
			if !live.Healthy(ctx) {
				return errors.New(common.T("o Girus não está no ar: não há o que apagar agora. Rode girus start e tente de novo", "Girus no está en ejecución: no hay nada que borrar ahora. Ejecute girus start e inténtelo de nuevo"))
			}
			if err := live.ClearAttempts(ctx); err != nil {
				return fmt.Errorf(common.T("não foi possível apagar: %v", "no fue posible borrar: %v"), err)
			}
			fmt.Println(common.T("Passagens e comandos guardados neste Girus foram apagados.", "Los intentos y comandos guardados en este Girus fueron borrados."))
		}
		session, err := mesa.Load()
		if errors.Is(err, mesa.ErrLoggedOut) {
			fmt.Println(common.T("Nenhuma conta ligada: este Girus não envia nada para a MESA.", "Ninguna cuenta conectada: este Girus no envía nada a MESA."))
			return nil
		}
		if err != nil {
			return err
		}
		if privacyCommands != "" {
			session.NoCommands = privacyCommands == "off"
		}
		// A escolha mora na MESA: o terminal mostra o que vale agora e só pode restringir
		if profile, err := session.Me(ctx); err == nil {
			session.Profile = profile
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
		sharing := session.Profile.Sharing
		fmt.Println(common.T("Conclusão dos laboratórios:        ligado (faz parte do login)", "Conclusión de los laboratorios:     activado (es parte del login)"))
		fmt.Println(common.T("Como foi cada tarefa:              ", "Cómo fue cada tarea:                ") + state(sharing.Learning))
		commands := state(sharing.Learning && sharing.Commands && !session.NoCommands)
		if session.NoCommands {
			commands += common.T(" (recusado neste computador)", " (rechazado en este equipo)")
		}
		fmt.Println(common.T("Comandos digitados, mascarados:    ", "Comandos escritos, enmascarados:    ") + commands)
		if !session.Confirmed {
			fmt.Println(common.T("\nA conta ainda não foi confirmada: nada é enviado até você rodar girus mesa sync.", "\nLa cuenta aún no fue confirmada: no se envía nada hasta que ejecute girus mesa sync."))
		}
		if session.Profile.SettingsURL != "" {
			fmt.Println(common.T("\nPara mudar na conta: ", "\nPara cambiar en la cuenta: ") + session.Profile.SettingsURL)
		}
		return nil
	},
}

func init() {
	privacyCmd.Flags().StringVar(&privacyCommands, "comandos", "", common.T("off: este computador nunca envia comandos; on: volta a valer a autorização da conta", "off: este equipo nunca envía comandos; on: vuelve a aplicarse la autorización de la cuenta"))
	privacyCmd.Flags().BoolVar(&privacyErase, "apagar", false, common.T("Apaga as passagens e os comandos guardados neste Girus", "Borra los intentos y comandos guardados en este Girus"))
	mesaCmd.AddCommand(loginCmd, logoutCmd, whoamiCmd, syncCmd, privacyCmd)
	for _, target := range []*cobra.Command{loginCmd, logoutCmd, whoamiCmd, syncCmd, privacyCmd} {
		rootCmd.AddCommand(movedToMesa(target))
	}
}
