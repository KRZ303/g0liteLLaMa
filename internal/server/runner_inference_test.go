package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

func TestRunnerTargetedInferenceUsesExactRunnerWithoutRouteMutation(t *testing.T) {
	t.Parallel()

	var targetHits atomic.Int32
	var targetPath string
	var targetBody map[string]any
	var targetHeaders http.Header
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		targetPath = r.URL.RequestURI()
		targetHeaders = r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&targetBody); err != nil {
			t.Errorf("decode target body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	var fallbackHits atomic.Int32
	fallback := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { fallbackHits.Add(1) }))
	defer fallback.Close()
	upstreamProxy, err := proxy.New(fallback.URL)
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]string{"main": "other-runner"}
	controller := staticRunnerController{snapshot: RunnerSnapshotResponse{
		Runners: []RunnerSnapshot{{ID: "chosen", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}},
		Routes:  routes,
	}}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: controller}).Handler()
	body := `{"model":"chosen","upstream":"http://attacker.invalid","path":"/evil"}`
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/chosen/chat/completions?path=/evil", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer renderer-secret")
	request.Header.Set("Proxy-Authorization", "Basic renderer-secret")
	request.Header.Set("Cookie", "g0litellama_session=renderer-secret")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if targetHits.Load() != 1 || fallbackHits.Load() != 0 {
		t.Fatalf("target hits = %d, fallback hits = %d", targetHits.Load(), fallbackHits.Load())
	}
	if targetPath != "/v1/chat/completions" {
		t.Fatalf("target path = %q", targetPath)
	}
	if targetBody["upstream"] != "http://attacker.invalid" || targetBody["path"] != "/evil" {
		t.Fatalf("request body was not transparently forwarded: %#v", targetBody)
	}
	if routes["main"] != "other-runner" {
		t.Fatalf("global route mutated: %#v", routes)
	}
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie"} {
		if value := targetHeaders.Get(name); value != "" {
			t.Fatalf("%s leaked upstream: %q", name, value)
		}
	}
}

func TestRunnerTargetedRerankRejectsSelfTargetsBeforeDial(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[0]"}}]}`)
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
		{name: "exact listener origin", listenerAddr: targetHost, upstream: target.URL},
		{name: "localhost alias", listenerAddr: "localhost:" + targetPort, upstream: target.URL},
		{name: "IPv6 loopback alias", listenerAddr: "[::1]:" + targetPort, upstream: target.URL},
		{name: "recursive native route", listenerAddr: "127.0.0.1:9379", upstream: target.URL + "/g0litellama/v1/runners/other/rerank"},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstreamProxy, err := proxy.New("http://127.0.0.1:1")
			if err != nil {
				t.Fatal(err)
			}
			runner := RunnerSnapshot{ID: "runner", Role: "main", ModelID: "model", Launch: true, State: "running", Health: "healthy", Upstream: test.upstream}
			handler := New(Options{Proxy: upstreamProxy, ListenerAddr: test.listenerAddr, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`))
			request.Host = "attacker.invalid"
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), `"code":"runner_self_route"`) {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("self-target dial count = %d, want 0", hits.Load())
	}
}

func TestRunnerTargetedRerankAllowsDifferentUpstreamPort(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[0]"}}]}`)
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "main", ModelID: "model", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, ListenerAddr: "127.0.0.1:9379", RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`))
	request.Host = strings.TrimPrefix(target.URL, "http://")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestResolveRunnerInferenceGuardIsAvailableToMultimodalCallers(t *testing.T) {
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: "http://localhost:9379"}
	server := New(Options{ListenerAddr: "127.0.0.1:9379", RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}})
	defer server.Close()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/multimodal", nil)
	request.Host = "attacker.invalid"

	_, err := server.resolveRunnerInference(request, server.runnerController.Snapshot(), "runner", control.RunnerInferenceChat)
	if !errors.Is(err, errRunnerSelfRoute) {
		t.Fatalf("multimodal runner resolution error = %v, want self-route rejection", err)
	}
}

func TestTrustedLocalAddressGuardsChatRerankAndMultimodal(t *testing.T) {
	listener := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9379}
	runner := RunnerSnapshot{ID: "runner", Runtime: "litert", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: "http://localhost:9379"}
	server := New(Options{
		ListenerAddr:     "127.0.0.1:1",
		RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}},
	})
	defer server.Close()
	for _, test := range []struct {
		name string
		path string
		body string
	}{
		{name: "chat", path: "/g0litellama/v1/runners/runner/chat/completions", body: `{"model":"runner"}`},
		{name: "rerank", path: "/g0litellama/v1/runners/runner/rerank", body: `{"query":"q","documents":["d"]}`},
		{name: "multimodal", path: "/g0litellama/v1/multimodal", body: `{"runnerId":"runner","prompt":"p"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			request.Host = "attacker.invalid"
			request.Header.Set("Content-Type", "application/json")
			request = request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, listener))
			recorder := httptest.NewRecorder()
			server.Handler().ServeHTTP(recorder, request)
			if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "resolves to this server") {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestSynthesizedWebSocketRequestPreservesTrustedLocalAddress(t *testing.T) {
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: "http://localhost:9379"}
	server := New(Options{RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}})
	defer server.Close()
	requestPath, err := url.Parse("/g0litellama/v1/runners/runner/rerank")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9379})
	response := server.nativeWebSocketAPIResponse(ctx, http.MethodPost, requestPath, map[string]string{"Content-Type": "application/json"}, []byte(`{"query":"q","documents":["d"]}`))
	if response.status != http.StatusConflict || !strings.Contains(string(response.body), `"code":"runner_self_route"`) {
		t.Fatalf("response = %d %s", response.status, response.body)
	}
}

