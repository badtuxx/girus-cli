package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/badtuxx/girus-cli/internal/live"
)

const replaySpeed = 6

type form int

const (
	formNone form = iota
	formUpdate
	formPostmortem
)

type shellDoneMsg struct{ err error }

type onCall struct {
	session *live.Session
	shell   func(live.State) *exec.Cmd
	inShell *atomic.Bool

	width, height int
	ticks         int
	form          form
	inputs        []textinput.Model
	field         int
	replayFrom    int64 // -1 quando ao vivo
	replayStart   time.Time
	leaving       bool
	saved         string
}

// OnCall abre a tela de plantão. shell monta o comando que abre o terminal do aluno.
func OnCall(ctx context.Context, shell func(live.State) *exec.Cmd) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	inShell := &atomic.Bool{}
	session := &live.Session{OnAlert: func(m live.Mark) {
		// \a toca o sino do terminal: é o pager. No terminal do aluno, o aviso vai junto.
		if inShell.Load() {
			fmt.Fprintf(os.Stderr, "\r\n\a%s\r\n%s\r\n", danger.Render(m.Text), warn.Render(t("Saia com exit para assumir no painel.", "Salga con exit para asumir el incidente en el panel.")))
		} else {
			fmt.Fprint(os.Stderr, "\a")
		}
	}}
	go session.Run(ctx)
	_, err := tea.NewProgram(onCall{session: session, shell: shell, inShell: inShell, replayFrom: -1}, tea.WithContext(ctx)).Run()
	return err
}

func (m onCall) Init() tea.Cmd { return tick() }

func input(placeholder string, limit int) textinput.Model {
	in := textinput.New()
	in.Placeholder = placeholder
	in.CharLimit = limit
	in.Prompt = ""
	return in
}

func (m *onCall) open(f form) tea.Cmd {
	m.form, m.field, m.saved = f, 0, ""
	if f == formUpdate {
		m.inputs = []textinput.Model{input(t("Identificamos a falha e estamos corrigindo", "Identificamos el fallo y lo estamos corrigiendo"), 280)}
	} else {
		m.inputs = []textinput.Model{
			input(t("O que o cliente sentiu, e por quanto tempo?", "¿Qué sintió el cliente y por cuánto tiempo?"), 2000),
			input(t("O que quebrou, e qual evidência mostrou isso?", "¿Qué se rompió y qué evidencia lo mostró?"), 2000),
			input(t("O que mudar no processo para não repetir?", "¿Qué cambiar en el proceso para que no se repita?"), 2000),
		}
	}
	return m.inputs[0].Focus()
}

func (m *onCall) submit() {
	var values []string
	for _, in := range m.inputs {
		value := strings.TrimSpace(in.Value())
		if value == "" {
			m.session.SetNotice(t("Preencha todos os campos.", "Complete todos los campos."))
			return
		}
		values = append(values, value)
	}
	if m.form == formUpdate {
		m.session.Send(live.Action{Action: "update", Text: values[0]})
	} else {
		m.session.Send(live.Action{Action: "postmortem", Postmortem: &live.Postmortem{Impact: values[0], RootCause: values[1], Prevention: values[2]}})
	}
	m.form = formNone
}

func (m onCall) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		move := 0
		switch key.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.form = formNone
			return m, nil
		case "enter":
			if m.field == len(m.inputs)-1 {
				m.submit()
				return m, nil
			}
			move = 1
		case "tab", "down":
			move = 1
		case "shift+tab", "up":
			move = len(m.inputs) - 1
		}
		if move > 0 {
			m.inputs[m.field].Blur()
			m.field = (m.field + move) % len(m.inputs)
			return m, m.inputs[m.field].Focus()
		}
	}
	var cmd tea.Cmd
	m.inputs[m.field], cmd = m.inputs[m.field].Update(msg)
	return m, cmd
}

func stageOf(v live.View) string {
	if v.State == nil || v.State.Incident == nil {
		return ""
	}
	return v.State.Incident.Stage
}

