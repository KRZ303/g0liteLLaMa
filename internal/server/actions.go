package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/proxyroute"
	"g0litellama/internal/runnerbackend"
	"g0litellama/internal/store"
)

var actionIDReader = rand.Reader.Read

func generateID() (store.ActionID, error) {
	b := make([]byte, 16)
	n, err := actionIDReader(b)
	if err != nil {
		return "", err
	}
	if n != len(b) {
		return "", fmt.Errorf("read %d random bytes, want %d", n, len(b))
	}
	return store.ActionID(hex.EncodeToString(b)), nil
}

func validatePublicAction(env store.ActionEnvelope) error {
	if strings.TrimSpace(string(env.Type)) == "" {
		return badActionRequest("action type is required")
	}
	if err := validatePublicActionSource(env.Source); err != nil {
		return err
	}
	if env.ID != "" && strings.TrimSpace(string(env.ID)) == "" {
		return badActionRequest("action id must not be blank")
	}
	if env.CorrelationID != "" && strings.TrimSpace(string(env.CorrelationID)) == "" {
		return badActionRequest("correlationId must not be blank")
	}
	if env.ParentID != "" && strings.TrimSpace(string(env.ParentID)) == "" {
		return badActionRequest("parentId must not be blank")
	}

	switch env.Type {
	case store.ActionTypeNewChatSession:
		var payload store.NewChatSessionPayload
		return decodePublicActionPayload(env.Payload, &payload)
	case store.ActionTypeSelectChatSession:
		var payload store.SelectChatSessionPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return requireActionID("id", payload.ID)
	case store.ActionTypeRenameChatSession:
		var payload store.RenameChatSessionPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionID("id", payload.ID); err != nil {
			return err
		}
		if payload.ExpectedRevision == nil {
			return badActionRequest("expectedRevision is required")
		}
		return requireActionText("label", payload.Label)
	case store.ActionTypeCloseChatSession:
		var payload store.CloseChatSessionPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionID("id", payload.ID); err != nil {
			return err
		}
		if payload.ExpectedRevision == nil {
			return badActionRequest("expectedRevision is required")
		}
		return nil
	case store.ActionTypeUpdateChatSession:
		var payload store.UpdateChatSessionPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := validateChatUpdate(payload); err != nil {
			return err
		}
		return validateChatUpdateIndex(env.Payload, payload, nil)
	case store.ActionTypeSelectTab:
		var payload store.SelectTabPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if !validSettingsTab(payload.TabID) {
			return badActionRequest("tab_id is not supported")
		}
		return nil
	case store.ActionTypeWizard:
		var payload store.WizardStatePayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return validateWizardState(payload)
	case store.ActionTypeSettingsUpdate:
		return validateSettingsUpdate(env.Payload)
	case store.ActionTypeProxyRequestStart:
		var payload store.ProxyRequestStartPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionText("method", payload.Method); err != nil {
			return err
		}
		if !strings.HasPrefix(payload.Path, "/") {
			return badActionRequest("path must be absolute")
		}
		if !validRunnerRole(payload.Role) {
			return badActionRequest("role must be main, embedding, reranking, or decision")
		}
		return nil
	case store.ActionTypeProxyResponseChunk:
		var payload store.ProxyResponseChunkPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionText("correlationId", payload.CorrelationID); err != nil {
			return err
		}
		if payload.DataBytes < 0 || payload.Index < 0 {
			return badActionRequest("dataBytes and index must be non-negative")
		}
		return nil
	case store.ActionTypeProxyResponseEnd:
		var payload store.ProxyResponseEndPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionText("correlationId", payload.CorrelationID); err != nil {
			return err
		}
		if payload.StatusCode < http.StatusContinue || payload.StatusCode > 599 {
			return badActionRequest("statusCode must be between 100 and 599")
		}
		if payload.TotalBytes < 0 || payload.ChunkCount < 0 {
			return badActionRequest("totalBytes and chunkCount must be non-negative")
		}
		return nil
	case store.ActionTypeProxyResponseError:
		var payload store.ProxyResponseErrorPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionText("correlationId", payload.CorrelationID); err != nil {
			return err
		}
		return requireActionText("error", payload.Error)
	case store.ActionTypeRunnerStart:
		var payload store.RunnerStartPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return requireActionID("runnerId", payload.RunnerID)
	case store.ActionTypeTaskCreate:
		var payload store.TaskCreatePayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return validateTaskCreate(payload)
	case store.ActionTypeTaskProgress:
		var payload taskProgressActionPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionText("taskId", string(payload.TaskID)); err != nil {
			return err
		}
		if payload.Progress == nil || payload.Progress.Percent == nil {
			return badActionRequest("progress.percent is required")
		}
		if *payload.Progress.Percent < 0 || *payload.Progress.Percent > 100 {
			return badActionRequest("progress.percent must be between 0 and 100")
		}
		if payload.Progress.Completed != nil && *payload.Progress.Completed < 0 {
			return badActionRequest("progress.completed must not be negative")
		}
		if payload.Progress.Total != nil && *payload.Progress.Total < 0 {
			return badActionRequest("progress.total must not be negative")
		}
		if payload.Progress.Completed != nil && payload.Progress.Total != nil && *payload.Progress.Completed > *payload.Progress.Total {
			return badActionRequest("progress.completed must not exceed progress.total")
		}
		return nil
	case store.ActionTypeTaskComplete:
		var payload store.TaskCompletePayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return requireActionText("taskId", string(payload.TaskID))
	case store.ActionTypeTaskFail:
		var payload store.TaskFailPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		if err := requireActionText("taskId", string(payload.TaskID)); err != nil {
			return err
		}
		return requireActionText("error", payload.Error)
	case store.ActionTypeTaskCancel:
		var payload store.TaskCancelPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return requireActionText("taskId", string(payload.TaskID))
	case store.ActionTypeRunnerRegistrySet:
		var payload store.RunnerRegistrySetPayload
		if err := decodePublicActionPayload(env.Payload, &payload); err != nil {
			return err
		}
		return validateRunnerRegistry(payload.Registry)
	case store.ActionTypeProjectionRefresh, store.ActionTypePrepareInteractive:
		return &ActionAPIError{Status: http.StatusBadRequest, Message: "projection refresh is server-only", Code: ErrCodeUnsupported}
	case store.ActionTypeModelSuggestionDismiss:
		return &ActionAPIError{Status: http.StatusBadRequest, Message: "model suggestion dismissal is server-only", Code: ErrCodeUnsupported}
	default:
		return badActionRequest(fmt.Sprintf("unknown action type %q", env.Type))
	}
}

