package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const sidecarReadinessTimeout = 15 * time.Second
const sidecarHealthTimeout = 10 * time.Second

// sidecarShutdownGrace bounds the polite phase of teardown. The core's own
// applicationLifecycle.Close spends up to shutdownTimeout (5s) draining the
// deferred runner start and again on the HTTP server before it even reaches
// closeManagedRunners, so a single 5s window would routinely escalate before
// the managed runtime is released.
const sidecarShutdownGrace = 10 * time.Second

type sidecarFlags struct {
	appRoot        string
	addr           string
	upstream       string
	launchRuntime  bool
	runtimeExe     string
	runtimeHost    string
	runtimePort    int
	modelFile      string
	modelID        string
	importModel    bool
	runtimeVerbose bool
	allowUnsafe    bool
}

type sidecarProcess struct {
	cmd     *exec.Cmd
	baseURL string
	pid     int
	// stderr keeps the tail of the child's stderr so an unexpected exit can be
	// explained after the alt-screen tears down.
	stderr *stderrTail

	waitOnce sync.Once
	waitErr  error
	waitDone chan struct{}
}

// wait reaps the child exactly once. Both the supervision goroutine and the
// shutdown path call it.
func (s *sidecarProcess) wait() error {
	s.waitOnce.Do(func() {
		s.waitErr = s.cmd.Wait()
		close(s.waitDone)
	})
	<-s.waitDone
	return s.waitErr
}

// shutdown ends the owned core, politely first. The managed runtime is a
// grandchild in its own process group, so nothing the TUI signals reaches it
// directly: only the core's signal.NotifyContext -> lifecycle.Close ->
// closeManagedRunners path stops the runtime and flushes the runner registry.
// Force-killing the core therefore orphans a multi-GB runtime, so SIGKILL is
// reserved for a core that ignores the graceful signal.
func (s *sidecarProcess) shutdown(graceful time.Duration) {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return
	}

	// wait is sync.Once-guarded, so racing the supervision goroutine that also
	// reaps the child is safe.
	done := make(chan struct{})
	go func() {
		_ = s.wait()
		close(done)
	}()

	if err := signalSidecarProcessTree(s.cmd); err != nil {
		killSidecarProcessTree(s.cmd)
		<-done
		return
	}

	timer := time.NewTimer(graceful)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		killSidecarProcessTree(s.cmd)
		<-done
	}
}

// taskkillTreeArgs builds the Windows tree-kill argv. It lives outside the
// windows-only file so the argv contract stays testable on every platform.
func taskkillTreeArgs(pid int) []string {
	return []string{"/T", "/F", "/PID", strconv.Itoa(pid)}
}

// diagnostics returns the captured stderr tail of the child.
func (s *sidecarProcess) diagnostics() string {
	if s == nil || s.stderr == nil {
		return ""
	}
	return s.stderr.String()
}

const stderrTailLines = 20

// stderrTail keeps the last stderr lines written by the child while still
// passing everything through to the parent's stderr.
type stderrTail struct {
	mu      sync.Mutex
	partial string
	lines   []string
}

func (t *stderrTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.partial += string(p)
	for {
		idx := strings.IndexByte(t.partial, '\n')
		if idx < 0 {
			break
		}
		t.appendLine(t.partial[:idx])
		t.partial = t.partial[idx+1:]
	}
	return len(p), nil
}

func (t *stderrTail) appendLine(line string) {
	line = strings.TrimRight(line, "\r")
	if strings.TrimSpace(line) == "" {
		return
	}
	t.lines = append(t.lines, line)
	if len(t.lines) > stderrTailLines {
		t.lines = t.lines[len(t.lines)-stderrTailLines:]
	}
}

func (t *stderrTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := append([]string(nil), t.lines...)
	if trailing := strings.TrimSpace(t.partial); trailing != "" {
		lines = append(lines, trailing)
	}
	return strings.Join(lines, "\n")
}

type sidecarReadiness struct {
	ProtocolVersion int    `json:"protocolVersion"`
	PID             int    `json:"pid"`
	BaseURL         string `json:"baseURL"`
	Capability      string `json:"capability,omitempty"`
}

const sidecarProtocolVersion = 1

