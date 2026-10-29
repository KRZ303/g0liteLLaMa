package server

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/launch"
	"g0litellama/internal/launchrecovery"
	"g0litellama/internal/store"
)

type launchPlanResponse struct {
	ID             string                    `json:"id,omitempty"`
	ExpiresAt      *time.Time                `json:"expiresAt,omitempty"`
	Spec           launchRunnerSpecResponse  `json:"spec"`
	Argv           []string                  `json:"argv"`
	DisplayCommand string                    `json:"displayCommand"`
	Upstream       string                    `json:"upstream,omitempty"`
	RequestedPort  int                       `json:"requestedPort,omitempty"`
	BlockedPort    int                       `json:"blockedPort,omitempty"`
	Warnings       []string                  `json:"warnings"`
	Blockers       []string                  `json:"blockers"`
	Recovery       *launchrecovery.Candidate `json:"recovery,omitempty"`
}

type launchRunnerSpecResponse struct {
	ID      string                  `json:"id,omitempty"`
	Role    string                  `json:"role,omitempty"`
	Runtime string                  `json:"runtime,omitempty"`
	Backend string                  `json:"backend,omitempty"`
	ModelID string                  `json:"modelId,omitempty"`
	Host    string                  `json:"host,omitempty"`
	Port    int                     `json:"port,omitempty"`
	Device  string                  `json:"device,omitempty"`
	LiteRT  *control.LiteRTSettings `json:"litert,omitempty"`
}

func (s *Server) handleLaunchDiscovery(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) || !s.requireLaunchService(w) {
		return
	}
	discovery, err := s.launchService.Discover(r.Context())
	if err != nil {
		WriteActionAPIError(w, launchAPIError(err))
		return
	}
	WriteActionJSON(w, struct {
		Discovery launch.Discovery `json:"discovery"`
	}{Discovery: discovery})
}

func (s *Server) handleLaunchPlans(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) || !s.requireLaunchService(w) {
		return
	}
	var selection launch.Selection
	if !decodeRESTJSON(w, r, &selection) {
		return
	}
	plan, err := s.launchService.Plan(r.Context(), selection)
	if err != nil {
		WriteActionAPIError(w, launchAPIError(err))
		return
	}
	response := publicLaunchPlan(plan)
	if plan.BlockedPort > 0 && s.launchRecovery != nil && !s.managedRunnerOwnsPort(plan.BlockedPort) {
		response.Recovery, _ = s.launchRecovery.CandidateForPlannedPort(r.Context(), plan.BlockedPort)
	}
	WriteActionJSON(w, struct {
		Plan launchPlanResponse `json:"plan"`
	}{Plan: response})
}

func (s *Server) managedRunnerOwnsPort(port int) bool {
	if s.runnerController == nil {
		return false
	}
	for _, runner := range s.runnerController.Snapshot().Runners {
		if !runner.Launch || runner.Port != port {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(runner.State)) {
		case "running", "starting", "restarting":
			return true
		}
	}
	return false
}

func (s *Server) handleLaunch(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) || !s.requireLaunchService(w) {
		return
	}
	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	var request struct {
		PlanID string `json:"planId"`
	}
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	if strings.TrimSpace(request.PlanID) == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "planId is required", Code: ErrCodeBadRequest})
		return
	}
	plan, err := s.launchService.Consume(r.Context(), request.PlanID)
	if err != nil {
		WriteActionAPIError(w, launchAPIError(err))
		return
	}
	if s.launchRecovery != nil {
		s.launchRecovery.AllowExecutable(plan.Spec.Executable)
	}
	actionID, err := generateID()
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusInternalServerError, Message: "generate action id", Code: ErrCodeInternal})
		return
	}
	op, err := s.operations.CreateAndStartRunner(r.Context(), control.OperationRequest{ID: actionID, Source: store.SourceAPI}, plan.Spec)
	if err != nil {
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	op.Start()
	go finishOperation(op)
	WriteActionJSONStatus(w, http.StatusAccepted, struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId"`
		RunnerID string              `json:"runnerId"`
		Revision store.StateRevision `json:"revision"`
	}{ActionID: op.ActionID, TaskID: op.TaskID, RunnerID: plan.Spec.ID, Revision: op.Revision})
}

