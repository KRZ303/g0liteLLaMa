package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
)

func (s *Server) handleRunnerChat(w http.ResponseWriter, r *http.Request) {
	s.handleRunnerInference(w, r, control.RunnerInferenceChat, proxy.RunnerRouteChat)
}

func (s *Server) handleRunnerEmbeddings(w http.ResponseWriter, r *http.Request) {
	s.handleRunnerInference(w, r, control.RunnerInferenceEmbeddings, proxy.RunnerRouteEmbeddings)
}

func (s *Server) handleRunnerRerank(w http.ResponseWriter, r *http.Request) {
	s.handleRunnerInference(w, r, control.RunnerInferenceRerank, proxy.RunnerRouteRerank)
}

func (s *Server) handleRunnerInference(w http.ResponseWriter, r *http.Request, kind control.RunnerInferenceKind, route proxy.RunnerRoute) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	if s.runnerController == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "runner controller is not configured", Code: "runner_unavailable"})
		return
	}
	runner, err := control.ResolveRunnerInference(s.runnerController.Snapshot(), r.PathValue("id"), kind)
	if err != nil {
		writeRunnerResolutionError(w, err)
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		WriteActionAPIError(w, ErrActionUnsupportedMedia)
		return
	}
	body, err := readNativeRequestBody(w, r)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, actionAPIError(status, err.Error()))
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		WriteActionAPIError(w, badActionRequest("request body must contain one JSON object"))
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	var options struct {
		Stream bool `json:"stream"`
	}
	_ = json.Unmarshal(body, &options)

	if kind == control.RunnerInferenceRerank {
		var request rerankRequest
		if err := json.Unmarshal(body, &request); err != nil {
			WriteActionAPIError(w, badActionRequest("decode rerank request"))
			return
		}
		if err := validateRerankRequest(request); err != nil {
			WriteActionAPIError(w, badActionRequest(err.Error()))
			return
		}
		if runner.Role == "main" {
			upstreamRequest := r.Clone(r.Context())
			upstreamRequest.Header = r.Header.Clone()
			upstreamRequest.Header.Del("Authorization")
			upstreamRequest.Header.Del("Proxy-Authorization")
			upstreamRequest.Header.Del("Cookie")
			response, err := runChatRerank(upstreamRequest, runner, request)
			if err != nil {
				WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadGateway, Message: "runner rerank request failed", Code: "runner_upstream_error"})
				return
			}
			WriteActionJSON(w, response)
			return
		}
	}

	if s.proxy == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "inference proxy is not configured", Code: "runner_unavailable"})
		return
	}
	stream := kind == control.RunnerInferenceChat && options.Stream
	if err := s.proxy.ServeRunnerTarget(w, r, runner.Upstream, route, stream); err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusServiceUnavailable, Message: "runner upstream is invalid", Code: "runner_unready"})
	}
}

func writeRunnerResolutionError(w http.ResponseWriter, err error) {
	response := &ActionAPIError{Status: http.StatusServiceUnavailable, Message: err.Error(), Code: "runner_unavailable"}
	switch {
	case errors.Is(err, control.ErrRunnerNotFound):
		response.Status, response.Code = http.StatusNotFound, "runner_not_found"
	case errors.Is(err, control.ErrRunnerExternal):
		response.Status, response.Code = http.StatusConflict, "runner_external"
	case errors.Is(err, control.ErrRunnerIncompatible):
		response.Status, response.Code = http.StatusConflict, "runner_incompatible"
	case errors.Is(err, control.ErrRunnerStopped):
		response.Code = "runner_stopped"
	case errors.Is(err, control.ErrRunnerUnready):
		response.Code = "runner_unready"
	}
	WriteActionAPIError(w, response)
}