func TestRunnerTargetedLiteRTChatMapsInteractiveFields(t *testing.T) {
	t.Parallel()

	var body map[string]any
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode LiteRT body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer target.Close()

	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "litert", Runtime: "litert", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/litert/chat/completions", strings.NewReader(`{
		"model":"gemma","messages":[{"role":"user","content":"hello"}],"stream":false,
		"thinking":true,"max_tokens":321,"temperature":0.2,"top_p":0.8,"top_k":17,"seed":9,
		"tools":[{"type":"function","function":{"name":"lookup"}}],"tool_choice":"auto",
		"response_format":{"type":"json_object"},"metadata":{"trace":"kept"},
		"chat_template_kwargs":{"enable_thinking":true}
	}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if body["reasoning_effort"] != "high" || body["max_completion_tokens"] != float64(321) {
		t.Fatalf("LiteRT mapped fields = %#v", body)
	}
	for _, field := range []string{"thinking", "max_tokens", "chat_template_kwargs"} {
		if _, ok := body[field]; ok {
			t.Fatalf("LiteRT body retained legacy field %q: %#v", field, body)
		}
	}
	if body["temperature"] != 0.2 || body["top_p"] != 0.8 || body["top_k"] != float64(17) || body["seed"] != float64(9) {
		t.Fatalf("LiteRT sampler fields = %#v", body)
	}
	for _, field := range []string{"tools", "tool_choice", "response_format", "metadata"} {
		if _, ok := body[field]; !ok {
			t.Fatalf("LiteRT body omitted %q: %#v", field, body)
		}
	}
}

