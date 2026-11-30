package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"g0litellama/internal/server"
)

func TestSupervisorCreatesDefaultLiteRTRunner(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:    false,
			ModelID:   "gemma4-e2b",
			ModelFile: "models/litert/main/gemma-4-E2B-it.litertlm",
			Upstream:  "http://127.0.0.1:9999",
		},
	})

	snapshot := supervisor.Snapshot()
	if len(snapshot.Runners) != 1 {
		t.Fatalf("runner count = %d, want 1", len(snapshot.Runners))
	}

	runner := snapshot.Runners[0]
	if runner.ID != DefaultMainRunnerID {
		t.Fatalf("runner id = %q, want %q", runner.ID, DefaultMainRunnerID)
	}
	if runner.Runtime != RuntimeLiteRT || runner.Role != RoleMain {
		t.Fatalf("runner runtime/role = %q/%q, want litert/main", runner.Runtime, runner.Role)
	}
	if runner.State != StateExternal {
		t.Fatalf("runner state = %q, want external", runner.State)
	}
	if runner.Upstream != "http://127.0.0.1:9999" {
		t.Fatalf("upstream = %q, want configured external upstream", runner.Upstream)
	}

	status := supervisor.LegacyStatus()
	if status.State != string(StateExternal) {
		t.Fatalf("legacy state = %q, want external", status.State)
	}
	if status.ModelID != "gemma4-e2b" {
		t.Fatalf("legacy model id = %q", status.ModelID)
	}
	if status.Upstream != "http://127.0.0.1:9999" {
		t.Fatalf("legacy upstream = %q, want configured external upstream", status.Upstream)
	}
}

func TestSupervisorCanStartWithoutDefaultLiteRTRunner(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DisableDefaultLiteRT: true,
	})

	snapshot := supervisor.Snapshot()
	if len(snapshot.Runners) != 0 {
		t.Fatalf("runners = %#v, want no default runner", snapshot.Runners)
	}
	if _, ok := snapshot.Routes[RoleMain]; ok {
		t.Fatalf("main route = %q, want no default route", snapshot.Routes[RoleMain])
	}
}

func TestSupervisorEnforcesManagedLiteRTBoundary(t *testing.T) {
	t.Parallel()
	base := RunnerSpec{
		ID: "litert", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		Executable: "litert-lm", ModelPath: "/models/main.litertlm", ModelID: "main",
		Host: "127.0.0.1", Port: 9490, Launch: true,
		LiteRT: &LiteRTSettings{Backend: "cpu", UpstreamDefaults: []string{
			"maxNumTokens", "cache", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	}
	for _, test := range []struct {
		name   string
		goos   string
		goarch string
		mutate func(*RunnerSpec)
		want   string
	}{
		{"dedicated reranker", "darwin", "arm64", func(spec *RunnerSpec) { spec.Role = RoleReranking }, "selected main runner"},
		{"unsupported managed platform", "darwin", "amd64", func(*RunnerSpec) {}, "not available on darwin/amd64"},
		{"NPU outside Windows", "darwin", "arm64", func(spec *RunnerSpec) {
			spec.Backend = BackendNPU
			spec.LiteRT.Backend = "npu"
		}, "NPU is unavailable on darwin/arm64"},
		{"foreign backend", "darwin", "arm64", func(spec *RunnerSpec) { spec.Backend = BackendCUDA; spec.LiteRT.Backend = "cuda" }, "backend"},
		{"GPU decode on CPU", "darwin", "arm64", func(spec *RunnerSpec) {
			spec.LiteRT.GPUDecodeStepsPerSync = 7
			spec.LiteRT.UpstreamDefaults = []string{"maxNumTokens", "cache", "cpuThreadCount", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget"}
		}, "unsupported by the unmodified runtime"},
		{"cache path without disk", "darwin", "arm64", func(spec *RunnerSpec) { spec.LiteRT.CachePath = "/tmp/cache" }, "cachePath"},
		{"disk cache relative path", "darwin", "arm64", func(spec *RunnerSpec) {
			spec.LiteRT.Cache = "disk"
			spec.LiteRT.CachePath = "relative/cache"
			spec.LiteRT.UpstreamDefaults = []string{"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget"}
		}, "cachePath is unsupported"},
		{"disk cache traversal", "darwin", "arm64", func(spec *RunnerSpec) {
			spec.LiteRT.Cache = "disk"
			spec.LiteRT.CachePath = "/tmp/cache/../escape"
			spec.LiteRT.UpstreamDefaults = []string{"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget"}
		}, "cachePath is unsupported"},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := base
			spec.LiteRT = cloneLiteRTSettings(base.LiteRT)
			test.mutate(&spec)
			runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, PlatformOS: test.goos, PlatformArch: test.goarch})
			t.Cleanup(runtimeSupervisor.Close)
			if _, err := runtimeSupervisor.CreateRunner(spec); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("create error = %v, want %q", err, test.want)
			}
		})
	}

	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, PlatformOS: "darwin", PlatformArch: "arm64"})
	t.Cleanup(runtimeSupervisor.Close)
	external := RunnerSpec{
		ID: "external-reranker", Runtime: RuntimeLiteRT, Role: RoleReranking, Backend: BackendCPU,
		Launch: false, Upstream: "http://127.0.0.1:9491",
	}
	if _, err := runtimeSupervisor.CreateRunner(external); err != nil {
		t.Fatalf("explicit external runner rejected: %v", err)
	}
}

func TestSupervisorValidatesLiteRTMemoryCacheBackend(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name          string
		backend       Backend
		explicitCache bool
		wantErr       string
	}{
		{"CPU memory cache", BackendCPU, true, ""},
		{"GPU memory cache", BackendGPU, true, "LiteRT cache=memory requires the CPU backend; use cache=disk, cache=no, or upstream-default with the gpu backend"},
		{"NPU memory cache", BackendNPU, true, "LiteRT cache=memory requires the CPU backend; use cache=disk, cache=no, or upstream-default with the npu backend"},
		{"CPU upstream default", BackendCPU, false, ""},
		{"GPU upstream default", BackendGPU, false, ""},
		{"NPU upstream default", BackendNPU, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := RunnerSpec{
				ID: "litert", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: test.backend,
				Executable: "litert-lm", ModelPath: "/models/main.litertlm", ModelID: "main",
				Host: "127.0.0.1", Port: 9490, Launch: true,
			}
			if test.explicitCache {
				spec.LiteRT = &LiteRTSettings{Backend: string(test.backend), Cache: "memory", UpstreamDefaults: []string{
					"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
					"visionBackend", "audioBackend", "thinking", "thinkingBudget",
				}}
			}

			runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, PlatformOS: "windows", PlatformArch: "amd64"})
			t.Cleanup(runtimeSupervisor.Close)
			_, err := runtimeSupervisor.CreateRunner(spec)
			if test.wantErr == "" && err != nil {
				t.Fatalf("CreateRunner() error = %v", err)
			}
			if test.wantErr != "" && (err == nil || err.Error() != test.wantErr) {
				t.Fatalf("CreateRunner() error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestSupervisorNormalizesManagedNPUAndDefaultDiskCache(t *testing.T) {
	t.Parallel()

	modelPath := filepath.Join(string(filepath.Separator), "models", "main.litertlm")
	runtimeSupervisor := New(Config{
		DisableDefaultLiteRT: true,
		PlatformOS:           "windows",
		PlatformArch:         "amd64",
	})
	t.Cleanup(runtimeSupervisor.Close)

	id, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "litert-npu", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendNPU,
		Executable: "litert-lm", ModelPath: modelPath, ModelID: "main",
		Host: "127.0.0.1", Port: 9490, Launch: true,
		LiteRT: &LiteRTSettings{Backend: "npu", Cache: "disk", UpstreamDefaults: []string{
			"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	runner, _ := runtimeSupervisor.Runner(id)
	settings := runner.LiteRT
	if settings == nil || settings.Backend != "npu" || settings.VisionBackend != "npu" || settings.AudioBackend != "npu" {
		t.Fatalf("NPU settings = %#v", settings)
	}
	if settings.CachePath != "" {
		t.Fatalf("default cache path = %q", settings.CachePath)
	}
	if slices.Contains(settings.UpstreamDefaults, "visionBackend") || slices.Contains(settings.UpstreamDefaults, "audioBackend") {
		t.Fatalf("NPU attachment settings left at upstream defaults: %#v", settings.UpstreamDefaults)
	}
	registry := runtimeSupervisor.RunnerRegistry()
	if len(registry.Runners) != 1 || registry.Runners[0].LiteRT == nil || registry.Runners[0].LiteRT.CachePath != settings.CachePath {
		t.Fatalf("registry NPU settings = %#v", registry.Runners)
	}
}

func TestExternalRunnerCannotChooseLiteRTRuntimeCleanupPath(t *testing.T) {
	t.Parallel()
	victimDir := t.TempDir()
	victim := filepath.Join(victimDir, "keep")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(runtimeSupervisor.Close)
	id, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "external", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		Launch: false, Upstream: "http://127.0.0.1:9490",
		LiteRT: &LiteRTSettings{Backend: "cpu", ConfigPath: filepath.Join(victimDir, "config.json")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtimeSupervisor.CloseRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("runner-controlled config path removed unrelated data: %v", err)
	}
}

func TestManagedLiteRTRunnerInheritsDefaultsWhenDefaultRunnerIsDisabled(t *testing.T) {
	t.Parallel()

	defaultExecutable := "/release/litert-runtimes/selected/bin/litert-lm"
	defaultModel := "/release/models/litert/main/gemma.litertlm"
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Executable: defaultExecutable,
			ModelFile:  defaultModel,
		},
		DisableDefaultLiteRT: true,
	})
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "api-created-litert",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Port:    9494,
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	runner, ok := supervisor.Runner(id)
	if !ok {
		t.Fatalf("runner %q not found", id)
	}
	if runner.Executable != defaultExecutable || runner.ModelPath != defaultModel {
		t.Fatalf("runner executable/model = %q/%q, want retained defaults %q/%q", runner.Executable, runner.ModelPath, defaultExecutable, defaultModel)
	}
	if len(runner.Command) == 0 || runner.Command[0] != defaultExecutable {
		t.Fatalf("runner command = %#v, want rooted default executable", runner.Command)
	}
}

func TestManagedLiteRTRunnerInheritsDefaultsWhenUpdatedFromExternal(t *testing.T) {
	t.Parallel()

	defaultExecutable := "/release/litert-runtimes/selected/bin/litert-lm"
	defaultModel := "/release/models/litert/main/gemma.litertlm"
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Executable: defaultExecutable,
			ModelFile:  defaultModel,
		},
		DisableDefaultLiteRT: true,
	})
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-litert",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Port:     9494,
		Upstream: "http://127.0.0.1:9494",
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	launch := true
	if err := supervisor.UpdateRunner(id, RunnerPatch{Launch: &launch}); err != nil {
		t.Fatalf("update runner: %v", err)
	}
	runner, ok := supervisor.Runner(id)
	if !ok {
		t.Fatalf("runner %q not found", id)
	}
	if runner.Executable != defaultExecutable || runner.ModelPath != defaultModel {
		t.Fatalf("runner executable/model = %q/%q, want retained defaults %q/%q", runner.Executable, runner.ModelPath, defaultExecutable, defaultModel)
	}
}

