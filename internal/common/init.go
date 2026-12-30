package common

import "os"

// languageChosen diz se o idioma veio de uma escolha do aluno (flag, variável ou
// arquivo de configuração), e não do padrão
var languageChosen bool

// O idioma é decidido aqui, antes de qualquer outro pacote montar os seus textos: os
// comandos do cobra traduzem a ajuda quando são criados.
func init() {
	lang, chosen := ResolveLanguage(os.Args[1:], os.Getenv, LoadConfig().Language)
	language, languageChosen = lang, chosen
	// Os comandos que o girus chama de si mesmo (update, delete, create) seguem no
	// idioma pedido na linha de comando
	if _, fromFlag := flagLanguage(os.Args[1:]); fromFlag {
		_ = os.Setenv("GIRUS_LANG", lang)
	}
}
