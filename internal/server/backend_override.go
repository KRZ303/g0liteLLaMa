package server

import (
	"errors"
	"net/http"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func (s *Server) handleBackendOverride(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPatch) {
		return
	}
	if s.backendOverrides == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "backend overrides are not configured"))
		return
	}
	var request control.BackendOverrideRequest
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	request.Source = store.SourceAPI
	result, err := s.backendOverrides.Apply(r.Context(), request)
	if err != nil {
		var overrideErr *control.BackendOverrideError
		if errors.As(err, &overrideErr) {
			switch overrideErr.Kind {
			case control.BackendOverrideInvalid:
				WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, overrideErr.Error()))
			case control.BackendOverrideConflict:
				WriteActionAPIError(w, actionAPIError(http.StatusConflict, overrideErr.Error()))
			default:
				WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, overrideErr.Error()))
			}
			return
		}
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, err.Error()))
		return
	}
	WriteActionJSON(w, result)
}
