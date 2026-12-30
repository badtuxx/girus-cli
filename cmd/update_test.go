package cmd

import (
	"reflect"
	"testing"
)

func TestRecreateClusterSteps(t *testing.T) {
	create := []string{"create", "cluster"}
	remove := []string{"delete", "cluster", "--force"}

	if got := recreateClusterSteps(true); !reflect.DeepEqual(got, [][]string{remove, create}) {
		t.Errorf("com cluster existente: %v", got)
	}
	if got := recreateClusterSteps(false); !reflect.DeepEqual(got, [][]string{create}) {
		t.Errorf("sem cluster: %v", got)
	}

	// Cada passo precisa resolver para um comando que faz algo, não para o grupo que só mostra ajuda
	for _, step := range recreateClusterSteps(true) {
		found, rest, err := rootCmd.Find(step)
		if err != nil {
			t.Fatalf("%v: %v", step, err)
		}
		if found.Name() != "cluster" {
			t.Errorf("%v resolveu para %q", step, found.CommandPath())
		}
		if err := found.ParseFlags(rest); err != nil {
			t.Errorf("%v: %v", step, err)
		}
	}
}

func TestFindChecksumOnlyAcceptsTheExactBinary(t *testing.T) {
	const sum = "ea031217a1ca038c7a34311e3affe9a03e809edf099c03371fd1c109834c183d"
	list := "863ed832d1b64156bf59a104238861f3a046f04eeb58b6eecbba337c996cfd3e  girus-cli-darwin-amd64\n" +
		"f7be4b6f9bff031956682ef1158d0a06bc3e6ec0749fd387a51c4bb3853f5837  girus-cli-darwin-arm64_1.0.0_darwin_arm64.sbom.json\n" +
		sum + "  girus-cli-darwin-arm64\n"
	got, err := findChecksum(list, "girus-cli-darwin-arm64")
	if err != nil || got != sum {
		t.Fatalf("checksum errado: %v %q", err, got)
	}
	if _, err := findChecksum(list, "girus-cli-linux-amd64"); err == nil {
		t.Fatal("aceitou um binário que não está na lista")
	}
	if _, err := findChecksum("abc  girus-cli-linux-amd64\n", "girus-cli-linux-amd64"); err == nil {
		t.Fatal("aceitou um checksum malformado")
	}
}
