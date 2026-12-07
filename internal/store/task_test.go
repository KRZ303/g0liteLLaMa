package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestTaskLifecycleActions(t *testing.T) {
	bus := NewCommandBus(AppState{})
	ctx := context.Background()
	started := time.Date(2026, 6, 25, 10, 0, 0, 0, time.UTC)

	_, err := bus.Dispatch(ctx, ActionEnvelope{
		ID:     "task-1",
		Type:   ActionTypeTaskCreate,
		Source: SourceAPI,
		Time:   started,
		Payload: MustPayload(TaskCreatePayload{
			Kind:      TaskKindRunnerStart,
			Status:    TaskRunning,
			StatePath: "runners.LM-M-1.start",
			Summary:   "start runner LM-M-1",
		}),
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	_, err = bus.Dispatch(ctx, ActionEnvelope{
		Type:   ActionTypeTaskProgress,
		Source: SourceTask,
		Time:   started.Add(time.Second),
		Payload: MustPayload(TaskProgressPayload{
			TaskID:   "task-1",
			Progress: TaskProgress{Percent: 50, Indeterminate: true, Message: "starting runner"},
			Message:  "runner process launched",
		}),
	})
	if err != nil {
		t.Fatalf("progress task: %v", err)
	}

	_, err = bus.Dispatch(ctx, ActionEnvelope{
		Type:   ActionTypeTaskComplete,
		Source: SourceTask,
		Time:   started.Add(2 * time.Second),
		Payload: MustPayload(TaskCompletePayload{
			TaskID:  "task-1",
			Summary: "runner LM-M-1 started",
			Message: "runner is running",
		}),
	})
	if err != nil {
		t.Fatalf("complete task: %v", err)
	}

	task := bus.State().Tasks.Items["task-1"]
	if task.Kind != TaskKindRunnerStart || task.StatePath != "runners.LM-M-1.start" {
		t.Fatalf("task identity = %#v", task)
	}
	if task.Status != TaskCompleted {
		t.Fatalf("status = %q, want %q", task.Status, TaskCompleted)
	}
	if task.Progress.Percent != 100 || task.Progress.Indeterminate {
		t.Fatalf("progress = %+v, want determinate 100%%", task.Progress)
	}
	if task.Summary != "runner LM-M-1 started" {
		t.Fatalf("summary = %q", task.Summary)
	}
	if len(task.Events) != 3 {
		t.Fatalf("events = %d, want 3", len(task.Events))
	}
	if !task.CreatedAt.Equal(started) || !task.UpdatedAt.Equal(started.Add(2*time.Second)) {
		t.Fatalf("timestamps = %s/%s", task.CreatedAt, task.UpdatedAt)
	}
}

func TestTaskFailureCancellationAndReplay(t *testing.T) {
	actions := []ActionEnvelope{
		{
			ID:     "parent-task",
			Type:   ActionTypeTaskCreate,
			Source: SourceAPI,
			Time:   time.Date(2026, 6, 25, 11, 0, 0, 0, time.UTC),
			Payload: MustPayload(TaskCreatePayload{
				Kind:      TaskKindRunnerStart,
				Status:    TaskRunning,
				StatePath: "runners.LM-M-1.start",
			}),
		},
		{
			ID:     "child-task",
			Type:   ActionTypeTaskCreate,
			Source: SourceTask,
			Time:   time.Date(2026, 6, 25, 11, 0, 1, 0, time.UTC),
			Payload: MustPayload(TaskCreatePayload{
				ParentID:  "parent-task",
				Kind:      TaskKindRunnerStart,
				Status:    TaskRunning,
				StatePath: "runners.LM-M-1.start.io",
			}),
		},
		{
			Type:   ActionTypeTaskFail,
			Source: SourceTask,
			Time:   time.Date(2026, 6, 25, 11, 0, 2, 0, time.UTC),
			Payload: MustPayload(TaskFailPayload{
				TaskID:  "child-task",
				Error:   "permission denied",
				Message: "runner start failed",
			}),
		},
		{
			Type:   ActionTypeTaskCancel,
			Source: SourceAPI,
			Time:   time.Date(2026, 6, 25, 11, 0, 3, 0, time.UTC),
			Payload: MustPayload(TaskCancelPayload{
				TaskID:  "parent-task",
				Message: "user cancelled",
			}),
		},
	}

	state, replayed := Replay(actions)
	if replayed != len(actions) {
		t.Fatalf("replayed = %d, want %d", replayed, len(actions))
	}
	parent := state.Tasks.Items["parent-task"]
	child := state.Tasks.Items["child-task"]
	if parent.Status != TaskCancelled {
		t.Fatalf("parent status = %q, want cancelled", parent.Status)
	}
	if child.ParentID != "parent-task" {
		t.Fatalf("child parent = %q, want parent-task", child.ParentID)
	}
	if child.Status != TaskFailed || child.Error != "permission denied" {
		t.Fatalf("child failure = %q/%q", child.Status, child.Error)
	}
}

func TestTaskJSONUsesLowerCamelKeys(t *testing.T) {
	task := Task{
		ID:        "task-1",
		ParentID:  "task-parent",
		Kind:      TaskKindRunnerStart,
		Status:    TaskRunning,
		StatePath: "runners.LM-M-1.start",
		Progress:  TaskProgress{Percent: 25, Message: "starting"},
		Events:    []TaskEvent{{At: time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC), Message: "created"}},
		CreatedAt: time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 6, 25, 12, 0, 1, 0, time.UTC),
	}
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("marshal task: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal task: %v", err)
	}
	for _, key := range []string{"id", "parentId", "kind", "status", "statePath", "progress", "events", "createdAt", "updatedAt"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing lower-camel key %q in %s", key, raw)
		}
	}
	if _, ok := body["StatePath"]; ok {
		t.Fatalf("unexpected exported Go key in %s", raw)
	}
}

