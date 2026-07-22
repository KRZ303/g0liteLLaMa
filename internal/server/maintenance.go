package server

import (
	"errors"
	"net/http"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
)

type MaintenanceResetRequest struct {
	Confirm string `json:"confirm"`
}

type ModelDeleteRequest struct {
	Confirm string   `json:"confirm"`
	IDs     []string `json:"ids"`
}

type RuntimeDeleteRequest struct {
	Confirm string `json:"confirm"`
}

type MaintenanceResetResponse struct {
	Cleared []string `json:"cleared"`
}

type ModelDeleteResponse struct {
	Models []catalog.Entry `json:"models"`
}

func (s *Server) handleMaintenanceReset(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	var request MaintenanceResetRequest
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	if request.Confirm != control.MaintenanceResetConfirmation {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "confirm must be " + control.MaintenanceResetConfirmation, Code: ErrCodeBadRequest})
		return
	}
	if s.maintenance == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "maintenance service is not configured"))
		return
	}
	if err := s.maintenance.Reset(r.Context()); err != nil {
		WriteActionAPIError(w, maintenanceActionAPIError(err))
		return
	}
	s.backendStatusMu.Lock()
	s.backendStatusCache = nil
	s.backendStatusAt = time.Time{}
	s.backendStatusMu.Unlock()
	WriteActionJSON(w, MaintenanceResetResponse{Cleared: []string{"app state", "runtime-config/backends.json"}})
}

func (s *Server) handleModelDelete(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	var request ModelDeleteRequest
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	if request.Confirm != control.ModelDeleteConfirmation {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "confirm must be " + control.ModelDeleteConfirmation, Code: ErrCodeBadRequest})
		return
	}
	if s.maintenance == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "maintenance service is not configured"))
		return
	}
	models, err := s.maintenance.DeleteModels(r.Context(), request.IDs)
	if err != nil {
		WriteActionAPIError(w, maintenanceActionAPIError(err))
		return
	}
	if s.commandBus != nil {
		if err := s.refreshStateProjections(r.Context()); err != nil {
			WriteActionAPIError(w, err)
			return
		}
	}
	WriteActionJSON(w, ModelDeleteResponse{Models: models})
}

func (s *Server) ensureNoActiveManagedRunners() error {
	if s.maintenance == nil {
		return actionAPIError(http.StatusServiceUnavailable, "maintenance service is not configured")
	}
	return maintenanceActionAPIError(s.maintenance.EnsureNoActiveManagedRunners())
}

func maintenanceActionAPIError(err error) error {
	if err == nil {
		return nil
	}
	var maintenanceErr *control.MaintenanceError
	if !errors.As(err, &maintenanceErr) {
		return actionAPIError(http.StatusInternalServerError, err.Error())
	}
	switch maintenanceErr.Kind {
	case control.MaintenanceUnavailable:
		return actionAPIError(http.StatusServiceUnavailable, maintenanceErr.Error())
	case control.MaintenanceInvalid:
		return actionAPIError(http.StatusBadRequest, maintenanceErr.Error())
	case control.MaintenanceConflict:
		return actionAPIError(http.StatusConflict, maintenanceErr.Error())
	default:
		return actionAPIError(http.StatusInternalServerError, maintenanceErr.Error())
	}
}
