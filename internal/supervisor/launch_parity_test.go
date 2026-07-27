package supervisor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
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
