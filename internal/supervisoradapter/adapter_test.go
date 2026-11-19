package supervisoradapter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
)

func TestRunnerControllerCreateInheritsRetainedLiteRTDefaults(t *testing.T) {
	t.Parallel()

	defaultExecutable := "/release/litert-runtimes/selected/bin/litert-lm"
	defaultModel := "/release/models/litert/main/gemma.litertlm"
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Executable: defaultExecutable,
			ModelFile:  defaultModel,
		},
		DisableDefaultLiteRT: true,
	})
	controller := NewRunnerController(runtimeSupervisor)
	runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID:      "managed-litert",
		Runtime: "litert",
		Role:    "main",
		Port:    9495,
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	if runner.Executable != defaultExecutable || runner.ModelPath != defaultModel {
		t.Fatalf("runner executable/model = %q/%q, want retained defaults %q/%q", runner.Executable, runner.ModelPath, defaultExecutable, defaultModel)
	}
}

func TestRunnerControllerResolvesCurrentLiteRTDefaults(t *testing.T) {
	t.Parallel()

	selected := "/release/litert-runtimes/first/bin/litert-lm"
	modelPath := "/release/models/litert/main/gemma.litertlm"
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	controller := NewRunnerController(runtimeSupervisor, func() (string, string) {
		return selected, modelPath
	})

	first, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID: "first", Role: "main", Port: 9490, Launch: true,
	})
	if err != nil {
		t.Fatalf("create first runner: %v", err)
	}
	if first.Executable != selected || first.ModelPath != modelPath {
		t.Fatalf("first defaults = %q/%q, want %q/%q", first.Executable, first.ModelPath, selected, modelPath)
	}

	selected = "/release/litert-runtimes/second/bin/litert-lm"
	second, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID: "second", Runtime: "litert", Role: "main", Port: 9491, Launch: true,
	})
	if err != nil {
		t.Fatalf("create second runner: %v", err)
	}
	if second.Executable != selected {
		t.Fatalf("second executable = %q, want refreshed selection %q", second.Executable, selected)
	}

	_, err = controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID: "external", Runtime: "litert", Role: "main", Port: 9492, Upstream: "http://127.0.0.1:9492",
	})
	if err != nil {
		t.Fatalf("create external runner: %v", err)
	}
	selected = "/release/litert-runtimes/third/bin/litert-lm"
	launch := true
	updated, err := controller.UpdateRunner(context.Background(), "external", control.RunnerPatch{Launch: &launch})
	if err != nil {
		t.Fatalf("update external runner: %v", err)
	}
	if updated.Executable != selected || updated.ModelPath != modelPath {
		t.Fatalf("updated defaults = %q/%q, want %q/%q", updated.Executable, updated.ModelPath, selected, modelPath)
	}
}

func TestRunnerControllerCloseRunnerIgnoresCanceledRequestContext(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	controller := NewRunnerController(runtimeSupervisor)
	if _, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID: "close-me", Runtime: "llamacpp", Role: "main", Backend: "cpu",
		Host: "127.0.0.1", Port: 9732, Upstream: "http://127.0.0.1:9732",
	}); err != nil {
		t.Fatalf("create runner: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := controller.CloseRunner(ctx, "close-me"); err != nil {
		t.Fatalf("close runner with canceled context: %v", err)
	}
	if _, ok := runtimeSupervisor.Runner("close-me"); ok {
		t.Fatal("runner record survived a close with a canceled request context")
	}
}

func TestRunnerControllerPersistsCloseWithoutRemovingReplacementRoute(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	var saved []store.RunnerRegistry
	controller := NewRunnerController(runtimeSupervisor).WithRegistryPersistence(func(_ context.Context, registry store.RunnerRegistry) error {
		saved = append(saved, registry)
		return nil
	})
	for _, id := range []string{"first", "second"} {
		if _, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
			ID: id, Runtime: "llamacpp", Role: "main", Backend: "cpu",
			Host: "127.0.0.1", Port: 9731, Upstream: "http://127.0.0.1:9731",
		}); err != nil {
			t.Fatalf("create %q: %v", id, err)
		}
	}
	if _, err := controller.RouteRunner(context.Background(), "main", "first"); err != nil {
		t.Fatalf("route first: %v", err)
	}
	if _, err := controller.CloseRunner(context.Background(), "second"); err != nil {
		t.Fatalf("close second: %v", err)
	}
	if len(saved) != 4 {
		t.Fatalf("registry saves = %d, want 4", len(saved))
	}
	last := saved[len(saved)-1]
	if len(last.Runners) != 1 || last.Runners[0].ID != "first" {
		t.Fatalf("persisted runners = %#v", last.Runners)
	}
	if got := last.Routes["main"]; got != "first" {
		t.Fatalf("persisted routes = %#v", last.Routes)
	}
	restored := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	if issues := RestoreRunnerRegistry(restored, last); len(issues) != 0 {
		t.Fatalf("restore persisted registry: %#v", issues)
	}
	if got := restored.Snapshot().Routes[supervisor.RoleMain]; got != "first" {
		t.Fatalf("restored route = %q", got)
	}
}

