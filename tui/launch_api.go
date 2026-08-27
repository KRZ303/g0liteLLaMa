package tui

import (
	"context"
	"fmt"
	"net/http"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/apidata"
)

// --- Discovery ---

type apiDiscoveryResponse struct {
	Discovery apidata.Discovery `json:"discovery"`
}

// fetchLaunchDiscovery performs the discovery round trip. It runs inside a
// tea.Cmd, never inside Update, and always uses the model context.
func fetchLaunchDiscovery(ctx context.Context, client *apiclient.Client) (apidata.Discovery, error) {
	if client == nil {
		return apidata.Discovery{}, nil
	}
	var resp apiDiscoveryResponse
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/launch/discovery", nil, &resp); err != nil {
		return apidata.Discovery{}, fmt.Errorf("discovery: %w", err)
	}
	return resp.Discovery, nil
}

// applyLaunchDiscovery folds a completed discovery fetch into the model.
func (m *Model) applyLaunchDiscovery(discovery apidata.Discovery, err error) {
	if err != nil {
		m.launchDiscoveryError = err.Error()
		return
	}
	first := !m.launchDiscoveryLoaded
	m.launchDiscovery = discovery
	m.launchDiscoveryLoaded = true
	m.launchDiscoveryError = ""
	m.launchModels = append([]apidata.CatalogEntry(nil), discovery.Models...)
	m.llamaRuntimeVariants = fromLaunchVariants(discovery.Variants)
	m.wizardProfiles = launchProfilesToStore(discovery.Profiles)
	m.backendReadiness = discovery.BackendReadiness
	if first {
		m.applyWizardProfile(launchProfileToStore(apidata.ProfileFromSelection(discovery.DefaultSelection)))
	}
	m.normalizeWizardSelection()
}

// --- Planning ---

type apiPlanResponse struct {
	Plan struct {
		ID   string `json:"id"`
		Spec struct {
			ID      string                        `json:"id"`
			Role    string                        `json:"role"`
			Runtime string                        `json:"runtime"`
			Backend string                        `json:"backend"`
			ModelID string                        `json:"modelId"`
			Host    string                        `json:"host"`
			Port    int                           `json:"port"`
			Device  string                        `json:"device,omitempty"`
			LiteRT  *apidata.LaunchLiteRTSettings `json:"litert,omitempty"`
		} `json:"spec"`
		Argv           []string                   `json:"argv"`
		DisplayCommand string                     `json:"displayCommand"`
		Warnings       []string                   `json:"warnings"`
		Blockers       []string                   `json:"blockers"`
		RequestedPort  int                        `json:"requestedPort,omitempty"`
		BlockedPort    int                        `json:"blockedPort,omitempty"`
		Recovery       *apidata.RecoveryCandidate `json:"recovery,omitempty"`
	} `json:"plan"`
}

func (m Model) apiClientPlan(selection apidata.Selection) (apidata.Plan, error) {
	var resp apiPlanResponse
	_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost, "/g0litellama/v1/launch/plans", selection, &resp)
	if err != nil {
		return apidata.Plan{}, err
	}
	plan := apiPlanToLaunchPlan(m, resp)
	if len(plan.Blockers) > 0 {
		return plan, fmt.Errorf("%s", joinNonEmpty(plan.Blockers, "; "))
	}
	return plan, nil
}

// apiPlanToLaunchPlan converts the HTTP plan response to a apidata.Plan.
func apiPlanToLaunchPlan(m Model, resp apiPlanResponse) apidata.Plan {
	spec := apidata.RunnerSpec{
		ID:      resp.Plan.Spec.ID,
		Role:    resp.Plan.Spec.Role,
		Runtime: resp.Plan.Spec.Runtime,
		Backend: resp.Plan.Spec.Backend,
		ModelID: resp.Plan.Spec.ModelID,
		Host:    resp.Plan.Spec.Host,
		Port:    resp.Plan.Spec.Port,
		Device:  resp.Plan.Spec.Device,
		Command: append([]string(nil), resp.Plan.Argv...),
	}
	// Derive model catalog entry from discovered models.
	model := m.lookupCatalogEntry(spec.ModelID)
	return apidata.Plan{
		ID:             resp.Plan.ID,
		Spec:           spec,
		Argv:           append([]string(nil), resp.Plan.Argv...),
		DisplayCommand: resp.Plan.DisplayCommand,
		Warnings:       append([]string(nil), resp.Plan.Warnings...),
		Blockers:       append([]string(nil), resp.Plan.Blockers...),
		RequestedPort:  resp.Plan.RequestedPort,
		BlockedPort:    resp.Plan.BlockedPort,
		Model:          model,
		LiteRT:         resp.Plan.Spec.LiteRT,
	}
}

