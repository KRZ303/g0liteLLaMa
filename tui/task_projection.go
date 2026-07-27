package tui

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/clientstate"
)

const (
	runnerTaskWatchInterval = 150 * time.Millisecond
	runnerTaskWatchAttempts = 40
)

func taskActive(status clientstate.TaskStatus) bool {
	return status == clientstate.TaskPending || status == clientstate.TaskRunning
}

func taskProblem(status clientstate.TaskStatus) bool {
	return status == clientstate.TaskFailed || status == clientstate.TaskCancelled
}

// taskByStatePath finds the most recently updated task with the given state
// path in the mirror state.
func (m Model) taskByStatePath(path string) (clientstate.Task, bool) {
	if m.mirror == nil {
		return clientstate.Task{}, false
	}
	state := m.mirror.State()
	var found clientstate.Task
	ok := false
	for _, task := range state.Tasks {
		if task.StatePath != path {
			continue
		}
		if !ok || task.UpdatedAt > found.UpdatedAt {
			found = task
			ok = true
		}
	}
	return found, ok
}

// taskByStatePathPrefix finds the most recently updated task whose state path
// has the given prefix.
func (m Model) taskByStatePathPrefix(prefix string) (clientstate.Task, bool) {
	if m.mirror == nil {
		return clientstate.Task{}, false
	}
	state := m.mirror.State()
	var found clientstate.Task
	ok := false
	for _, task := range state.Tasks {
		if !strings.HasPrefix(task.StatePath, prefix) {
			continue
		}
		if !ok || task.UpdatedAt > found.UpdatedAt {
			found = task
			ok = true
		}
	}
	return found, ok
}

func (m Model) activeOrProblemTasks() []clientstate.Task {
	if m.mirror == nil {
		return nil
	}
	state := m.mirror.State()
	tasks := make([]clientstate.Task, 0, len(state.Tasks))
	for _, task := range state.Tasks {
		if taskActive(task.Status) || taskProblem(task.Status) {
			tasks = append(tasks, task)
		}
	}
	return tasks
}

func taskInlineStatus(task clientstate.Task) string {
	status := strings.TrimSpace(string(task.Status))
	if status == "" {
		status = "unknown"
	}
	if task.Progress.Message != "" {
		return status + ": " + task.Progress.Message
	}
	if task.Error != "" {
		return status + ": " + task.Error
	}
	if task.Summary != "" {
		return status + ": " + task.Summary
	}
	return status
}

func taskFooterSummary(tasks []clientstate.Task) string {
	if len(tasks) == 0 {
		return ""
	}
	active := 0
	failed := 0
	cancelled := 0
	for _, task := range tasks {
		switch {
		case taskActive(task.Status):
			active++
		case task.Status == clientstate.TaskFailed:
			failed++
		case task.Status == clientstate.TaskCancelled:
			cancelled++
		}
	}
	parts := []string{}
	if active > 0 {
		parts = append(parts, fmt.Sprintf("%d active", active))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if cancelled > 0 {
		parts = append(parts, fmt.Sprintf("%d cancelled", cancelled))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Tasks: " + strings.Join(parts, ", ")
}

func taskIDPart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "default"
	}
	replacer := strings.NewReplacer("/", "-", " ", "-", ".", "-", ":", "-")
	return replacer.Replace(value)
}

func modelDownloadStatePath(id string) string {
	return "models." + id + ".download"
}

func runtimeTaskStatePath(key string) string {
	return "runtimeInstalls." + key
}

func backendProbeStatePath() string {
	return "backendProbes"
}

func runnerTaskStatePath(id string) string {
	return "runners." + id + ".start"
}

func (m Model) runnerTask(id string) (clientstate.Task, bool) {
	return m.taskByStatePath(runnerTaskStatePath(id))
}

func (m Model) cancellableRunnerTask(id string) (clientstate.Task, bool) {
	task, ok := m.runnerTask(id)
	if !ok || !taskActive(task.Status) {
		return clientstate.Task{}, false
	}
	return task, true
}

func (m Model) taskCancelled(taskID string) bool {
	if taskID == "" || m.mirror == nil {
		return false
	}
	state := m.mirror.State()
	for _, task := range state.Tasks {
		if task.ID == taskID {
			return task.Status == clientstate.TaskCancelled
		}
	}
	return false
}