func TestRunnerControllerRestoresLegacyGPUDecodeAsUpstreamDefault(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "litert-lm")
	model := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(executable, []byte("runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	var persisted store.RunnerRegistry
	original := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true, RunnerRuntimeDir: t.TempDir(), PlatformOS: "darwin", PlatformArch: "arm64",
	})
	controller := NewRunnerController(original).WithRegistryPersistence(func(_ context.Context, registry store.RunnerRegistry) error {
		persisted = registry
		return nil
	})
	settings := &control.LiteRTSettings{
		Backend: "gpu", GPUDecodeStepsPerSync: 0,
		UpstreamDefaults: []string{"maxNumTokens", "cache", "cpuThreadCount", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget"},
	}
	if _, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID: "gpu-main", Runtime: "litert", Role: "main", Backend: "gpu", Executable: executable,
		ModelPath: model, ModelID: "gemma4", Host: "127.0.0.1", Port: 9741, Launch: true, LiteRT: settings,
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate the persisted settings written by the previous runtime version.
	persisted.Runners[0].LiteRT.GPUDecodeStepsPerSync = 7
	original.Close()

	restored := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true, RunnerRuntimeDir: t.TempDir(), PlatformOS: "darwin", PlatformArch: "arm64",
	})
	t.Cleanup(restored.Close)
	if issues := RestoreRunnerRegistry(restored, persisted); len(issues) != 0 {
		t.Fatalf("restore issues = %#v", issues)
	}
	runner, ok := restored.Runner("gpu-main")
	if !ok || runner.LiteRT == nil || runner.LiteRT.GPUDecodeStepsPerSync != 0 {
		t.Fatalf("restored LiteRT settings = %#v", runner.LiteRT)
	}
}

func TestRunnerControllerRestoresRegistryAfterPersistenceFailure(t *testing.T) {
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	failPersist := false
	controller := NewRunnerController(runtimeSupervisor).WithRegistryPersistence(func(_ context.Context, _ store.RunnerRegistry) error {
		if failPersist {
			return errors.New("persist registry")
		}
		return nil
	})
	create := func(id string, port int) {
		t.Helper()
		if _, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
			ID: id, Runtime: "llamacpp", Role: "main", Backend: "cpu",
			Host: "127.0.0.1", Port: port, Upstream: "http://127.0.0.1:9731",
		}); err != nil {
			t.Fatalf("create %q: %v", id, err)
		}
	}

	create("first", 9731)
	failPersist = true
	if _, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID: "second", Runtime: "llamacpp", Role: "main", Backend: "cpu",
		Host: "127.0.0.1", Port: 9732, Upstream: "http://127.0.0.1:9732",
	}); err == nil {
		t.Fatal("create should return persistence failure")
	}
	if _, ok := runtimeSupervisor.Runner("second"); ok {
		t.Fatal("failed create remained in live registry")
	}

	port := 9733
	if _, err := controller.UpdateRunner(context.Background(), "first", control.RunnerPatch{Port: &port}); err == nil {
		t.Fatal("update should return persistence failure")
	}
	if runner, _ := runtimeSupervisor.Runner("first"); runner.Port != 9731 {
		t.Fatalf("failed update port = %d, want 9731", runner.Port)
	}

	failPersist = false
	create("second", 9732)
	if _, err := controller.RouteRunner(context.Background(), "main", "first"); err != nil {
		t.Fatalf("route first: %v", err)
	}
	failPersist = true
	if _, err := controller.RouteRunner(context.Background(), "main", "second"); err == nil {
		t.Fatal("route should return persistence failure")
	}
	if got := runtimeSupervisor.Snapshot().Routes[supervisor.RoleMain]; got != "first" {
		t.Fatalf("failed route = %q, want first", got)
	}
	if _, err := controller.CloseRunner(context.Background(), "second"); err == nil {
		t.Fatal("close should return persistence failure")
	}
	if _, ok := runtimeSupervisor.Runner("second"); !ok {
		t.Fatal("failed close removed runner from live registry")
	}
}

