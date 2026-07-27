package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRestartBudgetResetsAfterSustainedHealth(t *testing.T) {
	t.Parallel()

	var clock sync.Mutex
	now := time.Date(2026, time.July, 26, 9, 0, 0, 0, time.UTC)
	var probeErr error = errors.New("upstream unavailable")
	readNow := func() time.Time {
		clock.Lock()
		defer clock.Unlock()
		return now
	}
	advance := func(delta time.Duration) {
		clock.Lock()
		now = now.Add(delta)
		clock.Unlock()
	}
	setProbeErr := func(err error) {
		clock.Lock()
		probeErr = err
		clock.Unlock()
	}

	restartFailure := errors.New("restart failed")
	supervisor := New(Config{
		DisableDefaultLiteRT:   true,
		HealthInterval:         time.Hour,
		HealthTimeout:          time.Minute,
		HealthFailureThreshold: 2,
		RestartMaxAttempts:     2,
		Now:                    readNow,
		HealthProbe: func(context.Context, string) error {
			clock.Lock()
			defer clock.Unlock()
			return probeErr
		},
		RestartWait: func(context.Context, time.Duration) error { return restartFailure },
	})
	t.Cleanup(supervisor.Close)

	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:            "budget-runner",
		Runtime:       RuntimeLlamaCPP,
		Role:          RoleMain,
		Backend:       BackendCPU,
		Host:          "127.0.0.1",
		Port:          9481,
		Launch:        true,
		RestartPolicy: RestartOnFailure,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	record := supervisor.runners[id]

	supervisor.scheduleRestart(record, restartFailure)
	waitForRunnerSnapshot(t, supervisor, id, "restart budget exhausted", func(runner RunnerSnapshot) bool {
		return runner.RestartAttempts == 2 && strings.Contains(runner.Detail, "exhausted")
	})

	setProbeErr(nil)
	supervisor.checkRunnerHealth(context.Background(), record)
	runner, _ := supervisor.Runner(id)
	if runner.Health != HealthHealthy {
		t.Fatalf("runner after first healthy probe = %#v, want healthy", runner)
	}
	if runner.RestartAttempts != 2 {
		t.Fatalf("restart attempts after one healthy probe = %d, want the budget still spent", runner.RestartAttempts)
	}

	advance(2 * time.Hour)
	supervisor.checkRunnerHealth(context.Background(), record)
	runner, _ = supervisor.Runner(id)
	if runner.RestartAttempts != 0 {
		t.Fatalf("restart attempts after sustained health = %d, want 0", runner.RestartAttempts)
	}

	supervisor.scheduleRestart(record, restartFailure)
	waitForRunnerSnapshot(t, supervisor, id, "restart budget spent again", func(runner RunnerSnapshot) bool {
		return runner.RestartAttempts == 2 && strings.Contains(runner.Detail, "exhausted")
	})
}

func TestRestoreRegistryStopsPreviousChildAndHealthMonitor(t *testing.T) {
	if isWindows() {
		t.Skip("managed child assertions are unix-specific")
	}

	exe, _ := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}

	probeStarted := make(chan struct{})
	probeStopped := make(chan struct{})
	var startOnce, stopOnce sync.Once
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		HealthInterval:       10 * time.Millisecond,
		HealthTimeout:        time.Minute,
		HealthProbe: func(ctx context.Context, _ string) error {
			startOnce.Do(func() { close(probeStarted) })
			<-ctx.Done()
			stopOnce.Do(func() { close(probeStopped) })
			return ctx.Err()
		},
	})
	t.Cleanup(supervisor.Close)

	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "restore-victim",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "restore-victim-model",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), id); err != nil {
		t.Fatalf("start managed runner: %v", err)
	}
	runner, ok := supervisor.Runner(id)
	if !ok || runner.PID == 0 {
		t.Fatalf("started runner = %#v, present=%t", runner, ok)
	}
	childPID := runner.PID
	t.Cleanup(func() { killProcess(childPID) })

	select {
	case <-probeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("health monitor never probed the restored runner")
	}

	before := runtime.NumGoroutine()
	if issues := supervisor.RestoreRegistry(RunnerRegistry{Version: RunnerRegistryVersion}); len(issues) != 0 {
		t.Fatalf("restore issues = %#v", issues)
	}

	select {
	case <-probeStopped:
	case <-time.After(2 * time.Second):
		t.Fatal("registry restore left the health monitor running")
	}
	waitForProcessExit(t, childPID)

	deadline := time.Now().Add(3 * time.Second)
	for {
		if runtime.NumGoroutine() <= before-2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutines after restore = %d, want at most %d", runtime.NumGoroutine(), before-2)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStartRunnerAfterCloseIsRejectedWithoutSpawningChild(t *testing.T) {
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	exe, argsFile := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "closed-supervisor-runner",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "closed-model",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}

	supervisor.Close()
	supervisor.Close()

	startErr := supervisor.StartRunner(context.Background(), id)
	if startErr == nil || !strings.Contains(startErr.Error(), "shutting down") {
		t.Fatalf("start after close = %v, want a shutdown rejection", startErr)
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Fatal("start after close spawned a runner process")
	}
}

