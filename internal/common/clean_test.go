package common

import (
	"encoding/json"
	"testing"
)

func TestCleanJSONRemovesEscapedControlCharacters(t *testing.T) {
	raw := []byte(`{"title":"Lab\u001b]0;dono\u0007 do terminal","text":"linha 1\nlinha 2\tfim","ok":"á é \u00e3"}`)
	var out map[string]string
	if err := json.Unmarshal(CleanJSON(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out["title"] != "Lab]0;dono do terminal" || out["text"] != "linha 1\nlinha 2\tfim" || out["ok"] != "á é ã" {
		t.Fatalf("limpeza errada: %q", out)
	}
}
