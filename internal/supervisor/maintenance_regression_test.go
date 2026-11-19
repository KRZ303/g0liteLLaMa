package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUpdateRunnerCleanupFailureReplacesHealthMonitorAndPublishes(t *testing.T) {
	t.Parallel()
	if isWindows() {
		t.Skip("symlink-loop cleanup failure requires Unix symlinks")
	}
	runtimeRoot := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink("loop", runtimeRoot); err != nil {
		t.Fatal(err)
	}
	oldProbe := make(chan struct{})
	oldCancelled := make(chan struct{})
	newProbe := make(chan struct{})
	published := make(chan struct{}, 1)
	var oldOnce, newOnce sync.Once
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		RunnerRuntimeDir:     runtimeRoot,
		HealthInterval:       time.Millisecond,
		HealthTimeout:        time.Minute,
		HealthProbe: func(ctx context.Context, upstream string) error {
			if upstream == "http://127.0.0.1:9490" {
				oldOnce.Do(func() { close(oldProbe) })
				<-ctx.Done()
				close(oldCancelled)
			} else {
				if ctx.Err() == nil {
					newOnce.Do(func() { close(newProbe) })
				}
				<-ctx.Done()
			}
			return ctx.Err()
		},
		OnStatusChange: func(snapshot Snapshot) {
			for _, runner := range snapshot.Runners {
				if runner.ModelID == "replacement" && runner.State == StateExternal {
					select {
					case published <- struct{}{}:
					default:
					}
				}
			}
		},
	})
	t.Cleanup(supervisor.Close)
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID: "cleanup-failure", Runtime: RuntimeLiteRT, Role: RoleMain, Backend: BackendCPU,
		Executable: "litert-lm", ModelID: "original", Host: "127.0.0.1", Port: 9490, Launch: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Model a failed managed child whose unavailable endpoint is still monitored.
	supervisor.mu.Lock()
	record := supervisor.runners[id]
	record.snapshot.State = StateUnavailable
	record.healthUnavailable = true
	supervisor.mu.Unlock()
	supervisor.startHealthMonitor(record)
	select {
	case <-oldProbe:
	case <-time.After(time.Second):
		t.Fatal("old monitor did not start")
	}
	launch := false
	err = supervisor.UpdateRunner(id, RunnerPatch{
		Runtime: RuntimeLlamaCPP, Launch: &launch, ModelID: "replacement", Upstream: "http://127.0.0.1:9491",
	})
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || !strings.Contains(err.Error(), "remove LiteRT runner runtime directory") {
		t.Fatalf("update error = %v, want the filesystem cleanup error", err)
	}
	for label, signal := range map[string]<-chan struct{}{
		"old monitor cancellation": oldCancelled,
		"replacement publication":  published,
		"replacement monitor":      newProbe,
	} {
		select {
		case <-signal:
		case <-time.After(time.Second):
			t.Fatalf("missing %s after cleanup failure", label)
		}
	}
	runner, _ := supervisor.Runner(id)
	if runner.Runtime != RuntimeLlamaCPP || runner.ModelID != "replacement" || runner.State != StateExternal || runner.LiteRT != nil {
		t.Fatalf("updated runner = %#v", runner)
	}
	supervisor.mu.RLock()
	monitored := record.healthCancel != nil
	supervisor.mu.RUnlock()
	if !monitored {
		t.Fatal("updated record has no replacement health monitor")
	}
}