func TestSupervisorRoutesByRunnerRole(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:   false,
			ModelID:  "gemma4-e2b",
			Upstream: "http://127.0.0.1:9381",
		},
	})
	embeddingID, err := supervisor.CreateRunner(RunnerSpec{
		Runtime:  RuntimeLlamaCPP,
		Role:     RoleEmbedding,
		Backend:  BackendCPU,
		ModelID:  "qwen3-embedding",
		Host:     "127.0.0.1",
		Port:     9391,
		Launch:   false,
		Upstream: "http://127.0.0.1:9391",
	})
	if err != nil {
		t.Fatalf("create embedding runner: %v", err)
	}

	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9381" {
		t.Fatalf("chat upstream = %q/%v, want default main", got, ok)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/embeddings"); !ok || got != "http://127.0.0.1:9391" {
		t.Fatalf("embedding upstream = %q/%v, want embedding runner", got, ok)
	}

	runner, ok := supervisor.Runner(embeddingID)
	if !ok {
		t.Fatalf("runner %q not found", embeddingID)
	}
	if runner.Role != RoleEmbedding || runner.State != StateExternal {
		t.Fatalf("runner = %#v, want external embedding runner", runner)
	}
}

func TestSupervisorRunnerReturnsClonedMutableFields(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "main-alias",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
		Command:  []string{"runner", "--port", "9491"},
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	supervisor.mu.Lock()
	supervisor.runners[runnerID].snapshot.Capabilities = map[string]string{"chat": "true"}
	supervisor.mu.Unlock()

	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	runner.Command[0] = "mutated"
	runner.Capabilities["chat"] = "mutated"

	again, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after mutation", runnerID)
	}
	if again.Command[0] != "runner" {
		t.Fatalf("command = %#v, want original command", again.Command)
	}
	if again.Capabilities["chat"] != "true" {
		t.Fatalf("capabilities = %#v, want original capabilities", again.Capabilities)
	}
}

func TestSupervisorSnapshotReturnsClonedMutableFields(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "snapshot-alias",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
		Command:  []string{"runner", "--port", "9491"},
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	supervisor.mu.Lock()
	supervisor.runners[runnerID].snapshot.Capabilities = map[string]string{"chat": "true"}
	supervisor.mu.Unlock()

	snapshot := supervisor.Snapshot()
	if len(snapshot.Runners) != 1 {
		t.Fatalf("runner count = %d, want 1", len(snapshot.Runners))
	}
	snapshot.Runners[0].Command[0] = "mutated"
	snapshot.Runners[0].Capabilities["chat"] = "mutated"

	again := supervisor.Snapshot()
	if again.Runners[0].Command[0] != "runner" {
		t.Fatalf("command = %#v, want original command", again.Runners[0].Command)
	}
	if again.Runners[0].Capabilities["chat"] != "true" {
		t.Fatalf("capabilities = %#v, want original capabilities", again.Runners[0].Capabilities)
	}
}

func TestSupervisorRouteRunnerSwitchesActiveRoleRoute(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	firstID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "main-one",
		Runtime:  RuntimeLlamaCPP,
		Role:     RoleMain,
		Backend:  BackendCPU,
		ModelID:  "main-one",
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
	})
	if err != nil {
		t.Fatalf("create first main runner: %v", err)
	}
	secondID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "main-two",
		Runtime:  RuntimeLlamaCPP,
		Role:     RoleMain,
		Backend:  BackendCPU,
		ModelID:  "main-two",
		Host:     "127.0.0.1",
		Port:     9492,
		Launch:   false,
		Upstream: "http://127.0.0.1:9492",
	})
	if err != nil {
		t.Fatalf("create second main runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9492" {
		t.Fatalf("initial main route = %q/%v, want second runner", got, ok)
	}

	runner, err := supervisor.RouteRunner(RoleMain, firstID)
	if err != nil {
		t.Fatalf("route first runner: %v", err)
	}
	if runner.ID != firstID {
		t.Fatalf("routed runner = %q, want %q", runner.ID, firstID)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("main route = %q/%v, want first runner", got, ok)
	}
	if _, err := supervisor.RouteRunner(RoleEmbedding, secondID); err == nil {
		t.Fatalf("route role mismatch error = nil, want error")
	}
}

func TestSupervisorManagedCreatedRouteDoesNotReplaceExternal(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	if _, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-main",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
	}); err != nil {
		t.Fatalf("create external main runner: %v", err)
	}

	if _, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "managed-main",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    9492,
		Launch:  true,
	}); err != nil {
		t.Fatalf("create managed main runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("main route = %q/%v, want original external runner", got, ok)
	}

	replacementID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-main-replacement",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Host:     "127.0.0.1",
		Port:     9493,
		Launch:   false,
		Upstream: "http://127.0.0.1:9493",
	})
	if err != nil {
		t.Fatalf("create intentional external route replacement: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9493" {
		t.Fatalf("main route = %q/%v, want external replacement %q", got, ok, replacementID)
	}

	updateID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-embedding-update",
		Runtime:  RuntimeLiteRT,
		Role:     RoleEmbedding,
		Host:     "127.0.0.1",
		Port:     9494,
		Launch:   false,
		Upstream: "http://127.0.0.1:9494",
	})
	if err != nil {
		t.Fatalf("create external runner for update conflict: %v", err)
	}
	launch := true
	if err := supervisor.UpdateRunner(updateID, RunnerPatch{
		Role:   RoleMain,
		Port:   intPtr(9495),
		Launch: &launch,
	}); err != nil {
		t.Fatalf("update managed main runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9493" {
		t.Fatalf("main route after managed update = %q/%v, want external replacement", got, ok)
	}
}

func TestSupervisorManagedCreateDoesNotStealExternalRoute(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	if _, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-main",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
	}); err != nil {
		t.Fatalf("create external main runner: %v", err)
	}
	if _, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "managed-main-created",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    9492,
		Launch:  true,
	}); err != nil {
		t.Fatalf("create managed main runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("main route = %q/%v, want original external runner", got, ok)
	}
}

func TestSupervisorManagedRunnerRoutesOnlyAfterStart(t *testing.T) {
	t.Parallel()

	exe, _ := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "managed-start-route",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "gemma-route",
		Host:       "127.0.0.1",
		Port:       9497,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); ok {
		t.Fatalf("main route before start = %q/%v, want no route", got, ok)
	}
	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start managed runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9497" {
		t.Fatalf("main route after start = %q/%v, want managed runner", got, ok)
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok || runner.State != StateRunning || runner.Health != HealthHealthy {
		t.Fatalf("runner after successful start = %#v/%v, want running and healthy", runner, ok)
	}
	stopCtx, cancelStop := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelStop()
	if err := supervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatalf("stop managed runner: %v", err)
	}
}

func TestSupervisorCloseRunnerRemovesOnlyOwnedRoute(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DisableDefaultLiteRT: true,
	})
	firstID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "embedding-one",
		Runtime:  RuntimeLlamaCPP,
		Role:     RoleEmbedding,
		Backend:  BackendCPU,
		ModelID:  "qwen3-embedding-one",
		Host:     "127.0.0.1",
		Port:     9496,
		Launch:   false,
		Upstream: "http://127.0.0.1:9496",
	})
	if err != nil {
		t.Fatalf("create first embedding runner: %v", err)
	}
	secondID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "embedding-two",
		Runtime:  RuntimeLlamaCPP,
		Role:     RoleEmbedding,
		Backend:  BackendCPU,
		ModelID:  "qwen3-embedding-two",
		Host:     "127.0.0.1",
		Port:     9497,
		Launch:   false,
		Upstream: "http://127.0.0.1:9497",
	})
	if err != nil {
		t.Fatalf("create second embedding runner: %v", err)
	}

	closed, err := supervisor.CloseRunner(context.Background(), firstID)
	if err != nil {
		t.Fatalf("close first runner: %v", err)
	}
	if closed.ID != firstID {
		t.Fatalf("closed runner id = %q, want %q", closed.ID, firstID)
	}
	if _, ok := supervisor.Runner(firstID); ok {
		t.Fatalf("runner %q should be removed after close", firstID)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/embeddings"); !ok || got != "http://127.0.0.1:9497" {
		t.Fatalf("embedding route = %q/%v, want second runner route", got, ok)
	}

	if _, err := supervisor.CloseRunner(context.Background(), secondID); err != nil {
		t.Fatalf("close second runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/embeddings"); ok {
		t.Fatalf("embedding route = %q/%v, want no route after routed runner closes", got, ok)
	}
	if _, err := supervisor.CloseRunner(context.Background(), "missing-runner"); err == nil {
		t.Fatalf("close missing runner error = nil, want not found")
	}
}

func TestSupervisorRejectsDuplicateManagedEndpoint(t *testing.T) {
	t.Parallel()

	port := freeLocalPort(t)
	endpoint := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	supervisor := New(Config{DisableDefaultLiteRT: true})
	firstID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "managed-one",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    port,
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create first managed runner: %v", err)
	}

	_, err = supervisor.CreateRunner(RunnerSpec{
		ID:      "managed-two",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    port,
		Launch:  true,
	})
	if err == nil {
		t.Fatal("create duplicate managed runner error = nil, want endpoint conflict")
	}
	if !strings.Contains(err.Error(), endpoint) || !strings.Contains(err.Error(), firstID) {
		t.Fatalf("duplicate create error = %q, want endpoint %q and runner %q", err.Error(), endpoint, firstID)
	}

	externalID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-same-endpoint",
		Runtime:  RuntimeLiteRT,
		Role:     RoleMain,
		Host:     "127.0.0.1",
		Port:     port,
		Launch:   false,
		Upstream: "http://" + endpoint,
	})
	if err != nil {
		t.Fatalf("create external runner on existing endpoint: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), externalID); err != nil {
		t.Fatalf("start external runner on existing endpoint: %v", err)
	}

	launch := true
	err = supervisor.UpdateRunner(externalID, RunnerPatch{Launch: &launch})
	if err == nil {
		t.Fatal("enable managed launch for duplicate runner error = nil, want endpoint conflict")
	}
	if !strings.Contains(err.Error(), endpoint) || !strings.Contains(err.Error(), firstID) {
		t.Fatalf("duplicate update error = %q, want endpoint %q and runner %q", err.Error(), endpoint, firstID)
	}
	runner, ok := supervisor.Runner(externalID)
	if !ok {
		t.Fatalf("runner %q not found after rejected update", externalID)
	}
	if runner.Launch || runner.State != StateExternal {
		t.Fatalf("runner after rejected update = launch %v state %q, want external", runner.Launch, runner.State)
	}
}

