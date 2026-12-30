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
