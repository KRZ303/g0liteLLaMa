package tui

import (
	"context"
	"errors"
	"fmt"
	"g0litellama/internal/control"
	"g0litellama/internal/store"
	"strings"
)

func taskActive(status store.TaskStatus) bool {
	return status == store.TaskPending || status == store.TaskRunning
}

func taskProblem(status store.TaskStatus) bool {
	return status == store.TaskFailed || status == store.TaskCancelled
}

func (m Model) taskByStatePath(path string) (store.Task, bool) {
	if m.store == nil {
		return store.Task{}, false
	}
	var found store.Task
	ok := false
	for _, task := range m.store.State().Tasks.Items {
		if string(task.StatePath) != path {
			continue
		}
		if !ok || task.UpdatedAt.After(found.UpdatedAt) {
			found = task
			ok = true
		}
	}
	return found, ok
}

func (m Model) taskByStatePathPrefix(prefix string) (store.Task, bool) {
	if m.store == nil {
		return store.Task{}, false
	}
	var found store.Task
	ok := false
	for _, task := range m.store.State().Tasks.Items {
		if !strings.HasPrefix(string(task.StatePath), prefix) {
			continue
		}
		if !ok || task.UpdatedAt.After(found.UpdatedAt) {
			found = task
			ok = true
		}
	}
	return found, ok
}

func (m Model) activeOrProblemTasks() []store.Task {
	if m.store == nil {
		return nil
	}
	tasks := make([]store.Task, 0, len(m.store.State().Tasks.Items))
	for _, task := range m.store.State().Tasks.Items {
		if taskActive(task.Status) || taskProblem(task.Status) {
			tasks = append(tasks, task)
		}
	}
	return tasks
}

func taskInlineStatus(task store.Task) string {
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

func taskFooterSummary(tasks []store.Task) string {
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
		case task.Status == store.TaskFailed:
			failed++
		case task.Status == store.TaskCancelled:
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

func (m Model) runnerTask(id string) (store.Task, bool) {
	return m.taskByStatePath(runnerTaskStatePath(id))
}

func (m Model) cancellableRunnerTask(id string) (store.Task, bool) {
	task, ok := m.runnerTask(id)
	if !ok || !taskActive(task.Status) || m.operations == nil || !m.operations.Active(task.ID) {
		return store.Task{}, false
	}
	return task, true
}

func (m Model) runnerTaskCancelled(taskID store.TaskID) bool {
	if taskID == "" || m.store == nil {
		return false
	}
	task, ok := m.store.State().Tasks.Items[string(taskID)]
	return ok && task.Status == store.TaskCancelled
}

func (m Model) cancelRunnerTask(id string) Model {
	task, ok := m.cancellableRunnerTask(id)
	if !ok {
		m.notice = "runner " + id + " has no cancellable task"
		return m
	}
	if _, err := m.operations.Cancel(m.ctx, control.TaskCancellation{TaskID: task.ID, Source: store.SourceTUI, Message: "runner cancellation requested"}); err != nil {
		m.notice = "cancel runner task failed: " + err.Error()
		return m
	}
	m.notice = "cancelling runner " + id
	return m
}

func (m Model) finishRunnerTask(taskID store.TaskID, action string, id string, err error) Model {
	if taskID == "" {
		return m
	}
	if m.runnerTaskCancelled(taskID) {
		return m
	}
	if err != nil {
		return m.failTUITask(taskID, err, "runner "+action+" failed")
	}
	return m.completeTUITask(taskID, "runner "+id+" "+action+"ed", "runner "+action+" completed")
}

func (m Model) setupTaskCancelled(taskID store.TaskID) bool {
	if taskID == "" || m.store == nil {
		return false
	}
	task, ok := m.store.State().Tasks.Items[string(taskID)]
	return ok && task.Status == store.TaskCancelled
}

func (m Model) cancellableSetupTask(taskID store.TaskID) (store.Task, bool) {
	if taskID == "" || m.store == nil {
		return store.Task{}, false
	}
	task, ok := m.store.State().Tasks.Items[string(taskID)]
	if !ok || !taskActive(task.Status) || (m.setupWorkspace.taskCancels[taskID] == nil && (m.operations == nil || !m.operations.Active(taskID))) {
		return store.Task{}, false
	}
	return task, true
}

func (m Model) cancelSetupTask(taskID store.TaskID, message string) Model {
	task, ok := m.cancellableSetupTask(taskID)
	if !ok {
		return m
	}
	if m.operations != nil && m.operations.Active(task.ID) {
		if _, err := m.operations.Cancel(m.ctx, control.TaskCancellation{TaskID: task.ID, Source: store.SourceTUI, Message: message}); err != nil {
			m.notice = "cancel setup task failed: " + err.Error()
		}
		return m
	}
	if !m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeTaskCancel,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCancelPayload{
			TaskID:  task.ID,
			Message: message,
		}),
	}, "cancel setup task failed") {
		return m
	}
	cancel := m.setupWorkspace.taskCancels[taskID]
	delete(m.setupWorkspace.taskCancels, taskID)
	cancel()
	return m
}

func (m Model) finishSetupTask(taskID store.TaskID, summary string, message string, err error) Model {
	if taskID == "" {
		return m
	}
	if m.setupTaskCancelled(taskID) {
		delete(m.setupWorkspace.taskCancels, taskID)
		return m
	}
	if errors.Is(err, context.Canceled) {
		return m.cancelSetupTask(taskID, "setup operation cancelled")
	}
	delete(m.setupWorkspace.taskCancels, taskID)
	if err != nil {
		return m.failTUITask(taskID, err, message+" failed")
	}
	return m.completeTUITask(taskID, summary, message+" completed")
}

func (m Model) firstCancellableSetupTask() (store.Task, bool) {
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
	return store.Task{}, false
}

func anySetupTaskCancelled(m Model, taskIDs map[string]store.TaskID) bool {
	for _, taskID := range taskIDs {
		if m.setupTaskCancelled(taskID) {
			return true
		}
	}
	return false
}

func (m Model) createTUITask(taskID store.TaskID, kind store.TaskKind, statePath string, summary string, message string) (Model, bool) {
	if m.store == nil {
		return m, false
	}
	ok := m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeTaskCreate,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    taskID,
			Kind:      kind,
			Status:    store.TaskRunning,
			StatePath: store.StatePath(statePath),
			Summary:   summary,
			Message:   message,
		}),
	}, "create task failed")
	return m, ok
}

func (m Model) completeTUITask(taskID store.TaskID, summary string, message string) Model {
	if taskID == "" || m.store == nil {
		return m
	}
	m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeTaskComplete,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskCompletePayload{
			TaskID:  taskID,
			Summary: summary,
			Message: message,
		}),
	}, "complete task failed")
	return m
}

func (m Model) failTUITask(taskID store.TaskID, err error, message string) Model {
	if taskID == "" || err == nil || m.store == nil {
		return m
	}
	m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeTaskFail,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.TaskFailPayload{
			TaskID:  taskID,
			Error:   err.Error(),
			Message: message,
		}),
	}, "fail task failed")
	return m
}
