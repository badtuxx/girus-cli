package repo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func newTestManager(t *testing.T, version string) *LabManager {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("/index.yaml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "labs:\n  - id: lab-a\n    version: %q\n    url: %s/lab.yaml\n", version, server.URL)
	})
	mux.HandleFunc("/lab.yaml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "kind: ConfigMap\n")
	})
	rm := &RepositoryManager{repos: map[string]Repository{"r": {Name: "r", URL: server.URL}}}
	return &LabManager{repoManager: rm, cachePath: t.TempDir()}
}

func TestDownloadLabReturnsFile(t *testing.T) {
	path, err := newTestManager(t, "1.0.0").DownloadLab("r", "lab-a", "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "kind: ConfigMap\n" {
		t.Errorf("conteúdo %q, err %v", data, err)
	}
}

func TestDownloadLabRejectsPathTraversal(t *testing.T) {
	if path, err := newTestManager(t, "../../fora").DownloadLab("r", "lab-a", ""); err == nil {
		t.Errorf("deveria recusar, gravou em %s", path)
	}
}