func (m Model) lookupCatalogEntry(modelID string) apidata.CatalogEntry {
	for _, entry := range m.launchModels {
		if entry.ID == modelID {
			return entry
		}
	}
	for _, entry := range m.models {
		if entry.ID == modelID {
			return entry
		}
	}
	return apidata.CatalogEntry{ID: modelID}
}

// --- Launch (Consume + Create Runner) ---

type apiLaunchRequest struct {
	PlanID string `json:"planId"`
}

type apiLaunchResponse struct {
	ActionID string `json:"actionId"`
	TaskID   string `json:"taskId"`
	RunnerID string `json:"runnerId"`
	Revision int64  `json:"revision"`
}

func (m Model) apiClientLaunch(planID string, modelID string) error {
	req := apiLaunchRequest{PlanID: planID}
	var resp apiLaunchResponse
	_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost, "/g0litellama/v1/launches", req, &resp)
	if err != nil {
		return err
	}
	// The runner will appear via mirror/SSE; no immediate snapshot needed.
	_ = modelID
	return nil
}

// --- Profiles ---

type apiProfilesListResponse struct {
	Profiles []apidata.Profile `json:"profiles"`
}

type apiProfileResponse struct {
	Profile apidata.Profile `json:"profile"`
}

func (m *Model) apiClientSaveProfile(profile apidata.Profile) error {
	var resp apiProfileResponse
	_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost, "/g0litellama/v1/launch/profiles", profile, &resp)
	if err != nil {
		return err
	}
	// Update local mirror with canonical response.
	m.upsertLocalWizardProfile(launchProfileToStore(resp.Profile))
	return nil
}

func (m Model) apiClientResetProfile(key apidata.ProfileKey) error {
	_, err := m.apiClient.RequestJSON(m.ctx, http.MethodPost, "/g0litellama/v1/launch/profiles/reset", key, nil)
	if err != nil {
		return err
	}
	return nil
}

// --- Recovery ---

type apiRecoveryCandidatesResponse struct {
	Candidates []apidata.RecoveryCandidate `json:"candidates"`
}

func (m Model) apiClientRecoveryCandidates() ([]apidata.RecoveryCandidate, error) {
	var resp apiRecoveryCandidatesResponse
	_, err := m.apiClient.RequestJSON(m.ctx, http.MethodGet, "/g0litellama/v1/launch/recovery", nil, &resp)
	if err != nil {
		return nil, err
	}
	return resp.Candidates, nil
}

func (m Model) apiClientRecover(confirmationID string) error {
	_, err := m.apiClient.RequestBytes(m.ctx, http.MethodPost, "/g0litellama/v1/launch/recovery/"+confirmationID, nil)
	if err != nil {
		return err
	}
	return nil
}

// apiRecoveryFinder returns a zombieRunnerFinder that calls the recovery API.
func (m Model) apiRecoveryFinder() zombieRunnerFinder {
	return func(ctx context.Context) []zombieRunner {
		candidates, err := m.apiClientRecoveryCandidates()
		if err != nil {
			m.launchDiscoveryError = "recovery candidates: " + err.Error()
			return nil
		}
		return candidates
	}
}

// apiRecoveryKiller returns a zombieRunnerKiller that calls the recovery API.
func (m Model) apiRecoveryKiller() zombieRunnerKiller {
	return func(ctx context.Context, candidate zombieRunner) error {
		return m.apiClientRecover(candidate.ConfirmationID)
	}
}

func joinNonEmpty(values []string, sep string) string {
	result := ""
	for _, v := range values {
		if v != "" {
			if result != "" {
				result += sep
			}
			result += v
		}
	}
	return result
}