func TestTaskProgressPersistsAsStoreEvent(t *testing.T) {
	events := &recordingEventLog{}
	bus := NewCommandBus(AppState{}, WithEventLog(events))

	_, err := bus.Dispatch(context.Background(), ActionEnvelope{
		ID:     "task-1",
		Type:   ActionTypeTaskCreate,
		Source: SourceAPI,
		Payload: MustPayload(TaskCreatePayload{
			Kind:   TaskKindRunnerStart,
			Status: TaskRunning,
		}),
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	_, err = bus.Dispatch(context.Background(), ActionEnvelope{
		ID:     "progress-1",
		Type:   ActionTypeTaskProgress,
		Source: SourceTask,
		Payload: MustPayload(TaskProgressPayload{
			TaskID:   "task-1",
			Progress: TaskProgress{Percent: 40, Message: "starting"},
		}),
	})
	if err != nil {
		t.Fatalf("progress task: %v", err)
	}

	got, err := bus.EventsSince(1)
	if err != nil {
		t.Fatalf("EventsSince: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("events = %d, want 1", len(got))
	}
	if got[0].Type != ActionTypeTaskProgress || got[0].ActionID != "progress-1" {
		t.Fatalf("event = %#v", got[0])
	}
}

func TestTaskCancelDoesNotRewriteTerminalTasks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status TaskStatus
	}{
		{name: "completed", status: TaskCompleted},
		{name: "failed", status: TaskFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, replayed := Replay([]ActionEnvelope{
				{
					ID:     "task-1",
					Type:   ActionTypeTaskCreate,
					Source: SourceAPI,
					Payload: MustPayload(TaskCreatePayload{
						Kind:   TaskKindRunnerStart,
						Status: TaskRunning,
					}),
				},
				{
					Type:    terminalActionForStatus(tc.status),
					Source:  SourceTask,
					Payload: terminalPayloadForStatus(tc.status),
				},
				{
					Type:   ActionTypeTaskCancel,
					Source: SourceAPI,
					Payload: MustPayload(TaskCancelPayload{
						TaskID:  "task-1",
						Message: "late cancel",
					}),
				},
			})
			if replayed != 3 {
				t.Fatalf("replayed = %d, want 3", replayed)
			}
			if got := state.Tasks.Items["task-1"].Status; got != tc.status {
				t.Fatalf("status = %q, want %q", got, tc.status)
			}
		})
	}
}

func TestTaskTerminalActionsDoNotRewriteCancelledTask(t *testing.T) {
	for _, status := range []TaskStatus{TaskCompleted, TaskFailed} {
		t.Run(string(status), func(t *testing.T) {
			state, replayed := Replay([]ActionEnvelope{
				{
					ID:      "task-1",
					Type:    ActionTypeTaskCreate,
					Source:  SourceAPI,
					Payload: MustPayload(TaskCreatePayload{Kind: TaskKindRunnerStart, Status: TaskRunning}),
				},
				{
					Type:    ActionTypeTaskCancel,
					Source:  SourceAPI,
					Payload: MustPayload(TaskCancelPayload{TaskID: "task-1"}),
				},
				{
					Type:   ActionTypeTaskProgress,
					Source: SourceTask,
					Payload: MustPayload(TaskProgressPayload{
						TaskID: "task-1", Progress: TaskProgress{Message: "late progress"},
					}),
				},
				{
					Type:    terminalActionForStatus(status),
					Source:  SourceTask,
					Payload: terminalPayloadForStatus(status),
				},
			})
			if replayed != 4 {
				t.Fatalf("replayed = %d, want 4", replayed)
			}
			if got := state.Tasks.Items["task-1"].Status; got != TaskCancelled {
				t.Fatalf("status = %q, want %q", got, TaskCancelled)
			}
		})
	}
}

func terminalActionForStatus(status TaskStatus) ActionType {
	if status == TaskFailed {
		return ActionTypeTaskFail
	}
	return ActionTypeTaskComplete
}

func terminalPayloadForStatus(status TaskStatus) []byte {
	if status == TaskFailed {
		return MustPayload(TaskFailPayload{TaskID: "task-1", Error: "boom"})
	}
	return MustPayload(TaskCompletePayload{TaskID: "task-1"})
}

type recordingEventLog struct {
	events []StoredEvent
}

func (r *recordingEventLog) AppendAction(ActionEnvelope) error { return nil }

func (r *recordingEventLog) AppendEvents(events []StoredEvent) error {
	r.events = append(r.events, events...)
	return nil
}

func (r *recordingEventLog) Since(after StateRevision) ([]StoredEvent, error) {
	var out []StoredEvent
	for _, event := range r.events {
		if event.Revision > after {
			out = append(out, event)
		}
	}
	return out, nil
}
