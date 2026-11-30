package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
	"g0litellama/internal/proxyroute"
)

const maxDecisionRequestBytes = 32 << 20

func (s *Server) handleRunnerDecision(w http.ResponseWriter, r *http.Request) {
	s.handleDecision(w, r, true)
}

func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request, native bool) {
	writeError := func(err *ActionAPIError) {
		if native {
			WriteActionAPIError(w, err)
			return
		}
		writeRawAPIResponse(w, jsonAPIResponse(err.Status, openAIErrorResponse{Error: openAIError{
			Message: err.Message, Type: openAIErrorType(err.Status), Code: err.Code,
		}}))
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(&ActionAPIError{Status: http.StatusMethodNotAllowed, Message: "method not allowed", Code: "method_not_allowed"})
		return
	}
	body, input, err := readDecisionRequest(w, r)
	if err != nil {
		writeError(err)
		return
	}
	if s.runnerController == nil || s.proxy == nil {
		writeError(decisionUnavailable("decision inference is not configured"))
		return
	}
	snapshot := s.runnerController.Snapshot()
	var runner control.RunnerSnapshot
	if native {
		var resolveErr error
		runner, resolveErr = s.resolveRunnerInference(r, snapshot, r.PathValue("id"), control.RunnerInferenceDecision)
		if resolveErr != nil {
			writeError(runnerResolutionAPIError(resolveErr))
			return
		}
		if input.model != "" && input.model != decisionModelID(runner) {
			writeError(&ActionAPIError{Status: http.StatusConflict, Message: "model does not match the requested decision runner", Code: "model_mismatch"})
			return
		}
	} else {
		runner, err = resolvePublicDecisionRunner(snapshot, input.model)
		if err != nil {
			writeError(err)
			return
		}
		if runnerInferenceTargetIsSelf(r, s.listenerAddr, runner.Upstream) {
			writeError(runnerResolutionAPIError(errRunnerSelfRoute))
			return
		}
	}
	if err := validateDecisionMedia(input, runner.Capabilities); err != nil {
		writeError(err)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	if err := s.proxy.ServeRunnerTarget(w, r, runner.Upstream, proxy.RunnerRouteDecision, false); err != nil {
		writeError(decisionUnavailable("decision runner upstream is invalid"))
	}
}

type decisionRequest struct {
	model     string
	fields    map[string]json.RawMessage
	questions map[string]json.RawMessage
}

func readDecisionRequest(w http.ResponseWriter, r *http.Request) ([]byte, decisionRequest, *ActionAPIError) {
	var input decisionRequest
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, input, &ActionAPIError{Status: http.StatusUnsupportedMediaType, Message: "content-type must be application/json", Code: "unsupported_media_type"}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDecisionRequestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, input, decisionTooLarge("decision request exceeds 32 MiB")
		}
		return nil, input, badActionRequest("read decision request")
	}
	if json.Unmarshal(body, &input.fields) != nil || input.fields == nil {
		return nil, input, badActionRequest("request body must contain one JSON object")
	}
	if raw, ok := input.fields["model"]; ok {
		if json.Unmarshal(raw, &input.model) != nil || strings.TrimSpace(input.model) == "" {
			return nil, input, badActionRequest("model must be a nonempty string")
		}
	}
	if raw, ok := input.fields["stream"]; ok && string(raw) != "false" {
		return nil, input, badActionRequest("decision requests do not support streaming")
	}
	switch decisionJSONKind(input.fields["state"]) {
	case '"', '{', '[', 'n':
	default:
		return nil, input, badActionRequest("state must be text, an object, an array, or null for a supported model")
	}
	if json.Unmarshal(input.fields["questions"], &input.questions) != nil || len(input.questions) == 0 {
		return nil, input, badActionRequest("questions must be a nonempty object")
	}
	return body, input, nil
}

func decisionTooLarge(message string) *ActionAPIError {
	return &ActionAPIError{Status: http.StatusRequestEntityTooLarge, Message: message, Code: "request_too_large"}
}

func decisionUnavailable(message string) *ActionAPIError {
	return &ActionAPIError{Status: http.StatusServiceUnavailable, Message: message, Code: "runner_unavailable"}
}

func decisionModelID(runner control.RunnerSnapshot) string {
	if runner.ModelID != "" {
		return runner.ModelID
	}
	return runner.ID
}

func resolvePublicDecisionRunner(snapshot control.RunnerSnapshotResponse, model string) (control.RunnerSnapshot, *ActionAPIError) {
	if model == "" {
		runner, err := control.ResolveRunnerInference(snapshot, snapshot.Routes[proxyroute.RoleDecision], control.RunnerInferenceDecision)
		if err != nil {
			return control.RunnerSnapshot{}, decisionUnavailable("the selected decision runner is unavailable")
		}
		return runner, nil
	}
	var selected control.RunnerSnapshot
	known := false
	for _, runner := range snapshot.Runners {
		if runner.Role != proxyroute.RoleDecision || decisionModelID(runner) != model {
			continue
		}
		known = true
		if !control.DecisionRunnerAvailable(runner) {
			continue
		}
		if selected.ID != "" {
			return control.RunnerSnapshot{}, &ActionAPIError{Status: http.StatusConflict, Message: "multiple available decision runners match model", Code: "model_ambiguous"}
		}
		selected = runner
	}
	if selected.ID != "" {
		return selected, nil
	}
	if known {
		return control.RunnerSnapshot{}, decisionUnavailable("the requested decision model is unavailable")
	}
	return control.RunnerSnapshot{}, &ActionAPIError{Status: http.StatusNotFound, Message: "decision model not found", Code: "model_not_found"}
}

func appendDecisionModels(models []openAIModelRecord, runners []control.RunnerSnapshot) []openAIModelRecord {
	counts := make(map[string]int)
	for _, runner := range runners {
		if control.DecisionRunnerAvailable(runner) {
			counts[decisionModelID(runner)]++
		}
	}
	for _, runner := range runners {
		id := decisionModelID(runner)
		if id == "" || counts[id] != 1 || !control.DecisionRunnerAvailable(runner) {
			continue
		}
		architecture := &openAIModelArchitecture{InputModalities: []string{}, OutputModalities: []string{"decisions"}}
		for _, modality := range []string{"text", "image", "audio", "video"} {
			if runner.Capabilities["input:"+modality] == "true" {
				architecture.InputModalities = append(architecture.InputModalities, modality)
			}
		}
		if runner.Capabilities["output:text"] == "true" {
			architecture.OutputModalities = []string{"text", "decisions"}
		}
		index := slices.IndexFunc(models, func(model openAIModelRecord) bool { return model.ID == id })
		if index >= 0 {
			models[index].Architecture = architecture
		} else {
			models = append(models, openAIModelRecord{ID: id, Object: "model", OwnedBy: "g0litellama", Architecture: architecture})
		}
	}
	return models
}
