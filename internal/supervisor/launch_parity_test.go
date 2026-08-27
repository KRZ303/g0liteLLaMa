package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/launch"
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
			Backend: "gpu", MaxNumTokens: 16384, Cache: "disk", CachePath: cachePath, CPUThreadCount: 6, GPUDecodeStepsPerSync: 7,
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
	if model["backend"] != "gpu" || model["max_num_tokens"] != float64(16384) || model["cache"] != "disk" || model["cache_dir"] != cachePath || model["thinking"] != false {
		t.Fatalf("config model = %#v", model)
	}
	cacheInfo, err := os.Stat(cachePath)
	if err != nil || !cacheInfo.IsDir() || cacheInfo.Mode().Perm() != 0o700 {
		t.Fatalf("cache directory = %#v, %v", cacheInfo, err)
	}
	if model["gpu_decode_steps_per_sync"] != float64(7) {
		t.Fatalf("GPU decode setting = %#v, want 7", model["gpu_decode_steps_per_sync"])
	}
	if err := runtimeSupervisor.RestartRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	restarted, ok := runtimeSupervisor.Runner(runnerID)
	if !ok || restarted.LiteRT == nil || restarted.LiteRT.CachePath != cachePath {
		t.Fatalf("restarted LiteRT settings = %#v", restarted.LiteRT)
	}
	restartedData, err := os.ReadFile(restarted.LiteRT.ConfigPath)
	if err != nil || !bytes.Contains(restartedData, []byte(`"cache_dir":"`+cachePath+`"`)) {
		t.Fatalf("restarted config = %s, %v", restartedData, err)
	}
	if _, err := runtimeSupervisor.CloseRunner(context.Background(), runnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(running.LiteRT.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("config survived close: %v", err)
	}
}