func TestSupervisorRejectsInvalidRunnerBackendAndPort(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	for _, tt := range []struct {
		name string
		spec RunnerSpec
		want string
	}{
		{
			name: "unsupported backend",
			spec: RunnerSpec{
				ID:      "bad-backend",
				Runtime: RuntimeLiteRT,
				Role:    RoleMain,
				Backend: "quantum",
				Host:    "127.0.0.1",
				Port:    9491,
				Launch:  false,
			},
			want: `unsupported runner backend "quantum"`,
		},
		{
			name: "zero port",
			spec: RunnerSpec{
				ID:      "zero-port",
				Runtime: RuntimeLiteRT,
				Role:    RoleMain,
				Backend: BackendCPU,
				Host:    "127.0.0.1",
				Port:    0,
				Launch:  false,
			},
			want: "runner port must be between 1 and 65535",
		},
		{
			name: "too high port",
			spec: RunnerSpec{
				ID:      "high-port",
				Runtime: RuntimeLiteRT,
				Role:    RoleMain,
				Backend: BackendCPU,
				Host:    "127.0.0.1",
				Port:    70000,
				Launch:  false,
			},
			want: "runner port must be between 1 and 65535",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := supervisor.CreateRunner(tt.spec)
			if err == nil {
				t.Fatal("create runner error = nil, want validation error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("create error = %q, want %q", err.Error(), tt.want)
			}
		})
	}

	validID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "valid-cuda13",
		Runtime: RuntimeLlamaCPP,
		Role:    RoleMain,
		Backend: "cuda13",
		Host:    "127.0.0.1",
		Port:    9492,
		Launch:  false,
	})
	if err != nil {
		t.Fatalf("create valid cuda13 runner: %v", err)
	}
	err = supervisor.UpdateRunner(validID, RunnerPatch{Backend: "quantum"})
	if err == nil {
		t.Fatal("update invalid backend error = nil, want validation error")
	}
	if !strings.Contains(err.Error(), `unsupported runner backend "quantum"`) {
		t.Fatalf("update backend error = %q", err.Error())
	}
	err = supervisor.UpdateRunner(validID, RunnerPatch{Port: intPtr(70000)})
	if err == nil {
		t.Fatal("update invalid port error = nil, want validation error")
	}
	if !strings.Contains(err.Error(), "runner port must be between 1 and 65535") {
		t.Fatalf("update port error = %q", err.Error())
	}
	err = supervisor.UpdateRunner(validID, RunnerPatch{Port: intPtr(0)})
	if err != nil {
		t.Fatalf("explicit external upstream should allow zero metadata port: %v", err)
	}
}

func TestSupervisorRejectsInvalidExternalRunnerUpstreams(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		upstream string
	}{
		{name: "malformed", upstream: "http://[::1"},
		{name: "missing scheme", upstream: "127.0.0.1:9491"},
		{name: "missing host", upstream: "http:///v1"},
		{name: "missing hostname", upstream: "http://:9491"},
		{name: "zero port", upstream: "http://127.0.0.1:0"},
		{name: "too high port", upstream: "http://127.0.0.1:99999"},
		{name: "unsupported scheme", upstream: "ftp://127.0.0.1:9491"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			supervisor := New(Config{DisableDefaultLiteRT: true})
			_, err := supervisor.CreateRunner(RunnerSpec{
				ID:       "bad-upstream",
				Runtime:  RuntimeLiteRT,
				Role:     RoleMain,
				Backend:  BackendCPU,
				Host:     "127.0.0.1",
				Port:     9491,
				Launch:   false,
				Upstream: tt.upstream,
			})
			if err == nil {
				t.Fatal("create runner error = nil, want upstream validation error")
			}
			if !strings.Contains(err.Error(), "invalid runner upstream") {
				t.Fatalf("create error = %q, want invalid runner upstream", err.Error())
			}
		})
	}
}

func TestSupervisorRejectsInvalidExternalRunnerUpstreamUpdate(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-embedding",
		Runtime:  RuntimeLiteRT,
		Role:     RoleEmbedding,
		Backend:  BackendCPU,
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	err = supervisor.UpdateRunner(runnerID, RunnerPatch{Upstream: "http://[::1"})
	if err == nil {
		t.Fatal("update runner error = nil, want upstream validation error")
	}
	if !strings.Contains(err.Error(), "invalid runner upstream") {
		t.Fatalf("update error = %q, want invalid runner upstream", err.Error())
	}
	if got, ok := supervisor.UpstreamForPath("/v1/embeddings"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("embedding upstream = %q/%v, want original upstream", got, ok)
	}
}

func TestSupervisorRejectsPreexistingEndpointBeforeReady(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"object":"list","data":[]}`)
	}))
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	host, portText, err := net.SplitHostPort(serverURL.Host)
	if err != nil {
		t.Fatalf("split server host: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}

	exe, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "occupied-endpoint",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "gemma4-gguf",
		Host:       host,
		Port:       port,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}

	err = supervisor.StartRunner(context.Background(), runnerID)
	if err == nil {
		t.Fatal("start runner on occupied endpoint error = nil, want endpoint conflict")
	}
	if endpoint := net.JoinHostPort(host, portText); !strings.Contains(err.Error(), endpoint) {
		t.Fatalf("occupied endpoint error = %q, want endpoint %q", err.Error(), endpoint)
	}
	if _, statErr := os.Stat(argsFile); !os.IsNotExist(statErr) {
		t.Fatalf("helper args file exists after rejected start: %v", statErr)
	}

	externalID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "external-preexisting-endpoint",
		Runtime:  RuntimeLiteRT,
		Role:     RoleEmbedding,
		Host:     host,
		Port:     port,
		Launch:   false,
		Upstream: server.URL,
	})
	if err != nil {
		t.Fatalf("create external runner on pre-existing endpoint: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), externalID); err != nil {
		t.Fatalf("start external runner on pre-existing endpoint: %v", err)
	}
}

func TestSupervisorRejectedDefaultLiteRTManagedStartIsNotRouteable(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[]}`)
	}))
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	host, portText, err := net.SplitHostPort(serverURL.Host)
	if err != nil {
		t.Fatalf("split server host: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}

	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:   false,
			Upstream: "http://127.0.0.1:9381",
		},
	})
	launch := true
	err = supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeRelease, LiteRTPatch{
		Launch: &launch,
		Host:   host,
		Port:   port,
	})
	if err == nil {
		t.Fatal("start default LiteRT on occupied endpoint error = nil, want endpoint conflict")
	}
	if endpoint := net.JoinHostPort(host, portText); !strings.Contains(err.Error(), endpoint) {
		t.Fatalf("occupied endpoint error = %q, want endpoint %q", err.Error(), endpoint)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); ok {
		t.Fatalf("chat upstream = %q/%v after rejected managed start, want no route", got, ok)
	}
	runner, ok := supervisor.Runner(DefaultMainRunnerID)
	if !ok {
		t.Fatalf("default runner not found")
	}
	if runner.State != StateUnavailable || runner.LastError == "" {
		t.Fatalf("default runner state/error = %q/%q, want unavailable with error", runner.State, runner.LastError)
	}
}

func TestSupervisorWaitForRunnerReadyChecksProcessExitAfterProbe(t *testing.T) {
	t.Parallel()

	done := make(chan error, 1)
	exitErr := fmt.Errorf("bind: address already in use")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		select {
		case done <- exitErr:
		default:
		}
		fmt.Fprint(w, `{"object":"list","data":[]}`)
	}))
	defer server.Close()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	_, err := supervisor.waitForRunnerReady(context.Background(), server.URL, done, "")
	if err == nil {
		t.Fatal("ready error = nil, want process exit after probe")
	}
	if !strings.Contains(err.Error(), "exited before serving") ||
		!strings.Contains(err.Error(), exitErr.Error()) {
		t.Fatalf("ready error = %v, want process exit with %v", err, exitErr)
	}
}

func TestStopStartedProcessReturnsWhenDoneNeverReportsAfterKill(t *testing.T) {
	oldInterrupt := interruptStartedProcess
	oldKill := killStartedProcess
	oldGrace := stopGracePeriod
	oldPostKill := stopPostKillWait
	t.Cleanup(func() {
		interruptStartedProcess = oldInterrupt
		killStartedProcess = oldKill
		stopGracePeriod = oldGrace
		stopPostKillWait = oldPostKill
	})
	interruptStartedProcess = func(*exec.Cmd) {}
	killStartedProcess = func(*exec.Cmd) {}
	stopGracePeriod = time.Millisecond
	stopPostKillWait = 10 * time.Millisecond

	err := stopStartedProcess(context.Background(), &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}, make(chan error))
	if err == nil {
		t.Fatal("stopStartedProcess error = nil, want bounded post-kill wait error")
	}
	if !strings.Contains(err.Error(), "did not exit after kill") {
		t.Fatalf("stopStartedProcess error = %v, want post-kill timeout", err)
	}
}

func TestWindowsStopWaitsForThreeSecondExit(t *testing.T) {
	oldInterrupt, oldKill := interruptStartedProcess, killStartedProcess
	oldGrace, oldPostKill := stopGracePeriod, stopPostKillWait
	t.Cleanup(func() {
		interruptStartedProcess, killStartedProcess = oldInterrupt, oldKill
		stopGracePeriod, stopPostKillWait = oldGrace, oldPostKill
	})
	interruptStartedProcess, killStartedProcess = func(*exec.Cmd) {}, func(*exec.Cmd) {}
	stopGracePeriod = 0
	stopPostKillWait = postKillWaitForOS("windows")
	if stopPostKillWait != 10*time.Second {
		t.Fatalf("Windows post-kill wait = %v, want 10 seconds", stopPostKillWait)
	}
	cmd := &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}
	done := make(chan error, 1)
	timer := time.AfterFunc(3*time.Second, func() { done <- nil })
	defer timer.Stop()
	if err := stopStartedProcess(t.Context(), cmd, done); err != nil {
		t.Fatalf("stop before the Windows wait limit: %v", err)
	}
}

func TestSupervisorWaitRecoversPanic(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	done := make(chan error, 1)

	supervisor.wait(context.Background(), "missing-runner", nil, done)

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "runner wait panic") {
			t.Fatalf("wait error = %v, want recovered panic", err)
		}
	default:
		t.Fatal("wait did not report recovered panic")
	}
}

func TestSupervisorCloseRunnerStopsManagedProcessAndRemovesRunner(t *testing.T) {
	t.Parallel()

	exe, _ := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
	})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "main-llamacpp-close",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "gemma4-close",
		Host:       "127.0.0.1",
		Port:       9498,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start managed runner: %v", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9498" {
		t.Fatalf("chat route = %q/%v, want managed runner", got, ok)
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	closed, err := supervisor.CloseRunner(closeCtx, runnerID)
	if err != nil {
		t.Fatalf("close managed runner: %v", err)
	}
	if closed.ID != runnerID || closed.PID == 0 {
		t.Fatalf("closed runner = %#v, want snapshot with managed process pid", closed)
	}
	if _, ok := supervisor.Runner(runnerID); ok {
		t.Fatalf("runner %q should be removed after close", runnerID)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); ok {
		t.Fatalf("chat route = %q/%v, want no route after close", got, ok)
	}
}