func (m Model) runnerTaskCancelled(taskID string) bool {
	return m.taskCancelled(taskID)
}

func (m Model) cancelRunnerTask(id string) (Model, tea.Cmd) {
	task, ok := m.cancellableRunnerTask(id)
	if !ok {
		m.notice = "runner " + id + " has no cancellable task"
		return m, nil
	}
	if m.apiClient == nil {
		m.notice = "cancel runner task failed: api client is not configured"
		return m, nil
	}
	// The cancel POST and the follow-up watch both run off the event loop on
	// the model context, so Ctrl-C interrupts them.
	m.notice = "cancelling runner " + id
	client, ctx, taskID := m.apiClient, m.ctx, task.ID
	return m, func() tea.Msg {
		path := fmt.Sprintf("/g0litellama/v1/tasks/%s/cancel", taskID)
		body := map[string]string{"message": "runner cancellation requested"}
		if _, err := client.RequestBytes(ctx, http.MethodPost, path, body); err != nil {
			return runnerActionMsg{action: "cancel", id: id, taskID: taskID, err: err}
		}
		return watchRunnerTask(ctx, client, id, taskID)
	}
}

// watchRunnerTaskCmd polls a runner task until the server reports a terminal
// status. Runner actions are async over HTTP, so the terminal notice can only
// settle once the task itself has settled.
func (m Model) watchRunnerTaskCmd(id string, taskID string) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil {
		return nil
	}
	return func() tea.Msg {
		return watchRunnerTask(ctx, client, id, taskID)
	}
}

// watchRunnerTask polls a task to a terminal status. It runs on a command
// goroutine and honours the model context so shutdown interrupts the poll.
func watchRunnerTask(ctx context.Context, client *apiclient.Client, id string, taskID string) tea.Msg {
	path := "/g0litellama/v1/tasks/" + taskID
	for attempt := 0; attempt < runnerTaskWatchAttempts; attempt++ {
		var task clientstate.Task
		if _, err := client.RequestJSON(ctx, http.MethodGet, path, nil, &task); err != nil {
			return runnerActionMsg{action: "cancel", id: id, taskID: taskID, err: err}
		}
		if !taskActive(task.Status) {
			return runnerActionMsg{action: "cancel", id: id, taskID: taskID}
		}
		select {
		case <-ctx.Done():
			return runnerActionMsg{action: "cancel", id: id, taskID: taskID, err: ctx.Err()}
		case <-time.After(runnerTaskWatchInterval):
		}
	}
	return runnerActionMsg{action: "cancel", id: id, taskID: taskID}
}

func (m Model) setupTaskCancelled(taskID string) bool {
	return m.taskCancelled(taskID)
}

func (m Model) cancellableSetupTask(taskID string) (clientstate.Task, bool) {
	if taskID == "" || m.mirror == nil {
		return clientstate.Task{}, false
	}
	state := m.mirror.State()
	for _, task := range state.Tasks {
		if task.ID == taskID {
			if !taskActive(task.Status) {
				return clientstate.Task{}, false
			}
			return task, true
		}
	}
	return clientstate.Task{}, false
}

func (m Model) cancelSetupTask(taskID string, message string) Model {
	task, ok := m.cancellableSetupTask(taskID)
	if !ok {
		return m
	}
	(&m).queueCmd(m.cancelTaskCmd("cancel task", task.ID, message))
	return m
}

func (m Model) firstCancellableSetupTask() (clientstate.Task, bool) {
	for _, candidate := range m.runtimeInstallCandidates {
		if task, ok := m.taskByStatePath(runtimeTaskStatePath(candidate.Key)); ok {
			if task, ok := m.cancellableSetupTask(task.ID); ok {
				return task, true
			}
		}
	}
	for _, entry := range m.models {
		if task, ok := m.taskByStatePath(modelDownloadStatePath(entry.ID)); ok {
			if task, ok := m.cancellableSetupTask(task.ID); ok {
				return task, true
			}
		}
	}
	if task, ok := m.taskByStatePath(backendProbeStatePath()); ok {
		return m.cancellableSetupTask(task.ID)
	}
	return clientstate.Task{}, false
}
