package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"g0litellama/internal/proxyroute"
)

const maxConcurrentWebSocketAPIRequests = 4

type wsAPIRequests struct {
	mu       sync.Mutex
	cancels  map[string]context.CancelFunc
	slots    chan struct{}
	wg       sync.WaitGroup
	onActive func()
	onIdle   func()
}

func newWSAPIRequests(onActive func(), onIdle func()) *wsAPIRequests {
	return &wsAPIRequests{
		cancels:  make(map[string]context.CancelFunc),
		slots:    make(chan struct{}, maxConcurrentWebSocketAPIRequests),
		onActive: onActive,
		onIdle:   onIdle,
	}
}

func (r *wsAPIRequests) add(id string, cancel context.CancelFunc) string {
	r.mu.Lock()
	if _, exists := r.cancels[id]; exists {
		r.mu.Unlock()
		return "api request id is already active"
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		return "too many active api requests"
	}
	wasIdle := len(r.cancels) == 0
	r.cancels[id] = cancel
	r.wg.Add(1)
	r.mu.Unlock()
	if wasIdle && r.onActive != nil {
		r.onActive()
	}
	return ""
}

func (r *wsAPIRequests) finish(id string) {
	defer r.wg.Done()
	r.mu.Lock()
	if _, exists := r.cancels[id]; exists {
		delete(r.cancels, id)
		select {
		case <-r.slots:
		default:
		}
	}
	nowIdle := len(r.cancels) == 0
	r.mu.Unlock()
	if nowIdle && r.onIdle != nil {
		r.onIdle()
	}
}

func (r *wsAPIRequests) wait() {
	r.wg.Wait()
}

func (r *wsAPIRequests) cancel(id string) {
	r.mu.Lock()
	cancel := r.cancels[id]
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (r *wsAPIRequests) cancelAll() {
	r.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(r.cancels))
	for _, cancel := range r.cancels {
		cancels = append(cancels, cancel)
	}
	r.cancels = make(map[string]context.CancelFunc)
	for len(r.slots) > 0 {
		<-r.slots
	}
	r.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	if r.onIdle != nil {
		r.onIdle()
	}
}

func (r *wsAPIRequests) hasActive() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.cancels) > 0
}

func (s *Server) startWebSocketAPIRequest(
	ctx context.Context,
	apiRequests *wsAPIRequests,
	writer *wsWriter,
	message wsClientMessage,
) {
	id := strings.TrimSpace(message.ID)
	if id == "" {
		_ = writer.sendAPIError("", "api request id is required")
		return
	}

	requestCtx, cancel := context.WithCancel(ctx)
	if message := apiRequests.add(id, cancel); message != "" {
		cancel()
		_ = writer.sendAPIError(id, message)
		return
	}

	go func() {
		defer recoverServerGoroutine("api request", func(message string) {
			_ = writer.sendAPIError(id, message)
		})
		defer apiRequests.finish(id)
		defer cancel()
		s.handleWebSocketAPIRequest(requestCtx, writer, message)
	}()
}

func (s *Server) handleWebSocketAPIRequest(
	ctx context.Context,
	writer *wsWriter,
	message wsClientMessage,
) {
	method := strings.ToUpper(strings.TrimSpace(message.Method))
	if method == "" {
		method = http.MethodGet
	}
	requestPath, err := parseWebSocketAPIPath(message.Path)
	if err != nil {
		_ = writer.sendAPIError(message.ID, err.Error())
		return
	}
	body, err := decodeWebSocketAPIBody(message.BodyBase64)
	if err != nil {
		_ = writer.sendAPIError(message.ID, err.Error())
		return
	}

	switch {
	case strings.HasPrefix(requestPath.Path, "/g0litellama/v1/") || requestPath.Path == "/v1/rerank" || path.Clean(requestPath.Path) == proxyroute.DecisionPath:
		response := s.nativeWebSocketAPIResponse(ctx, method, requestPath, message.Headers, body)
		// Multimodal cancellation historically reports a WebSocket api.error
		// instead of the HTTP error body produced by the native handler.
		if requestPath.Path == "/g0litellama/v1/multimodal" && ctx.Err() != nil {
			_ = writer.sendAPIError(message.ID, ctx.Err().Error())
			return
		}
		if err := writer.sendAPIResponse(
			message.ID,
			response.status,
			map[string]string{"content-type": response.contentType},
			response.body,
		); err != nil {
			_ = writer.sendAPIError(message.ID, err.Error())
		}
	case requestPath.Path == "/v1/models" && (s.runnerController != nil || s.proxy == nil):
		response := s.openAIModelsAPIResponse(method)
		if err := writer.sendAPIResponse(
			message.ID,
			response.status,
			map[string]string{"content-type": response.contentType},
			response.body,
		); err != nil {
			_ = writer.sendAPIError(message.ID, err.Error())
		}
	case isOpenAIPath(requestPath.Path):
		s.proxyWebSocketAPIRequest(ctx, writer, message, method, requestPath, body)
	default:
		_ = writer.sendAPITextResponse(message.ID, http.StatusNotFound, "not found\n")
	}
}

