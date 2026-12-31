package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/badtuxx/girus-cli/internal/common"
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

// Os testes acima conferem textos em português: o idioma da máquina de quem roda os
// testes não entra
func TestMain(m *testing.M) {
	common.SetLanguage("pt")
	os.Exit(m.Run())
}

// inEveryLanguage roda o teste com o terminal em cada idioma do Girus
func inEveryLanguage(t *testing.T, run func(t *testing.T, lang string)) {
	t.Helper()
	defer common.SetLanguage(common.Lang())
	for _, lang := range common.Languages {
		common.SetLanguage(lang)
		t.Run(lang, func(t *testing.T) { run(t, lang) })
	}
}

func account() Account {
	return Account{Nick: "aluna", Tier: "Júnior", XP: 1200, NextTier: "Pleno", NextTierXP: 2000, NextLab: "linux-comandos-basicos", NextLabTitle: "Linux: comandos básicos",
		Tracks: []Track{{Name: "Linux", Done: 3, Total: 9}, {Name: "Kubernetes", Done: 9, Total: 9}, {Name: common.Tr("Observabilidade"), Done: 0, Total: 2}}}
}

// As telas cabem no terminal em qualquer idioma. Em chinês cada ideograma ocupa duas
// colunas, e em francês as frases são mais compridas.
func TestScreensFitInEveryLanguage(t *testing.T) {
	inEveryLanguage(t, func(t *testing.T, lang string) {
		for _, size := range sizes {
			for _, stage := range []string{"", live.StageOpen, live.StageAck, live.StageMitigated, live.StageResolved, live.StageClosed} {
				m := onCall{session: live.NewSession(scene(stage)), replayFrom: -1, width: size[0], height: size[1]}
				checkFits(t, "plantão "+stage, m.View().Content, size[0], size[1])
				leaving := m
				leaving.leaving = true
				checkFits(t, "plantão saindo "+stage, leaving.View().Content, size[0], size[1])
				for _, f := range []form{formUpdate, formPostmortem} {
					filling := m
					filling.open(f)
					checkFits(t, "plantão formulário "+stage, filling.View().Content, size[0], size[1])
				}
			}
			waiting := onCall{session: live.NewSession(live.View{}), replayFrom: -1, width: size[0], height: size[1]}
			checkFits(t, "plantão conectando", waiting.View().Content, size[0], size[1])
			for _, checks := range [][]doctor.Check{nil, {{Name: "Docker", Fix: common.T("Instale ou abra o Docker", "Instale o abra Docker")}}, {{Name: "Docker", OK: true}, {Name: "kind", OK: true}, {Name: "kubectl", OK: true}, {Name: common.T("Cluster girus", "Clúster girus"), OK: true}, {Name: "Backend", OK: true}, {Name: common.T("Sem token", "Sin token"), OK: true, Note: "x"}, {Name: "Web", OK: true}, {Name: common.T("Lab de plantão", "Laboratorio de guardia")}}} {
				for _, who := range []*Account{nil, ptr(account())} {
					m := home{version: "1.0.0", account: who, width: size[0], height: size[1], checks: checks, checked: checks != nil}
					checkFits(t, "início", m.View().Content, size[0], size[1])
				}
			}
			done := account()
			done.NextLab = ""
			for _, a := range []Account{account(), done} {
				m := welcome{account: a, width: size[0], height: size[1], ticks: 30}
				checkFits(t, "boas-vindas", m.View().Content, size[0], size[1])
			}
		}
	})
}

func ptr[T any](value T) *T { return &value }