func TestAdapterFieldParity(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name            string
		source          any
		target          any
		sourceToTarget  map[string]string
		sourceOmissions map[string]string
		targetOmissions map[string]string
	}{
		{
			name:   "runtime config to litert patch",
			source: control.RuntimeControlConfig{},
			target: supervisor.LiteRTPatch{},
			sourceToTarget: map[string]string{
				"Upstream":         "Upstream",
				"RuntimeExe":       "Executable",
				"RuntimeHost":      "Host",
				"RuntimePort":      "Port",
				"ModelFile":        "ModelPath",
				"ModelID":          "ModelID",
				"HuggingFaceToken": "HuggingFaceToken",
				"ImportModel":      "ImportModel",
				"LaunchRuntime":    "Launch",
				"RuntimeVerbose":   "Verbose",
			},
		},
		{
			name:   "runtime status",
			source: supervisor.RuntimeStatus{},
			target: control.RuntimeStatus{},
			sourceToTarget: map[string]string{
				"State":       "State",
				"Executable":  "Executable",
				"Version":     "Version",
				"ModelID":     "ModelID",
				"ModelFile":   "ModelFile",
				"Upstream":    "Upstream",
				"Mode":        "Mode",
				"LogSequence": "LogSequence",
				"Detail":      "Detail",
			},
		},
		{
			name:   "runner spec",
			source: control.RunnerSpec{},
			target: supervisor.RunnerSpec{},
			sourceToTarget: map[string]string{
				"ID":               "ID",
				"Runtime":          "Runtime",
				"Role":             "Role",
				"Backend":          "Backend",
				"Device":           "Device",
				"Executable":       "Executable",
				"ModelPath":        "ModelPath",
				"ModelID":          "ModelID",
				"Host":             "Host",
				"Port":             "Port",
				"Launch":           "Launch",
				"Upstream":         "Upstream",
				"Command":          "Command",
				"CommandLine":      "CommandLine",
				"HuggingFaceToken": "HuggingFaceToken",
				"Verbose":          "Verbose",
				"RestartPolicy":    "RestartPolicy",
				"LiteRT":           "LiteRT",
			},
		},
		{
			name:   "runner patch",
			source: control.RunnerPatch{},
			target: supervisor.RunnerPatch{},
			sourceToTarget: map[string]string{
				"Runtime":          "Runtime",
				"Role":             "Role",
				"Backend":          "Backend",
				"Device":           "Device",
				"Executable":       "Executable",
				"ModelPath":        "ModelPath",
				"ModelID":          "ModelID",
				"Host":             "Host",
				"Port":             "Port",
				"Launch":           "Launch",
				"Upstream":         "Upstream",
				"Command":          "Command",
				"CommandLine":      "CommandLine",
				"HuggingFaceToken": "HuggingFaceToken",
				"Verbose":          "Verbose",
				"RestartPolicy":    "RestartPolicy",
				"LiteRT":           "LiteRT",
			},
		},
		{
			name:   "runner snapshot",
			source: supervisor.RunnerSnapshot{},
			target: control.RunnerSnapshot{},
			sourceToTarget: map[string]string{
				"ID":              "ID",
				"Runtime":         "Runtime",
				"Role":            "Role",
				"Backend":         "Backend",
				"Device":          "Device",
				"Executable":      "Executable",
				"Version":         "Version",
				"ModelPath":       "ModelPath",
				"ModelID":         "ModelID",
				"Host":            "Host",
				"Port":            "Port",
				"Launch":          "Launch",
				"Implicit":        "Implicit",
				"Verbose":         "Verbose",
				"State":           "State",
				"PID":             "PID",
				"Upstream":        "Upstream",
				"Command":         "Command",
				"Capabilities":    "Capabilities",
				"LastError":       "LastError",
				"LogSequence":     "LogSequence",
				"Detail":          "Detail",
				"Health":          "Health",
				"LastHealthCheck": "LastHealthCheck",
				"HealthFailures":  "HealthFailures",
				"RestartPolicy":   "RestartPolicy",
				"RestartAttempts": "RestartAttempts",
				"LiteRT":          "LiteRT",
			},
		},
		{
			name:   "snapshot response",
			source: supervisor.Snapshot{},
			target: control.RunnerSnapshotResponse{},
			sourceToTarget: map[string]string{
				"Runners": "Runners",
				"Routes":  "Routes",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertFieldParity(t, tt.source, tt.target, tt.sourceToTarget, tt.sourceOmissions, tt.targetOmissions)
		})
	}
}

