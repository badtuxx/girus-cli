package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/badtuxx/girus-cli/internal/doctor"
)

// Choice é o que a pessoa escolheu no painel inicial
type Choice string

const (
	ChoiceNone    Choice = ""
	ChoiceOnCall  Choice = "plantao"
	ChoiceBrowser Choice = "browser"
	ChoiceCreate  Choice = "create"
	ChoiceDoctor  Choice = "doctor"
	ChoiceHelp    Choice = "help"
	ChoiceNext    Choice = "next" // abrir o lab sugerido para o aluno
)

type (
	tickMsg   time.Time
	checksMsg []doctor.Check
)

func tick() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(now time.Time) tea.Msg { return tickMsg(now) })
}

type item struct {
	choice Choice
	name   string
	help   string
}

type home struct {
	version       string
	account       *Account // conta da MESA ligada, ou nil
	width, height int
	ticks         int
	cursor        int
	checks        []doctor.Check
	checked       bool
	choice        Choice
	check         func() []doctor.Check
}

// Home abre o painel inicial e devolve a escolha
func Home(ctx context.Context, version string, account *Account) (Choice, error) {
	m := home{version: version, account: account, check: func() []doctor.Check { return doctor.Run(ctx) }}
	final, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	if err != nil {
		return ChoiceNone, err
	}
	return final.(home).choice, nil
}

func (m home) items() []item {
	if m.checked && !m.clusterReady() {
		return []item{
			{ChoiceCreate, t("Criar o ambiente", "Crear el entorno"), t("Sobe o cluster do Girus na sua máquina", "Levanta el clúster de Girus en su máquina")},
			{ChoiceDoctor, t("Diagnóstico", "Diagnóstico"), t("Mostra o que falta e como resolver", "Muestra qué falta y cómo resolverlo")},
			{ChoiceHelp, t("Todos os comandos", "Todos los comandos"), t("Lista o que o girus faz", "Lista lo que hace girus")},
		}
	}
	var next []item
	if m.account != nil && m.account.NextLab != "" {
		next = []item{{ChoiceNext, t("Continuar: ", "Continuar: ") + m.account.NextLabTitle, t("O próximo lab da sua trilha", "El próximo laboratorio de su ruta")}}
	}
	return append(next, []item{
		{ChoiceOnCall, t("Entrar de plantão", "Entrar de guardia"), t("Um incidente real no seu cluster, do alerta ao post mortem", "Un incidente real en su clúster, de la alerta al post mortem")},
		{ChoiceBrowser, t("Abrir os laboratórios", "Abrir los laboratorios"), t("Mapa vivo, guia e terminal no navegador", "Mapa en vivo, guía y terminal en el navegador")},
		{ChoiceDoctor, t("Diagnóstico", "Diagnóstico"), t("Confere tudo o que o Girus precisa", "Verifica todo lo que Girus necesita")},
		{ChoiceHelp, t("Todos os comandos", "Todos los comandos"), t("Lista o que o girus faz", "Lista lo que hace girus")},
	}...)
}

// clusterReady é verdadeiro se tudo até o cluster passou, mesmo sem port-forward
func (m home) clusterReady() bool {
	return len(m.checks) > 4 || (len(m.checks) == 4 && m.checks[3].OK)
}

func (m home) runChecks() tea.Cmd {
	return func() tea.Msg { return checksMsg(m.check()) }
}

func (m home) Init() tea.Cmd { return tea.Batch(tick(), m.runChecks()) }

func (m home) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.ticks++
		return m, tick()
	case checksMsg:
		m.checks, m.checked = msg, true
		m.cursor = min(m.cursor, len(m.items())-1)
		return m, tea.Tick(5*time.Second, func(time.Time) tea.Msg { return checksMsg(m.check()) })
	case tea.KeyPressMsg:
		count := len(m.items())
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			m.cursor = (m.cursor + count - 1) % count
		case "down", "j", "tab":
			m.cursor = (m.cursor + 1) % count
		case "enter", "space":
			m.choice = m.items()[m.cursor].choice
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m home) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.WindowTitle = "Girus"
	if m.width == 0 {
		return v
	}

	header := logo(m.ticks)
	if m.width < 44 || m.height < 22 {
		header = accent.Render("GIRUS")
	}
	var b strings.Builder
	b.WriteString(header + "\n" + muted.Render("LINUXtips  "+m.version) + "\n")
	if m.account != nil {
		b.WriteString(led(good, true) + " " + title.Render(m.account.Line()) + "\n")
	}
	b.WriteString("\n")

	if !m.checked {
		b.WriteString(led(warn, m.ticks%12 < 6) + " " + muted.Render(t("Conferindo o ambiente", "Verificando el entorno")) + "\n\n")
	} else {
		var row []string
		for _, check := range m.checks {
			style := good
			if !check.OK {
				style = bad
			} else if check.Note != "" {
				style = warn
			}
			row = append(row, led(style, true)+" "+muted.Render(check.Name))
		}
		b.WriteString(lipgloss.NewStyle().Width(min(m.width-4, 76)).Render(strings.Join(row, "   ")) + "\n")
		if last := m.checks[len(m.checks)-1]; !last.OK {
			b.WriteString(warn.Render(last.Fix) + "\n")
		}
		b.WriteString("\n")
	}

	for i, it := range m.items() {
		if i == m.cursor {
			b.WriteString(button.Render(it.name) + "\n" + muted.Render("  "+it.help) + "\n")
		} else {
			b.WriteString(title.Render("  "+it.name) + "\n")
		}
	}
	b.WriteString("\n" + keys("↑↓", t("escolher", "elegir"), "enter", t("abrir", "abrir"), "q", t("sair", "salir")))

	body := lipgloss.NewStyle().Width(min(m.width-4, 78)).Render(b.String())
	v.Content = fit(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body), m.width, m.height)
	return v
}
