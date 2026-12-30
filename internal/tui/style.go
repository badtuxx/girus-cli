// Package tui desenha as telas vivas do Girus no terminal.
package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/badtuxx/girus-cli/internal/common"
)

var (
	orange = lipgloss.Color("#FF9B00")
	yellow = lipgloss.Color("#FFD900")
	ink    = lipgloss.Color("#FFFEFA")
	soft   = lipgloss.Color("#B5AABB")
	line   = lipgloss.Color("#5A4B63")
	green  = lipgloss.Color("#34D399")
	red    = lipgloss.Color("#FF5A4F")
	cyan   = lipgloss.Color("#78E3FF")
	dark   = lipgloss.Color("#200E05")

	title  = lipgloss.NewStyle().Foreground(ink).Bold(true)
	muted  = lipgloss.NewStyle().Foreground(soft)
	accent = lipgloss.NewStyle().Foreground(orange).Bold(true)
	good   = lipgloss.NewStyle().Foreground(green)
	bad    = lipgloss.NewStyle().Foreground(red).Bold(true)
	warn   = lipgloss.NewStyle().Foreground(yellow)
	button = lipgloss.NewStyle().Foreground(dark).Background(orange).Bold(true).Padding(0, 2)
	danger = lipgloss.NewStyle().Foreground(ink).Background(lipgloss.Color("#C4241F")).Bold(true).Padding(0, 2)
)

var logoLines = []string{
	" ██████╗ ██╗██████╗ ██╗   ██╗███████╗",
	"██╔════╝ ██║██╔══██╗██║   ██║██╔════╝",
	"██║  ███╗██║██████╔╝██║   ██║███████╗",
	"██║   ██║██║██╔══██╗██║   ██║╚════██║",
	"╚██████╔╝██║██║  ██║╚██████╔╝███████║",
	" ╚═════╝ ╚═╝╚═╝  ╚═╝ ╚═════╝ ╚══════╝",
}

// logo desenha o nome com o brilho laranja da LINUXtips passando por ele
func logo(tick int) string {
	width := len([]rune(logoLines[0]))
	colors := lipgloss.Blend1D(width, lipgloss.Color("#FF3C38"), orange, yellow)
	shine := tick%(width*3) - 4
	rows := make([]string, len(logoLines))
	for i, row := range logoLines {
		var b strings.Builder
		for x, r := range []rune(row) {
			if r == ' ' {
				b.WriteRune(r)
				continue
			}
			color := colors[x]
			if at := x + i; at >= shine && at < shine+4 {
				color = ink
			}
			b.WriteString(lipgloss.NewStyle().Foreground(color).Render(string(r)))
		}
		rows[i] = b.String()
	}
	return strings.Join(rows, "\n")
}

func led(style lipgloss.Style, on bool) string {
	if on {
		return style.Render("●")
	}
	return style.Faint(true).Render("○")
}

func keyHints(pairs ...string) []string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, accent.Render(pairs[i])+" "+muted.Render(pairs[i+1]))
	}
	return parts
}

func keys(pairs ...string) string {
	return strings.Join(keyHints(pairs...), "   ")
}

// flow junta os pedaços em uma linha e, quando ela não cabe na largura, em mais de
// uma, sem partir um pedaço no meio. Os textos de alguns idiomas são mais compridos, e
// uma linha cortada esconderia o atalho de sair.
func flow(width int, parts ...string) string {
	const gap = "   "
	var rows []string
	row := ""
	for _, part := range parts {
		switch {
		case row == "":
			row = part
		case lipgloss.Width(row)+len(gap)+lipgloss.Width(part) <= width:
			row += gap + part
		default:
			rows = append(rows, row)
			row = part
		}
	}
	if row != "" {
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

// fit impede que o texto passe da tela, o que quebraria o desenho
func fit(content string, width, height int) string {
	rows := strings.Split(content, "\n")
	if len(rows) > height {
		rows = rows[:height]
	}
	cut := lipgloss.NewStyle().MaxWidth(width)
	for i, row := range rows {
		if lipgloss.Width(row) > width {
			rows[i] = cut.Render(row)
		}
	}
	return strings.Join(rows, "\n")
}

// pad completa o texto com espaços até a largura pedida, em colunas da tela
func pad(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
}

func wrap(style lipgloss.Style, width int, text string) string {
	return style.Width(max(width, 10)).Render(text)
}

// t e tr são as funções de tradução, com nomes curtos para caber no desenho das telas
var t, tr = common.T, common.Tr
