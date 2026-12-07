package backendprobe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

func TestRuntimeProbeEnvironmentsUseTheMatchingCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is Unix-specific")
	}
	t.Setenv(platform.LiteRTCacheEnv, "")
	t.Setenv(platform.LlamaCacheEnv, "")
	root := t.TempDir()
	liteRTCache := filepath.Join(root, "LiteRT cache")
	llamaCache := filepath.Join(root, "llama cache")
	prober := New(Config{LiteRTCacheDir: liteRTCache, LlamaCacheDir: llamaCache})
	shell := []string{"-c", `printf '%s|%s' "${LITERT_LM_DIR-}" "${LLAMA_CACHE-}"`}
	for kind, want := range map[runtimeinstaller.Kind]string{
		runtimeinstaller.KindLiteRT:   liteRTCache + "|",
		runtimeinstaller.KindLlamaCPP: "|" + llamaCache,
	} {
		got, err := prober.runRuntimeCommand(t.Context(), kind, "/bin/sh", shell)
		if err != nil || got != want {
			t.Errorf("probe %q cache environment = %q, %v, want %q", kind, got, err, want)
		}
	}
}

func TestCustomProbeCannotCreateAuthoritativeEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime-config", "backends.json")
	prober := New(Config{
		BackendConfigPath: path,
		RunCommand: func(context.Context, string, []string) (string, error) {
			return "ok", nil
		},
	})

	err := prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "cpu",
		Command: []string{"/bin/litert-lm", "run", "gemma4-e2b", "--backend=cpu"},
		Model:   "models/litert/main/gemma.litertlm",
	}}})
	if err != nil {
		t.Fatalf("run probe: %v", err)
	}

	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	result, ok := status.Result("litert", "cpu")
	if !ok || !result.Working {
		t.Fatalf("diagnostic result = %#v ok=%v, want successful diagnostic", result, ok)
	}
	if !strings.Contains(result.Command, "litert-lm") || result.Output != "ok" || result.Model == "" || result.Tested == "" {
		t.Fatalf("result missing probe detail: %#v", result)
	}
	if got := status.WorkingBackends(); len(got) != 0 {
		t.Fatalf("custom probe created authoritative evidence: %#v", got)
	}
}

func TestManagedProbeCreatesAuthoritativeEvidenceForExactTuple(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime-config", "backends.json")
	managed := managedRuntimeFixture(t, root, "gemma4-e2b")
	executable, model := managed.Executable, managed.Model
	registry := filepath.Join(root, "registry")
	registeredModel := filepath.Join(registry, "gemma4-e2b", "model.litertlm")
	var commands [][]string
	prober := New(Config{
		BackendConfigPath: path,
		ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
			return managed, nil
		},
		RunCommand: func(_ context.Context, exe string, args []string) (string, error) {
			commands = append(commands, append([]string{exe}, args...))
			if len(args) > 0 && args[0] == "list" {
				listing := "Listing models in: " + registry + "\nID SIZE\n"
				if _, err := os.Stat(registeredModel); err == nil {
					listing += "gemma4-e2b 1 GB\n"
				}
				return listing, nil
			}
			if len(args) > 0 && args[0] == "import" {
				if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
					return "", err
				}
				contents, err := os.ReadFile(args[1])
				if err != nil {
					return "", err
				}
				return "imported", os.WriteFile(registeredModel, contents, 0o644)
			}
			return "G0LITELLAMA_PROBE_OK\n", nil
		},
	})

	if err := prober.Run(context.Background(), Request{Managed: []ManagedProbe{{Runtime: "litert", Backend: "gpu"}}}); err != nil {
		t.Fatalf("run managed probe: %v", err)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	wantExecutable, _ := filepath.EvalSymlinks(executable)
	wantModel, _ := filepath.EvalSymlinks(model)
	evidence, ok := status.AuthoritativeResult("litert", "gpu")
	if !ok || evidence.RuntimeExecutable != wantExecutable || evidence.Model != wantModel || evidence.ModelID != "gemma4-e2b" {
		t.Fatalf("authoritative evidence = %#v ok=%v", evidence, ok)
	}
	if evidence.RuntimeSHA256 == "" || evidence.ModelSHA256 == "" || evidence.Signature == "" {
		t.Fatalf("evidence lacks sealed provenance: %#v", evidence)
	}
	if got := status.WorkingBackends(); len(got) != 1 || got[0].Runtime != "litert" || got[0].Backend != "gpu" {
		t.Fatalf("working backends = %#v, want exact managed tuple", got)
	}
	if len(commands) != 4 || commands[0][1] != "list" || commands[1][1] != "import" || commands[2][1] != "list" || commands[3][1] != "run" ||
		commands[1][3] != "gemma4-e2b" || commands[3][2] != "gemma4-e2b" ||
		!slices.Contains(commands[3], "--backend=gpu") ||
		!slices.Contains(commands[3], "--max-num-tokens=1024") ||
		!slices.Contains(commands[3], "--prompt=Reply with exactly G0LITELLAMA_PROBE_OK") {
		t.Fatalf("managed commands = %#v", commands)
	}
}