type taskProgressActionPayload struct {
	TaskID   store.TaskID `json:"taskId"`
	Progress *struct {
		Percent       *float64 `json:"percent"`
		Completed     *int     `json:"completed,omitempty"`
		Total         *int     `json:"total,omitempty"`
		Message       string   `json:"message,omitempty"`
		Indeterminate bool     `json:"indeterminate,omitempty"`
	} `json:"progress"`
	Message string `json:"message,omitempty"`
}

func validatePublicActionSource(source store.ActionSource) error {
	switch source {
	case store.SourceAPI, store.SourceTUI, store.SourceTask, store.SourceOpenAI, store.SourceSystem:
		return nil
	default:
		return badActionRequest("source is not supported")
	}
}

func decodePublicActionPayload(raw json.RawMessage, target any) error {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || trimmed[0] != '{' {
		return badActionRequest("payload must be an object")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return badActionRequest("decode action payload")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return badActionRequest("payload must contain one JSON object")
	}
	return nil
}

func requireActionID(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return badActionRequest(name + " is required")
	}
	return nil
}

func requireActionText(name, value string) error {
	return requireActionID(name, value)
}

func badActionRequest(message string) *ActionAPIError {
	return &ActionAPIError{Status: http.StatusBadRequest, Message: message, Code: ErrCodeBadRequest}
}

func validateChatUpdate(payload store.UpdateChatSessionPayload) error {
	if err := requireActionID("id", payload.ID); err != nil {
		return err
	}
	if payload.ExpectedRevision == nil {
		return badActionRequest("expectedRevision is required")
	}
	if payload.TargetRole != "" && !validSettingsRole(payload.TargetRole) {
		return badActionRequest("targetRole must be main, embedding, or reranking")
	}
	if payload.MaxTokens != nil && *payload.MaxTokens <= 0 {
		return badActionRequest("maxTokens must be positive")
	}
	if payload.TopK != nil && *payload.TopK <= 0 {
		return badActionRequest("topK must be positive")
	}
	if payload.Seed != nil && *payload.Seed < 0 {
		return badActionRequest("seed must be non-negative")
	}
	if !validChatReasoningEffort(payload.ReasoningEffort) {
		return badActionRequest("reasoningEffort must be empty, none, minimal, low, medium, high, or xhigh")
	}
	if payload.ScrollOffset < 0 {
		return badActionRequest("scrollOffset must be non-negative")
	}
	if payload.AssistantIndex < -1 {
		return badActionRequest("assistantIndex is outside messages")
	}
	for _, message := range payload.Messages {
		switch message.Role {
		case "system", "user", "assistant", "tool", "error":
		default:
			return badActionRequest("messages.role is not supported")
		}
		switch message.Status {
		case "", store.ChatMessageStatusFinal, store.ChatMessageStatusPartial, store.ChatMessageStatusInterrupted, store.ChatMessageStatusError:
		default:
			return badActionRequest("messages.status is not supported")
		}
	}
	switch payload.Status {
	case "", "idle", "processing", "responding", "completed", "error", "interrupted":
		return nil
	default:
		return badActionRequest("status is not supported")
	}
}