func TestSupervisorUpdatesStoppedRunnerSettings(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:   false,
			ModelID:  "gemma4-e2b",
			Upstream: "http://127.0.0.1:9381",
		},
	})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:        "embedding-llamacpp",
		Runtime:   RuntimeLlamaCPP,
		Role:      RoleEmbedding,
		Backend:   BackendGPU,
		ModelPath: "models/llamacpp/embedding/Qwen3-Embedding-0.6B-q8_0.gguf",
		ModelID:   "qwen3-embedding",
		Host:      "127.0.0.1",
		Port:      9492,
		Launch:    false,
		Upstream:  "http://127.0.0.1:9492",
	})
	if err != nil {
		t.Fatalf("create embedding runner: %v", err)
	}

	launch := true
	verbose := true
	err = supervisor.UpdateRunner(runnerID, RunnerPatch{
		Backend:   BackendCPU,
		Port:      intPtr(9592),
		Launch:    &launch,
		Verbose:   &verbose,
		ModelID:   "qwen3-embedding-cpu",
		ModelPath: "models/llamacpp/embedding-cpu.gguf",
	})
	if err != nil {
		t.Fatalf("update runner: %v", err)
	}

	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	if runner.Backend != BackendCPU {
		t.Fatalf("backend = %q, want cpu", runner.Backend)
	}
	if runner.Port != 9592 {
		t.Fatalf("port = %d, want 9592", runner.Port)
	}
	if runner.ModelID != "qwen3-embedding-cpu" {
		t.Fatalf("model id = %q", runner.ModelID)
	}
	if runner.ModelPath != "models/llamacpp/embedding-cpu.gguf" {
		t.Fatalf("model path = %q", runner.ModelPath)
	}
	if !runner.Launch {
		t.Fatalf("launch = false, want true")
	}
	if !runner.Verbose {
		t.Fatalf("verbose = false, want true")
	}
	if runner.State != StateCreated {
		t.Fatalf("state = %q, want created after enabling managed launch", runner.State)
	}
	if runner.Upstream != "http://127.0.0.1:9592" {
		t.Fatalf("upstream = %q, want patched managed upstream", runner.Upstream)
	}
}

func TestSupervisorPreviewsAndUsesEditedRunnerCommand(t *testing.T) {
	exe, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	port := freeLocalPort(t)
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
	})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "main-llamacpp-command",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "gemma4-gguf",
		Host:       "127.0.0.1",
		Port:       port,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	preview, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	wantDefault := []string{
		exe,
		"-m",
		modelPath,
		"--alias",
		"gemma4-gguf",
		"--host",
		"127.0.0.1",
		"--port",
		strconv.Itoa(port),
	}
	if len(preview.Command) < len(wantDefault) ||
		!reflect.DeepEqual(preview.Command[:len(wantDefault)], wantDefault) {
		t.Fatalf("default command preview = %#v, want prefix %#v", preview.Command, wantDefault)
	}

	overrideLine := fmt.Sprintf(
		"%s --host 127.0.0.1 --port %d --alias edited --sentinel 'two words'",
		shellQuote(exe),
		port,
	)
	if err := supervisor.UpdateRunner(runnerID, RunnerPatch{CommandLine: &overrideLine}); err != nil {
		t.Fatalf("update command override: %v", err)
	}
	edited, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after command edit", runnerID)
	}
	wantOverride := []string{
		exe,
		"--host",
		"127.0.0.1",
		"--port",
		strconv.Itoa(port),
		"--alias",
		"edited",
		"--sentinel",
		"two words",
	}
	if !reflect.DeepEqual(edited.Command, wantOverride) {
		t.Fatalf("edited command preview = %#v, want %#v", edited.Command, wantOverride)
	}

	var childOutput bytes.Buffer
	supervisor.stdoutTee = &childOutput
	supervisor.stderrTee = &childOutput
	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start runner with edited command: %v", err)
	}
	args := readHelperArgs(t, argsFile, &childOutput, 1)
	if !strings.Contains(args, "--alias edited") || !strings.Contains(args, "--sentinel two words") {
		t.Fatalf("helper args = %q, want edited command args", args)
	}
	running, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after start", runnerID)
	}
	if !reflect.DeepEqual(running.Command, wantOverride) {
		t.Fatalf("running command = %#v, want override %#v", running.Command, wantOverride)
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := supervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatalf("stop runner: %v", err)
	}
}

func TestSupervisorDefaultCommandPreviewDoesNotProveExecutableExists(t *testing.T) {
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	missingExe := filepath.Join(t.TempDir(), "missing-llama-server")
	port := freeLocalPort(t)
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "main-missing-preview",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: missingExe,
		ModelPath:  modelPath,
		ModelID:    "gemma4-gguf",
		Host:       "127.0.0.1",
		Port:       port,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	preview, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	if len(preview.Command) == 0 || preview.Command[0] != missingExe {
		t.Fatalf("preview command = %#v, want missing executable first", preview.Command)
	}

	err = supervisor.StartRunner(context.Background(), runnerID)
	if err == nil {
		t.Fatal("start missing executable error = nil")
	}
	if !strings.Contains(err.Error(), "llama-server executable was not found") ||
		!strings.Contains(err.Error(), filepath.Base(missingExe)) {
		t.Fatalf("start error = %q, want actionable missing executable", err.Error())
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after failed start", runnerID)
	}
	if runner.State != StateUnavailable || !strings.Contains(runner.LastError, filepath.Base(missingExe)) {
		t.Fatalf("runner state/error = %q/%q, want unavailable with executable error", runner.State, runner.LastError)
	}
}

func TestSplitCommandLinePreservesWindowsPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		line string
		want []string
	}{
		{
			name: "windows model path",
			line: `runner --model C:\models\file.litertlm`,
			want: []string{"runner", "--model", `C:\models\file.litertlm`},
		},
		{
			name: "quoted windows paths with spaces",
			line: `"C:\Program Files\LiteRT\litert-lm.exe" --model "C:\model dir\file.litertlm"`,
			want: []string{`C:\Program Files\LiteRT\litert-lm.exe`, "--model", `C:\model dir\file.litertlm`},
		},
		{
			name: "supported escapes",
			line: `runner --name two\ words --label "quoted \"value\""`,
			want: []string{"runner", "--name", "two words", "--label", `quoted "value"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := splitCommandLine(tt.line)
			if err != nil {
				t.Fatalf("split command line: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("split command line = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestSupervisorSerializesConcurrentStarts(t *testing.T) {
	t.Parallel()

	exe, argsFile := writeLiteRTHelper(t)
	var childOutput bytes.Buffer
	logs := server.NewLogBroadcaster(16)
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:     true,
			Executable: exe,
			Host:       "127.0.0.1",
			Port:       9481,
			ModelID:    "gemma4-e2b",
		},
		Logs:        logs,
		StdoutTee:   &childOutput,
		StderrTee:   &childOutput,
		ImportModel: false,
	})
	ctx := context.Background()

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- supervisor.StartRunner(ctx, DefaultMainRunnerID)
		}()
	}
	wg.Wait()
	close(errs)
	started := 0
	for err := range errs {
		if err == nil {
			started++
			continue
		}
		if !strings.Contains(err.Error(), "starting") {
			t.Fatalf("start runner: %v", err)
		}
	}
	if started != 1 {
		t.Fatalf("successful starts = %d, want 1", started)
	}

	args := readHelperArgs(t, argsFile, &childOutput, 1)
	if count := strings.Count(args, "serve --host 127.0.0.1 --port 9481"); count != 1 {
		t.Fatalf("serve invocation count = %d, want 1; args = %q", count, args)
	}

	stopCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := supervisor.StopRunner(stopCtx, DefaultMainRunnerID); err != nil {
		t.Fatalf("stop runner: %v", err)
	}
	if state := supervisor.LegacyStatus().State; state != string(StateStopped) {
		t.Fatalf("state = %q, want stopped", state)
	}
}

func TestSupervisorStartsLlamaCPPMainRunner(t *testing.T) {
	t.Parallel()

	exe, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	var childOutput bytes.Buffer
	var persisted RunnerRegistry
	logs := server.NewLogBroadcaster(16)
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		Logs:                 logs,
		StdoutTee:            &childOutput,
		StderrTee:            &childOutput,
		PersistFirstHealthy: func(registry RunnerRegistry) error {
			persisted = registry
			return nil
		},
	})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "main-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendMetal,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "gemma4-gguf",
		Host:       "127.0.0.1",
		Port:       9491,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create llama runner: %v", err)
	}

	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start llama runner: %v", err)
	}
	running, _ := supervisor.Runner(runnerID)
	if running.FirstHealthyAt.IsZero() || len(persisted.Runners) != 1 ||
		!running.FirstHealthyAt.Equal(persisted.Runners[0].FirstHealthyAt) {
		t.Fatalf("running first healthy check %v, persisted registry %+v", running.FirstHealthyAt, persisted)
	}
	logs.Publish("runner:"+runnerID, "stdout", "old selected log")
	logs.Publish("runner:sibling", "stdout", "sibling log")
	args := readHelperArgs(t, argsFile, &childOutput, 1)
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("chat upstream = %q/%v, want llama runner", got, ok)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := supervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatalf("stop llama runner: %v", err)
	}
	stopped, _ := supervisor.Runner(runnerID)
	if !stopped.FirstHealthyAt.Equal(running.FirstHealthyAt) {
		t.Fatalf("stopped first healthy check = %v, want %v", stopped.FirstHealthyAt, running.FirstHealthyAt)
	}
	if issues := supervisor.RestoreRegistry(persisted); len(issues) != 0 {
		t.Fatalf("restore healthy runner: %v", issues)
	}
	restored, _ := supervisor.Runner(runnerID)
	if restored.State != StateCreated || !restored.FirstHealthyAt.Equal(running.FirstHealthyAt) {
		t.Fatalf("restored runner state and first healthy check = %s, %v", restored.State, restored.FirstHealthyAt)
	}
	remaining := logs.Snapshot()
	if len(remaining) != 1 || remaining[0].Source != "runner:sibling" {
		t.Fatalf("stop cleared wrong log sources: %#v", remaining)
	}

	for _, want := range []string{
		"-m " + modelPath,
		"--alias gemma4-gguf",
		"--host 127.0.0.1",
		"--port 9491",
		"--n-gpu-layers 999",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("llama args = %q, want %q", args, want)
		}
	}
}

func TestSupervisorStartsLlamaCPPEmbeddingRunner(t *testing.T) {
	t.Parallel()

	exe, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "embedding.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	var childOutput bytes.Buffer
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{Launch: false, Host: "127.0.0.1", Port: 9381},
		StdoutTee:     &childOutput,
		StderrTee:     &childOutput,
	})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "embedding-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleEmbedding,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "qwen3-embedding",
		Host:       "127.0.0.1",
		Port:       9492,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create embedding runner: %v", err)
	}

	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start embedding runner: %v", err)
	}
	args := readHelperArgs(t, argsFile, &childOutput, 1)
	if got, ok := supervisor.UpstreamForPath("/v1/embeddings"); !ok || got != "http://127.0.0.1:9492" {
		t.Fatalf("embedding upstream = %q/%v, want embedding runner", got, ok)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := supervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatalf("stop embedding runner: %v", err)
	}

	for _, want := range []string{"--embedding", "--pooling last"} {
		if !strings.Contains(args, want) {
			t.Fatalf("embedding args = %q, want %q", args, want)
		}
	}
	if strings.Contains(args, "--reranking") {
		t.Fatalf("embedding args = %q, should not include reranking", args)
	}
}

func TestSupervisorStartsLlamaCPPRerankRunner(t *testing.T) {
	t.Parallel()

	exe, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "rerank.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	var childOutput bytes.Buffer
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{Launch: false, Host: "127.0.0.1", Port: 9381},
		StdoutTee:     &childOutput,
		StderrTee:     &childOutput,
	})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "rerank-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleReranking,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "qwen3-reranker-q4km",
		Host:       "127.0.0.1",
		Port:       9493,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create rerank runner: %v", err)
	}

	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start rerank runner: %v", err)
	}
	args := readHelperArgs(t, argsFile, &childOutput, 1)
	if got, ok := supervisor.UpstreamForPath("/v1/rerank"); !ok || got != "http://127.0.0.1:9493" {
		t.Fatalf("rerank upstream = %q/%v, want rerank runner", got, ok)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := supervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatalf("stop rerank runner: %v", err)
	}

	for _, want := range []string{"--embedding", "--pooling rank", "--reranking"} {
		if !strings.Contains(args, want) {
			t.Fatalf("rerank args = %q, want %q", args, want)
		}
	}
}

func TestSupervisorRejectsLlamaRunnerThatExitsBeforeServing(t *testing.T) {
	t.Parallel()

	exe := writeLlamaExitHelper(t)
	modelPath := filepath.Join(t.TempDir(), "broken.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "broken-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "broken",
		Host:       "127.0.0.1",
		Port:       9494,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create llama runner: %v", err)
	}

	err = supervisor.StartRunner(context.Background(), runnerID)
	if err == nil {
		t.Fatal("start llama runner error = nil, want process exit error")
	}
	if !strings.Contains(err.Error(), "exited before serving") {
		t.Fatalf("start llama runner error = %v, want exited before serving", err)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); ok {
		t.Fatalf("chat upstream = %q/%v, want no route for exited runner", got, ok)
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	if runner.State != StateExited {
		t.Fatalf("runner state = %q, want exited", runner.State)
	}
}

func TestSupervisorKeepsManagedRunnerAliveAfterCallerContextCancel(t *testing.T) {
	t.Parallel()

	exe, _ := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "context-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "context-test",
		Host:       "127.0.0.1",
		Port:       9495,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create llama runner: %v", err)
	}

	startCtx, cancelStart := context.WithCancel(context.Background())
	if err := supervisor.StartRunner(startCtx, runnerID); err != nil {
		t.Fatalf("start llama runner: %v", err)
	}
	cancelStart()
	time.Sleep(200 * time.Millisecond)

	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	if runner.State != StateRunning {
		t.Fatalf("runner state after caller context cancel = %q, want running", runner.State)
	}
	if got, ok := supervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9495" {
		t.Fatalf("chat upstream after caller context cancel = %q/%v, want live route", got, ok)
	}

	stopCtx, cancelStop := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelStop()
	if err := supervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatalf("stop llama runner: %v", err)
	}
}

func TestSupervisorStopRunnerIgnoresCallerCancelAndReleasesOperationLock(t *testing.T) {
	exe, _ := writeLlamaIgnoreInterruptHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "stop-context-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "context-stop-test",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create llama runner: %v", err)
	}
	otherID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "independent-external",
		Runtime:  RuntimeLiteRT,
		Role:     RoleEmbedding,
		Host:     "127.0.0.1",
		Port:     freeLocalPort(t),
		Launch:   false,
		Upstream: "http://127.0.0.1:9499",
	})
	if err != nil {
		t.Fatalf("create independent runner: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start llama runner: %v", err)
	}

	stopCtx, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	stopErr := make(chan error, 1)
	go func() {
		stopErr <- supervisor.StopRunner(stopCtx, runnerID)
	}()
	waitForRunnerStopping(t, supervisor, runnerID)

	updateErr := make(chan error, 1)
	go func() {
		updateErr <- supervisor.UpdateRunner(otherID, RunnerPatch{ModelID: "updated-independent"})
	}()
	select {
	case err := <-updateErr:
		if err != nil {
			t.Fatalf("update independent runner: %v", err)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("independent runner update blocked behind StopRunner")
	}

	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartRunner(context.Background(), runnerID)
	}()
	select {
	case err := <-startErr:
		if err == nil {
			t.Fatal("same-runner start returned nil while stop was in progress")
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("same-runner start blocked behind StopRunner")
	}

	if err := supervisor.RestartRunner(context.Background(), runnerID); err == nil {
		_ = supervisor.StopRunner(context.Background(), runnerID)
		t.Fatal("same-runner restart returned nil while stop was in progress")
	}

	select {
	case err := <-stopErr:
		if err != nil {
			t.Fatalf("stop runner: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop runner did not finish")
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found", runnerID)
	}
	if runner.State != StateStopped || runner.PID != 0 {
		t.Fatalf("runner after forced stop = %#v, want stopped with no pid", runner)
	}
}

func TestSupervisorRestartRunnerSlowStopDoesNotBlockUnrelatedUpdate(t *testing.T) {
	exe, _ := writeLlamaIgnoreInterruptHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "restart-stop-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "restart-stop-test",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create llama runner: %v", err)
	}
	otherID := createUnrelatedExternalRunner(t, supervisor)
	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start llama runner: %v", err)
	}

	restartCtx, cancelRestart := context.WithCancel(context.Background())
	cancelRestart()
	restartErr := make(chan error, 1)
	go func() {
		restartErr <- supervisor.RestartRunner(restartCtx, runnerID)
	}()
	waitForRunnerStopping(t, supervisor, runnerID)

	updateErr := make(chan error, 1)
	go func() {
		updateErr <- supervisor.UpdateRunner(otherID, RunnerPatch{ModelID: "updated-during-restart"})
	}()
	select {
	case err := <-updateErr:
		if err != nil {
			t.Fatalf("update independent runner: %v", err)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("independent runner update blocked behind RestartRunner stop")
	}

	if err := supervisor.UpdateRunner(runnerID, RunnerPatch{ModelID: "same-runner-update"}); err == nil {
		t.Fatal("same-runner update returned nil while restart stop was in progress")
	} else if !strings.Contains(err.Error(), "restarting") {
		t.Fatalf("same-runner update error = %q, want restarting", err.Error())
	}
	if err := supervisor.StartRunner(context.Background(), runnerID); err == nil {
		t.Fatal("same-runner start returned nil while restart stop was in progress")
	} else if !strings.Contains(err.Error(), "restarting") {
		t.Fatalf("same-runner start error = %q, want restarting", err.Error())
	}
	if err := supervisor.RestartRunner(context.Background(), runnerID); err == nil {
		t.Fatal("same-runner restart returned nil while restart stop was in progress")
	} else if !strings.Contains(err.Error(), "restarting") && !strings.Contains(err.Error(), "stopping") {
		t.Fatalf("same-runner restart error = %q, want restarting or stopping", err.Error())
	}

	select {
	case err := <-restartErr:
		if err == nil {
			t.Fatal("restart with canceled context returned nil")
		}
	case <-time.After(6 * time.Second):
		t.Fatal("restart runner did not finish")
	}
}

func TestSupervisorStopRunnerTerminatesProcessGroupChildren(t *testing.T) {
	if isWindows() {
		t.Skip("process group child assertion is unix-specific")
	}
	exe, _, childPIDFile := writeLlamaChildHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "process-group-llamacpp",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "process-group-test",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create llama runner: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("start llama runner: %v", err)
	}
	childPID := readPIDFile(t, childPIDFile)
	if err := supervisor.StopRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("stop llama runner: %v", err)
	}
	waitForProcessExit(t, childPID)
}

func TestSupervisorStartRunnerDoesNotBlockUnrelatedStopDuringImport(t *testing.T) {
	supervisor, slowID, importStarted, childOutput := newSlowImportSupervisor(t)
	otherID := createUnrelatedExternalRunner(t, supervisor)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartRunner(startCtx, slowID)
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	stopErr := make(chan error, 1)
	go func() {
		stopErr <- supervisor.StopRunner(context.Background(), otherID)
	}()
	select {
	case err := <-stopErr:
		if err != nil {
			t.Fatalf("stop unrelated runner: %v", err)
		}
	case <-time.After(300 * time.Millisecond):
		cancelStart()
		<-startErr
		t.Fatal("unrelated stop blocked behind slow StartRunner import")
	}

	cancelStart()
	<-startErr
}

func TestSupervisorStartRunnerReturnsStartingErrorDuringImport(t *testing.T) {
	supervisor, slowID, importStarted, childOutput := newSlowImportSupervisor(t)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartRunner(startCtx, slowID)
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	err := supervisor.StartRunner(context.Background(), slowID)
	cancelStart()
	<-startErr
	if err == nil {
		t.Fatal("concurrent start returned nil while first start was importing")
	}
	if !strings.Contains(err.Error(), "starting") {
		t.Fatalf("concurrent start error = %q, want starting", err.Error())
	}
}

func TestSupervisorRestartRunnerInterruptsStartingImport(t *testing.T) {
	supervisor, slowID, importStarted, childOutput := newSlowImportSupervisor(t)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartRunner(startCtx, slowID)
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	restartCtx, cancelRestart := context.WithCancel(context.Background())
	cancelRestart()
	err := supervisor.RestartRunner(restartCtx, slowID)
	if err == nil {
		t.Fatal("restart with canceled context returned nil")
	}
	if strings.Contains(err.Error(), "starting") {
		t.Fatalf("restart during import error = %q, want interrupt path instead of starting rejection", err.Error())
	}
	select {
	case <-startErr:
	case <-time.After(2 * time.Second):
		cancelStart()
		t.Fatal("restart did not cancel original starting import")
	}
}

func TestSupervisorRestartRunnerDoesNotBlockUnrelatedStopDuringImport(t *testing.T) {
	supervisor, slowID, importStarted, childOutput := newSlowImportSupervisor(t)
	otherID := createUnrelatedExternalRunner(t, supervisor)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.RestartRunner(startCtx, slowID)
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	stopErr := make(chan error, 1)
	go func() {
		stopErr <- supervisor.StopRunner(context.Background(), otherID)
	}()
	select {
	case err := <-stopErr:
		if err != nil {
			t.Fatalf("stop unrelated runner: %v", err)
		}
	case <-time.After(300 * time.Millisecond):
		cancelStart()
		<-startErr
		t.Fatal("unrelated stop blocked behind slow RestartRunner import")
	}

	cancelStart()
	<-startErr
}

func TestSupervisorDefaultLiteRTStartOperationsDoNotBlockUnrelatedStopDuringImport(t *testing.T) {
	for _, tt := range []struct {
		name  string
		start func(context.Context, *Supervisor) error
	}{
		{
			name: "start",
			start: func(ctx context.Context, supervisor *Supervisor) error {
				return supervisor.StartDefaultLiteRT(ctx, RuntimeModeRelease, LiteRTPatch{})
			},
		},
		{
			name: "restart",
			start: func(ctx context.Context, supervisor *Supervisor) error {
				return supervisor.RestartDefaultLiteRT(ctx, RuntimeModeRelease, LiteRTPatch{})
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			supervisor, importStarted, childOutput := newSlowDefaultLiteRTSupervisor(t)
			otherID := createUnrelatedExternalRunner(t, supervisor)

			startCtx, cancelStart := context.WithCancel(context.Background())
			defer cancelStart()
			startErr := make(chan error, 1)
			go func() {
				startErr <- tt.start(startCtx, supervisor)
			}()
			waitForSlowImportMarker(t, importStarted, childOutput)

			stopErr := make(chan error, 1)
			go func() {
				stopErr <- supervisor.StopRunner(context.Background(), otherID)
			}()
			select {
			case err := <-stopErr:
				if err != nil {
					t.Fatalf("stop unrelated runner: %v", err)
				}
			case <-time.After(300 * time.Millisecond):
				cancelStart()
				<-startErr
				t.Fatalf("unrelated stop blocked behind slow %s default LiteRT import", tt.name)
			}

			cancelStart()
			<-startErr
		})
	}
}

func TestSupervisorStartDefaultLiteRTReturnsStartingErrorDuringImport(t *testing.T) {
	supervisor, importStarted, childOutput := newSlowDefaultLiteRTSupervisor(t)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartDefaultLiteRT(startCtx, RuntimeModeRelease, LiteRTPatch{})
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeRelease, LiteRTPatch{})
	cancelStart()
	<-startErr
	if err == nil {
		t.Fatal("concurrent default start returned nil while first start was importing")
	}
	if !strings.Contains(err.Error(), "starting") {
		t.Fatalf("concurrent default start error = %q, want starting", err.Error())
	}
}

func TestSupervisorStartDefaultLiteRTDoesNotPatchWhileStarting(t *testing.T) {
	supervisor, importStarted, childOutput := newSlowDefaultLiteRTSupervisor(t)
	before := supervisor.DefaultLiteRTConfig()

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartDefaultLiteRT(startCtx, RuntimeModeRelease, LiteRTPatch{})
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeDebug, LiteRTPatch{
		ModelID: "patched-while-starting",
		Port:    freeLocalPort(t),
	})
	cancelStart()
	<-startErr
	if err == nil {
		t.Fatal("patched default start returned nil while first start was importing")
	}
	if !strings.Contains(err.Error(), "starting") {
		t.Fatalf("patched default start error = %q, want starting", err.Error())
	}
	after := supervisor.DefaultLiteRTConfig()
	if after.ModelID != before.ModelID || after.Port != before.Port || after.Verbose != before.Verbose {
		t.Fatalf("default config mutated while starting: before=%#v after=%#v", before, after)
	}
}

func TestSupervisorRestartDefaultLiteRTInterruptsStartingImport(t *testing.T) {
	supervisor, importStarted, childOutput := newSlowDefaultLiteRTSupervisor(t)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartDefaultLiteRT(startCtx, RuntimeModeRelease, LiteRTPatch{})
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	restartCtx, cancelRestart := context.WithCancel(context.Background())
	cancelRestart()
	err := supervisor.RestartDefaultLiteRT(restartCtx, RuntimeModeRelease, LiteRTPatch{})
	if err == nil {
		t.Fatal("default restart with canceled context returned nil")
	}
	if strings.Contains(err.Error(), "starting") {
		t.Fatalf("default restart during import error = %q, want interrupt path instead of starting rejection", err.Error())
	}
	select {
	case <-startErr:
	case <-time.After(2 * time.Second):
		cancelStart()
		t.Fatal("default restart did not cancel original starting import")
	}
}

func TestSupervisorStopRunnerDuringImportKeepsStoppedState(t *testing.T) {
	supervisor, slowID, importStarted, childOutput := newSlowImportSupervisor(t)

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startErr := make(chan error, 1)
	go func() {
		startErr <- supervisor.StartRunner(startCtx, slowID)
	}()
	waitForSlowImportMarker(t, importStarted, childOutput)

	if err := supervisor.StopRunner(context.Background(), slowID); err != nil {
		t.Fatalf("stop importing runner: %v", err)
	}
	cancelStart()
	<-startErr

	runner, ok := supervisor.Runner(slowID)
	if !ok {
		t.Fatalf("runner %q not found", slowID)
	}
	if runner.State != StateStopped {
		t.Fatalf("runner state after import stop = %q, want stopped", runner.State)
	}
}

func TestSupervisorPublishStartedProcessDoesNotResurrectStoppedStart(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "handoff",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	startSeq := supervisor.beginRecordStart(record)
	if err := supervisor.StopRunner(context.Background(), runnerID); err != nil {
		t.Fatalf("stop runner: %v", err)
	}

	cmd := &exec.Cmd{
		Args:    []string{"litert-lm-test"},
		Process: &os.Process{Pid: 1234},
	}
	if supervisor.publishStartedProcess(record, startSeq, cmd, make(chan error, 1), "http://127.0.0.1:1", "waiting") {
		t.Fatal("publish resurrected a stopped start")
	}

	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after stop", runnerID)
	}
	if runner.State != StateStopped || runner.PID != 0 {
		t.Fatalf("runner after stopped publish = %#v, want stopped with no pid", runner)
	}
}

func TestSupervisorPublishStartedProcessRejectsStaleStartGeneration(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "stale-start",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	staleSeq := supervisor.beginRecordStart(record)
	currentSeq := supervisor.beginRecordStart(record)
	if staleSeq == currentSeq {
		t.Fatal("start generation did not advance")
	}

	cmd := &exec.Cmd{
		Args:    []string{"litert-lm-test"},
		Process: &os.Process{Pid: 1234},
	}
	if supervisor.publishStartedProcess(record, staleSeq, cmd, make(chan error, 1), "http://127.0.0.1:1", "waiting") {
		t.Fatal("stale start generation published a process")
	}

	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after stale publish", runnerID)
	}
	if runner.State != StateStarting || runner.PID != 0 {
		t.Fatalf("runner after stale publish = %#v, want current start with no pid", runner)
	}
}

func TestSupervisorStaleStartCannotPublishRunningState(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "stale-running",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	staleSeq := supervisor.beginRecordStart(record)
	currentSeq := supervisor.beginRecordStart(record)
	if staleSeq == currentSeq {
		t.Fatal("start generation did not advance")
	}

	if supervisor.updateStartingRecord(record, staleSeq, func(next *RunnerSnapshot) {
		next.State = StateRunning
	}) {
		t.Fatal("stale start generation published running state")
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after stale running update", runnerID)
	}
	if runner.State != StateStarting {
		t.Fatalf("runner state after stale running update = %q, want starting", runner.State)
	}
}

func TestSupervisorStoppedStartCannotPublishRunningState(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "stopped-running",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	startSeq := supervisor.beginRecordStart(record)
	cmd := &exec.Cmd{
		Args:    []string{"litert-lm-test"},
		Process: &os.Process{Pid: 1234},
	}
	if !supervisor.publishStartedProcess(record, startSeq, cmd, make(chan error, 1), "http://127.0.0.1:1", "waiting") {
		t.Fatal("publish started process failed")
	}
	supervisor.mu.Lock()
	record.stopped = true
	supervisor.mu.Unlock()

	if supervisor.updateStartingRecord(record, startSeq, func(next *RunnerSnapshot) {
		next.State = StateRunning
	}) {
		t.Fatal("stopped start published running state")
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after stopped running update", runnerID)
	}
	if runner.State != StateStarting {
		t.Fatalf("runner state after stopped running update = %q, want starting", runner.State)
	}
}

func TestSupervisorStartedProcessRejectsStaleGeneration(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "stale-process",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	staleSeq := supervisor.beginRecordStart(record)
	currentSeq := supervisor.beginRecordStart(record)
	cmd := &exec.Cmd{
		Args:    []string{"litert-lm-test"},
		Process: &os.Process{Pid: 1234},
	}
	done := make(chan error, 1)
	if !supervisor.publishStartedProcess(record, currentSeq, cmd, done, "http://127.0.0.1:1", "waiting") {
		t.Fatal("publish current process failed")
	}

	if _, _, ok := supervisor.startedProcess(record, staleSeq); ok {
		t.Fatal("stale start generation fetched current process")
	}
	gotCmd, gotDone, ok := supervisor.startedProcess(record, currentSeq)
	if !ok || gotCmd != cmd || gotDone != done {
		t.Fatalf("current generation process = %#v %#v %v, want published process", gotCmd, gotDone, ok)
	}
}

func TestSupervisorRunnerStartConfigCapturesImportModel(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true, ImportModel: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "import-model-copy",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	config := supervisor.runnerStartConfig(record)
	supervisor.mu.Lock()
	supervisor.importModel = false
	supervisor.mu.Unlock()

	if !config.importModel {
		t.Fatal("start config did not capture importModel=true")
	}
}

func TestSupervisorStaleStartCannotMarkUnavailable(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "stale-unavailable",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	staleSeq := supervisor.beginRecordStart(record)
	currentSeq := supervisor.beginRecordStart(record)
	if staleSeq == currentSeq {
		t.Fatal("start generation did not advance")
	}

	if supervisor.markStartUnavailable(record, staleSeq, fmt.Errorf("stale failure")) {
		t.Fatal("stale start generation marked runner unavailable")
	}
	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after stale unavailable update", runnerID)
	}
	if runner.State != StateStarting || runner.LastError != "" {
		t.Fatalf("runner after stale unavailable update = %#v, want starting without error", runner)
	}
}

func TestSupervisorStartupFailureCleanupMarksUnavailable(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	runnerID, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "startup-failure",
		Runtime: RuntimeLiteRT,
		Role:    RoleMain,
		Host:    "127.0.0.1",
		Port:    freeLocalPort(t),
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	supervisor.mu.RLock()
	record := supervisor.runners[runnerID]
	supervisor.mu.RUnlock()
	if record == nil {
		t.Fatalf("runner %q not found", runnerID)
	}
	startSeq := supervisor.beginRecordStart(record)
	supervisor.handleStartupFailure(record, startSeq, make(chan error, 1), fmt.Errorf("readiness timeout"))

	runner, ok := supervisor.Runner(runnerID)
	if !ok {
		t.Fatalf("runner %q not found after startup failure", runnerID)
	}
	if runner.State != StateUnavailable || runner.LastError != "readiness timeout" {
		t.Fatalf("runner after startup failure = %#v, want unavailable with error", runner)
	}
}

func TestSupervisorStartDefaultLiteRTRejectsStartWhileStopInProgress(t *testing.T) {
	exe, _ := writeLiteRTIgnoreInterruptHelper(t)
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:     true,
			Executable: exe,
			Host:       "127.0.0.1",
			Port:       freeLocalPort(t),
		},
	})
	if err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeRelease, LiteRTPatch{}); err != nil {
		t.Fatalf("start default litert: %v", err)
	}

	stopCtx, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	stopErr := make(chan error, 1)
	go func() {
		stopErr <- supervisor.StopRunner(stopCtx, DefaultMainRunnerID)
	}()
	waitForRunnerStopping(t, supervisor, DefaultMainRunnerID)

	err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeDebug, LiteRTPatch{})
	if err == nil {
		t.Fatal("default litert start returned nil while stop was in progress")
	}
	if err := supervisor.RestartDefaultLiteRT(context.Background(), RuntimeModeRelease, LiteRTPatch{}); err == nil {
		_ = supervisor.StopRunner(context.Background(), DefaultMainRunnerID)
		t.Fatal("default litert restart returned nil while stop was in progress")
	}

	select {
	case err := <-stopErr:
		if err != nil {
			t.Fatalf("stop default litert: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop default litert did not finish")
	}
}

func TestSupervisorStartDefaultLiteRTRejectsInvalidPatchPort(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:   false,
			Host:     "127.0.0.1",
			Port:     9381,
			Upstream: "http://127.0.0.1:9381",
		},
	})

	err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeRelease, LiteRTPatch{
		Port: 70000,
	})
	if err == nil {
		t.Fatal("start default invalid port error = nil, want validation error")
	}
	if !strings.Contains(err.Error(), "runtime port must be between 1 and 65535") {
		t.Fatalf("start default invalid port error = %q", err.Error())
	}
}

func TestSupervisorStartsDefaultLiteRTWithControlPatch(t *testing.T) {
	t.Parallel()

	launch := false
	importModel := false
	token := "hf_secret"
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:   true,
			Host:     "127.0.0.1",
			Port:     9381,
			ModelID:  "old-model",
			Upstream: "http://127.0.0.1:9381",
		},
		ImportModel: true,
	})

	err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeDebug, LiteRTPatch{
		Launch:           &launch,
		Executable:       "/opt/litert-lm",
		Host:             "127.0.0.1",
		Port:             9481,
		Upstream:         "http://127.0.0.1:9999",
		ModelPath:        "models/litert/main/gemma-4-E2B-it.litertlm",
		ModelID:          "gemma4-e2b",
		HuggingFaceToken: &token,
		ImportModel:      &importModel,
	})
	if err != nil {
		t.Fatalf("start default external litert: %v", err)
	}

	status := supervisor.LegacyStatus()
	if status.State != string(StateExternal) {
		t.Fatalf("state = %q, want external", status.State)
	}
	if status.Mode != string(RuntimeModeDebug) {
		t.Fatalf("mode = %q, want debug", status.Mode)
	}
	if status.Upstream != "http://127.0.0.1:9999" {
		t.Fatalf("upstream = %q, want configured external upstream", status.Upstream)
	}

	config := supervisor.DefaultLiteRTConfig()
	if config.Executable != "/opt/litert-lm" {
		t.Fatalf("executable = %q", config.Executable)
	}
	if config.ModelID != "gemma4-e2b" || config.ModelFile != "models/litert/main/gemma-4-E2B-it.litertlm" {
		t.Fatalf("model config = %#v", config)
	}
	if config.HuggingFaceToken != "hf_secret" {
		t.Fatalf("hugging face token = %q", config.HuggingFaceToken)
	}
	if config.ImportModel {
		t.Fatal("import model = true, want false")
	}
}

func TestFindLiteRTExecutableIgnoresImplicitCurrentWorkingDirectory(t *testing.T) {
	if isWindows() {
		t.Skip("PATH current-directory behavior is platform-specific")
	}

	dir := t.TempDir()
	writeExecutableFile(t, filepath.Join(dir, "litert-lm"))
	restore := chdir(t, dir)
	defer restore()
	t.Setenv("PATH", dir)

	_, err := findLiteRTExecutable("")
	if err == nil {
		t.Fatal("expected current-directory executable to be ignored")
	}
	if !strings.Contains(err.Error(), "-runtime-exe") {
		t.Fatalf("error = %q, want runtime-exe guidance", err.Error())
	}
}

func TestFindLiteRTExecutableAcceptsExplicitRelativePath(t *testing.T) {
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "litert-lm")
	writeExecutableFile(t, exe)
	restore := chdir(t, dir)
	defer restore()
	t.Setenv("PATH", "")

	got, err := findLiteRTExecutable("." + string(os.PathSeparator) + "litert-lm")
	if err != nil {
		t.Fatalf("find explicit relative executable: %v", err)
	}
	if !samePath(t, got, exe) {
		t.Fatalf("executable = %q, want %q", got, exe)
	}
}

func TestSupervisorDefaultLiteRTPatchPreservesExternalUpstream(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:   false,
			Host:     "127.0.0.1",
			Port:     9381,
			Upstream: "http://127.0.0.1:9999",
		},
	})

	err := supervisor.StartDefaultLiteRT(context.Background(), RuntimeModeRelease, LiteRTPatch{})
	if err != nil {
		t.Fatalf("start default external litert: %v", err)
	}

	if got := supervisor.LegacyStatus().Upstream; got != "http://127.0.0.1:9999" {
		t.Fatalf("upstream = %q, want existing external upstream", got)
	}
}

func TestLogBroadcasterRedactsHuggingFaceToken(t *testing.T) {
	t.Setenv("HF_TOKEN", "hf_secret")
	t.Setenv("HUGGING_FACE_HUB_TOKEN", "hub_secret")

	logs := server.NewLogBroadcaster(8)
	logs.Publish("runtime", "stderr", "tokens hf_secret hub_secret")
	snapshot, _, unsubscribe := logs.Subscribe()
	defer unsubscribe()

	if len(snapshot) != 1 {
		t.Fatalf("snapshot count = %d, want 1", len(snapshot))
	}
	line := snapshot[0].Line
	if strings.Contains(line, "hf_secret") || strings.Contains(line, "hub_secret") {
		t.Fatalf("log line leaked token: %q", line)
	}
	if strings.Count(line, "[redacted]") != 2 {
		t.Fatalf("log line = %q, want two redaction markers", line)
	}
}

func writeLiteRTHelper(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("SUPERVISOR_LITERT_HELPER") == "1" {
		t.Fatal("helper should not run in parent test process")
	}
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	exe := filepath.Join(dir, "litert-lm-test")
	script := "#!/bin/sh\n" +
		"SUPERVISOR_LITERT_HELPER=1 ARGS_FILE=" + shellQuote(argsFile) + " exec " +
		shellQuote(os.Args[0]) + " -test.run=TestSupervisorLiteRTHelperProcess -- \"$@\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}

	return exe, argsFile
}

func writeExecutableFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
}

func intPtr(value int) *int {
	return &value
}

func chdir(t *testing.T, dir string) func() {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("get cwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	return func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatalf("restore cwd %s: %v", previous, err)
		}
	}
}

func samePath(t *testing.T, left string, right string) bool {
	t.Helper()
	leftAbs, err := filepath.Abs(left)
	if err != nil {
		t.Fatalf("abs %s: %v", left, err)
	}
	rightAbs, err := filepath.Abs(right)
	if err != nil {
		t.Fatalf("abs %s: %v", right, err)
	}
	if resolved, err := filepath.EvalSymlinks(leftAbs); err == nil {
		leftAbs = resolved
	}
	if resolved, err := filepath.EvalSymlinks(rightAbs); err == nil {
		rightAbs = resolved
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

func waitForRunnerStopping(t *testing.T, supervisor *Supervisor, runnerID string) {
	t.Helper()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		supervisor.mu.RLock()
		record := supervisor.runners[runnerID]
		stopping := record != nil && record.stopped && record.cmd != nil && record.cmd.Process != nil
		supervisor.mu.RUnlock()
		if stopping {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("runner %q was not marked stopping", runnerID)
}

func waitForFile(t *testing.T, path string) {
	t.Helper()

	waitForFileWithTimeout(t, path, 2*time.Second, nil)
}

func waitForSlowImportMarker(t *testing.T, path string, output fmt.Stringer) {
	t.Helper()

	waitForFileWithTimeout(t, path, 5*time.Second, output)
}

func waitForFileWithTimeout(t *testing.T, path string, timeout time.Duration, output fmt.Stringer) {
	t.Helper()

	deadline := time.Now().Add(testTimeout(t, timeout))
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if output != nil {
		t.Fatalf("timed out waiting for marker path %s; helper output: %q", path, output.String())
	}
	t.Fatalf("timed out waiting for file %s", path)
}

func testTimeout(t *testing.T, fallback time.Duration) time.Duration {
	t.Helper()

	deadline, hasDeadline := t.Deadline()
	if !hasDeadline {
		return fallback
	}
	const margin = 500 * time.Millisecond
	remaining := time.Until(deadline) - margin
	if remaining <= 0 {
		return 10 * time.Millisecond
	}
	if remaining < fallback {
		return remaining
	}
	return fallback
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func readPIDFile(t *testing.T, path string) int {
	t.Helper()

	waitForFile(t, path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse pid file %q: %v", string(data), err)
	}
	return pid
}

func waitForProcessExit(t *testing.T, pid int) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processExists(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	killProcess(pid)
	t.Fatalf("process %d still exists", pid)
}

func newSlowImportSupervisor(t *testing.T) (*Supervisor, string, string, *lockedBuffer) {
	t.Helper()

	exe, importStarted := writeSlowLiteRTImportHelper(t)
	childOutput := &lockedBuffer{}
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		ImportModel:          true,
		StdoutTee:            childOutput,
		StderrTee:            childOutput,
	})
	slowID, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "slow-import",
		Runtime:    RuntimeLiteRT,
		Role:       RoleMain,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "slow-model",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create slow runner: %v", err)
	}

	return supervisor, slowID, importStarted, childOutput
}

func newSlowDefaultLiteRTSupervisor(t *testing.T) (*Supervisor, string, *lockedBuffer) {
	t.Helper()

	exe, importStarted := writeSlowLiteRTImportHelper(t)
	childOutput := &lockedBuffer{}
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch:     true,
			Executable: exe,
			Host:       "127.0.0.1",
			Port:       freeLocalPort(t),
			ModelFile:  modelPath,
			ModelID:    "slow-model",
		},
		ImportModel: true,
		StdoutTee:   childOutput,
		StderrTee:   childOutput,
	})

	return supervisor, importStarted, childOutput
}

func createUnrelatedExternalRunner(t *testing.T, supervisor *Supervisor) string {
	t.Helper()

	otherID, err := supervisor.CreateRunner(RunnerSpec{
		ID:       "unrelated-external",
		Runtime:  RuntimeLiteRT,
		Role:     RoleEmbedding,
		Host:     "127.0.0.1",
		Port:     freeLocalPort(t),
		Launch:   false,
		Upstream: "http://127.0.0.1:9499",
	})
	if err != nil {
		t.Fatalf("create unrelated runner: %v", err)
	}

	return otherID
}

func writeLiteRTIgnoreInterruptHelper(t *testing.T) (string, string) {
	t.Helper()
	exe, argsFile := writeLiteRTHelper(t)
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read helper: %v", err)
	}
	script := strings.Replace(
		string(data),
		"SUPERVISOR_LITERT_HELPER=1 ARGS_FILE=",
		"SUPERVISOR_LITERT_HELPER=1 SUPERVISOR_LITERT_IGNORE_INTERRUPT=1 ARGS_FILE=",
		1,
	)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return exe, argsFile
}

func writeSlowLiteRTImportHelper(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("SUPERVISOR_SLOW_LITERT_IMPORT_HELPER") == "1" {
		t.Fatal("helper should not run in parent test process")
	}
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	importStarted := filepath.Join(dir, "import-started")
	exe := filepath.Join(dir, "litert-lm-slow-import-test")
	script := "#!/bin/sh\n" +
		"SUPERVISOR_SLOW_LITERT_IMPORT_HELPER=1 IMPORT_STARTED=" + shellQuote(importStarted) + " exec " +
		shellQuote(os.Args[0]) + " -test.run=TestSupervisorSlowLiteRTImportHelperProcess -- \"$@\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}

	return exe, importStarted
}

func writeLlamaHelper(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("SUPERVISOR_LLAMA_HELPER") == "1" {
		t.Fatal("helper should not run in parent test process")
	}
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	exe := filepath.Join(dir, "llama-server-test")
	script := "#!/bin/sh\n" +
		"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=" + shellQuote(argsFile) + " exec " +
		shellQuote(os.Args[0]) + " -test.run=TestSupervisorLlamaHelperProcess -- \"$@\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}

	return exe, argsFile
}

func writeLlamaIgnoreInterruptHelper(t *testing.T) (string, string) {
	t.Helper()
	exe, argsFile := writeLlamaHelper(t)
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read helper: %v", err)
	}
	script := strings.Replace(
		string(data),
		"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=",
		"SUPERVISOR_LLAMA_HELPER=1 SUPERVISOR_LLAMA_IGNORE_INTERRUPT=1 ARGS_FILE=",
		1,
	)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return exe, argsFile
}

func writeLlamaChildHelper(t *testing.T) (string, string, string) {
	t.Helper()
	exe, argsFile := writeLlamaHelper(t)
	childPIDFile := filepath.Join(t.TempDir(), "child.pid")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read helper: %v", err)
	}
	script := strings.Replace(
		string(data),
		"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=",
		"SUPERVISOR_LLAMA_HELPER=1 SUPERVISOR_LLAMA_SPAWN_CHILD=1 CHILD_PID_FILE="+shellQuote(childPIDFile)+" ARGS_FILE=",
		1,
	)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return exe, argsFile, childPIDFile
}

func writeLlamaExitHelper(t *testing.T) string {
	t.Helper()
	if os.Getenv("SUPERVISOR_LLAMA_EXIT_HELPER") == "1" {
		t.Fatal("helper should not run in parent test process")
	}
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "llama-server-exit-test")
	script := "#!/bin/sh\n" +
		"SUPERVISOR_LLAMA_EXIT_HELPER=1 exec " +
		shellQuote(os.Args[0]) + " -test.run=TestSupervisorLlamaExitHelperProcess -- \"$@\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}

	return exe
}

func readHelperArgs(t *testing.T, path string, output *bytes.Buffer, wantLines int) string {
	t.Helper()

	var lastErr error
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			text := string(data)
			if len(strings.Split(strings.TrimSpace(text), "\n")) >= wantLines {
				return text
			}
		}
		lastErr = err
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("read helper args: %v; helper output: %q", lastErr, output.String())
	return ""
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func isWindows() bool {
	return filepath.Separator == '\\'
}

func freeLocalPort(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on free port: %v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func TestSupervisorLiteRTHelperProcess(t *testing.T) {
	if os.Getenv("SUPERVISOR_LITERT_HELPER") != "1" {
		return
	}

	args := helperArgs()
	if len(args) > 0 && args[0] == "--version" {
		fmt.Fprintln(os.Stdout, "helper-version")
		return
	}
	if len(args) > 0 && args[0] == "list" {
		return
	}

	argsFile := os.Getenv("ARGS_FILE")
	if argsFile == "" {
		fmt.Fprintln(os.Stderr, "ARGS_FILE is required")
		os.Exit(2)
	}
	file, err := os.OpenFile(argsFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open args: %v\n", err)
		os.Exit(2)
	}
	if _, err := fmt.Fprintln(file, strings.Join(args, " ")); err != nil {
		fmt.Fprintf(os.Stderr, "write args: %v\n", err)
		os.Exit(2)
	}
	if err := file.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close args: %v\n", err)
		os.Exit(2)
	}

	if len(args) > 0 && (args[0] == "serve" || strings.HasSuffix(args[0], "embedding_server.py")) {
		serveHelperModelsEndpoint(args, os.Getenv("SUPERVISOR_LITERT_IGNORE_INTERRUPT") == "1")
	}
}

func TestSupervisorSlowLiteRTImportHelperProcess(t *testing.T) {
	if os.Getenv("SUPERVISOR_SLOW_LITERT_IMPORT_HELPER") != "1" {
		return
	}

	args := helperArgs()
	if len(args) > 0 && args[0] == "--version" {
		fmt.Fprintln(os.Stdout, "helper-version")
		return
	}
	if len(args) > 0 && args[0] == "list" {
		return
	}
	if len(args) > 0 && args[0] == "import" {
		if err := os.WriteFile(os.Getenv("IMPORT_STARTED"), []byte("1"), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "write import marker: %v\n", err)
			os.Exit(2)
		}
		time.Sleep(30 * time.Second)
		return
	}
}

func TestSupervisorLlamaHelperProcess(t *testing.T) {
	if os.Getenv("SUPERVISOR_LLAMA_HELPER") != "1" {
		return
	}

	args := helperArgs()
	password := os.Getenv("BACKEND_PASSWORD")
	if len(args) > 0 && args[0] == "--version" {
		if password == "" {
			fmt.Fprintln(os.Stdout, "llama-helper-version")
		} else {
			fmt.Fprintf(os.Stdout, "llama-helper-version %s\n", password)
			os.Exit(0)
		}
		return
	}
	if path := os.Getenv("SUPERVISOR_LLAMA_CAPTURE"); path != "" {
		value, hasValue := os.LookupEnv("GGML_VK_MAX_NODES_PER_SUBMIT")
		capture, err := json.Marshal(fileRunnerCapture{Args: args, NodeLimit: value, HasNodeLimit: hasValue})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, capture, 0o600); err != nil {
			t.Fatal(err)
		}
		if password != "" {
			fmt.Fprintf(os.Stdout, "fixture stdout %s\n", password)
			fmt.Fprintf(os.Stderr, "fixture stderr %s\n", password)
		}
	}

	argsFile := os.Getenv("ARGS_FILE")
	if argsFile == "" {
		fmt.Fprintln(os.Stderr, "ARGS_FILE is required")
		os.Exit(2)
	}
	file, err := os.OpenFile(argsFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open args: %v\n", err)
		os.Exit(2)
	}
	if _, err := fmt.Fprintln(file, strings.Join(args, " ")); err != nil {
		fmt.Fprintf(os.Stderr, "write args: %v\n", err)
		os.Exit(2)
	}
	if err := file.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close args: %v\n", err)
		os.Exit(2)
	}

	serveHelperModelsEndpoint(args, os.Getenv("SUPERVISOR_LLAMA_IGNORE_INTERRUPT") == "1")
}

func TestSupervisorLlamaExitHelperProcess(t *testing.T) {
	if os.Getenv("SUPERVISOR_LLAMA_EXIT_HELPER") != "1" {
		return
	}

	args := helperArgs()
	if len(args) > 0 && args[0] == "--version" {
		fmt.Fprintln(os.Stdout, "llama-exit-helper-version")
		return
	}

	fmt.Fprintln(os.Stderr, "helper exited before serving")
	os.Exit(7)
}

func serveHelperModelsEndpoint(args []string, ignoreInterrupt bool) {
	startHelperChildIfRequested()

	host, port := helperHostPort(args)
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		fmt.Fprintln(os.Stderr, "--port is required")
		os.Exit(2)
	}

	server := &http.Server{
		Addr: net.JoinHostPort(host, port),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/models" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"object":"list","data":[]}`)
		}),
	}
	listenErr := make(chan error, 1)
	go func() {
		err := server.ListenAndServe()
		if err == http.ErrServerClosed {
			err = nil
		}
		listenErr <- err
	}()

	signals := make(chan os.Signal, 1)
	if ignoreInterrupt {
		signal.Ignore(os.Interrupt)
		defer signal.Reset(os.Interrupt)
		signal.Notify(signals, syscall.SIGTERM)
	} else {
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	}
	select {
	case <-signals:
	case err := <-listenErr:
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve helper: %v\n", err)
			os.Exit(2)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}