func (m onCall) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tickMsg:
		m.ticks++
		if m.replayFrom >= 0 {
			if v := m.session.View(); m.moment(v) >= v.Now {
				m.replayFrom = -1
			}
		}
		// O pager insiste até alguém assumir
		if m.ticks%32 == 0 && stageOf(m.session.View()) == live.StageOpen {
			return m, tea.Batch(tick(), tea.Raw("\a"))
		}
		return m, tick()
	case shellDoneMsg:
		m.inShell.Store(false)
		var exit *exec.ExitError
		if msg.err != nil && !errors.As(msg.err, &exit) {
			m.session.SetNotice(t("Não foi possível abrir o terminal: ", "No fue posible abrir la terminal: ") + msg.err.Error())
		}
		return m, nil
	}
	if m.form != formNone {
		return m.updateForm(msg)
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	v := m.session.View()
	stage := stageOf(v)
	pressed := key.String()
	if m.leaving {
		if pressed == "s" || pressed == "y" || pressed == "ctrl+c" {
			return m, tea.Quit
		}
		m.leaving = false
		return m, nil
	}
	switch pressed {
	case "ctrl+c":
		return m, tea.Quit
	case "q", "esc":
		if m.replayFrom >= 0 {
			m.replayFrom = -1
			return m, nil
		}
		if stage == live.StageOpen || stage == live.StageAck {
			m.leaving = true
			return m, nil
		}
		return m, tea.Quit
	}
	if v.State == nil || v.State.Status != "ready" {
		return m, nil
	}
	switch pressed {
	case "enter":
		switch {
		case stage == live.StageOpen:
			m.session.Send(live.Action{Action: "ack"})
		case stage == live.StageResolved:
			return m, m.open(formPostmortem)
		case !v.State.OnCall && (stage == "" || stage == live.StageClosed):
			m.replayFrom, m.saved = -1, ""
			m.session.Send(live.Action{Action: "oncall"})
		}
	case "t":
		m.inShell.Store(true)
		return m, tea.ExecProcess(m.shell(*v.State), func(err error) tea.Msg { return shellDoneMsg{err} })
	case "d":
		if stage == live.StageOpen || stage == live.StageAck {
			m.session.Send(live.Action{Action: "hint"})
		}
	case "c":
		if stage == live.StageAck || stage == live.StageMitigated {
			return m, m.open(formUpdate)
		}
	case "r":
		if stage == live.StageClosed {
			m.replayFrom, m.replayStart = max(0, v.State.Incident.OpenedAt-8000), time.Now()
		}
	case "s":
		if stage == live.StageClosed {
			name, err := saveReport(v)
			if err != nil {
				m.session.SetNotice(err.Error())
			} else {
				m.saved = name
			}
		}
	}
	return m, nil
}

// saveReport grava na pasta atual e nunca escreve por cima de outro arquivo
func saveReport(v live.View) (string, error) {
	for i := v.State.Incident.Number; ; i++ {
		name := fmt.Sprintf("post-mortem-%d.md", i)
		file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		defer file.Close()
		_, err = file.WriteString(live.Report(v.State.Incident, v.Marks))
		return name, err
	}
}

func (m onCall) moment(v live.View) int64 {
	if m.replayFrom < 0 {
		return v.Now
	}
	return m.replayFrom + time.Since(m.replayStart).Milliseconds()*replaySpeed
}

func upTo[T any](items []T, at int64, when func(T) int64) []T {
	n, _ := slices.BinarySearchFunc(items, at+1, func(item T, target int64) int { return int(when(item) - target) })
	return items[:n]
}

// ---------- desenho ----------

