// Package mesa liga o Girus à conta do aluno na MESA, pelo fluxo de autorização de
// dispositivo do OAuth 2.0 (RFC 8628). O contrato está em docs/login-mesa.md.
package mesa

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
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultURL = "https://api-mesa.linuxtips.io/auth"
	clientID   = "girus-cli"
	batchSize  = 50
)

var (
	// ErrLoggedOut indica que não há conta ligada, ou que o token deixou de valer
	ErrLoggedOut = errors.New(common.Tr("nenhuma conta da MESA ligada"))
	// ErrDenied indica que o aluno negou o pedido na MESA
	ErrDenied = errors.New(common.Tr("pedido negado na MESA"))
	// ErrExpired indica que o código venceu antes de ser confirmado
	ErrExpired = errors.New(common.Tr("o código venceu"))
	// ErrUnavailable indica que o login ainda não está disponível na MESA
	ErrUnavailable = errors.New(common.Tr("o login pelo girus ainda não está disponível na MESA"))

	// O token nunca segue um redirecionamento: a resposta 3xx é tratada como erro,
	// e o cabeçalho Authorization não chega a outro endereço nem a HTTP.
	httpClient = &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	safeURL   = regexp.MustCompile(`^[A-Za-z0-9\-._~/?=:%@]+$`)
	badEscape = regexp.MustCompile(`%(?:[^0-9A-Fa-f]|.[^0-9A-Fa-f]|.?$)`)
	userCode  = regexp.MustCompile(`^[A-Z0-9]{2,8}(?:-[A-Z0-9]{2,8}){0,3}$`)
)

// Clean tira de um texto vindo do servidor o que poderia comandar o terminal
func Clean(text string, limit int) string { return common.Clean(text, limit) }

