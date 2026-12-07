package server

import (
	"errors"
	"net/http"

	"g0litellama/internal/platform"
)

const hostConfigurationPath = "/g0litellama/v1/host-configuration"

func (s *Server) handleFirstRunHostConfiguration(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if RequireActionMethod(w, r, http.MethodGet) {
		s.handleHostConfiguration(w, r)
	}
}

func (s *Server) handleHostConfiguration(w http.ResponseWriter, r *http.Request) {
	if s.hostConfiguration == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "host configuration is not configured"))
		return
	}
	switch r.Method {
	case http.MethodGet:
		configuration, err := s.hostConfiguration.Read()
		if err != nil {
			WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, err.Error()))
			return
		}
		WriteActionJSON(w, configuration)
	case http.MethodPatch:
		var update platform.HostConfigurationUpdate
		if !decodeRESTJSON(w, r, &update) {
			return
		}
		configuration, err := s.hostConfiguration.Update(update)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, platform.ErrInvalidHostConfiguration) {
				status = http.StatusBadRequest
			}
			WriteActionAPIError(w, actionAPIError(status, err.Error()))
			return
		}
		WriteActionJSON(w, configuration)
	default:
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}