func (m onCall) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.WindowTitle = tr("Girus: plantão")
	if m.width == 0 {
		return v
	}
	view := m.session.View()
	if view.State == nil || view.State.Status != "ready" {
		v.Content = fit(m.waiting(view), m.width, m.height)
		return v
	}
	if stageOf(view) == live.StageOpen {
		v.WindowTitle = tr("ALERTA: loja fora do ar")
	}

	at := m.moment(view)
	frames := upTo(view.Frames, at, func(f live.Frame) int64 { return f.T })
	probes := upTo(view.Probes, at, func(p live.Probe) int64 { return p.T })
	marks := upTo(view.Marks, at, func(k live.Mark) int64 { return k.T })
	var frame live.Frame
	if len(frames) > 0 {
		frame = frames[len(frames)-1]
	}

	top := m.header(view, probes, at)
	bottom := m.footer(view)
	space := m.height - lipgloss.Height(top) - lipgloss.Height(bottom) - 1
	var middle string
	if m.width >= 116 {
		side := min(56, m.width*2/5)
		left := m.cluster(frame, probes, m.width-side-4, space)
		right := m.panel(view, marks, side, space)
		border := lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, false, true).BorderForeground(line).PaddingLeft(2).Height(space)
		middle = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(m.width-side-3).Render(left), border.Render(right))
	} else {
		left := m.cluster(frame, probes, m.width-2, max(8, space-14))
		middle = left + "\n" + m.panel(view, marks, m.width-2, space-lipgloss.Height(left))
	}
	middle = fit(middle, m.width, space)
	if missing := space - lipgloss.Height(middle); missing > 0 {
		middle += strings.Repeat("\n", missing)
	}
	v.Content = fit(top+"\n"+middle+"\n"+bottom, m.width, m.height)
	return v
}