func TestSupervisorStopDuringRestartBackoffDoesNotReviveRunner(t *testing.T) {
	t.Parallel()
	waiting := make(chan struct{})
	release := make(chan struct{})
	completed := make(chan struct{})
	var completeOnce sync.Once
	var supervisor *Supervisor
	supervisor = New(Config{
		DisableDefaultLiteRT: true,
		RestartWait: func(ctx context.Context, _ time.Duration) error {
			close(waiting)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		OnStatusChange: func(Snapshot) {
			supervisor.mu.RLock()
			record := supervisor.runners["stopped-backoff"]
			done := record != nil && record.snapshot.RestartAttempts == 1 && !record.restartPending
			supervisor.mu.RUnlock()
			if done {
				completeOnce.Do(func() { close(completed) })
			}
		},
	})
	t.Cleanup(supervisor.Close)
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID: "stopped-backoff", Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU,
		Host: "127.0.0.1", Port: 9492, Launch: true, RestartPolicy: RestartOnFailure,
	})
	if err != nil {
		t.Fatal(err)
	}
	supervisor.mu.Lock()
	record := supervisor.runners[id]
	record.snapshot.State = StateExited
	supervisor.mu.Unlock()
	supervisor.scheduleRestart(record, errors.New("child exited"))
	select {
	case <-waiting:
	case <-time.After(time.Second):
		t.Fatal("scheduled restart did not enter backoff")
	}
	if err := supervisor.StopRunner(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("scheduled restart did not finish after backoff release")
	}
	supervisor.mu.RLock()
	defer supervisor.mu.RUnlock()
	if !record.stopped || record.stopGeneration != 1 || record.snapshot.State != StateStopped || record.snapshot.PID != 0 {
		t.Fatalf("runner revived after stop: %#v", record.snapshot)
	}
	if record.startSeq != 0 || record.cmd != nil || record.healthCancel != nil || record.restartPending {
		t.Fatal("stopped runner restarted a child or health monitor")
	}
}

func TestUpdateRunnerDiscardsCancelledHealthMonitorResult(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	releaseProbe := sync.OnceFunc(func() { close(release) })
	t.Cleanup(releaseProbe)
	done := make(chan struct{})
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		HealthInterval:       time.Hour,
		HealthProbe: func(ctx context.Context, _ string) error {
			close(started)
			<-release
			return ctx.Err()
		},
	})
	t.Cleanup(supervisor.Close)
	id := createExternalHealthRunner(t, supervisor, "updated-health")
	record := supervisor.runners[id]
	supervisor.stopHealthMonitor(record)
	oldContext, oldCancel := context.WithCancel(supervisor.healthContext)
	cancelledBeforeReplacement := make(chan bool, 1)
	supervisor.mu.Lock()
	record.healthCancel = func() {
		cancelledBeforeReplacement <- record.snapshot.Upstream != "http://127.0.0.1:9599"
		oldCancel()
	}
	supervisor.mu.Unlock()
	go func() {
		supervisor.checkRunnerHealth(oldContext, record)
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("old health probe did not start")
	}
	if err := supervisor.UpdateRunner(id, RunnerPatch{Upstream: "http://127.0.0.1:9599", ModelID: "updated"}); err != nil {
		t.Fatal(err)
	}
	if !<-cancelledBeforeReplacement {
		t.Fatal("update exposed the replacement before cancelling the old monitor")
	}
	if oldContext.Err() != context.Canceled {
		t.Fatal("update did not cancel the previous monitor")
	}
	releaseProbe()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled probe did not finish")
	}
	runner, _ := supervisor.Runner(id)
	if runner.HealthFailures != 0 || runner.LastError != "" || !runner.LastHealthCheck.IsZero() || runner.State != StateExternal {
		t.Fatalf("cancelled old monitor changed updated runner health: %#v", runner)
	}
}

func TestHealthProbeTimeoutStillCountsWithActiveMonitor(t *testing.T) {
	t.Parallel()
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		HealthInterval:       time.Hour,
		HealthProbe: func(context.Context, string) error {
			return context.DeadlineExceeded
		},
	})
	t.Cleanup(supervisor.Close)
	id := createExternalHealthRunner(t, supervisor, "probe-timeout")
	supervisor.checkRunnerHealth(context.Background(), supervisor.runners[id])
	runner, _ := supervisor.Runner(id)
	if runner.HealthFailures != 1 || runner.Health != HealthDegraded || runner.LastError != context.DeadlineExceeded.Error() {
		t.Fatalf("active monitor lost the probe failure: %#v", runner)
	}
}
