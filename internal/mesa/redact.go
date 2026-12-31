package mesa

import (
	"regexp"
	"strings"
)

// Redact mascara o que parece segredo ou dado pessoal em um comando digitado em um
// laboratório. É uma rede de proteção, não uma garantia: uma senha digitada solta,
// sem nada em volta que a identifique, passa, e nomes de host e IPs internos também.
// Por isso os comandos só saem da máquina com autorização própria do aluno.
//
// As regras rodam na ordem em que aparecem. O mesmo arquivo de casos
// (testdata/redact_vectors.json) confere esta função, a cópia do backend do Girus e
// a versão da MESA: mudar uma regra é mudar as três.
//
// As regras são reaplicadas até o texto parar de mudar: o que uma regra mascara pode
// revelar um caso para outra. Assim, mascarar o que já foi mascarado não muda nada,
// e o servidor, que mascara de novo, guarda o mesmo texto que o cliente enviou.
func Redact(command string) string {
	for pass := 0; pass < redactPasses; pass++ {
		next := redactOnce(command)
		if next == command {
			break
		}
		command = next
	}
	return command
}

// redactOnce aplica todas as regras uma vez, na ordem
func redactOnce(command string) string {
	for _, rule := range redactRules {
		command = rule(command)
	}
	return command
}

// redactPasses é o teto de reaplicações. Na prática o texto estabiliza na segunda.
const redactPasses = 6

const redactMask = "***"

// quoted casa um valor entre aspas, com o que vier colado depois, inclusive outras
// aspas: "a b"$X e 'pa'"'"'ss' são, cada um, um valor só. É assim que o shell lê.
const quoted = `(?:(?:"[^"]*"|'[^']*')[^\s'"|&;,})]*)+`

// subst casa uma substituição de comando inteira, como $(cat arquivo)
const subst = `\$\([^)]*\)`

// indirect diz se o valor é uma referência ($VAR, ${VAR}, $(comando)) e não o segredo
func indirect(value string) bool { return strings.HasPrefix(value, "$") }

// secretName é o miolo de um nome que indica segredo
const secretName = `pass(?:word|wd)?|pwd|senha|secret|segredo|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|passphrase`

// describes casa nomes que falam de um segredo sem carregá-lo: PASSWORD_FILE, --token-ttl
var describes = regexp.MustCompile(`(?i)[_-](?:file|path|dir|stdin|ttl|length|len|type|name|id|url|duration|expiry|expiration|policy|auth)$`)

// harmless são valores que nunca são segredo, mesmo depois de um nome suspeito
var harmless = regexp.MustCompile(`^(?i:|yes|no|true|false|on|off|none|null|sim|nao|não|\d{1,6})$`)

