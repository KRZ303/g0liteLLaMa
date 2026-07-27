package tui

import (
	"context"
	"net/http"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/apidata"
)

// --- Runtime install candidates from HTTP ---

type apiRuntimeInstallsResponse struct {
	Candidates []apidata.RuntimeInstallCandidate `json:"candidates"`
}

// --- Hardware from HTTP ---

type apiHardwareResponse = apidata.HardwareInventory

// --- Backend readiness from HTTP ---

type apiBackendReadinessResponse = apidata.BackendReadinessReport

// --- Host configuration from HTTP ---

type apiHostConfigurationResponse struct {
	ApplicationHome struct {
		Current         string `json:"current"`
		SavedNextStart  string `json:"savedNextStart"`
		Source          string `json:"source"`
		OverrideActive  bool   `json:"overrideActive"`
		RestartRequired bool   `json:"restartRequired"`
	} `json:"applicationHome"`
	ModelFolder struct {
		Current         string `json:"current"`
		SavedNextStart  string `json:"savedNextStart"`
		Source          string `json:"source"`
		OverrideActive  bool   `json:"overrideActive"`
		RestartRequired bool   `json:"restartRequired"`
	} `json:"modelFolder"`
	Database struct {
		Path           string `json:"path"`
		Source         string `json:"source"`
		OverrideActive bool   `json:"overrideActive"`
	} `json:"database"`
	LiteRTRuntimes struct {
		Path           string `json:"path"`
		Source         string `json:"source"`
		OverrideActive bool   `json:"overrideActive"`
	} `json:"liteRTRuntimes"`
	LlamaRuntimes struct {
		Path           string `json:"path"`
		Source         string `json:"source"`
		OverrideActive bool   `json:"overrideActive"`
	} `json:"llamaRuntimes"`
	BackendConfig struct {
		Path           string `json:"path"`
		Source         string `json:"source"`
		OverrideActive bool   `json:"overrideActive"`
	} `json:"backendConfig"`
	ConfigPath string `json:"configPath"`
}

// --- Models from HTTP ---

type apiModelsResponse struct {
	Models []apidata.CatalogEntry `json:"models"`
}

// setupData is the result of one setup-projection fetch cycle. Each field is
// applied only when its own request succeeded, so a single failing endpoint
// does not wipe the rest of the page.
type setupData struct {
	hardware     apidata.HardwareInventory
	hardwareOK   bool
	readiness    apidata.BackendReadinessReport
	readinessOK  bool
	candidates   []apidata.RuntimeInstallCandidate
	candidatesOK bool
	models       []apidata.CatalogEntry
	modelsOK     bool
	hostConfig   *apiHostConfigurationResponse
	err          error
}

func (d *setupData) note(err error) {
	if err != nil && d.err == nil {
		d.err = err
	}
}

// fetchSetupData performs the setup projection round trips. It runs inside a
// tea.Cmd, never inside Update, and always uses the model context.
func fetchSetupData(ctx context.Context, client *apiclient.Client) setupData {
	var data setupData
	if client == nil {
		return data
	}

	var installs apiRuntimeInstallsResponse
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/runtime-installs", nil, &installs); err != nil {
		data.note(err)
	} else {
		data.candidates = installs.Candidates
		data.candidatesOK = true
	}

	var inventory apidata.HardwareInventory
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/hardware", nil, &inventory); err != nil {
		data.note(err)
	} else {
		data.hardware = inventory
		data.hardwareOK = true
	}

	var readiness apidata.BackendReadinessReport
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/backend-readiness", nil, &readiness); err != nil {
		data.note(err)
	} else {
		data.readiness = readiness
		data.readinessOK = true
	}

	var models apiModelsResponse
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/models", nil, &models); err != nil {
		data.note(err)
	} else {
		data.models = models.Models
		data.modelsOK = true
	}

	var hostConfig apiHostConfigurationResponse
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/host-configuration", nil, &hostConfig); err != nil {
		data.note(err)
	} else {
		data.hostConfig = &hostConfig
	}

	return data
}

// applySetupData folds a completed fetch into the model.
func (m *Model) applySetupData(data setupData) {
	if data.candidatesOK {
		m.runtimeInstallCandidates = data.candidates
	}
	if data.hardwareOK {
		m.hardwareInventory = data.hardware
	}
	if data.readinessOK {
		m.backendReadiness = data.readiness
		// Backend override/visibility evidence comes from the same server report.
		m.backendStatus = apidata.NewBackendStatus(data.readiness)
	}
	if data.modelsOK {
		m.models = data.models
	}
	if data.hostConfig != nil {
		m.apiHostConfig = data.hostConfig
	}
	m.clampSetupSelection()
	m.normalizeWizardSelection()
}

// --- Runtime install/select HTTP actions ---

type apiRuntimeInstallSelectResponse struct {
	ActionID string `json:"actionId"`
	TaskID   string `json:"taskId"`
	Revision int64  `json:"revision"`
}

type apiRuntimeSelectResponse struct {
	Candidate apidata.RuntimeInstallCandidate `json:"candidate"`
}

func (m Model) apiStartRuntimeInstall(key string) tea.Cmd {
	return func() tea.Msg {
		var resp apiRuntimeInstallSelectResponse
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost,
			"/g0litellama/v1/runtime-installs/"+key+"/install", nil, &resp)
		if err != nil {
			return runtimeInstallMsg{action: "install", key: key, err: err}
		}
		return runtimeInstallMsg{action: "install", key: key}
	}
}

