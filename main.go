package main

import (
	"fmt"
	"os"

	"github.com/badtuxx/girus-cli/cmd"
	"github.com/badtuxx/girus-cli/internal/common"
)

func main() {
	// O idioma já foi decidido na carga do pacote common: --lang, GIRUS_LANG, o
	// arquivo de configuração e, por fim, o português
	err := cmd.Execute()
	if err != nil && !cmd.Explained(err) {
		fmt.Fprintf(os.Stderr, common.Tr("Erro ao executar o comando: %s\n"), err)
	}
	cmd.LanguageHint()
	if err != nil {
		os.Exit(1)
	}
}
