package live

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/k8s"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// LabID é o laboratório de plantão que acompanha o Girus
const LabID = "kubernetes-loja-no-ar"

const historyLimit = 4000

// O cliente não segue redirecionamento para outro endereço: uma assinatura feita
// para o Girus desta máquina não tem o que fazer em outro lugar
var httpClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && req.URL.Host != via[0].URL.Host {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

// AuthHeader leva a assinatura de cada requisição. O token do cluster nunca trafega:
// ele é só a chave da assinatura. Antes de assinar, o CLI pede um desafio ao backend,
// e a assinatura cobre o desafio, o método, o caminho e o corpo. Quem escuta a porta
// no lugar do Girus recebe, no máximo, uma assinatura que vale para aquela requisição,
// uma vez. Nada depende de o relógio desta máquina bater com o do cluster.
const AuthHeader = "X-Girus-Auth"

// O token vem do Secret do cluster. São variáveis para os testes não chamarem o kubectl.
var (
	clusterToken       = k8s.APIToken
	forgetClusterToken = k8s.ForgetAPIToken
)

// ErrAuth indica que o backend exige a prova do token do cluster e o CLI não a tem
var ErrAuth = errors.New(common.T(
	"este Girus exige o token do cluster e o girus não conseguiu usá-lo. Confira com girus doctor se o kubectl alcança o cluster kind-girus",
	"este Girus exige el token del clúster y girus no logró usarlo. Verifique con girus doctor si kubectl alcanza el clúster kind-girus"))

// signingKey devolve o token com que as requisições são assinadas. Só o Girus desta
// máquina recebe assinaturas: com GIRUS_BACKEND_URL apontando para outro lugar, não.
func signingKey() string {
	if !Local() {
		return ""
	}
	return clusterToken()
}

// sign assina uma requisição: o desafio, o método, o caminho com a query e o hash do
// corpo. O formato é
// v2.<desafio>.<hex(HMAC-SHA256(token, "v2\n<desafio>\n<MÉTODO>\n<caminho>\n<hex do sha256 do corpo>"))>.
func sign(token, nonce, method, target string, body []byte) string {
	sum := sha256.Sum256(body)
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("v2\n" + nonce + "\n" + method + "\n" + target + "\n" + hex.EncodeToString(sum[:])))
	return "v2." + nonce + "." + hex.EncodeToString(mac.Sum(nil))
}

const (
	healthPath    = "/api/v1/health"
	challengePath = "/api/v1/session/challenge"
	codePath      = "/api/v1/session/code"
)

