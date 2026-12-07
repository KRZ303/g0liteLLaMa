package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
)

var errRunnerSelfRoute = errors.New("runner upstream resolves to this server")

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
	runner, err := s.resolveRunnerInference(r, s.runnerController.Snapshot(), r.PathValue("id"), kind)
	if err != nil {
		writeRunnerResolutionError(w, err)
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		WriteActionAPIError(w, ErrActionUnsupportedMedia)
		return
	}
	var body []byte
	target := proxy.Target{Runtime: runner.Runtime, ModelID: runner.ModelID, Managed: runner.Launch}
	qwenVLRerank := kind == control.RunnerInferenceRerank && runner.Role == "reranking" && isManagedQwenVLReranker(target)
	if kind == control.RunnerInferenceEmbeddings {
		var bodyErr *ActionAPIError
		body, bodyErr = readEmbeddingRequestBody(w, r)
		if bodyErr != nil {
			WriteActionAPIError(w, bodyErr)
			return
		}
		body, bodyErr = normalizeEmbeddingRequest(body, r.Header.Get("Content-Type"), target)
		if bodyErr != nil {
			WriteActionAPIError(w, bodyErr)
			return
		}
	} else {
		body, err = readNativeRequestBody(w, r)
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, actionAPIError(status, err.Error()))
		return
	}
	if qwenVLRerank {
		var bodyErr *ActionAPIError
		body, bodyErr = normalizeQwenVLRerankRequest(body, r.Header.Get("Content-Type"))
		if bodyErr != nil {
			WriteActionAPIError(w, bodyErr)
			return
		}
	}
	if kind == control.RunnerInferenceChat && strings.EqualFold(runner.Runtime, "litert") {
		body, err = mapLiteRTChatRequest(body)
		if err != nil {
			writeRawAPIResponse(w, openAIErrorAPIResponse(http.StatusBadRequest, err.Error()))
			return
		}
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

	if kind == control.RunnerInferenceRerank && !qwenVLRerank {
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

func (s *Server) resolveRunnerInference(r *http.Request, snapshot control.RunnerSnapshotResponse, id string, kind control.RunnerInferenceKind) (control.RunnerSnapshot, error) {
	runner, err := control.ResolveRunnerInference(snapshot, id, kind)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if runnerInferenceTargetIsSelf(r, s.listenerAddr, runner.Upstream) {
		return control.RunnerSnapshot{}, errRunnerSelfRoute
	}
	return runner, nil
}

func runnerInferenceTargetIsSelf(r *http.Request, configuredListener, rawTarget string) bool {
	target, err := proxy.ValidateTarget(rawTarget)
	if err != nil {
		return false
	}
	cleanPath := path.Clean("/" + strings.TrimPrefix(target.Path, "/"))
	if cleanPath == "/g0litellama/v1" || strings.HasPrefix(cleanPath, "/g0litellama/v1/") {
		return true
	}
	if !strings.EqualFold(target.Scheme, "http") {
		return false
	}
	listener := strings.TrimSpace(configuredListener)
	if local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && local != nil {
		listener = local.String()
	}
	listenerHost, listenerPort := originHostPort(listener, "http")
	targetHost, targetPort := originHostPort(target.Host, "http")
	if listenerHost == "" || targetHost == "" || listenerPort != targetPort {
		return false
	}
	listenerIP := net.ParseIP(listenerHost)
	return strings.EqualFold(listenerHost, targetHost) ||
		isLoopbackHost(listenerHost) && isLoopbackHost(targetHost) ||
		listenerIP != nil && listenerIP.IsUnspecified()
}

func originHostPort(hostPort, scheme string) (string, string) {
	parsed := &url.URL{Scheme: scheme, Host: strings.TrimSpace(hostPort)}
	host := strings.TrimSuffix(parsed.Hostname(), ".")
	port := parsed.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return host, port
}

func isLoopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func mapLiteRTChatRequest(body []byte) ([]byte, error) {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, err
	}
	if raw, ok := request["thinking"]; ok {
		var enabled bool
		switch string(bytes.TrimSpace(raw)) {
		case "true":
			enabled = true
		case "false":
		default:
			return nil, errors.New("thinking must be a Boolean")
		}
		if _, ok := request["reasoning_effort"]; !ok {
			request["reasoning_effort"] = json.RawMessage(`"none"`)
			if enabled {
				request["reasoning_effort"] = json.RawMessage(`"high"`)
			}
		}
	}
	if _, ok := request["max_completion_tokens"]; !ok {
		if raw, present := request["max_tokens"]; present {
			request["max_completion_tokens"] = raw
		}
	}
	delete(request, "thinking")
	delete(request, "max_tokens")
	delete(request, "chat_template_kwargs")
	return json.Marshal(request)
}

func writeRunnerResolutionError(w http.ResponseWriter, err error) {
	WriteActionAPIError(w, runnerResolutionAPIError(err))
}

func runnerResolutionAPIError(err error) *ActionAPIError {
	response := &ActionAPIError{Status: http.StatusServiceUnavailable, Message: err.Error(), Code: "runner_unavailable"}
	switch {
	case errors.Is(err, control.ErrRunnerNotFound):
		response.Status, response.Code = http.StatusNotFound, "runner_not_found"
	case errors.Is(err, control.ErrRunnerExternal):
		response.Status, response.Code = http.StatusConflict, "runner_external"
	case errors.Is(err, control.ErrRunnerIncompatible):
		response.Status, response.Code = http.StatusConflict, "runner_incompatible"
	case errors.Is(err, errRunnerSelfRoute):
		response.Status, response.Code = http.StatusConflict, "runner_self_route"
	case errors.Is(err, control.ErrRunnerStopped):
		response.Code = "runner_stopped"
	case errors.Is(err, control.ErrRunnerUnready):
		response.Code = "runner_unready"
	}
	return response
}
