package templates_test

import (
	"embed"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"io/fs"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/lab"
	"github.com/badtuxx/girus-cli/internal/templates"
	"gopkg.in/yaml.v3"
)

//go:embed manifests/*.yaml
var manifests embed.FS

func TestYAMLFilesAreValid(t *testing.T) {
	err := fs.WalkDir(manifests, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !d.IsDir() && filepath.Ext(path) == ".yaml" {
			data, err := manifests.ReadFile(path)
			if err != nil {
				t.Errorf("Erro ao ler %s: %v", path, err)
				return nil
			}

			var node yaml.Node
			if err := yaml.Unmarshal(data, &node); err != nil {
				t.Errorf("YAML inválido em %s: %v", path, err)
			}
		}

		return nil
	})

	if err != nil {
		t.Fatalf("Erro ao percorrer diretório de manifests: %v", err)
	}
}

func TestListAndGetManifests(t *testing.T) {
	entries, err := fs.ReadDir(manifests, "manifests")
	if err != nil {
		t.Fatalf("erro ao ler diretório embed: %v", err)
	}

	var expected []string
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".yaml" {
			expected = append(expected, entry.Name())
		}
	}

	names, err := templates.ListManifests()
	if err != nil {
		t.Fatalf("ListManifests retornou erro: %v", err)
	}

	if !reflect.DeepEqual(expected, names) {
		t.Errorf("nomes esperados %v, obtidos %v", expected, names)
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			data, err := templates.GetManifest(name)
			if err != nil {
				t.Fatalf("erro ao obter %s: %v", name, err)
			}

			if len(data) == 0 {
				t.Fatalf("%s retornou dados vazios", name)
			}

			var node yaml.Node
			if err := yaml.Unmarshal(data, &node); err != nil {
				t.Errorf("YAML inválido em %s: %v", name, err)
			}
		})
	}
}

// O backend ignora um lab cujo YAML interno não abre: o aluno simplesmente não o vê.
func TestEveryLabLoadsInTheBackend(t *testing.T) {
	for _, dir := range []string{"manifests"} {
		entries, err := fs.ReadDir(manifests, dir)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]string{}
		for _, entry := range entries {
			file := dir + "/" + entry.Name()
			data, err := manifests.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var configMap struct {
				Kind string            `yaml:"kind"`
				Data map[string]string `yaml:"data"`
			}
			// Arquivos com vários documentos, como o do deploy, não são labs
			if yaml.Unmarshal(data, &configMap) != nil || configMap.Kind != "ConfigMap" || configMap.Data["lab.yaml"] == "" {
				continue
			}
			var lab struct {
				Name  string        `yaml:"name"`
				Title string        `yaml:"title"`
				Image string        `yaml:"image"`
				Tasks []interface{} `yaml:"tasks"`
			}
			if err := yaml.Unmarshal([]byte(configMap.Data["lab.yaml"]), &lab); err != nil {
				t.Errorf("%s: o lab não abre: %v", file, err)
				continue
			}
			if lab.Name == "" || lab.Title == "" || lab.Image == "" || len(lab.Tasks) == 0 {
				t.Errorf("%s: faltam nome, título, imagem ou tarefas", file)
			}
			if other, repeated := names[lab.Name]; repeated {
				t.Errorf("%s e %s têm o mesmo nome de lab", file, other)
			}
			names[lab.Name] = file
		}
	}
}

// O que o cluster do aluno roda é a versão testada com este CLI, nunca latest
func TestGirusImagesArePinnedToTheRelease(t *testing.T) {
	for _, dir := range []string{"manifests"} {
		data, err := manifests.ReadFile(dir + "/defaultDeployment.yaml")
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, image := range []string{"linuxtips/girus-backend:", "linuxtips/girus-frontend:"} {
			if !strings.Contains(text, "image: "+image+templates.ImageTag+"\n") {
				t.Errorf("%s: %s%s não está no manifesto", dir, image, templates.ImageTag)
			}
		}
		if !strings.Contains(text, `X-Frame-Options "DENY"`) {
			t.Errorf("%s: o nginx precisa recusar ser aberto em um quadro", dir)
		}
	}
}

