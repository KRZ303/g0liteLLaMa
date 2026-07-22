package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func (s *Server) handleRESTChatSessions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if s.commandBus == nil {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
			return
		}
		WriteActionJSON(w, s.commandBus.State().Chat)
	case http.MethodPost:
		var payload store.NewChatSessionPayload
		if !decodeRESTJSON(w, r, &payload) {
			return
		}
		s.dispatchRESTAction(w, r, store.ActionTypeNewChatSession, payload, http.StatusCreated)
	default:
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}

func (s *Server) handleRESTChatSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "chat session id is required", Code: ErrCodeBadRequest})
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.handleGetChatSession(w, r)
	case http.MethodPatch:
		var payload struct {
			Label string `json:"label"`
		}
		if !decodeRESTJSON(w, r, &payload) {
			return
		}
		s.dispatchRESTAction(w, r, store.ActionTypeRenameChatSession, store.RenameChatSessionPayload{ID: id, Label: payload.Label}, http.StatusOK)
	case http.MethodDelete:
		s.dispatchRESTAction(w, r, store.ActionTypeCloseChatSession, store.CloseChatSessionPayload{ID: id}, http.StatusOK)
	default:
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}

func (s *Server) handleRESTTaskCancel(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "task id is required", Code: ErrCodeBadRequest})
		return
	}
	var body struct {
		Message string `json:"message,omitempty"`
	}
	if r.Body != nil && r.ContentLength != 0 && !decodeRESTJSON(w, r, &body) {
		return
	}
	s.dispatchRESTAction(w, r, store.ActionTypeTaskCancel, store.TaskCancelPayload{TaskID: store.TaskID(id), Message: body.Message}, http.StatusOK)
}

func (s *Server) handleRESTRunnerStart(w http.ResponseWriter, r *http.Request) {
	if s.commandBus == nil {
		s.handleRunnerAction(w, r)
		return
	}
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "runner id is required", Code: ErrCodeBadRequest})
		return
	}
	s.dispatchRESTAction(w, r, store.ActionTypeRunnerStart, store.RunnerStartPayload{RunnerID: id}, http.StatusOK)
}

func (s *Server) dispatchRESTAction(w http.ResponseWriter, r *http.Request, typ store.ActionType, payload any, status int) {
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: err.Error(), Code: ErrCodeBadRequest})
		return
	}
	if typ == store.ActionTypeSettingsUpdate {
		if err := validateSettingsUpdate(raw); err != nil {
			WriteActionAPIError(w, err)
			return
		}
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusInternalServerError, Message: "generate action id", Code: ErrCodeInternal})
		return
	}
	env := store.ActionEnvelope{
		ID:      id,
		Type:    typ,
		Source:  store.SourceAPI,
		Payload: raw,
	}
	if typ == store.ActionTypeRunnerStart {
		s.handleRunnerStartAction(w, r, env)
		return
	}
	if typ == store.ActionTypeTaskCancel {
		taskID := taskIDForAction(env)
		if taskID == "" {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "task id is required", Code: ErrCodeBadRequest})
			return
		}
		var taskPayload store.TaskCancelPayload
		if err := json.Unmarshal(raw, &taskPayload); err != nil {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "decode task cancel payload", Code: ErrCodeBadRequest})
			return
		}
		if s.operations == nil {
			WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
			return
		}
		result, err := s.operations.Cancel(r.Context(), control.TaskCancellation{TaskID: taskID, Source: env.Source, Message: taskPayload.Message})
		if err != nil {
			WriteActionAPIError(w, operationActionAPIError(err))
			return
		}
		WriteActionJSONStatus(w, status, struct {
			ActionID store.ActionID      `json:"actionId"`
			TaskID   store.TaskID        `json:"taskId,omitempty"`
			Revision store.StateRevision `json:"revision"`
		}{ActionID: env.ID, TaskID: result.TaskID, Revision: result.Revision})
		return
	}
	newState, err := s.commandBus.Dispatch(r.Context(), env)
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("dispatch action: %w", &ActionAPIError{Status: http.StatusInternalServerError, Message: err.Error(), Code: ErrCodeInternal}))
		return
	}
	taskID := taskIDForAction(env)
	resp := struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId,omitempty"`
		Revision store.StateRevision `json:"revision"`
	}{
		ActionID: env.ID,
		TaskID:   taskID,
		Revision: newState.Revision,
	}
	WriteActionJSONStatus(w, status, resp)
}

func decodeRESTJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "application/json") {
		WriteActionAPIError(w, ErrActionUnsupportedMedia)
		return false
	}
	if err := decodeNativeRequestJSON(w, r, out); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, &ActionAPIError{Status: status, Message: err.Error(), Code: ErrCodeBadRequest})
		return false
	}
	return true
}