func (s *Server) handleLaunchProfiles(w http.ResponseWriter, r *http.Request) {
	if !s.requireLaunchService(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		profiles := s.launchService.Profiles()
		if profiles == nil {
			profiles = []launch.Profile{}
		}
		WriteActionJSON(w, struct {
			Profiles []launch.Profile `json:"profiles"`
		}{Profiles: profiles})
	case http.MethodPost:
		var profile launch.Profile
		if !decodeRESTJSON(w, r, &profile) {
			return
		}
		profile = launch.NormalizeProfile(profile)
		profile, err := s.launchService.SaveProfileCanonicalContext(r.Context(), profile)
		if err != nil {
			WriteActionAPIError(w, launchAPIError(err))
			return
		}
		WriteActionJSON(w, struct {
			Profile launch.Profile `json:"profile"`
		}{Profile: profile})
	default:
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}

func (s *Server) handleLaunchProfileReset(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) || !s.requireLaunchService(w) {
		return
	}
	var key launch.ProfileKey
	if !decodeRESTJSON(w, r, &key) {
		return
	}
	if err := s.launchService.ResetProfileContext(r.Context(), key); err != nil {
		WriteActionAPIError(w, launchAPIError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLaunchRecoveryCandidates(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) || !s.requireLaunchRecovery(w) {
		return
	}
	candidates, err := s.launchRecovery.Candidates(r.Context())
	if err != nil {
		WriteActionAPIError(w, recoveryAPIError(err))
		return
	}
	WriteActionJSON(w, struct {
		Candidates []launchrecovery.Candidate `json:"candidates"`
	}{Candidates: candidates})
}

func (s *Server) handleLaunchRecover(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) || !s.requireLaunchRecovery(w) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxNativeRequestBytes))
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusRequestEntityTooLarge, Message: "request body too large", Code: ErrCodeBadRequest})
		return
	}
	if len(bytes.TrimSpace(body)) != 0 {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "request body must be empty", Code: ErrCodeBadRequest})
		return
	}
	id := r.PathValue("confirmationId")
	if strings.TrimSpace(id) == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "confirmationId is required", Code: ErrCodeBadRequest})
		return
	}
	result, err := s.launchRecovery.Recover(r.Context(), id)
	if err != nil {
		WriteActionAPIError(w, recoveryAPIError(err))
		return
	}
	WriteActionJSON(w, result)
}

func publicLaunchPlan(plan launch.Plan) launchPlanResponse {
	response := launchPlanResponse{
		ID: plan.ID,
		Spec: launchRunnerSpecResponse{
			ID: plan.Spec.ID, Role: plan.Spec.Role, Runtime: plan.Spec.Runtime, Backend: plan.Spec.Backend,
			ModelID: plan.Spec.ModelID, Host: plan.Spec.Host, Port: plan.Spec.Port, Device: plan.Spec.Device,
			LiteRT: clonePublicLiteRTSettings(plan.Spec.LiteRT),
		},
		Argv: nonNilStrings(plan.Argv), DisplayCommand: plan.DisplayCommand,
		RequestedPort: plan.RequestedPort, BlockedPort: plan.BlockedPort,
		Warnings: nonNilStrings(plan.Warnings), Blockers: nonNilStrings(plan.Blockers),
	}
	if !plan.ExpiresAt.IsZero() {
		expiresAt := plan.ExpiresAt
		response.ExpiresAt = &expiresAt
	}
	response.Upstream = safeLoopbackUpstream(plan.Spec, plan.Upstream)
	return response
}