func TestManagedProbeRejectsExitZeroInferenceFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime-config", "backends.json")
	managed := managedRuntimeFixture(t, root, "gemma4-e2b")
	registry := filepath.Join(root, "registry")
	registeredModel := filepath.Join(registry, "gemma4-e2b", "model.litertlm")
	prober := New(Config{
		BackendConfigPath: path,
		ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
			return managed, nil
		},
		RunCommand: func(_ context.Context, _ string, args []string) (string, error) {
			switch args[0] {
			case "list":
				listing := "Listing models in: " + registry + "\nID SIZE\n"
				if _, err := os.Stat(registeredModel); err == nil {
					listing += "gemma4-e2b 1 GB\n"
				}
				return listing, nil
			case "import":
				if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
					return "", err
				}
				contents, err := os.ReadFile(args[1])
				if err != nil {
					return "", err
				}
				return "imported", os.WriteFile(registeredModel, contents, 0o644)
			case "run":
				return "An error occurred\nTraceback (most recent call last):", nil
			default:
				return "", nil
			}
		},
	})

	if err := prober.Run(context.Background(), Request{Managed: []ManagedProbe{{Runtime: "litert", Backend: "npu"}}}); err == nil {
		t.Fatal("exit-zero inference failure created authoritative evidence")
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := status.AuthoritativeResult("litert", "npu"); ok {
		t.Fatal("exit-zero inference failure remained authoritative")
	}
}

func TestFailedManagedProbeClearsPriorEvidence(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime-config", "backends.json")
	managed := managedRuntimeFixture(t, root, "model")
	executable, model := managed.Executable, managed.Model
	runtimeDigest, _ := fileSHA256(executable)
	modelDigest, _ := fileSHA256(model)
	if err := runtimeconfig.SetAuthoritativeBackendResult(path, "litert", "cpu", runtimeconfig.BackendResult{
		Working: true, Command: "seed", Model: model, ModelID: "model", ModelSHA256: modelDigest,
		RuntimeExecutable: executable, RuntimeSHA256: runtimeDigest, Protocol: "litert-run-v1",
		Tested: time.Now().UTC().Format(time.RFC3339), Output: "ok",
		Modalities: []string{"text"},
		ManagedRuntime: &runtimeconfig.ManagedRuntimeIdentity{
			Candidate: managed.Identity.Candidate, Generation: managed.Identity.Generation,
			GenerationReceipt:    runtimeconfig.FileIdentity(managed.Identity.GenerationReceipt),
			PatchedEngine:        runtimeconfig.FileIdentity(managed.Identity.PatchedEngine),
			CompatibilityReceipt: runtimeconfig.FileIdentity(managed.Identity.CompatibilityReceipt),
			RuntimeVersion:       managed.Identity.RuntimeVersion, APIVersion: managed.Identity.APIVersion,
			BuilderVersion: managed.Identity.BuilderVersion,
		},
	}); err != nil {
		t.Fatal(err)
	}
	prober := New(Config{
		BackendConfigPath: path,
		ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
			return managed, nil
		},
		RunCommand: func(_ context.Context, _ string, args []string) (string, error) {
			if args[0] == "list" {
				return "model 1 GB\n", nil
			}
			if args[0] == "run" {
				return "failed", errors.New("inference failed")
			}
			return "ok", nil
		},
	})
	if err := prober.Run(context.Background(), Request{Managed: []ManagedProbe{{Runtime: "litert", Backend: "cpu"}}}); err == nil {
		t.Fatal("failed managed probe succeeded")
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := status.AuthoritativeResult("litert", "cpu"); ok {
		t.Fatal("failed managed probe preserved stale authoritative evidence")
	}
}