func startHelperChildIfRequested() {
	if os.Getenv("SUPERVISOR_LLAMA_SPAWN_CHILD") != "1" {
		return
	}
	pidFile := os.Getenv("CHILD_PID_FILE")
	if pidFile == "" {
		fmt.Fprintln(os.Stderr, "CHILD_PID_FILE is required")
		os.Exit(2)
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestSupervisorChildSleeperProcess")
	cmd.Env = append(os.Environ(), "SUPERVISOR_CHILD_SLEEPER=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "start child sleeper: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "write child pid: %v\n", err)
		os.Exit(2)
	}
}

func TestSupervisorChildSleeperProcess(t *testing.T) {
	if os.Getenv("SUPERVISOR_CHILD_SLEEPER") != "1" {
		return
	}

	signal.Ignore(os.Interrupt, syscall.SIGTERM)
	select {}
}

func helperHostPort(args []string) (string, string) {
	var host string
	var port string
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--host":
			if index+1 < len(args) {
				host = args[index+1]
				index++
			}
		case "--port":
			if index+1 < len(args) {
				port = args[index+1]
				index++
			}
		}
	}
	return host, port
}

func helperArgs() []string {
	for index, arg := range os.Args {
		if arg == "--" {
			return os.Args[index+1:]
		}
	}
	return nil
}

