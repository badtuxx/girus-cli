package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/badtuxx/girus-cli/internal/common"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// LabID é o laboratório de plantão que acompanha o Girus
const LabID = "kubernetes-loja-no-ar"

const historyLimit = 4000

var httpClient = &http.Client{Timeout: 15 * time.Second}

// BaseURL é o endereço do backend. GIRUS_BACKEND_URL permite usar outro.
func BaseURL() string {
	if url := strings.TrimRight(strings.TrimSpace(os.Getenv("GIRUS_BACKEND_URL")), "/"); url != "" {
		return url
	}
	return "http://localhost:8080"
}

// ErrNoLab indica que nenhum laboratório está aberto
var ErrNoLab = errors.New("nenhum laboratório aberto")

// Lab é o laboratório aberto no momento
type Lab struct {
	TemplateID string `json:"templateId"`
	Namespace  string `json:"namespace"`
	Pod        string `json:"podName"`
}

func call(ctx context.Context, method, path string, body, into any) (int, error) {
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, BaseURL()+path, &payload)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&failure)
		if failure.Error == "" {
			failure.Error = resp.Status
		}
		return resp.StatusCode, errors.New(failure.Error)
	}
	if into == nil {
		return resp.StatusCode, nil
	}
	// O backend é local, mas a resposta tem teto: um impostor na porta não enche a memória
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return resp.StatusCode, err
	}
	// Títulos e mensagens vêm dos laboratórios instalados e vão para a tela
	return resp.StatusCode, json.Unmarshal(common.CleanJSON(raw), into)
}

const maxResponse = 8 << 20

// Local diz se o backend em uso é o desta máquina. O perfil do aluno só é entregue
// a ele: com GIRUS_BACKEND_URL apontando para outro lugar, não.
func Local() bool {
	parsed, err := url.Parse(BaseURL())
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// ClearAttempts apaga as passagens e os comandos guardados no cluster
func ClearAttempts(ctx context.Context) error {
	_, err := call(ctx, http.MethodDelete, "/api/v1/attempts", nil, nil)
	return err
}

// Healthy diz se o backend responde
func Healthy(ctx context.Context) bool {
	_, err := call(ctx, http.MethodGet, "/api/v1/health", nil, nil)
	return err == nil
}

// Supported diz se o backend instalado tem o laboratório ao vivo
func Supported(ctx context.Context) bool {
	var template struct {
		Live *struct{} `json:"live"`
	}
	_, err := call(ctx, http.MethodGet, "/api/v1/templates/"+LabID, nil, &template)
	return err == nil && template.Live != nil
}

// CurrentLab devolve o laboratório aberto ou ErrNoLab
func CurrentLab(ctx context.Context) (*Lab, error) {
	lab := &Lab{}
	status, err := call(ctx, http.MethodGet, "/api/v1/labs/current", nil, lab)
	if status == http.StatusNotFound {
		return nil, ErrNoLab
	}
	if err != nil {
		return nil, err
	}
	return lab, nil
}

// CloseLab encerra o laboratório aberto
func CloseLab(ctx context.Context) error {
	_, err := call(ctx, http.MethodDelete, "/api/v1/labs/current", nil, nil)
	return err
}

// OpenLab cria o laboratório de plantão
func OpenLab(ctx context.Context) error {
	_, err := call(ctx, http.MethodPost, "/api/v1/labs", map[string]string{"templateId": LabID}, nil)
	return err
}

// View é uma cópia do estado da sessão, segura para desenhar
type View struct {
	Connected bool
	State     *State
	Frames    []Frame
	Probes    []Probe
	Marks     []Mark
	Now       int64
	Notice    string
}

// Session mantém a conexão e o histórico, mesmo com a tela suspensa. OnAlert é
// chamado fora da tela, para o pager tocar também dentro do terminal do aluno.
type Session struct {
	OnAlert func(Mark)

	mu     sync.Mutex
	conn   *websocket.Conn
	view   View
	offset time.Time
}

// Run mantém a sessão conectada até o contexto acabar
func (s *Session) Run(ctx context.Context) {
	for ctx.Err() == nil {
		s.connect(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (s *Session) connect(ctx context.Context) {
	url := "ws" + strings.TrimPrefix(BaseURL(), "http") + "/ws/cluster"
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, url, nil)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			s.SetNotice("O laboratório foi encerrado.")
		}
		return
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()

	s.mu.Lock()
	s.conn, s.view.Connected = conn, true
	s.mu.Unlock()
	for {
		var m message
		_, raw, err := conn.ReadMessage()
		if err == nil {
			err = json.Unmarshal(common.CleanJSON(raw), &m)
		}
		if err != nil {
			break
		}
		if s.apply(m) && s.OnAlert != nil {
			s.OnAlert(*m.Mark)
		}
	}
	s.mu.Lock()
	s.conn, s.view.Connected = nil, false
	s.mu.Unlock()
}

func add[T any](items []T, item *T) []T {
	if item == nil {
		return items
	}
	items = append(items, *item)
	if len(items) > historyLimit {
		// Cópia: quem está desenhando pode ainda usar a lista antiga
		items = append([]T(nil), items[len(items)-historyLimit:]...)
	}
	return items
}

// apply devolve true quando a mensagem é um alerta novo
func (s *Session) apply(m message) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.offset = time.Now().Add(-time.Duration(m.Now) * time.Millisecond)
	v := &s.view
	if m.State != nil {
		v.State = m.State
	}
	switch m.Type {
	case "hello":
		v.Frames, v.Probes, v.Marks, v.Notice = m.Frames, m.Probes, m.Marks, ""
	case "error":
		v.Notice = m.Error
	default:
		v.Frames, v.Probes, v.Marks = add(v.Frames, m.Frame), add(v.Probes, m.Probe), add(v.Marks, m.Mark)
	}
	return m.Type == "mark" && m.Mark != nil && m.Mark.Kind == "alert"
}

// View devolve o estado atual
func (s *Session) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.view
	if !s.offset.IsZero() {
		v.Now = time.Since(s.offset).Milliseconds()
	}
	return v
}