func TestStartRunnerRacingCloseLeavesNoChildBehindTheShutdownSnapshot(t *testing.T) {
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	delays := []time.Duration{0, 5 * time.Millisecond, 20 * time.Millisecond, 60 * time.Millisecond}
	for index, delay := range delays {
		exe, pidFile := writeLlamaPIDHelper(t)
		modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
		if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
			t.Fatalf("write model: %v", err)
		}
		supervisor := New(Config{DisableDefaultLiteRT: true})
		spec := RunnerSpec{
			ID:         fmt.Sprintf("race-runner-%d", index),
			Runtime:    RuntimeLlamaCPP,
			Role:       RoleMain,
			Backend:    BackendCPU,
			Executable: exe,
			ModelPath:  modelPath,
			ModelID:    "race-model",
			Host:       "127.0.0.1",
			Port:       freeLocalPort(t),
			Launch:     true,
		}

		startErr := make(chan error, 1)
		go func() {
			id, err := supervisor.CreateRunner(spec)
			if err != nil {
				startErr <- err
				return
			}
			startErr <- supervisor.StartRunner(context.Background(), id)
		}()
		time.Sleep(delay)

		// Mirror the real teardown in cmd/g0litellama: close the supervisor,
		// snapshot what it owns, then close every runner that snapshot names.
		supervisor.Close()
		snapshot := supervisor.Snapshot()
		err := <-startErr
		if err != nil && !strings.Contains(err.Error(), "shutting down") {
			t.Fatalf("racing start %d = %v, want nil or a shutdown rejection", index, err)
		}
		for _, owned := range snapshot.Runners {
			if _, closeErr := supervisor.CloseRunner(context.Background(), owned.ID); closeErr != nil {
				t.Fatalf("close owned runner %q: %v", owned.ID, closeErr)
			}
		}
		for _, pid := range readHelperPIDs(t, pidFile) {
			waitForProcessExit(t, pid)
		}
	}
}

func TestStopStartedProcessKeepsReapingWhenFirstKillIsLost(t *testing.T) {
	if isWindows() {
		t.Skip("shell helper is unix-specific")
	}

	oldInterrupt := interruptStartedProcess
	oldKill := killStartedProcess
	oldGrace := stopGracePeriod
	oldPostKill := stopPostKillWait
	t.Cleanup(func() {
		interruptStartedProcess = oldInterrupt
		killStartedProcess = oldKill
		stopGracePeriod = oldGrace
		stopPostKillWait = oldPostKill
	})
	var kills atomic.Int64
	interruptStartedProcess = func(*exec.Cmd) {}
	killStartedProcess = func(cmd *exec.Cmd) {
		if kills.Add(1) == 1 {
			// Simulate a kill that never reaches the child.
			return
		}
		oldKill(cmd)
	}
	stopGracePeriod = 10 * time.Millisecond
	stopPostKillWait = 50 * time.Millisecond

	exe, _ := writeLlamaHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(supervisor.Close)
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "wedge-runner",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "wedge-model",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), id); err != nil {
		t.Fatalf("start managed runner: %v", err)
	}
	runner, _ := supervisor.Runner(id)
	t.Cleanup(func() { killProcess(runner.PID) })

	if err := supervisor.StopRunner(context.Background(), id); err == nil {
		t.Fatal("stop error = nil, want a post-kill timeout")
	} else if !strings.Contains(err.Error(), "did not exit after kill") {
		t.Fatalf("stop error = %v, want a post-kill timeout", err)
	}

	waitForRunnerSnapshot(t, supervisor, id, "record converged after the lost kill", func(runner RunnerSnapshot) bool {
		return runner.PID == 0
	})
	if err := supervisor.StartRunner(context.Background(), id); err != nil {
		t.Fatalf("restart after the lost kill: %v", err)
	}
	restarted, _ := supervisor.Runner(id)
	t.Cleanup(func() { killProcess(restarted.PID) })
	if _, err := supervisor.CloseRunner(context.Background(), id); err != nil {
		t.Fatalf("close restarted runner: %v", err)
	}
}