func clonePublicLiteRTSettings(settings *control.LiteRTSettings) *control.LiteRTSettings {
	if settings == nil {
		return nil
	}
	clone := *settings
	clone.UpstreamDefaults = append([]string(nil), settings.UpstreamDefaults...)
	if clone.UpstreamDefaults == nil {
		clone.UpstreamDefaults = []string{}
	}
	return &clone
}

func nonNilStrings(values []string) []string {
	result := append([]string(nil), values...)
	if result == nil {
		return []string{}
	}
	return result
}

func safeLoopbackUpstream(spec control.RunnerSpec, planned string) string {
	if spec.Host != "127.0.0.1" || spec.Port < 1 || spec.Port > 65535 {
		return ""
	}
	safe := "http://127.0.0.1:" + strconv.Itoa(spec.Port)
	parsed, err := url.Parse(planned)
	if err != nil || parsed.String() != safe {
		return ""
	}
	return safe
}

func (s *Server) requireLaunchService(w http.ResponseWriter) bool {
	if s.launchService != nil {
		return true
	}
	WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "launch service is not configured", Code: "launch_unavailable"})
	return false
}

func (s *Server) requireLaunchRecovery(w http.ResponseWriter) bool {
	if s.launchRecovery != nil {
		return true
	}
	WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "launch recovery is not configured", Code: "launch_recovery_unavailable"})
	return false
}

func launchAPIError(err error) error {
	switch {
	case errors.Is(err, launch.ErrPlanNotFound), errors.Is(err, launch.ErrPlanExpired), errors.Is(err, launch.ErrPlanStale), errors.Is(err, launch.ErrPlanInUse):
		return &ActionAPIError{Status: http.StatusConflict, Message: "launch plan is stale; request a new plan", Code: "launch_plan_stale"}
	case strings.Contains(err.Error(), "not configured"):
		return &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "launch service dependency is unavailable", Code: "launch_unavailable"}
	case errors.Is(err, launch.ErrInvalid):
		return &ActionAPIError{Status: http.StatusBadRequest, Message: err.Error(), Code: "launch_invalid"}
	case isLaunchValidationError(err):
		return &ActionAPIError{Status: http.StatusBadRequest, Message: err.Error(), Code: "launch_invalid"}
	default:
		log.Printf("launch request failed: %v", err)
		return &ActionAPIError{Status: http.StatusInternalServerError, Message: "launch request failed", Code: ErrCodeInternal}
	}
}

func isLaunchValidationError(err error) bool {
	message := err.Error()
	for _, prefix := range []string{
		"unsupported runtime ", "unsupported role ", "LiteRT-LM does not support ", "backend is required",
		"no downloaded ", "no installed ", "no verified ", "launch port must be ", "port ",
		"no available port near ", "unsupported option ", "option ", "custom argument ",
	} {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return strings.Contains(message, " is not compatible with ")
}

func recoveryAPIError(err error) error {
	switch {
	case errors.Is(err, launchrecovery.ErrConfirmationNotFound):
		return &ActionAPIError{Status: http.StatusNotFound, Message: err.Error(), Code: "recovery_confirmation_not_found"}
	case errors.Is(err, launchrecovery.ErrPermissionDenied):
		return &ActionAPIError{Status: http.StatusForbidden, Message: err.Error(), Code: "recovery_permission_denied"}
	case errors.Is(err, launchrecovery.ErrConfirmationExpired), errors.Is(err, launchrecovery.ErrConfirmationUsed), errors.Is(err, launchrecovery.ErrRecoveryInProgress):
		return &ActionAPIError{Status: http.StatusConflict, Message: err.Error(), Code: "recovery_confirmation_stale"}
	case errors.Is(err, launchrecovery.ErrProcessChanged), errors.Is(err, launchrecovery.ErrProcessNotEligible), errors.Is(err, launchrecovery.ErrResidue):
		return &ActionAPIError{Status: http.StatusConflict, Message: err.Error(), Code: "recovery_refused"}
	default:
		return &ActionAPIError{Status: http.StatusInternalServerError, Message: "launch recovery failed", Code: "recovery_failed"}
	}
}
