package supervisor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"g0litellama/internal/platform"
)

func TestImplicitDefaultRunnerBecomesExplicitWhenConfigured(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	runtimeSupervisor := New(Config{Context: t.Context(), DefaultLiteRT: LiteRTConfig{Upstream: upstream.URL, Implicit: true}})
	runner, exists := runtimeSupervisor.Runner(DefaultMainRunnerID)
	if !exists || !runner.Implicit || runner.State != StateExternal {
		t.Fatalf("initial compatibility runner = %#v, present = %t", runner, exists)
	}
	if err := runtimeSupervisor.StartDefaultLiteRT(t.Context(), RuntimeModeRelease, LiteRTPatch{Upstream: upstream.URL}); err != nil {
		t.Fatal(err)
	}
	runner, exists = runtimeSupervisor.Runner(DefaultMainRunnerID)
	if !exists || runner.Implicit || runner.State != StateExternal {
		t.Fatalf("explicit external runner = %#v, present = %t", runner, exists)
	}
}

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
			command := buildLlamaServerCommand(context.Background(), "llama-server", snapshot, nil)
			if got := strings.Join(command.Args, " "); !strings.Contains(got, "--device "+test.commandID) {
				t.Fatalf("command = %q, want device %q", got, test.commandID)
			}
			cache := filepath.Join(t.TempDir(), "cache")
			cmd, err := (&Supervisor{llamaCacheDir: cache}).commandContext(context.Background(), command.Args, snapshot)
			if err != nil {
				t.Fatalf("command context: %v", err)
			}
			if test.environment != "" && !containsEnvironment(cmd.Env, test.environment) {
				t.Fatalf("runner environment is missing %q", test.environment)
			}
			if !containsEnvironment(cmd.Environ(), platform.LlamaCacheEnv+"="+cache) {
				t.Fatal("llama.cpp runner did not receive the configured cache")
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