// Em um terminal de 80 colunas, a ação principal e os atalhos do rodapé aparecem
// inteiros em qualquer idioma: uma linha cortada esconderia como sair.
func TestActionsAndShortcutsAreNeverCut(t *testing.T) {
	inEveryLanguage(t, func(t *testing.T, lang string) {
		actions := map[string]string{
			live.StageOpen:     common.T("ENTER para assumir o incidente", "ENTER para asumir el incidente"),
			live.StageResolved: common.T("ENTER para escrever o post mortem", "ENTER para escribir el post mortem"),
		}
		for _, stage := range []string{"", live.StageOpen, live.StageAck, live.StageMitigated, live.StageResolved, live.StageClosed} {
			m := onCall{session: live.NewSession(scene(stage)), replayFrom: -1, width: 80, height: 24}
			view := m.session.View()
			content := m.View().Content
			if want := actions[stage]; want != "" && !strings.Contains(content, want) {
				t.Errorf("%s: a ação %q devia estar visível em 80x24", stage, want)
			}
			leaving := m
			leaving.leaving = true
			filling := m
			filling.open(formPostmortem)
			for name, footer := range map[string]string{"rodapé": m.footer(view), "rodapé ao sair": leaving.footer(view), "rodapé do formulário": filling.footer(view)} {
				for _, row := range strings.Split(footer, "\n") {
					if w := lipgloss.Width(row); w > 80 {
						t.Errorf("%s %s: uma linha tem %d colunas e seria cortada: %q", name, stage, w, row)
					}
				}
				if !strings.Contains(content, strings.Split(m.footer(view), "\n")[0]) {
					t.Errorf("%s: a primeira linha do rodapé não está na tela", stage)
				}
			}
			if quit := common.T("sair", "salir"); !strings.Contains(m.footer(view), quit) || !strings.Contains(leaving.footer(view), quit) {
				t.Errorf("%s: o rodapé precisa dizer como sair (%q)", stage, quit)
			}
		}
	})
}

// As barras das trilhas começam na mesma coluna da tela, tenha o nome letras latinas
// ou ideogramas
func TestTrackBarsAlignInEveryLanguage(t *testing.T) {
	inEveryLanguage(t, func(t *testing.T, lang string) {
		m := welcome{account: account(), width: 100, height: 40, ticks: 30}
		columns := map[int]bool{}
		rows := 0
		for _, row := range strings.Split(m.View().Content, "\n") {
			if !strings.Contains(row, "/9") && !strings.Contains(row, "/2") {
				continue
			}
			at := strings.IndexAny(row, "█░")
			if at < 0 {
				continue
			}
			rows++
			columns[lipgloss.Width(row[:at])] = true
		}
		if rows != 3 || len(columns) != 1 {
			t.Errorf("as %d barras começam em colunas diferentes: %v", rows, columns)
		}
	})
}

// A linha das etapas do incidente nunca passa da largura do painel
func TestStagesFitThePanel(t *testing.T) {
	inEveryLanguage(t, func(t *testing.T, lang string) {
		for width := 20; width <= 80; width++ {
			for _, stage := range []string{live.StageOpen, live.StageAck, live.StageMitigated, live.StageResolved, live.StageClosed} {
				for _, row := range strings.Split(stages(stage, width), "\n") {
					if w := lipgloss.Width(row); w > width {
						t.Fatalf("etapa %s em %d colunas: a linha tem %d", stage, width, w)
					}
				}
			}
		}
	})
}

func TestFlowBreaksLinesWithoutCuttingPieces(t *testing.T) {
	if got := flow(20, "um", "dois", "três"); got != "um   dois   três" {
		t.Errorf("tudo cabia em uma linha: %q", got)
	}
	if got := flow(10, "um", "dois", "três"); got != "um   dois\ntrês" {
		t.Errorf("quebra errada: %q", got)
	}
	if got := flow(8, "值班", "商店", "复盘"); got != "值班\n商店\n复盘" && got != "值班   商店\n复盘" {
		t.Errorf("a largura conta colunas da tela, não letras: %q", got)
	}
	if got := pad("值班", 6) + "|"; got != "值班  |" {
		t.Errorf("pad completa pela largura de exibição: %q", got)
	}
}