var (
	uidGid  = regexp.MustCompile(`^\d+:\d+$`)
	hexOnly = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

// secretFile diz se o destino de um redirecionamento tem nome de arquivo de segredo:
// o miolo de um nome de segredo em qualquer parte do caminho (/run/secrets/db,
// token.txt, ~/.aws/credentials), ou um arquivo que costuma guardar credencial
// (.env, .netrc, .pgpass, .my.cnf, .npmrc, .pypirc, chave privada). Chave pública
// (.pub) não entra.
var secretFileName = regexp.MustCompile(`(?i)(?:` + secretName + `|\.env$|\.env\.[a-z0-9_-]+$|\.netrc|\.pgpass|\.my\.cnf|\.npmrc|\.pypirc|id_(?:rsa|dsa|ecdsa|ed25519)|\.(?:pem|key|pfx|p12|kdbx)$)`)

func secretFile(path string) bool {
	return !strings.HasSuffix(strings.ToLower(path), ".pub") && secretFileName.MatchString(path)
}

// keyValue casa um argumento no formato nome=valor
var keyValue = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*=`)

// word é um argumento do echo ou do printf: entre aspas, ou sem espaço nem operador
const word = `(?:` + quoted + `|[^\s|>&;]+)`

// maskWritten mascara o texto do echo ou do printf quando o destino (o último grupo)
// tem nome de arquivo de segredo. Referência sozinha ($VAR) e o que já foi mascarado
// ficam como estão.
func maskWritten(g []string, _ string) string {
	if !secretFile(unquote(g[4])) {
		return g[0]
	}
	if settled(g[2]) && !strings.ContainsAny(g[2], " \t\n\f\r") {
		return g[0]
	}
	return g[1] + redactMask + g[3] + g[4]
}

// labUsers são os usuários dos próprios laboratórios: não identificam ninguém
var labUsers = map[string]bool{"aluno": true, "estudante": true, "girus": true, "root": true, "ubuntu": true, "user": true, "usuario": true}

func unquote(value string) string {
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		return value[1 : len(value)-1]
	}
	return value
}

// replace troca cada ocorrência pelo que a função devolve. A função recebe os grupos
// da ocorrência e o caractere que vem logo depois dela ("" no fim do texto).
func replace(pattern string, with func(groups []string, next string) string) func(string) string {
	re := regexp.MustCompile(pattern)
	return func(text string) string {
		matches := re.FindAllStringSubmatchIndex(text, -1)
		if matches == nil {
			return text
		}
		var out strings.Builder
		last := 0
		for _, m := range matches {
			groups := make([]string, len(m)/2)
			for i := range groups {
				if m[2*i] >= 0 {
					groups[i] = text[m[2*i]:m[2*i+1]]
				}
			}
			next := ""
			if m[1] < len(text) {
				next = text[m[1] : m[1]+1]
			}
			out.WriteString(text[last:m[0]])
			out.WriteString(with(groups, next))
			last = m[1]
		}
		out.WriteString(text[last:])
		return out.String()
	}
}

// settled diz se o valor não precisa de máscara: já foi mascarado, ou é uma
// referência ($VAR, $(comando)) e não o segredo. Deixar em paz o que já foi mascarado
// é o que faz mascarar duas vezes dar o mesmo resultado, e o servidor mascara de
// novo o que o cliente já mascarou.
func settled(value string) bool {
	return indirect(value) || strings.HasPrefix(unquote(value), redactMask)
}

// maskLast devolve a ocorrência com o último grupo trocado pela máscara
func maskLast(groups []string, _ string) string {
	if settled(groups[len(groups)-1]) {
		return groups[0]
	}
	return strings.Join(groups[1:len(groups)-1], "") + redactMask
}

// within aplica uma regra só dentro dos trechos que casam com o padrão, e em todas
// as ocorrências de cada trecho. Serve para as opções de senha de uma ferramenta: a
// opção só é senha naquele comando, e pode aparecer mais de uma vez nele.
func within(segment string, rules ...func(string) string) func(string) string {
	re := regexp.MustCompile(segment)
	return func(text string) string {
		return re.ReplaceAllStringFunc(text, func(part string) string {
			for _, rule := range rules {
				part = rule(part)
			}
			return part
		})
	}
}

var redactRules = []func(string) string{
	// 1. usuário e senha dentro de um endereço
	replace(`://[^/\s:@]*:[^/\s@]+@`, func([]string, string) string { return "://" + redactMask + "@" }),

	// 2. chaves de formato conhecido
	replace(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`, func([]string, string) string { return redactMask }),
	replace(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{10,}|xox[baprs]-[A-Za-z0-9-]{10,}|sk-[A-Za-z0-9_-]{16,}|sk_(?:live|test)_[A-Za-z0-9]{10,}|hf_[A-Za-z0-9]{20,}|mesa_girus_[A-Za-z0-9_-]+)`, func([]string, string) string { return redactMask }),
	replace(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]*`, func([]string, string) string { return redactMask }),

	// 3. cabeçalhos que carregam credencial: tudo depois dos dois pontos
	replace(`(?i)\b((?:proxy-)?authorization|(?:set-)?cookie|x-[a-z0-9-]*(?:auth|token|key|secret)[a-z0-9-]*)(\s*:\s*)([^'"\n]+)`, maskLast),

	// 4. usuário:senha em -u e --user. Só usuário, ou uid:gid, ficam como estão.
	replace(`(\s(?:--user(?:=|\s+)|-u\s*))(`+quoted+`|\S+)`, func(g []string, _ string) string {
		value := unquote(g[2])
		user, password, found := strings.Cut(value, ":")
		if !found || password == "" || password == redactMask || strings.Contains(value, "://") || uidGid.MatchString(value) {
			return g[0]
		}
		return g[1] + user + ":" + redactMask
	}),

	// 5. ferramentas em que a senha vai na linha de comando
	replace(`(\bsshpass\s+-p\s*)(`+quoted+`|`+subst+`|\S+)`, maskLast),
	within(`(?i)\b(?:mysql|mariadb|mysqldump|mysqladmin)\b[^|;&]*`,
		replace(`(\s-p)(`+quoted+`|`+subst+`|[^\s-]\S*)`, maskLast)),
	within(`(?i)\b(?:mongo|mongosh|mongodump|mongorestore)\b[^|;&]*`,
		replace(`(\s-p\s*)(`+quoted+`|`+subst+`|[^\s-]\S*)`, maskLast)),
	within(`(?i)\bredis-cli\b[^|;&]*`,
		replace(`(\s(?:-a|--pass)\s+)(`+quoted+`|`+subst+`|\S+)`, maskLast),
		replace(`(\s-a)([^\s-]\S*)`, maskLast)),
	replace(`(\b(?:unzip|zip|7z)\b[^|;&]*?\s-[Pp]\s*)(`+quoted+`|`+subst+`|[^\s-]\S*)`, maskLast),
	replace(`(\bssh-keygen\b[^|;&]*?\s-[NP]\s+)(`+quoted+`|`+subst+`|\S+)`, maskLast),
	replace(`(\bopenssl\s+passwd(?:\s+-\S+)*\s+)(`+quoted+`|`+subst+`|[^\s-]\S*)`, maskLast),
	within(`(?i)\blogin\b[^|;&]*`,
		replace(`(\s-p\s*)(`+quoted+`|`+subst+`|[^\s-]\S*)`, maskLast)),
	replace(`(\bhtpasswd\s+-[a-zA-Z]*b[a-zA-Z]*\s+\S+\s+\S+\s+)(`+quoted+`|`+subst+`|\S+)`, maskLast),
	replace(`(?i)(\baws\s+configure\s+set\s+\S*(?:secret|session_token)\S*\s+)(`+quoted+`|`+subst+`|\S+)`, maskLast),

	// vault login <token>: o token é o argumento solto. Com -method o que vem depois
	// são parâmetros nome=valor (username=fulano), e password= e token= são da regra 7.
	replace(`(\bvault\s+login((?:\s+-\S+)*)\s+)(`+quoted+`|`+subst+`|[^\s|&;<>-]\S*)`, func(g []string, _ string) string {
		value := unquote(g[3])
		if settled(g[3]) || strings.Contains(g[2], "-method") || keyValue.MatchString(value) || strings.Contains(value, "://") {
			return g[0]
		}
		return g[1] + redactMask
	}),
	// useradd e usermod: -p leva a senha (ou o hash dela)
	within(`\b(?:useradd|usermod)\b[^|;&]*`,
		replace(`(\s-p\s+)(`+quoted+`|`+subst+`|[^\s-]\S*)`, maskLast)),
	// ferramentas do Samba: usuário%senha em -U e --user. Só o usuário fica como está.
	within(`\b(?:smbclient|rpcclient|smbget|smbcacls)\b[^|;&]*`,
		replace(`(\s(?:--user(?:=|\s+)|-U\s*))(`+quoted+`|\S+)`, func(g []string, _ string) string {
			user, password, found := strings.Cut(unquote(g[2]), "%")
			if !found || password == "" || strings.HasPrefix(password, redactMask) || indirect(password) {
				return g[0]
			}
			return g[1] + user + "%" + redactMask
		})),

	// 6. texto entregue por pipe a quem consome segredo: echo "senha" | docker login --password-stdin
	replace(`(\b(?:echo|printf)(?:\s+-[a-zA-Z]+)*\s+)(`+quoted+`|[^\s|]+)(\s*\|[^|]*(?:\b(?:password-stdin|chpasswd|base64|htpasswd|passwd|secret|openssl)\b|\bsudo\s+-S))`, func(g []string, _ string) string {
		if settled(g[2]) {
			return g[0]
		}
		return g[1] + redactMask + g[3]
	}),

	// texto gravado em arquivo com nome de segredo, por redirecionamento ou por tee:
	// printf 'senha' > /run/secrets/db, echo abc | sudo tee .env. O critério é o nome
	// do destino (secretFile): echo ola > arquivo.txt fica como está, e o que tem
	// cara de segredo no texto continua com as outras regras.
	replace(`(\b(?:echo|printf)(?:\s+-[a-zA-Z]+)*\s+)(`+word+`(?:\s+`+word+`)*)(\s*>>?\s*)(`+quoted+`|[^\s|>&;]+)`, maskWritten),
	replace(`(\b(?:echo|printf)(?:\s+-[a-zA-Z]+)*\s+)(`+word+`(?:\s+`+word+`)*)(\s*\|\s*(?:sudo\s+)?tee(?:\s+-[a-zA-Z-]+)*\s+)(`+quoted+`|[^\s|>&;]+)`, maskWritten),

	// 7. nome que indica segredo, com = ou : antes do valor: SENHA=x, "password": "x"
	replace(`(?i)(^|[\s'"{,;&?(=])([A-Za-z0-9_.-]*(?:`+secretName+`)[A-Za-z0-9_.-]*)("?\s*[=:]\s*)(`+quoted+`|`+subst+`|[^\s'"&,;})]+)`, func(g []string, _ string) string {
		if harmless.MatchString(unquote(g[4])) || describes.MatchString(g[2]) || settled(g[4]) {
			return g[0]
		}
		return g[1] + g[2] + g[3] + redactMask
	}),
	// variáveis de ambiente KEY, PAT e PWD, sozinhas ou no fim do nome
	replace(`(^|[\s'"{,;&?(=])((?:[A-Z][A-Z0-9_]*_)?(?:KEY|PAT|PWD)=)(`+quoted+`|`+subst+`|[^\s'"&,;})]+)`, func(g []string, _ string) string {
		if harmless.MatchString(unquote(g[3])) || settled(g[3]) {
			return g[0]
		}
		return g[1] + g[2] + redactMask
	}),
	// parâmetros de endereço que carregam credencial
	replace(`(?i)([?&](?:key|token|access_token|api_key|apikey|auth|signature|sig)=)([^&\s'"]+)`, maskLast),

	// 8. opção que indica segredo, com espaço antes do valor: --password x, --token x
	replace(`(?i)(^|\s)(--[a-z0-9-]*(?:pass(?:word|wd)?|senha|secret|token|api-?key|access-?key|passphrase)[a-z0-9-]*|-(?:pass(?:word|wd)?|senha|secret|token))(\s+)(`+quoted+`|`+subst+`|[^\s'"-][^\s'"]*)`, func(g []string, _ string) string {
		value := unquote(g[4])
		if settled(g[4]) {
			return g[0]
		}
		// --secret id=x,src=y do docker build descreve o segredo, não o carrega
		if harmless.MatchString(value) || strings.HasPrefix(value, "id=") || describes.MatchString(g[2]) {
			return g[0]
		}
		return g[1] + g[2] + g[3] + redactMask
	}),

	// 9. dados pessoais: e-mail, CPF, nome no git, pasta pessoal
	replace(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`, func(g []string, next string) string {
		if next == ":" { // git@github.com:org/repo.git é endereço, não pessoa
			return g[0]
		}
		return redactMask + "@" + redactMask
	}),
	replace(`\b\d{3}\.\d{3}\.\d{3}-\d{2}\b`, func([]string, string) string { return redactMask }),
	replace(`(\bgit\s+config\s+(?:--\S+\s+)*user\.name\s+)(`+quoted+`|`+subst+`|\S+)`, maskLast),
	replace(`(/(?:home|Users)/)([^/\s'"]+)`, func(g []string, _ string) string {
		if labUsers[g[2]] {
			return g[0]
		}
		return g[1] + redactMask
	}),

	// 10. sequências longas com cara de chave: hexadecimal, ou letras maiúsculas,
	// minúsculas e números misturados. Nomes de pod, caminhos e endereços não entram.
	replace(`(sha(?:1|256|512)[:-])?([A-Za-z0-9+=_-]{24,})`, func(g []string, _ string) string {
		run := g[2]
		if g[1] != "" { // digest de imagem ou de arquivo
			return g[0]
		}
		if hexOnly.MatchString(run) {
			if len(run) >= 32 && len(run) != 40 { // 40 é hash de commit do git
				return redactMask
			}
			return run
		}
		lower, upper, digit := false, false, false
		for _, r := range run {
			switch {
			case r >= 'a' && r <= 'z':
				lower = true
			case r >= 'A' && r <= 'Z':
				upper = true
			case r >= '0' && r <= '9':
				digit = true
			}
		}
		if lower && upper && digit {
			return redactMask
		}
		return run
	}),
}
