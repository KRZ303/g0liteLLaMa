package appboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/control"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/server"
	"g0litellama/internal/store"
	"g0litellama/internal/store/sqlite"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

func TestWaitForPathReportsStartupFailureDiagnostics(t *testing.T) {
	t.Parallel()

	logs := server.NewLogBroadcaster(4)
	logs.Publish("helper", "stdout", "helper stdout line")
	logs.Publish("helper", "stderr", "helper stderr line")
	startErr := make(chan error, 1)
	startErr <- errors.New("helper startup failed")
	deadline := time.Now().Add(time.Minute)

	err := waitForPathOrStartupError(filepath.Join(t.TempDir(), "missing-marker"), deadline, startErr, logs)
	if err == nil {
		t.Fatal("wait error = nil, want startup diagnostics")
	}
	message := err.Error()
	for _, want := range []string{
		"missing-marker",
		deadline.Format(time.RFC3339Nano),
		"helper stdout line",
		"helper stderr line",
		"helper startup failed",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("wait error = %q, want %q", message, want)
		}
	}
}

func TestLaunchModeDefaultsToHeadless(t *testing.T) {
	t.Parallel()

	if got, err := SelectMode(false, false); err != nil || got != ModeHeadless {
		t.Fatalf("default mode = %q, want headless", got)
	}
	if got, err := SelectMode(true, false); err != nil || got != ModeHeadless {
		t.Fatalf("headless mode = %q, want headless", got)
	}
}

func TestBootRejectsMissingManagedLiteRTSelection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Boot(ctx, Config{
		Addr:               "127.0.0.1:0",
		AllowEphemeralPort: true,
		AppRoot:            isolatedBootRoot(t),
		LaunchRuntime:      true,
	})
	if err == nil || !strings.Contains(err.Error(), runtimeinstaller.ErrNoSelectedLiteRT.Error()) {
		t.Fatalf("Boot error = %v, want missing managed selection", err)
	}
}

func TestBootAllowsMissingManagedLiteRTSelectionWhenLaunchDisabled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Boot(ctx, Config{
		Addr:               "127.0.0.1:0",
		AllowEphemeralPort: true,
		AppRoot:            isolatedBootRoot(t),
		LaunchRuntime:      false,
	})
	if err != nil && strings.Contains(err.Error(), runtimeinstaller.ErrNoSelectedLiteRT.Error()) {
		t.Fatalf("disabled runtime launch required managed selection: %v", err)
	}
}

func TestBootPreservesExplicitExternalLiteRTExecutable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Boot(ctx, Config{
		Addr:               "127.0.0.1:0",
		AllowEphemeralPort: true,
		AppRoot:            isolatedBootRoot(t),
		RuntimeExe:         filepath.Join(t.TempDir(), "external-litert-lm"),
	})
	if err != nil && strings.Contains(err.Error(), runtimeinstaller.ErrNoSelectedLiteRT.Error()) {
		t.Fatalf("explicit external runtime followed managed selection: %v", err)
	}
}

