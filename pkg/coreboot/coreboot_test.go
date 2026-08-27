package coreboot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// readinessBudget mirrors the parent's sidecarReadinessTimeout
// (tui/cmd/g0litellama-tui/sidecar.go). Readiness must land well inside it even
// when the managed runtime takes minutes to load.
const readinessBudget = 5 * time.Second

// syncBuffer is a concurrency-safe io.Writer, so the readiness writer inside
// RunHeadless and the assertions in the test can share one buffer under -race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// writeNoisySlowRuntime creates a fake litert-lm that prints junk on stdout and
// stderr and then sleeps far past the readiness budget without ever serving —
// the worst case for a boot sequence that gates readiness on model load.
func writeNoisySlowRuntime(t *testing.T, dir string, startedMarker string) string {
	t.Helper()
	script := filepath.Join(dir, "fake-litert-lm")
	body := fmt.Sprintf(`#!/bin/sh
echo "fake litert-lm: noisy stdout line 1 args=$*"
echo "fake litert-lm: noisy stderr line 1" >&2
echo "fake litert-lm: {\"not\":\"readiness\"}"
if [ "$1" = "serve" ]; then
  : > %q
  sleep 120
fi
`, startedMarker)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake runtime: %v", err)
	}
	return script
}

// freePort reserves and releases an ephemeral port so the fake runtime's
// (never-served) upstream address does not collide with anything real.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

// waitForLine polls buf until it holds a complete line or the deadline passes.
func waitForLine(buf *syncBuffer, timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if text := buf.String(); strings.Contains(text, "\n") {
			return text, true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return buf.String(), false
}

// TestRunHeadlessEmitsReadinessBeforeRuntimeStart covers finding F1: readiness
// must be written before the managed runtime is started, and stdout must carry
// nothing but the readiness record when EmitReadiness is set.
func TestRunHeadlessEmitsReadinessBeforeRuntimeStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake runtime script is POSIX-shell only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	runtimeDir := t.TempDir()
	startedMarker := filepath.Join(runtimeDir, "runtime-started")
	fakeRuntime := writeNoisySlowRuntime(t, runtimeDir, startedMarker)

	stdout := &syncBuffer{}
	cfg := Config{
		Addr:          "127.0.0.1:0",
		AppRoot:       t.TempDir(),
		LaunchRuntime: true,
		RuntimeExe:    fakeRuntime,
		RuntimeHost:   "127.0.0.1",
		RuntimePort:   freePort(t),
		EmitReadiness: true,
		Stdout:        stdout,
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunHeadless(ctx, cfg)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			t.Error("RunHeadless did not return after context cancellation")
		}
	})

	text, ok := waitForLine(stdout, readinessBudget)
	if !ok {
		t.Fatalf("no readiness line on stdout within %v; stdout=%q", readinessBudget, text)
	}

	var ready struct {
		ProtocolVersion int    `json:"protocolVersion"`
		PID             int    `json:"pid"`
		BaseURL         string `json:"baseURL"`
	}
	line, rest, _ := strings.Cut(text, "\n")
	if err := json.Unmarshal([]byte(line), &ready); err != nil {
		t.Fatalf("readiness line is not valid JSON: %v; line=%q", err, line)
	}
	if ready.ProtocolVersion != ReadinessProtocolVersion {
		t.Fatalf("readiness protocolVersion = %d, want %d", ready.ProtocolVersion, ReadinessProtocolVersion)
	}
	if ready.PID != os.Getpid() {
		t.Fatalf("readiness pid = %d, want %d", ready.PID, os.Getpid())
	}
	if ready.BaseURL == "" {
		t.Fatal("readiness record has no baseURL")
	}
	if strings.TrimSpace(rest) != "" {
		t.Fatalf("stdout carried more than the readiness record: %q", rest)
	}

	// Readiness landed while the fake runtime is still starting: the script
	// never serves, so a boot that gated readiness on StartRunner could not have
	// reached this point.
	if _, err := os.Stat(startedMarker); err == nil {
		t.Log("fake runtime serve process is up but not serving, as designed")
	}

	resp, err := http.Get(strings.TrimRight(ready.BaseURL, "/") + "/g0litellama/v1/health")
	if err != nil {
		t.Fatalf("health GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}

	// Give the managed runtime time to emit its noise, then prove stdout is
	// still byte-clean: the runtime tee must not share the readiness pipe.
	time.Sleep(500 * time.Millisecond)
	after := stdout.String()
	if strings.TrimSpace(strings.TrimPrefix(after, line)) != "" {
		t.Fatalf("runtime output leaked onto the readiness pipe: %q", after)
	}
}
