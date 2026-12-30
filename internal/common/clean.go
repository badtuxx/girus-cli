package common

import (
	"regexp"
	"strings"
	"unicode"
)

// Clean tira caracteres de controle e de direção de um texto que veio de fora e vai
// para o terminal, e limita o tamanho. Sem isso, um título de laboratório ou uma
// resposta de servidor poderia mover o cursor, trocar o título da janela ou escrever
// na área de transferência.
func Clean(text string, limit int) string {
	var out strings.Builder
	for _, r := range text {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			continue
		}
		out.WriteRune(r)
		if out.Len() >= limit {
			break
		}
	}
	return strings.TrimSpace(out.String())
}

// Escapes de controle dentro de JSON: \u0000 a \u001f (menos \t, \n e \r, que o JSON
// escreve como \t, \n e \r), \u007f e os controles C1
var jsonControl = regexp.MustCompile(`\\u00(?:[01][0-9a-fA-F]|7[fF]|[89][0-9a-fA-F])`)

// CleanJSON tira de um JSON os caracteres de controle escapados, antes de ele ser
// lido. Serve para dados que vão direto para a tela, como o estado de um laboratório.
func CleanJSON(raw []byte) []byte {
	return jsonControl.ReplaceAll(raw, nil)
}
