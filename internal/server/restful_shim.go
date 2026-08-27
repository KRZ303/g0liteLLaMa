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
		s.dispatchRESTChatCreate(w, r, payload)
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
		var payload chatSessionPatchRequest
		if !decodeRESTJSON(w, r, &payload) {
			return
		}
		s.dispatchRESTChatPatch(w, r, id, payload)
	case http.MethodDelete:
		var payload struct {
			ExpectedRevision *uint64 `json:"expectedRevision"`
		}
		if !decodeRESTJSON(w, r, &payload) {
			return
		}
		if payload.ExpectedRevision == nil {
			WriteActionAPIError(w, badActionRequest("expectedRevision is required"))
			return
		}
		s.dispatchRESTChatDelete(w, r, id, *payload.ExpectedRevision)
	default:
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}

type nullableFloat64 struct {
	Set   bool
	Value *float64
}

func (value *nullableFloat64) UnmarshalJSON(data []byte) error {
	value.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		value.Value = nil
		return nil
	}
	var decoded float64
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	value.Value = &decoded
	return nil
}

type nullableInt struct {
	Set   bool
	Value *int
}

func (value *nullableInt) UnmarshalJSON(data []byte) error {
	value.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		value.Value = nil
		return nil
	}
	var decoded int
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	value.Value = &decoded
	return nil
}

type chatSessionPatchRequest struct {
	ExpectedRevision *uint64              `json:"expectedRevision"`
	Label            *string              `json:"label,omitempty"`
	RunnerID         *string              `json:"runnerId,omitempty"`
	Messages         *[]store.ChatMessage `json:"messages,omitempty"`
	Draft            *string              `json:"draft,omitempty"`
	SystemPrompt     *string              `json:"systemPrompt,omitempty"`
	TargetRole       *string              `json:"targetRole,omitempty"`
	Temperature      nullableFloat64      `json:"temperature,omitempty"`
	TopP             nullableFloat64      `json:"topP,omitempty"`
	TopK             nullableInt          `json:"topK,omitempty"`
	Seed             nullableInt          `json:"seed,omitempty"`
	MaxTokens        nullableInt          `json:"maxTokens,omitempty"`
	Stream           *bool                `json:"stream,omitempty"`
	Thinking         *bool                `json:"thinking,omitempty"`
	ReasoningEffort  *string              `json:"reasoningEffort,omitempty"`
	ThinkingText     *string              `json:"thinkingText,omitempty"`
	ShowThinking     *bool                `json:"showThinking,omitempty"`
	ScrollOffset     *int                 `json:"scrollOffset,omitempty"`
	ScrollPinned     *bool                `json:"scrollPinned,omitempty"`
	Busy             *bool                `json:"busy,omitempty"`
	Status           *string              `json:"status,omitempty"`
	AssistantIndex   *int                 `json:"assistantIndex,omitempty"`
}

type chatSessionMutationResponse struct {
	ActionID store.ActionID      `json:"actionId"`
	Revision store.StateRevision `json:"revision"`
	Session  store.ChatSession   `json:"session"`
}

func (s *Server) dispatchRESTChatCreate(w http.ResponseWriter, r *http.Request, payload store.NewChatSessionPayload) {
	if s.commandBus == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "command bus not available"))
		return
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	env := store.ActionEnvelope{ID: id, Type: store.ActionTypeNewChatSession, Source: store.SourceAPI, Payload: store.MustPayload(payload)}
	state, err := s.commandBus.Dispatch(r.Context(), env)
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("dispatch action: %w", err))
		return
	}
	WriteActionJSONStatus(w, http.StatusCreated, chatSessionMutationResponse{ActionID: id, Revision: state.Revision, Session: state.Chat.Sessions[string(id)]})
}

func (s *Server) dispatchRESTChatPatch(w http.ResponseWriter, r *http.Request, id string, patch chatSessionPatchRequest) {
	if s.commandBus == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "command bus not available"))
		return
	}
	if patch.ExpectedRevision == nil {
		WriteActionAPIError(w, badActionRequest("expectedRevision is required"))
		return
	}
	current, ok := s.commandBus.State().Chat.Sessions[id]
	if !ok {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Message: "chat session not found", Code: ErrCodeNotFound})
		return
	}
	payload := mergedChatSessionUpdate(current, patch)
	if err := validateChatUpdate(payload); err != nil {
		WriteActionAPIError(w, err)
		return
	}
	if err := validateChatUpdateIndex(store.MustPayload(payload), payload, nil); err != nil {
		WriteActionAPIError(w, err)
		return
	}
	actionID, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	state, err := s.commandBus.Dispatch(r.Context(), store.ActionEnvelope{ID: actionID, Type: store.ActionTypeUpdateChatSession, Source: store.SourceAPI, Payload: store.MustPayload(payload)})
	if err != nil {
		writeChatMutationError(w, err)
		return
	}
	WriteActionJSON(w, chatSessionMutationResponse{ActionID: actionID, Revision: state.Revision, Session: state.Chat.Sessions[id]})
}