func TestSelfExitingRunnerIssuesNoProcessGroupKillAfterReap(t *testing.T) {
	if isWindows() {
		t.Skip("process group assertions are unix-specific")
	}

	exe, childPIDFile := writeLlamaOrphanChildHelper(t)
	modelPath := filepath.Join(t.TempDir(), "gemma.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	supervisor := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(supervisor.Close)
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:         "self-exit-runner",
		Runtime:    RuntimeLlamaCPP,
		Role:       RoleMain,
		Backend:    BackendCPU,
		Executable: exe,
		ModelPath:  modelPath,
		ModelID:    "self-exit-model",
		Host:       "127.0.0.1",
		Port:       freeLocalPort(t),
		Launch:     true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	if err := supervisor.StartRunner(context.Background(), id); err != nil {
		t.Fatalf("start managed runner: %v", err)
	}
	childPID := readPIDFile(t, childPIDFile)
	t.Cleanup(func() { killProcess(childPID) })
	runner, _ := supervisor.Runner(id)
	leaderPID := runner.PID

	// Kill only the group leader. The supervisor reaps it through wait(); once
	// reaped its pid may be recycled, so nothing may signal -leaderPID after.
	killProcess(leaderPID)
	waitForProcessExit(t, leaderPID)
	waitForRunnerSnapshot(t, supervisor, id, "runner reaped after leader exit", func(runner RunnerSnapshot) bool {
		return runner.PID == 0
	})

	time.Sleep(200 * time.Millisecond)
	if !processExists(childPID) {
		t.Fatal("process group was signalled after the leader was reaped")
	}
}

func waitForRunnerSnapshot(
	t *testing.T,
	supervisor *Supervisor,
	id string,
	want string,
	match func(RunnerSnapshot) bool,
) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	var last RunnerSnapshot
	for time.Now().Before(deadline) {
		runner, ok := supervisor.Runner(id)
		if ok {
			last = runner
			if match(runner) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("runner %q never reached %s: %#v", id, want, last)
}

// writeLlamaOrphanChildHelper spawns a detached shell alongside the runner in the
// same process group. Unlike the Go test grandchild it survives its parent, so a
// test can observe whether anything signals the group after the leader is reaped.
func writeLlamaOrphanChildHelper(t *testing.T) (string, string) {
	t.Helper()

	exe, _ := writeLlamaHelper(t)
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read helper: %v", err)
	}
	spawn := "if [ \"$1\" != \"--version\" ]; then\n" +
		"sh -c 'trap \"\" INT TERM; while :; do sleep 1; done' >/dev/null 2>&1 &\n" +
		"printf '%s\\n' \"$!\" > " + shellQuote(pidFile) + "\n" +
		"fi\n"
	script := strings.Replace(
		string(data),
		"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=",
		spawn+"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=",
		1,
	)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return exe, pidFile
}

// writeLlamaPIDHelper records the pid of every helper process the supervisor
// spawns so a test can prove no child outlived the shutdown snapshot.
func writeLlamaPIDHelper(t *testing.T) (string, string) {
	t.Helper()

	exe, _ := writeLlamaHelper(t)
	pidFile := filepath.Join(t.TempDir(), "pids.txt")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read helper: %v", err)
	}
	script := strings.Replace(
		string(data),
		"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=",
		"if [ \"$1\" != \"--version\" ]; then printf '%s\\n' \"$$\" >> "+shellQuote(pidFile)+"; fi\n"+
			"SUPERVISOR_LLAMA_HELPER=1 ARGS_FILE=",
		1,
	)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}
	return exe, pidFile
}

func readHelperPIDs(t *testing.T, path string) []int {
	t.Helper()

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("read helper pids: %v", err)
	}
	pids := make([]int, 0, 2)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pid, err := strconv.Atoi(line)
		if err != nil {
			t.Fatalf("parse helper pid %q: %v", line, err)
		}
		pids = append(pids, pid)
	}
	return pids
}