func validChatReasoningEffort(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "none", "minimal", "low", "medium", "high", "xhigh":
		return true
	default:
		return false
	}
}

func validateChatUpdateIndex(raw json.RawMessage, payload store.UpdateChatSessionPayload, current *store.ChatSession) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return badActionRequest("decode action payload")
	}
	index, indexKnown := payload.AssistantIndex, false
	if _, present := fields["assistantIndex"]; present {
		indexKnown = true
	} else if current != nil {
		index, indexKnown = current.AssistantIndex, true
	}
	messageCount, messagesKnown := 0, false
	if _, present := fields["messages"]; present {
		messageCount, messagesKnown = len(payload.Messages), true
	} else if current != nil {
		messageCount, messagesKnown = len(current.Messages), true
	}
	if indexKnown && messagesKnown && index != -1 && index >= messageCount {
		return badActionRequest("assistantIndex is outside messages")
	}
	return nil
}

func validatePublicActionAgainstState(env store.ActionEnvelope, state store.AppState) error {
	if env.Type != store.ActionTypeUpdateChatSession {
		return nil
	}
	var payload store.UpdateChatSessionPayload
	if err := json.Unmarshal(env.Payload, &payload); err != nil || payload.ExpectedRevision == nil {
		return nil
	}
	session, ok := state.Chat.Sessions[payload.ID]
	if !ok || session.Revision != *payload.ExpectedRevision {
		// Let the command bus return the authoritative revision conflict.
		return nil
	}
	return validateChatUpdateIndex(env.Payload, payload, &session)
}

func validateWizardState(payload store.WizardStatePayload) error {
	if payload.Profile.Runtime != "" {
		if err := validateWizardProfile(payload.Profile, "profile"); err != nil {
			return err
		}
	}
	if payload.Runtime != "" && payload.Runtime != "litert" && payload.Runtime != "llamacpp" {
		return badActionRequest("runtime must be litert or llamacpp")
	}
	if payload.Backend != "" && !validSettingsBackend(payload.Backend) {
		return badActionRequest("backend is not supported")
	}
	if payload.Role != "" && !validRunnerRole(payload.Role) {
		return badActionRequest("role must be main, embedding, reranking, or decision")
	}
	for key := range payload.OptionOverrides {
		if strings.TrimSpace(key) == "" {
			return badActionRequest("optionOverrides keys must not be blank")
		}
	}
	return nil
}

func validateWizardProfile(profile store.WizardState, field string) error {
	if profile.Runtime != "" && profile.Runtime != "litert" && profile.Runtime != "llamacpp" {
		return badActionRequest(field + ".runtime must be litert or llamacpp")
	}
	if profile.Backend != "" && !validSettingsBackend(profile.Backend) {
		return badActionRequest(field + ".backend is not supported")
	}
	if profile.Role != "" && !validRunnerRole(profile.Role) {
		return badActionRequest(field + ".role must be main, embedding, reranking, or decision")
	}
	for key := range profile.OptionOverrides {
		if strings.TrimSpace(key) == "" {
			return badActionRequest(field + ".optionOverrides keys must not be blank")
		}
	}
	return nil
}

func validateTaskCreate(payload store.TaskCreatePayload) error {
	if payload.TaskID != "" && strings.TrimSpace(string(payload.TaskID)) == "" {
		return badActionRequest("taskId must not be blank")
	}
	if err := requireActionText("kind", string(payload.Kind)); err != nil {
		return err
	}
	if !validTaskKind(payload.Kind) {
		return badActionRequest("kind is not supported")
	}
	if payload.Status != "" && !validTaskStatus(payload.Status) {
		return badActionRequest("status is not supported")
	}
	return requireActionText("statePath", string(payload.StatePath))
}

