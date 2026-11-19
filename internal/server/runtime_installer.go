package server

import (
	"net/http"
	"strings"

	"g0litellama/internal/control"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

func (s *Server) handleRuntimeInstalls(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.runtimeInstaller == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "runtime installer is not configured"))
		return
	}
	candidates, err := s.runtimeInstaller.List(r.Context())
	if err != nil {
		WriteActionAPIError(w, err)
		return
	}
	// Keep the candidate list available if hardware detection fails.
	inventory, _ := s.hardwareCollector.Inventory(r.Context())
	WriteActionJSON(w, struct {
		Candidates []runtimeinstaller.Candidate `json:"candidates"`
		UVState    string                       `json:"uvState"`
	}{
		Candidates: runtimeinstaller.RecommendCandidates(candidates, inventory),
		UVState:    s.runtimeInstaller.UVState(),
	})
}

func (s *Server) handleRuntimeInstall(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "runtime key is required", Code: ErrCodeBadRequest})
		return
	}
	if !s.runtimeInstallCandidateExists(w, r, key) {
		return
	}
	s.startRuntimeInstallerOperation(w, r, key, store.TaskKindRuntimeInstall)
}

func (s *Server) handleRuntimeSelect(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	if s.runtimeInstaller == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "runtime installer is not configured"))
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "runtime key is required", Code: ErrCodeBadRequest})
		return
	}
	candidate, err := s.runtimeInstaller.Select(r.Context(), key)
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: err.Error(), Code: ErrCodeBadRequest})
		return
	}
	WriteActionJSON(w, struct {
		Candidate any `json:"candidate"`
	}{Candidate: candidate})
}

func (s *Server) handleRuntimeInstallResource(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodDelete) {
		return
	}
	var request RuntimeDeleteRequest
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	if request.Confirm != control.RuntimeDeleteConfirmation {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "confirm must be " + control.RuntimeDeleteConfirmation, Code: ErrCodeBadRequest})
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "runtime key is required", Code: ErrCodeBadRequest})
		return
	}
	if !s.runtimeInstallCandidateExists(w, r, key) {
		return
	}
	if err := s.ensureNoActiveManagedRunners(); err != nil {
		WriteActionAPIError(w, err)
		return
	}
	s.startRuntimeInstallerOperation(w, r, key, store.TaskKindRuntimeDelete)
}

func (s *Server) runtimeInstallCandidateExists(w http.ResponseWriter, r *http.Request, key string) bool {
	if s.runtimeInstaller == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "runtime installer is not configured"))
		return false
	}
	candidates, err := s.runtimeInstaller.List(r.Context())
	if err != nil {
		WriteActionAPIError(w, err)
		return false
	}
	for _, candidate := range candidates {
		if candidate.Key == key {
			return true
		}
	}
	WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "runtime candidate " + key + " not found", Code: ErrCodeBadRequest})
	return false
}

func (s *Server) startRuntimeInstallerOperation(w http.ResponseWriter, r *http.Request, key string, kind store.TaskKind) {
	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusInternalServerError, Message: "generate action id", Code: ErrCodeInternal})
		return
	}
	request := control.OperationRequest{ID: id, Source: store.SourceAPI}
	var op control.Operation
	if kind == store.TaskKindRuntimeDelete {
		op, err = s.operations.DeleteRuntime(r.Context(), request, key)
	} else {
		op, err = s.operations.InstallRuntime(r.Context(), request, key)
	}
	if err != nil {
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	op.Start()
	go finishOperation(op)
	WriteActionJSON(w, struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId"`
		Revision store.StateRevision `json:"revision"`
	}{ActionID: op.ActionID, TaskID: op.TaskID, Revision: op.Revision})
}
