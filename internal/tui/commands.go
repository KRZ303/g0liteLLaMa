package tui

import (
	"context"
	"fmt"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m Model) newSetupEdit(
	field string,
	label string,
	value string,
	numeric bool,
) *setupEdit {
	return &setupEdit{
		field:   field,
		label:   label,
		current: value,
		value:   "",
		numeric: numeric,
	}
}

func (m Model) newSecretSetupEdit(
	field string,
	label string,
	value string,
) *setupEdit {
	edit := m.newSetupEdit(field, label, value, false)
	edit.secret = true
	return edit
}

func (m Model) startRunnerTask(action string, id string) (Model, tea.Cmd, bool) {
	if task, ok := m.taskByStatePath(runnerTaskStatePath(id)); ok && taskActive(task.Status) {
		m.notice = "runner " + id + " already running"
		return m, nil, true
	}
	m.runnersWorkspace.runnerTaskSeq++
	taskID := store.TaskID(fmt.Sprintf("tui-runner-%s-%s-%d", taskIDPart(id), action, m.runnersWorkspace.runnerTaskSeq))
	if m.operations == nil {
		return m, func() tea.Msg {
			return runnerActionMsg{action: action, id: id, err: fmt.Errorf("operations are not configured")}
		}, true
	}
	op, err := m.operations.RunnerAction(m.ctx, control.OperationRequest{ID: store.ActionID(taskID), Source: store.SourceTUI}, action, id)
	if err != nil {
		return m, func() tea.Msg { return runnerActionMsg{action: action, id: id, err: err} }, true
	}
	return m, runnerOperationCmd(op, action, id), true
}

func (m Model) startWizardRunnerTask() (Model, tea.Cmd) {
	spec, entry, err := m.wizardRunnerSpec()
	if err != nil {
		return m, func() tea.Msg {
			return runnerCreateMsg{label: m.launchWorkspace.state.role, err: err}
		}
	}
	if task, ok := m.taskByStatePath(runnerTaskStatePath(spec.ID)); ok && taskActive(task.Status) {
		m.notice = "runner " + spec.ID + " already running"
		return m, nil
	}
	m.runnersWorkspace.runnerTaskSeq++
	taskID := store.TaskID(fmt.Sprintf("tui-runner-%s-start-%d", taskIDPart(spec.ID), m.runnersWorkspace.runnerTaskSeq))
	if m.operations == nil {
		return m, func() tea.Msg {
			return runnerCreateMsg{label: entry.ID, err: fmt.Errorf("operations are not configured")}
		}
	}
	op, err := m.operations.CreateAndStartRunner(m.ctx, control.OperationRequest{ID: store.ActionID(taskID), Source: store.SourceTUI}, spec)
	if err != nil {
		return m, func() tea.Msg { return runnerCreateMsg{label: entry.ID, err: err} }
	}
	return m, runnerCreateOperationCmd(op, entry.ID)
}

func modelDownloadOperationsCmd(operations []control.Operation, requests []catalog.DownloadRequest) tea.Cmd {
	return func() tea.Msg {
		if len(requests) == 0 {
			return modelDownloadMsg{err: fmt.Errorf("no models to download")}
		}
		ids := make([]string, 0, len(requests))
		taskIDs := make(map[string]store.TaskID, len(requests))
		for _, request := range requests {
			ids = append(ids, request.ID)
		}
		if len(operations) != len(requests) {
			return modelDownloadMsg{ids: ids, taskIDs: taskIDs, managed: true, err: fmt.Errorf("model download operation count mismatch")}
		}
		downloaded := make([]catalog.Entry, 0, len(requests))
		for index, operation := range operations {
			request := requests[index]
			taskIDs[request.ID] = operation.TaskID
			operation.Start()
			result := <-operation.Done
			if result.Err != nil {
				return modelDownloadMsg{id: request.ID, ids: ids, entries: downloaded, taskIDs: taskIDs, operations: operations, managed: true, err: result.Err}
			}
			downloaded = append(downloaded, result.Model)
		}
		return modelDownloadMsg{
			id:         requests[0].ID,
			ids:        ids,
			entry:      downloaded[0],
			entries:    downloaded,
			taskIDs:    taskIDs,
			operations: operations,
			managed:    true,
		}
	}
}

func (m Model) runtimeInstallCmd(ctx context.Context, cancel context.CancelFunc, action string, key string, taskID store.TaskID) tea.Cmd {
	return func() tea.Msg {
		if cancel != nil {
			defer cancel()
		}
		if m.runtimeInstaller == nil {
			return runtimeInstallMsg{action: action, key: key, taskID: taskID, err: fmt.Errorf("runtime installer is not configured")}
		}

		var candidate runtimeinstaller.Candidate
		var err error
		switch action {
		case "install":
			candidate, err = m.runtimeInstaller.Install(ctx, key)
		case "select":
			candidate, err = m.runtimeInstaller.Select(ctx, key)
		default:
			err = fmt.Errorf("unknown runtime install action %q", action)
		}
		return runtimeInstallMsg{action: action, key: key, candidate: candidate, taskID: taskID, err: err}
	}
}

