package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodPackage = `apiVersion: v1
kind: ConfigMap
metadata:
  name: projeto-giropops-status
  namespace: girus
  labels:
    app: girus-project
  annotations:
    alguem: não vai junto
data:
  project.yaml: |
    kind: girus-project
    contract: 1
    project: {slug: giropops-status, title: "Giropops Status", training: "", version: 1}
    chapters:
      - id: fase-3-cap-01
        title: "Primeiro container"
        verify:
          image: linuxtips/girus-docker-lab:1.0
          privileged: true
          timeout: 480
          script: fase-3-cap-01.sh
          network: required
          include: [compartilhado]
        requires: {cpu: 2, memory: 2Gi, disk: 5Gi}
        checks: [dockerfile, from_tag]
  fase-3-cap-01.sh: |
    mesa_file dockerfile Dockerfile
    test 1 -lt 2 && echo "<ação>"
`

func TestParseAndRewrite(t *testing.T) {
	pack, err := Parse([]byte(goodPackage))
	if err != nil {
		t.Fatal(err)
	}
	chapter, ok := pack.Chapter("fase-3-cap-01")
	if !ok || pack.Slug != "giropops-status" || !chapter.Privileged || chapter.Requires.CPU != "2" || chapter.Requires.Memory != "2Gi" {
		t.Fatalf("pacote lido errado: %+v", pack.Project)
	}
	manifest, err := pack.Manifest()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifest), "alguem") {
		t.Error("a anotação do arquivo não devia ir para o cluster")
	}
	// O que o backend lê do cluster precisa ter o mesmo digest que o girus mostrou
	var installed struct {
		Metadata struct{ Name, Namespace string }
		Data     map[string]string
	}
	if err := json.Unmarshal(manifest, &installed); err != nil {
		t.Fatal(err)
	}
	if Digest(installed.Data) != pack.Digest || installed.Metadata.Name != "projeto-giropops-status" || installed.Metadata.Namespace != "girus" {
		t.Errorf("o conteúdo mudou ao reescrever: %+v", installed.Metadata)
	}
}

// O valor é o do contrato: o backend precisa chegar ao mesmo
func TestDigestIsCanonical(t *testing.T) {
	// printf '{"a.sh":"echo \\"<ação>\\" && true\\n","project.yaml":"kind: x\\n"}' | shasum -a 256
	const want = "e4c47247a4b1aed46f647c24f74496569735931971e26072de31215c4ad164aa"
	if got := Digest(map[string]string{"project.yaml": "kind: x\n", "a.sh": "echo \"<ação>\" && true\n"}); got != want {
		t.Errorf("digest %s, esperava %s", got, want)
	}
}

func TestParseRefusals(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"outro documento":    {"apiVersion: v1\n", "apiVersion: v1\nkind: Pod\n---\napiVersion: v1\n", "2 documentos"},
		"outro tipo":         {"kind: ConfigMap", "kind: Secret", "ConfigMap"},
		"campo a mais":       {"\ndata:\n", "\nbinaryData: {}\ndata:\n", "binaryData"},
		"outro namespace":    {"namespace: girus", "namespace: kube-system", "kube-system"},
		"label de lab":       {"app: girus-project", "app: girus-lab-template", "girus-project"},
		"nome diferente":     {"name: projeto-giropops-status", "name: projeto-outro", "projeto-giropops-status"},
		"contrato novo":      {"contract: 1", "contract: 2", "girus update"},
		"slug com barra":     {"slug: giropops-status", "slug: ../x", "project.slug"},
		"tempo curto":        {"timeout: 480", "timeout: 5", "entre 60 e 1800"},
		"script ausente":     {"script: fase-3-cap-01.sh", "script: outro.sh", "outro.sh"},
		"rede inventada":     {"network: required", "network: talvez", "verify.network"},
		"include que sobe":   {"include: [compartilhado]", "include: [../segredos]", "../segredos"},
		"include absoluto":   {"include: [compartilhado]", "include: [/etc]", "/etc"},
		"include no git":     {"include: [compartilhado]", "include: [.git/config]", ".git/config"},
		"include com espaço": {"include: [compartilhado]", "include: [minha pasta]", "minha pasta"},
		"imagem com opção":   {"image: linuxtips/girus-docker-lab:1.0", "image: --privileged", "verify.image"},
		"id inválido":        {"id: fase-3-cap-01", "id: Fase_3", "Fase_3"},
	} {
		content := strings.Replace(goodPackage, c.old, c.new, 1)
		if content == goodPackage {
			t.Fatalf("%s: o caso não mudou o pacote", name)
		}
		if _, err := Parse([]byte(content)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: esperava uma recusa com %q, veio %v", name, c.want, err)
		}
	}
	if _, err := Parse([]byte(strings.Repeat("#", maxPackageSize+1))); err == nil {
		t.Error("um arquivo acima de 1 MiB devia ser recusado")
	}
}