func (s *Server) nativeWebSocketAPIResponse(
	ctx context.Context,
	method string,
	requestPath *url.URL,
	headers map[string]string,
	body []byte,
) rawAPIResponse {
	if isAccountPath(path.Clean(requestPath.Path)) {
		return jsonAPIResponse(http.StatusNotImplemented, &ActionAPIError{
			Status:  http.StatusNotImplemented,
			Message: "account routes are not supported through api.request",
			Code:    ErrCodeUnsupported,
		})
	}
	if requestPath.Path == "/g0litellama/v1/events/stream" {
		return jsonAPIResponse(http.StatusNotImplemented, &ActionAPIError{
			Status:  http.StatusNotImplemented,
			Message: "streaming native route not supported through api.request",
			Code:    ErrCodeUnsupported,
		})
	}
	if requestPath.Path == DesktopSessionPath {
		// The capability exchange is intentionally unavailable through the
		// tunnel: the tunnel cannot deliver Set-Cookie, and consuming the
		// one-time capability here would burn it without authenticating the
		// client.
		return jsonAPIResponse(http.StatusNotImplemented, &ActionAPIError{
			Status:  http.StatusNotImplemented,
			Message: "desktop session exchange is not supported through api.request",
			Code:    ErrCodeUnsupported,
		})
	}
	requestURL := "http://g0litellama.local" + requestPath.RequestURI()
	req, err := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(body))
	if err != nil {
		return textAPIResponse(http.StatusBadRequest, err.Error()+"\n")
	}
	req.Header = websocketAPIHeaders(headers)
	rec := &apiResponseRecorder{header: make(http.Header)}
	s.Handler().ServeHTTP(rec, req)
	return rec.rawAPIResponse()
}

// websocketAPIAllowedHeaders are the only client headers that may cross the
// api.request tunnel. Forwarding and cookie headers are dropped because a
// tunnel client can forge them; the tunnel is not a trusted proxy hop.
var websocketAPIAllowedHeaders = map[string]struct{}{
	"accept":        {},
	"authorization": {},
	"content-type":  {},
}

func websocketAPIHeaders(headers map[string]string) http.Header {
	filtered := make(http.Header, len(headers))
	for key, value := range headers {
		canonical := strings.ToLower(strings.TrimSpace(key))
		if _, ok := websocketAPIAllowedHeaders[canonical]; !ok {
			continue
		}
		filtered.Set(canonical, value)
	}
	return filtered
}

type apiResponseRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *apiResponseRecorder) Header() http.Header {
	return r.header
}

func (r *apiResponseRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *apiResponseRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(p)
}

func (r *apiResponseRecorder) rawAPIResponse() rawAPIResponse {
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	contentType := r.header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	return rawAPIResponse{
		status:      status,
		contentType: contentType,
		body:        r.body.Bytes(),
	}
}

func parseWebSocketAPIPath(rawPath string) (*url.URL, error) {
	if strings.TrimSpace(rawPath) == "" {
		return nil, errors.New("api request path is required")
	}
	parsed, err := url.ParseRequestURI(rawPath)
	if err != nil {
		return nil, fmt.Errorf("parse api request path: %w", err)
	}
	if !strings.HasPrefix(parsed.Path, "/") {
		return nil, errors.New("api request path must be absolute")
	}
	return parsed, nil
}

