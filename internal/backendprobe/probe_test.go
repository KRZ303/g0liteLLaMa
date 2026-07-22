package backendprobe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

func TestRunWritesSuccessfulProbeResult(t *testing.T) {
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
		t.Fatalf("result = %#v ok=%v, want working result", result, ok)
	}
	if !strings.Contains(result.Command, "litert-lm") || result.Output != "ok" || result.Model == "" || result.Tested == "" {
		t.Fatalf("result missing probe detail: %#v", result)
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

	if err := prober.Mark(context.Background(), Result{Runtime: "llamacpp", Backend: "cpu", Working: true, Command: "old", Output: "old ok"}); err != nil {
		t.Fatalf("seed success: %v", err)
	}
	err := prober.Run(context.Background(), Request{MarkFailed: true, Probes: []Probe{{
		Runtime: "llamacpp",
		Backend: "metal",
		Command: []string{"/bin/llama-server", "-m", "model.gguf"},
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
		Command: []string{"/bin/llama-server", "-m", "fixed.gguf"},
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
			return "ok", nil
		},
	})

	if err := prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "cpu",
		Command: []string{"litert-lm", "--version"},
	}}}); err != nil {
		t.Fatalf("run probe: %v", err)
	}
	if deadline.IsZero() || time.Until(deadline) > defaultCommandTimeout {
		t.Fatalf("command deadline = %v, want within %s", deadline, defaultCommandTimeout)
	}
}

func TestDefaultProbesUseSelectedRuntimeExecutablesAndNoScripts(t *testing.T) {
	root := t.TempDir()
	litertExe := filepath.Join(root, "litert-runtimes", "litert-macos-arm64", "bin", executableName("litert-lm"))
	llamaRoot := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	llamaExe := filepath.Join(llamaRoot, "llama-b9999", executableName("llama-server"))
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

	if err := prober.Run(context.Background(), Request{}); err != nil {
		t.Fatalf("run default probes: %v", err)
	}
	want := strings.Join([]string{executableName("litert-lm") + " --version", executableName("llama-server") + " --version"}, ",")
	if strings.Join(commands, ",") != want {
		t.Fatalf("commands = %#v, want selected runtime version probes", commands)
	}
	if len(executables) != 2 || executables[1] != llamaExe {
		t.Fatalf("probe executables = %#v, want recursive llama executable %q", executables, llamaExe)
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

	err := prober.Run(context.Background(), Request{Probes: []Probe{{
		Runtime: "litert",
		Backend: "cpu",
		Command: []string{"./configure.sh"},
	}}})
	if err == nil || !strings.Contains(err.Error(), "setup scripts") {
		t.Fatalf("error = %v, want setup script rejection", err)
	}
}

type runtimeListerFunc func(context.Context) ([]runtimeinstaller.Candidate, error)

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
