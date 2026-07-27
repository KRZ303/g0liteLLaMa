package tui

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"g0litellama/tui/apidata"
)

// runnerAPIResponse is a runner returned by the HTTP API.
type runnerAPIResponse struct {
	ID              string            `json:"id"`
	Runtime         string            `json:"runtime"`
	Role            string            `json:"role"`
	Backend         string            `json:"backend"`
	Device          string            `json:"device,omitempty"`
	Executable      string            `json:"executable,omitempty"`
	Version         string            `json:"version,omitempty"`
	ModelPath       string            `json:"modelPath,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	Host            string            `json:"host,omitempty"`
	Port            int               `json:"port,omitempty"`
	Launch          bool              `json:"launch"`
	Verbose         bool              `json:"verbose"`
	State           string            `json:"state"`
	PID             int               `json:"pid,omitempty"`
	Command         []string          `json:"command,omitempty"`
	Capabilities    map[string]string `json:"capabilities,omitempty"`
	LastError       string            `json:"lastError,omitempty"`
	LogSequence     uint64            `json:"logSequence,omitempty"`
	Detail          string            `json:"detail,omitempty"`
	Health          string            `json:"health"`
	HealthFailures  int               `json:"healthFailures"`
	RestartPolicy   string            `json:"restartPolicy"`
	RestartAttempts int               `json:"restartAttempts"`
}

func (r runnerAPIResponse) toControl() apidata.RunnerSnapshot {
	return apidata.RunnerSnapshot{
		ID:              r.ID,
		Runtime:         r.Runtime,
		Role:            r.Role,
		Backend:         r.Backend,
		Device:          r.Device,
		Executable:      r.Executable,
		Version:         r.Version,
		ModelPath:       r.ModelPath,
		ModelID:         r.ModelID,
		Host:            r.Host,
		Port:            r.Port,
		Launch:          r.Launch,
		Verbose:         r.Verbose,
		State:           r.State,
		PID:             r.PID,
		Command:         r.Command,
		Capabilities:    r.Capabilities,
		LastError:       r.LastError,
		LogSequence:     r.LogSequence,
		Detail:          r.Detail,
		Health:          r.Health,
		HealthFailures:  r.HealthFailures,
		RestartPolicy:   r.RestartPolicy,
		RestartAttempts: r.RestartAttempts,
	}
}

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
	return m.startRunnerTaskHTTP(action, id)
}

// startRunnerTaskHTTP issues a runner action through the HTTP API.
func (m Model) startRunnerTaskHTTP(action string, id string) (Model, tea.Cmd, bool) {
	return m, func() tea.Msg {
		ctx := context.Background()
		path := fmt.Sprintf("/g0litellama/v1/runners/%s/%s", id, action)
		var result struct {
			Runner runnerAPIResponse `json:"runner"`
		}
		_, err := m.apiClient.RequestJSON(ctx, http.MethodPost, path, nil, &result)
		if err != nil {
			return runnerActionMsg{action: action, id: id, err: err}
		}
		return runnerActionMsg{
			action: action,
			id:     id,
			err:    nil,
		}
	}, true
}

func (m Model) startWizardRunnerTask() (Model, tea.Cmd) {
	plan, err := m.wizardRunnerPlan()
	if err != nil {
		return m, func() tea.Msg {
			return runnerCreateMsg{label: m.launchWorkspace.state.role, err: err}
		}
	}
	// Submit the plan identity to the launch endpoint; the server owns
	// consume + runner creation.
	m.invalidateWizardPlan()
	return m, m.startWizardRunnerTaskLaunches(plan)
}

// startWizardRunnerTaskLaunches submits the plan identity to the launch endpoint.
// The server validates, consumes, and creates the runner.
func (m Model) startWizardRunnerTaskLaunches(plan apidata.Plan) tea.Cmd {
	return func() tea.Msg {
		if err := m.apiClientLaunch(plan.ID, plan.Model.ID); err != nil {
			return runnerCreateMsg{label: plan.Model.ID, err: err}
		}
		// Pull the new runner into the mirror before reporting creation, so the
		// runners page renders the row in the same update that selects it.
		// This round trip runs inside the command, never inside Update.
		if m.mirror != nil {
			_ = m.mirror.Refresh(m.ctx)
		}
		return runnerCreateMsg{label: plan.Model.ID, runner: apidata.RunnerSnapshot{
			ID:    plan.Spec.ID,
			State: "creating",
		}}
	}
}

// startWizardRunnerTaskHTTP creates and starts a runner through the HTTP API.
func (m Model) startWizardRunnerTaskHTTP(spec apidata.RunnerSpec, entry apidata.CatalogEntry) (Model, tea.Cmd) {
	return m, func() tea.Msg {
		ctx := context.Background()
		body := map[string]any{
			"id":               spec.ID,
			"runtime":          spec.Runtime,
			"role":             spec.Role,
			"backend":          spec.Backend,
			"device":           spec.Device,
			"executable":       spec.Executable,
			"modelPath":        spec.ModelPath,
			"modelId":          spec.ModelID,
			"host":             spec.Host,
			"port":             spec.Port,
			"launch":           spec.Launch,
			"upstream":         spec.Upstream,
			"commandLine":      spec.CommandLine,
			"huggingfaceToken": spec.HuggingFaceToken,
			"verbose":          spec.Verbose,
			"restartPolicy":    spec.RestartPolicy,
		}
		// Remove empty fields
		for k, v := range body {
			if s, ok := v.(string); ok && s == "" {
				delete(body, k)
			}
		}

		var result struct {
			Runner runnerAPIResponse `json:"runner"`
		}
		_, err := m.apiClient.RequestJSON(ctx, http.MethodPost, "/g0litellama/v1/runners", body, &result)
		if err != nil {
			return runnerCreateMsg{label: entry.ID, err: err}
		}
		return runnerCreateMsg{
			label:  entry.ID,
			runner: result.Runner.toControl(),
			err:    nil,
		}
	}
}

func (m Model) runnerUpdateCmd(
	runner apidata.RunnerSnapshot,
	field string,
	value string,
	patch apidata.RunnerPatch,
) tea.Cmd {
	return m.runnerUpdateCmdHTTP(runner, field, value, patch)
}

// runnerUpdateCmdHTTP issues a runner update through the HTTP API.
func (m Model) runnerUpdateCmdHTTP(
	runner apidata.RunnerSnapshot,
	field string,
	value string,
	patch apidata.RunnerPatch,
) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		body := controlRunnerPatchToJSON(patch)
		path := fmt.Sprintf("/g0litellama/v1/runners/%s", runner.ID)
		var result struct {
			Runner runnerAPIResponse `json:"runner"`
		}
		_, err := m.apiClient.RequestJSON(ctx, http.MethodPatch, path, body, &result)
		if err != nil {
			return runnerUpdateMsg{field: field, value: value, runner: runner, err: err}
		}
		updated := result.Runner.toControl()
		if updated.ID == "" {
			updated = runner
		}
		return runnerUpdateMsg{
			field:  field,
			value:  value,
			runner: updated,
			err:    nil,
		}
	}
}

func (m Model) dashboardRouteCmd(role string, runner apidata.RunnerSnapshot) tea.Cmd {
	return m.dashboardRouteCmdHTTP(role, runner)
}

// dashboardRouteCmdHTTP issues a route change through the HTTP API.
func (m Model) dashboardRouteCmdHTTP(role string, runner apidata.RunnerSnapshot) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		path := fmt.Sprintf("/g0litellama/v1/runners/%s/route", runner.ID)
		body := map[string]string{"role": role}
		var result struct {
			Runner runnerAPIResponse `json:"runner"`
		}
		_, err := m.apiClient.RequestJSON(ctx, http.MethodPost, path, body, &result)
		if err != nil {
			return dashboardRouteMsg{role: role, runner: runner, err: err}
		}
		updated := result.Runner.toControl()
		if updated.ID == "" {
			updated = runner
		}
		return dashboardRouteMsg{role: role, runner: updated, err: nil}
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
	if message.entry.ID == "" {
		id := message.entry.ID
		if id == "" {
			id = message.id
		}
		return "downloaded model " + id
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

func runnerEditPatch(edit runnerEdit) (apidata.RunnerPatch, string, error) {
	value := strings.TrimSpace(edit.value)
	switch edit.field {
	case "port":
		port, err := strconv.Atoi(value)
		if err != nil || port <= 0 {
			return apidata.RunnerPatch{}, value, fmt.Errorf("port must be a positive integer")
		}
		return apidata.RunnerPatch{Port: &port}, strconv.Itoa(port), nil
	case "host":
		return apidata.RunnerPatch{Host: value}, value, nil
	case "modelId":
		return apidata.RunnerPatch{ModelID: value}, value, nil
	case "modelPath":
		return apidata.RunnerPatch{ModelPath: value}, value, nil
	case "executable":
		return apidata.RunnerPatch{Executable: value}, value, nil
	case "upstream":
		return apidata.RunnerPatch{Upstream: value}, value, nil
	case "commandLine":
		return apidata.RunnerPatch{CommandLine: &value}, value, nil
	case "huggingFaceToken":
		return apidata.RunnerPatch{HuggingFaceToken: &value}, tokenNoticeValue(value), nil
	default:
		return apidata.RunnerPatch{}, value, fmt.Errorf("unknown runner field %q", edit.field)
	}
}

func (m *Model) applySetupEdit(edit setupEdit) (string, error) {
	value := strings.TrimSpace(edit.value)
	switch edit.field {
	case "nextcloudSource":
		m.setupWorkspace.setupSourceURL = value
		return setupSourceNoticeValue(value), nil
	case "applicationHome":
		// Optimistic: the write goes out as a tea.Cmd and hostConfigSaveMsg
		// reports a rejection instead of blocking Update on the round trip.
		m.setupWorkspace.setupPendingHome = value
		m.queueCmd(m.hostConfigSaveCmd(hostConfigFieldHome, value))
		return value, nil
	case "modelPath":
		m.setupWorkspace.setupPendingModel = value
		m.queueCmd(m.hostConfigSaveCmd(hostConfigFieldModel, value))
		return value, nil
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

// controlRunnerPatchToJSON converts a apidata.RunnerPatch to a JSON-serializable
// map for the HTTP PATCH handler.
func controlRunnerPatchToJSON(patch apidata.RunnerPatch) map[string]any {
	body := make(map[string]any)
	if patch.Runtime != "" {
		body["runtime"] = patch.Runtime
	}
	if patch.Role != "" {
		body["role"] = patch.Role
	}
	if patch.Backend != "" {
		body["backend"] = patch.Backend
	}
	if patch.Device != nil {
		body["device"] = *patch.Device
	}
	if patch.Executable != "" {
		body["executable"] = patch.Executable
	}
	if patch.ModelPath != "" {
		body["modelPath"] = patch.ModelPath
	}
	if patch.ModelID != "" {
		body["modelId"] = patch.ModelID
	}
	if patch.Host != "" {
		body["host"] = patch.Host
	}
	if patch.Port != nil {
		body["port"] = *patch.Port
	}
	if patch.Launch != nil {
		body["launch"] = *patch.Launch
	}
	if patch.Upstream != "" {
		body["upstream"] = patch.Upstream
	}
	if len(patch.Command) > 0 {
		body["command"] = patch.Command
	}
	if patch.CommandLine != nil {
		body["commandLine"] = *patch.CommandLine
	}
	if patch.HuggingFaceToken != nil {
		body["huggingfaceToken"] = *patch.HuggingFaceToken
	}
	if patch.Verbose != nil {
		body["verbose"] = *patch.Verbose
	}
	if patch.RestartPolicy != "" {
		body["restartPolicy"] = patch.RestartPolicy
	}
	return body
}