func TestRunnerTargetedLiteRTChatValidatesThinkingWithReasoningEffort(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		body       string
		wantStatus int
		wantEffort string
	}{
		{name: "effort absent thinking true", body: `{"messages":[],"thinking":true}`, wantStatus: http.StatusOK, wantEffort: "high"},
		{name: "effort absent thinking false", body: `{"messages":[],"thinking":false}`, wantStatus: http.StatusOK, wantEffort: "none"},
		{name: "effort present thinking true", body: `{"messages":[],"reasoning_effort":"medium","thinking":true}`, wantStatus: http.StatusOK, wantEffort: "medium"},
		{name: "effort present thinking false", body: `{"messages":[],"reasoning_effort":"medium","thinking":false}`, wantStatus: http.StatusOK, wantEffort: "medium"},
		{name: "effort absent thinking invalid", body: `{"messages":[],"thinking":"yes"}`, wantStatus: http.StatusBadRequest},
		{name: "effort present thinking invalid", body: `{"messages":[],"reasoning_effort":"medium","thinking":"yes"}`, wantStatus: http.StatusBadRequest},
		{name: "effort absent thinking null", body: `{"messages":[],"thinking":null}`, wantStatus: http.StatusBadRequest},
		{name: "effort present thinking null", body: `{"messages":[],"reasoning_effort":"medium","thinking":null}`, wantStatus: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			var hits atomic.Int32
			var received map[string]any
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
					t.Errorf("decode LiteRT body: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
			}))
			defer target.Close()

			upstreamProxy, err := proxy.New("http://127.0.0.1:1")
			if err != nil {
				t.Fatal(err)
			}
			runner := RunnerSnapshot{ID: "litert", Runtime: "litert", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
			handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/litert/chat/completions", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
			if test.wantStatus == http.StatusBadRequest {
				var response openAIErrorResponse
				if hits.Load() != 0 || json.Unmarshal(recorder.Body.Bytes(), &response) != nil || response.Error.Code == "" || !strings.Contains(response.Error.Message, "thinking") {
					t.Fatalf("upstream hits = %d, response = %#v %s", hits.Load(), response, recorder.Body.String())
				}
				return
			}
			if hits.Load() != 1 || received["reasoning_effort"] != test.wantEffort {
				t.Fatalf("upstream hits = %d, LiteRT body = %#v", hits.Load(), received)
			}
			if _, ok := received["thinking"]; ok {
				t.Fatalf("LiteRT body retained thinking: %#v", received)
			}
		})
	}
}

func TestRunnerTargetedInferenceRejectsIneligibleRunners(t *testing.T) {
	t.Parallel()

	ready := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: "http://127.0.0.1:1"}
	tests := []struct {
		name   string
		runner *RunnerSnapshot
		path   string
		status int
		code   string
	}{
		{name: "missing", path: "/g0litellama/v1/runners/missing/chat/completions", status: http.StatusNotFound, code: "runner_not_found"},
		{name: "stopped", runner: func() *RunnerSnapshot { r := ready; r.State = "stopped"; return &r }(), path: "/g0litellama/v1/runners/runner/chat/completions", status: http.StatusServiceUnavailable, code: "runner_stopped"},
		{name: "external", runner: func() *RunnerSnapshot { r := ready; r.Launch = false; return &r }(), path: "/g0litellama/v1/runners/runner/chat/completions", status: http.StatusConflict, code: "runner_external"},
		{name: "unready", runner: func() *RunnerSnapshot { r := ready; r.Health = "unknown"; return &r }(), path: "/g0litellama/v1/runners/runner/chat/completions", status: http.StatusServiceUnavailable, code: "runner_unready"},
		{name: "role mismatch", runner: func() *RunnerSnapshot { r := ready; r.Role = "embedding"; return &r }(), path: "/g0litellama/v1/runners/runner/chat/completions", status: http.StatusConflict, code: "runner_incompatible"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var runners []RunnerSnapshot
			if test.runner != nil {
				runners = append(runners, *test.runner)
			}
			fallback, err := proxy.New("http://127.0.0.1:1")
			if err != nil {
				t.Fatal(err)
			}
			handler := New(Options{Proxy: fallback, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: runners}}}).Handler()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{"model":"runner"}`))
			request.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.status, recorder.Body.String())
			}
			var response ActionAPIError
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Code != test.code {
				t.Fatalf("code = %q, want %q", response.Code, test.code)
			}
		})
	}
}

func TestRunnerTargetedInferenceRejectsMalformedAndOversizedBodies(t *testing.T) {
	t.Parallel()

	fallback, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "embedding", Launch: true, State: "running", Health: "healthy", Upstream: "http://127.0.0.1:1"}
	handler := New(Options{Proxy: fallback, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()

	for _, test := range []struct {
		name   string
		body   []byte
		status int
	}{
		{name: "malformed", body: []byte(`{"model":`), status: http.StatusBadRequest},
		{name: "oversized", body: append([]byte(`{"input":"`), append(bytes.Repeat([]byte("x"), maxEmbeddingRequestBytes), []byte(`"}`)...)...), status: http.StatusRequestEntityTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/embeddings", bytes.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.status, recorder.Body.String())
			}
		})
	}
}

func TestRunnerTargetedInferenceRequiresExactJSONMediaType(t *testing.T) {
	t.Parallel()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "embedding", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	for _, test := range []struct {
		name        string
		contentType string
		want        int
	}{
		{name: "missing", want: http.StatusUnsupportedMediaType},
		{name: "JSONP prefix", contentType: "application/jsonp", want: http.StatusUnsupportedMediaType},
		{name: "JSON parameters", contentType: "application/json; charset=utf-8", want: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/embeddings", strings.NewReader(`{"input":"x"}`))
			if test.contentType != "" {
				request.Header.Set("Content-Type", test.contentType)
			}
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}

func TestRunnerTargetedDedicatedRerankUsesFixedPath(t *testing.T) {
	t.Parallel()
	var path string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"reranker","results":[{"index":0,"relevance_score":0.9}]}`)
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "reranker", Role: "reranking", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/reranker/rerank?path=/evil", strings.NewReader(`{"query":"q","documents":["d"]}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || path != "/v1/rerank" {
		t.Fatalf("status = %d path = %q body=%s", recorder.Code, path, recorder.Body.String())
	}
}

