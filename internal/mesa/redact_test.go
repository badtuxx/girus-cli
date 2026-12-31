package mesa

import (
	"encoding/json"
	"math/rand"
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

// Comandos montados ao acaso com as peças que as regras conhecem: o servidor mascara
// de novo o que o cliente já mascarou, e os dois precisam guardar o mesmo texto.
func TestRedactTwiceChangesNothingOnRandomCommands(t *testing.T) {
	pieces := []string{
		"curl", "docker", "login", "mysql", "mongosh", "redis-cli", "sshpass", "openssl", "passwd", "unzip", "ssh-keygen", "echo", "printf", "export", "git", "config", "kubectl", "aws", "configure", "set",
		"-u", "-p", "-a", "-P", "-N", "-H", "-d", "-e", "--user", "--user=", "--password", "--password=", "--token", "--pass", "--secret", "--password-stdin", "user.name",
		"SENHA=", "DB_PASSWORD=", "TOKEN:", "API_KEY=", "KEY=", "password:", `"password":`, "senha=", "Authorization:", "Cookie:", "?key=", "&token=",
		"abc", "S3nha!", "admin:Senha9", "1000:1000", "fulano@exemplo.com", "git@github.com:org/repo.git", "https://u:p@host/x", "/home/maria/x", "123.456.789-09",
		`"a b"`, `'c d'`, `"x"`, `'y'`, `"`, `'`, "$X", "${Y}", "$(cat s)", "***", "AKIAABCDEFGHIJKLMNOP", "dGhpc0lzQVZlcnlMb25nVG9rZW4xMjM0NTY3ODkw",
		"|", ";", "&&", ",", "{", "}", "(", ")", "=", ":", "base64", "chpasswd", "sudo -S", "ping", "loja",
		"vault", "useradd", "usermod", "smbclient", "tee", "-U", "-method=userpass", "fulano%Senha9", "username=fulano", ">", ">>", ".env", "senha.txt", "/run/secrets/db", "notas.txt",
	}
	glue := []string{" ", " ", " ", "", ""}
	random := rand.New(rand.NewSource(20261230))
	failures := 0
	for i := 0; i < 40000 && failures < 8; i++ {
		var command strings.Builder
		for n := 2 + random.Intn(9); n > 0; n-- {
			command.WriteString(pieces[random.Intn(len(pieces))])
			command.WriteString(glue[random.Intn(len(glue))])
		}
		once := Redact(command.String())
		if twice := Redact(once); twice != once {
			failures++
			t.Errorf("mascarar duas vezes muda o resultado:\n  comando  %q\n  uma vez  %q\n  duas     %q", command.String(), once, twice)
		}
	}
}

// Estes três só chegam ao resultado final com mais de uma volta das regras: o que
// uma volta mascara muda o que a seguinte enxerga. Sem o laço de Redact, o servidor,
// que mascara de novo, guardaria um texto diferente do que o cliente enviou.
func TestRedactNeedsMoreThanOnePass(t *testing.T) {
	for _, command := range []string{
		"login KEY=| -p abc=| ",
		"redis-cli KEY=| -a ?key=S3nha",
		"admin:Senha9@echo KEY=| | passwd ",
	} {
		once, final := redactOnce(command), Redact(command)
		if once == final {
			t.Errorf("%q: uma volta já basta (%q); o caso não testa mais o laço", command, once)
		}
		if again := Redact(final); again != final {
			t.Errorf("%q: mascarar de novo mudou %q para %q", command, final, again)
		}
	}
}
