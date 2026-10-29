package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
)

func TestMultimodalEndpointWritesAttachmentsAndCallsRunner(t *testing.T) {
	t.Parallel()

	var captured MultimodalRunRequest
	handler := newMultimodalTestHandler(t, func(
		_ context.Context,
		request MultimodalRunRequest,
	) (MultimodalRunResponse, error) {
		captured = request

		if len(request.AttachmentPaths) != 1 {
			t.Fatalf("attachment paths = %#v, want one", request.AttachmentPaths)
		}

		content, err := os.ReadFile(request.AttachmentPaths[0])
		if err != nil {
			t.Fatalf("read attachment: %v", err)
		}
		if string(content) != "image bytes" {
			t.Fatalf("attachment content = %q", string(content))
		}

		return MultimodalRunResponse{Text: "image summary"}, nil
	})

	body := `{
			"prompt": "Describe the image",
			"modelId": "gemma4-e2b",
			"backend": "gpu",
			"visionBackend": "gpu",
			"audioBackend": "cpu",
			"maxNumTokens": 4096,
			"topK": 8,
			"topP": 0.75,
			"temperature": 0.2,
			"seed": 123,
			"preset": "creative.json",
			"noTemplate": true,
			"filterChannelContentFromKvCache": true,
			"enableSpeculativeDecoding": "false",
			"cache": "memory",
			"verbose": true,
			"fromHuggingFaceRepo": "google/gemma",
			"huggingfaceToken": "hf_secret",
			"attachments": [
			{
			"name": "sample.png",
			"mimeType": "image/png",
				"dataBase64": "` + base64.StdEncoding.EncodeToString([]byte("image bytes")) + `"
			}
		]
	}`
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/multimodal",
		strings.NewReader(body),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if captured.Prompt != "Describe the image" {
		t.Fatalf("prompt = %q", captured.Prompt)
	}
	if captured.ModelID != "gemma4-e2b" {
		t.Fatalf("model id = %q", captured.ModelID)
	}
	if captured.Backend != "gpu" {
		t.Fatalf("backend = %q", captured.Backend)
	}
	if captured.VisionBackend != "gpu" {
		t.Fatalf("vision backend = %q", captured.VisionBackend)
	}
	if captured.AudioBackend != "cpu" {
		t.Fatalf("audio backend = %q", captured.AudioBackend)
	}
	if captured.MaxNumTokens != 4096 {
		t.Fatalf("max num tokens = %d", captured.MaxNumTokens)
	}
	if captured.TopK != 8 {
		t.Fatalf("top k = %d", captured.TopK)
	}
	if captured.TopP == nil || *captured.TopP != 0.75 {
		t.Fatalf("top p = %v", captured.TopP)
	}
	if captured.Temperature == nil || *captured.Temperature != 0.2 {
		t.Fatalf("temperature = %v", captured.Temperature)
	}
	if captured.Seed != 123 {
		t.Fatalf("seed = %d", captured.Seed)
	}
	if captured.Preset != "creative.json" {
		t.Fatalf("preset = %q", captured.Preset)
	}
	if !captured.NoTemplate {
		t.Fatal("no template = false, want true")
	}
	if !captured.FilterChannelContentFromKVCache {
		t.Fatal("filter channel content from kv cache = false, want true")
	}
	if captured.EnableSpeculativeDecoding != "false" {
		t.Fatalf("enable speculative decoding = %q", captured.EnableSpeculativeDecoding)
	}
	if captured.Cache != "memory" {
		t.Fatalf("cache = %q", captured.Cache)
	}
	if !captured.Verbose {
		t.Fatal("verbose = false, want true")
	}
	if captured.FromHuggingFaceRepo != "google/gemma" {
		t.Fatalf("from huggingface repo = %q", captured.FromHuggingFaceRepo)
	}
	if captured.HuggingFaceToken != "hf_secret" {
		t.Fatalf("hugging face token = %q", captured.HuggingFaceToken)
	}

	var response MultimodalRunResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Text != "image summary" {
		t.Fatalf("text = %q", response.Text)
	}
}