func TestSupervisorStopRecordMarksStoppedWithoutChild(t *testing.T) {
	t.Parallel()
	supervisor := New(Config{DisableDefaultLiteRT: true})
	record := &runnerRecord{
		snapshot: RunnerSnapshot{
			ID:        "stale-runner",
			State:     StateUnavailable,
			LastError: "health probe failed",
			Detail:    "Runner health probe failed",
		},
		launch:            true,
		healthUnavailable: true,
	}
	supervisor.mu.Lock()
	supervisor.runners[record.snapshot.ID] = record
	supervisor.mu.Unlock()

	if err := supervisor.StopRunner(context.Background(), record.snapshot.ID); err != nil {
		t.Fatalf("stop runner: %v", err)
	}

	supervisor.mu.RLock()
	stopped := record.stopped
	state := record.snapshot.State
	lastError := record.snapshot.LastError
	healthUnavailable := record.healthUnavailable
	generation := record.stopGeneration
	supervisor.mu.RUnlock()
	if !stopped {
		t.Fatal("runner was not marked stopped; a pending restart could revive it")
	}
	if state != StateStopped || lastError != "" || healthUnavailable {
		t.Fatalf("state=%q lastError=%q healthUnavailable=%v, want stopped with cleared error", state, lastError, healthUnavailable)
	}
	if generation == 0 {
		t.Fatal("explicit stop did not advance the stop generation")
	}
}