func (m Model) apiStartRuntimeSelect(key string) tea.Cmd {
	return func() tea.Msg {
		var resp apiRuntimeSelectResponse
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost,
			"/g0litellama/v1/runtime-installs/"+key+"/select", nil, &resp)
		if err != nil {
			return runtimeInstallMsg{action: "select", key: key, err: err}
		}
		return runtimeInstallMsg{action: "select", key: key, candidate: resp.Candidate}
	}
}

// --- Model download HTTP action ---

type apiModelDownloadResponse struct {
	ActionID string `json:"actionId"`
	TaskID   string `json:"taskId"`
	Revision int64  `json:"revision"`
}

func (m Model) apiStartModelDownload(id string, source apidata.DownloadSource) tea.Cmd {
	return func() tea.Msg {
		body := map[string]any{"id": id}
		if source.Type != "" {
			body["source"] = source
		}
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost,
			"/g0litellama/v1/models/download", body, nil)
		if err != nil {
			return modelDownloadMsg{id: id, ids: []string{id}, err: err}
		}
		return modelDownloadMsg{id: id, ids: []string{id}}
	}
}

// --- Backend probe HTTP action ---

type apiBackendProbeRequest struct {
	Probes     []apiProbeSpec `json:"probes,omitempty"`
	MarkFailed bool           `json:"markFailed"`
}

type apiProbeSpec struct {
	Runtime string   `json:"runtime"`
	Backend string   `json:"backend"`
	Command []string `json:"command,omitempty"`
	Model   string   `json:"model,omitempty"`
}

func (m Model) apiStartBackendProbe(markFailed bool) tea.Cmd {
	return func() tea.Msg {
		body := apiBackendProbeRequest{MarkFailed: markFailed}
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost,
			"/g0litellama/v1/backend-probes", body, nil)
		if err != nil {
			return backendProbeMsg{markFailed: markFailed, err: err}
		}
		return backendProbeMsg{markFailed: markFailed}
	}
}

// --- Model delete HTTP action ---

type apiModelDeleteRequest struct {
	Confirm string   `json:"confirm"`
	IDs     []string `json:"ids"`
}

type apiModelDeleteResponse struct {
	Models []apidata.CatalogEntry `json:"models"`
}

func (m Model) apiDeleteModel(id string) tea.Cmd {
	return func() tea.Msg {
		body := apiModelDeleteRequest{
			Confirm: apidata.ModelDeleteConfirmation,
			IDs:     []string{id},
		}
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost,
			"/g0litellama/v1/models/delete", body, nil)
		if err != nil {
			return setupMaintenanceMsg{action: "model-delete", payload: id, err: err}
		}
		return setupMaintenanceMsg{action: "model-delete", payload: id}
	}
}

// --- Runtime delete HTTP action ---

type apiRuntimeDeleteRequest struct {
	Confirm string `json:"confirm"`
}

func (m Model) apiDeleteRuntime(key string) tea.Cmd {
	return func() tea.Msg {
		body := apiRuntimeDeleteRequest{Confirm: apidata.RuntimeDeleteConfirmation}
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodDelete,
			"/g0litellama/v1/runtime-installs/"+key, body, nil)
		if err != nil {
			return setupMaintenanceMsg{action: "runtime-delete", payload: key, err: err}
		}
		return setupMaintenanceMsg{action: "runtime-delete", payload: key}
	}
}

// --- Factory reset HTTP action ---

type apiMaintenanceResetRequest struct {
	Confirm string `json:"confirm"`
}

type apiMaintenanceResetResponse struct {
	Cleared []string `json:"cleared"`
}

func (m Model) apiFactoryReset() tea.Cmd {
	return func() tea.Msg {
		body := apiMaintenanceResetRequest{Confirm: apidata.MaintenanceResetConfirmation}
		_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost,
			"/g0litellama/v1/maintenance/reset", body, nil)
		if err != nil {
			return setupMaintenanceMsg{action: "factory-reset", err: err}
		}
		return setupMaintenanceMsg{action: "factory-reset"}
	}
}

// --- Backend override HTTP action ---

type apiBackendOverrideRequest struct {
	Runtime  string `json:"runtime"`
	Backend  string `json:"backend"`
	Action   string `json:"action"`
	Revision uint64 `json:"revision"`
}

type apiBackendOverrideResponse struct {
	Override      string `json:"override"`
	Revision      uint64 `json:"revision"`
	StateRevision uint64 `json:"stateRevision,omitempty"`
}

func (m Model) apiApplyBackendOverride(runtimeName string, backend string, action string) (apidata.BackendOverrideResult, error) {
	body := apiBackendOverrideRequest{
		Runtime:  runtimeName,
		Backend:  backend,
		Action:   action,
		Revision: m.backendStatus.Revision(),
	}
	var resp apiBackendOverrideResponse
	_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPatch,
		"/g0litellama/v1/backend-overrides", body, &resp)
	if err != nil {
		return apidata.BackendOverrideResult{}, err
	}
	return apidata.BackendOverrideResult{
		Override: resp.Override,
		Revision: resp.Revision,
	}, nil
}

// Task cancellation runs off the Bubble Tea event loop on the model context;
// see cancelTaskCmd in async_actions.go. It used to POST synchronously on
// context.Background(), so Ctrl-C could not interrupt it.

// --- Host configuration save HTTP ---

type apiHostConfigUpdateRequest struct {
	ApplicationHome *string `json:"applicationHome,omitempty"`
	ModelFolder     *string `json:"modelFolder,omitempty"`
}

// Host-configuration writes run off the Bubble Tea event loop; see
// hostConfigSaveCmd in async_actions.go.
