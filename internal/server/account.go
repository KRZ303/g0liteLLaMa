package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"

	"g0litellama/internal/account"
	"g0litellama/internal/platform"
)

const (
	healthPath              = "/g0litellama/v1/health"
	accountPath             = "/g0litellama/v1/account"
	accountLoginPath        = "/g0litellama/v1/account/login"
	accountTrustedLoginPath = "/g0litellama/v1/account/trusted-login"
	accountLogoutPath       = "/g0litellama/v1/account/logout"
	accountPasswordPath     = "/g0litellama/v1/account/password"
	accountAPIKeyPath       = "/g0litellama/v1/account/api-key"
)

type accountCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type accountCreationRequest struct {
	accountCredentials
	Storage *platform.HostConfigurationUpdate `json:"storage,omitempty"`
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if s.firstRunSetup != nil {
			WriteActionJSON(w, map[string]bool{"configured": false})
			return
		}
		record, err := s.account.Load()
		if err != nil && !errors.Is(err, account.ErrNoAccount) {
			writeAccountError(w, err)
			return
		}
		WriteActionJSON(w, struct {
			Configured bool   `json:"configured"`
			Username   string `json:"username,omitempty"`
		}{Configured: err == nil, Username: record.Username})
	case http.MethodPost:
		if !desktopAuthenticated(r.Context()) {
			writeAccountForbidden(w, "account creation requires the desktop session")
			return
		}
		var input accountCreationRequest
		if !decodeAccountRequest(w, r, &input) {
			return
		}
		var err error
		switch {
		case s.firstRunSetup != nil:
			var storage platform.HostConfigurationUpdate
			if input.Storage != nil {
				storage = *input.Storage
				if storage == (platform.HostConfigurationUpdate{}) {
					writeAccountError(w, fmt.Errorf("%w: supply at least one storage folder or omit storage", platform.ErrInvalidHostConfiguration))
					return
				}
			}
			err = s.firstRunSetup(input.Username, input.Password, storage)
		case input.Storage != nil:
			WriteActionAPIError(w, actionAPIError(http.StatusConflict, "storage setup is only available before the first desktop account"))
			return
		default:
			err = s.account.Create(input.Username, input.Password)
		}
		if err != nil {
			writeAccountError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST")
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}

func (s *Server) handleAccountLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	var input accountCredentials
	if !decodeAccountRequest(w, r, &input) {
		return
	}
	record, err := s.account.Load()
	if err != nil || !record.CheckPassword(input.Password) || record.Username != input.Username {
		writeUnauthorized(w)
		return
	}
	s.writeLogin(w, r, record, netip.Addr{})
}

func (s *Server) handleAccountTrustedLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	if !s.canUseTrustedLogin(r) {
		writeUnauthorized(w)
		return
	}
	record, err := s.account.Load()
	if err != nil {
		writeAccountError(w, err)
		return
	}
	s.writeLogin(w, r, record, networkPeer(r.Context()))
}

func (s *Server) writeLogin(w http.ResponseWriter, r *http.Request, record account.Record, trustedPeer netip.Addr) {
	token, err := s.startLogin(record.SessionVersion(), trustedPeer)
	if err != nil {
		writeAccountError(w, err)
		return
	}
	setSessionCookie(w, r, token, 0)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAccountLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	session := requestLogin(r.Context())
	if session == nil {
		writeAccountForbidden(w, "sign out requires a login session")
		return
	}
	s.loginMu.Lock()
	delete(s.logins, session.tokenHash)
	session.cancel()
	s.loginMu.Unlock()
	setSessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAccountPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		w.Header().Set("Allow", http.MethodPatch)
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	var input struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decodeAccountRequest(w, r, &input) {
		return
	}
	if err := s.account.ChangePassword(input.CurrentPassword, input.NewPassword); err != nil {
		writeAccountError(w, err)
		return
	}
	s.revokeOutdatedLogins()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAccountAPIKey(w http.ResponseWriter, r *http.Request) {
	var key string
	var err error
	switch r.Method {
	case http.MethodGet:
		var record account.Record
		record, err = s.account.Load()
		key = record.APIKey
	case http.MethodPost:
		key, err = s.account.RotateAPIKey()
	default:
		w.Header().Set("Allow", "GET, POST")
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	if err != nil {
		writeAccountError(w, err)
		return
	}
	WriteActionJSON(w, struct {
		APIKey string `json:"apiKey"`
	}{APIKey: key})
}

func decodeAccountRequest(w http.ResponseWriter, r *http.Request, output any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	err := decodeNativeRequestJSON(w, r, output)
	if err == nil {
		return true
	}
	if errors.Is(err, errNativeRequestTooLarge) {
		WriteActionAPIError(w, actionAPIError(http.StatusRequestEntityTooLarge, "account request body too large"))
	} else {
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, "invalid account request"))
	}
	return false
}

func writeAccountForbidden(w http.ResponseWriter, message string) {
	WriteActionAPIError(w, &ActionAPIError{Status: http.StatusForbidden, Message: message, Code: ErrCodeUnauthorized})
}

func writeAccountError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, account.ErrInvalidCredentials):
		writeAccountForbidden(w, "invalid current password")
	case errors.Is(err, account.ErrPasswordTooShort):
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, account.ErrPasswordTooShort.Error()))
	case errors.Is(err, account.ErrInvalidInput):
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, "invalid account fields"))
	case errors.Is(err, account.ErrAccountExists):
		WriteActionAPIError(w, actionAPIError(http.StatusConflict, "account already exists"))
	case errors.Is(err, platform.ErrInvalidHostConfiguration):
		WriteActionAPIError(w, &ActionAPIError{
			Status: http.StatusBadRequest, Message: err.Error(), Code: "invalid_storage_path",
		})
	case errors.Is(err, account.ErrNoAccount):
		writeUnauthorized(w)
	default:
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "account operation failed"))
	}
}

func isAccountPath(route string) bool {
	return route == accountPath || route == accountLoginPath || route == accountTrustedLoginPath || route == accountLogoutPath ||
		route == accountPasswordPath || route == accountAPIKeyPath
}