func runnerOperationCmd(op control.Operation, action string, id string) tea.Cmd {
	return func() tea.Msg {
		op.Start()
		result := <-op.Done
		return runnerActionMsg{action: action, id: id, taskID: op.TaskID, op: op, err: result.Err}
	}
}

func runnerCreateOperationCmd(op control.Operation, label string) tea.Cmd {
	return func() tea.Msg {
		op.Start()
		result := <-op.Done
		return runnerCreateMsg{label: label, runner: result.Runner, taskID: op.TaskID, op: op, err: result.Err}
	}
}

func runtimeOperationCmd(op control.Operation, action string, key string) tea.Cmd {
	return func() tea.Msg {
		op.Start()
		result := <-op.Done
		return runtimeInstallMsg{action: action, key: key, candidate: result.Candidate, taskID: op.TaskID, op: op, err: result.Err}
	}
}

func backendProbeOperationCmd(op control.Operation, markFailed bool) tea.Cmd {
	return func() tea.Msg {
		op.Start()
		result := <-op.Done
		return backendProbeMsg{markFailed: markFailed, taskID: op.TaskID, op: op, err: result.Err}
	}
}

func runtimeDeleteOperationCmd(op control.Operation, key string) tea.Cmd {
	return func() tea.Msg {
		op.Start()
		result := <-op.Done
		return setupMaintenanceMsg{action: "runtime-delete", payload: key, taskID: op.TaskID, op: op, err: result.Err}
	}
}

func (m Model) setupMaintenanceCmd(ctx context.Context, action string, payload string, taskID store.TaskID) tea.Cmd {
	return func() tea.Msg {
		var err error
		if m.maintenance == nil {
			return setupMaintenanceMsg{action: action, payload: payload, taskID: taskID, err: fmt.Errorf("maintenance service is not configured")}
		}
		switch action {
		case "factory-reset":
			err = m.maintenance.Reset(ctx)
		case "runtime-delete":
			if m.runtimeInstaller == nil {
				err = fmt.Errorf("runtime installer is not configured")
				break
			}
			if err = m.maintenance.EnsureNoActiveManagedRunners(); err == nil {
				err = m.runtimeInstaller.Delete(ctx, payload)
			}
		case "model-delete":
			_, err = m.maintenance.DeleteModels(ctx, []string{payload})
		default:
			err = fmt.Errorf("unknown setup maintenance action %q", action)
		}
		return setupMaintenanceMsg{action: action, payload: payload, taskID: taskID, err: err}
	}
}

func (m Model) runnerUpdateCmd(
	runner control.RunnerSnapshot,
	field string,
	value string,
	patch control.RunnerPatch,
) tea.Cmd {
	return func() tea.Msg {
		if m.operations == nil {
			return runnerUpdateMsg{
				field:  field,
				value:  value,
				runner: runner,
				err:    fmt.Errorf("operations are not configured"),
			}
		}
		op, err := m.operations.UpdateRunner(m.ctx, control.OperationRequest{
			ID:     store.ActionID(fmt.Sprintf("tui-runner-%s-update-%d", taskIDPart(runner.ID), time.Now().UnixNano())),
			Source: store.SourceTUI,
		}, runner.ID, patch)
		if err != nil {
			return runnerUpdateMsg{field: field, value: value, runner: runner, err: err}
		}
		op.Start()
		result := <-op.Done
		op.Finish()
		updated := result.Runner
		err = result.Err
		if updated.ID == "" {
			updated = runner
		}
		return runnerUpdateMsg{
			field:  field,
			value:  value,
			runner: updated,
			err:    err,
		}
	}
}

func (m Model) dashboardRouteCmd(role string, runner control.RunnerSnapshot) tea.Cmd {
	return func() tea.Msg {
		if m.operations == nil {
			return dashboardRouteMsg{role: role, runner: runner, err: fmt.Errorf("operations are not configured")}
		}
		op, err := m.operations.RouteRunner(m.ctx, control.OperationRequest{
			ID:     store.ActionID(fmt.Sprintf("tui-runner-%s-route-%d", taskIDPart(runner.ID), time.Now().UnixNano())),
			Source: store.SourceTUI,
		}, role, runner.ID)
		if err != nil {
			return dashboardRouteMsg{role: role, runner: runner, err: err}
		}
		op.Start()
		result := <-op.Done
		op.Finish()
		updated := result.Runner
		err = result.Err
		if updated.ID == "" {
			updated = runner
		}
		return dashboardRouteMsg{role: role, runner: updated, err: err}
	}
}

func (m Model) actionNotice(message runnerActionMsg) string {
	if message.err != nil {
		return fmt.Sprintf("%s %s failed: %v", message.action, message.id, message.err)
	}
	switch message.action {
	case "start":
		return "started " + message.id
	case "stop":
		return "stopped " + message.id
	case "restart":
		return "restarted " + message.id
	case "close":
		return "closed " + message.id
	default:
		return message.action + " " + message.id
	}
}