func validTaskKind(kind store.TaskKind) bool {
	switch kind {
	case store.TaskKindRunnerStart, store.TaskKindRuntimeInstall, store.TaskKindRuntimeDelete, store.TaskKindModelDownload, store.TaskKindBackendProbe:
		return true
	default:
		return false
	}
}

func validTaskStatus(status store.TaskStatus) bool {
	switch status {
	case store.TaskPending, store.TaskRunning, store.TaskCompleted, store.TaskFailed, store.TaskCancelled:
		return true
	default:
		return false
	}
}

func validateRunnerRegistry(registry store.RunnerRegistry) error {
	if registry.Version != store.RunnerRegistryVersion {
		return badActionRequest("registry.version is not supported")
	}
	if registry.ServiceRoutesInitialized {
		return badActionRequest("service route initialization is server-owned")
	}
	runnerIDs := make(map[string]struct{}, len(registry.Runners))
	for _, runner := range registry.Runners {
		if runner.SourcePath != "" || runner.Autostart || runner.Projector != "" {
			return badActionRequest("file-sourced runner metadata is server-owned")
		}
		if runner.RunnerOrigin != "" {
			return badActionRequest("runner origin is server-owned")
		}
		if err := requireActionID("registry.runners.id", runner.ID); err != nil {
			return err
		}
		if _, exists := runnerIDs[runner.ID]; exists {
			return badActionRequest("registry.runners ids must be unique")
		}
		runnerIDs[runner.ID] = struct{}{}
		if runner.Runtime != "litert" && runner.Runtime != "llamacpp" {
			return badActionRequest("registry.runners.runtime is not supported")
		}
		if !validRunnerRole(runner.Role) {
			return badActionRequest("registry.runners.role is not supported")
		}
		if runner.Role == proxyroute.RoleDecision && (runner.Runtime != "llamacpp" || !runner.Launch) {
			return badActionRequest("registry decision runners require managed llama.cpp")
		}
		if !validSettingsBackend(runner.Backend) {
			return badActionRequest("registry.runners.backend is not supported")
		}
		if !runnerbackend.ValidDevice(runnerbackend.Backend(runner.Backend), runner.Device) {
			return badActionRequest("registry.runners.device is not supported")
		}
		if runner.Port < 1 || runner.Port > 65535 {
			return badActionRequest("registry.runners.port must be between 1 and 65535")
		}
		if runner.RestartPolicy != "" && runner.RestartPolicy != "never" && runner.RestartPolicy != "on-failure" {
			return badActionRequest("registry.runners.restartPolicy is not supported")
		}
		if runner.RestartPolicy == "on-failure" && !runner.Launch {
			return badActionRequest("registry.runners.restartPolicy on-failure requires launch")
		}
	}
	for role, runnerID := range registry.Routes {
		if !validRunnerRole(role) {
			return badActionRequest("registry.routes role is not supported")
		}
		if _, exists := runnerIDs[runnerID]; !exists {
			return badActionRequest("registry.routes runnerId is not registered")
		}
	}
	return nil
}

func (s *Server) handleActionDispatch(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "application/json") {
		WriteActionAPIError(w, ErrActionUnsupportedMedia)
		return
	}

	var env store.ActionEnvelope
	if err := decodeNativeRequestJSON(w, r, &env); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, fmt.Errorf("decode action envelope: %w", &ActionAPIError{Status: status, Message: err.Error(), Code: ErrCodeBadRequest}))
		return
	}
	if env.Source == "" {
		env.Source = store.SourceAPI
	}
	if err := validatePublicAction(env); err != nil {
		WriteActionAPIError(w, err)
		return
	}
	if env.Type == store.ActionTypeRunnerRegistrySet {
		registry := s.commandBus.State().RunnerRegistry
		if s.fileRunners != nil || registry.ServiceRoutesInitialized || slices.ContainsFunc(registry.Runners, func(runner store.RunnerDefinition) bool {
			return runner.SourcePath != ""
		}) {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusConflict, Message: "use runner and role controls to change the service runner registry", Code: ErrCodeConflict})
			return
		}
		var replacement store.RunnerRegistrySetPayload
		if err := decodePublicActionPayload(env.Payload, &replacement); err != nil {
			WriteActionAPIError(w, err)
			return
		}
		for index := range replacement.Registry.Runners {
			replacement.Registry.Runners[index].RunnerOrigin = "user"
		}
		payload, err := json.Marshal(replacement)
		if err != nil {
			WriteActionAPIError(w, badActionRequest("encode runner registry payload"))
			return
		}
		env.Payload = payload
	}
	if err := validatePublicActionAgainstState(env, s.commandBus.State()); err != nil {
		WriteActionAPIError(w, err)
		return
	}
	if env.ID == "" {
		id, err := generateID()
		if err != nil {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusInternalServerError, Message: "generate action id", Code: ErrCodeInternal})
			return
		}
		env.ID = id
	}
	if env.Type == store.ActionTypeRunnerStart {
		s.handleRunnerStartAction(w, r, env)
		return
	}
	if env.Type == store.ActionTypeTaskCancel {
		s.handleTaskCancelAction(w, r, env)
		return
	}

	newState, err := s.commandBus.Dispatch(r.Context(), env)
	if err != nil {
		writeChatMutationError(w, err)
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
	WriteActionJSON(w, resp)
}

