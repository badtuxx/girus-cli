package k8s

import "testing"

// O kubectl port-forward escolhe um pod ao subir e encerra se ele não serve. A espera
// pelo serviço religa o port-forward morto na hora, e troca um vivo que não responde
// só de cinco em cinco tentativas.
func TestRestartDeadForward(t *testing.T) {
	running, start := forwardRunning, startForward
	t.Cleanup(func() { forwardRunning, startForward = running, start })

	alive := false
	started := 0
	forwardRunning = func(string) bool { return alive }
	startForward = func(namespace, service, ports, address string) {
		if namespace != "girus" || service != "girus-backend" || ports != "8080:8080" || address != "localhost" {
			t.Errorf("religou outra coisa: %s %s %s %s", namespace, service, ports, address)
		}
		started++
	}

	restartDeadForward(0, "girus", "girus-backend", "8080:8080", "localhost")
	if started != 1 {
		t.Fatalf("port-forward morto deveria ser religado na primeira tentativa: %d", started)
	}

	alive = true
	for attempt := 1; attempt < 4; attempt++ {
		restartDeadForward(attempt, "girus", "girus-backend", "8080:8080", "localhost")
	}
	if started != 1 {
		t.Fatalf("port-forward vivo foi trocado antes de cinco tentativas: %d", started)
	}
}
