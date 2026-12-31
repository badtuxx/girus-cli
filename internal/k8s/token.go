package k8s

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"
)

// O token do cluster é o segredo que só o dono do cluster tem. Ele mora em um Secret,
// e quem alcança o Secret é quem tem o kubeconfig. O backend o recebe na variável
// GIRUS_API_TOKEN e passa a exigir a prova dele em todas as chamadas; o girus-cli o lê
// daqui para assinar as suas. O token nunca trafega: é só a chave das assinaturas.
// Sem o Secret (cluster criado por um girus-cli anterior), o token é vazio e nada muda.
const (
	TokenNamespace = "girus"
	TokenSecret    = "girus-api-token"
	TokenKey       = "token"
	TokenEnv       = "GIRUS_API_TOKEN"

	tokenTimeout = 5 * time.Second
	// Por quanto tempo vale a resposta "este cluster não tem token"
	tokenMissingTTL = 10 * time.Second
)

var tokenCache struct {
	sync.Mutex
	value  string
	loaded time.Time
}

// TokenEnvVar é a variável do backend que traz o token do Secret. O Secret é opcional:
// sem ele o backend sobe e responde sem autenticação, como nos clusters antigos.
func TokenEnvVar() corev1.EnvVar {
	return corev1.EnvVar{
		Name: TokenEnv,
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: TokenSecret},
				Key:                  TokenKey,
				Optional:             ptr.To(true),
			},
		},
	}
}

// NewAPIToken sorteia um token: 32 bytes, em base64 próprio para endereços e sem preenchimento
func NewAPIToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// kubectlInput roda o kubectl entregando o manifesto pela entrada padrão. O token
// nunca vai na linha de comando: outros usuários da máquina veem os argumentos dos
// processos.
func kubectlInput(ctx context.Context, input []byte, args ...string) (string, error) {
	cmd := KubectlContext(ctx, args...)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.String(), err
}

func readAPIToken(ctx context.Context) (string, error) {
	cmd := KubectlContext(ctx, "get", "secret", TokenSecret, "-n", TokenNamespace, "--ignore-not-found", "-o", "jsonpath={.data."+TokenKey+"}")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf(common.Tr("não foi possível ler o Secret %s"), TokenSecret)
	}
	encoded := strings.TrimSpace(string(out))
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf(common.Tr("o Secret %s não está em base64"), TokenSecret)
	}
	return strings.TrimSpace(string(raw)), nil
}

func rememberAPIToken(token string) {
	tokenCache.Lock()
	defer tokenCache.Unlock()
	tokenCache.value, tokenCache.loaded = token, time.Now()
}

// EnsureAPIToken cria o Secret com o token do cluster, se ele ainda não existir.
// Roda antes de aplicar o manifesto do Girus, para o backend já subir exigindo o token.
func EnsureAPIToken() error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*tokenTimeout)
	defer cancel()

	if token, err := readAPIToken(ctx); err == nil && token != "" {
		rememberAPIToken(token)
		return nil
	}

	namespace, _ := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": TokenNamespace},
	})
	if stderr, err := kubectlInput(ctx, namespace, "apply", "-f", "-"); err != nil {
		return fmt.Errorf(common.Tr("não foi possível criar o namespace %s: %v %s"), TokenNamespace, err, strings.TrimSpace(stderr))
	}

	token, err := NewAPIToken()
	if err != nil {
		return fmt.Errorf(common.Tr("não foi possível sortear o token do cluster: %v"), err)
	}
	// create, e não apply: o apply guardaria uma cópia do token em uma anotação do Secret
	secret, _ := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
		"metadata":   map[string]any{"name": TokenSecret, "namespace": TokenNamespace, "labels": map[string]string{"app": "girus"}},
		"stringData": map[string]string{TokenKey: token},
	})
	if stderr, err := kubectlInput(ctx, secret, "create", "-f", "-"); err != nil {
		if !strings.Contains(stderr, "AlreadyExists") {
			// A mensagem do kubectl não devia trazer o token, mas ela vai para a tela
			for _, hidden := range []string{token, base64.StdEncoding.EncodeToString([]byte(token))} {
				stderr = strings.ReplaceAll(stderr, hidden, "***")
			}
			return fmt.Errorf(common.Tr("não foi possível criar o Secret %s: %v %s"), TokenSecret, err, strings.TrimSpace(stderr))
		}
		// Outro processo criou primeiro: vale o que ficou no cluster
		token, err = readAPIToken(ctx)
		if err != nil || token == "" {
			return fmt.Errorf(common.Tr("o Secret %s existe, mas não foi possível ler o token"), TokenSecret)
		}
	}
	rememberAPIToken(token)
	return nil
}

// APIToken devolve o token deste cluster, ou vazio quando ele não tem um ou não foi
// possível ler. O resultado fica em memória até o fim da execução; a falta de token é
// conferida de novo depois de alguns segundos, para quem deixa o painel aberto.
func APIToken() string {
	tokenCache.Lock()
	defer tokenCache.Unlock()
	if !tokenCache.loaded.IsZero() && (tokenCache.value != "" || time.Since(tokenCache.loaded) < tokenMissingTTL) {
		return tokenCache.value
	}
	ctx, cancel := context.WithTimeout(context.Background(), tokenTimeout)
	defer cancel()
	token, _ := readAPIToken(ctx)
	tokenCache.value, tokenCache.loaded = token, time.Now()
	return token
}

// ForgetAPIToken faz a próxima chamada ler o Secret de novo. É para quando o backend
// recusa o token guardado: o cluster pode ter sido recriado com o painel aberto.
func ForgetAPIToken() {
	tokenCache.Lock()
	defer tokenCache.Unlock()
	tokenCache.value, tokenCache.loaded = "", time.Time{}
}