func TestRunnerTargetedDedicatedRerankValidatesRequestBeforeDial(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "reranker", Role: "reranking", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/reranker/rerank", strings.NewReader(`{"query":"","documents":[]}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest || hits.Load() != 0 {
		t.Fatalf("status = %d hits = %d body=%s", recorder.Code, hits.Load(), recorder.Body.String())
	}
}

func TestRunnerTargetedDedicatedRerankRejectsInvalidResponseShape(t *testing.T) {
	t.Parallel()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"reranker","results":[{"index":0}]}`)
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "reranker", Role: "reranking", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/reranker/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway || !strings.Contains(recorder.Body.String(), `"code":"runner_upstream_error"`) {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestRunnerTargetedInferenceMapsEveryUpstreamNonSuccessToStableError(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		role        string
		path        string
		body        string
		contentType string
	}{
		{name: "streaming chat", role: "main", path: "/g0litellama/v1/runners/runner/chat/completions", body: `{"stream":true}`, contentType: "text/event-stream"},
		{name: "embeddings", role: "embedding", path: "/g0litellama/v1/runners/runner/embeddings", body: `{"input":"x"}`, contentType: "application/json"},
		{name: "dedicated rerank", role: "reranking", path: "/g0litellama/v1/runners/runner/rerank", body: `{"query":"q","documents":["d"]}`, contentType: "application/json"},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `upstream secret https://user:pass@runner.invalid/private?token=secret`)
			}))
			defer target.Close()
			upstreamProxy, err := proxy.New("http://127.0.0.1:1")
			if err != nil {
				t.Fatal(err)
			}
			runner := RunnerSnapshot{ID: "runner", Role: test.role, Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
			handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadGateway || !strings.Contains(recorder.Body.String(), `"code":"runner_upstream_error"`) {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
			for _, leaked := range []string{"Unauthorized", "upstream secret", "user:pass", "runner.invalid", "token=secret"} {
				if strings.Contains(recorder.Body.String(), leaked) {
					t.Fatalf("response leaked %q: %s", leaked, recorder.Body.String())
				}
			}
		})
	}
}

func TestRunnerTargetedInferenceRejectsRedirect(t *testing.T) {
	t.Parallel()

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.invalid/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/chat/completions", strings.NewReader(`{"model":"runner"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if location := recorder.Header().Get("Location"); location != "" {
		t.Fatalf("redirect location leaked to client: %q", location)
	}
}