func TestApplicationArtifactsStayUnderReleaseRootFromUnrelatedCWD(t *testing.T) {
	t.Setenv(platform.ApplicationHomeEnv, "")
	t.Setenv("LLAMA_RUNTIME_ROOT", "")
	t.Setenv("RUNTIME_BACKEND_CONFIG", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, ".g0liteLLaMa")
	unrelated := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(unrelated); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	compatibility := testLiteRTCompatibility(t)

	artifacts, err := newApplicationArtifacts("", filepath.Join(root, "g0litellama"), runtimeinstaller.Config{
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
		Definitions: []runtimeinstaller.Definition{
			{
				Key:          "test-litert",
				Kind:         runtimeinstaller.KindLiteRT,
				Folder:       "test-litert",
				PlatformOS:   runtime.GOOS,
				PlatformArch: runtime.GOARCH,
			},
			{
				Key:          "test-llama",
				Kind:         runtimeinstaller.KindLlamaCPP,
				Folder:       "test-llama",
				PlatformOS:   runtime.GOOS,
				PlatformArch: runtime.GOARCH,
			},
		},
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		LiteRTCompatibility: compatibility,
		InspectCommand: func(_ context.Context, _ string, args []string, _ []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "litert-lm, version 0.19.2\n", nil
			}
			return "litert-lm-api=0.19.2\nlitert-lm-builder=0.19.2\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
		},
	})
	if err != nil {
		t.Fatalf("new application artifacts: %v", err)
	}
	if artifacts.root != root {
		t.Fatalf("application root = %q, want %q", artifacts.root, root)
	}
	if artifacts.defaultModelFile != filepath.Join(root, "models", "litert", "main", "gemma-4-E2B-it.litertlm") {
		t.Fatalf("default model file = %q", artifacts.defaultModelFile)
	}

	var modelTarget string
	for _, entry := range artifacts.modelCatalog.Entries() {
		if entry.ID == "gemma4-litert" {
			modelTarget = entry.TargetPath
			break
		}
	}
	if modelTarget != artifacts.defaultModelFile {
		t.Fatalf("catalog target = %q, want %q", modelTarget, artifacts.defaultModelFile)
	}
	candidates, err := artifacts.runtimeInstaller.List(context.Background())
	if err != nil {
		t.Fatalf("list runtime candidates: %v", err)
	}
	wantTargets := map[string]string{
		"test-litert": filepath.Join(root, "litert-runtimes", "test-litert"),
		"test-llama":  filepath.Join(root, "llama-runtimes", "test-llama"),
	}
	if len(candidates) != len(wantTargets) {
		t.Fatalf("runtime candidate count = %d, want %d", len(candidates), len(wantTargets))
	}
	for _, candidate := range candidates {
		want, ok := wantTargets[candidate.Key]
		if !ok || candidate.TargetFolder != want {
			t.Fatalf("runtime candidate = %#v, want target %q", candidate, want)
		}
		if candidate.Kind == runtimeinstaller.KindLiteRT {
			target := writeLiteRTGenerationFixture(t, root, candidate.Key, "generation-test")
			writeUnmodifiedLiteRTRuntime(t, target, compatibility)
			writeLiteRTSelectionFixture(t, root, candidate.Key, "generation-test")
			continue
		}
		if err := os.MkdirAll(candidate.TargetFolder, 0o755); err != nil {
			t.Fatal(err)
		}
		llamaServer := "llama-server"
		if runtime.GOOS == "windows" {
			llamaServer += ".exe"
		}
		if err := os.WriteFile(filepath.Join(candidate.TargetFolder, llamaServer), []byte("fixture"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(candidate.TargetFolder), ".selected"), []byte(filepath.Base(candidate.TargetFolder)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	candidates, err = artifacts.runtimeInstaller.List(context.Background())
	if err != nil {
		t.Fatalf("list selected runtime candidates: %v", err)
	}
	for _, candidate := range candidates {
		if !candidate.Installed || !candidate.Selected {
			t.Fatalf("runtime candidate did not use rooted target and marker: %#v", candidate)
		}
	}

	if err := artifacts.backendProber.Mark(context.Background(), backendprobe.Result{
		Runtime: "litert",
		Backend: "cpu",
		Working: false,
	}); err != nil {
		t.Fatalf("write backend evidence: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "runtime-config", "backends.json")); err != nil {
		t.Fatalf("backend evidence not written under application root: %v", err)
	}
}

func TestApplicationArtifactsUseConfiguredModelFolder(t *testing.T) {
	homeDir := t.TempDir()
	appRoot := t.TempDir()
	modelRoot := filepath.Join(t.TempDir(), "model-library")
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv(platform.ApplicationHomeEnv, appRoot)
	t.Setenv("LLAMA_RUNTIME_ROOT", "")
	t.Setenv("RUNTIME_BACKEND_CONFIG", "")
	if _, err := platform.SaveModelPath(modelRoot); err != nil {
		t.Fatalf("save model folder: %v", err)
	}

	artifacts, err := newApplicationArtifacts("", filepath.Join(appRoot, "g0litellama"))
	if err != nil {
		t.Fatalf("new application artifacts: %v", err)
	}
	want := filepath.Join(modelRoot, "litert", "main", "gemma-4-E2B-it.litertlm")
	if artifacts.defaultModelFile != want {
		t.Fatalf("default model file = %q, want %q", artifacts.defaultModelFile, want)
	}
	for _, entry := range artifacts.modelCatalog.Entries() {
		if entry.ID == "gemma4-litert" && entry.TargetPath != want {
			t.Fatalf("catalog target = %q, want %q", entry.TargetPath, want)
		}
	}
}

func TestLlamaOverrideDoesNotRedirectManagedRuntimeOperations(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(platform.ApplicationHomeEnv, "")
	t.Setenv("LLAMA_RUNTIME_ROOT", "")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewHostConfigurationService("", executable)
	if err != nil {
		t.Fatal(err)
	}
	runtimeRoot := filepath.Join(home, "runtime folder")
	if _, err := service.Update(platform.HostConfigurationUpdate{RuntimeFolder: &runtimeRoot}); err != nil {
		t.Fatal(err)
	}
	llamaRoot := filepath.Join(home, "llama override")
	t.Setenv("LLAMA_RUNTIME_ROOT", llamaRoot)
	service, err = NewHostConfigurationService("", executable)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := service.Read()
	if err != nil {
		t.Fatal(err)
	}
	liteRTRoot := filepath.Join(runtimeRoot, "litert-runtimes")
	if paths.LiteRTRuntimes.Path != liteRTRoot || paths.LlamaRuntimes.Path != llamaRoot || !paths.LlamaRuntimes.OverrideActive {
		t.Fatalf("derived runtime directories = %#v and %#v", paths.LiteRTRuntimes, paths.LlamaRuntimes)
	}
	candidates, _, _, err := SetupRuntimeCandidates(t.Context(), "", executable)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range candidates {
		root := filepath.Join(runtimeRoot, "llama-runtimes")
		if candidate.Kind == runtimeinstaller.KindLiteRT {
			root = liteRTRoot
		}
		if filepath.Dir(candidate.TargetFolder) != root {
			t.Errorf("candidate %s target = %q, want child of %q", candidate.Key, candidate.TargetFolder, root)
		}
	}
	artifacts, err := newApplicationArtifacts("", executable)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range candidates {
		if candidate.Kind != runtimeinstaller.KindLlamaCPP {
			continue
		}
		external := filepath.Join(llamaRoot, filepath.Base(candidate.TargetFolder))
		if err := os.MkdirAll(external, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := artifacts.runtimeInstaller.Delete(t.Context(), candidate.Key); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(external); err != nil {
			t.Fatalf("external runtime changed during managed delete: %v", err)
		}
		break
	}
}

func TestSelectedLiteRTExecutableUsesRootedSelectionMarker(t *testing.T) {
	root := t.TempDir()
	compatibility := testLiteRTCompatibility(t)
	executableName := "litert-lm"
	if runtime.GOOS == "windows" {
		executableName += ".exe"
	}
	target := writeLiteRTGenerationFixture(t, root, "test-litert", "generation-test")
	executable := filepath.Join(target, "bin", executableName)
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeUnmodifiedLiteRTRuntime(t, target, compatibility)
	writeLiteRTSelectionFixture(t, root, "test-litert", "generation-test")
	installer := runtimeinstaller.New(runtimeinstaller.Config{
		Root:   root,
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
		Definitions: []runtimeinstaller.Definition{{
			Key:          "test-litert",
			Kind:         runtimeinstaller.KindLiteRT,
			Folder:       "test-litert",
			PlatformOS:   runtime.GOOS,
			PlatformArch: runtime.GOARCH,
		}},
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand:      validLiteRTInspectCommand,
		LiteRTCompatibility: compatibility,
	})

	got := selectedLiteRTExecutable(t.Context(), installer)
	if got != executable {
		t.Fatalf("selected LiteRT executable = %q, want %q", got, executable)
	}
}

func TestSelectedLiteRTExecutableBoundsHangingInspection(t *testing.T) {
	root := t.TempDir()
	writeLiteRTGenerationFixture(t, root, "test-litert", "generation-test")
	writeLiteRTSelectionFixture(t, root, "test-litert", "generation-test")
	installer := runtimeinstaller.New(runtimeinstaller.Config{
		Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Definitions: []runtimeinstaller.Definition{{
			Key: "test-litert", Kind: runtimeinstaller.KindLiteRT, Folder: "test-litert",
			PlatformOS: runtime.GOOS, PlatformArch: runtime.GOARCH,
		}},
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand: func(ctx context.Context, _ string, _ []string, _ []string) (string, error) {
			if _, ok := ctx.Deadline(); !ok {
				return "", errors.New("inspection context has no deadline")
			}
			<-ctx.Done()
			return "", ctx.Err()
		},
	})

	const bound = 25 * time.Millisecond
	started := time.Now()
	if got := selectedLiteRTExecutableWithin(t.Context(), installer, bound); got != "" {
		t.Fatalf("selected LiteRT executable = %q, want none after timed-out inspection", got)
	}
	elapsed := time.Since(started)
	if elapsed > 5*bound {
		t.Fatalf("hanging inspection elapsed = %s, want at most %s", elapsed, 5*bound)
	}
	t.Logf("hanging inspection returned no executable in %s with %s bound", elapsed, bound)
}

func TestLiteRTDefaultsResolverTracksSelectionUnlessExecutableIsExplicit(t *testing.T) {
	root := t.TempDir()
	compatibility := testLiteRTCompatibility(t)
	name := "litert-lm"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	definitions := []runtimeinstaller.Definition{
		{Key: "first", Kind: runtimeinstaller.KindLiteRT, Folder: "first", PlatformOS: runtime.GOOS, PlatformArch: runtime.GOARCH},
		{Key: "second", Kind: runtimeinstaller.KindLiteRT, Folder: "second", PlatformOS: runtime.GOOS, PlatformArch: runtime.GOARCH},
	}
	for _, definition := range definitions {
		target := writeLiteRTGenerationFixture(t, root, definition.Folder, "generation-test")
		executable := filepath.Join(target, "bin", name)
		if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeUnmodifiedLiteRTRuntime(t, filepath.Dir(filepath.Dir(executable)), compatibility)
	}
	writeLiteRTSelectionFixture(t, root, "first", "generation-test")
	installer := runtimeinstaller.New(runtimeinstaller.Config{
		Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Definitions: definitions,
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand:      validLiteRTInspectCommand,
		LiteRTCompatibility: compatibility,
	})
	modelPath := filepath.Join(root, "models", "litert", "main", "model.litertlm")
	staleStartup := filepath.Join(root, "stale-startup", name)
	resolve := liteRTDefaultsResolver(t.Context(), installer, true, staleStartup, modelPath)
	first, gotModel := resolve()
	if first != filepath.Join(root, "litert-runtimes", ".generations", "first", "generation-test", "bin", name) || gotModel != modelPath {
		t.Fatalf("first defaults = %q/%q", first, gotModel)
	}
	writeLiteRTSelectionFixture(t, root, "second", "generation-test")
	second, _ := resolve()
	if second != filepath.Join(root, "litert-runtimes", ".generations", "second", "generation-test", "bin", name) {
		t.Fatalf("second executable = %q, want refreshed selection", second)
	}
	writeLiteRTSelectionFixture(t, root, "missing", "generation-test")
	if invalid, _ := resolve(); invalid != "" {
		t.Fatalf("invalid managed selection resolved %q, want no stale startup fallback", invalid)
	}

	explicit := filepath.Join(root, "custom", name)
	resolveExplicit := liteRTDefaultsResolver(t.Context(), installer, false, explicit, modelPath)
	if got, _ := resolveExplicit(); got != explicit {
		t.Fatalf("explicit executable = %q, want %q", got, explicit)
	}
}

func TestRootedDefaultsReachCreatedLiteRTRunnerFromUnrelatedCWD(t *testing.T) {
	t.Setenv("LLAMA_RUNTIME_ROOT", "")
	t.Setenv("RUNTIME_BACKEND_CONFIG", "")
	root := t.TempDir()
	t.Setenv(platform.ApplicationHomeEnv, root)
	executableName := "litert-lm"
	if runtime.GOOS == "windows" {
		executableName += ".exe"
	}
	runtimeTarget := writeLiteRTGenerationFixture(t, root, "test-litert", "generation-test")
	compatibility := testLiteRTCompatibility(t)
	runtimeExecutable := filepath.Join(runtimeTarget, "bin", executableName)
	if err := os.MkdirAll(filepath.Dir(runtimeExecutable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimeExecutable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeUnmodifiedLiteRTRuntime(t, runtimeTarget, compatibility)
	writeLiteRTSelectionFixture(t, root, "test-litert", "generation-test")
	unrelated := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(unrelated); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })

	artifacts, err := newApplicationArtifacts("", filepath.Join(root, "g0litellama"), runtimeinstaller.Config{
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
		Definitions: []runtimeinstaller.Definition{{
			Key:          "test-litert",
			Kind:         runtimeinstaller.KindLiteRT,
			Folder:       "test-litert",
			PlatformOS:   runtime.GOOS,
			PlatformArch: runtime.GOARCH,
		}},
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand:      validLiteRTInspectCommand,
		LiteRTCompatibility: compatibility,
	})
	if err != nil {
		t.Fatalf("new application artifacts: %v", err)
	}
	selectedExecutable := selectedLiteRTExecutable(t.Context(), artifacts.runtimeInstaller)
	if selectedExecutable != runtimeExecutable {
		t.Fatalf("selected executable = %q, want %q", selectedExecutable, runtimeExecutable)
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Executable: selectedExecutable,
			ModelFile:  artifacts.defaultModelFile,
		},
		DisableDefaultLiteRT: true,
	})
	controller := supervisoradapter.NewRunnerController(runtimeSupervisor)
	runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID:      "release-created-litert",
		Runtime: "litert",
		Role:    "main",
		Port:    9496,
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	if runner.Executable != runtimeExecutable || runner.ModelPath != artifacts.defaultModelFile {
		t.Fatalf("runner executable/model = %q/%q, want rooted defaults %q/%q", runner.Executable, runner.ModelPath, runtimeExecutable, artifacts.defaultModelFile)
	}
}

func validLiteRTInspectCommand(_ context.Context, _ string, args []string, _ []string) (string, error) {
	if len(args) == 1 && args[0] == "--version" {
		return "litert-lm, version 0.19.2\n", nil
	}
	return "litert-lm-api=0.19.2\nlitert-lm-builder=0.19.2\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
}

func writeLiteRTGenerationFixture(t *testing.T, root, candidate, generation string) string {
	t.Helper()
	target := filepath.Join(root, "litert-runtimes", ".generations", candidate, generation)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	receipt, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"candidate":     candidate,
		"version":       "0.19.2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, ".complete.json"), append(receipt, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return target
}

func writeLiteRTSelectionFixture(t *testing.T, root, candidate, generation string) {
	t.Helper()
	selection, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"candidate":     candidate,
		"generation":    filepath.ToSlash(filepath.Join(".generations", candidate, generation)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), append(selection, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func testLiteRTCompatibility(t *testing.T) []byte {
	t.Helper()
	source := []byte("official upstream engine creation\n")
	digest := sha256.Sum256(source)
	paths := []string{"litert_lm/engine.py", "litert_lm_cli/config_schema.json", "litert_lm_cli/config.py", "litert_lm_cli/commands/serve/util.py", "litert_lm/embedding_engine.py", "litert_lm_cli/commands/serve/openai_embeddings.py"}
	modules := make([]map[string]any, len(paths))
	for index, path := range paths {
		modules[index] = map[string]any{"sourcePath": "python/" + path, "installedModulePath": path, "sha256": hex.EncodeToString(digest[:])}
	}
	data, err := json.Marshal(map[string]any{"schemaVersion": 3, "packageVersion": "0.19.2", "upstreamCommit": "7a03724cece417f1724c923b3d527b4319730841", "modules": modules})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeUnmodifiedLiteRTRuntime(t *testing.T, target string, contractData []byte) {
	t.Helper()
	var contract struct {
		PackageVersion string `json:"packageVersion"`
		UpstreamCommit string `json:"upstreamCommit"`
		Modules        []struct {
			InstalledModulePath string `json:"installedModulePath"`
			SHA256              string `json:"sha256"`
		} `json:"modules"`
	}
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatal(err)
	}
	type receiptModule struct {
		ModulePath string `json:"modulePath"`
		SHA256     string `json:"sha256"`
	}
	modules := make([]receiptModule, len(contract.Modules))
	for index, module := range contract.Modules {
		path := filepath.ToSlash(filepath.Join("tool", "litert-lm", "lib", "python3.13", "site-packages", module.InstalledModulePath))
		abs := filepath.Join(target, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("official upstream engine creation\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		modules[index] = receiptModule{path, module.SHA256}
	}
	sum := sha256.Sum256(contractData)
	receipt := struct {
		SchemaVersion  int             `json:"schemaVersion"`
		PackageVersion string          `json:"packageVersion"`
		UpstreamCommit string          `json:"upstreamCommit"`
		ContractSHA256 string          `json:"contractSha256"`
		Modules        []receiptModule `json:"modules"`
	}{3, contract.PackageVersion, contract.UpstreamCommit, hex.EncodeToString(sum[:]), modules}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, ".g0litellama-litert-compat.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestApplicationArtifactsComponentEnvironmentOverridesExplicitRoot(t *testing.T) {
	root := t.TempDir()
	llamaRoot := filepath.Join(t.TempDir(), "llama")
	backendPath := filepath.Join(t.TempDir(), "backends.json")
	t.Setenv("LLAMA_RUNTIME_ROOT", llamaRoot)
	t.Setenv("RUNTIME_BACKEND_CONFIG", backendPath)

	artifacts, err := newApplicationArtifacts(root, filepath.Join(t.TempDir(), "g0litellama"))
	if err != nil {
		t.Fatalf("new application artifacts: %v", err)
	}
	if artifacts.llamaRuntimeRoot != llamaRoot {
		t.Fatalf("llama runtime root = %q, want component override", artifacts.llamaRuntimeRoot)
	}
	if artifacts.backendConfigPath != backendPath {
		t.Fatalf("backend config path = %q, want component override", artifacts.backendConfigPath)
	}
}

func TestApplicationArtifactsResolveRelativeComponentEnvironmentUnderReleaseRoot(t *testing.T) {
	root := t.TempDir()
	unrelated := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(unrelated); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	t.Setenv("LLAMA_RUNTIME_ROOT", "custom-llama")
	t.Setenv("RUNTIME_BACKEND_CONFIG", filepath.Join("custom-config", "backends.json"))
	t.Setenv(platform.ApplicationHomeEnv, root)

	artifacts, err := newApplicationArtifacts("", filepath.Join(root, "g0litellama"))
	if err != nil {
		t.Fatalf("new application artifacts: %v", err)
	}
	if artifacts.llamaRuntimeRoot != filepath.Join(root, "custom-llama") {
		t.Fatalf("llama runtime root = %q, want release-root relative path", artifacts.llamaRuntimeRoot)
	}
	if artifacts.backendConfigPath != filepath.Join(root, "custom-config", "backends.json") {
		t.Fatalf("backend config path = %q, want release-root relative path", artifacts.backendConfigPath)
	}
}

func TestTerminalLogTeesRemainEnabledInHeadlessMode(t *testing.T) {
	t.Parallel()

	stdout, stderr := terminalLogTees(ModeHeadless, false)
	if stdout != os.Stdout || stderr != os.Stderr {
		t.Fatalf("headless log tees = %v/%v, want stdout/stderr", stdout, stderr)
	}
}

// A supervised core writes its readiness record to stdout, so managed-runtime
// output has to go to stderr or the parent parses runtime noise as readiness.
func TestTerminalLogTeesReserveStdoutForReadiness(t *testing.T) {
	t.Parallel()

	stdout, stderr := terminalLogTees(ModeHeadless, true)
	if stdout != os.Stderr || stderr != os.Stderr {
		t.Fatalf("sidecar log tees = %v/%v, want os.Stderr/os.Stderr", stdout, stderr)
	}
}

func TestDefaultRunnerAlwaysStartsInHeadlessMode(t *testing.T) {
	t.Parallel()

	if !shouldStartDefaultRunner(ModeHeadless) {
		t.Fatalf("headless mode should start a default runner for automation")
	}
}

func TestImplicitDefaultRunnerRequiresOmittedExternalAddress(t *testing.T) {
	for _, test := range []struct {
		name    string
		options applicationOptions
		want    bool
	}{
		{name: "default address", options: applicationOptions{runtimeHost: litert.DefaultRuntimeHost, runtimePort: litert.DefaultRuntimePort}, want: true},
		{name: "explicit default upstream", options: applicationOptions{upstream: platform.DefaultUpstreamURL}},
		{name: "explicit upstream", options: applicationOptions{upstream: "http://localhost:12345"}},
		{name: "custom host", options: applicationOptions{runtimeHost: "localhost"}},
		{name: "custom port", options: applicationOptions{runtimePort: 12345}},
		{name: "managed launch", options: applicationOptions{launchRuntime: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := implicitDefaultRunner(test.options); got != test.want {
				t.Fatalf("implicit = %v, want %v", got, test.want)
			}
		})
	}
}

func TestHeadlessRegistryRestoreKeepsDefaultRunnerAndDoesNotStartManagedRunner(t *testing.T) {
	t.Parallel()

	modelPath := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch:   false,
			Host:     "127.0.0.1",
			Port:     9731,
			Upstream: "http://127.0.0.1:9731",
		},
	})
	issues := restoreRunnerRegistry(runtimeSupervisor, store.RunnerRegistry{
		Version: store.RunnerRegistryVersion,
		Runners: []store.RunnerDefinition{{
			ID: "restored-managed", Runtime: "llamacpp", Role: "embedding", Backend: "cpu",
			Executable: executable, ModelPath: modelPath, Host: "127.0.0.1", Port: 9732, Launch: true,
		}},
	}, shouldStartDefaultRunner(ModeHeadless))
	if len(issues) != 0 {
		t.Fatalf("restore issues: %#v", issues)
	}
	defaultRunner, ok := runtimeSupervisor.Runner(supervisor.DefaultMainRunnerID)
	if !ok || defaultRunner.State != supervisor.StateExternal {
		t.Fatalf("legacy default runner = %#v, present=%t", defaultRunner, ok)
	}
	managedRunner, ok := runtimeSupervisor.Runner("restored-managed")
	if !ok || managedRunner.State != supervisor.StateCreated {
		t.Fatalf("restored managed runner = %#v, present=%t", managedRunner, ok)
	}
}

func TestFactoryResetClearsRegisteredRunnersAndFirstHealth(t *testing.T) {
	t.Parallel()

	bus, closer, err := newSharedCommandBus(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closer.Close(); err != nil {
			t.Error(err)
		}
	})
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkedAt := time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC)
	registry := store.RunnerRegistry{
		Version: store.RunnerRegistryVersion,
		Runners: []store.RunnerDefinition{{
			ID: "previously-healthy", Runtime: "llamacpp", Role: "main", Backend: "cpu",
			Executable: executable, ModelPath: model, Host: "127.0.0.1", Port: 9732, Launch: true,
			FirstHealthyAt: checkedAt,
		}},
	}
	persist := persistRunnerRegistry(bus)
	if err := persist(t.Context(), registry); err != nil {
		t.Fatal(err)
	}
	instance := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{Upstream: "http://127.0.0.1:9731"},
	})
	t.Cleanup(instance.Close)
	if issues := restoreRunnerRegistry(instance, bus.State().RunnerRegistry, true); len(issues) != 0 {
		t.Fatalf("restore issues: %+v", issues)
	}
	controller := supervisoradapter.NewRunnerController(instance).WithRegistryPersistence(persist)
	if restored, ok := instance.Runner("previously-healthy"); !ok || !restored.FirstHealthyAt.Equal(checkedAt) {
		t.Fatalf("missing restored first health: %+v", restored)
	}
	maintenance := control.NewMaintenanceService(control.MaintenanceOptions{
		CommandBus: bus, RunnerController: controller,
		ResetRunnerRegistry: controller.ResetRunnerRegistry,
	})
	if err := maintenance.Reset(t.Context()); err != nil {
		t.Fatalf("factory reset: %v", err)
	}
	snapshot := controller.Snapshot()
	if len(snapshot.Runners) != 1 || snapshot.Runners[0].ID != supervisor.DefaultMainRunnerID ||
		snapshot.Routes["main"] != supervisor.DefaultMainRunnerID {
		t.Fatalf("live runners after reset: %+v", snapshot.Runners)
	}
	if state := bus.State(); len(state.RunnerRegistry.Runners) != 0 || state.Revision != 0 {
		t.Fatalf("durable runner registry after reset: %+v at revision %d", state.RunnerRegistry, state.Revision)
	}
}

