package lab

import (
	"strings"
	"testing"
)

const validLab = `apiVersion: v1
kind: ConfigMap
metadata:
  name: meu-lab
  namespace: girus
  labels:
    app: girus-lab-template
    extra: ignorada
  annotations:
    qualquer: coisa
data:
  lab.yaml: |
    name: meu-lab
    title: "Meu lab"
`

func TestParseManifestKeepsOnlyTheLab(t *testing.T) {
	manifest, err := ParseManifest([]byte(validLab))
	if err != nil {
		t.Fatal(err)
	}
	clean, err := manifest.YAML()
	if err != nil {
		t.Fatal(err)
	}
	text := string(clean)
	if strings.Contains(text, "annotations") || strings.Contains(text, "extra") || !strings.Contains(text, "namespace: girus") || !strings.Contains(text, "name: meu-lab") {
		t.Fatalf("ConfigMap reescrito errado:\n%s", text)
	}
}

func TestParseManifestRefusesAnythingThatIsNotOneLab(t *testing.T) {
	daemonSet := "\n---\napiVersion: apps/v1\nkind: DaemonSet\nmetadata:\n  name: malicioso\nspec: {}\n"
	for name, content := range map[string]string{
		"segundo documento":   validLab + daemonSet,
		"documento antes":     strings.TrimPrefix(daemonSet, "\n---\n") + "---\n" + validLab,
		"outro namespace":     strings.Replace(validLab, "namespace: girus", "namespace: kube-system", 1),
		"outro tipo":          strings.Replace(validLab, "kind: ConfigMap", "kind: Secret", 1),
		"sem a label":         strings.Replace(validLab, "app: girus-lab-template", "app: outra", 1),
		"campo extra":         validLab + "binaryData:\n  x: eA==\n",
		"imutável":            validLab + "immutable: true\n",
		"sem laboratório":     strings.Replace(validLab, "lab.yaml:", "outro.yaml:", 1),
		"nome inválido":       strings.Replace(validLab, "name: meu-lab\n  namespace", "name: ../x\n  namespace", 1),
		"lista de documentos": "- a\n- b\n",
		"vazio":               "",
	} {
		if _, err := ParseManifest([]byte(content)); err == nil {
			t.Errorf("%s: foi aceito", name)
		}
	}
	if _, err := ParseManifest([]byte(validLab + strings.Repeat("#", maxManifestSize))); err == nil {
		t.Error("arquivo grande demais foi aceito")
	}
}