func TestRunnerTargetedInferenceRejectsMalformedAndOversizedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body []byte
	}{
		{name: "malformed", body: []byte("not-json")},
		{name: "oversized despite stream flag", body: append([]byte(`{"data":"`), append(bytes.Repeat([]byte("x"), (1<<20)+1), []byte(`"}`)...)...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(test.body) }))
			defer target.Close()
			upstreamProxy, err := proxy.New("http://127.0.0.1:1")
			if err != nil {
				t.Fatal(err)
			}
			runner := RunnerSnapshot{ID: "runner", Role: "embedding", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
			handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/embeddings", strings.NewReader(`{"model":"runner","input":"x","stream":true}`))
			request.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadGateway {
				t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestRunnerTargetedInferenceCancellationReachesUpstream(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		target.CloseClientConnections()
		target.Close()
	})
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/chat/completions", strings.NewReader(`{"model":"runner","stream":true}`)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() { handler.ServeHTTP(httptest.NewRecorder(), request); close(done) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("upstream did not start")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("upstream did not observe cancellation")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handler did not stop after cancellation")
	}
}

func TestRunnerTargetedInferenceHonorsResponseHeaderTimeout(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		target.CloseClientConnections()
		target.Close()
	})

	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{ResponseHeaderTimeout: 25 * time.Millisecond}
	t.Cleanup(transport.CloseIdleConnections)
	upstreamProxy.SetTransport(transport)
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/chat/completions", strings.NewReader(`{"model":"runner"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("upstream did not start")
	}
}

func TestRunnerTargetedInferencePreservesPartialStreamOnDisconnect(t *testing.T) {
	t.Parallel()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		// Deliberately end without the OpenAI [DONE] marker.
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/chat/completions", strings.NewReader(`{"model":"runner","stream":true}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if body := recorder.Body.String(); !strings.Contains(body, `"content":"partial"`) || strings.Contains(body, "[DONE]") {
		t.Fatalf("partial disconnected stream = %q", body)
	}
}

func TestTargetedMainRerankStripsRendererCredentials(t *testing.T) {
	t.Parallel()
	var headers http.Header
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header.Clone()
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[0]"}}],"usage":{}}`))
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "main", ModelID: "model", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Proxy-Authorization", "Basic secret")
	request.Header.Set("Cookie", "secret=yes")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie"} {
		if value := headers.Get(name); value != "" {
			t.Fatalf("%s leaked upstream: %q", name, value)
		}
	}
}

func TestTargetedMainRerankCapsUpstreamResponse(t *testing.T) {
	t.Parallel()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[0]"}}],"padding":"`)
		_, _ = io.WriteString(w, strings.Repeat("x", maxRerankUpstreamResponseBytes+1))
		_, _ = io.WriteString(w, `"}`)
	}))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	runner := RunnerSnapshot{ID: "runner", Role: "main", ModelID: "model", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway || !strings.Contains(recorder.Body.String(), `"code":"runner_upstream_error"`) {
		t.Fatalf("targeted rerank response = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestTargetedChatObservationDoesNotCreateDuplicateSession(t *testing.T) {
	t.Parallel()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"choices":[]}`)) }))
	defer target.Close()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	bus := store.NewCommandBus(store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "session", Sessions: map[string]store.ChatSession{"session": {ID: "session", Revision: 1, TargetRole: "main", Stream: true, Status: "idle"}}}})
	runner := RunnerSnapshot{ID: "runner", Role: "main", Launch: true, State: "running", Health: "healthy", Upstream: target.URL}
	handler := New(Options{Proxy: upstreamProxy, CommandBus: bus, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/chat/completions", strings.NewReader(`{"model":"runner"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if sessions := bus.State().Chat.Sessions; len(sessions) != 1 {
		t.Fatalf("sessions = %#v, want one canonical session", sessions)
	}
}
