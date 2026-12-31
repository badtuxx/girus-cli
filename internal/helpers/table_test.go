package helpers

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const (
	cyan  = "\x1b[36m"
	reset = "\x1b[0m"
)

// Um ideograma ocupa duas colunas da tela, e um código de cor não ocupa nenhuma
func TestWidthCountsScreenColumns(t *testing.T) {
	for text, want := range map[string]int{
		"NOME":                4,
		"VERSÃO":              6,
		"名称":                  4,
		"重启次数":                8,
		cyan + "NOME" + reset: 4,
		cyan + "名称" + reset:   4,
		"":                    0,
	} {
		if got := Width(text); got != want {
			t.Errorf("Width(%q) = %d, esperava %d", text, got, want)
		}
	}
	if got := Pad("名称", 6) + "|"; got != "名称  |" {
		t.Errorf("Pad em chinês: %q", got)
	}
	if got := Pad(cyan+"NOME"+reset, 6) + "|"; got != cyan+"NOME"+reset+"  |" {
		t.Errorf("Pad com cor: %q", got)
	}
	if got := Pad("comprido demais", 4); got != "comprido demais" {
		t.Errorf("Pad não corta o texto: %q", got)
	}
}

// Sem cor e sem ideogramas, Columns escreve o mesmo que "%-35s %-10s"
func TestColumnsMatchesPrintfForPlainText(t *testing.T) {
	want := fmt.Sprintf("%-35s %-10s %-10s", "girus-backend-abc", "True", "Running")
	if got := Columns([]int{35, 10, 10}, "girus-backend-abc", "True", "Running"); got != want {
		t.Errorf("Columns:\n%q\nprintf:\n%q", got, want)
	}
}

// starts devolve a coluna da tela em que cada célula começa
func starts(t *testing.T, line string, cells []string) []int {
	t.Helper()
	var columns []int
	rest, offset := line, 0
	for _, cell := range cells {
		at := strings.Index(rest, cell)
		if at < 0 {
			t.Fatalf("a célula %q não está em %q", cell, line)
		}
		columns = append(columns, offset+Width(rest[:at]))
		offset += Width(rest[:at+len(cell)])
		rest = rest[at+len(cell):]
	}
	return columns
}

// O cabeçalho traduzido e colorido fica alinhado com as linhas de dados
func TestTablesAlignWithColorsAndIdeograms(t *testing.T) {
	rows := [][]string{
		{cyan + "名称" + reset, cyan + "版本" + reset, cyan + "仓库" + reset, cyan + "描述" + reset},
		{"linux-comandos-basicos", "1.0.0", "girus-labs", "Linux 基础命令"},
		{"实验", "2.10.3", "仓库", "x"},
	}
	var out bytes.Buffer
	Table(&out, 3, rows)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != len(rows) {
		t.Fatalf("esperava %d linhas:\n%s", len(rows), out.String())
	}
	var first []int
	for i, line := range lines {
		plain := strings.NewReplacer(cyan, "", reset, "").Replace(line)
		cells := make([]string, len(rows[i]))
		for j, cell := range rows[i] {
			cells[j] = strings.NewReplacer(cyan, "", reset, "").Replace(cell)
		}
		columns := starts(t, plain, cells)
		if i == 0 {
			first = columns
			continue
		}
		if fmt.Sprint(columns) != fmt.Sprint(first) {
			t.Errorf("a linha %d começa as colunas em %v, e o cabeçalho em %v:\n%s", i, columns, first, out.String())
		}
		if strings.HasSuffix(line, " ") {
			t.Errorf("a última célula não é completada com espaços: %q", line)
		}
	}

	// Com larguras mínimas, um cabeçalho mais comprido alarga a coluna inteira
	status := [][]string{{cyan + "NOM" + reset, cyan + "PRÊT" + reset, cyan + "REDÉMARRAGES" + reset, cyan + "ÂGE" + reset}, {"girus-backend-5d9c", "True", "0", "3m"}}
	widths := Fit([]int{35, 10, 10, 10}, status)
	if widths[0] != 35 || widths[2] != 12 {
		t.Fatalf("larguras: %v", widths)
	}
	header := strings.NewReplacer(cyan, "", reset, "").Replace(Columns(widths, status[0]...))
	data := Columns(widths, status[1]...)
	if fmt.Sprint(starts(t, header, []string{"NOM", "PRÊT", "REDÉMARRAGES", "ÂGE"})) != fmt.Sprint(starts(t, data, []string{"girus-backend-5d9c", "True", "0", "3m"})) {
		t.Errorf("cabeçalho e dados desalinhados:\n%s\n%s", header, data)
	}
}