func TestRuntimeConfigPatchMappingPreservesValues(t *testing.T) {
	t.Parallel()

	launch := true
	importModel := false
	verbose := true
	token := "hf_secret"
	patch := toSupervisorLiteRTPatch(control.RuntimeControlConfig{
		Upstream:         "http://127.0.0.1:9999",
		RuntimeExe:       "/bin/litert-lm",
		RuntimeHost:      "127.0.0.1",
		RuntimePort:      intPtr(9491),
		ModelFile:        "model.litertlm",
		ModelID:          "gemma4",
		HuggingFaceToken: &token,
		ImportModel:      &importModel,
		LaunchRuntime:    &launch,
		RuntimeVerbose:   &verbose,
	})

	if patch.Upstream != "http://127.0.0.1:9999" ||
		patch.Executable != "/bin/litert-lm" ||
		patch.Host != "127.0.0.1" ||
		patch.Port != 9491 ||
		patch.ModelPath != "model.litertlm" ||
		patch.ModelID != "gemma4" ||
		patch.HuggingFaceToken == nil || *patch.HuggingFaceToken != "hf_secret" ||
		patch.ImportModel == nil || *patch.ImportModel ||
		patch.Launch == nil || !*patch.Launch ||
		patch.Verbose == nil || !*patch.Verbose {
		t.Fatalf("patch mapping = %#v", patch)
	}
}

func TestRunnerSpecAndPatchMappingPreservesValues(t *testing.T) {
	t.Parallel()

	spec := toSupervisorRunnerSpec(control.RunnerSpec{
		ID:               "runner-1",
		Runtime:          "llamacpp",
		Role:             "embedding",
		Backend:          "metal",
		Executable:       "/bin/llama-server",
		ModelPath:        "model.gguf",
		ModelID:          "qwen3",
		Host:             "127.0.0.1",
		Port:             9492,
		Launch:           true,
		Upstream:         "http://127.0.0.1:9492",
		Command:          []string{"runner", "--port", "9492"},
		CommandLine:      "runner --port 9492",
		HuggingFaceToken: "hf_secret",
		Verbose:          true,
		RestartPolicy:    "on-failure",
	})
	if spec.ID != "runner-1" ||
		spec.Runtime != supervisor.RuntimeLlamaCPP ||
		spec.Role != supervisor.RoleEmbedding ||
		spec.Backend != supervisor.BackendMetal ||
		spec.Executable != "/bin/llama-server" ||
		spec.ModelPath != "model.gguf" ||
		spec.ModelID != "qwen3" ||
		spec.Host != "127.0.0.1" ||
		spec.Port != 9492 ||
		!spec.Launch ||
		spec.Upstream != "http://127.0.0.1:9492" ||
		!reflect.DeepEqual(spec.Command, []string{"runner", "--port", "9492"}) ||
		spec.CommandLine != "runner --port 9492" ||
		spec.HuggingFaceToken != "hf_secret" ||
		!spec.Verbose ||
		spec.RestartPolicy != supervisor.RestartOnFailure {
		t.Fatalf("spec mapping = %#v", spec)
	}

	commandLine := "runner --port 9493"
	token := "hf_next"
	verbose := true
	launch := false
	patch := toSupervisorRunnerPatch(control.RunnerPatch{
		Runtime:          "litert",
		Role:             "main",
		Backend:          "gpu",
		Executable:       "/bin/litert-lm",
		ModelPath:        "model.litertlm",
		ModelID:          "gemma4",
		Host:             "127.0.0.1",
		Port:             intPtr(9493),
		Launch:           &launch,
		Upstream:         "http://127.0.0.1:9493",
		Command:          []string{"litert-lm", "serve"},
		CommandLine:      &commandLine,
		HuggingFaceToken: &token,
		Verbose:          &verbose,
		RestartPolicy:    "on-failure",
		LiteRT:           &control.LiteRTSettings{Backend: "gpu", GPUDecodeStepsPerSync: 7},
	})
	if patch.Runtime != supervisor.RuntimeLiteRT ||
		patch.Role != supervisor.RoleMain ||
		patch.Backend != supervisor.BackendGPU ||
		patch.Port == nil || *patch.Port != 9493 ||
		patch.Launch == nil || *patch.Launch ||
		patch.CommandLine == nil || *patch.CommandLine != commandLine ||
		patch.HuggingFaceToken == nil || *patch.HuggingFaceToken != token ||
		patch.Verbose == nil || !*patch.Verbose ||
		patch.RestartPolicy != supervisor.RestartOnFailure ||
		patch.LiteRT == nil || patch.LiteRT.GPUDecodeStepsPerSync != 7 {
		t.Fatalf("patch mapping = %#v", patch)
	}
}

