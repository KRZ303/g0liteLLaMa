package supervisor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHealthFailureThresholdAndRecoveryPreserveSelectedRoute(t *testing.T) {
	t.Parallel()

	probeResults := []error{errors.New("temporary upstream error"), errors.New("still unavailable"), nil}
	now := time.Date(2026, time.July, 10, 5, 5, 0, 0, time.UTC)
	supervisor := New(Config{
		DisableDefaultLiteRT:   true,
		HealthInterval:         time.Hour,
		HealthFailureThreshold: 2,
		Now:                    func() time.Time { return now },
		HealthProbe: func(context.Context, string) error {
			result := probeResults[0]
			probeResults = probeResults[1:]
			return result
		},
	})
	t.Cleanup(supervisor.Close)

	healthID := createExternalHealthRunner(t, supervisor, "health-runner")
	replacementID := createExternalHealthRunner(t, supervisor, "selected-runner")
	record := supervisor.runners[healthID]

	supervisor.checkRunnerHealth(context.Background(), record)
	runner, ok := supervisor.Runner(healthID)
	if !ok {
		t.Fatal("health runner missing after transient failure")
	}
	if runner.State != StateExternal || runner.Health != HealthDegraded || runner.HealthFailures != 1 {
		t.Fatalf("transient health snapshot = %#v", runner)
	}
	if runner.LastHealthCheck != now || !strings.Contains(runner.LastError, "temporary") {
		t.Fatalf("transient health evidence = %#v", runner)
	}
	if got := supervisor.Snapshot().Routes[RoleMain]; got != replacementID {
		t.Fatalf("route after transient failure = %q, want %q", got, replacementID)
	}

	now = now.Add(time.Second)
	supervisor.checkRunnerHealth(context.Background(), record)
	runner, _ = supervisor.Runner(healthID)
	if runner.State != StateUnavailable || runner.Health != HealthFailed || runner.HealthFailures != 2 {
		t.Fatalf("threshold health snapshot = %#v", runner)
	}
	if got := supervisor.Snapshot().Routes[RoleMain]; got != replacementID {
		t.Fatalf("threshold failure replaced selected route = %q, want %q", got, replacementID)
	}

	now = now.Add(time.Second)
	supervisor.checkRunnerHealth(context.Background(), record)
	runner, _ = supervisor.Runner(healthID)
	if runner.State != StateExternal || runner.Health != HealthHealthy || runner.HealthFailures != 0 {
		t.Fatalf("recovered health snapshot = %#v", runner)
	}
	if got := supervisor.Snapshot().Routes[RoleMain]; got != replacementID {
		t.Fatalf("recovery replaced selected route = %q, want %q", got, replacementID)
	}
}

func TestHealthRecoveryDoesNotReplaceUnavailableSelectedRoute(t *testing.T) {
	t.Parallel()

	probeResults := map[string][]error{
		"http://127.0.0.1:9490": {errors.New("first failed"), nil},
		"http://127.0.0.1:9491": {errors.New("selected failed")},
	}
	supervisor := New(Config{
		DisableDefaultLiteRT:   true,
		HealthInterval:         time.Hour,
		HealthFailureThreshold: 1,
		HealthProbe: func(_ context.Context, upstream string) error {
			result := probeResults[upstream][0]
			probeResults[upstream] = probeResults[upstream][1:]
			return result
		},
	})
	t.Cleanup(supervisor.Close)

	firstID := createExternalHealthRunnerAtPort(t, supervisor, "first", 9490)
	selectedID := createExternalHealthRunnerAtPort(t, supervisor, "selected", 9491)
	first := supervisor.runners[firstID]
	selected := supervisor.runners[selectedID]

	supervisor.checkRunnerHealth(context.Background(), first)
	supervisor.checkRunnerHealth(context.Background(), selected)
	if got := supervisor.Snapshot().Routes[RoleMain]; got != "" {
		t.Fatalf("route after selected failure = %q, want empty", got)
	}

	supervisor.checkRunnerHealth(context.Background(), first)
	if got := supervisor.Snapshot().Routes[RoleMain]; got != "" {
		t.Fatalf("recovered runner claimed unavailable selected route = %q, want empty", got)
	}
	selectedSnapshot, ok := supervisor.Runner(selectedID)
	if !ok || selectedSnapshot.State != StateUnavailable {
		t.Fatalf("selected runner after failed health = %#v, found=%v", selectedSnapshot, ok)
	}
}

func TestHealthMonitorStopsWithSupervisorContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	stopped := make(chan struct{})
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		Context:              ctx,
		HealthInterval:       time.Millisecond,
		HealthProbe: func(ctx context.Context, _ string) error {
			select {
			case <-started:
			default:
				close(started)
			}
			<-ctx.Done()
			select {
			case <-stopped:
			default:
				close(stopped)
			}
			return ctx.Err()
		},
	})
	t.Cleanup(supervisor.Close)
	createExternalHealthRunner(t, supervisor, "context-runner")

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("health monitor did not probe")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("health monitor did not stop after supervisor context cancellation")
	}
}

func TestOnFailureRestartStopsAfterBoundedAttempts(t *testing.T) {
	t.Parallel()

	restartFailure := errors.New("restart failed")
	supervisor := New(Config{
		DisableDefaultLiteRT: true,
		RestartMaxAttempts:   2,
		RestartWait: func(context.Context, time.Duration) error {
			return restartFailure
		},
	})
	t.Cleanup(supervisor.Close)
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:            "restart-runner",
		Runtime:       RuntimeLlamaCPP,
		Role:          RoleMain,
		Backend:       BackendCPU,
		Host:          "127.0.0.1",
		Port:          9491,
		Launch:        true,
		RestartPolicy: RestartOnFailure,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	record := supervisor.runners[id]
	supervisor.scheduleRestart(record, restartFailure)

	deadline := time.After(time.Second)
	for {
		runner, _ := supervisor.Runner(id)
		if runner.RestartAttempts == 2 && strings.Contains(runner.Detail, "attempts exhausted") {
			if runner.State != StateUnavailable || runner.RestartPolicy != RestartOnFailure {
				t.Fatalf("exhausted restart snapshot = %#v", runner)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatalf("restart attempts did not exhaust: %#v", runner)
		case <-time.After(time.Millisecond):
		}
	}
}

func TestDefaultRestartPolicyNeverDoesNotSchedule(t *testing.T) {
	t.Parallel()

	supervisor := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(supervisor.Close)
	id, err := supervisor.CreateRunner(RunnerSpec{
		ID:      "manual-restart-runner",
		Runtime: RuntimeLlamaCPP,
		Role:    RoleMain,
		Backend: BackendCPU,
		Host:    "127.0.0.1",
		Port:    9492,
		Launch:  true,
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	supervisor.scheduleRestart(supervisor.runners[id], errors.New("unexpected exit"))
	runner, _ := supervisor.Runner(id)
	if runner.RestartPolicy != RestartNever || runner.RestartAttempts != 0 {
		t.Fatalf("default restart policy snapshot = %#v", runner)
	}
}

func createExternalHealthRunner(t *testing.T, supervisor *Supervisor, id string) string {
	return createExternalHealthRunnerAtPort(t, supervisor, id, 9490)
}

func createExternalHealthRunnerAtPort(t *testing.T, supervisor *Supervisor, id string, port int) string {
	t.Helper()
	created, err := supervisor.CreateRunner(RunnerSpec{
		ID:       id,
		Runtime:  RuntimeLlamaCPP,
		Role:     RoleMain,
		Backend:  BackendCPU,
		Host:     "127.0.0.1",
		Port:     port,
		Launch:   false,
		Upstream: fmt.Sprintf("http://127.0.0.1:%d", port),
	})
	if err != nil {
		t.Fatalf("create external runner: %v", err)
	}
	return created
}