func TestParseDefaults(t *testing.T) {
	content := strings.NewReplacer("          timeout: 480\n", "", "          network: required\n", "").Replace(goodPackage)
	pack, err := Parse([]byte(content))
	if err != nil || pack.Chapters[0].Timeout != 480 || pack.Chapters[0].Network != "required" {
		t.Errorf("os padrões do contrato não valeram: %v", err)
	}
}

func TestInstallUsesTheGirusCluster(t *testing.T) {
	fake := fakeKubectl(t)
	pack, err := Parse([]byte(goodPackage))
	if err != nil {
		t.Fatal(err)
	}
	if err := pack.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls := fake.calls(t); len(calls) != 1 || !strings.HasPrefix(calls[0], "--context kind-girus apply --server-side ") {
		t.Errorf("chamadas inesperadas: %q", calls)
	}
	want, _ := pack.Manifest()
	if applied, _ := os.ReadFile(filepath.Join(fake.dir, "applied")); string(applied) != string(want) {
		t.Error("o kubectl devia receber o ConfigMap reescrito")
	}
	fake.fail(t, "apply")
	if err := pack.Install(t.Context()); err == nil || !strings.Contains(err.Error(), "falha de teste") {
		t.Errorf("o erro do kubectl devia aparecer: %v", err)
	}
}

func TestLocate(t *testing.T) {
	root := t.TempDir()
	chapter := filepath.Join(root, "projetos", "fase-3-cap-01")
	inner := filepath.Join(chapter, "app")
	if err := os.MkdirAll(filepath.Join(inner, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	projects := []Project{
		{Slug: "giropops-status", Chapters: []Chapter{{ID: "fase-3-cap-01"}, {ID: "comum"}}},
		{Slug: "outro", Chapters: []Chapter{{ID: "comum"}}},
	}
	for name, c := range map[string]struct{ id, slug, path, folder, fails string }{
		"nome da pasta":        {path: chapter, folder: chapter},
		"nome da pasta mãe":    {path: inner, folder: chapter},
		"duas pastas abaixo":   {path: filepath.Join(inner, "src"), fails: "nenhum capítulo tem o nome"},
		"capítulo e pasta":     {id: "fase-3-cap-01", path: root, folder: root},
		"capítulo inexistente": {id: "fase-9", path: root, fails: "fase-9"},
		"ambíguo":              {id: "comum", path: root, fails: "giropops-status, outro"},
		"projeto escolhido":    {id: "comum", slug: "outro", path: root, folder: root},
		"projeto inexistente":  {id: "comum", slug: "nada", path: root, fails: "nada"},
		"pasta inexistente":    {path: filepath.Join(root, "nada"), fails: "não existe"},
	} {
		target, err := Locate(projects, c.id, c.slug, c.path)
		if c.fails != "" {
			if err == nil || !strings.Contains(err.Error(), c.fails) {
				t.Errorf("%s: esperava erro com %q, veio %v", name, c.fails, err)
			}
			continue
		}
		if err != nil || target.Folder != c.folder || (c.slug != "" && target.Project.Slug != c.slug) {
			t.Errorf("%s: %+v, %v", name, target, err)
		}
	}
	// Sem --path, o capítulo dito pode estar logo abaixo da pasta atual
	t.Chdir(filepath.Join(root, "projetos"))
	if target, err := Locate(projects, "fase-3-cap-01", "", ""); err != nil || filepath.Base(target.Folder) != "fase-3-cap-01" {
		t.Errorf("a pasta do capítulo logo abaixo devia ser usada: %+v, %v", target, err)
	}
	if _, err := Locate(nil, "", "", ""); err == nil || !strings.Contains(err.Error(), "girus mesa install") {
		t.Errorf("sem projetos, o erro devia dizer como instalar: %v", err)
	}
}
