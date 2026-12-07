package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/launch"
	"g0litellama/internal/litert"
	"g0litellama/internal/runtimeinstaller"
)

func TestSharedLaunchPreviewMatchesActuallyStartedArgv(t *testing.T) {
	executable, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freeLocalPort(t)
	selection := launch.Selection{
		Runtime: launch.RuntimeLlamaCPP, Backend: "cpu", Role: launch.RoleMain,
		Variant: "llama-cpu", ModelID: "model", OffloadMode: launch.OffloadFit,
		OptionOverrides: map[string]string{}, CustomArgs: []string{"--ctx-size", " 4096 "},
		Port: port,
	}
	plan, err := launch.BuildPlan(launch.PlanInput{
		Selection: selection,
		Models: []catalog.Entry{{
			ID: "model", Runtime: launch.RuntimeLlamaCPP, Role: launch.RoleMain,
			State: catalog.StatePresent, TargetPath: modelPath,
		}},
		Variants: []launch.RuntimeVariant{{Name: "llama-cpu", Backend: "cpu", Executable: executable, Ready: true}},
		PortBusy: func(string, int) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(runtimeSupervisor.Close)
	runnerID, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: plan.Spec.ID, Runtime: Runtime(plan.Spec.Runtime), Role: Role(plan.Spec.Role),
		Backend: Backend(plan.Spec.Backend), Device: plan.Spec.Device,
		Executable: plan.Spec.Executable, ModelPath: plan.Spec.ModelPath, ModelID: plan.Spec.ModelID,
		Host: plan.Spec.Host, Port: plan.Spec.Port, Launch: plan.Spec.Launch,
		Upstream: plan.Spec.Upstream, Command: append([]string(nil), plan.Spec.Command...),
	})
	if err != nil {
		t.Fatal(err)
	}
	var childOutput bytes.Buffer
	runtimeSupervisor.stdoutTee = &childOutput
	runtimeSupervisor.stderrTee = &childOutput
	if err := runtimeSupervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	args := strings.TrimSpace(readHelperArgs(t, argsFile, &childOutput, 1))
	if args != strings.Join(plan.Argv[1:], " ") {
		t.Fatalf("started args = %q, preview = %#v", args, plan.Argv)
	}
	running, ok := runtimeSupervisor.Runner(runnerID)
	if !ok || !reflect.DeepEqual(running.Command, plan.Argv) {
		t.Fatalf("running command = %#v, preview = %#v", running.Command, plan.Argv)
	}
	if !strings.Contains(args, "--ctx-size 4096") || strings.Contains(args, "  4096 ") {
		t.Fatalf("custom argument was not canonically executed: %q", args)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := runtimeSupervisor.StopRunner(stopCtx, runnerID); err != nil {
		t.Fatal(err)
	}
	if running.Port != port {
		t.Fatalf("running port = %d, want %d", running.Port, port)
	}
}

func TestLiteRTLaunchExecutesPlanWithPrivatePerRunnerConfig(t *testing.T) {
	executable, argsFile := writeLiteRTHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freeLocalPort(t)
	runtimeRoot := t.TempDir()
	cacheRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(cacheRoot, "managed-cache")
	configPath := liteRTRunnerConfigPath(runtimeRoot, "litert-plan")
	command := []string{executable, "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--config", configPath}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: runtimeRoot})
	t.Cleanup(runtimeSupervisor.Close)
	runnerID, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "litert-plan", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1",
		Port: port, Launch: true, Command: command,
		LiteRT: &LiteRTSettings{
			Backend: "gpu", MaxNumTokens: 16384, Cache: "disk", CPUThreadCount: 6, UpstreamDefaults: []string{"gpuDecodeStepsPerSync"},
			SpeculativeDecoding: true, ActivationDataType: "fp16", VisionBackend: "gpu",
			AudioBackend: "cpu", Thinking: false, ThinkingBudget: 2048, ConfigPath: configPath,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var childOutput bytes.Buffer
	runtimeSupervisor.stdoutTee = &childOutput
	runtimeSupervisor.stderrTee = &childOutput
	if err := runtimeSupervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	if args := strings.TrimSpace(readHelperArgs(t, argsFile, &childOutput, 1)); args != strings.Join(command[1:], " ") {
		t.Fatalf("started args = %q, plan = %#v", args, command)
	}
	running, ok := runtimeSupervisor.Runner(runnerID)
	if !ok || running.LiteRT == nil || running.LiteRT.ConfigPath == "" {
		t.Fatalf("running LiteRT settings = %#v", running.LiteRT)
	}
	info, err := os.Stat(running.LiteRT.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(running.LiteRT.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	model := config["models"].(map[string]any)["gemma4"].(map[string]any)
	if model["backend"] != "gpu" || model["max_num_tokens"] != float64(16384) || model["cache"] != "disk" || model["thinking"] != false {
		t.Fatalf("config model = %#v", model)
	}
	if _, exists := model["cache_dir"]; exists {
		t.Fatalf("unsupported custom cache directory emitted: %#v", model)
	}
	if _, exists := model["gpu_decode_steps_per_sync"]; exists {
		t.Fatalf("unsupported decode setting emitted: %#v", model)
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("application created custom cache directory: %v", err)
	}
	if err := runtimeSupervisor.RestartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	restarted, ok := runtimeSupervisor.Runner(runnerID)
	if !ok || restarted.LiteRT == nil || restarted.LiteRT.CachePath != "" {
		t.Fatalf("restarted LiteRT settings = %#v", restarted.LiteRT)
	}
	restartedData, err := os.ReadFile(restarted.LiteRT.ConfigPath)
	if err != nil || bytes.Contains(restartedData, []byte(`"cache_dir"`)) {
		t.Fatalf("restarted config = %s, %v", restartedData, err)
	}
	if _, err := runtimeSupervisor.CloseRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(running.LiteRT.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("config survived close: %v", err)
	}
}

func TestLiteRTEmbeddingLaunchRunsCoreLiteRTServer(t *testing.T) {
	helper, argsFile := writeLiteRTHelper(t)
	generation := t.TempDir()
	executable := filepath.Join(generation, "bin", "litert-lm")
	python := runtimeinstaller.ManagedLiteRTPython(executable, runtime.GOOS)
	if err := os.MkdirAll(filepath.Dir(python), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(helper, python); err != nil {
		t.Fatal(err)
	}
	modelDir := t.TempDir()
	modelPath, tokenizerPath := filepath.Join(modelDir, "embedding.tflite"), filepath.Join(modelDir, "sentencepiece.model")
	runtimeRoot := t.TempDir()
	plan, err := launch.BuildPlan(launch.PlanInput{
		Selection: launch.Selection{Runtime: launch.RuntimeLiteRT, Backend: "cpu", Role: launch.RoleEmbedding, ModelID: "embedding", Port: freeLocalPort(t)},
		Models: []catalog.Entry{{
			ID: "embedding", Runtime: launch.RuntimeLiteRT, Role: launch.RoleEmbedding, State: catalog.StatePresent,
			TargetPath: modelPath, Companions: []catalog.Companion{{Filename: "sentencepiece.model", TargetPath: tokenizerPath}},
		}},
		LiteRTExecutable: executable,
		RunnerRuntimeDir: runtimeRoot,
		PortBusy:         func(string, int) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: runtimeRoot})
	t.Cleanup(runtimeSupervisor.Close)
	runnerID, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: plan.Spec.ID, Runtime: RuntimeLiteRT, Role: RoleEmbedding, Backend: BackendCPU,
		Executable: plan.Spec.Executable, ModelPath: plan.Spec.ModelPath, ModelID: plan.Spec.ModelID,
		Host: plan.Spec.Host, Port: plan.Spec.Port, Launch: true, Command: append([]string(nil), plan.Spec.Command...),
	})
	if err != nil {
		t.Fatal(err)
	}
	var childOutput bytes.Buffer
	runtimeSupervisor.stdoutTee = &childOutput
	runtimeSupervisor.stderrTee = &childOutput
	if err := runtimeSupervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	if args := strings.TrimSpace(readHelperArgs(t, argsFile, &childOutput, 1)); args != strings.Join(plan.Argv[1:], " ") {
		t.Fatalf("started args = %q, plan = %#v", args, plan.Argv)
	}
	script, err := os.ReadFile(plan.Argv[1])
	if err != nil || !bytes.Equal(script, litert.EmbeddingServerScript) {
		t.Fatalf("embedding server script at %s = %d bytes, %v", plan.Argv[1], len(script), err)
	}
	running, _ := runtimeSupervisor.Runner(runnerID)
	if got, ok := runtimeSupervisor.UpstreamForPath("/v1/embeddings"); !ok || got != running.Upstream {
		t.Fatalf("embeddings upstream = %q, %v; want %q", got, ok, running.Upstream)
	}
	if _, err := runtimeSupervisor.CloseRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(plan.Argv[1]); !os.IsNotExist(err) {
		t.Fatalf("embedding script survived runner close: %v", err)
	}
}

func TestNativeLiteRTEmbeddingUsesUpstreamImportConfigAndLifecycle(t *testing.T) {
	helper, argsFile := writeLiteRTHelper(t)
	root := t.TempDir()
	modelPath := filepath.Join(root, "embedding.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(root, "registry")
	entryDir := filepath.Join(registry, "embeddinggemma2-litert")
	importMarker := filepath.Join(root, "imported")
	executable := filepath.Join(root, "litert-lm")
	script := "#!/bin/sh\ncase \"$1\" in\n" +
		"list) echo " + shellQuote("Listing models in: "+registry) + "; if test -f " + shellQuote(importMarker) + "; then echo embeddinggemma2-litert; fi; exit 0;;\n" +
		"import) mkdir -p " + shellQuote(entryDir) + "; cp \"$2\" " + shellQuote(filepath.Join(entryDir, "model.litertlm")) + "; touch " + shellQuote(importMarker) + "; exit 0;;\nesac\n" +
		"exec " + shellQuote(helper) + " \"$@\"\n"
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	runtimeRoot := filepath.Join(root, "runners")
	plan, err := launch.BuildPlan(launch.PlanInput{
		Selection:        launch.Selection{Runtime: launch.RuntimeLiteRT, Backend: "gpu", Role: launch.RoleEmbedding, ModelID: "embeddinggemma2-litert", Port: freeLocalPort(t)},
		Models:           []catalog.Entry{{ID: "embeddinggemma2-litert", Runtime: launch.RuntimeLiteRT, Role: launch.RoleEmbedding, State: catalog.StatePresent, TargetPath: modelPath}},
		LiteRTExecutable: executable, RunnerRuntimeDir: runtimeRoot, PortBusy: func(string, int) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: runtimeRoot})
	t.Cleanup(s.Close)
	settings := defaultLiteRTSettings("gpu", plan.Spec.LiteRT.ConfigPath)
	settings.VisionBackend, settings.AudioBackend = "cpu", "cpu"
	settings.UpstreamDefaults = slices.DeleteFunc(settings.UpstreamDefaults, func(field string) bool { return field == "visionBackend" || field == "audioBackend" })
	id, err := s.CreateRunner(RunnerSpec{ID: plan.Spec.ID, Runtime: RuntimeLiteRT, Role: RoleEmbedding, Backend: BackendGPU, Executable: executable, ModelPath: modelPath, ModelID: plan.Spec.ModelID, Host: plan.Spec.Host, Port: plan.Spec.Port, Launch: true, Command: plan.Spec.Command, LiteRT: settings})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	s.stdoutTee, s.stderrTee = &output, &output
	if err := s.StartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(importMarker); err != nil {
		t.Fatalf("native model was not imported: %v", err)
	}
	if got := strings.TrimSpace(readHelperArgs(t, argsFile, &output, 1)); got != strings.Join(plan.Argv[1:], " ") {
		t.Fatalf("native command = %q, want %q", got, plan.Argv)
	}
	if upstream, ok := s.UpstreamForPath("/v1/embeddings"); !ok || upstream != plan.Upstream {
		t.Fatalf("embedding route = %q, %v", upstream, ok)
	}
	data, err := os.ReadFile(settings.ConfigPath)
	if err != nil || !bytes.Contains(data, []byte(`"backend":"gpu"`)) {
		t.Fatalf("native config = %s, %v", data, err)
	}
	if err := s.RestartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(settings.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("native config remains after close: %v", err)
	}
	if _, err := os.Stat(modelPath); err != nil {
		t.Fatalf("native model was removed: %v", err)
	}
}

func TestLiteRTDiskCacheUsesUpstreamLocationWithoutTouchingOldCache(t *testing.T) {
	executable, _ := writeLiteRTHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldCache := filepath.Join(filepath.Dir(modelPath), ".g0litellama-cache")
	if err := os.Mkdir(oldCache, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(oldCache, "keep.bin")
	if err := os.WriteFile(marker, []byte("old cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: t.TempDir()})
	t.Cleanup(s.Close)
	settings := defaultLiteRTSettings("gpu", "")
	settings.Cache = "disk"
	settings.UpstreamDefaults = slices.DeleteFunc(settings.UpstreamDefaults, func(field string) bool { return field == "cache" })
	id, err := s.CreateRunner(RunnerSpec{ID: "upstream-cache", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU, Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1", Port: freeLocalPort(t), Launch: true, LiteRT: settings})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := s.RestartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	runner, _ := s.Runner(id)
	data, err := os.ReadFile(runner.LiteRT.ConfigPath)
	if err != nil || !bytes.Contains(data, []byte(`"cache":"disk"`)) || bytes.Contains(data, []byte(`"cache_dir"`)) {
		t.Fatalf("upstream config = %s, %v", data, err)
	}
	registry := s.RunnerRegistry()
	if _, err := s.CloseRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if issues := s.RestoreRegistry(registry); len(issues) != 0 {
		t.Fatalf("restore issues = %v", issues)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "old cache" {
		t.Fatalf("old cache was touched: %q, %v", data, err)
	}
}

func TestLiteRTRunnerNormalizationValidatesModelID(t *testing.T) {
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: filepath.Join(t.TempDir(), "runners")})
	t.Cleanup(runtimeSupervisor.Close)

	_, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "unsafe-model-id", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		ModelID: "../unsafe", Host: "127.0.0.1", Port: freeLocalPort(t), Launch: true,
	})
	if err == nil || !strings.Contains(err.Error(), "unsafe LiteRT-LM model ID") {
		t.Fatalf("create runner error = %v, want unsafe model ID rejection", err)
	}

	id, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "safe-model-id", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		ModelID: "google/gemma4", Host: "127.0.0.1", Port: freeLocalPort(t), Launch: true,
	})
	if err != nil {
		t.Fatalf("create runner with safe model ID: %v", err)
	}
	runner, ok := runtimeSupervisor.Runner(id)
	if !ok || runner.ModelID != "google/gemma4" {
		t.Fatalf("safe model ID = %q/%v, want google/gemma4", runner.ModelID, ok)
	}
}

func TestLiteRTStartRejectsUnsafeModelIDBeforeSideEffects(t *testing.T) {
	executable, argsFile := writeLiteRTHelper(t)
	runtimeRoot := filepath.Join(t.TempDir(), "runners")
	runtimeSupervisor := New(Config{
		DefaultLiteRT: LiteRTConfig{
			Launch: true, Executable: executable, ModelID: "../unsafe",
			Host: "127.0.0.1", Port: freeLocalPort(t),
		},
		RunnerRuntimeDir: runtimeRoot,
	})
	t.Cleanup(runtimeSupervisor.Close)

	err := runtimeSupervisor.StartRunner(context.Background(), DefaultMainRunnerID)
	if err == nil || !strings.Contains(err.Error(), "unsafe LiteRT-LM model ID") {
		t.Fatalf("start runner error = %v, want unsafe model ID rejection", err)
	}
	if _, err := os.Stat(runtimeRoot); !os.IsNotExist(err) {
		t.Fatalf("runtime directory exists after rejected start: %v", err)
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Fatalf("helper ran after rejected start: %v", err)
	}
}

func TestLiteRTRestoreRebuildsConfigArgumentForChangedRuntimeRoot(t *testing.T) {
	executable, argsFile := writeLiteRTHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldRoot := t.TempDir()
	oldConfig := liteRTRunnerConfigPath(oldRoot, "restored-litert")
	port := freeLocalPort(t)
	registry := RunnerRegistry{Version: RunnerRegistryVersion, Runners: []RunnerDefinition{{
		ID: "restored-litert", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1", Port: port, Launch: true,
		Command: []string{executable, "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--config=" + oldConfig},
		LiteRT:  &LiteRTSettings{Backend: "gpu", CachePath: "/old/cache", GPUDecodeStepsPerSync: 5, ConfigPath: oldConfig, UpstreamDefaults: []string{"maxNumTokens", "cache", "cpuThreadCount", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget"}},
	}}}

	newRoot := t.TempDir()
	restored := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: newRoot})
	t.Cleanup(restored.Close)
	t.Cleanup(func() {
		running, ok := restored.Runner("restored-litert")
		if !ok {
			return
		}
		if err := restored.StopRunner(context.Background(), "restored-litert"); err != nil {
			t.Errorf("stop restored test runner: %v", err)
		}
		if running.PID != 0 {
			waitForProcessExit(t, running.PID)
		}
	})
	if issues := restored.RestoreRegistry(registry); len(issues) != 0 {
		t.Fatalf("restore issues = %v", issues)
	}
	wantConfig := liteRTRunnerConfigPath(newRoot, "restored-litert")
	runner, ok := restored.Runner("restored-litert")
	if !ok || runner.LiteRT == nil || runner.LiteRT.ConfigPath != wantConfig || runner.LiteRT.GPUDecodeStepsPerSync != 0 || runner.LiteRT.CachePath != "" {
		t.Fatalf("restored config = %#v, want %q", runner.LiteRT, wantConfig)
	}
	wantCommand := []string{executable, "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--config", wantConfig}
	if !reflect.DeepEqual(runner.Command, wantCommand) {
		t.Fatalf("restored command = %#v, want %#v", runner.Command, wantCommand)
	}
	var childOutput bytes.Buffer
	restored.stdoutTee = &childOutput
	restored.stderrTee = &childOutput
	if err := restored.StartRunner(context.Background(), "restored-litert"); err != nil {
		t.Fatal(err)
	}
	if args := strings.TrimSpace(readHelperArgs(t, argsFile, &childOutput, 1)); args != strings.Join(wantCommand[1:], " ") {
		t.Fatalf("started args = %q, want %q", args, strings.Join(wantCommand[1:], " "))
	}
	data, err := os.ReadFile(wantConfig)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"gpu_decode_steps_per_sync"`) || strings.Contains(string(data), `"cache_dir"`) {
		t.Fatalf("restored config = %s", data)
	}
}

func TestLiteRTRestartDoesNotFollowConfigSymlink(t *testing.T) {
	executable, _ := writeLiteRTHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: t.TempDir()})
	t.Cleanup(runtimeSupervisor.Close)
	t.Cleanup(func() {
		running, ok := runtimeSupervisor.Runner("safe-config")
		if !ok {
			return
		}
		if err := runtimeSupervisor.StopRunner(context.Background(), "safe-config"); err != nil {
			t.Errorf("stop symlink test runner: %v", err)
		}
		if running.PID != 0 {
			waitForProcessExit(t, running.PID)
		}
	})
	runnerID, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "safe-config", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1",
		Port: freeLocalPort(t), Launch: true,
		LiteRT: &LiteRTSettings{Backend: "cpu", UpstreamDefaults: []string{
			"maxNumTokens", "cache", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := runtimeSupervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	running, _ := runtimeSupervisor.Runner(runnerID)
	if err := runtimeSupervisor.StopRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(running.LiteRT.ConfigPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, running.LiteRT.ConfigPath); err != nil {
		t.Fatal(err)
	}
	if err := runtimeSupervisor.StartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "safe" {
		t.Fatalf("config symlink target overwritten: %q", data)
	}
}

func TestLiteRTRuntimeConfigIsRemovedWhenRunnerBecomesExternal(t *testing.T) {
	executable, _ := writeLiteRTHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: t.TempDir()})
	t.Cleanup(runtimeSupervisor.Close)
	id, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "becomes-external", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1",
		Port: freeLocalPort(t), Launch: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := runtimeSupervisor.StartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	running, _ := runtimeSupervisor.Runner(id)
	if err := runtimeSupervisor.StopRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	launch := false
	if err := runtimeSupervisor.UpdateRunner(id, RunnerPatch{Launch: &launch, Upstream: "http://127.0.0.1:9499"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(running.LiteRT.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("managed config survived external transition: %v", err)
	}
}

func TestLiteRTEmbeddingRejectsCommandsOtherThanTheCoreServer(t *testing.T) {
	runtimeRoot := t.TempDir()
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: runtimeRoot})
	t.Cleanup(runtimeSupervisor.Close)
	python := filepath.Join(t.TempDir(), "python")
	port := freeLocalPort(t)
	valid := litert.EmbeddingServerCommand(python, litert.EmbeddingServerScriptPath(runtimeRoot, "embedding"),
		"127.0.0.1", port, "/models/embedding.tflite", "/models/sentencepiece.model", "embedding", "cpu", 0)
	for name, mutate := range map[string]func([]string) []string{
		"litert serve": func([]string) []string {
			return []string{"/bin/litert-lm", "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port)}
		},
		"foreign script":     func(command []string) []string { command[1] = "/tmp/evil.py"; return command },
		"relative tokenizer": func(command []string) []string { command[9] = "sentencepiece.model"; return command },
		"extra argument":     func(command []string) []string { return append(command, "--debug") },
		"bad threads":        func(command []string) []string { return append(command, "--threads", "0") },
	} {
		command := mutate(append([]string(nil), valid...))
		spec := RunnerSpec{
			ID: "embedding", Runtime: RuntimeLiteRT, Role: RoleEmbedding, Backend: BackendCPU, Executable: command[0],
			ModelPath: "/models/embedding.tflite", ModelID: "embedding", Host: "127.0.0.1", Port: port, Launch: true, Command: command,
		}
		if _, err := runtimeSupervisor.CreateRunner(spec); err == nil || !strings.Contains(err.Error(), "managed LiteRT embedding") {
			t.Fatalf("%s: CreateRunner error = %v, want managed LiteRT embedding rejection", name, err)
		}
	}
	gpu := RunnerSpec{
		ID: "embedding", Runtime: RuntimeLiteRT, Role: RoleEmbedding, Backend: BackendNPU, Executable: python,
		ModelPath: "/models/embedding.tflite", ModelID: "embedding", Host: "127.0.0.1", Port: port, Launch: true, Command: valid,
	}
	if _, err := runtimeSupervisor.CreateRunner(gpu); err == nil {
		t.Fatal("npu LiteRT embedding runner accepted")
	}
}

func TestEmbeddingGemma2GGUFLaunchExecutesFrozenProjectorCommand(t *testing.T) {
	executable, argsFile := writeLlamaHelper(t)
	modelRoot := t.TempDir()
	model := filepath.Join(modelRoot, "embeddinggemma-2-Q8_0.gguf")
	projector := filepath.Join(modelRoot, "mmproj-embeddinggemma-2-Q8_0.gguf")
	for _, path := range []string{model, projector} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := launch.BuildPlan(launch.PlanInput{
		Selection: launch.Selection{Runtime: launch.RuntimeLlamaCPP, Backend: "cpu", Role: launch.RoleEmbedding, ModelID: "embeddinggemma2-gguf", Port: freeLocalPort(t)},
		Models:    []catalog.Entry{{ID: "embeddinggemma2-gguf", Runtime: launch.RuntimeLlamaCPP, Role: launch.RoleEmbedding, State: catalog.StatePresent, TargetPath: model, Companions: []catalog.Companion{{Filename: filepath.Base(projector), TargetPath: projector}}}},
		Variants:  []launch.RuntimeVariant{{Name: "llama-cpu", Backend: "cpu", Executable: executable, Ready: true}},
		PortBusy:  func(string, int) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(s.Close)
	id, err := s.CreateRunner(RunnerSpec{
		ID: plan.Spec.ID, Runtime: RuntimeLlamaCPP, Role: RoleEmbedding, Backend: BackendCPU,
		Executable: executable, ModelPath: model, ModelID: plan.Spec.ModelID,
		Host: plan.Spec.Host, Port: plan.Spec.Port, Launch: true, Command: plan.Spec.Command,
	})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	s.stdoutTee, s.stderrTee = &output, &output
	if err := s.StartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := s.RestartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	for _, args := range strings.Split(strings.TrimSpace(readHelperArgs(t, argsFile, &output, 2)), "\n") {
		if args != strings.Join(plan.Argv[1:], " ") {
			t.Fatalf("started argv = %q, plan = %v", args, plan.Argv)
		}
	}
	snapshot, ok := s.Runner(id)
	if !ok || !reflect.DeepEqual(snapshot.Command, plan.Argv) {
		t.Fatalf("runner command differs: %#v", snapshot)
	}
	if _, err := s.CloseRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
}

func TestGGUFWithProjectorRejectsGenericManagedLaunch(t *testing.T) {
	s := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(s.Close)
	for _, test := range []struct {
		name, modelID string
		launch        bool
		command       []string
		wantError     bool
	}{
		{name: "new model requires plan", modelID: "embeddinggemma2-gguf", launch: true, wantError: true},
		{name: "whitespace cannot bypass guard", modelID: " embeddinggemma2-gguf ", launch: true, wantError: true},
		{name: "Qwen VL embedder requires plan", modelID: "qwen3-vl-embedding-2b-gguf", launch: true, wantError: true},
		{name: "Qwen VL reranker requires plan", modelID: "qwen3-vl-reranker-2b-gguf", launch: true, wantError: true},
		{name: "existing generic embedding", modelID: "qwen3-embedding", launch: true},
		{name: "external runner", modelID: "embeddinggemma2-gguf"},
		{name: "explicit manual command", modelID: "embeddinggemma2-gguf", launch: true, command: []string{"llama-server", "--embedding"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := s.normalizeRunnerSpec(RunnerSpec{ID: "embedding", Runtime: RuntimeLlamaCPP, Role: RoleEmbedding, Backend: BackendCPU, Executable: "llama-server", ModelPath: "/models/model.gguf", ModelID: test.modelID, Host: "127.0.0.1", Port: 9483, Launch: test.launch, Upstream: "http://127.0.0.1:9483", Command: test.command}, "embedding")
			if test.wantError {
				if err == nil || !strings.Contains(err.Error(), "use the catalog launch plan") {
					t.Fatalf("unplanned launch error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
