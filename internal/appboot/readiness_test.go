package appboot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// bootReadinessBudget mirrors the parent's sidecarReadinessTimeout
// (tui/cmd/g0litellama-tui/sidecar.go). Readiness must land well inside it even
// when the managed runtime takes minutes to load.
const bootReadinessBudget = 5 * time.Second

// bootSyncBuffer is a concurrency-safe io.Writer so a draining goroutine and
// the assertions can share one buffer under -race.
type bootSyncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *bootSyncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *bootSyncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureProcessStdout replaces os.Stdout with a pipe for the duration of the
// test and returns a buffer that receives everything written to it. The boot
// sequence wires the managed-runtime tee and the readiness record to the real
// process stdout, so only a real swap proves that wiring.
func captureProcessStdout(t *testing.T) *bootSyncBuffer {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	previous := os.Stdout
	os.Stdout = writer

	captured := &bootSyncBuffer{}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(captured, reader)
	}()
	t.Cleanup(func() {
		os.Stdout = previous
		_ = writer.Close()
		<-drained
		_ = reader.Close()
	})
	return captured
}

// writeNoisyStalledRuntime creates a fake litert-lm that prints junk on stdout
// and stderr and then sleeps far past the readiness budget without ever
// serving — the worst case for a boot sequence that gates readiness on model
// load.
func writeNoisyStalledRuntime(t *testing.T, dir string) string {
	t.Helper()
	script := filepath.Join(dir, "fake-litert-lm")
	body := `#!/bin/sh
echo "fake litert-lm: noisy stdout line args=$*"
echo "fake litert-lm: noisy stderr line" >&2
echo "fake litert-lm: {\"not\":\"readiness\"}"
if [ "$1" = "serve" ]; then
  sleep 120
fi
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake runtime: %v", err)
	}
	return script
}

// reserveEphemeralPort reserves and releases a port so the fake runtime's
// (never-served) upstream address does not collide with anything real.
func reserveEphemeralPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func bootStalledRuntimeConfig(t *testing.T, emitReadiness bool) Config {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return Config{
		Mode:               ModeHeadless,
		Addr:               "127.0.0.1:0",
		AppRoot:            t.TempDir(),
		AllowEphemeralPort: true,
		LaunchRuntime:      true,
		RuntimeExe:         writeNoisyStalledRuntime(t, t.TempDir()),
		RuntimeHost:        "127.0.0.1",
		RuntimePort:        reserveEphemeralPort(t),
		EmitReadiness:      emitReadiness,
		ReadinessWriter:    os.Stdout,
	}
}

// startBoot runs the shared boot in the background and cancels it on cleanup.
func startBoot(t *testing.T, cfg Config) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Boot(ctx, cfg)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			t.Error("Boot did not return after context cancellation")
		}
	})
}

func waitForStdoutLine(captured *bootSyncBuffer, timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if text := captured.String(); strings.Contains(text, "\n") {
			return text, true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return captured.String(), false
}

// TestBootReadinessPathKeepsStdoutForTheReadinessRecord covers finding F1 on the
// shared boot: when a parent waits on readiness, the record is written before
// the managed runtime is started and stdout carries nothing else.
func TestBootReadinessPathKeepsStdoutForTheReadinessRecord(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake runtime script is POSIX-shell only")
	}

	captured := captureProcessStdout(t)
	startBoot(t, bootStalledRuntimeConfig(t, true))

	text, ok := waitForStdoutLine(captured, bootReadinessBudget)
	if !ok {
		t.Fatalf("no readiness line on stdout within %v; stdout=%q", bootReadinessBudget, text)
	}
	line, rest, _ := strings.Cut(text, "\n")
	var ready desktopReadiness
	if err := json.Unmarshal([]byte(line), &ready); err != nil {
		t.Fatalf("readiness line is not valid JSON: %v; line=%q", err, line)
	}
	if ready.ProtocolVersion != ReadinessProtocolVersion {
		t.Fatalf("readiness protocolVersion = %d, want %d", ready.ProtocolVersion, ReadinessProtocolVersion)
	}
	if ready.PID != os.Getpid() || ready.BaseURL == "" {
		t.Fatalf("readiness record = %#v", ready)
	}
	if strings.TrimSpace(rest) != "" {
		t.Fatalf("stdout carried more than the readiness record: %q", rest)
	}

	// Give the managed runtime time to emit its noise, then prove stdout is
	// still byte-clean: the runtime tee must not share the readiness pipe.
	time.Sleep(500 * time.Millisecond)
	after := captured.String()
	if strings.TrimSpace(strings.TrimPrefix(after, line)) != "" {
		t.Fatalf("runtime output leaked onto the readiness pipe: %q", after)
	}
}

// TestBootForegroundPathTeesRuntimeOutputToStdout is the other half of F1: with
// no readiness protocol in play, managed-runtime output still belongs on the
// terminal's stdout. Real-runtime smoke tests read that stream.
func TestBootForegroundPathTeesRuntimeOutputToStdout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake runtime script is POSIX-shell only")
	}

	captured := captureProcessStdout(t)
	startBoot(t, bootStalledRuntimeConfig(t, false))

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(captured.String(), "noisy stdout line") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("runtime stdout was not teed to process stdout; stdout=%q", captured.String())
}