func (m Model) runnerCreateNotice(message runnerCreateMsg) string {
	if message.err != nil {
		return fmt.Sprintf("create %s runner failed: %v", message.label, message.err)
	}
	return "created runner " + message.runner.ID
}

func (m Model) modelDownloadNotice(message modelDownloadMsg) string {
	if message.err != nil {
		if message.id == "" {
			return fmt.Sprintf("download model failed: %v", message.err)
		}
		return fmt.Sprintf("download %s failed: %v", message.id, message.err)
	}
	if len(message.entries) > 1 {
		return fmt.Sprintf("downloaded %d models", len(message.entries))
	}
	return fmt.Sprintf(
		"downloaded model %s %s",
		message.entry.ID,
		modelProgress(message.entry),
	)
}

func (m Model) runtimeInstallNotice(message runtimeInstallMsg) string {
	if message.err != nil {
		return fmt.Sprintf("%s runtime %s failed: %v", message.action, message.key, message.err)
	}
	return fmt.Sprintf("%sed runtime %s", message.action, fallback(message.candidate.Label, message.key))
}

func (m Model) backendProbeNotice(message backendProbeMsg) string {
	action := "backend probes"
	if message.markFailed {
		action = "backend probes with failed mark"
	}
	if message.err != nil {
		return fmt.Sprintf("%s failed: %v", action, message.err)
	}
	return action + " completed"
}

func (m Model) setupMaintenanceNotice(message setupMaintenanceMsg) string {
	if message.err != nil {
		return fmt.Sprintf("%s failed: %v", message.action, message.err)
	}
	switch message.action {
	case "factory-reset":
		return "factory reset complete"
	case "runtime-delete":
		return "deleted runtime " + message.payload
	case "model-delete":
		return "deleted model " + message.payload
	default:
		return message.action + " complete"
	}
}

func (m Model) runnerUpdateNotice(message runnerUpdateMsg) string {
	if message.err != nil {
		return fmt.Sprintf("update %s %s failed: %v", message.runner.ID, message.field, message.err)
	}
	return fmt.Sprintf("updated %s %s %s", message.runner.ID, message.field, message.value)
}

func nextBackend(current string) string {
	if strings.EqualFold(current, "cpu") {
		return "gpu"
	}
	return "cpu"
}

func nextRuntime(current string) string {
	if strings.EqualFold(current, "litert") {
		return "llamacpp"
	}
	return "litert"
}

func nextRole(current string) string {
	switch strings.ToLower(current) {
	case "main":
		return "embedding"
	case "embedding":
		return "reranking"
	default:
		return "main"
	}
}

func runnerEditPatch(edit runnerEdit) (control.RunnerPatch, string, error) {
	value := strings.TrimSpace(edit.value)
	switch edit.field {
	case "port":
		port, err := strconv.Atoi(value)
		if err != nil || port <= 0 {
			return control.RunnerPatch{}, value, fmt.Errorf("port must be a positive integer")
		}
		return control.RunnerPatch{Port: &port}, strconv.Itoa(port), nil
	case "host":
		return control.RunnerPatch{Host: value}, value, nil
	case "modelId":
		return control.RunnerPatch{ModelID: value}, value, nil
	case "modelPath":
		return control.RunnerPatch{ModelPath: value}, value, nil
	case "executable":
		return control.RunnerPatch{Executable: value}, value, nil
	case "upstream":
		return control.RunnerPatch{Upstream: value}, value, nil
	case "commandLine":
		return control.RunnerPatch{CommandLine: &value}, value, nil
	case "huggingFaceToken":
		return control.RunnerPatch{HuggingFaceToken: &value}, tokenNoticeValue(value), nil
	default:
		return control.RunnerPatch{}, value, fmt.Errorf("unknown runner field %q", edit.field)
	}
}

func (m *Model) applySetupEdit(edit setupEdit) (string, error) {
	value := strings.TrimSpace(edit.value)
	switch edit.field {
	case "nextcloudSource":
		m.setupWorkspace.setupSourceURL = value
		return setupSourceNoticeValue(value), nil
	case "applicationHome":
		resolved, err := m.saveApplicationHome(value)
		if err != nil {
			return "", err
		}
		m.setupWorkspace.setupPendingHome = resolved
		return resolved, nil
	case "modelPath":
		resolved, err := m.saveModelPath(value)
		if err != nil {
			return "", err
		}
		m.setupWorkspace.setupPendingModel = resolved
		return resolved, nil
	default:
		return value, fmt.Errorf("unknown setup field %q", edit.field)
	}
}

func secretEditValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "[empty clears token]"
	}
	return "[hidden]"
}

func tokenNoticeValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "cleared"
	}
	return "set"
}

func isDigits(value string) bool {
	if value == "" {
		return true
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
