package mesa

import (
	"context"
	"net/http"
	"regexp"
)

// Consent é o que o aluno aceitou compartilhar além da conclusão dos laboratórios.
// Os dois começam desligados e só mudam por escolha dele.
type Consent struct {
	// Learning: tempo e dicas por tarefa, e em que tarefa um laboratório foi abandonado
	Learning bool `json:"learning"`
	// Commands: os comandos digitados nos laboratórios, com segredos mascarados
	Commands bool `json:"commands"`
}

// TaskInsight resume uma tarefa de uma passagem pelo laboratório
type TaskInsight struct {
	Name     string `json:"name"`
	Seconds  int64  `json:"seconds"`
	Hints    int    `json:"hints"`
	Commands int    `json:"commands"`
	Done     bool   `json:"done"`
}

// CommandInsight é um comando digitado, já mascarado
type CommandInsight struct {
	Task int    `json:"task"`
	Text string `json:"text"`
}

// Attempt é uma passagem por um laboratório, concluída ou abandonada
type Attempt struct {
	Name            string           `json:"name"`
	Category        string           `json:"category"`
	EndedAt         string           `json:"ended_at"`
	DurationSeconds int64            `json:"duration_seconds"`
	Finished        bool             `json:"finished"`
	Tasks           []TaskInsight    `json:"tasks"`
	Commands        []CommandInsight `json:"commands,omitempty"`
}

var redactions = []struct {
	pattern *regexp.Regexp
	with    string
}{
	// usuário e senha dentro de um endereço
	{regexp.MustCompile(`://[^/\s:@]+:[^/\s@]+@`), "://***@"},
	// chaves com formato conhecido
	{regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`), "***"},
	{regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{10,}|mesa_girus_[A-Za-z0-9_-]+|sk_(live|test)_[A-Za-z0-9]{10,})`), "***"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]*`), "***"},
	// cabeçalho de autorização
	{regexp.MustCompile(`(?i)(authorization:\s*(bearer|basic)?\s*)[^\s'"]+`), "$1***"},
	// nome que indica segredo, com = ou : antes do valor: SENHA=x, password: x
	{regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(pass(word|wd)?|senha|secret|segredo|token|api[_-]?key|access[_-]?key|credential|private[_-]?key)[A-Za-z0-9_.-]*\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s'"]+)`), "$1***"},
	// -p de senha, só onde ele costuma ser senha: mysql -pSenha, docker login -p senha
	{regexp.MustCompile(`(?i)(\b(mysql|mariadb|mysqldump)\b.*?\s-p)[^\s-]\S*`), "$1***"},
	{regexp.MustCompile(`(?i)(\blogin\b.*?\s-p\s*)[^\s-]\S*`), "$1***"},
	// opção que indica segredo, com espaço antes do valor: --password x, --token x
	{regexp.MustCompile(`(?i)(--?[A-Za-z0-9-]*(pass(word|wd)?|senha|secret|token|api-?key|access-?key)[A-Za-z0-9-]*\s+)("[^"]*"|'[^']*'|[^\s'"-][^\s'"]*)`), "$1***"},
	// e-mails
	{regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`), "***@***"},
	// sequências longas sem sentido, como hashes e chaves em base64
	{regexp.MustCompile(`\b[A-Za-z0-9+/_-]{32,}={0,2}`), "***"},
}

// Redact mascara o que parece segredo ou dado pessoal em um comando. É uma rede de
// proteção, não uma garantia: por isso os comandos só saem com consentimento.
func Redact(command string) string {
	for _, r := range redactions {
		command = r.pattern.ReplaceAllString(command, r.with)
	}
	return command
}

// SendInsights envia as passagens ainda não enviadas, respeitando o consentimento,
// e devolve quantas foram. Sem Learning, não envia nada.
func (s *Session) SendInsights(ctx context.Context, attempts []Attempt) (int, error) {
	if !s.Consent.Learning {
		return 0, nil
	}
	var pending []Attempt
	for _, a := range attempts {
		if s.Sent["tentativa|"+a.Name+"|"+a.EndedAt] {
			continue
		}
		if !s.Consent.Commands {
			a.Commands = nil
		} else {
			masked := make([]CommandInsight, len(a.Commands))
			for i, c := range a.Commands {
				masked[i] = CommandInsight{Task: c.Task, Text: Redact(c.Text)}
			}
			a.Commands = masked
		}
		pending = append(pending, a)
	}
	sent := 0
	for len(pending) > 0 {
		batch := pending[:min(10, len(pending))]
		body := map[string]any{"commands_consent": s.Consent.Commands, "attempts": batch}
		status, code, err := call(ctx, http.MethodPost, s.URL, "/girus/insights", s.Token, body, nil)
		if err != nil {
			return sent, err
		}
		if status == http.StatusNotFound {
			return sent, nil // a MESA ainda não recebe esses dados: fica para depois
		}
		if status != http.StatusOK {
			return sent, unexpected(status, code)
		}
		if s.Sent == nil {
			s.Sent = map[string]bool{}
		}
		for _, a := range batch {
			s.Sent["tentativa|"+a.Name+"|"+a.EndedAt] = true
		}
		sent += len(batch)
		pending = pending[len(batch):]
		if err := s.Save(); err != nil {
			return sent, err
		}
	}
	return sent, nil
}