func decodeWebSocketAPIBody(bodyBase64 string) ([]byte, error) {
	if bodyBase64 == "" {
		return nil, nil
	}
	body, err := base64.StdEncoding.DecodeString(bodyBase64)
	if err != nil {
		return nil, fmt.Errorf("decode api request body: %w", err)
	}
	return body, nil
}

func (s *Server) proxyWebSocketAPIRequest(
	ctx context.Context,
	writer *wsWriter,
	message wsClientMessage,
	method string,
	requestPath *url.URL,
	body []byte,
) {
	if !isOpenAIPath(path.Clean(requestPath.Path)) {
		_ = writer.sendAPITextResponse(message.ID, http.StatusBadRequest, "invalid OpenAI proxy path\n")
		return
	}
	if s.proxy == nil {
		_ = writer.sendAPITextResponse(
			message.ID,
			http.StatusBadGateway,
			"upstream proxy is not configured\n",
		)
		return
	}
	target, identity, available, err := s.proxy.ResolveRunnerTarget(&http.Request{URL: requestPath})
	if !available {
		_ = writer.sendAPITextResponse(
			message.ID,
			http.StatusNotImplemented,
			"no routed runner for "+requestPath.Path+"\n",
		)
		return
	}

	if err != nil {
		_ = writer.sendAPITextResponse(message.ID, http.StatusBadGateway, "invalid upstream target\n")
		return
	}
	selfRouteRequest := &http.Request{URL: requestPath}
	selfRouteRequest = selfRouteRequest.WithContext(ctx)
	if runnerInferenceTargetIsSelf(selfRouteRequest, s.listenerAddr, target.String()) {
		_ = writer.sendAPITextResponse(message.ID, http.StatusLoopDetected, errRunnerSelfRoute.Error()+"\n")
		return
	}
	if method == http.MethodPost && requestPath.Path == "/v1/embeddings" {
		var bodyErr *ActionAPIError
		body, bodyErr = normalizeEmbeddingRequest(body, websocketAPIHeaders(message.Headers).Get("Content-Type"), identity)
		if bodyErr != nil {
			response := openAIErrorAPIResponse(bodyErr.Status, bodyErr.Message)
			_ = writer.sendAPIResponse(message.ID, response.status, map[string]string{"content-type": response.contentType}, response.body)
			return
		}
	}
	upstreamURL, err := websocketAPIUpstreamURL(target.String(), requestPath)
	if err != nil {
		_ = writer.sendAPIError(message.ID, err.Error())
		return
	}
	request, err := http.NewRequestWithContext(
		ctx,
		method,
		upstreamURL,
		bytes.NewReader(body),
	)
	if err != nil {
		_ = writer.sendAPIError(message.ID, err.Error())
		return
	}
	request.Header = websocketAPIHeaders(message.Headers)
	// This direct transport bypasses the reverse proxy's credential stripping.
	request.Header.Del("Authorization")
	request.URL.User = nil

	client := &http.Client{
		Transport:     s.proxy.Transport(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		_ = writer.sendAPIError(message.ID, err.Error())
		return
	}
	defer response.Body.Close()

	if err := writer.sendAPIResponseStart(
		message.ID,
		response.StatusCode,
		httpHeaderMap(response.Header),
	); err != nil {
		return
	}

	buffer := make([]byte, 32*1024)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			if err := writer.sendAPIResponseChunk(message.ID, buffer[:n]); err != nil {
				return
			}
		}
		if readErr == nil {
			continue
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		_ = writer.sendAPIError(message.ID, readErr.Error())
		return
	}

	_ = writer.sendAPIResponseEnd(message.ID)
}

func websocketAPIUpstreamURL(target string, requestPath *url.URL) (string, error) {
	base, err := url.Parse(target)
	if err != nil {
		return "", err
	}
	upstream := *requestPath
	upstream.Scheme = base.Scheme
	upstream.Host = base.Host
	upstream.User = base.User
	upstream.Path, upstream.RawPath = proxyroute.JoinURLPath(base, requestPath)
	upstream.RawQuery = requestPath.RawQuery
	upstream.Fragment = ""
	return upstream.String(), nil
}

func httpHeaderMap(header http.Header) map[string]string {
	values := make(map[string]string, len(header))
	for key, items := range header {
		values[strings.ToLower(key)] = strings.Join(items, ", ")
	}
	return values
}