func mergedChatSessionUpdate(session store.ChatSession, patch chatSessionPatchRequest) store.UpdateChatSessionPayload {
	payload := store.UpdateChatSessionPayload{
		ID: session.ID, ExpectedRevision: patch.ExpectedRevision, Label: session.Label,
		RunnerID: session.RunnerID, Messages: session.Messages, Draft: session.Draft,
		SystemPrompt: session.SystemPrompt, TargetRole: session.TargetRole,
		Temperature: session.Temperature, TopP: session.TopP, TopK: session.TopK, Seed: session.Seed, MaxTokens: session.MaxTokens,
		Stream: session.Stream, Thinking: session.Thinking, ReasoningEffort: session.ReasoningEffort, ThinkingText: session.ThinkingText,
		ShowThinking: session.ShowThinking, ScrollOffset: session.ScrollOffset,
		ScrollPinned: session.ScrollPinned, Busy: session.Busy, Status: session.Status,
		AssistantIndex: session.AssistantIndex,
	}
	if patch.Label != nil {
		payload.Label = *patch.Label
	}
	if patch.RunnerID != nil {
		payload.RunnerID = *patch.RunnerID
	}
	if patch.Messages != nil {
		payload.Messages = append([]store.ChatMessage(nil), (*patch.Messages)...)
	}
	if patch.Draft != nil {
		payload.Draft = *patch.Draft
	}
	if patch.SystemPrompt != nil {
		payload.SystemPrompt = *patch.SystemPrompt
	}
	if patch.TargetRole != nil {
		payload.TargetRole = *patch.TargetRole
	}
	if patch.Temperature.Set {
		payload.Temperature = patch.Temperature.Value
	}
	if patch.TopP.Set {
		payload.TopP = patch.TopP.Value
	}
	if patch.TopK.Set {
		payload.TopK = patch.TopK.Value
	}
	if patch.Seed.Set {
		payload.Seed = patch.Seed.Value
	}
	if patch.MaxTokens.Set {
		payload.MaxTokens = patch.MaxTokens.Value
	}
	if patch.Stream != nil {
		payload.Stream = *patch.Stream
	}
	if patch.ReasoningEffort != nil {
		payload.ReasoningEffort = strings.ToLower(strings.TrimSpace(*patch.ReasoningEffort))
		if payload.ReasoningEffort != "" {
			payload.Thinking = payload.ReasoningEffort != "none"
		}
	}
	if patch.Thinking != nil {
		payload.Thinking = *patch.Thinking
	}
	if patch.ThinkingText != nil {
		payload.ThinkingText = *patch.ThinkingText
	}
	if patch.ShowThinking != nil {
		payload.ShowThinking = *patch.ShowThinking
	}
	if patch.ScrollOffset != nil {
		payload.ScrollOffset = *patch.ScrollOffset
	}
	if patch.ScrollPinned != nil {
		payload.ScrollPinned = *patch.ScrollPinned
	}
	if patch.Busy != nil {
		payload.Busy = *patch.Busy
	}
	if patch.Status != nil {
		payload.Status = *patch.Status
	}
	if patch.AssistantIndex != nil {
		payload.AssistantIndex = *patch.AssistantIndex
	}
	return payload
}

func (s *Server) dispatchRESTChatDelete(w http.ResponseWriter, r *http.Request, id string, expected uint64) {
	if s.commandBus == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "command bus not available"))
		return
	}
	if _, ok := s.commandBus.State().Chat.Sessions[id]; !ok {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Message: "chat session not found", Code: ErrCodeNotFound})
		return
	}
	actionID, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	state, err := s.commandBus.Dispatch(r.Context(), store.ActionEnvelope{ID: actionID, Type: store.ActionTypeCloseChatSession, Source: store.SourceAPI, Payload: store.MustPayload(store.CloseChatSessionPayload{ID: id, ExpectedRevision: &expected})})
	if err != nil {
		writeChatMutationError(w, err)
		return
	}
	WriteActionJSON(w, struct {
		ActionID store.ActionID      `json:"actionId"`
		Revision store.StateRevision `json:"revision"`
		Chat     store.ChatState     `json:"chat"`
	}{ActionID: actionID, Revision: state.Revision, Chat: state.Chat})
}

func (s *Server) handleRESTChatSessionSelect(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "command bus not available"))
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.commandBus.State().Chat.Sessions[id]; !ok {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Message: "chat session not found", Code: ErrCodeNotFound})
		return
	}
	actionID, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	state, err := s.commandBus.Dispatch(r.Context(), store.ActionEnvelope{ID: actionID, Type: store.ActionTypeSelectChatSession, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectChatSessionPayload{ID: id})})
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("dispatch action: %w", err))
		return
	}
	WriteActionJSON(w, struct {
		ActionID store.ActionID      `json:"actionId"`
		Revision store.StateRevision `json:"revision"`
		Session  store.ChatSession   `json:"session"`
	}{ActionID: actionID, Revision: state.Revision, Session: state.Chat.Sessions[id]})
}

func writeChatMutationError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrChatRevisionConflict) {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusConflict, Message: err.Error(), Code: "revision_conflict"})
		return
	}
	WriteActionAPIError(w, fmt.Errorf("dispatch action: %w", err))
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
