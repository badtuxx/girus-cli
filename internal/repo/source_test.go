package repo

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlyHTTPSSourcesAreAccepted(t *testing.T) {
	for address, ok := range map[string]bool{
		"https://raw.githubusercontent.com/badtuxx/girus-labs/main": true,
		"file:///tmp/index.yaml":                                    true,
		"http://localhost:8000/labs":                                true,
		"http://127.0.0.1:9/labs":                                   true,
		"http://labs.exemplo.com":                                   false,
		"ftp://labs.exemplo.com":                                    false,
		"labs.exemplo.com":                                          false,
	} {
		if (CheckSource(address) == nil) != ok {
			t.Errorf("CheckSource(%q) aceito = %v", address, !ok)
		}
	}
	if !Official("https://raw.githubusercontent.com/badtuxx/girus-labs/main/labs/x/lab.yaml") || Official("https://raw.githubusercontent.com/badtuxx/girus-labs-falso/main/x") {
		t.Error("repositório oficial reconhecido errado")
	}
}

func TestDownloadChecksDigestAndSize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/grande":
			w.Write([]byte(strings.Repeat("x", maxDownload+10)))
		case "/rebaixa":
			http.Redirect(w, r, "http://labs.exemplo.com/lab.yaml", http.StatusFound)
		default:
			w.Write([]byte("conteudo do lab"))
		}
	}))
	defer server.Close()

	data, err := fetch(server.URL + "/lab.yaml")
	if err != nil || string(data) != "conteudo do lab" {
		t.Fatalf("download: %v %q", err, data)
	}
	const digest = "sha256:6f4fd1c2d2dc2bc6dbbf9d2c0c7f1c0c59c7e0b4d7e7d8d8a0a0e6a3f6b1c1aa"
	if err := verifyDigest(data, digest); err == nil {
		t.Error("aceitou um sha256 que não confere")
	}
	if err := verifyDigest(data, ""); err != nil {
		t.Errorf("sem sha256 no índice não deveria falhar: %v", err)
	}
	if _, err := fetch(server.URL + "/grande"); err == nil {
		t.Error("aceitou arquivo acima do limite")
	}
	if _, err := fetch(server.URL + "/rebaixa"); err == nil {
		t.Error("seguiu um redirecionamento para HTTP externo")
	}
	if _, err := DownloadLabYAML(server.URL+"/lab.yaml", digest); err == nil {
		t.Error("DownloadLabYAML instalaria um lab com sha256 errado")
	}
}