func startHeadlessSidecar(ctx context.Context, executable string, flags sidecarFlags) (*sidecarProcess, error) {
	args := buildSidecarArgs(flags)
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = append(os.Environ(), "G0LITELLAMA_TUI_SIDECAR=1")
	tail := &stderrTail{}
	cmd.Stderr = io.MultiWriter(os.Stderr, tail)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("sidecar stdout pipe: %w", err)
	}

	configureSidecarProcess(cmd)

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start sidecar: %w", err)
	}

	sp := &sidecarProcess{
		cmd:      cmd,
		pid:      cmd.Process.Pid,
		stderr:   tail,
		waitDone: make(chan struct{}),
	}

	readinessCtx, cancel := context.WithTimeout(ctx, sidecarReadinessTimeout)
	defer cancel()

	sp.baseURL, err = readSidecarReadiness(readinessCtx, stdout)
	if err != nil {
		killSidecarProcessTree(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("sidecar readiness: %w", err)
	}

	go drainSidecarStdout(stdout)

	if err := waitForSidecarHealth(ctx, sp.baseURL, sidecarHealthTimeout); err != nil {
		killSidecarProcessTree(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("sidecar health: %w", err)
	}

	return sp, nil
}

func buildSidecarArgs(flags sidecarFlags) []string {
	args := []string{
		"-headless",
		"-addr", flags.addr,
	}
	if flags.appRoot != "" {
		args = append(args, "-app-root", flags.appRoot)
	}
	if flags.upstream != "" {
		args = append(args, "-upstream", flags.upstream)
	}
	if !flags.launchRuntime {
		args = append(args, "-launch-runtime=false")
	}
	if flags.runtimeExe != "" {
		args = append(args, "-runtime-exe", flags.runtimeExe)
	}
	if flags.runtimeHost != "" {
		args = append(args, "-runtime-host", flags.runtimeHost)
	}
	if flags.runtimePort != 0 {
		args = append(args, "-runtime-port", strconv.Itoa(flags.runtimePort))
	}
	if flags.modelFile != "" {
		args = append(args, "-model-file", flags.modelFile)
	}
	if flags.modelID != "" {
		args = append(args, "-model-id", flags.modelID)
	}
	if !flags.importModel {
		args = append(args, "-import-model=false")
	}
	if flags.runtimeVerbose {
		args = append(args, "-runtime-verbose")
	}
	if flags.allowUnsafe {
		args = append(args, "-allow-unsafe-bind")
	}
	return args
}

func readSidecarReadiness(ctx context.Context, r io.Reader) (string, error) {
	type result struct {
		baseURL string
		err     error
	}
	ch := make(chan result, 1)

	go func() {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 256), 4<<10)
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				ch <- result{err: fmt.Errorf("read readiness line: %w", err)}
			} else {
				ch <- result{err: fmt.Errorf("sidecar exited before emitting readiness")}
			}
			return
		}
		line := strings.TrimSpace(scanner.Text())
		var ready sidecarReadiness
		if err := json.Unmarshal([]byte(line), &ready); err != nil {
			ch <- result{err: fmt.Errorf("parse readiness JSON: %w", err)}
			return
		}
		if ready.ProtocolVersion != sidecarProtocolVersion {
			ch <- result{err: fmt.Errorf("unsupported readiness protocol version %d", ready.ProtocolVersion)}
			return
		}
		if ready.BaseURL == "" {
			ch <- result{err: fmt.Errorf("readiness record missing base URL")}
			return
		}
		ch <- result{baseURL: ready.BaseURL}
	}()

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("sidecar readiness timed out after %v", sidecarReadinessTimeout)
	case res := <-ch:
		return res.baseURL, res.err
	}
}

func waitForSidecarHealth(ctx context.Context, baseURL string, timeout time.Duration) error {
	healthURL := strings.TrimRight(baseURL, "/") + "/g0litellama/v1/health"
	deadline := time.Now().Add(timeout)
	pollInterval := 50 * time.Millisecond

	for {
		if time.Now().After(deadline) {
			return fmt.Errorf("sidecar health check timed out after %v at %s", timeout, healthURL)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
		if err != nil {
			return fmt.Errorf("create health request: %w", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pollInterval):
				pollInterval = min(pollInterval*2, 2*time.Second)
				continue
			}
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
			pollInterval = min(pollInterval*2, 2*time.Second)
		}
	}
}

func validateConnectTarget(ctx context.Context, connectURL string) error {
	connectURL = strings.TrimRight(connectURL, "/")
	healthURL := connectURL + "/g0litellama/v1/health"

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return fmt.Errorf("create health request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("connect target %s is unreachable: %w", connectURL, err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("connect target %s returned status %d", connectURL, resp.StatusCode)
	}
	return nil
}

func drainSidecarStdout(r io.Reader) {
	_, _ = io.Copy(io.Discard, r)
}
