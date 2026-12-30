package lab

import "testing"

func TestLabIdentity(t *testing.T) {
	manifest := "kind: ConfigMap\ndata:\n  lab.yaml: |\n    name: linux-x\n    title: \"Linux: X\"\n"
	if id, title := labIdentity([]byte(manifest)); id != "linux-x" || title != "Linux: X" {
		t.Errorf("got %q, %q", id, title)
	}
	if id, title := labIdentity([]byte("a: [")); id != "" || title != "" {
		t.Errorf("manifesto inválido: got %q, %q", id, title)
	}
}
