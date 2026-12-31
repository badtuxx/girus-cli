package common

// O texto do Girus é escrito em português, e o português é a chave de cada mensagem.
// O espanhol das mensagens antigas vem junto na chamada de T. O inglês, o francês e o
// chinês, e o espanhol das mensagens novas, ficam em um catálogo por idioma
// (catalog_<idioma>.go). O teste catalog_test.go lê o código e reprova mensagem sem
// tradução, tradução com verbos de formatação diferentes e chave que ninguém usa.

var catalogs = map[string]map[string]string{
	"en": catalogEN,
	"es": catalogES,
	"fr": catalogFR,
	"zh": catalogZH,
}

// T retorna a mensagem no idioma atual. pt é o original e a chave do catálogo; es é
// a tradução em espanhol.
func T(pt, es string) string {
	switch language {
	case "pt":
		return pt
	case "es":
		return es
	}
	return translate(language, pt)
}

// Tr retorna a mensagem no idioma atual. É a função para texto novo: só o português
// vai no código, e os outros quatro idiomas ficam no catálogo.
func Tr(pt string) string {
	if language == "pt" {
		return pt
	}
	return translate(language, pt)
}

// translate procura a mensagem no catálogo do idioma. Sem tradução, vale o inglês e,
// sem ele, o português.
func translate(lang, pt string) string {
	if text, ok := catalogs[lang][pt]; ok {
		return text
	}
	if text, ok := catalogEN[pt]; ok {
		return text
	}
	return pt
}

// Yes diz se uma resposta digitada no terminal é um sim, em qualquer idioma do Girus
func Yes(answer string) bool {
	switch answer {
	case "s", "sim", "si", "sí", "y", "yes", "o", "oui", "是", "是的":
		return true
	}
	return false
}
