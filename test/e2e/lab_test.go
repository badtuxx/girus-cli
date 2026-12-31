//go:build e2e

// Package e2e faz laboratórios inteiros no Girus de um cluster de verdade, como um
// aluno faria: cria o laboratório, abre a sessão ao vivo e o terminal, digita o
// comando de referência de cada tarefa e espera o backend marcar a tarefa como feita.
//
// Não roda no go test comum. Com um cluster criado por girus create cluster:
//
//	GIRUS_E2E_LABS="en:linux-comandos-basicos es:docker-fundamentos" go test -tags e2e -v ./test/e2e
//
// Cada item é idioma:laboratório. As requisições são assinadas aqui, sem usar o
// código do girus: o teste também confere o protocolo pelo lado de fora.
package e2e

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"gopkg.in/yaml.v3"
)

const (
	backend     = "http://localhost:8080"
	readyLimit  = 10 * time.Minute // a primeira vez baixa a imagem do laboratório
	settleLimit = 3 * time.Minute  // tempo para o backend marcar a tarefa depois do comando
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07]*\x07|\r`)

type labState struct {
	Status    string `json:"status"`
	Message   string `json:"message"`
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Task      int    `json:"task"`
	Done      bool   `json:"done"`
	Hint      string `json:"hint"`
}

// client assina as requisições como o girus-cli: o token do cluster nunca trafega,
// é só a chave da assinatura. Em um cluster anterior ao token, nada é assinado.
type client struct {
	t      *testing.T
	secret string
	lang   string
}

func kubectl(t *testing.T, args ...string) (string, error) {
	t.Helper()
	out, err := exec.Command("kubectl", append([]string{"--context", "kind-girus"}, args...)...).Output()
	return string(out), err
}

func newClient(t *testing.T, lang string) *client {
	t.Helper()
	c := &client{t: t, lang: lang}
	if out, err := kubectl(t, "-n", "girus", "get", "secret", "girus-api-token", "-o", "jsonpath={.data.token}"); err == nil {
		raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
		c.secret = string(raw)
	}
	return c
}

// localized acrescenta o idioma, que faz parte do caminho assinado
func (c *client) localized(path string) string {
	if c.lang == "" || c.lang == "pt" {
		return path
	}
	if strings.Contains(path, "?") {
		return path + "&lang=" + c.lang
	}
	return path + "?lang=" + c.lang
}

func (c *client) signature(method, target string, body []byte) string {
	if c.secret == "" {
		return ""
	}
	resp, err := http.Get(backend + "/api/v1/session/challenge")
	if err != nil {
		c.t.Fatalf("desafio: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Nonce string `json:"nonce"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Nonce == "" {
		c.t.Fatalf("o backend não deu o desafio (HTTP %d): %v", resp.StatusCode, err)
	}
	sum := sha256.Sum256(body)
	mac := hmac.New(sha256.New, []byte(c.secret))
	mac.Write([]byte("v2\n" + out.Nonce + "\n" + method + "\n" + target + "\n" + hex.EncodeToString(sum[:])))
	return "v2." + out.Nonce + "." + hex.EncodeToString(mac.Sum(nil))
}