func TestValidateListenAddrAllowsLoopbackByDefault(t *testing.T) {
	t.Parallel()

	for _, addr := range []string{
		"127.0.0.1:9379",
		"localhost:9379",
		"[::1]:9379",
	} {
		addr := addr
		t.Run(addr, func(t *testing.T) {
			t.Parallel()

			if err := ValidateListenAddr(addr, false, false); err != nil {
				t.Fatalf("ValidateListenAddr(%q, false, false) error = %v", addr, err)
			}
		})
	}
}

func TestValidateListenAddrRejectsUnsafeBindsByDefault(t *testing.T) {
	t.Parallel()

	for _, addr := range []string{
		":9379",
		"0.0.0.0:9379",
		"[::]:9379",
		"192.168.1.10:9379",
		"example.test:9379",
	} {
		addr := addr
		t.Run(addr, func(t *testing.T) {
			t.Parallel()

			if err := ValidateListenAddr(addr, false, false); err == nil {
				t.Fatalf("ValidateListenAddr(%q, false, false) error = nil, want rejection", addr)
			}
		})
	}
}

func TestValidateListenAddrAllowsUnsafeBindsWithExplicitOverride(t *testing.T) {
	t.Parallel()

	for _, addr := range []string{
		":9379",
		"0.0.0.0:9379",
		"[::]:9379",
		"192.168.1.10:9379",
	} {
		addr := addr
		t.Run(addr, func(t *testing.T) {
			t.Parallel()

			if err := ValidateListenAddr(addr, true, false); err != nil {
				t.Fatalf("ValidateListenAddr(%q, true, false) error = %v", addr, err)
			}
		})
	}
}

