package mesa

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// Sharing é o que o aluno autorizou na MESA além da conclusão dos laboratórios. A
// escolha mora na conta dele: é feita na página de confirmação do login e muda na
// página do Girus. O terminal só obedece.
type Sharing struct {
	// Learning: tempo e dicas por tarefa, e em que tarefa um laboratório foi abandonado
	Learning bool `json:"learning"`
	// Commands: os comandos digitados nos laboratórios, com segredos mascarados
	Commands bool `json:"commands"`
	// LearningSince e CommandsSince dizem desde quando cada autorização vale. O que
	// aconteceu antes não foi autorizado, e não é enviado.
	LearningSince string `json:"learning_since"`
	CommandsSince string `json:"commands_since"`
	// Identity: a conta autorizou a MESA a informar o nome dela a este Girus mesmo
	// com o perfil privado. Não envia nada: só muda o que a MESA devolve.
	Identity bool `json:"identity"`
}

// startedAfter diz se a passagem COMEÇOU depois do início da autorização. Uma
// passagem em andamento na hora em que o aluno autoriza tem uma parte anterior à
// autorização, e por isso fica de fora inteira. Sem data de início, quem decide é o
// servidor; com data ilegível, não envia.
func startedAfter(a Attempt, since string) bool {
	if since == "" {
		return true
	}
	authorized, errSince := time.Parse(time.RFC3339, since)
	ended, errEnded := time.Parse(time.RFC3339, a.EndedAt)
	if errSince != nil || errEnded != nil || a.DurationSeconds < 0 {
		return false
	}
	return !ended.Add(-time.Duration(a.DurationSeconds) * time.Second).Before(authorized)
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
	Title           string           `json:"title,omitempty"`
	Category        string           `json:"category"`
	EndedAt         string           `json:"ended_at"`
	DurationSeconds int64            `json:"duration_seconds"`
	Finished        bool             `json:"finished"`
	Tasks           []TaskInsight    `json:"tasks"`
	Commands        []CommandInsight `json:"commands,omitempty"`
}

// SendInsights envia as passagens ainda não enviadas, dentro do que o aluno autorizou,
// e devolve quantas foram. A MESA aplica a mesma regra do lado dela.
func (s *Session) SendInsights(ctx context.Context, attempts []Attempt) (int, error) {
	sharing := s.Profile.Sharing
	if !sharing.Learning {
		return 0, nil
	}
	var pending []Attempt
	current := make(map[string]bool, len(attempts))
	for _, a := range attempts {
		key := "tentativa|" + a.Name + "|" + a.EndedAt
		current[key] = true
		// Só o que aconteceu depois da autorização
		if s.Sent[key] || !startedAfter(a, sharing.LearningSince) {
			continue
		}
		if !sharing.Commands || s.NoCommands || !startedAfter(a, sharing.CommandsSince) {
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
	for key := range s.Sent {
		if strings.HasPrefix(key, "tentativa|") && !current[key] {
			delete(s.Sent, key)
		}
	}
	sent := 0
	for len(pending) > 0 {
		batch := pending[:min(10, len(pending))]
		status, code, err := call(ctx, http.MethodPost, s.URL, "/girus/insights", s.Token, map[string][]Attempt{"attempts": batch}, nil)
		if err != nil {
			return sent, err
		}
		// 404: a MESA ainda não recebe esses dados. 403: o aluno desligou o
		// compartilhamento depois da última leitura do perfil. insights_limit: a conta
		// chegou ao teto de passagens guardadas. Em todos, nada a fazer agora.
		if status == http.StatusNotFound || status == http.StatusForbidden || code == "insights_limit" {
			return sent, nil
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
