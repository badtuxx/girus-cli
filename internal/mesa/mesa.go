// Package mesa liga o Girus à conta do aluno na MESA, pelo fluxo de autorização de
// dispositivo do OAuth 2.0 (RFC 8628). O contrato está em docs/login-mesa.md.
package mesa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
	ErrLoggedOut = errors.New("nenhuma conta da MESA ligada")
	// ErrDenied indica que o aluno negou o pedido na MESA
	ErrDenied = errors.New("pedido negado na MESA")
	// ErrExpired indica que o código venceu antes de ser confirmado
	ErrExpired = errors.New("o código venceu")
	// ErrUnavailable indica que o login ainda não está disponível na MESA
	ErrUnavailable = errors.New("o login pelo girus ainda não está disponível na MESA")

	httpClient = &http.Client{Timeout: 15 * time.Second}
	safeURL    = regexp.MustCompile(`^[A-Za-z0-9\-._~/?=:%@]+$`)
)

// Device é o pedido de login aguardando o aluno confirmar
type Device struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	CompleteURI     string `json:"verification_uri_complete"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// Profile é a parte pública do perfil do aluno
type Profile struct {
	Nick       string `json:"nick"`
	Name       string `json:"name"`
	Tier       string `json:"tier"`
	XP         int64  `json:"xp"`
	ProfileURL string `json:"profile_url"`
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
		return "", fmt.Errorf("GIRUS_MESA_URL precisa ser um endereço https: %q", raw)
	}
	return raw, nil
}

// trusted diz se o endereço é HTTPS, ou HTTP da própria máquina
func trusted(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || !safeURL.MatchString(raw) {
		return false
	}
	if parsed.Scheme == "https" {
		return true
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	return parsed.Scheme == "http" && (host == "localhost" || (ip != nil && ip.IsLoopback()))
}

type apiError struct {
	Error string `json:"error"`
}

func call(ctx context.Context, method, base, path, token string, body, into any) (int, string, error) {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, "", err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, payload)
	if err != nil {
		return 0, "", err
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
		return 0, "", errors.New("não foi possível falar com a MESA. Confira a conexão com a internet")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, "", err
	}
	if resp.StatusCode >= 300 {
		var failure apiError
		_ = json.Unmarshal(raw, &failure)
		return resp.StatusCode, failure.Error, nil
	}
	if into != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, into); err != nil {
			return resp.StatusCode, "", errors.New("a MESA respondeu em um formato inesperado")
		}
	}
	return resp.StatusCode, "", nil
}

func unexpected(status int, code string) error {
	switch {
	case status == http.StatusUnauthorized:
		return ErrLoggedOut
	case status == http.StatusNotFound:
		return ErrUnavailable
	case code == "practice_limit":
		return errors.New("o seu perfil chegou ao limite de laboratórios registrados")
	case status == http.StatusTooManyRequests:
		return errors.New("muitas tentativas. Espere um minuto e tente de novo")
	}
	return fmt.Errorf("a MESA recusou o pedido (HTTP %d %s)", status, code)
}

// Start pede um código de login
func Start(ctx context.Context, version string) (string, Device, error) {
	base, err := BaseURL()
	if err != nil {
		return "", Device{}, err
	}
	var device Device
	name := fmt.Sprintf("girus-cli %s (%s)", version, runtime.GOOS)
	status, code, err := call(ctx, http.MethodPost, base, "/girus/device/code", "", map[string]string{"client_id": clientID, "device_name": name}, &device)
	if err != nil {
		return "", Device{}, err
	}
	if status != http.StatusOK {
		return "", Device{}, unexpected(status, code)
	}
	// O endereço vai para o navegador e, no Windows, passa pelo cmd: só o que é seguro
	if device.DeviceCode == "" || device.UserCode == "" || !trusted(device.VerificationURI) || (device.CompleteURI != "" && !trusted(device.CompleteURI)) {
		return "", Device{}, errors.New("a MESA respondeu com um pedido de login inválido")
	}
	if device.Interval < 1 {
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
		status, code, err := call(ctx, http.MethodPost, base, "/girus/device/token", "", map[string]string{"client_id": clientID, "device_code": device.DeviceCode}, &granted)
		if err != nil {
			continue // queda de rede no meio da espera: tenta de novo até o código vencer
		}
		switch {
		case status == http.StatusOK && granted.AccessToken != "":
			return granted.AccessToken, nil
		case code == "authorization_pending":
		case code == "slow_down":
			interval += 5 * time.Second
		case code == "access_denied":
			return "", ErrDenied
		case code == "expired_token":
			return "", ErrExpired
		default:
			return "", unexpected(status, code)
		}
	}
	return "", ErrExpired
}

// Me lê o perfil público do aluno
func (s *Session) Me(ctx context.Context) (Profile, error) {
	var profile Profile
	status, code, err := call(ctx, http.MethodGet, s.URL, "/girus/me", s.Token, nil, &profile)
	if err != nil {
		return profile, err
	}
	if status != http.StatusOK {
		return profile, unexpected(status, code)
	}
	// Quem ainda não escolheu um nick na MESA aparece pelo nome público
	if profile.Nick == "" {
		profile.Nick = profile.Name
	}
	if profile.Nick == "" {
		profile.Nick = "Aluno da LINUXtips"
	}
	if profile.ProfileURL != "" && !trusted(profile.ProfileURL) {
		profile.ProfileURL = ""
	}
	if profile.SettingsURL != "" && !trusted(profile.SettingsURL) {
		profile.SettingsURL = ""
	}
	return profile, nil
}

// Send registra na MESA os laboratórios ainda não enviados e devolve quantos foram
func (s *Session) Send(ctx context.Context, labs []Practice) (int, error) {
	var pending []Practice
	for _, lab := range labs {
		if !s.Sent[lab.Name+"|"+lab.CompletedAt] {
			pending = append(pending, lab)
		}
	}
	sent := 0
	for len(pending) > 0 {
		batch := pending[:min(batchSize, len(pending))]
		status, code, err := call(ctx, http.MethodPost, s.URL, "/girus/practice", s.Token, map[string][]Practice{"labs": batch}, nil)
		if err != nil {
			return sent, err
		}
		if status != http.StatusOK {
			return sent, unexpected(status, code)
		}
		if s.Sent == nil {
			s.Sent = map[string]bool{}
		}
		for _, lab := range batch {
			s.Sent[lab.Name+"|"+lab.CompletedAt] = true
		}
		sent += len(batch)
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
