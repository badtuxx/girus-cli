package cmd

import (
	"strings"
	"testing"

	"github.com/badtuxx/girus-cli/internal/mesa"
)

// Um laboratório não é "1 laboratórios", e zero não é "0 enviados"
func TestLabsSentAgreesInNumber(t *testing.T) {
	cases := map[int]string{
		0:  "Nenhum laboratório novo para enviar.\n",
		1:  "1 laboratório enviado. O resto já estava no seu perfil.\n",
		2:  "2 laboratórios enviados. O resto já estava no seu perfil.\n",
		37: "37 laboratórios enviados. O resto já estava no seu perfil.\n",
	}
	for sent, want := range cases {
		if got := labsSent(sent, 0); got != want {
			t.Errorf("labsSent(%d) = %q, esperava %q", sent, got, want)
		}
	}
	// Quando a MESA recusa parte do envio, o terminal não diz que "o resto já estava no perfil"
	note := "A MESA não aceitou parte do envio: o que foi concluído antes de você apagar a prática na sua conta não entra de novo.\n"
	refused := map[int]string{
		0: "Nenhum laboratório novo entrou no seu perfil.\n" + note,
		1: "1 laboratório enviado.\n" + note,
		4: "4 laboratórios enviados.\n" + note,
	}
	for sent, want := range refused {
		if got := labsSent(sent, 3); got != want {
			t.Errorf("labsSent(%d, 3) = %q, esperava %q", sent, got, want)
		}
	}
	if got := labsEntered(1); got != "1 laboratório já concluído neste cluster entrou no seu perfil.\n" {
		t.Errorf("labsEntered(1) = %q", got)
	}
	if got := labsEntered(3); got != "3 laboratórios já concluídos neste cluster entraram no seu perfil.\n" {
		t.Errorf("labsEntered(3) = %q", got)
	}
}

// Sem nome, o terminal explica por quê e o que fazer; com nome, não diz nada
func TestWhyUnnamedExplainsThePrivateProfile(t *testing.T) {
	private, public := false, true
	if got := whyUnnamed(mesa.Profile{Nick: "giropops"}); got != "" {
		t.Errorf("perfil com nome ganhou explicação: %q", got)
	}
	got := whyUnnamed(mesa.Profile{Unnamed: true, ProfilePublic: &private, SettingsURL: "https://mesa.example/estudante/girus"})
	for _, want := range []string{"o perfil dela é privado", "ainda não autorizou o Girus a mostrar o nome", "uma vez só", "deixar o perfil público na plataforma da LINUXtips", "https://mesa.example/estudante/girus"} {
		if !strings.Contains(got, want) {
			t.Errorf("faltou %q em %q", want, got)
		}
	}
	// MESA antiga, que não diz se o perfil é público: a causa é a mesma
	if got := whyUnnamed(mesa.Profile{Unnamed: true}); !strings.Contains(got, "o perfil dela é privado") || strings.Contains(got, "Página do Girus") {
		t.Errorf("sem saber do perfil: %q", got)
	}
	// Perfil público, ou conta que já autorizou: o que falta é o nome no perfil
	for _, p := range []mesa.Profile{{Unnamed: true, ProfilePublic: &public}, {Unnamed: true, ProfilePublic: &private, Sharing: mesa.Sharing{Identity: true}}} {
		if got := whyUnnamed(p); !strings.Contains(got, "não tem nome nem apelido") || strings.Contains(got, "é privado e") {
			t.Errorf("sem nome no perfil: %q", got)
		}
	}
	if got := level(mesa.Profile{Tier: "Pinguim-azul", XP: 40}); got != "Pinguim-azul, 40 XP" {
		t.Errorf("level = %q", got)
	}
}

// Quem ligou a conta é reconhecido pelo apelido; sem nome informado pela MESA, o
// terminal reconhece o aluno sem mostrar o rótulo como se fosse um nome
func TestLinkedLineNamesOnlyWhoMESANamed(t *testing.T) {
	named := mesa.Profile{Nick: "fulana", Tier: "Pinguim-imperador", XP: 1200}
	if got, want := linkedLine(named), "Ligado à MESA como fulana, Pinguim-imperador, 1200 XP"; got != want {
		t.Errorf("linkedLine = %q, esperava %q", got, want)
	}
	unnamed := mesa.Profile{Nick: "[nome não informado pela MESA]", Unnamed: true, Tier: "Pinguim-rei", XP: 300}
	got := linkedLine(unnamed)
	if want := "Conta da LINUXtips ligada, Pinguim-rei, 300 XP"; got != want {
		t.Errorf("linkedLine sem nome = %q, esperava %q", got, want)
	}
	if strings.Contains(got, "[") {
		t.Errorf("o rótulo de nome não informado apareceu como nome: %q", got)
	}
}
