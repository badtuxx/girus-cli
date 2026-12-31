package k8s

import (
	"strings"
	"testing"
)

func TestPortForwardBindAddress(t *testing.T) {
	cases := []struct {
		env, want string
		wantErr   bool
	}{
		{"", "localhost", false},
		{"localhost", "localhost", false},
		{"192.168.0.10", "localhost,192.168.0.10", false},
		{"0.0.0.0", "0.0.0.0", false},
		{"::1", "localhost,::1", false},
		{"1.2.3.4; touch /tmp/x", "", true},
		{"fe80::1%$(id)", "", true},
		{"meu-host", "", true},
	}
	for _, c := range cases {
		t.Setenv("GIRUS_BIND_ADDRESS", c.env)
		got, err := portForwardBindAddress()
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%q: got %q, err %v", c.env, got, err)
		}
	}
}

func TestPortForwardCommandUsesAddress(t *testing.T) {
	cmd := portForwardCommand("girus", "girus-backend", "8080:8080", "localhost")
	if !strings.Contains(cmd, "--address localhost ") || strings.Contains(cmd, "0.0.0.0") {
		t.Errorf("comando inesperado: %s", cmd)
	}
}

// O port-forward vai sempre para o cluster do Girus: com outro contexto atual no
// kubectl, ele abriria as portas para o cluster errado.
func TestPortForwardCommandIsPinnedToTheGirusCluster(t *testing.T) {
	cmd := portForwardCommand("girus", "girus-frontend", "8000:80", "localhost")
	if !strings.HasPrefix(cmd, "kubectl --context "+Context+" port-forward ") {
		t.Errorf("comando sem o contexto do Girus: %s", cmd)
	}
}
