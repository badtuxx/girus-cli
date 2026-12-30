package mesa

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Os casos em testdata/redact_vectors.json são compartilhados com o backend do Girus
// e com a MESA: as três implementações precisam dar a mesma saída.
func TestRedactVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/redact_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct{ In, Out string }
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 70 {
		t.Fatalf("só %d casos: o arquivo foi truncado?", len(vectors))
	}
	for _, v := range vectors {
		if got := Redact(v.In); got != v.Out {
			t.Errorf("Redact(%q)\n   = %q\nquero %q", v.In, got, v.Out)
		}
		// Mascarar de novo não pode mudar nada: o servidor repete o mascaramento
		if again := Redact(v.Out); again != v.Out {
			t.Errorf("mascarar duas vezes muda o resultado: %q vira %q", v.Out, again)
		}
	}
}

func TestRedactNeverLeaksTheseSecrets(t *testing.T) {
	for _, secret := range []string{"giropops123", "SenhaSecreta123", "S3nha123", "MinhaSenha1", "Abc12345", "abc123def456", "Sup3rS3cret", "123.456.789-09", "Maria da Silva", "fulano@exemplo.com"} {
		raw, _ := os.ReadFile("testdata/redact_vectors.json")
		var vectors []struct{ In, Out string }
		_ = json.Unmarshal(raw, &vectors)
		for _, v := range vectors {
			if strings.Contains(v.In, secret) && strings.Contains(Redact(v.In), secret) {
				t.Errorf("%q passou em %q", secret, v.In)
			}
		}
	}
}