func TestValidateListenAddrRejectsBadAddressStrings(t *testing.T) {
	t.Parallel()

	for _, addr := range []string{
		"",
		"127.0.0.1",
		"127.0.0.1:",
		" localhost:9379",
		"::1:9379",
	} {
		addr := addr
		t.Run(addr, func(t *testing.T) {
			t.Parallel()

			if err := ValidateListenAddr(addr, true, false); err == nil {
				t.Fatalf("ValidateListenAddr(%q, true, false) error = nil, want parse rejection", addr)
			}
		})
	}
}

func TestSharedCommandBusCloserSnapshotsFinalState(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "g0litellama.db")
	t.Setenv("G0LITELLAMA_DB_PATH", dbPath)

	bus, closer, err := newSharedCommandBus(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceAPI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := sqlite.New(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()

	state, rev, err := reopened.LoadLatest()
	if err != nil {
		t.Fatalf("LoadLatest: %v", err)
	}
	if rev != 1 || state.UI.ActiveTab != "chat" {
		t.Fatalf("snapshot rev/tab = %d/%q, want 1/chat", rev, state.UI.ActiveTab)
	}
}

func TestSharedCommandBusCloserReturnsSQLiteFinalFlushError(t *testing.T) {
	db, err := sqlite.OpenDB(filepath.Join(t.TempDir(), "close-error.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	persistence := sqlite.NewWithDB(db)
	bus := store.NewCommandBus(store.AppState{},
		store.WithEventLog(persistence),
		store.WithSnapshotStore(persistence),
	)
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceAPI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE actions`); err != nil {
		t.Fatalf("drop actions: %v", err)
	}

	closer := sharedCommandBusCloser{bus: bus, store: persistence}
	if err := closer.Close(); err == nil {
		t.Fatal("shared closer error = nil, want SQLite final flush failure")
	}
}

func TestSupervisorRuntimeControllerMapsLegacyExternalConfig(t *testing.T) {
	t.Parallel()

	launch := false
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch: true,
			Host:   "127.0.0.1",
			Port:   9381,
		},
	})
	controller := supervisoradapter.NewRuntimeController(runtimeSupervisor)

	if err := controller.Start(context.Background(), control.RuntimeModeRelease, control.RuntimeControlConfig{
		LaunchRuntime: &launch,
		Upstream:      "http://127.0.0.1:9999",
		RuntimeHost:   "127.0.0.1",
		RuntimePort:   intPtr(9481),
	}); err != nil {
		t.Fatalf("start runtime: %v", err)
	}

	status := controller.Status()
	if status.State != "external" {
		t.Fatalf("state = %q, want external", status.State)
	}
	if status.Upstream != "http://127.0.0.1:9999" {
		t.Fatalf("upstream = %q, want explicit upstream", status.Upstream)
	}
}

func TestCloseManagedRunnersClosesLaunchRunnersInEveryMode(t *testing.T) {
	t.Parallel()
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT:        supervisor.LiteRTConfig{Launch: false},
		DisableDefaultLiteRT: true,
	})
	launchID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:      "launch-runner",
		Runtime: "litert",
		Role:    "main",
		Host:    "127.0.0.1",
		Port:    9482,
		Launch:  true,
		Command: []string{"litert-lm", "serve", "--host", "127.0.0.1", "--port", "9482"},
	})
	if err != nil {
		t.Fatalf("create launch runner: %v", err)
	}
	externalID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:       "external-runner",
		Runtime:  "litert",
		Role:     "embedding",
		Host:     "127.0.0.1",
		Port:     9483,
		Launch:   false,
		Upstream: "http://127.0.0.1:9483",
	})
	if err != nil {
		t.Fatalf("create external runner: %v", err)
	}

	if err := closeManagedRunners(context.Background(), runtimeSupervisor); err != nil {
		t.Fatalf("close managed runners: %v", err)
	}

	if _, ok := runtimeSupervisor.Runner(launchID); ok {
		t.Fatalf("launch-managed runner still present after cleanup")
	}
	if _, ok := runtimeSupervisor.Runner(externalID); !ok {
		t.Fatalf("external runner was closed by cleanup")
	}
}

func TestApplicationLifecycleReturnsCleanupErrorAfterJoiningAndClosingRunners(t *testing.T) {
	runCtx, cancel := context.WithCancel(context.Background())
	serverDone := make(chan error)
	go func() {
		<-runCtx.Done()
		close(serverDone)
	}()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	managedID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:      "api-created-managed",
		Runtime: supervisor.RuntimeLiteRT,
		Role:    supervisor.RoleMain,
		Host:    "127.0.0.1",
		Port:    9484,
		Launch:  true,
		Command: []string{"runner"},
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	wantErr := errors.New("close persistence")
	closer := closeFunc(func() error {
		select {
		case <-serverDone:
		default:
			t.Fatal("persistence closed before HTTP server goroutine joined")
		}
		if _, ok := runtimeSupervisor.Runner(managedID); ok {
			t.Fatal("persistence closed before managed runners")
		}
		return wantErr
	})
	lifecycle := applicationLifecycle{
		cancel:            cancel,
		apiServer:         server.New(server.Options{}),
		runtimeSupervisor: runtimeSupervisor,
		commandBusCloser:  closer,
		serverDone:        serverDone,
		shutdownTimeout:   time.Second,
	}
	err = lifecycle.Close()
	if !errors.Is(err, wantErr) {
		t.Fatalf("lifecycle Close error = %v, want %v", err, wantErr)
	}
}

func TestStartupCleanupCancelsAndPreservesCloserFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	closed := 0
	wantErr := errors.New("close persistence")
	err := closeStartupResources(cancel, supervisor.New(supervisor.Config{DisableDefaultLiteRT: true}), closeFunc(func() error {
		closed++
		return wantErr
	}))
	if !errors.Is(err, wantErr) {
		t.Fatalf("startup cleanup error = %v, want %v", err, wantErr)
	}
	if closed != 1 {
		t.Fatalf("closer calls = %d, want 1", closed)
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("startup cleanup did not cancel context")
	}
}

type closeFunc func() error

func (f closeFunc) Close() error { return f() }

func TestSupervisorRunnerControllerCreatesAndControlsRunner(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch:   false,
			ModelID:  "gemma4-e2b",
			Upstream: "http://127.0.0.1:9381",
		},
	})
	controller := supervisoradapter.NewRunnerController(runtimeSupervisor)

	runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID:       "embedding-llamacpp",
		Runtime:  "llamacpp",
		Role:     "embedding",
		Backend:  "cpu",
		ModelID:  "qwen3-embedding",
		Host:     "127.0.0.1",
		Port:     9492,
		Launch:   false,
		Upstream: "http://127.0.0.1:9492",
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	if runner.ID != "embedding-llamacpp" || runner.State != "external" {
		t.Fatalf("runner = %#v, want external embedding runner", runner)
	}

	if _, err := controller.StartRunner(context.Background(), runner.ID); err != nil {
		t.Fatalf("start runner: %v", err)
	}
	if got, ok := runtimeSupervisor.UpstreamForPath("/v1/embeddings"); !ok || got != "http://127.0.0.1:9492" {
		t.Fatalf("embedding upstream = %q/%v", got, ok)
	}
	if _, err := controller.RestartRunner(context.Background(), runner.ID); err != nil {
		t.Fatalf("restart runner: %v", err)
	}
	if _, err := controller.StopRunner(context.Background(), runner.ID); err != nil {
		t.Fatalf("stop runner: %v", err)
	}

	snapshot := controller.Snapshot()
	if snapshot.Routes["embedding"] != runner.ID {
		t.Fatalf("embedding route = %q", snapshot.Routes["embedding"])
	}

	closed, err := controller.CloseRunner(context.Background(), runner.ID)
	if err != nil {
		t.Fatalf("close runner: %v", err)
	}
	if closed.ID != runner.ID {
		t.Fatalf("closed runner id = %q, want %q", closed.ID, runner.ID)
	}
	snapshot = controller.Snapshot()
	if got, ok := snapshot.Routes["embedding"]; ok {
		t.Fatalf("embedding route = %q/%v, want removed after close", got, ok)
	}
	for _, snapshotRunner := range snapshot.Runners {
		if snapshotRunner.ID == runner.ID {
			t.Fatalf("runner %q should be removed after close", runner.ID)
		}
	}
}

func TestSupervisorRunnerControllerMapsCommandOverrides(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
	})
	controller := supervisoradapter.NewRunnerController(runtimeSupervisor)

	runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID:       "main-llamacpp-command",
		Runtime:  "llamacpp",
		Role:     "main",
		Backend:  "cpu",
		ModelID:  "gemma4-gguf",
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
		Command:  []string{"custom-runner", "--host", "127.0.0.1", "--port", "9491"},
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	if got := strings.Join(runner.Command, "\x00"); got != "custom-runner\x00--host\x00127.0.0.1\x00--port\x009491" {
		t.Fatalf("created command = %#v", runner.Command)
	}

	commandLine := "edited-runner --host 127.0.0.1 --port 9491 --alias edited"
	updated, err := controller.UpdateRunner(
		context.Background(),
		runner.ID,
		control.RunnerPatch{
			CommandLine: &commandLine,
		},
	)
	if err != nil {
		t.Fatalf("update runner command: %v", err)
	}
	if got := strings.Join(updated.Command, " "); got != "edited-runner --host 127.0.0.1 --port 9491 --alias edited" {
		t.Fatalf("updated command = %q", got)
	}
}

func TestSupervisorRunnerControllerClonesHTTPVisibleRunnerSnapshots(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	runnerID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:       "main-alias",
		Runtime:  supervisor.RuntimeLiteRT,
		Role:     supervisor.RoleMain,
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
		Command:  []string{"runner", "--port", "9491"},
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	controller := supervisoradapter.NewRunnerController(runtimeSupervisor)

	snapshot := controller.Snapshot()
	snapshot.Runners[0].Command[0] = "mutated"

	handler := server.New(server.Options{RunnerController: controller}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/runners", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body control.RunnerSnapshotResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode runner list: %v", err)
	}
	if body.Runners[0].Command[0] != "runner" {
		t.Fatalf("command = %#v, want original command", body.Runners[0].Command)
	}
	if body.Runners[0].ID != runnerID {
		t.Fatalf("runner id = %q, want %q", body.Runners[0].ID, runnerID)
	}
}

func TestSupervisorRunnerControllerStartOutlivesRequestContext(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell helper uses POSIX signals")
	}

	exe := writeLongRunningLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
	})
	controller := supervisoradapter.NewRunnerController(runtimeSupervisor)

	runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
		ID:         "main-llamacpp-context",
		Runtime:    "llamacpp",
		Role:       "main",
		Backend:    "cpu",
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "context-model",
		Host:       "127.0.0.1",
		Port:       9497,
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}

	startCtx, cancelStart := context.WithCancel(context.Background())
	if _, err := controller.StartRunner(startCtx, runner.ID); err != nil {
		t.Fatalf("start runner: %v", err)
	}
	cancelStart()
	time.Sleep(200 * time.Millisecond)

	afterCancel, ok := runtimeSupervisor.Runner(runner.ID)
	if !ok {
		t.Fatalf("runner %q not found", runner.ID)
	}
	if afterCancel.State != supervisor.StateRunning {
		t.Fatalf("state after request cancel = %q, want running", afterCancel.State)
	}

	stopCtx, cancelStop := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelStop()
	if _, err := controller.StopRunner(stopCtx, runner.ID); err != nil {
		t.Fatalf("stop runner: %v", err)
	}
}

func TestSupervisorRunnerControllerStartHonorsOperationContextCancel(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell helper uses POSIX signals")
	}

	for i, tt := range []struct {
		name  string
		start func(context.Context, string, string, string, int, *server.LogBroadcaster) error
	}{
		{
			name: "runner start",
			start: func(ctx context.Context, exe string, modelPath string, host string, port int, logs *server.LogBroadcaster) error {
				runtimeSupervisor := supervisor.New(supervisor.Config{
					DisableDefaultLiteRT: true,
					ImportModel:          true,
					Logs:                 logs,
				})
				controller := supervisoradapter.NewRunnerController(runtimeSupervisor)
				runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
					ID:         "main-litert-context",
					Runtime:    "litert",
					Role:       "main",
					Executable: exe,
					ModelPath:  modelPath,
					ModelID:    "context-model",
					Host:       host,
					Port:       port,
					Launch:     true,
				})
				if err != nil {
					return err
				}
				_, err = controller.StartRunner(ctx, runner.ID)
				return err
			},
		},
		{
			name: "runner restart",
			start: func(ctx context.Context, exe string, modelPath string, host string, port int, logs *server.LogBroadcaster) error {
				runtimeSupervisor := supervisor.New(supervisor.Config{
					DisableDefaultLiteRT: true,
					ImportModel:          true,
					Logs:                 logs,
				})
				controller := supervisoradapter.NewRunnerController(runtimeSupervisor)
				runner, err := controller.CreateRunner(context.Background(), control.RunnerSpec{
					ID:         "main-litert-context",
					Runtime:    "litert",
					Role:       "main",
					Executable: exe,
					ModelPath:  modelPath,
					ModelID:    "context-model",
					Host:       host,
					Port:       port,
					Launch:     true,
				})
				if err != nil {
					return err
				}
				_, err = controller.RestartRunner(ctx, runner.ID)
				return err
			},
		},
		{
			name: "runtime start",
			start: func(ctx context.Context, exe string, modelPath string, host string, port int, logs *server.LogBroadcaster) error {
				runtimeSupervisor := supervisor.New(supervisor.Config{
					DefaultLiteRT: supervisor.LiteRTConfig{
						Launch:     true,
						Executable: exe,
						ModelFile:  modelPath,
						ModelID:    "context-model",
						Host:       host,
						Port:       port,
					},
					ImportModel: true,
					Logs:        logs,
				})
				controller := supervisoradapter.NewRuntimeController(runtimeSupervisor)
				return controller.Start(ctx, control.RuntimeModeRelease, control.RuntimeControlConfig{})
			},
		},
		{
			name: "runtime restart",
			start: func(ctx context.Context, exe string, modelPath string, host string, port int, logs *server.LogBroadcaster) error {
				runtimeSupervisor := supervisor.New(supervisor.Config{
					DefaultLiteRT: supervisor.LiteRTConfig{
						Launch:     true,
						Executable: exe,
						ModelFile:  modelPath,
						ModelID:    "context-model",
						Host:       host,
						Port:       port,
					},
					ImportModel: true,
					Logs:        logs,
				})
				controller := supervisoradapter.NewRuntimeController(runtimeSupervisor)
				return controller.Restart(ctx, control.RuntimeModeRelease, control.RuntimeControlConfig{})
			},
		},
	} {
		host := fmt.Sprintf("127.0.0.%d", 10+i)
		port := 9498
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			exe, importStarted := writeSlowLiteRTImportHelper(t)
			modelPath := filepath.Join(t.TempDir(), "model.litertlm")
			if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
				t.Fatalf("write model: %v", err)
			}
			logs := server.NewLogBroadcaster(16)

			startCtx, cancelStart := context.WithCancel(context.Background())
			startErr := make(chan error, 1)
			go func() {
				startErr <- tt.start(startCtx, exe, modelPath, host, port, logs)
			}()
			markerDeadline := time.Now().Add(5 * time.Second)
			if err := waitForPathOrStartupError(importStarted, markerDeadline, startErr, logs); err != nil {
				t.Fatal(err)
			}

			cancelStart()
			select {
			case err := <-startErr:
				if err == nil {
					t.Fatalf("start returned nil after operation context cancel; %s", markerWaitDiagnostics(importStarted, markerDeadline, logs, nil))
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("start ignored canceled operation context; %s", markerWaitDiagnostics(importStarted, markerDeadline, logs, nil))
			}
		})
	}
}

func TestProxyTargetResolverUsesSupervisorRoutes(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch:  false,
			ModelID: "embeddinggemma2-litert",
			Host:    "127.0.0.1",
			Port:    9481,
		},
	})
	upstreamProxy.SetRunnerTargetResolver(proxyTargetResolver(runtimeSupervisor))

	if got := upstreamProxy.TargetForPath("/v1/chat/completions"); got != "http://127.0.0.1:9481" {
		t.Fatalf("proxy target = %q, want initial runtime port", got)
	}
	target, identity, available, err := upstreamProxy.ResolveRunnerTarget(httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	if err != nil || !available || target.String() != "http://127.0.0.1:9481" || identity.Runtime != "litert" || identity.ModelID != "embeddinggemma2-litert" || identity.Managed {
		t.Fatalf("resolved identity = %#v, available=%v, error=%v", identity, available, err)
	}
}

func writeLongRunningLlamaHelper(t *testing.T) string {
	t.Helper()
	if os.Getenv("MAIN_LLAMA_HELPER") == "1" {
		t.Fatal("helper should not run in parent test process")
	}

	path := filepath.Join(t.TempDir(), "llama-server")
	script := "#!/bin/sh\n" +
		"MAIN_LLAMA_HELPER=1 exec " +
		shellQuote(os.Args[0]) + " -test.run=TestLongRunningLlamaHelperProcess -- \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return path
}

func writeSlowLiteRTImportHelper(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("MAIN_SLOW_LITERT_IMPORT_HELPER") == "1" {
		t.Fatal("helper should not run in parent test process")
	}

	dir := t.TempDir()
	importStarted := filepath.Join(dir, "import-started")
	path := filepath.Join(dir, "litert-lm")
	script := "#!/bin/sh\n" +
		"MAIN_SLOW_LITERT_IMPORT_HELPER=1 IMPORT_STARTED=" + shellQuote(importStarted) + " exec " +
		shellQuote(os.Args[0]) + " -test.run=TestSlowLiteRTImportHelperProcess -- \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return path, importStarted
}

func TestLongRunningLlamaHelperProcess(t *testing.T) {
	if os.Getenv("MAIN_LLAMA_HELPER") != "1" {
		return
	}

	args := helperArgs()
	if len(args) > 0 && args[0] == "--version" {
		fmt.Fprintln(os.Stdout, "llama helper version")
		return
	}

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
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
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

func TestSlowLiteRTImportHelperProcess(t *testing.T) {
	if os.Getenv("MAIN_SLOW_LITERT_IMPORT_HELPER") != "1" {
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
	}
}

func waitForPath(t *testing.T, path string) {
	t.Helper()
	if err := waitForPathOrStartupError(path, time.Now().Add(5*time.Second), nil, nil); err != nil {
		t.Fatal(err)
	}
}

func waitForPathOrStartupError(path string, deadline time.Time, startup <-chan error, logs *server.LogBroadcaster) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return nil
		} else if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("wait for marker failed; %s; stat error: %w", markerWaitDiagnostics(path, deadline, logs, nil), err)
		}
		select {
		case err := <-startup:
			if err == nil {
				err = errors.New("<nil>")
			}
			return fmt.Errorf("wait for marker stopped; %s", markerWaitDiagnostics(path, deadline, logs, err))
		case <-ticker.C:
		}
	}
	return fmt.Errorf("wait for marker timed out; %s", markerWaitDiagnostics(path, deadline, logs, nil))
}

func markerWaitDiagnostics(path string, deadline time.Time, logs *server.LogBroadcaster, startupErr error) string {
	var output strings.Builder
	if logs != nil {
		for _, entry := range logs.Snapshot() {
			if output.Len() > 0 {
				output.WriteString("; ")
			}
			fmt.Fprintf(&output, "%s %s: %s", entry.Source, entry.Stream, entry.Line)
		}
	}
	helperOutput := output.String()
	if helperOutput == "" {
		helperOutput = "<none>"
	}
	startup := "<none observed>"
	if startupErr != nil {
		startup = startupErr.Error()
	}
	return fmt.Sprintf(
		"marker path: %s; deadline: %s; helper stdout/stderr: %s; startup error: %s",
		path,
		deadline.Format(time.RFC3339Nano),
		helperOutput,
		startup,
	)
}

func helperArgs() []string {
	for index, arg := range os.Args {
		if arg == "--" {
			return os.Args[index+1:]
		}
	}
	return nil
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

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func intPtr(value int) *int {
	return &value
}