func TestMultimodalEndpointRequiresRunnerIDWithoutLegacyRunner(t *testing.T) {
	t.Parallel()

	handler := New(Options{}).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(`{"prompt":"Describe"}`)))

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "runnerId is required") {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestMultimodalEndpointUsesSelectedLiteRTRunner(t *testing.T) {
	t.Parallel()

	var captured map[string]any
	selected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("selected path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode selected request: %v", err)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"selected image"}}]}`)
	}))
	defer selected.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "wrong runner", http.StatusInternalServerError)
	}))
	defer other.Close()
	controller := staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{
		{ID: "other", Runtime: "litert", Role: "main", ModelID: "other-model", Launch: true, State: "running", Health: "healthy", Upstream: other.URL},
		{ID: "selected", Runtime: "litert", Role: "main", ModelID: "selected-model", Launch: true, State: "running", Health: "healthy", Upstream: selected.URL},
	}}}
	handler := New(Options{RunnerController: controller}).Handler()
	body := `{"runnerId":"selected","prompt":"Describe","maxNumTokens":128,"topK":12,"seed":4,"attachments":[{"name":"sample.png","mimeType":"image/png","dataBase64":"` + base64.StdEncoding.EncodeToString([]byte("image bytes")) + `"},{"name":"sample.wav","mimeType":"audio/wav","dataBase64":"` + base64.StdEncoding.EncodeToString([]byte("audio bytes")) + `"}]}`
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "selected image") {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
	if captured["model"] != "selected-model" || captured["max_completion_tokens"] != float64(128) || captured["top_k"] != float64(12) || captured["seed"] != float64(4) {
		t.Fatalf("selected request = %#v", captured)
	}
	messages, ok := captured["messages"].([]any)
	if !ok || len(messages) != 1 {
		t.Fatalf("selected messages = %#v", captured["messages"])
	}
	message, ok := messages[0].(map[string]any)
	if !ok || message["role"] != "user" {
		t.Fatalf("selected message = %#v", messages[0])
	}
	content, ok := message["content"].([]any)
	if !ok || len(content) != 3 || !strings.Contains(fmt.Sprint(content[0]), "Describe") ||
		!strings.Contains(fmt.Sprint(content[1]), "data:image/png;base64,") ||
		!strings.Contains(fmt.Sprint(content[2]), "input_audio") {
		t.Fatalf("selected content order = %#v", message["content"])
	}
}

func TestMultimodalEndpointRejectsTooManyAttachmentsForSelectedRunner(t *testing.T) {
	t.Parallel()

	attachments := make([]map[string]string, maxMultimodalAttachments+1)
	for index := range attachments {
		attachments[index] = map[string]string{"name": "sample.bin", "dataBase64": ""}
	}
	body, err := json.Marshal(map[string]any{
		"runnerId":    "selected",
		"prompt":      "Describe",
		"attachments": attachments,
	})
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	controller := staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{
		{ID: "selected", Runtime: "litert", Role: "main", ModelID: "selected-model", Launch: true, State: "running", Health: "healthy", Upstream: "http://127.0.0.1:1"},
	}}}
	handler := New(Options{RunnerController: controller}).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(string(body))))

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "too many attachments") {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestMultimodalEndpointFallsBackToLegacyRunnerWhenConcreteRunnerIsUnavailable(t *testing.T) {
	for _, test := range []struct {
		name       string
		controller control.RunnerController
	}{
		{name: "controller absent"},
		{name: "runner not found", controller: staticRunnerController{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var legacyCalls atomic.Int32
			handler := New(Options{
				RunnerController: test.controller,
				MultimodalRunner: func(context.Context, MultimodalRunRequest) (MultimodalRunResponse, error) {
					legacyCalls.Add(1)
					return MultimodalRunResponse{Text: "legacy image"}, nil
				},
			}).Handler()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(`{"runnerId":"missing","prompt":"Describe"}`))

			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "legacy image") {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
			if legacyCalls.Load() != 1 {
				t.Fatalf("legacy calls = %d, want 1", legacyCalls.Load())
			}
		})
	}
}

func TestMultimodalEndpointPreservesConcreteRunnerErrorsWithoutLegacyFallback(t *testing.T) {
	failingUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "failed", http.StatusInternalServerError)
	}))
	defer failingUpstream.Close()
	ready := RunnerSnapshot{ID: "runner", Runtime: "litert", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: failingUpstream.URL}
	tests := []struct {
		name         string
		runner       RunnerSnapshot
		listenerAddr string
		status       int
		message      string
	}{
		{name: "stopped", runner: func() RunnerSnapshot { r := ready; r.State = "stopped"; return r }(), status: http.StatusServiceUnavailable, message: "runner is not running"},
		{name: "failed health", runner: func() RunnerSnapshot { r := ready; r.Health = "failed"; return r }(), status: http.StatusServiceUnavailable, message: "runner is not ready"},
		{name: "external", runner: func() RunnerSnapshot { r := ready; r.Launch = false; return r }(), status: http.StatusConflict, message: "external runner"},
		{name: "incompatible", runner: func() RunnerSnapshot { r := ready; r.Role = "embedding"; return r }(), status: http.StatusConflict, message: "incompatible"},
		{name: "self route", runner: ready, listenerAddr: strings.TrimPrefix(failingUpstream.URL, "http://"), status: http.StatusConflict, message: "resolves to this server"},
		{name: "upstream failure", runner: ready, status: http.StatusBadGateway, message: "run multimodal prompt"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var legacyCalls atomic.Int32
			handler := New(Options{
				RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{test.runner}}},
				ListenerAddr:     test.listenerAddr,
				MultimodalRunner: func(context.Context, MultimodalRunRequest) (MultimodalRunResponse, error) {
					legacyCalls.Add(1)
					return MultimodalRunResponse{Text: "legacy image"}, nil
				},
			}).Handler()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(`{"runnerId":"runner","prompt":"Describe"}`))
			request.Host = "attacker.invalid"

			handler.ServeHTTP(recorder, request)

			if recorder.Code != test.status || !strings.Contains(recorder.Body.String(), test.message) {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
			if legacyCalls.Load() != 0 {
				t.Fatalf("legacy calls = %d, want 0", legacyCalls.Load())
			}
		})
	}
}

func TestMultimodalEndpointRejectsSelfTargetsBeforeDial(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetCalls.Add(1)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"wrong"}}]}`)
	}))
	defer target.Close()
	targetHost := strings.TrimPrefix(target.URL, "http://")
	_, targetPort, ok := strings.Cut(targetHost, ":")
	if !ok {
		t.Fatalf("target host = %q", targetHost)
	}

	for _, test := range []struct {
		name         string
		listenerAddr string
		upstream     string
	}{
		{name: "exact origin", listenerAddr: targetHost, upstream: target.URL},
		{name: "localhost alias", listenerAddr: "localhost:" + targetPort, upstream: target.URL},
		{name: "IPv4 alias", listenerAddr: "127.0.0.1:" + targetPort, upstream: "http://localhost:" + targetPort},
		{name: "IPv6 alias", listenerAddr: "[::1]:" + targetPort, upstream: target.URL},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := RunnerSnapshot{ID: "runner", Runtime: "litert", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: test.upstream}
			handler := New(Options{ListenerAddr: test.listenerAddr, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(`{"runnerId":"runner","prompt":"Describe"}`))
			request.Host = "attacker.invalid"

			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "resolves to this server") {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
	if targetCalls.Load() != 0 {
		t.Fatalf("target calls = %d, want 0", targetCalls.Load())
	}
}

func TestMultimodalEndpointAllowsDifferentUpstreamPort(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"different port"}}]}`)
	}))
	defer target.Close()
	runner := RunnerSnapshot{ID: "runner", Runtime: "litert", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(`{"runnerId":"runner","prompt":"Describe"}`))
	request.Host = "127.0.0.1:9379"

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "different port") {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestMultimodalEndpointCancelsAudioOnTimeout(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)
		response.Header().Set("Content-Type", "application/json")
		response.WriteHeader(http.StatusOK)
		if flusher, ok := response.(http.Flusher); ok {
			flusher.Flush()
		}
		close(started)
		select {
		case <-request.Context().Done():
			close(cancelled)
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		upstream.CloseClientConnections()
		upstream.Close()
	})
	runner := RunnerSnapshot{
		ID: "runner", Runtime: "litert", Role: "main", ModelID: "model",
		Launch: true, State: "running", Health: "healthy", Upstream: upstream.URL,
	}
	handler := New(Options{RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	body := `{"runnerId":"runner","prompt":"Describe","attachments":[{"name":"sample.wav","mimeType":"audio/wav","dataBase64":"` + base64.StdEncoding.EncodeToString([]byte("audio")) + `"}]}`
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", strings.NewReader(body)).WithContext(ctx))
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("audio upstream request did not start")
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("audio upstream request was not cancelled")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("multimodal timeout handler did not return")
	}
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("timeout response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestMultimodalEndpointRejectsMalformedAttachment(t *testing.T) {
	t.Parallel()

	handler := newMultimodalTestHandler(t, func(
		context.Context,
		MultimodalRunRequest,
	) (MultimodalRunResponse, error) {
		t.Fatal("runner should not be called")
		return MultimodalRunResponse{}, nil
	})

	body := `{
		"prompt": "Describe the image",
		"attachments": [
			{
			"name": "sample.wav",
			"mimeType": "audio/wav",
			"dataBase64": "%%%not-base64%%%"
			}
		]
	}`
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/multimodal",
		strings.NewReader(body),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestMultimodalEndpointAcceptsDocumentedMaximumAttachment(t *testing.T) {
	var capturedSize int64
	handler := newMultimodalTestHandler(t, func(
		_ context.Context,
		request MultimodalRunRequest,
	) (MultimodalRunResponse, error) {
		if len(request.AttachmentPaths) != 1 {
			t.Fatalf("attachment paths = %#v, want one", request.AttachmentPaths)
		}
		info, err := os.Stat(request.AttachmentPaths[0])
		if err != nil {
			t.Fatalf("stat attachment: %v", err)
		}
		capturedSize = info.Size()
		return MultimodalRunResponse{Text: "ok"}, nil
	})

	body := multimodalTestBody(maxMultimodalAttachmentBytes)
	if len(body) > maxMultimodalRequestBytes {
		t.Fatalf("test body = %d bytes, cap = %d", len(body), maxMultimodalRequestBytes)
	}
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/multimodal",
		strings.NewReader(body),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if capturedSize != maxMultimodalAttachmentBytes {
		t.Fatalf("attachment size = %d, want %d", capturedSize, maxMultimodalAttachmentBytes)
	}
}

func TestMultimodalEndpointRejectsOversizedAttachment(t *testing.T) {
	handler := newMultimodalTestHandler(t, func(
		context.Context,
		MultimodalRunRequest,
	) (MultimodalRunResponse, error) {
		t.Fatal("runner should not be called")
		return MultimodalRunResponse{}, nil
	})
	body := multimodalTestBody(maxMultimodalAttachmentBytes + 1)
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/multimodal",
		strings.NewReader(body),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "attachment 1 is too large") {
		t.Fatalf("body = %q, want oversized attachment error", rec.Body.String())
	}
}

func TestMultimodalEndpointReturns413ForOversizedJSONBody(t *testing.T) {
	handler := newMultimodalTestHandler(t, func(
		context.Context,
		MultimodalRunRequest,
	) (MultimodalRunResponse, error) {
		t.Fatal("runner should not be called")
		return MultimodalRunResponse{}, nil
	})
	body := `{"runnerId":"selected","prompt":"` + strings.Repeat("x", maxMultimodalRequestBytes) + `"}`
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/multimodal",
		strings.NewReader(body),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "decode multimodal request") {
		t.Fatalf("body = %q, want MaxBytesError-specific response", rec.Body.String())
	}
}

func multimodalTestBody(decodedAttachmentBytes int) string {
	data := base64.StdEncoding.EncodeToString(
		[]byte(strings.Repeat("a", decodedAttachmentBytes)),
	)
	return `{"prompt":"Describe the audio","attachments":[{"name":"sample.wav","mimeType":"audio/wav","dataBase64":"` + data + `"}]}`
}

func newMultimodalTestHandler(
	t *testing.T,
	runner MultimodalRunner,
) http.Handler {
	t.Helper()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	return New(Options{
		Proxy:            upstreamProxy,
		MultimodalRunner: runner,
		BackendReporter: func(context.Context) ([]BackendStatus, error) {
			return []BackendStatus{{Backend: "cpu", State: "available"}}, nil
		},
	}).Handler()
}
