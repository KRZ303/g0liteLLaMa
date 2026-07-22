package supervisor

import (
	"context"
	"strings"
	"testing"
)

func TestLlamaDeviceSelectionUsesReportedIDAndOpenVINOTargetEnvironment(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name        string
		backend     Backend
		device      string
		commandID   string
		environment string
	}{
		{name: "CUDA", backend: BackendCUDA13, device: "CUDA1", commandID: "CUDA1"},
		{name: "OpenVINO", backend: BackendOpenVINO, device: "GPU.0", commandID: "OPENVINO0", environment: "GGML_OPENVINO_DEVICE=GPU.0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := RunnerSnapshot{
				Runtime: RuntimeLlamaCPP, Backend: test.backend, Device: test.device,
				ModelPath: "model.gguf", ModelID: "model", Host: "127.0.0.1", Port: 9999,
			}
			command := buildLlamaServerCommand(context.Background(), "llama-server", snapshot)
			if got := strings.Join(command.Args, " "); !strings.Contains(got, "--device "+test.commandID) {
				t.Fatalf("command = %q, want device %q", got, test.commandID)
			}
			cmd, err := commandContext(context.Background(), command.Args, snapshot)
			if err != nil {
				t.Fatalf("command context: %v", err)
			}
			if test.environment != "" && !containsEnvironment(cmd.Env, test.environment) {
				t.Fatalf("environment = %#v, want %q", cmd.Env, test.environment)
			}
		})
	}
}

func containsEnvironment(environment []string, want string) bool {
	for _, value := range environment {
		if value == want {
			return true
		}
	}
	return false
}