// localized acrescenta ao caminho o idioma do terminal, para o backend responder
// nele: os textos dos laboratórios e o que a sessão ao vivo escreve. Em português,
// que é o idioma do backend, nada é acrescentado. Um backend que não conhece o idioma
// responde em português.
//
// O caminho devolvido é o que precisa ser assinado: a assinatura cobre a query.
func localized(path string) string {
	lang := common.Lang()
	if lang == common.DefaultLanguage {
		return path
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	return path + separator + "lang=" + url.QueryEscape(lang)
}

var nonceFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// challenge pede ao backend o desafio que entra na próxima assinatura. Devolve vazio
// quando não há desafio para pedir: o backend é anterior ao token, ou não respondeu.
func challenge(ctx context.Context) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, BaseURL()+challengePath, nil)
	if err != nil {
		return ""
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var out struct {
		Nonce string `json:"nonce"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&out) != nil || !nonceFormat.MatchString(out.Nonce) {
		return ""
	}
	return out.Nonce
}

// seal é a chave e o cifrador do código de acesso: AES-256-GCM, com a chave
// HMAC-SHA256(token, "girus session code v1")
func seal(token string) (cipher.AEAD, error) {
	key := hmac.New(sha256.New, []byte(token))
	key.Write([]byte("girus session code v1"))
	block, err := aes.NewCipher(key.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// unseal abre o código de acesso que o backend devolve cifrado. O texto é
// base64url(iv de 12 bytes || cifrado), e o desafio da requisição que o pediu é o dado
// associado: só abre para quem tem o token e fez aquela requisição.
func unseal(token, nonce, sealed string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	gcm, err := seal(token)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("texto cifrado curto demais")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(nonce))
	return string(plain), err
}

// BaseURL é o endereço do backend. GIRUS_BACKEND_URL permite usar outro.
func BaseURL() string {
	if url := strings.TrimRight(strings.TrimSpace(os.Getenv("GIRUS_BACKEND_URL")), "/"); url != "" {
		return url
	}
	return "http://localhost:8080"
}

// ErrNoLab indica que nenhum laboratório está aberto
var ErrNoLab = errors.New(common.Tr("nenhum laboratório aberto"))

// Lab é o laboratório aberto no momento
type Lab struct {
	TemplateID string `json:"templateId"`
	Namespace  string `json:"namespace"`
	Pod        string `json:"podName"`
}

// attempt é com o que uma chamada foi assinada: o token e o desafio
type attempt struct{ token, nonce string }

// APIError é uma recusa do backend. Reason e RunID só vêm quando o backend os manda,
// como ao pedir uma execução de projeto com outra em andamento.
type APIError struct {
	Status  int    `json:"-"`
	Message string `json:"error"`
	Reason  string `json:"reason"`
	RunID   string `json:"runId"`
}

func (e *APIError) Error() string { return e.Message }

// Call faz uma chamada assinada à API do Girus, no idioma do terminal. É para os
// pacotes que têm as suas próprias rotas; o erro de uma recusa é um *APIError.
func Call(ctx context.Context, method, path string, body, into any) error {
	_, err := call(ctx, method, localized(path), body, into)
	return err
}

func call(ctx context.Context, method, path string, body, into any) (int, error) {
	status, _, err := callSigned(ctx, method, path, body, into)
	return status, err
}

// callSigned faz uma chamada e devolve com o que ela foi assinada
func callSigned(ctx context.Context, method, path string, body, into any) (int, attempt, error) {
	var payload []byte
	if body != nil {
		var encoded bytes.Buffer
		if err := json.NewEncoder(&encoded).Encode(body); err != nil {
			return 0, attempt{}, err
		}
		payload = encoded.Bytes()
	}
	// A rota de saúde responde sem assinatura, e é ela que diz se há um Girus na
	// porta: nada é assinado antes disso
	token := ""
	if path != healthPath {
		token = signingKey()
	}
	status, nonce, refused, err := send(ctx, method, path, payload, token, into)
	if !refused || path == healthPath {
		return status, attempt{token, nonce}, err
	}
	// O backend recusou a assinatura: o cluster pode ter sido recriado, ou o desafio
	// pode ter se perdido. Uma nova leitura do Secret e uma única nova tentativa, com
	// outro desafio.
	if Local() {
		forgetClusterToken()
		if fresh := clusterToken(); fresh != "" {
			if status, nonce, refused, err = send(ctx, method, path, payload, fresh, into); !refused {
				return status, attempt{fresh, nonce}, err
			}
		}
	}
	return status, attempt{}, ErrAuth
}

// send faz uma chamada, assinada quando há token e o backend entrega um desafio.
// Devolve o desafio usado. refused diz que o backend exige uma prova do token que não
// recebeu.
func send(ctx context.Context, method, path string, payload []byte, token string, into any) (status int, nonce string, refused bool, err error) {
	req, err := http.NewRequestWithContext(ctx, method, BaseURL()+path, bytes.NewReader(payload))
	if err != nil {
		return 0, "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		// Um backend anterior ao token não tem desafio para dar: a chamada vai sem assinatura
		if nonce = challenge(ctx); nonce != "" {
			req.Header.Set(AuthHeader, sign(token, nonce, method, req.URL.RequestURI(), payload))
		}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nonce, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var failure struct {
			APIError
			Auth string `json:"auth"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		_ = json.Unmarshal(common.CleanJSON(raw), &failure)
		if failure.Message == "" {
			failure.Message = resp.Status
		}
		failure.Status = resp.StatusCode
		refused = resp.StatusCode == http.StatusUnauthorized && failure.Auth == "required"
		return resp.StatusCode, nonce, refused, &failure.APIError
	}
	if into == nil {
		return resp.StatusCode, nonce, false, nil
	}
	// O backend é local, mas a resposta tem teto: um impostor na porta não enche a memória
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return resp.StatusCode, nonce, false, err
	}
	// Títulos e mensagens vêm dos laboratórios instalados e vão para a tela
	return resp.StatusCode, nonce, false, json.Unmarshal(common.CleanJSON(raw), into)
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
	_, err := call(ctx, http.MethodGet, healthPath, nil, nil)
	return err == nil
}

// Access diz como o backend em uso trata o token do cluster. Known é false quando ele
// não respondeu ou é anterior ao token e não tem a rota de sessão.
type Access struct {
	Known         bool
	Required      bool // a API só responde a quem prova que tem o token
	Authenticated bool // a assinatura deste CLI foi aceita
}

// TokenAccess pergunta ao backend se ele exige o token e se aceita a assinatura do CLI
func TokenAccess(ctx context.Context) Access {
	var session struct {
		Required      *bool `json:"required"`
		Authenticated bool  `json:"authenticated"`
	}
	if _, err := call(ctx, http.MethodGet, "/api/v1/session", nil, &session); err != nil || session.Required == nil {
		return Access{}
	}
	return Access{Known: true, Required: *session.Required, Authenticated: session.Authenticated}
}

var codeFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)

// SessionCode pede ao backend um código de uso único para o navegador entrar. O
// código vale por pouco tempo (dois minutos, ou a validade pedida, até cinco) e uma
// vez só: é ele que vai para o navegador, nunca o token. O backend o devolve cifrado,
// e só quem tem o token e fez a chamada o abre.
func SessionCode(ctx context.Context, validity time.Duration) (string, error) {
	var request any
	if validity > 0 {
		request = map[string]int64{"ttlSeconds": int64(validity / time.Second)}
	}
	var out struct {
		Sealed string `json:"sealed"`
	}
	_, signed, err := callSigned(ctx, http.MethodPost, codePath, request, &out)
	if err != nil {
		return "", err
	}
	unexpected := errors.New(common.T("o Girus devolveu um código de acesso que este girus não consegue abrir", "Girus devolvió un código de acceso que este girus no logra abrir"))
	if signed.token == "" || signed.nonce == "" || out.Sealed == "" {
		return "", unexpected
	}
	code, err := unseal(signed.token, signed.nonce, out.Sealed)
	// O código vai para a tela e para o endereço que o navegador abre
	if err != nil || !codeFormat.MatchString(code) {
		return "", unexpected
	}
	return code, nil
}

// Supported diz se o backend instalado tem o laboratório ao vivo
func Supported(ctx context.Context) bool {
	var template struct {
		Live *struct{} `json:"live"`
	}
	_, err := call(ctx, http.MethodGet, localized("/api/v1/templates/"+LabID), nil, &template)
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
	// O idioma vai na query, e a query faz parte do caminho assinado
	path := localized("/ws/cluster")
	url := "ws" + strings.TrimPrefix(BaseURL(), "http") + path
	// O handshake é assinado como qualquer outra requisição, com o corpo vazio
	var header http.Header
	if token := signingKey(); token != "" {
		if nonce := challenge(ctx); nonce != "" {
			header = http.Header{AuthHeader: {sign(token, nonce, http.MethodGet, path, nil)}}
		}
	}
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, url, header)
	if err != nil {
		switch {
		case resp == nil:
		case resp.StatusCode == http.StatusNotFound:
			s.SetNotice(common.Tr("O laboratório foi encerrado."))
		case resp.StatusCode == http.StatusUnauthorized:
			// O token guardado pode não servir mais: a próxima tentativa lê o Secret de novo
			if Local() {
				forgetClusterToken()
			}
			s.SetNotice(common.Tr("Este Girus exige o token do cluster. Confira com girus doctor."))
		}
		return
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()

	s.mu.Lock()
	// Conectou: o aviso de uma tentativa anterior recusada não vale mais
	s.conn, s.view.Connected, s.view.Notice = conn, true, ""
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
		s.view.Notice = common.Tr("Reconectando. Tente de novo em instantes.")
		return
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := s.conn.WriteJSON(a); err != nil {
		s.view.Notice = common.Tr("Não foi possível enviar. Tente de novo.")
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
			return common.Tr("não registrado")
		}
		return Clock(t - inc.OpenedAt)
	}
	pm := inc.Postmortem
	if pm == nil {
		pm = &Postmortem{}
	}
	var b strings.Builder
	fmt.Fprintf(&b, common.Tr("# Post mortem: %s\n\n## Números\n\n- Tempo até assumir: %s\n- Tempo até mitigar: %s\n- Tempo até resolver: %s\n- Medições com erro: %d\n"),
		inc.Alert, since(inc.AckAt), since(inc.MitigatedAt), since(inc.ResolvedAt), inc.Failed)
	for _, section := range [][2]string{
		{common.T("Impacto", "Impacto"), pm.Impact}, {common.T("Causa", "Causa"), pm.RootCause}, {common.Tr("Como evitar que volte"), pm.Prevention}, {common.Tr("O que realmente foi quebrado"), inc.Cause},
	} {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", section[0], section[1])
	}
	b.WriteString(common.Tr("\n## Linha do tempo\n\n"))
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
	Name        string `json:"name"`
	Title       string `json:"title"`
	Category    string `json:"category"`
	Level       string `json:"level"`
	Description string `json:"description"`
	Duration    string `json:"duration"`
}

// Labs lista os laboratórios instalados neste cluster
func Labs(ctx context.Context) ([]LabInfo, error) {
	var out struct {
		Templates []LabInfo `json:"templates"`
	}
	if _, err := call(ctx, http.MethodGet, localized("/api/v1/templates"), nil, &out); err != nil {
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