func (s *Server) handleRunnerStartAction(w http.ResponseWriter, r *http.Request, env store.ActionEnvelope) {
	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	op, err := s.operations.StartRunner(r.Context(), env)
	if err != nil {
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	op.Start()
	go finishOperation(op)
	resp := struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId"`
		Revision store.StateRevision `json:"revision"`
	}{
		ActionID: env.ID,
		TaskID:   op.TaskID,
		Revision: op.Revision,
	}
	WriteActionJSON(w, resp)
}

func finishOperation(op control.Operation) {
	<-op.Done
	op.Finish()
}

func (s *Server) handleTaskCancelAction(w http.ResponseWriter, r *http.Request, env store.ActionEnvelope) {
	taskID := taskIDForAction(env)
	if taskID == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "task id is required", Code: ErrCodeBadRequest})
		return
	}
	var payload store.TaskCancelPayload
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "decode task cancel payload", Code: ErrCodeBadRequest})
		return
	}
	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	result, err := s.operations.Cancel(r.Context(), control.TaskCancellation{TaskID: taskID, Source: env.Source, Message: payload.Message})
	if err != nil {
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	WriteActionJSON(w, struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId,omitempty"`
		Revision store.StateRevision `json:"revision"`
	}{ActionID: env.ID, TaskID: result.TaskID, Revision: result.Revision})
}

func operationActionAPIError(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	if errors.Is(err, control.ErrOperationActive) {
		return actionAPIError(http.StatusConflict, message)
	}
	if strings.Contains(message, "is required") || strings.Contains(message, "unknown ") || strings.Contains(message, "decode ") {
		return actionAPIError(http.StatusBadRequest, message)
	}
	if strings.Contains(message, "not configured") || strings.Contains(message, "shutting down") || strings.Contains(message, "not available") {
		return actionAPIError(http.StatusServiceUnavailable, message)
	}
	return actionAPIError(http.StatusInternalServerError, message)
}

func taskIDForAction(env store.ActionEnvelope) store.TaskID {
	switch env.Type {
	case store.ActionTypeTaskCreate:
		var payload store.TaskCreatePayload
		if json.Unmarshal(env.Payload, &payload) == nil && payload.TaskID != "" {
			return payload.TaskID
		}
		return store.TaskID(env.ID)
	case store.ActionTypeTaskProgress:
		var payload store.TaskProgressPayload
		if json.Unmarshal(env.Payload, &payload) == nil {
			return payload.TaskID
		}
	case store.ActionTypeTaskComplete:
		var payload store.TaskCompletePayload
		if json.Unmarshal(env.Payload, &payload) == nil {
			return payload.TaskID
		}
	case store.ActionTypeTaskFail:
		var payload store.TaskFailPayload
		if json.Unmarshal(env.Payload, &payload) == nil {
			return payload.TaskID
		}
	case store.ActionTypeTaskCancel:
		var payload store.TaskCancelPayload
		if json.Unmarshal(env.Payload, &payload) == nil {
			return payload.TaskID
		}
	}
	return ""
}

func (s *Server) handleGetState(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	state, err := s.stateWithFreshProjections(r.Context())
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("refresh state projections: %w", &ActionAPIError{Status: http.StatusInternalServerError, Message: err.Error(), Code: ErrCodeInternal}))
		return
	}
	WriteActionJSON(w, state)
}