func TestManagedProbeRejectsMismatchedRuntimeOrBackend(t *testing.T) {
	root := t.TempDir()
	executable := filepath.Join(root, "litert-lm")
	model := filepath.Join(root, "model.litertlm")
	for path, contents := range map[string]string{executable: "runtime", model: "model"} {
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, probe := range []ManagedProbe{
		{Runtime: "llamacpp", Backend: "cpu"},
		{Runtime: "litert", Backend: "rocm"},
	} {
		prober := New(Config{
			BackendConfigPath: filepath.Join(root, probe.Runtime+"-"+probe.Backend+".json"),
			ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
				return ManagedRuntime{Executable: executable, Model: model, ModelID: "model"}, nil
			},
			RunCommand: func(context.Context, string, []string) (string, error) {
				t.Fatal("mismatched managed probe executed")
				return "", nil
			},
		})
		if err := prober.Run(context.Background(), Request{Managed: []ManagedProbe{probe}}); err == nil {
			t.Fatalf("managed probe %#v succeeded", probe)
		}
	}
}

func TestVersionProbeRemainsDiagnosticWithoutCreatingEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime-config", "backends.json")
	prober := New(Config{
		BackendConfigPath: path,
		RunCommand: func(context.Context, string, []string) (string, error) {
			return "litert-lm 0.20.0", nil
		},
	})

	err := prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "gpu",
		Command: []string{"/bin/litert-lm", "--version"},
		Model:   "models/litert/main/gemma.litertlm",
	}}})
	if err != nil {
		t.Fatalf("run diagnostic version probe: %v", err)
	}
	status, loadErr := runtimeconfig.Load(path)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if result, ok := status.Result("litert", "gpu"); !ok || result.Output != "litert-lm 0.20.0" {
		t.Fatalf("version diagnostic = %#v ok=%v", result, ok)
	}
	if _, ok := status.AuthoritativeResult("litert", "gpu"); ok {
		t.Fatal("version-only probe created authoritative evidence")
	}
}

func TestRunFailureCanBeMarkedNotWorkingAndRetriedWithoutCorruptingSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime-config", "backends.json")
	attempts := 0
	prober := New(Config{
		BackendConfigPath: path,
		RunCommand: func(context.Context, string, []string) (string, error) {
			attempts++
			if attempts == 1 {
				return "boom", errors.New("exit 1")
			}
			return "retry ok", nil
		},
	})

	if err := prober.Mark(context.Background(), Result{
		Runtime: "llamacpp", Backend: "cpu", Working: true,
		Command: "run_llama_probe llama-server old.gguf cpu", Model: "old.gguf", Output: "old ok",
	}); err != nil {
		t.Fatalf("seed success: %v", err)
	}
	err := prober.Run(context.Background(), Request{MarkFailed: true, Probes: []Probe{{
		Runtime: "llamacpp",
		Backend: "metal",
		Command: []string{"/bin/run_llama_probe", "llama-server", "model.gguf", "metal"},
		Model:   "model.gguf",
	}}})
	if err != nil {
		t.Fatalf("marked failed probe: %v", err)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatalf("load failed config: %v", err)
	}
	failed, ok := status.Result("llamacpp", "metal")
	if !ok || failed.Working {
		t.Fatalf("failed result = %#v ok=%v, want not working", failed, ok)
	}
	previous, ok := status.Result("llamacpp", "cpu")
	if !ok || !previous.Working || previous.Output != "old ok" {
		t.Fatalf("previous success corrupted: %#v ok=%v", previous, ok)
	}

	err = prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "llamacpp",
		Backend: "metal",
		Command: []string{"/bin/run_llama_probe", "llama-server", "fixed.gguf", "metal"},
		Model:   "fixed.gguf",
	}}})
	if err != nil {
		t.Fatalf("retry probe: %v", err)
	}
	status, err = runtimeconfig.Load(path)
	if err != nil {
		t.Fatalf("load retry config: %v", err)
	}
	retry, ok := status.Result("llamacpp", "metal")
	if !ok || !retry.Working || retry.Output != "retry ok" || retry.Model != "fixed.gguf" {
		t.Fatalf("retry result = %#v ok=%v", retry, ok)
	}
}

func TestRunHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	prober := New(Config{
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
		RunCommand: func(context.Context, string, []string) (string, error) {
			t.Fatal("run command called after cancellation")
			return "", nil
		},
	})

	err := prober.Run(ctx, Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "cpu",
		Command: []string{"/bin/litert-lm"},
	}}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context canceled", err)
	}
}

func TestRunAddsDefaultCommandDeadline(t *testing.T) {
	t.Parallel()

	var deadline time.Time
	prober := New(Config{
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
		RunCommand: func(ctx context.Context, _ string, _ []string) (string, error) {
			deadline, _ = ctx.Deadline()
			return "generated token", nil
		},
	})

	if err := prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "cpu",
		Command: []string{"litert-lm", "run", "gemma4", "--backend=cpu", "--prompt=Say ok."},
		Model:   "gemma4.litertlm",
	}}}); err != nil {
		t.Fatalf("run probe: %v", err)
	}
	if deadline.IsZero() || time.Until(deadline) > defaultCommandTimeout {
		t.Fatalf("command deadline = %v, want within %s", deadline, defaultCommandTimeout)
	}
}

func TestDefaultProbesRequireExplicitModelBearingCommands(t *testing.T) {
	root := t.TempDir()
	litertExe := filepath.Join(root, "litert-runtimes", "litert-macos-arm64", "bin", testExecutableName("litert-lm"))
	llamaRoot := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	llamaExe := filepath.Join(llamaRoot, "llama-b9999", testExecutableName("llama-server"))
	for _, exe := range []string{litertExe, llamaExe} {
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte(""), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var commands []string
	var executables []string
	prober := New(Config{
		Root:              root,
		BackendConfigPath: filepath.Join(root, "runtime-config", "backends.json"),
		RuntimeLister: runtimeListerFunc(func(context.Context) ([]runtimeinstaller.Candidate, error) {
			return []runtimeinstaller.Candidate{
				{Kind: runtimeinstaller.KindLiteRT, Backend: "cpu", TargetFolder: filepath.Dir(filepath.Dir(litertExe)), Installed: true, Selected: true},
				{Kind: runtimeinstaller.KindLlamaCPP, Backend: "metal", TargetFolder: llamaRoot, Installed: true, Selected: true},
			}, nil
		}),
		RunCommand: func(_ context.Context, exe string, args []string) (string, error) {
			executables = append(executables, exe)
			commands = append(commands, strings.Join(append([]string{filepath.Base(exe)}, args...), " "))
			return "ok", nil
		},
	})

	err := prober.Run(context.Background(), Request{})
	if err == nil || !strings.Contains(err.Error(), "explicit model-bearing live inference probe") {
		t.Fatalf("error = %v, want explicit inference probe requirement", err)
	}
	if len(commands) != 0 || len(executables) != 0 {
		t.Fatalf("commands = %#v, executables = %#v, want none", commands, executables)
	}
	for _, command := range commands {
		if strings.Contains(command, "install") || strings.Contains(command, "configure") {
			t.Fatalf("script command invoked: %q", command)
		}
	}
}

func TestRejectsSetupScriptsAsProbeCommands(t *testing.T) {
	prober := New(Config{
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
		RunCommand: func(context.Context, string, []string) (string, error) {
			t.Fatal("script command ran")
			return "", nil
		},
	})

	for _, script := range []string{"build-all.sh", "build-all.ps1", "install.sh", "install.ps1", "configure.sh", "configure.ps1"} {
		err := prober.Run(context.Background(), Request{Probes: []Probe{{
			Runtime: "litert",
			Backend: "cpu",
			Command: []string{"./" + script},
		}}})
		if err == nil || !strings.Contains(err.Error(), "setup scripts") {
			t.Errorf("%s: error = %v, want setup script rejection", script, err)
		}
	}
}

func managedRuntimeFixture(t *testing.T, root, modelID string) ManagedRuntime {
	t.Helper()
	candidate := "litert-test"
	generation := filepath.ToSlash(filepath.Join(".generations", candidate, "generation-test"))
	target := filepath.Join(root, "litert-runtimes", filepath.FromSlash(generation))
	executable := filepath.Join(target, "bin", "litert-lm")
	model := filepath.Join(root, "model.litertlm")
	receipt := filepath.Join(target, ".complete.json")
	engine := filepath.Join(target, "tool", "litert-lm", "lib", "python3.13", "site-packages", "litert_lm", "engine.py")
	compatibility := filepath.Join(target, ".g0litellama-litert-compat.json")
	for path, contents := range map[string]string{
		executable: "managed runtime", model: "exact model", receipt: "generation receipt",
		engine: "patched engine", compatibility: "compatibility receipt",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	selection := `{"schemaVersion":1,"candidate":"` + candidate + `","generation":"` + generation + `"}`
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte(selection), 0o600); err != nil {
		t.Fatal(err)
	}
	identity := func(path string) runtimeinstaller.ManagedFileIdentity {
		digest, err := fileSHA256(path)
		if err != nil {
			t.Fatal(err)
		}
		return runtimeinstaller.ManagedFileIdentity{Path: path, SHA256: digest}
	}
	return ManagedRuntime{
		Executable: executable, Model: model, ModelID: modelID,
		Identity: runtimeinstaller.ManagedLiteRTIdentity{
			Candidate: candidate, Generation: generation,
			GenerationReceipt: identity(receipt), PatchedEngine: identity(engine), CompatibilityReceipt: identity(compatibility),
			RuntimeVersion: "0.20.0", APIVersion: "0.20.0", BuilderVersion: "0.20.0",
		},
	}
}

type runtimeListerFunc func(context.Context) ([]runtimeinstaller.Candidate, error)

func testExecutableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func (f runtimeListerFunc) List(ctx context.Context) ([]runtimeinstaller.Candidate, error) {
	return f(ctx)
}

func TestCommandTimeoutUsesContext(t *testing.T) {
	if testing.Short() {
		t.Skip("uses process timeout")
	}
	prober := New(Config{BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"), CommandTimeout: time.Millisecond})
	err := prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "cpu",
		Command: []string{"/bin/sh", "-c", "sleep 1"},
	}}})
	if err == nil {
		t.Fatal("timeout probe succeeded")
	}
}

func TestManagedProbeRetriesTransientInferenceFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime-config", "backends.json")
	managed := managedRuntimeFixture(t, root, "gemma4-e2b")
	registry := filepath.Join(root, "registry")
	registeredModel := filepath.Join(registry, "gemma4-e2b", "model.litertlm")
	attempts := 0
	prober := New(Config{
		BackendConfigPath: path,
		ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
			return managed, nil
		},
		RunCommand: func(_ context.Context, _ string, args []string) (string, error) {
			switch args[0] {
			case "list":
				listing := "Listing models in: " + registry + "\nID SIZE\n"
				if _, err := os.Stat(registeredModel); err == nil {
					listing += "gemma4-e2b 1 GB\n"
				}
				return listing, nil
			case "import":
				if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
					return "", err
				}
				contents, err := os.ReadFile(args[1])
				if err != nil {
					return "", err
				}
				return "imported", os.WriteFile(registeredModel, contents, 0o644)
			}
			attempts++
			if attempts < managedProbeAttempts {
				return "transient failure", errors.New("inference failed")
			}
			return managedProbeSentinel + "\n", nil
		},
	})
	if err := prober.Run(context.Background(), Request{Managed: []ManagedProbe{{Runtime: "litert", Backend: "cpu"}}}); err != nil {
		t.Fatalf("managed probe with transient failure: %v", err)
	}
	if attempts != managedProbeAttempts {
		t.Fatalf("inference attempts = %d, want %d", attempts, managedProbeAttempts)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if evidence, ok := status.AuthoritativeResult("litert", "cpu"); !ok || !evidence.Working {
		t.Fatalf("authoritative evidence = %#v ok=%v, want success", evidence, ok)
	}
}

