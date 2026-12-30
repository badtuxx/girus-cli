package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/badtuxx/girus-cli/internal/doctor"
	"github.com/badtuxx/girus-cli/internal/live"
)

var sizes = [][2]int{{60, 18}, {80, 24}, {100, 30}, {120, 40}, {200, 60}}

func checkFits(t *testing.T, name, content string, width, height int) {
	t.Helper()
	rows := strings.Split(content, "\n")
	if len(rows) > height {
		t.Errorf("%s em %dx%d: %d linhas", name, width, height, len(rows))
	}
	for i, row := range rows {
		if w := lipgloss.Width(row); w > width {
			t.Errorf("%s em %dx%d: linha %d tem %d colunas", name, width, height, i, w)
		}
	}
}

func scene(stage string) live.View {
	v := live.View{Connected: true, Now: 200000, State: &live.State{Status: "ready"}}
	frame := live.Frame{T: 1, Nodes: []live.Node{{Name: "girus-control-plane", Ready: true}}, Desired: 5}
	for range 6 {
		frame.Pods = append(frame.Pods, live.Pod{Name: "giropops-6f6f94898b-qpkxb", App: "giropops", Node: "girus-control-plane", Status: "CrashLoopBackOff", Restarts: 3})
	}
	v.Frames = []live.Frame{frame}
	for i := range int64(200) {
		v.Probes = append(v.Probes, live.Probe{T: i * 1000, OK: i < 100, Err: "conexão recusada"})
		v.Marks = append(v.Marks, live.Mark{T: i * 1000, Kind: "command", Text: strings.Repeat("kubectl get pods ", 12)})
	}
	if stage != "" {
		v.State.Incident = &live.Incident{Number: 1, Alert: "LojaForaDoAr", Detail: strings.Repeat("detalhe ", 20), Stage: stage, OpenedAt: 100000,
			Tips: []string{strings.Repeat("dica ", 20)}, Cause: strings.Repeat("causa ", 30), Lesson: strings.Repeat("lição ", 30)}
	}
	return v
}

func TestOnCallFitsEveryStageAndSize(t *testing.T) {
	for _, stage := range []string{"", live.StageOpen, live.StageAck, live.StageMitigated, live.StageResolved, live.StageClosed} {
		for _, size := range sizes {
			m := onCall{session: live.NewSession(scene(stage)), replayFrom: -1, width: size[0], height: size[1]}
			checkFits(t, "plantão "+stage, m.View().Content, size[0], size[1])
		}
	}
}

func TestMainActionVisibleOnSmallTerminal(t *testing.T) {
	for stage, want := range map[string]string{live.StageOpen: "ENTER para assumir", live.StageResolved: "ENTER para escrever"} {
		m := onCall{session: live.NewSession(scene(stage)), replayFrom: -1, width: 80, height: 24}
		if !strings.Contains(m.View().Content, want) {
			t.Errorf("em 80x24, a ação %q devia estar visível", want)
		}
	}
}

func TestHomeFits(t *testing.T) {
	for _, size := range sizes {
		for _, checks := range [][]doctor.Check{nil, {{Name: "Docker", Fix: "Instale ou abra o Docker"}}} {
			m := home{version: "1.0.0", width: size[0], height: size[1], checks: checks, checked: checks != nil}
			checkFits(t, "início", m.View().Content, size[0], size[1])
		}
	}
}

func TestHomeOffersClusterCreationOnlyWhenMissing(t *testing.T) {
	missing := home{checked: true, checks: []doctor.Check{{OK: true}, {OK: true}, {OK: true}, {OK: false}}}
	if missing.items()[0].choice != ChoiceCreate {
		t.Error("sem cluster, a primeira opção devia ser criar o ambiente")
	}
	disconnected := home{checked: true, checks: []doctor.Check{{OK: true}, {OK: true}, {OK: true}, {OK: true}, {OK: false}}}
	if disconnected.items()[0].choice != ChoiceOnCall {
		t.Error("com cluster, a primeira opção devia ser o plantão, que refaz a conexão")
	}
}

func press(m tea.Model, code rune, text string) tea.Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: text})
	return next
}

func TestLeavingDuringIncidentAsksFirst(t *testing.T) {
	var m tea.Model = onCall{session: live.NewSession(scene(live.StageAck)), replayFrom: -1, width: 80, height: 24}
	m = press(m, 'q', "q")
	if !m.(onCall).leaving {
		t.Fatal("sair com a loja fora do ar devia pedir confirmação")
	}
	if m = press(m, 'n', "n"); m.(onCall).leaving {
		t.Fatal("outra tecla devia cancelar a saída")
	}
}

func TestPostmortemRequiresEveryAnswer(t *testing.T) {
	var m tea.Model = onCall{session: live.NewSession(scene(live.StageResolved)), replayFrom: -1, width: 80, height: 24}
	m = press(m, tea.KeyEnter, "")
	if m.(onCall).form != formPostmortem {
		t.Fatal("enter devia abrir o post mortem")
	}
	m = press(m, 'q', "q")
	if got := m.(onCall).inputs[0].Value(); got != "q" {
		t.Fatalf("as letras devem ir para o campo, não para os atalhos: %q", got)
	}
	for range 3 {
		m = press(m, tea.KeyEnter, "")
	}
	if m.(onCall).form != formPostmortem {
		t.Fatal("post mortem incompleto não devia ser enviado")
	}
}

func TestSaveReportNeverOverwrites(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("post-mortem-1.md", []byte("meu arquivo"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := saveReport(scene(live.StageClosed))
	if err != nil || name != "post-mortem-2.md" {
		t.Fatalf("esperava post-mortem-2.md, veio %q (%v)", name, err)
	}
	if data, _ := os.ReadFile("post-mortem-1.md"); string(data) != "meu arquivo" {
		t.Fatal("o arquivo que já existia foi alterado")
	}
}