// O backend recebe o token do cluster pelo Secret. O
// Secret é opcional: sem ele o backend sobe, como nos clusters antigos. E o manifesto
// nunca traz o Secret pronto: o token é sorteado em cada cluster.
func TestBackendReceivesClusterToken(t *testing.T) {
	type env struct {
		Name      string `yaml:"name"`
		Value     string `yaml:"value"`
		ValueFrom struct {
			SecretKeyRef struct {
				Name     string `yaml:"name"`
				Key      string `yaml:"key"`
				Optional bool   `yaml:"optional"`
			} `yaml:"secretKeyRef"`
		} `yaml:"valueFrom"`
	}
	type document struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
		Spec struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Env []env `yaml:"env"`
					} `yaml:"containers"`
				} `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	for _, dir := range []string{"manifests"} {
		data, err := manifests.ReadFile(dir + "/defaultDeployment.yaml")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		decoder := yaml.NewDecoder(strings.NewReader(string(data)))
		for {
			var doc document
			if err := decoder.Decode(&doc); err != nil {
				break
			}
			if doc.Kind == "Secret" {
				t.Errorf("%s: o manifesto não pode trazer um Secret pronto", dir)
			}
			for _, container := range doc.Spec.Template.Spec.Containers {
				for _, e := range container.Env {
					if e.Name != "GIRUS_API_TOKEN" {
						continue
					}
					ref := e.ValueFrom.SecretKeyRef
					if doc.Kind != "Deployment" || doc.Metadata.Name != "girus-backend" || e.Value != "" || ref.Name != "girus-api-token" || ref.Key != "token" || !ref.Optional {
						t.Errorf("%s: variável do token inesperada em %s: %+v", dir, doc.Metadata.Name, e)
					}
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s: o backend não recebe GIRUS_API_TOKEN", dir)
		}
	}
}

// nginxBlock devolve o conteúdo do bloco que começa em header, até a chave que o fecha
func nginxBlock(t *testing.T, config, header string) string {
	t.Helper()
	start := strings.Index(config, header+" {")
	if start < 0 {
		t.Fatalf("o nginx não tem o bloco %q", header)
	}
	body := config[start+len(header)+2:]
	depth := 1
	for i, char := range body {
		switch char {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth == 0 {
			return body[:i]
		}
	}
	t.Fatalf("o bloco %q não fecha", header)
	return ""
}

// O index.html é conferido com o servidor a cada visita, para o navegador não seguir
// abrindo o app antigo depois de uma atualização. O bloco repete os cabeçalhos de
// segurança (add_header em um location substitui os do server), e as rotas do app
// continuam caindo no index.html.
func TestIndexIsNeverServedFromStaleCache(t *testing.T) {
	security := []string{
		`add_header X-Frame-Options "DENY" always;`,
		`add_header Content-Security-Policy "frame-ancestors 'none'" always;`,
		`add_header X-Content-Type-Options "nosniff" always;`,
		`add_header Referrer-Policy "no-referrer" always;`,
	}
	for _, dir := range []string{"manifests"} {
		data, err := manifests.ReadFile(dir + "/defaultDeployment.yaml")
		if err != nil {
			t.Fatal(err)
		}
		config := ""
		decoder := yaml.NewDecoder(strings.NewReader(string(data)))
		for {
			var doc struct {
				Kind     string `yaml:"kind"`
				Metadata struct {
					Name string `yaml:"name"`
				} `yaml:"metadata"`
				Data map[string]string `yaml:"data"`
			}
			if err := decoder.Decode(&doc); err != nil {
				break
			}
			if doc.Kind == "ConfigMap" && doc.Metadata.Name == "nginx-config" {
				config = doc.Data["default.conf"]
			}
		}
		if strings.Count(config, "{") != strings.Count(config, "}") || strings.Count(config, "{") < 6 {
			t.Fatalf("%s: chaves do nginx desbalanceadas", dir)
		}
		for _, line := range strings.Split(config, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasSuffix(line, "{") || line == "}" {
				continue
			}
			if !strings.HasSuffix(line, ";") {
				t.Errorf("%s: diretiva do nginx sem ponto e vírgula: %q", dir, line)
			}
		}

		server := nginxBlock(t, config, "server")
		for _, header := range security {
			if !strings.Contains(server, header) {
				t.Errorf("%s: o server perdeu %s", dir, header)
			}
		}
		index := nginxBlock(t, config, "location = /index.html")
		if !strings.Contains(index, `add_header Cache-Control "no-cache" always;`) {
			t.Errorf("%s: o index.html precisa de Cache-Control no-cache", dir)
		}
		for _, header := range security {
			if !strings.Contains(index, header) {
				t.Errorf("%s: o bloco do index.html precisa repetir %s", dir, header)
			}
		}
		if strings.Contains(index, "try_files") || strings.Contains(index, "proxy_pass") || strings.Contains(index, "expires") {
			t.Errorf("%s: o bloco do index.html só põe cabeçalhos: %s", dir, index)
		}
		// As rotas do app (/labs, /lab/x) seguem caindo no index.html, que é o bloco acima
		if app := nginxBlock(t, config, "location /"); strings.TrimSpace(app) != "try_files $uri $uri/ /index.html;" {
			t.Errorf("%s: o location / mudou: %q", dir, app)
		}
		// Os WebSockets levam a sessão em Sec-WebSocket-Protocol: o nginx repassa os
		// cabeçalhos do cliente, desde que ninguém mande escondê-los
		socket := nginxBlock(t, config, "location /ws/")
		if !strings.Contains(socket, "proxy_set_header Upgrade $http_upgrade;") || strings.Contains(config, "proxy_pass_request_headers") || strings.Contains(config, "proxy_hide_header") {
			t.Errorf("%s: o proxy de WebSocket mudou: %s", dir, socket)
		}
	}
}

// labLanguages são os idiomas que cada laboratório traz além do português
var labLanguages = []string{"en", "es", "fr", "zh"}

// Os laboratórios ficam em um lugar só: cada arquivo traz o português em lab.yaml e
// os outros quatro idiomas nas chaves i18n.<idioma> do mesmo ConfigMap.
func TestEveryLabCarriesTheFourTranslations(t *testing.T) {
	names, err := templates.ListManifests()
	if err != nil {
		t.Fatal(err)
	}
	labs := 0
	for _, name := range names {
		if !strings.HasPrefix(name, "lab_") {
			continue
		}
		labs++
		data, err := templates.GetManifest(name)
		if err != nil {
			t.Fatal(err)
		}
		var configMap struct {
			Data map[string]string `yaml:"data"`
		}
		if err := yaml.Unmarshal(data, &configMap); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var original struct {
			Tasks []any `yaml:"tasks"`
		}
		if err := yaml.Unmarshal([]byte(configMap.Data["lab.yaml"]), &original); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, lang := range labLanguages {
			var text struct {
				Title string `yaml:"title"`
				Tasks []any  `yaml:"tasks"`
			}
			raw, ok := configMap.Data["i18n."+lang]
			if !ok {
				t.Errorf("%s: falta a chave i18n.%s", name, lang)
				continue
			}
			if err := yaml.Unmarshal([]byte(raw), &text); err != nil {
				t.Errorf("%s: i18n.%s não abre: %v", name, lang, err)
				continue
			}
			if text.Title == "" || len(text.Tasks) != len(original.Tasks) {
				t.Errorf("%s: i18n.%s sem título ou com %d tarefas, e o lab tem %d", name, lang, len(text.Tasks), len(original.Tasks))
			}
		}
	}
	if labs != 45 {
		t.Errorf("esperava os 45 laboratórios, e há %d", labs)
	}
}

// O conjunto de manifestos não muda com o idioma do terminal: não há mais uma cópia
// por idioma.
func TestManifestsAreTheSameInEveryLanguage(t *testing.T) {
	defer common.SetLanguage(common.Lang())
	common.SetLanguage("pt")
	want, err := templates.ListManifests()
	if err != nil {
		t.Fatal(err)
	}
	reference := map[string]string{}
	for _, name := range want {
		data, err := templates.GetManifest(name)
		if err != nil {
			t.Fatal(err)
		}
		reference[name] = string(data)
	}
	for _, lang := range labLanguages {
		common.SetLanguage(lang)
		got, err := templates.ListManifests()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: a lista de manifestos mudou: %v (%v)", lang, got, err)
		}
		for _, name := range got {
			if data, err := templates.GetManifest(name); err != nil || string(data) != reference[name] {
				t.Errorf("%s: %s não é o mesmo arquivo do português (%v)", lang, name, err)
			}
		}
	}
}

// girus create lab e girus lab install reescrevem o ConfigMap antes de aplicar. Com
// os laboratórios embutidos, a reescrita mantém cada tradução como veio.
func TestRewrittenLabKeepsTheTranslations(t *testing.T) {
	names, err := templates.ListManifests()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if !strings.HasPrefix(name, "lab_") {
			continue
		}
		data, err := templates.GetManifest(name)
		if err != nil {
			t.Fatal(err)
		}
		var original struct {
			Data map[string]string `yaml:"data"`
		}
		if err := yaml.Unmarshal(data, &original); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		manifest, err := lab.ParseManifest(data)
		if err != nil {
			t.Errorf("%s: o laboratório embutido foi recusado: %v", name, err)
			continue
		}
		clean, err := manifest.YAML()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var rewritten struct {
			Data map[string]string `yaml:"data"`
		}
		if err := yaml.Unmarshal(clean, &rewritten); err != nil {
			t.Fatalf("%s: o ConfigMap reescrito não abre: %v", name, err)
		}
		if !reflect.DeepEqual(rewritten.Data, original.Data) {
			t.Errorf("%s: a reescrita mudou o conteúdo do laboratório", name)
		}
		for _, lang := range labLanguages {
			if rewritten.Data["i18n."+lang] == "" {
				t.Errorf("%s: a reescrita perdeu i18n.%s", name, lang)
			}
		}
	}
}