func (s *Server) handleGetChatSession(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	id := r.PathValue("id")
	if id == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "chat session id is required", Code: ErrCodeBadRequest})
		return
	}
	state := s.commandBus.State()
	session, ok := state.Chat.Sessions[id]
	if !ok {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Message: fmt.Sprintf("chat session %s not found", id), Code: ErrCodeNotFound})
		return
	}
	WriteActionJSON(w, session)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	id := r.PathValue("id")
	if id == "" {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: "task id is required", Code: ErrCodeBadRequest})
		return
	}
	state := s.commandBus.State()
	task, ok := state.Tasks.Items[id]
	if !ok {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Message: fmt.Sprintf("task %s not found", id), Code: ErrCodeNotFound})
		return
	}
	WriteActionJSON(w, publicTask(task))
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPatch {
		var payload store.SettingsUpdatePayload
		if !decodeRESTJSON(w, r, &payload) {
			return
		}
		s.dispatchRESTAction(w, r, store.ActionTypeSettingsUpdate, payload, http.StatusOK)
		return
	}
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	WriteActionJSON(w, store.EffectiveSettings(s.commandBus.State()))
}

func validateSettingsUpdate(raw json.RawMessage) error {
	return ValidateSettingsSeed(raw)
}

// ValidateSettingsSeed applies the existing settings contract to a service seed.
func ValidateSettingsSeed(raw json.RawMessage) error {
	var p store.SettingsUpdatePayload
	if err := decodePublicActionPayload(raw, &p); err != nil {
		return err
	}
	if p.ChatDefaults != nil && p.ChatDefaults.TargetRole != "" && !validSettingsRole(p.ChatDefaults.TargetRole) {
		return &ActionAPIError{Status: http.StatusBadRequest, Message: "chatDefaults.targetRole must be main, embedding, or reranking", Code: ErrCodeBadRequest}
	}
	if p.WizardDefaults != nil {
		if p.WizardDefaults.Role != "" && !validRunnerRole(p.WizardDefaults.Role) {
			return badActionRequest("wizardDefaults.role must be main, embedding, reranking, or decision")
		}
		if p.WizardDefaults.Runtime != "" && p.WizardDefaults.Runtime != "litert" && p.WizardDefaults.Runtime != "llamacpp" {
			return &ActionAPIError{Status: http.StatusBadRequest, Message: "wizardDefaults.runtime must be litert or llamacpp", Code: ErrCodeBadRequest}
		}
		if p.WizardDefaults.Backend != "" && !validSettingsBackend(p.WizardDefaults.Backend) {
			return &ActionAPIError{Status: http.StatusBadRequest, Message: "wizardDefaults.backend is not supported", Code: ErrCodeBadRequest}
		}
	}
	if p.WizardProfiles != nil {
		for index, profile := range *p.WizardProfiles {
			if err := validateWizardProfile(profile, fmt.Sprintf("wizardProfiles[%d]", index)); err != nil {
				return err
			}
		}
	}
	if p.UI != nil && p.UI.ActiveTab != "" && !validSettingsTab(p.UI.ActiveTab) {
		return &ActionAPIError{Status: http.StatusBadRequest, Message: "ui.activeTab is not supported", Code: ErrCodeBadRequest}
	}
	return nil
}

func validSettingsRole(role string) bool {
	return role == "main" || role == "embedding" || role == "reranking"
}

func validRunnerRole(role string) bool {
	return validSettingsRole(role) || role == proxyroute.RoleDecision
}

func validSettingsBackend(backend string) bool {
	return runnerbackend.Valid(runnerbackend.Backend(backend))
}

func validSettingsTab(tab string) bool {
	switch tab {
	case "install", "dashboard", "wizard", "setup", "models", "chat", "runners", "benchmark":
		return true
	default:
		return strings.HasPrefix(tab, "runner:") && strings.TrimSpace(strings.TrimPrefix(tab, "runner:")) != ""
	}
}

func (s *Server) handleGetEvents(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}

	after, ok := parseAfterRevision(w, r)
	if !ok {
		return
	}

	events, err := s.commandBus.EventsSince(after)
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("read events: %w", &ActionAPIError{Status: http.StatusInternalServerError, Message: err.Error(), Code: ErrCodeInternal}))
		return
	}
	if events == nil {
		events = []store.StoredEvent{}
	}
	for index := range events {
		events[index] = publicStoredEvent(events[index])
	}
	WriteActionJSON(w, events)
}

