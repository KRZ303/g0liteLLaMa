package control

import (
	"context"
	"errors"
	"testing"

	"g0litellama/internal/store"
)

var errTaskDispatchPersist = errors.New("test task dispatch persistence failure")

// failingTaskEventLog fails to persist exactly one action type, which makes
// CommandBus.Dispatch return an error without advancing state.
type failingTaskEventLog struct {
	failType store.ActionType
}

func (l *failingTaskEventLog) AppendAction(action store.ActionEnvelope) error {
	if action.Type == l.failType {
		return errTaskDispatchPersist
	}
	return nil
}

func (l *failingTaskEventLog) AppendEvents([]store.StoredEvent) error { return nil }

func (l *failingTaskEventLog) Since(store.StateRevision) ([]store.StoredEvent, error) {
	return nil, nil
}

func TestFinishMarksTaskFailedWhenCompleteDispatchFails(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&failingTaskEventLog{failType: store.ActionTypeTaskComplete}))
	operations := NewOperations(OperationsOptions{CommandBus: bus})
	defer operations.Close()
	service, ok := operations.(*operationsService)
	if !ok {
		t.Fatalf("operations type = %T, want *operationsService", operations)
	}

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceAPI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    "dispatch-fail",
			Kind:      store.TaskKindRunnerStart,
			Status:    store.TaskRunning,
			StatePath: "runners.rank.start",
		}),
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}

	service.finish("dispatch-fail", nil, taskTerminal{completeSummary: "ok", completeMessage: "done"})

	task := bus.State().Tasks.Items["dispatch-fail"]
	if task.Status != store.TaskFailed {
		t.Fatalf("task status = %q, want %q after the completion dispatch failed", task.Status, store.TaskFailed)
	}
}