func TestSupervisorScheduledRestartRejectsStaleStopGeneration(t *testing.T) {
	t.Parallel()
	supervisor := New(Config{DisableDefaultLiteRT: true})
	record := &runnerRecord{
		snapshot:       RunnerSnapshot{ID: "scheduled-runner", State: StateUnavailable},
		launch:         true,
		stopGeneration: 2,
	}
	supervisor.mu.Lock()
	supervisor.runners[record.snapshot.ID] = record
	supervisor.mu.Unlock()

	if supervisor.scheduledRestartAllowed(record, 1) {
		t.Fatal("scheduled restart allowed after the stop generation advanced")
	}
	if !supervisor.scheduledRestartAllowed(record, 2) {
		t.Fatal("scheduled restart rejected at its captured generation")
	}
}

func TestSupervisorNextRunnerIDSkipsExistingID(t *testing.T) {
	t.Parallel()
	supervisor := New(Config{DisableDefaultLiteRT: true})
	supervisor.mu.Lock()
	supervisor.runners["main-litert-1"] = &runnerRecord{snapshot: RunnerSnapshot{ID: "main-litert-1"}}
	supervisor.nextID = 0
	id := supervisor.nextRunnerIDLocked(RunnerSpec{})
	supervisor.mu.Unlock()

	if id != "main-litert-2" {
		t.Fatalf("next runner id = %q, want main-litert-2", id)
	}
}

func TestSetEnvReplacesExistingValue(t *testing.T) {
	t.Parallel()
	env := setEnv([]string{"PATH=/bin", "GGML_OPENVINO_DEVICE=stale", "HOME=/home/test"}, "GGML_OPENVINO_DEVICE", "GPU.1")
	count := 0
	for _, entry := range env {
		if strings.HasPrefix(entry, "GGML_OPENVINO_DEVICE=") {
			count++
			if entry != "GGML_OPENVINO_DEVICE=GPU.1" {
				t.Fatalf("entry = %q, want configured device", entry)
			}
		}
	}
	if count != 1 {
		t.Fatalf("device entries = %d, want exactly 1", count)
	}
}
