package control

import (
	"context"
	"testing"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/store"
)

func TestOperationsCancelOwnsProbeTaskLifecycle(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	prober := &blockingOperationProber{started: make(chan struct{}), cancelled: make(chan struct{})}
	operations := NewOperations(OperationsOptions{CommandBus: bus, BackendProber: prober})
	defer operations.Close()

	op, err := operations.ProbeBackends(context.Background(), OperationRequest{ID: "shared-probe", Source: store.SourceTUI}, backendprobe.Request{})
	if err != nil {
		t.Fatalf("start probe: %v", err)
	}
	if got := bus.State().Tasks.Items[string(op.TaskID)].Status; got != store.TaskRunning {
		t.Fatalf("task status before command = %q, want running", got)
	}
	op.Start()
	select {
	case <-prober.started:
	case <-time.After(time.Second):
		t.Fatal("probe did not start")
	}
	result, err := operations.Cancel(context.Background(), TaskCancellation{TaskID: op.TaskID, Source: store.SourceAPI, Message: "cancel from transport"})
	if err != nil {
		t.Fatalf("cancel probe: %v", err)
	}
	if !result.Managed {
		t.Fatal("cancel did not reach the shared operation")
	}
	select {
	case <-prober.cancelled:
	case <-time.After(time.Second):
		t.Fatal("probe context was not cancelled")
	}
	<-op.Done
	op.Finish()
	if got := bus.State().Tasks.Items[string(op.TaskID)].Status; got != store.TaskCancelled {
		t.Fatalf("task status after cancel = %q, want cancelled", got)
	}
}

func TestOperationsOwnRunnerMutations(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	runners := &recordingOperationRunnerController{}
	operations := NewOperations(OperationsOptions{CommandBus: bus, RunnerController: runners})
	defer operations.Close()

	cases := []struct {
		name  string
		start func() (Operation, error)
		want  string
	}{
		{
			name: "create",
			start: func() (Operation, error) {
				return operations.CreateRunner(context.Background(), OperationRequest{ID: "create-runner", Source: store.SourceTUI}, RunnerSpec{ID: "runner-1"})
			},
			want: "create:runner-1",
		},
		{
			name: "update",
			start: func() (Operation, error) {
				return operations.UpdateRunner(context.Background(), OperationRequest{ID: "update-runner", Source: store.SourceTUI}, "runner-1", RunnerPatch{})
			},
			want: "update:runner-1",
		},
		{
			name: "route",
			start: func() (Operation, error) {
				return operations.RouteRunner(context.Background(), OperationRequest{ID: "route-runner", Source: store.SourceTUI}, "main", "runner-1")
			},
			want: "route:main:runner-1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			op, err := tc.start()
			if err != nil {
				t.Fatalf("start operation: %v", err)
			}
			op.Start()
			if result := <-op.Done; result.Err != nil {
				t.Fatalf("operation result: %v", result.Err)
			}
			op.Finish()
			if got := bus.State().Tasks.Items[string(op.TaskID)].Status; got != store.TaskCompleted {
				t.Fatalf("task status = %q, want completed", got)
			}
		})
	}
	if got, want := runners.calls, []string{"create:runner-1", "update:runner-1", "route:main:runner-1"}; !equalStrings(got, want) {
		t.Fatalf("calls = %#v, want %#v", got, want)
	}
}

type blockingOperationProber struct {
	started   chan struct{}
	cancelled chan struct{}
}

type recordingOperationRunnerController struct {
	calls []string
}

func (c *recordingOperationRunnerController) Snapshot() RunnerSnapshotResponse {
	return RunnerSnapshotResponse{}
}

func (c *recordingOperationRunnerController) CreateRunner(_ context.Context, spec RunnerSpec) (RunnerSnapshot, error) {
	c.calls = append(c.calls, "create:"+spec.ID)
	return RunnerSnapshot{ID: spec.ID}, nil
}

func (c *recordingOperationRunnerController) UpdateRunner(_ context.Context, id string, _ RunnerPatch) (RunnerSnapshot, error) {
	c.calls = append(c.calls, "update:"+id)
	return RunnerSnapshot{ID: id}, nil
}

func (c *recordingOperationRunnerController) RouteRunner(_ context.Context, role string, id string) (RunnerSnapshot, error) {
	c.calls = append(c.calls, "route:"+role+":"+id)
	return RunnerSnapshot{ID: id}, nil
}

func (c *recordingOperationRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func (c *recordingOperationRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func (c *recordingOperationRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func (c *recordingOperationRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func equalStrings(got []string, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func (p *blockingOperationProber) Run(ctx context.Context, _ backendprobe.Request) error {
	close(p.started)
	<-ctx.Done()
	close(p.cancelled)
	return ctx.Err()
}