func TestSnapshotMappingPreservesRoutesAndClonesMutableFields(t *testing.T) {
	t.Parallel()

	source := supervisor.Snapshot{
		Runners: []supervisor.RunnerSnapshot{{
			ID:              "main-alias",
			Runtime:         supervisor.RuntimeLiteRT,
			Role:            supervisor.RoleMain,
			Backend:         supervisor.BackendCPU,
			State:           supervisor.StateRunning,
			Command:         []string{"runner", "--port", "9491"},
			Capabilities:    map[string]string{"chat": "true"},
			Health:          supervisor.HealthHealthy,
			HealthFailures:  2,
			RestartPolicy:   supervisor.RestartOnFailure,
			RestartAttempts: 1,
			LiteRT:          &supervisor.LiteRTSettings{Backend: "gpu", GPUDecodeStepsPerSync: 7},
		}},
		Routes: map[supervisor.Role]string{supervisor.RoleMain: "main-alias"},
	}
	snapshot := toControlRunnerSnapshotResponse(source)
	snapshot.Runners[0].Command[0] = "mutated"
	snapshot.Runners[0].Capabilities["chat"] = "mutated"
	snapshot.Routes["main"] = "mutated"

	again := toControlRunnerSnapshotResponse(source)
	if again.Routes["main"] != "main-alias" {
		t.Fatalf("routes = %#v", again.Routes)
	}
	if again.Runners[0].LiteRT == nil || again.Runners[0].LiteRT.GPUDecodeStepsPerSync != 7 {
		t.Fatalf("LiteRT settings = %#v", again.Runners[0].LiteRT)
	}
	if again.Runners[0].Runtime != "litert" ||
		again.Runners[0].Role != "main" ||
		again.Runners[0].Backend != "cpu" ||
		again.Runners[0].State != "running" ||
		again.Runners[0].Health != "healthy" ||
		again.Runners[0].HealthFailures != 2 ||
		again.Runners[0].RestartPolicy != "on-failure" ||
		again.Runners[0].RestartAttempts != 1 {
		t.Fatalf("runner strings = %#v", again.Runners[0])
	}
	if again.Runners[0].Command[0] != "runner" {
		t.Fatalf("command = %#v, want original command", again.Runners[0].Command)
	}
	if again.Runners[0].Capabilities["chat"] != "true" {
		t.Fatalf("capabilities = %#v, want original capabilities", again.Runners[0].Capabilities)
	}
}

func assertFieldParity(
	t *testing.T,
	source any,
	target any,
	sourceToTarget map[string]string,
	sourceOmissions map[string]string,
	targetOmissions map[string]string,
) {
	t.Helper()
	sourceType := reflect.TypeOf(source)
	targetType := reflect.TypeOf(target)

	for i := 0; i < sourceType.NumField(); i++ {
		sourceField := sourceType.Field(i).Name
		targetField, mapped := sourceToTarget[sourceField]
		_, omitted := sourceOmissions[sourceField]
		if mapped == omitted {
			t.Fatalf("%s.%s must be mapped or omitted with reason", sourceType.Name(), sourceField)
		}
		if mapped {
			if _, ok := targetType.FieldByName(targetField); !ok {
				t.Fatalf("%s.%s maps to missing %s.%s", sourceType.Name(), sourceField, targetType.Name(), targetField)
			}
		}
	}

	mappedTargets := map[string]bool{}
	for _, targetField := range sourceToTarget {
		mappedTargets[targetField] = true
	}
	for i := 0; i < targetType.NumField(); i++ {
		targetField := targetType.Field(i).Name
		_, omitted := targetOmissions[targetField]
		if !mappedTargets[targetField] && !omitted {
			t.Fatalf("%s.%s is not mapped or omitted with reason", targetType.Name(), targetField)
		}
	}
}

func intPtr(value int) *int {
	return &value
}
