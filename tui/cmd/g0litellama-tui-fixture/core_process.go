package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	coreReadinessTimeout = 20 * time.Second
	coreHealthTimeout    = 20 * time.Second
	coreShutdownGrace    = 5 * time.Second
)

// coreReadinessProtocolVersion matches the shipped sidecar handshake so the
// fixture exercises the same startup contract.
const coreReadinessProtocolVersion = 1

type coreReadiness struct {
	ProtocolVersion int    `json:"protocolVersion"`
	PID             int    `json:"pid"`
	BaseURL         string `json:"baseURL"`
}

// writeCoreReadiness emits the one readiness line the TUI half parses.
func writeCoreReadiness(w io.Writer, baseURL string) error {
	payload, err := json.Marshal(coreReadiness{
		ProtocolVersion: coreReadinessProtocolVersion,
		PID:             os.Getpid(),
		BaseURL:         baseURL,
	})
	if err != nil {
		return fmt.Errorf("marshal readiness: %w", err)
	}
	if _, err := fmt.Fprintf(w, "%s\n", payload); err != nil {
		return fmt.Errorf("write readiness: %w", err)
	}
	return nil
}

// coreReadyFileEnv names an optional file the core writes its readiness record
// to, in addition to stdout. A rendered spec uses it to learn the pid of a core
// the TUI owns, whose stdout the spec cannot see.
const coreReadyFileEnv = "G0LITELLAMA_TUI_FIXTURE_READY_FILE"

// publishCoreReadinessFile writes the readiness record to path, atomically so a
// spec polling for the file never reads a partial line. An empty path is a
// no-op.
func publishCoreReadinessFile(path string, baseURL string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	var buf bytes.Buffer
	if err := writeCoreReadiness(&buf, baseURL); err != nil {
		return err
	}
	temp := path + ".partial"
	if err := os.WriteFile(temp, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write readiness file: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		return fmt.Errorf("publish readiness file: %w", err)
	}
	return nil
}

// readCoreReadiness parses the child's first stdout line.
func readCoreReadiness(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 256), 4<<10)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", fmt.Errorf("read readiness line: %w", err)
		}
		return "", fmt.Errorf("core exited before emitting readiness")
	}
	var ready coreReadiness
	if err := json.Unmarshal([]byte(strings.TrimSpace(scanner.Text())), &ready); err != nil {
		return "", fmt.Errorf("parse readiness JSON: %w", err)
	}
	if ready.ProtocolVersion != coreReadinessProtocolVersion {
		return "", fmt.Errorf("unsupported readiness protocol version %d", ready.ProtocolVersion)
	}
	if ready.BaseURL == "" {
		return "", fmt.Errorf("readiness record missing base URL")
	}
	return ready.BaseURL, nil
}

// coreArgs is the argv the TUI half uses to re-exec itself as the core.
func coreArgs() []string {
	return []string{"-headless", "-addr", "127.0.0.1:0"}
}

// coreProcess is the fixture's owned core child.
type coreProcess struct {
	cmd     *exec.Cmd
	baseURL string
	pid     int

	waitOnce sync.Once
	waitErr  error
	waitDone chan struct{}
}

func startCoreProcess(ctx context.Context, executable string) (*coreProcess, error) {
	cmd := exec.Command(executable, coreArgs()...)
	cmd.Env = os.Environ()
	cmd.Stderr = os.Stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("core stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start core: %w", err)
	}

	core := &coreProcess{cmd: cmd, pid: cmd.Process.Pid, waitDone: make(chan struct{})}

	type result struct {
		baseURL string
		err     error
	}
	ready := make(chan result, 1)
	go func() {
		baseURL, err := readCoreReadiness(stdout)
		ready <- result{baseURL: baseURL, err: err}
	}()

	timer := time.NewTimer(coreReadinessTimeout)
	defer timer.Stop()
	select {
	case res := <-ready:
		if res.err != nil {
			core.kill()
			return nil, fmt.Errorf("core readiness: %w", res.err)
		}
		core.baseURL = strings.TrimRight(res.baseURL, "/")
	case <-timer.C:
		core.kill()
		return nil, fmt.Errorf("core readiness timed out after %v", coreReadinessTimeout)
	case <-ctx.Done():
		core.kill()
		return nil, ctx.Err()
	}

	go func() { _, _ = io.Copy(io.Discard, stdout) }()

	if err := waitForCoreHealth(ctx, core.baseURL, coreHealthTimeout); err != nil {
		core.kill()
		return nil, fmt.Errorf("core health: %w", err)
	}
	return core, nil
}

// wait reaps the child exactly once.
func (c *coreProcess) wait() error {
	c.waitOnce.Do(func() {
		c.waitErr = c.cmd.Wait()
		close(c.waitDone)
	})
	<-c.waitDone
	return c.waitErr
}

func (c *coreProcess) kill() {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return
	}
	_ = c.cmd.Process.Kill()
	_ = c.wait()
}

// shutdown ends the owned core politely, then forcibly. A nil receiver is the
// attached (--connect) case: the harness-owned core is never signalled.
func (c *coreProcess) shutdown(graceful time.Duration) {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return
	}

	done := make(chan struct{})
	go func() {
		_ = c.wait()
		close(done)
	}()

	if err := c.cmd.Process.Signal(os.Interrupt); err != nil {
		c.kill()
		<-done
		return
	}

	timer := time.NewTimer(graceful)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = c.cmd.Process.Kill()
		<-done
	}
}

// waitForCoreHealth polls the core's health route until it answers 200.
func waitForCoreHealth(ctx context.Context, baseURL string, timeout time.Duration) error {
	healthURL := strings.TrimRight(baseURL, "/") + "/g0litellama/v1/health"
	deadline := time.Now().Add(timeout)
	pollInterval := 25 * time.Millisecond

	for {
		if time.Now().After(deadline) {
			return fmt.Errorf("health check timed out after %v at %s", timeout, healthURL)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
		if err != nil {
			return fmt.Errorf("create health request: %w", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
			pollInterval = min(pollInterval*2, 500*time.Millisecond)
		}
	}
}
