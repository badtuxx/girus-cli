package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Track é o progresso do aluno em uma tecnologia
type Track struct {
	Name        string
	Done, Total int
}

// Account é o que o painel mostra de quem fez login
type Account struct {
	Nick, Tier string
	XP         int64
	NextTier   string
	NextTierXP int64
	Tracks     []Track
	// NextLab é a sugestão do que fazer agora; vazio se tudo foi concluído
	NextLab, NextLabTitle string
}

// Line resume a conta em uma linha
func (a Account) Line() string {
	line := a.Nick
	if a.Tier != "" {
		line += ", " + a.Tier
	}
	if a.XP > 0 {
		line += fmt.Sprintf(", %d XP", a.XP)
	}
	return line
}

func bar(done, total, width int, color lipgloss.Style) string {
	if total < 1 {
		total = 1
	}
	filled := min(width, done*width/total)
	if done > 0 && filled == 0 {
		filled = 1
	}
	return color.Render(strings.Repeat("█", filled)) + lipgloss.NewStyle().Foreground(line).Render(strings.Repeat("░", width-filled))
}

type welcome struct {
	account       Account
	width, height int
	ticks         int
	open          bool
}

// Welcome recebe o aluno depois do login. Devolve true se ele quis abrir o lab sugerido.
func Welcome(ctx context.Context, account Account) (bool, error) {
	final, err := tea.NewProgram(welcome{account: account}, tea.WithContext(ctx)).Run()
	if err != nil {
		return false, err
	}
	return final.(welcome).open, nil
}

func (m welcome) Init() tea.Cmd { return tick() }

func (m welcome) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.ticks++
		return m, tick()
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter", "space":
			m.open = m.account.NextLab != ""
			return m, tea.Quit
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m welcome) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.WindowTitle = "Girus"
	if m.width == 0 {
		return v
	}
	a := m.account
	// Os números sobem no primeiro segundo e meio, como um placar ligando
	grow := min(1.0, float64(m.ticks)/18)
	wide := min(m.width-4, 64)

	var b strings.Builder
	if m.width >= 44 && m.height >= 24 {
		b.WriteString(logo(m.ticks) + "\n\n")
	}
	b.WriteString(muted.Render(t("Conta ligada", "Cuenta conectada")) + "\n")
	b.WriteString(title.Render(a.Nick) + "\n")
	if a.Tier != "" {
		b.WriteString(led(warn, true) + " " + warn.Render(a.Tier) + "\n")
	}
	if a.XP > 0 {
		xp := int64(float64(a.XP) * grow)
		b.WriteString(accent.Render(fmt.Sprintf("%d XP", xp)))
		if a.NextTier != "" && a.NextTierXP > a.XP {
			b.WriteString(muted.Render(fmt.Sprintf(t("  faltam %d para %s", "  faltan %d para %s"), a.NextTierXP-a.XP, a.NextTier)))
			b.WriteString("\n" + bar(int(float64(a.XP)*grow), int(a.NextTierXP), wide, accent))
		}
		b.WriteString("\n")
	}

	if len(a.Tracks) > 0 {
		b.WriteString("\n" + muted.Render(t("Suas trilhas neste Girus", "Sus rutas en este Girus")) + "\n")
		name := 0
		for _, track := range a.Tracks {
			name = max(name, lipgloss.Width(track.Name))
		}
		for _, track := range a.Tracks {
			done := int(float64(track.Done)*grow + 0.5)
			color := accent
			if track.Done == track.Total {
				color = good
			}
			// O nome é completado pela largura de exibição: em chinês, cada ideograma
			// ocupa duas colunas
			fmt.Fprintf(&b, "%s  %s  %s\n", pad(track.Name, name), bar(done, track.Total, max(8, wide-name-10), color),
				muted.Render(fmt.Sprintf("%d/%d", done, track.Total)))
		}
	}

	b.WriteString("\n")
	if a.NextLab != "" {
		b.WriteString(muted.Render(t("Próximo lab para você", "Próximo laboratorio para usted")) + "\n" + button.Render(a.NextLabTitle) + "\n\n")
		b.WriteString(keys("enter", t("abrir o lab", "abrir el laboratorio"), "q", t("ficar no terminal", "quedarse en la terminal")))
	} else {
		b.WriteString(good.Render(t("Você concluiu todos os labs instalados.", "Concluyó todos los laboratorios instalados.")) + "\n\n" + keys("q", t("sair", "salir")))
	}

	body := lipgloss.NewStyle().Width(wide).Render(b.String())
	v.Content = fit(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body), m.width, m.height)
	return v
}