func TestManagedProbeClearsEvidenceOnlyAfterConfirmingFailures(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime-config", "backends.json")
	managed := managedRuntimeFixture(t, root, "gemma4-e2b")
	registry := filepath.Join(root, "registry")
	registeredModel := filepath.Join(registry, "gemma4-e2b", "model.litertlm")
	attempts := 0
	prober := New(Config{
		BackendConfigPath: path,
		ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
			return managed, nil
		},
		RunCommand: func(_ context.Context, _ string, args []string) (string, error) {
			switch args[0] {
			case "list":
				listing := "Listing models in: " + registry + "\nID SIZE\n"
				if _, err := os.Stat(registeredModel); err == nil {
					listing += "gemma4-e2b 1 GB\n"
				}
				return listing, nil
			case "import":
				if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
					return "", err
				}
				contents, err := os.ReadFile(args[1])
				if err != nil {
					return "", err
				}
				return "imported", os.WriteFile(registeredModel, contents, 0o644)
			}
			attempts++
			return "persistent failure", errors.New("inference failed")
		},
	})
	if err := prober.Run(context.Background(), Request{Managed: []ManagedProbe{{Runtime: "litert", Backend: "cpu"}}}); err == nil {
		t.Fatal("persistent managed probe failure succeeded")
	}
	if attempts != managedProbeAttempts {
		t.Fatalf("inference attempts = %d, want %d", attempts, managedProbeAttempts)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := status.AuthoritativeResult("litert", "cpu"); ok {
		t.Fatal("persistent managed probe failure preserved evidence")
	}
}

func TestManagedProbeCancellationStopsRetries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "runtime-config", "backends.json")
	managed := managedRuntimeFixture(t, root, "gemma4-e2b")
	registry := filepath.Join(root, "registry")
	registeredModel := filepath.Join(registry, "gemma4-e2b", "model.litertlm")
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	prober := New(Config{
		BackendConfigPath: path,
		ManagedLiteRT: func(context.Context) (ManagedRuntime, error) {
			return managed, nil
		},
		RunCommand: func(commandCtx context.Context, _ string, args []string) (string, error) {
			switch args[0] {
			case "list":
				listing := "Listing models in: " + registry + "\nID SIZE\n"
				if _, err := os.Stat(registeredModel); err == nil {
					listing += "gemma4-e2b 1 GB\n"
				}
				return listing, nil
			case "import":
				if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
					return "", err
				}
				contents, err := os.ReadFile(args[1])
				if err != nil {
					return "", err
				}
				return "imported", os.WriteFile(registeredModel, contents, 0o644)
			}
			attempts++
			cancel()
			<-commandCtx.Done()
			return "canceled", commandCtx.Err()
		},
	})
	if err := prober.Run(ctx, Request{Managed: []ManagedProbe{{Runtime: "litert", Backend: "cpu"}}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("managed probe error = %v, want context canceled", err)
	}
	if attempts != 1 {
		t.Fatalf("inference attempts = %d, want 1", attempts)
	}
}

func TestMarkRejectsWorkingResultWithoutCommand(t *testing.T) {
	prober := New(Config{BackendConfigPath: filepath.Join(t.TempDir(), "backends.json")})
	err := prober.Mark(context.Background(), Result{Runtime: "llamacpp", Backend: "cpu", Working: true, Output: "ok"})
	if err == nil || !strings.Contains(err.Error(), "non-empty command") {
		t.Fatalf("mark error = %v, want command requirement", err)
	}
}