func (c *client) call(method, path string, body any) (int, []byte) {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req, _ := http.NewRequest(method, backend+path, bytes.NewReader(payload))
	if signed := c.signature(method, path, payload); signed != "" {
		req.Header.Set("X-Girus-Auth", signed)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (c *client) dial(path string) (*websocket.Conn, int, error) {
	header := http.Header{}
	if signed := c.signature(http.MethodGet, path, nil); signed != "" {
		header.Set("X-Girus-Auth", signed)
	}
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(backend, "http")+path, header)
	code := 0
	if resp != nil {
		code = resp.StatusCode
	}
	return conn, code, err
}

func TestLabs(t *testing.T) {
	entries := strings.Fields(os.Getenv("GIRUS_E2E_LABS"))
	if len(entries) == 0 {
		t.Skip("defina GIRUS_E2E_LABS com itens idioma:laboratório")
	}
	for _, entry := range entries {
		lang, id, ok := strings.Cut(entry, ":")
		if !ok {
			t.Fatalf("item inválido em GIRUS_E2E_LABS: %q", entry)
		}
		t.Run(entry, func(t *testing.T) { runLab(t, lang, id) })
	}
}

func runLab(t *testing.T, lang, id string) {
	c := newClient(t, lang)
	// A API de um cluster com token não responde a quem não assina
	if c.secret != "" {
		resp, err := http.Get(backend + "/api/v1/templates")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("sem assinatura, /api/v1/templates respondeu %d e não 401", resp.StatusCode)
		}
	}

	raw, err := kubectl(t, "-n", "girus", "get", "cm", id+"-lab", "-o", `jsonpath={.data.lab\.yaml}`)
	if err != nil {
		t.Fatalf("laboratório %s não está instalado no cluster: %v", id, err)
	}
	var lab struct {
		Image string `yaml:"image"`
		Tasks []struct {
			Name    string `yaml:"name"`
			Command string `yaml:"command"`
		} `yaml:"tasks"`
	}
	if err := yaml.Unmarshal([]byte(raw), &lab); err != nil || len(lab.Tasks) == 0 {
		t.Fatalf("laboratório %s sem tarefas: %v", id, err)
	}
	t.Logf("%s [%s], imagem %s, %d tarefas", id, lang, lab.Image, len(lab.Tasks))

	if code, _ := c.call(http.MethodDelete, "/api/v1/labs/current", nil); code == http.StatusOK {
		time.Sleep(4 * time.Second)
	}
	if code, body := c.call(http.MethodPost, c.localized("/api/v1/labs"), map[string]string{"templateId": id}); code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("criar o laboratório respondeu %d: %s", code, body)
	}
	t.Cleanup(func() { c.call(http.MethodDelete, "/api/v1/labs/current", nil) })

	var (
		mu     sync.Mutex
		state  labState
		errs   []string
		marks  []string
		live   *websocket.Conn
		output strings.Builder
	)
	started := time.Now()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			conn, _, err := c.dial(c.localized("/ws/cluster"))
			if err != nil {
				time.Sleep(time.Second)
				continue
			}
			mu.Lock()
			live = conn
			mu.Unlock()
			for {
				_, data, err := conn.ReadMessage()
				if err != nil {
					break
				}
				var message struct {
					State *labState `json:"state"`
					Error string    `json:"error"`
					Mark  *struct {
						Kind string `json:"kind"`
						Text string `json:"text"`
					} `json:"mark"`
				}
				if json.Unmarshal(data, &message) != nil {
					continue
				}
				mu.Lock()
				if message.State != nil {
					state = *message.State
				}
				if message.Error != "" {
					errs = append(errs, message.Error)
				}
				if message.Mark != nil && message.Mark.Kind == "task" {
					marks = append(marks, message.Mark.Text)
				}
				mu.Unlock()
			}
			mu.Lock()
			live = nil
			mu.Unlock()
			conn.Close()
			time.Sleep(time.Second)
		}
	}()
	current := func() labState { mu.Lock(); defer mu.Unlock(); return state }
	until := func(limit time.Duration, ok func(labState) bool) bool {
		for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			s := current()
			if s.Status == "error" {
				t.Fatalf("o laboratório entrou em erro: %s", s.Message)
			}
			if ok(s) {
				return true
			}
		}
		return false
	}
	if !until(readyLimit, func(s labState) bool { return s.Status == "ready" }) {
		s := current()
		t.Fatalf("o laboratório não ficou pronto em %s (estado %q, %q)", readyLimit, s.Status, s.Message)
	}
	s := current()
	t.Logf("pronto em %.0fs: pod %s/%s", time.Since(started).Seconds(), s.Namespace, s.Pod)

	terminal, code, err := c.dial("/ws/terminal/" + s.Namespace + "/" + s.Pod)
	if err != nil {
		t.Fatalf("o terminal não abriu: %v (HTTP %d)", err, code)
	}
	defer terminal.Close()
	go func() {
		for {
			_, data, err := terminal.ReadMessage()
			if err != nil {
				return
			}
			mu.Lock()
			output.Write(data)
			mu.Unlock()
		}
	}()
	_ = terminal.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":140,"rows":40}`))
	time.Sleep(2 * time.Second)
	tail := func(lines int) string {
		mu.Lock()
		text := ansi.ReplaceAllString(output.String(), "")
		mu.Unlock()
		all := strings.Split(strings.TrimRight(text, "\n"), "\n")
		if len(all) > lines {
			all = all[len(all)-lines:]
		}
		return strings.Join(all, "\n")
	}

	for i, task := range lab.Tasks {
		if !until(20*time.Second, func(s labState) bool { return s.Task == i }) {
			t.Fatalf("a sessão não chegou à tarefa %d (está na %d)", i+1, current().Task+1)
		}
		// Uma tarefa que se conclui sozinha não ensina nada: precisa estar por fazer
		time.Sleep(2500 * time.Millisecond)
		if current().Done {
			t.Fatalf("tarefa %d (%s): marcada como feita antes de qualquer comando", i+1, task.Name)
		}
		begin := time.Now()
		_ = terminal.WriteMessage(websocket.TextMessage, []byte(strings.TrimRight(task.Command, "\n")+"\r"))
		if !until(settleLimit, func(s labState) bool { return s.Task == i && s.Done }) {
			t.Fatalf("tarefa %d (%s): não foi marcada em %s. Dica na tela: %q\nFim do terminal:\n%s", i+1, task.Name, settleLimit, current().Hint, tail(25))
		}
		t.Logf("tarefa %d/%d feita em %.0fs", i+1, len(lab.Tasks), time.Since(begin).Seconds())
		if i+1 < len(lab.Tasks) {
			mu.Lock()
			if live != nil {
				_ = live.WriteJSON(map[string]string{"action": "next"})
			}
			mu.Unlock()
		}
	}
	time.Sleep(3 * time.Second)

	mu.Lock()
	failures, done := append([]string(nil), errs...), append([]string(nil), marks...)
	mu.Unlock()
	if len(failures) > 0 {
		t.Errorf("a sessão ao vivo relatou erros: %q", failures)
	}
	if len(done) > 0 {
		t.Logf("a sessão escreveu, em %s: %q", lang, done[0])
	}
	if _, progress := c.call(http.MethodGet, "/api/v1/progress", nil); !bytes.Contains(progress, []byte(`"`+id+`"`)) {
		t.Fatalf("o laboratório terminou, mas não está em /api/v1/progress: %.300s", progress)
	}
}