func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	after, ok := parseAfterRevision(w, r)
	if !ok {
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusInternalServerError, Message: "streaming not supported", Code: ErrCodeInternal})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	hasEventLog := s.commandBus.HasEventLog()
	if hasEventLog {
		w.Header().Set("X-G0LiteLLaMa-Event-Stream-Mode", "replayable")
	} else {
		w.Header().Set("X-G0LiteLLaMa-Event-Stream-Mode", "best-effort")
	}

	ch, baseline := s.commandBus.SubscribeFromCurrent()
	defer func() {
		s.commandBus.Unsubscribe(ch)
	}()
	flusher.Flush()

	last := baseline
	if hasEventLog {
		last = after
	}
	writePersistedEvents := func() bool {
		events, err := s.commandBus.EventsSince(last)
		if err != nil {
			writeSSE(w, flusher, "error", map[string]string{"error": err.Error()})
			return false
		}
		for _, event := range events {
			if event.Revision <= last {
				continue
			}
			if !writeSSE(w, flusher, "", storedActionFromEvent(event)) {
				return false
			}
			last = event.Revision
		}
		return true
	}
	if hasEventLog {
		if !writePersistedEvents() {
			return
		}
	}

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case sa, ok := <-ch:
			if !ok {
				return
			}
			if hasEventLog {
				if !writePersistedEvents() {
					return
				}
				continue
			}
			if sa.Revision <= last {
				continue
			}
			if sa.Revision > last+1 {
				writeSSE(w, flusher, "gap", map[string]store.StateRevision{"after": last, "revision": sa.Revision})
				return
			}
			if !writeSSE(w, flusher, "", publicStoredAction(sa)) {
				return
			}
			last = sa.Revision
		}
	}
}

func parseAfterRevision(w http.ResponseWriter, r *http.Request) (store.StateRevision, bool) {
	afterStr := r.URL.Query().Get("after")
	if afterStr == "" {
		return 0, true
	}
	v, err := strconv.ParseUint(afterStr, 10, 64)
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Message: fmt.Sprintf("invalid after revision: %s", afterStr), Code: ErrCodeBadRequest})
		return 0, false
	}
	return store.StateRevision(v), true
}

func storedActionFromEvent(event store.StoredEvent) store.StoredAction {
	return publicStoredAction(store.StoredAction{
		Action: store.ActionEnvelope{
			ID:      event.ActionID,
			Type:    event.Type,
			Source:  event.Source,
			Time:    time.Unix(0, event.CreatedAt),
			Payload: event.Payload,
		},
		Revision: event.Revision,
	})
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, event string, payload any) bool {
	data, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	if event != "" {
		fmt.Fprintf(w, "event: %s\n", event)
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
	flusher.Flush()
	return true
}

func (s *Server) handleGetStateRunners(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	state, err := s.stateWithFreshProjections(r.Context())
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("refresh state projections: %w", &ActionAPIError{Status: http.StatusInternalServerError, Message: err.Error(), Code: ErrCodeInternal}))
		return
	}
	WriteActionJSON(w, state.Runners)
}

func (s *Server) handleGetStateModels(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "command bus not available", Code: ErrCodeInternal})
		return
	}
	state, err := s.stateWithFreshProjections(r.Context())
	if err != nil {
		WriteActionAPIError(w, fmt.Errorf("refresh state projections: %w", &ActionAPIError{Status: http.StatusInternalServerError, Message: err.Error(), Code: ErrCodeInternal}))
		return
	}
	WriteActionJSON(w, state.Models)
}

func (s *Server) stateWithFreshProjections(ctx context.Context) (store.AppState, error) {
	if err := s.refreshStateProjections(ctx); err != nil {
		return store.AppState{}, err
	}
	return publicAppState(s.commandBus.State()), nil
}

func publicAppState(state store.AppState) store.AppState {
	state.Models.Models = hideDismissedMissingModels(state.Models.Models, state.DismissedModelSuggestions)
	state.DismissedModelSuggestions = nil
	state.Runtime.Upstream = ""
	state.Runtime.Detail = publicDiagnosticText(state.Runtime.Detail)
	for index := range state.Runners.Runners {
		state.Runners.Runners[index].Upstream = ""
		state.Runners.Runners[index].Command = publicRunnerCommand(state.Runners.Runners[index].Command)
		state.Runners.Runners[index].LastError = publicDiagnosticText(state.Runners.Runners[index].LastError)
		state.Runners.Runners[index].Detail = publicDiagnosticText(state.Runners.Runners[index].Detail)
	}
	for index := range state.RunnerRegistry.Runners {
		state.RunnerRegistry.Runners[index].RunnerOrigin = ""
		state.RunnerRegistry.Runners[index].Upstream = ""
		state.RunnerRegistry.Runners[index].Command = publicRunnerCommand(state.RunnerRegistry.Runners[index].Command)
	}
	for id, task := range state.Tasks.Items {
		state.Tasks.Items[id] = publicTask(task)
	}
	return state
}