func TestLiteRTDefaultDiskCacheSurvivesRestartRestoreAndClose(t *testing.T) {
	executable, _ := writeLiteRTHelper(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	modelPath := filepath.Join(root, "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(root, ".g0litellama-cache")
	runtimeRoot := filepath.Join(root, "runners")
	newSupervisor := func() *Supervisor {
		return New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: runtimeRoot})
	}

	initialSupervisor := newSupervisor()
	initialClosed := false
	t.Cleanup(func() {
		if !initialClosed {
			initialSupervisor.Close()
		}
	})
	id, err := initialSupervisor.CreateRunner(RunnerSpec{
		ID: "default-cache", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4",
		Host: "127.0.0.1", Port: freeLocalPort(t), Launch: true,
		LiteRT: &LiteRTSettings{Backend: "gpu", Cache: "disk", UpstreamDefaults: []string{
			"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, _ := initialSupervisor.Runner(id)
	if created.LiteRT == nil || created.LiteRT.CachePath != cachePath {
		t.Fatalf("default cache settings = %#v", created.LiteRT)
	}
	if err := initialSupervisor.StartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	started, _ := initialSupervisor.Runner(id)
	cacheInfo, err := os.Stat(cachePath)
	if err != nil || cacheInfo.Mode().Perm() != 0o700 {
		t.Fatalf("default cache directory = %#v, %v", cacheInfo, err)
	}
	marker := filepath.Join(cachePath, "cache.bin")
	if err := os.WriteFile(marker, []byte("cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initialSupervisor.RestartRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	restarted, _ := initialSupervisor.Runner(id)
	if started.PID == 0 || restarted.PID == 0 || started.PID == restarted.PID {
		t.Fatalf("restart PIDs = %d/%d", started.PID, restarted.PID)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("cache marker after restart: %v", err)
	}
	registry := initialSupervisor.RunnerRegistry()
	configPath := restarted.LiteRT.ConfigPath
	if _, err := initialSupervisor.CloseRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("private config remains after close: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("default cache removed after close: %v", err)
	}
	initialSupervisor.Close()
	initialClosed = true

	restoredSupervisor := newSupervisor()
	t.Cleanup(restoredSupervisor.Close)
	if issues := restoredSupervisor.RestoreRegistry(registry); len(issues) != 0 {
		t.Fatalf("restore issues = %v", issues)
	}
	restored, _ := restoredSupervisor.Runner(id)
	if restored.LiteRT == nil || restored.LiteRT.CachePath != cachePath {
		t.Fatalf("restored cache settings = %#v", restored.LiteRT)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("default cache missing after registry restore: %v", err)
	}
}

func TestLiteRTLaunchRejectsDiskCacheSymlink(t *testing.T) {
	executable, argsFile := writeLiteRTHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	cacheRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cacheTarget := filepath.Join(cacheRoot, "target")
	if err := os.Mkdir(cacheTarget, 0o700); err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(cacheRoot, "cache-link")
	if err := os.Symlink(cacheTarget, cachePath); err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: t.TempDir()})
	t.Cleanup(runtimeSupervisor.Close)
	runnerID, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "cache-symlink", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1",
		Port: freeLocalPort(t), Launch: true,
		LiteRT: &LiteRTSettings{Backend: "gpu", Cache: "disk", CachePath: cachePath, UpstreamDefaults: []string{
			"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := runtimeSupervisor.StartRunner(context.Background(), runnerID); err == nil || !strings.Contains(err.Error(), "not a real directory") {
		t.Fatalf("start error = %v, want cache symlink rejection", err)
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Fatalf("helper ran after cache symlink rejection: %v", err)
	}
}

func TestEnsureLiteRTCacheDirSecuresExistingDirectory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(root, "cache")
	if err := os.Mkdir(cachePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cachePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureLiteRTCacheDir(cachePath); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cachePath)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("secured cache directory = %#v, %v", info, err)
	}
}

func TestLiteRTLaunchRejectsDefaultCacheThroughModelDirectorySymlink(t *testing.T) {
	executable, argsFile := writeLiteRTHelper(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realModelDir := filepath.Join(root, "models")
	if err := os.Mkdir(realModelDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realModelDir, "model.litertlm"), []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	modelLink := filepath.Join(root, "model-link")
	if err := os.Symlink(realModelDir, modelLink); err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: filepath.Join(root, "runners")})
	t.Cleanup(runtimeSupervisor.Close)
	id, err := runtimeSupervisor.CreateRunner(RunnerSpec{
		ID: "default-cache-symlink", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU,
		Executable: executable, ModelPath: filepath.Join(modelLink, "model.litertlm"), ModelID: "gemma4",
		Host: "127.0.0.1", Port: freeLocalPort(t), Launch: true,
		LiteRT: &LiteRTSettings{Backend: "gpu", Cache: "disk", UpstreamDefaults: []string{
			"maxNumTokens", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := runtimeSupervisor.StartRunner(context.Background(), id); err == nil || !strings.Contains(err.Error(), "not a real directory") {
		t.Fatalf("start error = %v, want model-directory symlink rejection", err)
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Fatalf("helper ran after default cache symlink rejection: %v", err)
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
	original := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: oldRoot})
	_, err := original.CreateRunner(RunnerSpec{
		ID: "restored-litert", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendGPU,
		Executable: executable, ModelPath: modelPath, ModelID: "gemma4", Host: "127.0.0.1",
		Port: port, Launch: true,
		Command: []string{executable, "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--config=" + oldConfig},
		LiteRT: &LiteRTSettings{Backend: "gpu", GPUDecodeStepsPerSync: 5, ConfigPath: oldConfig, UpstreamDefaults: []string{
			"maxNumTokens", "cache", "cpuThreadCount", "speculativeDecoding", "activationDataType",
			"visionBackend", "audioBackend", "thinking", "thinkingBudget",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	registry := original.RunnerRegistry()
	original.Close()

	newRoot := t.TempDir()
	restored := New(Config{DisableDefaultLiteRT: true, RunnerRuntimeDir: newRoot})
	t.Cleanup(restored.Close)
	if issues := restored.RestoreRegistry(registry); len(issues) != 0 {
		t.Fatalf("restore issues = %v", issues)
	}
	wantConfig := liteRTRunnerConfigPath(newRoot, "restored-litert")
	runner, ok := restored.Runner("restored-litert")
	if !ok || runner.LiteRT == nil || runner.LiteRT.ConfigPath != wantConfig || runner.LiteRT.GPUDecodeStepsPerSync != 5 {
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
	if !strings.Contains(string(data), `"gpu_decode_steps_per_sync":5`) {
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
