package helpers

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
)

// As tabelas do terminal são alinhadas pela largura de exibição, e não pelo número
// de bytes ou de letras: um ideograma chinês ocupa duas colunas da tela, e os códigos
// de cor não ocupam nenhuma. Alinhar com %-10s ou com text/tabwriter desalinha os
// dois casos.

// Width devolve quantas colunas da tela o texto ocupa
func Width(text string) int { return lipgloss.Width(text) }

// Pad completa o texto com espaços até a largura pedida, medida em colunas da tela
func Pad(text string, width int) string {
	if missing := width - Width(text); missing > 0 {
		return text + strings.Repeat(" ", missing)
	}
	return text
}

// Columns monta uma linha com cada célula na largura da sua coluna, separadas por
// um espaço. É o que "%-35s %-10s" faz, medido em colunas da tela.
func Columns(widths []int, cells ...string) string {
	padded := make([]string, len(cells))
	for i, cell := range cells {
		if i < len(widths) {
			cell = Pad(cell, widths[i])
		}
		padded[i] = cell
	}
	return strings.Join(padded, " ")
}

// Fit devolve as larguras das colunas, alargadas quando alguma célula não cabe na
// largura mínima: um cabeçalho traduzido pode ser mais comprido que o original.
func Fit(minimum []int, rows [][]string) []int {
	widths := append([]int(nil), minimum...)
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) {
				widths[i] = max(widths[i], Width(cell))
			}
		}
	}
	return widths
}

// Table escreve as linhas em colunas, cada uma com a largura da sua maior célula
// mais gap espaços. A última célula de cada linha não é completada.
func Table(w io.Writer, gap int, rows [][]string) {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], Width(cell))
		}
	}
	for _, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			if i < len(row)-1 {
				cell = Pad(cell, widths[i]+gap)
			}
			line.WriteString(cell)
		}
		fmt.Fprintln(w, line.String())
	}
}