func (s *Server) refreshStateProjections(ctx context.Context) error {
	payload, ok := s.projectionRefreshPayload()
	if !ok {
		return nil
	}

	current := s.commandBus.State()
	changed := (payload.Runners != nil && !reflect.DeepEqual(current.Runners, *payload.Runners)) ||
		(payload.Models != nil && !reflect.DeepEqual(current.Models, *payload.Models)) ||
		(payload.Runtime != nil && !reflect.DeepEqual(current.Runtime, *payload.Runtime))
	if !changed {
		return nil
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.commandBus.Dispatch(ctx, store.ActionEnvelope{
		Type:    store.ActionTypeProjectionRefresh,
		Source:  store.SourceSystem,
		Payload: raw,
	})
	return err
}

func (s *Server) projectionRefreshPayload() (store.ProjectionRefreshPayload, bool) {
	var payload store.ProjectionRefreshPayload
	ok := false

	if s.runnerController != nil {
		snapshot := s.runnerController.Snapshot()
		payload.Runners = &store.RunnersState{
			ServiceMode:    s.fileRunners != nil,
			Runners:        storeRunnerSnapshots(snapshot.Runners),
			Routes:         cloneStringMap(snapshot.Routes),
			SelectedRoutes: cloneStringMap(snapshot.SelectedRoutes),
		}
		ok = true
	}
	if s.modelCatalog != nil {
		payload.Models = &store.ModelsState{Models: s.modelCatalog.Suggestions()}
		ok = true
	}
	if status, hasStatus := s.runtimeStatus(); hasStatus {
		payload.Runtime = &store.RuntimeState{
			State:       status.State,
			Executable:  status.Executable,
			Version:     status.Version,
			ModelID:     status.ModelID,
			ModelFile:   status.ModelFile,
			Mode:        status.Mode,
			LogSequence: status.LogSequence,
			Detail:      status.Detail,
		}
		ok = true
	}

	return payload, ok
}

// Store owns persisted AppState; sharing control.RunnerSnapshot would couple persistence to HTTP handlers.
func storeRunnerSnapshots(runners []control.RunnerSnapshot) []store.RunnerSnapshot {
	if len(runners) == 0 {
		return nil
	}
	out := make([]store.RunnerSnapshot, len(runners))
	for i, runner := range runners {
		out[i] = store.RunnerSnapshot{
			ID:              runner.ID,
			SourcePath:      runner.SourcePath,
			Autostart:       runner.Autostart,
			Projector:       runner.Projector,
			Runtime:         runner.Runtime,
			Role:            runner.Role,
			Backend:         runner.Backend,
			Device:          runner.Device,
			Executable:      runner.Executable,
			Version:         runner.Version,
			ModelPath:       runner.ModelPath,
			ModelID:         runner.ModelID,
			Host:            runner.Host,
			Port:            runner.Port,
			Launch:          runner.Launch,
			Implicit:        runner.Implicit,
			Verbose:         runner.Verbose,
			State:           runner.State,
			PID:             runner.PID,
			Command:         append([]string(nil), runner.Command...),
			Capabilities:    cloneStringMap(runner.Capabilities),
			LastError:       runner.LastError,
			LogSequence:     runner.LogSequence,
			Detail:          runner.Detail,
			Health:          runner.Health,
			LastHealthCheck: runner.LastHealthCheck,
			FirstHealthyAt:  runner.FirstHealthyAt,
			HealthFailures:  runner.HealthFailures,
			RestartPolicy:   runner.RestartPolicy,
			RestartAttempts: runner.RestartAttempts,
			LiteRT:          storeLiteRTSettings(runner.LiteRT),
		}
	}
	return out
}

func storeLiteRTSettings(settings *control.LiteRTSettings) *store.LiteRTSettings {
	if settings == nil {
		return nil
	}
	return &store.LiteRTSettings{
		Backend: settings.Backend, MaxNumTokens: settings.MaxNumTokens, Cache: settings.Cache,
		CachePath: settings.CachePath, CPUThreadCount: settings.CPUThreadCount,
		GPUDecodeStepsPerSync: settings.GPUDecodeStepsPerSync,
		SpeculativeDecoding:   settings.SpeculativeDecoding, ActivationDataType: settings.ActivationDataType,
		VisionBackend: settings.VisionBackend, AudioBackend: settings.AudioBackend, Thinking: settings.Thinking,
		ThinkingBudget: settings.ThinkingBudget, UpstreamDefaults: append([]string(nil), settings.UpstreamDefaults...),
	}
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// parseActionError extracts an ActionAPIError from an error chain, returning
// the original wrapped ActionAPIError. Used by tests and middleware.
func parseActionError(err error) *ActionAPIError {
	var apiErr *ActionAPIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	return nil
}