func (m onCall) waiting(v live.View) string {
	text := t("Conectando ao laboratório", "Conectando al laboratorio")
	style := warn
	if v.State != nil && v.State.Message != "" {
		text = v.State.Message
		if v.State.Status == "error" {
			style = bad
		}
	}
	if v.Notice != "" {
		text, style = v.Notice, bad
	}
	body := logo(m.ticks) + "\n\n" + led(style, m.ticks%12 < 6) + " " + wrap(muted, min(m.width-6, 60), text) + "\n\n" + keys("q", t("sair", "salir"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body)
}

func (m onCall) header(v live.View, probes []live.Probe, at int64) string {
	status := led(warn, true) + " " + warn.Render(t("Medindo", "Midiendo"))
	if n := len(probes); n > 0 {
		if probes[n-1].OK {
			status = led(good, true) + " " + good.Render(t("Loja no ar", "Tienda en línea"))
		} else {
			status = led(bad, m.ticks%8 < 5) + " " + bad.Render(t("Loja fora do ar", "Tienda caída"))
		}
	}
	mode := led(good, m.ticks%14 < 8) + muted.Render(t(" ao vivo ", " en vivo "))
	if m.replayFrom >= 0 {
		mode = accent.Render(fmt.Sprintf("▶ %s %dx ", t("gravação", "grabación"), replaySpeed))
	} else if !v.Connected {
		mode = warn.Render(t("reconectando ", "reconectando "))
	}
	left := accent.Render("GIRUS") + "  " + title.Render(t("Plantão", "Guardia")) + "   " + status
	right := mode + title.Render(live.Clock(at))
	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + right + "\n" + lipgloss.NewStyle().Foreground(line).Render(strings.Repeat("─", m.width))
}

func (m onCall) cluster(f live.Frame, probes []live.Probe, width, height int) string {
	up := len(probes) == 0 || probes[len(probes)-1].OK
	dns := good.Render("DNS")
	if f.DNS == 0 {
		dns = bad.Render("DNS")
	}
	service := accent
	if !up {
		service = bad
	}
	track := func(length, phase int, alive bool) string {
		var b strings.Builder
		for i := range length {
			switch {
			case alive && (i-m.ticks/2+phase+1200)%6 == 0:
				b.WriteString(warn.Render("●"))
			case alive:
				b.WriteString(lipgloss.NewStyle().Foreground(line).Render("─"))
			default:
				b.WriteString(bad.Render("╌"))
			}
		}
		return b.String()
	}
	length := max(6, (width-50)/2)
	flow := title.Render(t("Clientes", "Clientes")) + " " + track(length, 0, true) + accent.Render("▶ ") + service.Render("Service giropops") + " " +
		track(length, length%6, up) + accent.Render("▶ ") + title.Render(fmt.Sprintf("%d/%d pods", f.Ready, f.Desired)) + "   " + dns

	var b strings.Builder
	b.WriteString("\n" + flow + "\n\n" + m.monitor(probes, width) + "\n\n")
	used := lipgloss.Height(b.String())

	perRow := max(1, width/20)
	cards := used+((len(f.Pods)+perRow-1)/perRow)*5+len(f.Nodes) <= height
	if !cards && used+len(f.Pods)+len(f.Nodes) > height {
		b.WriteString(m.squares(f.Pods))
		return b.String()
	}
	for _, node := range f.Nodes {
		b.WriteString(led(good, node.Ready) + " " + muted.Render("node "+node.Name) + "\n")
		var rendered []string
		for _, pod := range f.Pods {
			if pod.Node == node.Name {
				rendered = append(rendered, m.pod(pod, cards))
			}
		}
		if !cards {
			b.WriteString(strings.Join(rendered, "\n") + "\n")
			continue
		}
		for start := 0; start < len(rendered); start += perRow {
			b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, rendered[start:min(start+perRow, len(rendered))]...) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func podColor(p live.Pod) color.Color {
	switch {
	case p.Ready && p.App == "giropops":
		return green
	case p.Ready:
		return cyan
	case slices.Contains([]string{"Running", "Pending", "ContainerCreating", "Terminating", "Completed"}, p.Status):
		return yellow
	}
	return red
}

// squares resume os pods em uma linha, para terminais pequenos
func (m onCall) squares(pods []live.Pod) string {
	var b strings.Builder
	counts := map[string]int{}
	var order []string
	for _, p := range pods {
		b.WriteString(lipgloss.NewStyle().Foreground(podColor(p)).Render("■ "))
		if counts[p.Status] == 0 {
			order = append(order, p.Status)
		}
		counts[p.Status]++
	}
	for _, status := range order {
		b.WriteString(muted.Render(fmt.Sprintf(" %d %s", counts[status], status)))
	}
	return b.String()
}

func (m onCall) pod(p live.Pod, card bool) string {
	color := podColor(p)
	style := lipgloss.NewStyle().Foreground(color)
	ready := "0/1"
	if p.Ready {
		ready = "1/1"
	}
	if !card {
		return style.Render("  ■ ") + title.Render(p.Name) + "  " + style.Render(ready+" "+p.Status) + muted.Render(fmt.Sprintf("  ↻ %d", p.Restarts))
	}
	short := p.Name[strings.LastIndex(p.Name, "-")+1:]
	fade := (color == yellow || color == red) && m.ticks%10 < 4
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(color).Width(19).MarginRight(1).Faint(fade).Render(
		style.Render("■ ") + title.Render(p.App) + "\n" + muted.Render(short+fmt.Sprintf("  ↻ %d", p.Restarts)) + "\n" + style.MaxWidth(17).Render(ready+" "+p.Status))
}

func (m onCall) monitor(probes []live.Probe, width int) string {
	if len(probes) == 0 {
		return muted.Render(t("Monitor externo: aguardando a primeira medição", "Monitor externo: esperando la primera medición"))
	}
	ok := 0
	for _, p := range probes {
		if p.OK {
			ok++
		}
	}
	recent := probes[max(0, len(probes)-min(60, width-36)):]
	var bars strings.Builder
	for _, p := range recent {
		if p.OK {
			bars.WriteString(good.Render("▂"))
		} else {
			bars.WriteString(bad.Render("█"))
		}
	}
	last := probes[len(probes)-1]
	response := bad.Render(last.Err)
	if last.OK {
		response = muted.Render(fmt.Sprintf("%d ms", last.MS))
	}
	return bars.String() + "  " + title.Render(fmt.Sprintf("%d%%", ok*100/len(probes))) + muted.Render(t(" no ar  ", " en línea  ")) + response
}

func (m onCall) panel(v live.View, marks []live.Mark, width, height int) string {
	inc := v.State.Incident
	var b strings.Builder
	add := func(style lipgloss.Style, text string) { b.WriteString(wrap(style, width, text) + "\n") }

	if m.form != formNone {
		heading, labels := t("Comunicado para quem está esperando", "Comunicado para quienes esperan"), []string{t("Mensagem", "Mensaje")}
		if m.form == formPostmortem {
			heading = t("Post mortem sem culpados", "Post mortem sin culpables")
			labels = []string{t("Impacto", "Impacto"), t("Causa", "Causa"), t("Prevenção", "Prevención")}
		}
		b.WriteString("\n" + title.Render(heading) + "\n\n")
		for i, in := range m.inputs {
			in.SetWidth(max(10, width-4))
			mark := "  "
			if i == m.field {
				mark = accent.Render("▌ ")
			}
			b.WriteString(mark + title.Render(labels[i]) + "\n" + mark + in.View() + "\n\n")
		}
		if v.Notice != "" {
			add(bad, v.Notice)
		}
		return b.String()
	}

	b.WriteString("\n")
	if inc == nil || inc.Stage == "" {
		if v.State.OnCall {
			b.WriteString(led(good, m.ticks%14 < 8) + " " + title.Render(t("Você está de plantão", "Usted está de guardia")) + "\n\n")
			add(muted, t("Tudo calmo, por enquanto. Algo vai quebrar de verdade, sem aviso.", "Todo tranquilo, por ahora. Algo se va a romper de verdad, sin aviso."))
		} else {
			b.WriteString(title.Render(t("Pronto para o plantão?", "¿Listo para la guardia?")) + "\n\n")
			add(muted, t("A loja é sua. Quando o pager tocar, assuma, investigue no terminal, conserte e escreva o post mortem.",
				"La tienda es suya. Cuando suene el pager, asuma, investigue en la terminal, corrija y escriba el post mortem."))
			b.WriteString("\n" + button.Render(t("ENTER para entrar de plantão", "ENTER para entrar de guardia")) + "\n")
		}
		if v.Notice != "" {
			b.WriteString("\n")
			add(bad, v.Notice)
		}
		return b.String()
	}

	b.WriteString(stages(inc.Stage, width) + "\n\n")
	switch inc.Stage {
	case live.StageOpen:
		style := danger
		if m.ticks%12 < 5 {
			style = style.Background(red)
		}
		b.WriteString(style.Render(t("ENTER para assumir o incidente", "ENTER para asumir el incidente")) + "\n\n")
	case live.StageResolved:
		b.WriteString(button.Render(t("ENTER para escrever o post mortem", "ENTER para escribir el post mortem")) + "\n\n")
	}
	style := bad
	if inc.Stage == live.StageResolved || inc.Stage == live.StageClosed {
		style = good
	}
	add(style.Bold(true), inc.Alert)
	add(muted, inc.Detail)
	since := func(at int64) string {
		if at == 0 {
			at = v.Now
		}
		return title.Render(live.Clock(at - inc.OpenedAt))
	}
	labels := []string{t("assumir ", "asumir "), t("  mitigar ", "  mitigar "), t("  erros ", "  errores ")}
	values := []string{since(inc.AckAt), since(inc.MitigatedAt), title.Render(fmt.Sprint(inc.Failed))}
	line := ""
	for i, label := range labels {
		line += muted.Render(label) + values[i]
	}
	if lipgloss.Width(line) > width {
		// Em um idioma de palavras mais compridas, os números quebram de linha em vez
		// de serem cortados
		numbers := make([]string, len(labels))
		for i, label := range labels {
			numbers[i] = muted.Render(strings.TrimLeft(label, " ")) + values[i]
		}
		line = flow(width, numbers...)
	}
	b.WriteString("\n" + line + "\n\n")

	switch inc.Stage {
	case live.StageAck:
		add(muted, t("Os clientes estão sem a loja. Aperte t para investigar no terminal.", "Los clientes están sin la tienda. Presione t para investigar en la terminal."))
		b.WriteString("\n")
	case live.StageMitigated:
		add(good, t("Voltou a responder. Só é resolvido depois de 15 segundos seguidos sem erro.", "Volvió a responder. Solo se da por resuelto tras 15 segundos seguidos sin errores."))
		b.WriteString("\n")
	case live.StageResolved:
		add(good, t("Estável. A causa real aparece quando você entregar o post mortem.", "Estable. La causa real aparece cuando entregue el post mortem."))
		b.WriteString("\n")
	case live.StageClosed:
		add(title, t("O que realmente quebrou", "Lo que realmente se rompió"))
		add(muted, inc.Cause)
		b.WriteString("\n")
		add(title, t("Para levar", "Para recordar"))
		add(muted, inc.Lesson)
		b.WriteString("\n")
		if m.saved != "" {
			add(good, t("Post mortem salvo em ", "Post mortem guardado en ")+m.saved)
			b.WriteString("\n")
		}
	}
	if inc.Stage == live.StageOpen || inc.Stage == live.StageAck {
		for i, tip := range inc.Tips {
			add(warn, fmt.Sprintf("%d. %s", i+1, tip))
		}
		if len(inc.Tips) > 0 {
			b.WriteString("\n")
		}
	}
	if v.Notice != "" {
		add(bad, v.Notice)
	}

	rows := live.IncidentMarks(marks, inc)
	left := height - lipgloss.Height(b.String())
	if left >= 2 && len(rows) > 0 {
		b.WriteString(title.Render(t("Linha do tempo", "Línea de tiempo")) + "\n")
		for i := len(rows) - 1; i >= 0 && left > 1; i-- {
			style := muted
			switch rows[i].Kind {
			case "command":
				style = lipgloss.NewStyle().Foreground(ink)
			case "alert":
				style = bad
			case "recovery", "resolved":
				style = good
			}
			text := strings.Join(strings.Fields(rows[i].Text), " ")
			b.WriteString(muted.Render(live.Clock(rows[i].T-inc.OpenedAt)) + " " + style.MaxWidth(max(10, width-6)).Render(text) + "\n")
			left--
		}
	}
	return b.String()
}

func stages(current string, width int) string {
	names := []struct{ id, name string }{
		{live.StageOpen, t("aberto", "abierto")}, {live.StageAck, t("assumido", "asumido")}, {live.StageMitigated, t("mitigado", "mitigado")},
		{live.StageResolved, t("resolvido", "resuelto")}, {live.StageClosed, tr("post mortem")},
	}
	position := slices.IndexFunc(names, func(s struct{ id, name string }) bool { return s.id == current })
	var parts []string
	for i, s := range names {
		switch {
		case i < position:
			parts = append(parts, accent.Bold(false).Render(s.name))
		case i == position:
			parts = append(parts, lipgloss.NewStyle().Foreground(yellow).Bold(true).Render(s.name))
		default:
			parts = append(parts, lipgloss.NewStyle().Foreground(line).Render(s.name))
		}
	}
	// Os nomes mudam de tamanho com o idioma: o separador encolhe quando a linha
	// não cabe, e a linha quebra se ainda assim não couber
	if joined := strings.Join(parts, lipgloss.NewStyle().Foreground(line).Render(" › ")); lipgloss.Width(joined) <= width {
		return joined
	}
	if joined := strings.Join(parts, " "); lipgloss.Width(joined) <= width {
		return joined
	}
	return flow(max(width, 10), parts...)
}

func (m onCall) footer(v live.View) string {
	if m.leaving {
		question := t("A loja ainda está fora do ar. Sair mesmo assim? ", "La tienda sigue caída. ¿Salir de todos modos? ")
		hints := keys("s", t("sair", "salir"), t("outra tecla", "otra tecla"), t("ficar", "quedarse"))
		if lipgloss.Width(question)+lipgloss.Width(hints) > m.width {
			return wrap(bad, m.width, strings.TrimSpace(question)) + "\n" + flow(m.width, keyHints("s", t("sair", "salir"), t("outra tecla", "otra tecla"), t("ficar", "quedarse"))...)
		}
		return bad.Render(question) + hints
	}
	if m.form != formNone {
		return flow(m.width, keyHints("tab", t("próximo campo", "siguiente campo"), "enter", t("avançar e enviar", "avanzar y enviar"), "esc", t("voltar", "volver"))...)
	}
	pairs := []string{"t", t("terminal", "terminal")}
	switch stageOf(v) {
	case live.StageOpen:
		pairs = append(pairs, "d", t("dica", "pista"))
	case live.StageAck:
		pairs = append(pairs, "d", t("dica", "pista"), "c", t("comunicado", "comunicado"))
	case live.StageMitigated:
		pairs = append(pairs, "c", t("comunicado", "comunicado"))
	case live.StageClosed:
		pairs = append(pairs, "r", t("rever", "volver a ver"), "s", t("salvar post mortem", "guardar post mortem"), "enter", t("outro plantão", "otra guardia"))
	}
	return flow(m.width, keyHints(append(pairs, "q", t("sair", "salir"))...)...)
}