// Device é o pedido de login aguardando o aluno confirmar
type Device struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	CompleteURI     string `json:"verification_uri_complete"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// Profile é o que a MESA informa da conta ligada: a parte pública do perfil e, se a
// conta autorizou, o nome mesmo com o perfil privado
type Profile struct {
	Nick       string `json:"nick"`
	Name       string `json:"name"`
	Tier       string `json:"tier"`
	XP         int64  `json:"xp"`
	ProfileURL string `json:"profile_url"`
	// ProfilePublic diz se o perfil é público. Nulo: a MESA não informou.
	ProfilePublic *bool `json:"profile_public,omitempty"`
	// Unnamed diz que a MESA não informou nome nem apelido: Nick traz só um rótulo,
	// que não identifica ninguém. Quem preenche é o Me, nunca o servidor.
	Unnamed bool `json:"unnamed,omitempty"`
	// NextTier e NextTierXP dizem o próximo nível e quanto XP ele pede, se houver
	NextTier   string `json:"next_tier"`
	NextTierXP int64  `json:"next_tier_xp"`
	// Sharing é o que a conta autorizou compartilhar; SettingsURL é onde isso muda
	Sharing     Sharing `json:"sharing"`
	SettingsURL string  `json:"settings_url"`
}

// Practice é um laboratório concluído na máquina do aluno
type Practice struct {
	Name            string `json:"name"`
	Title           string `json:"title"`
	Category        string `json:"category"`
	CompletedAt     string `json:"completed_at"`
	DurationSeconds int64  `json:"duration_seconds"`
	Tasks           int    `json:"tasks"`
	Hints           int    `json:"hints"`
}

// BaseURL devolve o endereço da MESA. Só aceita HTTPS, para o token nunca viajar em
// texto puro; HTTP vale apenas para a própria máquina, em testes.
func BaseURL() (string, error) {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv("GIRUS_MESA_URL")), "/")
	if raw == "" {
		return defaultURL, nil
	}
	if !trusted(raw) {
		return "", fmt.Errorf(common.Tr("GIRUS_MESA_URL precisa ser um endereço https: %q"), raw)
	}
	return raw, nil
}

// trusted diz se o endereço é HTTPS, ou HTTP da própria máquina
func trusted(raw string) bool {
	parsed, err := url.Parse(raw)
	// Um % que não é escape viraria expansão de variável em alguns shells
	if err != nil || parsed.Host == "" || parsed.User != nil || !safeURL.MatchString(raw) || badEscape.MatchString(raw) {
		return false
	}
	if parsed.Scheme == "https" {
		return true
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	return parsed.Scheme == "http" && (host == "localhost" || (ip != nil && ip.IsLoopback()))
}

// Official diz se o endereço em uso é o da MESA, sem troca por GIRUS_MESA_URL
func Official(base string) bool { return base == defaultURL }

// sameSite diz se o endereço que o navegador vai abrir é da mesma MESA que emitiu o
// pedido: o mesmo host, ou os dois dentro de linuxtips.io. Sem isso, um servidor
// trocado mandaria o aluno confirmar o login em uma página de outra pessoa.
func sameSite(base, address string) bool {
	if !trusted(address) {
		return false
	}
	a, errA := url.Parse(base)
	b, errB := url.Parse(address)
	if errA != nil || errB != nil {
		return false
	}
	official := func(host string) bool { return host == "linuxtips.io" || strings.HasSuffix(host, ".linuxtips.io") }
	return strings.EqualFold(a.Hostname(), b.Hostname()) || (official(a.Hostname()) && official(b.Hostname()))
}

type apiError struct {
	Error string `json:"error"`
}

// retryAfter lê o cabeçalho Retry-After: segundos, ou uma data. Zero: sem valor útil.
func retryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	var wait time.Duration
	if seconds, err := strconv.ParseInt(header, 10, 64); err == nil {
		// Antes de multiplicar: um número enorme não pode dar a volta e virar pouco
		if seconds > 86400 {
			seconds = 86400
		}
		wait = time.Duration(seconds) * time.Second
	} else if when, err := http.ParseTime(header); err == nil {
		wait = when.Sub(now)
	}
	// O servidor não manda o terminal esperar mais de um dia
	if wait <= 0 {
		return 0
	}
	return min(wait, 24*time.Hour)
}

// call faz o pedido e devolve o status e o código de erro
func call(ctx context.Context, method, base, path, token string, body, into any) (int, string, error) {
	status, code, _, err := callWait(ctx, method, base, path, token, body, into)
	return status, code, err
}

// callWait faz o pedido e devolve também quanto tempo a MESA pediu para esperar
// (Retry-After), ou zero
func callWait(ctx context.Context, method, base, path, token string, body, into any) (int, string, time.Duration, error) {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, "", 0, err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, payload)
	if err != nil {
		return 0, "", 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", clientID)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, "", 0, errors.New(common.Tr("não foi possível falar com a MESA. Confira a conexão com a internet"))
	}
	defer resp.Body.Close()
	wait := retryAfter(resp.Header.Get("Retry-After"), time.Now())
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, "", wait, err
	}
	if resp.StatusCode >= 300 {
		var failure apiError
		_ = json.Unmarshal(raw, &failure)
		return resp.StatusCode, Clean(failure.Error, 60), wait, nil
	}
	if into != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, into); err != nil {
			return resp.StatusCode, "", wait, errors.New(common.Tr("a MESA respondeu em um formato inesperado"))
		}
	}
	return resp.StatusCode, "", wait, nil
}

// tooMany monta a mensagem de muitas tentativas com o tempo que a MESA informou
func tooMany(wait time.Duration) error {
	switch {
	case wait <= 0:
		return errors.New(common.Tr("muitas tentativas. Espere alguns minutos e tente de novo"))
	case wait < 90*time.Second:
		if seconds := int(wait.Round(time.Second) / time.Second); seconds < 60 {
			return fmt.Errorf(common.Tr("muitas tentativas. Espere %d segundos e tente de novo"), max(seconds, 1))
		}
		return errors.New(common.Tr("muitas tentativas. Espere 1 minuto e tente de novo"))
	case wait < 90*time.Minute:
		// Para cima: mandar esperar menos do que o servidor pediu só gera outra recusa
		return fmt.Errorf(common.Tr("muitas tentativas. Espere %d minutos e tente de novo"), int((wait+time.Minute-time.Second)/time.Minute))
	}
	return fmt.Errorf(common.Tr("muitas tentativas. Espere %d horas e tente de novo"), int((wait+time.Hour-time.Second)/time.Hour))
}

// unexpected traduz uma recusa da MESA. wait é o Retry-After da resposta, quando há.
func unexpected(status int, code string, wait ...time.Duration) error {
	switch {
	case status == http.StatusUnauthorized:
		return ErrLoggedOut
	case status == http.StatusNotFound:
		return ErrUnavailable
	case code == "practice_limit":
		return errors.New(common.Tr("o seu perfil chegou ao limite de laboratórios registrados"))
	case status == http.StatusTooManyRequests:
		if len(wait) > 0 {
			return tooMany(wait[0])
		}
		return tooMany(0)
	}
	return fmt.Errorf(common.Tr("a MESA recusou o pedido (HTTP %d %s)"), status, code)
}

// Start pede um código de login
func Start(ctx context.Context, version string) (string, Device, error) {
	base, err := BaseURL()
	if err != nil {
		return "", Device{}, err
	}
	var device Device
	name := fmt.Sprintf("girus-cli %s (%s)", version, runtime.GOOS)
	status, code, wait, err := callWait(ctx, http.MethodPost, base, "/girus/device/code", "", map[string]string{"client_id": clientID, "device_name": name}, &device)
	if err != nil {
		return "", Device{}, err
	}
	if status != http.StatusOK {
		return "", Device{}, unexpected(status, code, wait)
	}
	// O código vai para a tela e os endereços para o navegador: só o formato esperado,
	// e só endereços da mesma MESA que respondeu
	if device.DeviceCode == "" || !userCode.MatchString(device.UserCode) || !sameSite(base, device.VerificationURI) || (device.CompleteURI != "" && !sameSite(base, device.CompleteURI)) {
		return "", Device{}, errors.New(common.Tr("a MESA respondeu com um pedido de login inválido"))
	}
	if device.Interval < 1 || device.Interval > 60 {
		device.Interval = 5
	}
	if device.ExpiresIn < 1 || device.ExpiresIn > 1800 {
		device.ExpiresIn = 600
	}
	return base, device, nil
}

// Wait espera o aluno confirmar o código na MESA e devolve o token
func Wait(ctx context.Context, base string, device Device) (string, error) {
	interval := time.Duration(device.Interval) * time.Second
	deadline := time.Now().Add(time.Duration(device.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(interval):
		}
		var granted struct {
			AccessToken string `json:"access_token"`
		}
		status, code, wait, err := callWait(ctx, http.MethodPost, base, "/girus/device/token", "", map[string]string{"client_id": clientID, "device_code": device.DeviceCode}, &granted)
		if err != nil {
			continue // queda de rede no meio da espera: tenta de novo até o código vencer
		}
		switch {
		case status == http.StatusOK && granted.AccessToken != "":
			return granted.AccessToken, nil
		case code == "authorization_pending":
		case code == "slow_down":
			interval = min(interval+5*time.Second, time.Minute)
		case code == "access_denied":
			return "", ErrDenied
		case code == "expired_token":
			return "", ErrExpired
		default:
			return "", unexpected(status, code, wait)
		}
	}
	return "", ErrExpired
}

// Me lê o perfil público do aluno
func (s *Session) Me(ctx context.Context) (Profile, error) {
	var profile Profile
	status, code, wait, err := callWait(ctx, http.MethodGet, s.URL, "/girus/me", s.Token, nil, &profile)
	if err != nil {
		return profile, err
	}
	if status != http.StatusOK {
		return profile, unexpected(status, code, wait)
	}
	profile.Nick, profile.Name, profile.Tier, profile.NextTier = Clean(profile.Nick, 60), Clean(profile.Name, 80), Clean(profile.Tier, 40), Clean(profile.NextTier, 40)
	// Quem ainda não escolheu um nick na MESA aparece pelo nome do perfil
	if profile.Nick == "" {
		profile.Nick = profile.Name
	}
	// Sem nome nem apelido (perfil privado sem a autorização de mostrar o nome), o
	// terminal não inventa um nome: mostra um rótulo que diz isso, e quem pergunta
	// "É a sua conta?" sabe que não tem como identificar por ele.
	profile.Unnamed = profile.Nick == ""
	if profile.Unnamed {
		profile.Nick = common.Tr("[nome não informado pela MESA]")
	}
	if profile.ProfileURL != "" && !sameSite(s.URL, profile.ProfileURL) {
		profile.ProfileURL = ""
	}
	if profile.SettingsURL != "" && !sameSite(s.URL, profile.SettingsURL) {
		profile.SettingsURL = ""
	}
	return profile, nil
}

// Send registra na MESA os laboratórios ainda não enviados e devolve quantos ela
// aceitou. O que ela recusa (fora do formato, ou concluído antes de o aluno apagar a
// prática na conta) não é reenviado.
func (s *Session) Send(ctx context.Context, labs []Practice) (int, error) {
	var pending []Practice
	current := make(map[string]bool, len(labs))
	for _, lab := range labs {
		current[lab.Name+"|"+lab.CompletedAt] = true
		if !s.Sent[lab.Name+"|"+lab.CompletedAt] {
			pending = append(pending, lab)
		}
	}
	s.prune(current)
	sent := 0
	s.Refused = 0
	for len(pending) > 0 {
		batch := pending[:min(batchSize, len(pending))]
		// Sem o campo na resposta (MESA antiga), vale o lote inteiro
		answer := struct {
			Accepted *int `json:"accepted"`
		}{}
		status, code, wait, err := callWait(ctx, http.MethodPost, s.URL, "/girus/practice", s.Token, map[string][]Practice{"labs": batch}, &answer)
		if err != nil {
			return sent, err
		}
		if status != http.StatusOK {
			return sent, unexpected(status, code, wait)
		}
		accepted := len(batch)
		if answer.Accepted != nil && *answer.Accepted >= 0 && *answer.Accepted < accepted {
			accepted = *answer.Accepted
		}
		if s.Sent == nil {
			s.Sent = map[string]bool{}
		}
		for _, lab := range batch {
			s.Sent[lab.Name+"|"+lab.CompletedAt] = true
		}
		sent += accepted
		s.Refused += len(batch) - accepted
		pending = pending[len(batch):]
		if err := s.Save(); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// Revoke invalida o token na MESA
func (s *Session) Revoke(ctx context.Context) error {
	status, code, err := call(ctx, http.MethodPost, s.URL, "/girus/device/revoke", s.Token, nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusUnauthorized {
		return unexpected(status, code)
	}
	return nil
}

// Session é a conta ligada, guardada só na máquina do aluno
type Session struct {
	URL     string          `json:"url"`
	Token   string          `json:"token"`
	Profile Profile         `json:"profile"`
	Sent    map[string]bool `json:"sent,omitempty"`
	// Confirmed diz que o aluno viu a conta ligada e confirmou que é a dele. Sem isso
	// nada é enviado: quem viu o código na tela poderia ter confirmado com outra conta.
	Confirmed bool `json:"confirmed,omitempty"`
	// Refused é quantos laboratórios do último Send a MESA não aceitou. Não vai para o disco.
	Refused int `json:"-"`
	// NoCommands é a recusa local: com ela, este computador nunca envia comandos
	// digitados, qualquer que seja a autorização gravada na conta.
	NoCommands bool `json:"no_commands,omitempty"`
}

func path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".girus", "mesa.json"), nil
}

// Load devolve a conta ligada. O token só vale para o endereço que o emitiu: trocar
// GIRUS_MESA_URL não faz o girus mandá-lo para outro lugar.
func Load() (*Session, error) {
	file, err := path()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrLoggedOut
	}
	if err != nil {
		return nil, err
	}
	var session Session
	base, err := BaseURL()
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &session) != nil || session.Token == "" || session.URL != base {
		return nil, ErrLoggedOut
	}
	return &session, nil
}

// Stored devolve a conta que está no disco, mesmo que seja de outro endereço da
// MESA que o atual. Serve para o logout revogar e apagar um token que ficou para trás.
func Stored() (*Session, error) {
	file, err := path()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrLoggedOut
	}
	if err != nil {
		return nil, err
	}
	var session Session
	if json.Unmarshal(raw, &session) != nil || session.Token == "" || !trusted(session.URL) {
		return nil, ErrLoggedOut
	}
	return &session, nil
}

// prune esquece os envios de laboratórios que o Girus já não guarda, para o arquivo
// não crescer para sempre nem virar um histórico de tudo o que o aluno já fez
func (s *Session) prune(current map[string]bool) {
	for key := range s.Sent {
		if !strings.HasPrefix(key, "tentativa|") && !current[key] {
			delete(s.Sent, key)
		}
	}
}

// Save grava a conta com acesso só para o dono do arquivo
func (s *Session) Save() error {
	file, err := path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	// Arquivo novo e rename: o token nunca fica em um arquivo com permissão aberta
	temp, err := os.CreateTemp(filepath.Dir(file), ".mesa-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		temp.Close()
		return err
	}
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), file)
}

// Forget apaga a conta da máquina
func Forget() error {
	file, err := path()
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
