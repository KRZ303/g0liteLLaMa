package store

import "time"

// TaskID uniquely identifies task.
type TaskID string

// TaskKind categorises task.
type TaskKind string

const (
	TaskKindRunnerStart    TaskKind = "runnerStart"
	TaskKindRuntimeInstall TaskKind = "runtimeInstall"
	TaskKindRuntimeDelete  TaskKind = "runtimeDelete"
	TaskKindModelDownload  TaskKind = "modelDownload"
	TaskKindBackendProbe   TaskKind = "backendProbe"
	TaskKindBenchmark      TaskKind = "benchmark"
)

// TaskStatus tracks lifecycle task.
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskRunning   TaskStatus = "running"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
	TaskCancelled TaskStatus = "cancelled"
)

// TaskProgress holds completion metrics for a running task.
type TaskProgress struct {
	Percent       float64 `json:"percent"`
	Completed     int     `json:"completed,omitempty"`
	Total         int     `json:"total,omitempty"`
	Message       string  `json:"message,omitempty"`
	Indeterminate bool    `json:"indeterminate,omitempty"`
}

// TaskEvent is a timestamped event emitted by a task.
type TaskEvent struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

// StatePath is a dot-separated path into AppState, e.g. "chat.sessions.s1".
type StatePath string

// Task represents scheduled work. Tasks form a tree via ParentID.
type Task struct {
	ID        TaskID       `json:"id"`
	ParentID  TaskID       `json:"parentId,omitempty"`
	Kind      TaskKind     `json:"kind"`
	Status    TaskStatus   `json:"status"`
	StatePath StatePath    `json:"statePath"`
	Progress  TaskProgress `json:"progress"`
	Summary   string       `json:"summary,omitempty"`
	Error     string       `json:"error,omitempty"`
	Events    []TaskEvent  `json:"events"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

const (
	ActionTypeTaskCreate   ActionType = "task:create"
	ActionTypeTaskProgress ActionType = "task:progress"
	ActionTypeTaskComplete ActionType = "task:complete"
	ActionTypeTaskFail     ActionType = "task:fail"
	ActionTypeTaskCancel   ActionType = "task:cancel"
	ActionTypeRunnerStart  ActionType = "runner:start"
)

type TaskCreatePayload struct {
	TaskID    TaskID     `json:"taskId,omitempty"`
	ParentID  TaskID     `json:"parentId,omitempty"`
	Kind      TaskKind   `json:"kind"`
	Status    TaskStatus `json:"status,omitempty"`
	StatePath StatePath  `json:"statePath"`
	Summary   string     `json:"summary,omitempty"`
	Message   string     `json:"message,omitempty"`
}

type TaskProgressPayload struct {
	TaskID   TaskID       `json:"taskId"`
	Progress TaskProgress `json:"progress"`
	Message  string       `json:"message,omitempty"`
}

type TaskCompletePayload struct {
	TaskID  TaskID `json:"taskId"`
	Summary string `json:"summary,omitempty"`
	Message string `json:"message,omitempty"`
}

type TaskFailPayload struct {
	TaskID  TaskID `json:"taskId"`
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

type TaskCancelPayload struct {
	TaskID  TaskID `json:"taskId"`
	Message string `json:"message,omitempty"`
}

type RunnerStartPayload struct {
	RunnerID string `json:"runnerId"`
}
