//go:build darwin || linux

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// processAlive reports whether pid is still a live process using signal 0,
// which probes existence without delivering a signal.
func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// TestSpawnHeadlessSidecarLifecycle covers spec 089's macOS/Linux AC: spawn the
// embedded core, reach readiness, serve over HTTP, exit cleanly, and leave zero
// child-process or listener residue.
func TestSpawnHeadlessSidecarLifecycle(t *testing.T) {
	bin := buildTUIBinary(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	sp, err := startHeadlessSidecar(ctx, bin, sidecarFlags{
		addr:          "127.0.0.1:0",
		launchRuntime: false,
		appRoot:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("startHeadlessSidecar: %v", err)
	}
	if sp.baseURL == "" {
		t.Fatal("sidecar baseURL is empty")
	}
	pid := sp.pid

	resp, err := http.Get(strings.TrimRight(sp.baseURL, "/") + "/g0litellama/v1/health")
	if err != nil {
		t.Fatalf("health GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}

	killSidecarProcessTree(sp.cmd)
	_ = sp.cmd.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("child pid %d still alive after kill", pid)
		}
	}

	if _, err := http.Get(strings.TrimRight(sp.baseURL, "/") + "/g0litellama/v1/health"); err == nil {
		t.Fatal("sidecar listener still answering after kill")
	}
}

// writeNoisySlowRuntime creates a fake litert-lm that writes junk to stdout and
// stderr and then sleeps far past sidecarReadinessTimeout without ever serving.
// The serve invocation records its own pid so a test can prove the managed
// runtime — a grandchild of the TUI, in its own process group — was reaped.
func writeNoisySlowRuntime(t *testing.T) (script, pidFile string) {
	t.Helper()
	dir := t.TempDir()
	script = filepath.Join(dir, "fake-litert-lm")
	pidFile = filepath.Join(dir, "serve.pid")
	body := `#!/bin/sh
echo "fake litert-lm: noisy stdout line 1 args=$*"
echo "fake litert-lm: noisy stderr line 1" >&2
echo "fake litert-lm: {\"not\":\"readiness\"}"
if [ "$1" = "serve" ]; then
  echo $$ > "` + pidFile + `"
  sleep 120
fi
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake runtime: %v", err)
	}
	return script, pidFile
}

// waitForRuntimePID polls until the fake runtime records its serve pid.
func waitForRuntimePID(t *testing.T, pidFile string) int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		raw, err := os.ReadFile(pidFile)
		if err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && pid > 0 {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake runtime never recorded a serve pid at %s", pidFile)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSpawnHeadlessSidecarLifecycleWithRuntime covers explicit runtime launch
// (-launch-runtime=true, F1): the child must reach readiness and serve HTTP even
// when the managed runtime is noisy on stdout and slower than the readiness
// budget.
func TestSpawnHeadlessSidecarLifecycleWithRuntime(t *testing.T) {
	bin := buildTUIBinary(t)
	fakeRuntime, runtimePIDFile := writeNoisySlowRuntime(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sp, err := startHeadlessSidecar(ctx, bin, sidecarFlags{
		addr:          "127.0.0.1:0",
		launchRuntime: true,
		runtimeExe:    fakeRuntime,
		runtimeHost:   "127.0.0.1",
		runtimePort:   freeLocalPort(t),
		appRoot:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("startHeadlessSidecar: %v", err)
	}
	defer func() {
		killSidecarProcessTree(sp.cmd)
		_ = sp.wait()
	}()

	if sp.baseURL == "" {
		t.Fatal("sidecar baseURL is empty")
	}

	resp, err := http.Get(strings.TrimRight(sp.baseURL, "/") + "/g0litellama/v1/health")
	if err != nil {
		t.Fatalf("health GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}

	// The managed runtime lives in its own process group, so only a graceful
	// core shutdown (lifecycle.Close -> closeManagedRunners) can reap it.
	runtimePID := waitForRuntimePID(t, runtimePIDFile)
	sp.shutdown(sidecarShutdownGrace)

	deadline := time.Now().Add(10 * time.Second)
	for processAlive(runtimePID) {
		if time.Now().After(deadline) {
			t.Fatalf("managed runtime pid %d survived TUI shutdown", runtimePID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// freeLocalPort reserves and releases an ephemeral port for the fake runtime's
// (never-served) upstream address.
func freeLocalPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

// TestSidecarContextCancellationReapsChild proves a signal-interrupted TUI (its
// context cancelled by SIGINT/SIGTERM) tears down the spawned core tree.
func TestSidecarContextCancellationReapsChild(t *testing.T) {
	bin := buildTUIBinary(t)

	ctx, cancel := context.WithCancel(context.Background())
	sp, err := startHeadlessSidecar(ctx, bin, sidecarFlags{
		addr:          "127.0.0.1:0",
		launchRuntime: false,
		appRoot:       t.TempDir(),
	})
	if err != nil {
		cancel()
		t.Fatalf("startHeadlessSidecar: %v", err)
	}
	pid := sp.pid

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = sp.cmd.Wait()
	}()

	cancel() // simulate SIGINT/SIGTERM cancelling the TUI context
	killSidecarProcessTree(sp.cmd)
	wg.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("child pid %d survived context cancellation", pid)
		}
	}
}

// TestConfigureSidecarProcessSetsProcessGroup unit-tests the platform kill
// strategy: the child is placed in its own process group so the whole tree can
// be signalled at once.
func TestConfigureSidecarProcessSetsProcessGroup(t *testing.T) {
	t.Parallel()

	cmd := exec.Command("true")
	configureSidecarProcess(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setpgid {
		t.Fatalf("configureSidecarProcess did not set Setpgid: %+v", cmd.SysProcAttr)
	}
}

// TestKillSidecarProcessTreeReapsGroup unit-tests the kill path: a child (and
// its own child) sharing a process group are all terminated.
func TestKillSidecarProcessTreeReapsGroup(t *testing.T) {
	// A shell that forks a long-lived grandchild, then sleeps.
	cmd := exec.Command("sh", "-c", "sleep 300 & sleep 300")
	configureSidecarProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	pid := cmd.Process.Pid

	killSidecarProcessTree(cmd)
	_ = cmd.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("process group leader %d survived kill", pid)
		}
	}
	// The whole group is gone: signalling the negative pgid returns ESRCH.
	if err := syscall.Kill(-pid, 0); err == nil {
		t.Fatalf("process group %d still has members after kill", pid)
	}
}

// startScriptedSidecar wraps an arbitrary shell script in a sidecarProcess so
// the shutdown handshake can be exercised without booting a real core. The
// script must create readyFile once its SIGTERM disposition is installed.
func startScriptedSidecar(t *testing.T, body string) (*sidecarProcess, string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "child.sh")
	markerFile := filepath.Join(dir, "marker")
	readyFile := filepath.Join(dir, "ready")
	body = strings.NewReplacer("{{MARKER}}", markerFile, "{{READY}}", readyFile).Replace(body)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write child script: %v", err)
	}

	cmd := exec.Command("/bin/sh", script)
	configureSidecarProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child script: %v", err)
	}
	sp := &sidecarProcess{cmd: cmd, pid: cmd.Process.Pid, waitDone: make(chan struct{})}
	t.Cleanup(func() {
		killSidecarProcessTree(cmd)
		_ = sp.wait()
	})

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(readyFile); err == nil {
			return sp, markerFile
		}
		if time.Now().After(deadline) {
			t.Fatal("child script never signalled readiness")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestSidecarShutdownSignalsGracefullyFirst proves the polite phase happens
// first: the child observes SIGTERM and exits on its own terms, which is what
// lets the real core run lifecycle.Close -> closeManagedRunners.
func TestSidecarShutdownSignalsGracefullyFirst(t *testing.T) {
	sp, markerFile := startScriptedSidecar(t, `#!/bin/sh
trap 'echo sigterm > "{{MARKER}}"; exit 0' TERM
: > "{{READY}}"
while true; do sleep 0.1; done
`)

	start := time.Now()
	sp.shutdown(10 * time.Second)
	elapsed := time.Since(start)

	if _, err := os.Stat(markerFile); err != nil {
		t.Fatalf("child never handled SIGTERM: %v", err)
	}
	if err := sp.wait(); err != nil {
		t.Fatalf("child did not exit cleanly, so it was killed rather than asked: %v", err)
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("graceful shutdown took %v, so the escalation deadline was reached", elapsed)
	}
	if processAlive(sp.pid) {
		t.Fatalf("child pid %d still alive after shutdown", sp.pid)
	}
}

// TestSidecarShutdownEscalatesWhenSIGTERMIgnored proves the SIGKILL fallback
// fires only after the graceful interval elapses.
func TestSidecarShutdownEscalatesWhenSIGTERMIgnored(t *testing.T) {
	sp, _ := startScriptedSidecar(t, `#!/bin/sh
trap '' TERM
: > "{{READY}}"
while true; do sleep 0.1; done
`)

	const grace = 500 * time.Millisecond
	start := time.Now()
	sp.shutdown(grace)
	elapsed := time.Since(start)

	if elapsed < grace {
		t.Fatalf("escalation fired after %v, before the %v graceful interval", elapsed, grace)
	}
	if err := sp.wait(); err == nil {
		t.Fatal("child exited cleanly, so it was never force-killed")
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(sp.pid) {
		if time.Now().After(deadline) {
			t.Fatalf("child pid %d survived the SIGKILL escalation", sp.pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestAttachModeLeavesRemoteCoreRunning runs the real TUI binary with -connect
// against a core it does not own and proves the remote is untouched on exit.
func TestAttachModeLeavesRemoteCoreRunning(t *testing.T) {
	bin := buildTUIBinary(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	remote, err := startHeadlessSidecar(ctx, bin, sidecarFlags{
		addr:          "127.0.0.1:0",
		launchRuntime: false,
		appRoot:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("start remote core: %v", err)
	}
	defer func() {
		killSidecarProcessTree(remote.cmd)
		_ = remote.wait()
	}()

	// No TTY here, so the attached TUI fails out of tea.Run; the shutdown path
	// it takes on the way out is the one under test.
	attach := exec.CommandContext(ctx, bin, "-connect", remote.baseURL)
	attach.Env = append(os.Environ(), "TERM=dumb")
	_, _ = attach.CombinedOutput()

	if !processAlive(remote.pid) {
		t.Fatalf("attach-mode TUI killed the remote core pid %d", remote.pid)
	}
	resp, err := http.Get(strings.TrimRight(remote.baseURL, "/") + "/g0litellama/v1/health")
	if err != nil {
		t.Fatalf("remote health GET after attach-mode exit: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remote health status after attach-mode exit = %d", resp.StatusCode)
	}
}

// TestSignalSidecarProcessTreeSendsSIGTERM unit-tests the polite platform
// helper: the whole group, not just the leader, must receive SIGTERM.
func TestSignalSidecarProcessTreeSendsSIGTERM(t *testing.T) {
	sp, markerFile := startScriptedSidecar(t, `#!/bin/sh
sh -c 'trap "echo sigterm > \"{{MARKER}}\"; exit 0" TERM; while true; do sleep 0.1; done' &
: > "{{READY}}"
wait
`)

	if err := signalSidecarProcessTree(sp.cmd); err != nil {
		t.Fatalf("signalSidecarProcessTree: %v", err)
	}
	_ = sp.wait()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(markerFile); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("grandchild in the group never received SIGTERM")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// killSidecarProcessTree/configureSidecarProcess are also exercised by the
// spawn lifecycle test above; guard against nil inputs here.
func TestKillSidecarProcessTreeNilSafe(t *testing.T) {
	t.Parallel()
	killSidecarProcessTree(nil)
	killSidecarProcessTree(&exec.Cmd{})
}