// SetNotice mostra um aviso curto na tela
func (s *Session) SetNotice(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.view.Notice = text
}

// Send envia uma ação do aluno
func (s *Session) Send(a Action) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.view.Notice = ""
	if s.conn == nil {
		s.view.Notice = "Reconectando. Tente de novo em instantes."
		return
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := s.conn.WriteJSON(a); err != nil {
		s.view.Notice = "Não foi possível enviar. Tente de novo."
	}
}

// Clock formata milissegundos como mm:ss
func Clock(ms int64) string {
	total := max(ms, 0) / 1000
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// IncidentMarks devolve os registros a partir do alerta
func IncidentMarks(marks []Mark, inc *Incident) []Mark {
	for i, m := range marks {
		if m.T >= inc.OpenedAt {
			return marks[i:]
		}
	}
	return nil
}

// Report escreve o post mortem em Markdown
func Report(inc *Incident, marks []Mark) string {
	since := func(t int64) string {
		if t == 0 {
			return "não registrado"
		}
		return Clock(t - inc.OpenedAt)
	}
	pm := inc.Postmortem
	if pm == nil {
		pm = &Postmortem{}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Post mortem: %s\n\n## Números\n\n- Tempo até assumir: %s\n- Tempo até mitigar: %s\n- Tempo até resolver: %s\n- Medições com erro: %d\n",
		inc.Alert, since(inc.AckAt), since(inc.MitigatedAt), since(inc.ResolvedAt), inc.Failed)
	for _, section := range [][2]string{
		{"Impacto", pm.Impact}, {"Causa", pm.RootCause}, {"Como evitar que volte", pm.Prevention}, {"O que realmente foi quebrado", inc.Cause},
	} {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", section[0], section[1])
	}
	b.WriteString("\n## Linha do tempo\n\n")
	for _, m := range IncidentMarks(marks, inc) {
		text := strings.Join(strings.Fields(m.Text), " ")
		if m.Kind == "command" {
			text = "`" + strings.ReplaceAll(text, "`", "'") + "`"
		}
		fmt.Fprintf(&b, "- %s %s\n", Clock(m.T-inc.OpenedAt), text)
		if m.Kind == "postmortem" {
			break
		}
	}
	return b.String()
}

// NewSession cria uma sessão com um estado inicial, útil para desenhar sem conexão
func NewSession(v View) *Session { return &Session{view: v} }

// Done é um laboratório concluído, como o backend guarda
type Done struct {
	Name            string `json:"name"`
	Title           string `json:"title"`
	Category        string `json:"category"`
	CompletedAt     string `json:"completedAt"`
	DurationSeconds int64  `json:"durationSeconds"`
	Tasks           int    `json:"tasks"`
	Hints           int    `json:"hints"`
}

// Progress lista os laboratórios concluídos neste cluster
func Progress(ctx context.Context) ([]Done, error) {
	var out struct {
		Labs []Done `json:"labs"`
	}
	if _, err := call(ctx, http.MethodGet, "/api/v1/progress", nil, &out); err != nil {
		return nil, err
	}
	return out.Labs, nil
}

// ShowProfile faz a interface web mostrar quem está logado. Só dados públicos: o
// token da MESA nunca vai para o cluster. Com profile nil, a interface esquece a conta.
func ShowProfile(ctx context.Context, profile any) error {
	if !Local() {
		return nil
	}
	method := http.MethodPut
	if profile == nil {
		method = http.MethodDelete
	}
	_, err := call(ctx, method, "/api/v1/profile", profile, nil)
	return err
}

// LabInfo é um laboratório instalado
type LabInfo struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Level    string `json:"level"`
}

// Labs lista os laboratórios instalados neste cluster
func Labs(ctx context.Context) ([]LabInfo, error) {
	var out struct {
		Templates []LabInfo `json:"templates"`
	}
	if _, err := call(ctx, http.MethodGet, "/api/v1/templates", nil, &out); err != nil {
		return nil, err
	}
	return out.Templates, nil
}

// TaskAttempt e Attempt descrevem uma passagem por um laboratório
type TaskAttempt struct {
	Name     string `json:"name"`
	Seconds  int64  `json:"seconds"`
	Hints    int    `json:"hints"`
	Commands int    `json:"commands"`
	Done     bool   `json:"done"`
}

type Attempt struct {
	Name            string        `json:"name"`
	Title           string        `json:"title"`
	Category        string        `json:"category"`
	EndedAt         string        `json:"endedAt"`
	DurationSeconds int64         `json:"durationSeconds"`
	Finished        bool          `json:"finished"`
	Tasks           []TaskAttempt `json:"tasks"`
	Commands        []struct {
		Task int    `json:"task"`
		Text string `json:"text"`
	} `json:"commands"`
}

// Attempts lista as últimas passagens por laboratórios, com os comandos digitados
func Attempts(ctx context.Context) ([]Attempt, error) {
	var out struct {
		Attempts []Attempt `json:"attempts"`
	}
	if _, err := call(ctx, http.MethodGet, "/api/v1/attempts", nil, &out); err != nil {
		return nil, err
	}
	return out.Attempts, nil
}
