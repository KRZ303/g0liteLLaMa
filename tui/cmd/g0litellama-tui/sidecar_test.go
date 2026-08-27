package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestBuildSidecarArgs(t *testing.T) {
	t.Parallel()

	args := buildSidecarArgs(sidecarFlags{
		appRoot:        "/tmp/root",
		addr:           "127.0.0.1:0",
		upstream:       "http://127.0.0.1:9381",
		launchRuntime:  false,
		runtimeExe:     "/bin/litert",
		runtimeHost:    "127.0.0.1",
		runtimePort:    9381,
		modelFile:      "/models/m.litertlm",
		modelID:        "gemma4-e2b",
		importModel:    false,
		runtimeVerbose: true,
		allowUnsafe:    true,
	})

	want := []string{
		"-headless",
		"-addr", "127.0.0.1:0",
		"-launch-runtime=false",
		"-app-root", "/tmp/root",
		"-upstream", "http://127.0.0.1:9381",
		"-runtime-exe", "/bin/litert",
		"-runtime-host", "127.0.0.1",
		"-runtime-port", "9381",
		"-model-file", "/models/m.litertlm",
		"-model-id", "gemma4-e2b",
		"-import-model=false",
		"-runtime-verbose",
		"-allow-unsafe-bind",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("buildSidecarArgs =\n%#v\nwant\n%#v", args, want)
	}

	// The first argument MUST be -headless so the re-exec boots the embedded
	// core rather than another TUI (the spec 090 grill gate + F3 fix).
	if args[0] != "-headless" {
		t.Fatalf("sidecar args do not start with -headless: %v", args)
	}

	enabled := buildSidecarArgs(sidecarFlags{addr: "127.0.0.1:0", launchRuntime: true, importModel: true})
	wantEnabled := []string{"-headless", "-addr", "127.0.0.1:0", "-launch-runtime=true"}
	if !reflect.DeepEqual(enabled, wantEnabled) {
		t.Fatalf("enabled buildSidecarArgs = %v, want %v", enabled, wantEnabled)
	}
}

func TestValidateConnectTarget(t *testing.T) {
	t.Parallel()

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/g0litellama/v1/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer healthy.Close()

	if err := validateConnectTarget(context.Background(), healthy.URL); err != nil {
		t.Fatalf("validateConnectTarget(reachable) = %v, want nil", err)
	}

	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer unhealthy.Close()
	if err := validateConnectTarget(context.Background(), unhealthy.URL); err == nil {
		t.Fatal("validateConnectTarget(non-200) = nil, want error")
	}

	// An unreachable target must fail before the TUI ever enters the UI so a
	// --connect never terminates or blocks on a dead remote core.
	if err := validateConnectTarget(context.Background(), "http://127.0.0.1:1"); err == nil {
		t.Fatal("validateConnectTarget(unreachable) = nil, want error")
	}
}

func TestResolveSidecarExecutable(t *testing.T) {
	t.Parallel()

	if got := resolveSidecarExecutable("/explicit/path"); got != "/explicit/path" {
		t.Fatalf("resolveSidecarExecutable(explicit) = %q", got)
	}
	self, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable: %v", err)
	}
	if got := resolveSidecarExecutable(""); got != self {
		t.Fatalf("resolveSidecarExecutable(empty) = %q, want %q", got, self)
	}
}

// TestTaskkillTreeArgs pins the Windows tree-kill argv. The Windows child is
// created with CREATE_NEW_PROCESS_GROUP, so killing the parent handle alone
// leaks the managed runtime grandchild; only /T reaches the whole tree.
func TestTaskkillTreeArgs(t *testing.T) {
	t.Parallel()

	got := taskkillTreeArgs(4321)
	want := []string{"/T", "/F", "/PID", "4321"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("taskkillTreeArgs(4321) = %v, want %v", got, want)
	}
}

// TestSidecarShutdownNilIsNoOp locks in the --connect contract: attach mode
// leaves sidecar nil, and the shutdown path must then signal nothing.
func TestSidecarShutdownNilIsNoOp(t *testing.T) {
	t.Parallel()

	var sp *sidecarProcess
	sp.shutdown(time.Second)
	(&sidecarProcess{}).shutdown(time.Second)
	(&sidecarProcess{cmd: &exec.Cmd{}}).shutdown(time.Second)
}

// buildTUIBinary compiles this package's binary so the spawn tests exercise the
// real shipped executable and its -headless embedded core.
func buildTUIBinary(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping sidecar spawn test in -short mode")
	}
	bin := filepath.Join(t.TempDir(), "g0litellama-tui-test")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build tui binary: %v\n%s", err, out)
	}
	return bin
}
