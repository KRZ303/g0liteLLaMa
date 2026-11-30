package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
)

func TestWebSocketAPIRequestControlsRunner(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch:   false,
			ModelID:  "gemma4-e2b",
			Upstream: "http://127.0.0.1:9381",
		},
	})
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	createBody := `{
		"id": "rerank-llamacpp",
		"runtime": "llamacpp",
		"role": "reranking",
		"backend": "cpu",
		"modelPath": "models/llamacpp/reranking/Qwen3-Reranker-0.6B-Q4_K_M.gguf",
		"modelId": "qwen3-reranker-q4km",
		"host": "127.0.0.1",
		"port": 9493,
		"launch": false,
		"upstream": "http://127.0.0.1:9493"
	}`
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "create-runner",
		"method":     "POST",
		"path":       "/g0litellama/v1/runners",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(createBody)),
	})
	createResponse := readAPIResponse(t, client, "create-runner")
	if createResponse.status != http.StatusCreated {
		t.Fatalf("create status = %d, want %d", createResponse.status, http.StatusCreated)
	}

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "start-runner",
		"method": "POST",
		"path":   "/g0litellama/v1/runners/rerank-llamacpp/start",
	})
	startResponse := readAPIResponse(t, client, "start-runner")
	if startResponse.status != http.StatusOK {
		t.Fatalf("start status = %d, want %d", startResponse.status, http.StatusOK)
	}
	if got, ok := runtimeSupervisor.UpstreamForPath("/v1/rerank"); !ok || got != "http://127.0.0.1:9493" {
		t.Fatalf("rerank upstream = %q/%v, want created runner", got, ok)
	}

	patchBody := `{"backend":"gpu","port":9593}`
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "patch-runner",
		"method":     "PATCH",
		"path":       "/g0litellama/v1/runners/rerank-llamacpp",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(patchBody)),
	})
	patchResponse := readAPIResponse(t, client, "patch-runner")
	if patchResponse.status != http.StatusOK {
		t.Fatalf("patch status = %d, want %d", patchResponse.status, http.StatusOK)
	}
}

func TestWebSocketOpenAIProxyRejectsLocalAddressSelfRouteBeforeDial(t *testing.T) {
	httpServer := httptest.NewUnstartedServer(nil)
	target := "http://" + httpServer.Listener.Addr().String()
	upstreamProxy, err := proxy.New(target)
	if err != nil {
		t.Fatal(err)
	}
	transport := &sentinelRoundTripper{}
	upstreamProxy.SetTransport(transport)
	httpServer.Config.Handler = New(Options{Proxy: upstreamProxy, ListenerAddr: "attacker.invalid:1"}).Handler()
	httpServer.Start()
	t.Cleanup(httpServer.Close)

	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()
	client.WriteJSON(t, map[string]any{
		"type": "api.request", "id": "request-1", "method": "POST", "path": "/v1/chat/completions",
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"model":"m"}`)),
	})

	response := readAPIResponse(t, client, "request-1")
	if response.status != http.StatusLoopDetected || transport.calls != 0 {
		t.Fatalf("self-route response = %d, transport calls = %d", response.status, transport.calls)
	}
}

func TestWebSocketRerankMatchesHTTPAdapterSelection(t *testing.T) {
	for _, test := range []struct {
		name          string
		dedicated     bool
		wantPath      string
		wantModel     string
		upstreamReply string
	}{
		{name: "main model adapter", wantPath: "/v1/chat/completions", wantModel: "gemma-main", upstreamReply: `{"choices":[{"message":{"content":"[1,0]"}}]}`},
		{name: "dedicated reranker", dedicated: true, wantPath: "/v1/rerank", wantModel: "qwen-rerank", upstreamReply: `{"model":"qwen-rerank","results":[{"index":1,"relevance_score":0.9}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var seenPath string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, test.upstreamReply)
			}))
			defer upstream.Close()
			rerankURL := ""
			if test.dedicated {
				rerankURL = upstream.URL
			}
			handler := rerankTestHandler(t, upstream.URL, rerankURL)
			httpServer := httptest.NewServer(handler)
			defer httpServer.Close()
			client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
			defer client.Close()
			client.WriteJSON(t, map[string]any{
				"type": "api.request", "id": "request-1", "method": "POST", "path": "/v1/rerank",
				"headers":    map[string]string{"content-type": "application/json"},
				"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"query":"q","documents":["a","b"]}`)),
			})

			response := readAPIResponse(t, client, "request-1")
			var decoded rerankResponse
			if response.status != http.StatusOK || json.Unmarshal(response.body, &decoded) != nil || decoded.Model != test.wantModel || seenPath != test.wantPath {
				t.Fatalf("rerank response = %d %#v, upstream path = %q", response.status, decoded, seenPath)
			}
		})
	}
}

func TestWebSocketAPICancelCancelsRunnerControlRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		action string
	}{
		{name: "start", action: "start"},
		{name: "restart", action: "restart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			controller := newBlockingRunnerController()
			handler := New(Options{RunnerController: controller}).Handler()
			httpServer := httptest.NewServer(handler)
			t.Cleanup(httpServer.Close)
			client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
			defer client.Close()

			requestID := "runner-" + tc.action
			client.WriteJSON(t, map[string]any{
				"type":   "api.request",
				"id":     requestID,
				"method": "POST",
				"path":   "/g0litellama/v1/runners/LM-M-1/" + tc.action,
			})
			select {
			case <-controller.startedCh:
			case <-time.After(2 * time.Second):
				t.Fatalf("runner %s did not begin", tc.action)
			}

			client.WriteJSON(t, map[string]string{"type": "api.cancel", "id": requestID})
			controller.waitCancelled(t)

			response := readAPIResponse(t, client, requestID)
			if response.status != http.StatusBadGateway {
				t.Fatalf("cancel response status = %d, want %d", response.status, http.StatusBadGateway)
			}
		})
	}
}

func TestWebSocketAPIRequestSelectsRunnerRoute(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	for _, spec := range []supervisor.RunnerSpec{
		{
			ID:       "main-one",
			Runtime:  supervisor.RuntimeLlamaCPP,
			Role:     supervisor.RoleMain,
			Backend:  supervisor.BackendCPU,
			ModelID:  "main-one",
			Host:     "127.0.0.1",
			Port:     9491,
			Launch:   false,
			Upstream: "http://127.0.0.1:9491",
		},
		{
			ID:       "main-two",
			Runtime:  supervisor.RuntimeLlamaCPP,
			Role:     supervisor.RoleMain,
			Backend:  supervisor.BackendCPU,
			ModelID:  "main-two",
			Host:     "127.0.0.1",
			Port:     9492,
			Launch:   false,
			Upstream: "http://127.0.0.1:9492",
		},
	} {
		if _, err := runtimeSupervisor.CreateRunner(spec); err != nil {
			t.Fatalf("create runner %s: %v", spec.ID, err)
		}
	}
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "route-runner",
		"method":     "POST",
		"path":       "/g0litellama/v1/runners/main-one/route",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"role":"main"}`)),
	})
	routeResponse := readAPIResponse(t, client, "route-runner")
	if routeResponse.status != http.StatusOK {
		t.Fatalf("route status = %d, want %d", routeResponse.status, http.StatusOK)
	}
	if got, ok := runtimeSupervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("main route = %q/%v, want main-one", got, ok)
	}
}

func TestWebSocketStatusGetReturnsStatusEnvelope(t *testing.T) {
	t.Parallel()

	controller := &fakeRuntimeController{
		status: RuntimeStatus{
			State:       "running",
			Mode:        "debug",
			ModelID:     "gemma4-e2b",
			LogSequence: 7,
		},
	}
	handler := New(Options{
		RuntimeController: controller,
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]string{"type": "status.get"})
	var envelope struct {
		Type   string         `json:"type"`
		Status StatusResponse `json:"status"`
	}
	client.ReadJSON(t, &envelope)

	if envelope.Type != "status" {
		t.Fatalf("message type = %q, want status", envelope.Type)
	}
	if envelope.Status.Runtime == nil {
		t.Fatal("status.runtime is nil")
	}
	if envelope.Status.Runtime.Mode != "debug" {
		t.Fatalf("runtime mode = %q, want debug", envelope.Status.Runtime.Mode)
	}
	if envelope.Status.Runtime.LogSequence != 7 {
		t.Fatalf("log sequence = %d, want 7", envelope.Status.Runtime.LogSequence)
	}
}

func TestWebSocketRuntimeControlCompatibilityInvokesController(t *testing.T) {
	t.Parallel()

	controller := &fakeRuntimeController{
		status: RuntimeStatus{State: "stopped", Mode: "release"},
	}
	handler := New(Options{
		RuntimeController: controller,
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]string{"type": "runtime.start", "mode": "debug"})
	readStatusMessage(t, client)
	client.WriteJSON(t, map[string]string{"type": "runtime.restart", "mode": "release"})
	readStatusMessage(t, client)
	client.WriteJSON(t, map[string]string{"type": "runtime.stop"})
	readStatusMessage(t, client)

	controller.mu.Lock()
	defer controller.mu.Unlock()
	got := strings.Join(controller.calls, ",")
	want := "start:debug,restart:release,stop"
	if got != want {
		t.Fatalf("controller calls = %q, want %q", got, want)
	}
}

func TestWebSocketAPICancelCancelsRuntimeControlRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		typ  string
	}{
		{name: "start", typ: "runtime.start"},
		{name: "restart", typ: "runtime.restart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			controller := newBlockingRuntimeController()
			handler := New(Options{RuntimeController: controller}).Handler()
			httpServer := httptest.NewServer(handler)
			t.Cleanup(httpServer.Close)
			client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
			defer client.Close()

			requestID := "runtime-" + tc.name
			client.WriteJSON(t, map[string]string{"type": tc.typ, "id": requestID, "mode": "debug"})
			select {
			case <-controller.startedCh:
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not begin", tc.typ)
			}

			client.WriteJSON(t, map[string]string{"type": "api.cancel", "id": requestID})
			controller.waitCancelled(t)
		})
	}
}

func TestWebSocketRuntimeControlForwardsConfig(t *testing.T) {
	t.Parallel()

	controller := &fakeRuntimeController{
		status: RuntimeStatus{State: "stopped", Mode: "release"},
	}
	handler := New(Options{
		RuntimeController: controller,
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "runtime.start",
		"mode": "debug",
		"config": map[string]any{
			"runtimeExe":       "/opt/litert-lm",
			"runtimeHost":      "127.0.0.1",
			"runtimePort":      9481,
			"modelFile":        "models/litert/main/gemma-4-E2B-it.litertlm",
			"modelId":          "gemma4-e2b",
			"huggingfaceToken": "hf_secret",
			"importModel":      false,
			"launchRuntime":    true,
			"runtimeVerbose":   true,
		},
	})
	readStatusMessage(t, client)

	controller.mu.Lock()
	defer controller.mu.Unlock()
	if len(controller.configs) != 1 {
		t.Fatalf("captured configs = %d, want 1", len(controller.configs))
	}
	got := controller.configs[0]
	if got.RuntimeExe != "/opt/litert-lm" {
		t.Fatalf("runtime exe = %q", got.RuntimeExe)
	}
	if got.RuntimeHost != "127.0.0.1" || got.RuntimePort == nil || *got.RuntimePort != 9481 {
		t.Fatalf("runtime address = %s:%v", got.RuntimeHost, got.RuntimePort)
	}
	if got.ModelFile != "models/litert/main/gemma-4-E2B-it.litertlm" {
		t.Fatalf("model file = %q", got.ModelFile)
	}
	if got.ModelID != "gemma4-e2b" {
		t.Fatalf("model id = %q", got.ModelID)
	}
	if got.HuggingFaceToken == nil || *got.HuggingFaceToken != "hf_secret" {
		t.Fatalf("hugging face token = %#v", got.HuggingFaceToken)
	}
	if got.ImportModel == nil || *got.ImportModel {
		t.Fatalf("import model = %#v, want false", got.ImportModel)
	}
	if got.LaunchRuntime == nil || !*got.LaunchRuntime {
		t.Fatalf("launch runtime = %#v, want true", got.LaunchRuntime)
	}
	if got.RuntimeVerbose == nil || !*got.RuntimeVerbose {
		t.Fatalf("runtime verbose = %#v, want true", got.RuntimeVerbose)
	}
}

func TestWebSocketRuntimeControlRejectsInvalidRuntimePort(t *testing.T) {
	t.Parallel()

	controller := &fakeRuntimeController{
		status: RuntimeStatus{State: "stopped", Mode: "release"},
	}
	handler := New(Options{
		RuntimeController: controller,
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "runtime.start",
		"mode": "release",
		"config": map[string]any{
			"runtimePort": 0,
		},
	})

	var envelope struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "error" {
		t.Fatalf("message type = %q, want error", envelope.Type)
	}
	if !strings.Contains(envelope.Message, "runtime port must be between 1 and 65535") {
		t.Fatalf("error message = %q", envelope.Message)
	}
}

func TestWebSocketLogsSubscribeReplaysAndStreamsLogEntries(t *testing.T) {
	t.Parallel()

	logs := NewLogBroadcaster(8)
	first := logs.Publish("runtime", "stdout", "ready")
	handler := New(Options{
		RuntimeController: &fakeRuntimeController{
			status: RuntimeStatus{State: "running"},
		},
		Logs: logs,
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]string{"type": "logs.subscribe"})
	replayed := readLogMessage(t, client)
	if replayed.Seq != first.Seq || replayed.Line != "ready" {
		t.Fatalf("replayed log = %#v, want seq %d line ready", replayed, first.Seq)
	}

	next := logs.Publish("runtime", "stderr", "warn")
	streamed := readLogMessage(t, client)
	if streamed.Seq != next.Seq || streamed.Stream != "stderr" || streamed.Line != "warn" {
		t.Fatalf("streamed log = %#v, want %#v", streamed, next)
	}
}

func TestWebSocketStreamsRuntimeStatusChanges(t *testing.T) {
	t.Parallel()

	controller := &fakeRuntimeController{
		status: RuntimeStatus{State: "running", Mode: "release"},
	}
	statusEvents := NewStatusBroadcaster()
	handler := New(Options{
		RuntimeController: controller,
		Logs:              NewLogBroadcaster(8),
		StatusEvents:      statusEvents,
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]string{"type": "status.get"})
	initial := readStatusMessage(t, client)
	if initial.Runtime == nil || initial.Runtime.State != "running" {
		t.Fatalf("initial runtime status = %#v, want running", initial.Runtime)
	}

	controller.setStatus(RuntimeStatus{
		State:  "exited",
		Mode:   "release",
		Detail: "runtime exited",
	})
	statusEvents.Publish()

	status := readStatusMessage(t, client)
	if status.Runtime == nil {
		t.Fatal("status.runtime is nil")
	}
	if status.Runtime.State != "exited" {
		t.Fatalf("runtime state = %q, want exited", status.Runtime.State)
	}
	if status.Runtime.Detail != "runtime exited" {
		t.Fatalf("runtime detail = %q", status.Runtime.Detail)
	}
}

func TestWebSocketRuntimeControlRecoversPanic(t *testing.T) {
	handler := New(Options{
		RuntimeController: panicRuntimeController{},
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "runtime.start",
		"id":   "panic-runtime",
		"mode": RuntimeModeRelease,
	})

	var envelope struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "error" || !strings.Contains(envelope.Message, "runtime control panic") {
		t.Fatalf("envelope = %#v, want recovered runtime panic error", envelope)
	}

	client.WriteJSON(t, map[string]string{"type": "status.get"})
	readStatusMessage(t, client)
}

func TestWebSocketRuntimeControlWithoutIDRecoversPanic(t *testing.T) {
	handler := New(Options{
		RuntimeController: panicRuntimeController{},
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "runtime.start",
		"mode": RuntimeModeRelease,
	})

	var envelope struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "error" || !strings.Contains(envelope.Message, "runtime control panic") {
		t.Fatalf("envelope = %#v, want recovered runtime panic error", envelope)
	}

	client.WriteJSON(t, map[string]string{"type": "status.get"})
	readStatusMessage(t, client)
}

func TestWebSocketRuntimeStopRecoversPanic(t *testing.T) {
	handler := New(Options{
		RuntimeController: panicRuntimeController{},
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "runtime.stop",
	})

	var envelope struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "error" || !strings.Contains(envelope.Message, "runtime control panic") {
		t.Fatalf("envelope = %#v, want recovered runtime panic error", envelope)
	}

	client.WriteJSON(t, map[string]string{"type": "status.get"})
	readStatusMessage(t, client)
}

func TestWebSocketAPIRequestRecoversPanic(t *testing.T) {
	handler := New(Options{
		RunnerController: panicCreateRunnerController{},
		Logs:             NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "panic-api",
		"method":     http.MethodPost,
		"path":       "/g0litellama/v1/runners",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"id":"panic-runner"}`)),
	})

	response := readAPIResponse(t, client, "panic-api")
	if response.status != http.StatusInternalServerError ||
		!strings.Contains(string(response.body), "runner operation panicked") {
		t.Fatalf("response = %d %s, want structured runner panic error", response.status, response.body)
	}

	client.WriteJSON(t, map[string]string{"type": "status.get"})
	readStatusMessage(t, client)
}

func TestStatusSubscriptionRecoversPanicAndUnsubscribes(t *testing.T) {
	statusEvents := NewStatusBroadcaster()
	srv := New(Options{
		RuntimeController: panicStatusRuntimeController{},
		StatusEvents:      statusEvents,
	})
	stop := srv.startStatusSubscription(context.Background(), nil)
	defer stop()

	statusEvents.Publish()
	waitForStatusSubscribers(t, statusEvents, 0)
}

func TestLogSubscriptionRecoversPanicAndUnsubscribes(t *testing.T) {
	logs := NewLogBroadcaster(8)
	srv := New(Options{Logs: logs})
	stop := srv.startLogSubscription(&wsWriter{conn: panicWriteConn{}})
	defer stop()

	logs.Publish("runtime", "stdout", "panic")
	waitForLogSubscribers(t, logs, 0)
}

func TestWebSocketInvalidRuntimeModeReturnsError(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		RuntimeController: &fakeRuntimeController{},
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]string{"type": "runtime.start", "mode": "loud"})
	var envelope struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)

	if envelope.Type != "error" {
		t.Fatalf("message type = %q, want error", envelope.Type)
	}
	if !strings.Contains(envelope.Message, "mode") {
		t.Fatalf("error message = %q, want mode detail", envelope.Message)
	}
}

func TestWebSocketAPIRequestStreamsOpenAIProxyResponse(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("upstream path = %q, want /v1/chat/completions", r.URL.Path)
			http.Error(w, "bad path", http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("upstream method = %q, want POST", r.Method)
			http.Error(w, "bad method", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upstream request body: %v", err)
			http.Error(w, "read body", http.StatusInternalServerError)
			return
		}
		if string(body) != `{"stream":true}` {
			t.Errorf("upstream body = %q", body)
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		_, _ = io.WriteString(w, "data: two\n\n")
	}))
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "request-1",
		"method":     "POST",
		"path":       "/v1/chat/completions",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"stream":true}`)),
	})

	var start struct {
		Type    string            `json:"type"`
		ID      string            `json:"id"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
	}
	client.ReadJSON(t, &start)
	if start.Type != "api.response.start" || start.ID != "request-1" {
		t.Fatalf("start envelope = %#v", start)
	}
	if start.Status != http.StatusOK {
		t.Fatalf("start status = %d, want %d", start.Status, http.StatusOK)
	}

	var got string
	for {
		var envelope struct {
			Type       string `json:"type"`
			ID         string `json:"id"`
			DataBase64 string `json:"dataBase64"`
		}
		client.ReadJSON(t, &envelope)
		if envelope.ID != "request-1" {
			t.Fatalf("api envelope id = %q, want request-1", envelope.ID)
		}
		if envelope.Type == "api.response.end" {
			break
		}
		if envelope.Type != "api.response.chunk" {
			t.Fatalf("api envelope type = %q, want chunk/end", envelope.Type)
		}
		chunk, err := base64.StdEncoding.DecodeString(envelope.DataBase64)
		if err != nil {
			t.Fatalf("decode chunk: %v", err)
		}
		got += string(chunk)
	}
	if got != "data: one\n\ndata: two\n\n" {
		t.Fatalf("streamed body = %q", got)
	}
}

func TestOpenAIProxyAndWebSocketPreserveUpstreamRedirects(t *testing.T) {
	for _, status := range []int{
		http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var destinationHits atomic.Int32
			body := fmt.Sprintf("redirect %d", status)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirect-destination" {
					destinationHits.Add(1)
					_, _ = io.WriteString(w, "followed redirect")
					return
				}
				if r.URL.Path != "/v1/chat/completions" {
					t.Errorf("upstream path = %q, want /v1/chat/completions", r.URL.Path)
					http.Error(w, "bad path", http.StatusBadRequest)
					return
				}
				w.Header().Set("Location", "/redirect-destination")
				w.Header().Set("Content-Type", "text/plain")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
			}))
			t.Cleanup(upstream.Close)

			upstreamProxy, err := proxy.New(upstream.URL)
			if err != nil {
				t.Fatalf("new proxy: %v", err)
			}
			handler := New(Options{Proxy: upstreamProxy}).Handler()

			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"stream":true}`))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != status {
				t.Fatalf("HTTP status = %d, want %d", rec.Code, status)
			}
			if got := rec.Header().Get("Location"); got != "/redirect-destination" {
				t.Fatalf("HTTP Location = %q, want /redirect-destination", got)
			}
			if got := rec.Body.String(); got != body {
				t.Fatalf("HTTP body = %q, want %q", got, body)
			}

			httpServer := httptest.NewServer(handler)
			t.Cleanup(httpServer.Close)
			client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
			defer client.Close()
			client.WriteJSON(t, map[string]any{
				"type":       "api.request",
				"id":         "request-1",
				"method":     "POST",
				"path":       "/v1/chat/completions",
				"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"stream":true}`)),
			})

			var start struct {
				Type    string            `json:"type"`
				ID      string            `json:"id"`
				Status  int               `json:"status"`
				Headers map[string]string `json:"headers"`
			}
			client.ReadJSON(t, &start)
			if start.Type != "api.response.start" || start.ID != "request-1" {
				t.Fatalf("WebSocket start envelope = %#v", start)
			}
			if start.Status != status {
				t.Fatalf("WebSocket status = %d, want %d", start.Status, status)
			}
			if got := start.Headers["location"]; got != "/redirect-destination" {
				t.Fatalf("WebSocket Location = %q, want /redirect-destination", got)
			}

			var gotBody []byte
			for {
				var envelope struct {
					Type       string `json:"type"`
					ID         string `json:"id"`
					DataBase64 string `json:"dataBase64"`
				}
				client.ReadJSON(t, &envelope)
				if envelope.ID != "request-1" {
					t.Fatalf("WebSocket envelope id = %q, want request-1", envelope.ID)
				}
				if envelope.Type == "api.response.end" {
					break
				}
				if envelope.Type != "api.response.chunk" {
					t.Fatalf("WebSocket envelope type = %q, want chunk/end", envelope.Type)
				}
				chunk, err := base64.StdEncoding.DecodeString(envelope.DataBase64)
				if err != nil {
					t.Fatalf("decode WebSocket chunk: %v", err)
				}
				gotBody = append(gotBody, chunk...)
			}
			if string(gotBody) != body {
				t.Fatalf("WebSocket body = %q, want %q", gotBody, body)
			}
			if got := destinationHits.Load(); got != 0 {
				t.Fatalf("redirect destination hits = %d, want 0", got)
			}
		})
	}
}

func TestWebSocketProxyInvalidTargetFailsClosed(t *testing.T) {
	t.Parallel()

	var fallbackHits atomic.Int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		_, _ = w.Write([]byte("fallback"))
	}))
	t.Cleanup(fallback.Close)
	upstreamProxy, err := proxy.New(fallback.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	upstreamProxy.SetTargetResolver(func(*http.Request) (string, bool) {
		return "http://[::1", true
	})
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "request-1",
		"method": "POST",
		"path":   "/v1/chat/completions",
	})

	var start struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Status int    `json:"status"`
	}
	client.ReadJSON(t, &start)
	if start.Type != "api.response.start" || start.ID != "request-1" || start.Status != http.StatusBadGateway {
		t.Fatalf("start envelope = %#v, want 502 response start", start)
	}
	var chunk struct {
		Type       string `json:"type"`
		ID         string `json:"id"`
		DataBase64 string `json:"dataBase64"`
	}
	client.ReadJSON(t, &chunk)
	body, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
	if err != nil {
		t.Fatalf("decode chunk: %v", err)
	}
	if chunk.Type != "api.response.chunk" || string(body) != "invalid upstream target\n" {
		t.Fatalf("chunk = %#v body=%q, want invalid upstream target", chunk, body)
	}
	var end struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	client.ReadJSON(t, &end)
	if end.Type != "api.response.end" || end.ID != "request-1" {
		t.Fatalf("end envelope = %#v", end)
	}
	if fallbackHits.Load() != 0 {
		t.Fatalf("fallback hits = %d, want 0", fallbackHits.Load())
	}
}

func TestWebSocketAPIRequestPreservesProxyTargetPathPrefix(t *testing.T) {
	t.Parallel()

	var sawPath string
	var sawQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath = r.URL.Path
		sawQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL + "/base")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "request-1",
		"method": "GET",
		"path":   "/v1/models?limit=20",
	})

	response := readAPIResponse(t, client, "request-1")
	if response.status != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.status, http.StatusOK)
	}
	if sawPath != "/base/v1/models" {
		t.Fatalf("upstream path = %q, want /base/v1/models", sawPath)
	}
	if sawQuery != "limit=20" {
		t.Fatalf("upstream query = %q, want limit=20", sawQuery)
	}
}

func TestWebSocketAPIRequestOpenAIModelsLocalErrorsUseOpenAIEnvelope(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	cases := []struct {
		name    string
		handler http.Handler
		method  string
		status  int
		message string
		typ     string
		code    string
	}{
		{
			name:    "method not allowed",
			handler: New(Options{RunnerController: testRunnerController{supervisor: runtimeSupervisor}}).Handler(),
			method:  http.MethodPost,
			status:  http.StatusMethodNotAllowed,
			message: "method not allowed",
			typ:     "invalid_request_error",
			code:    ErrCodeUnsupported,
		},
		{
			name:    "local aggregation unavailable",
			handler: New(Options{}).Handler(),
			method:  http.MethodGet,
			status:  http.StatusBadGateway,
			message: "runner controller is not configured",
			typ:     "api_error",
			code:    ErrCodeInternal,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			httpServer := httptest.NewServer(tc.handler)
			t.Cleanup(httpServer.Close)
			client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
			defer client.Close()

			client.WriteJSON(t, map[string]any{
				"type":   "api.request",
				"id":     "request-1",
				"method": tc.method,
				"path":   "/v1/models",
			})

			response := readAPIResponse(t, client, "request-1")
			if response.status != tc.status {
				t.Fatalf("status = %d, want %d: %s", response.status, tc.status, string(response.body))
			}
			assertOpenAIErrorEnvelope(t, response.headers["content-type"], response.body, tc.message, tc.typ, tc.code)
		})
	}
}

func TestWebSocketAPIRequestLimitReturnsError(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/plain")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-release
		_, _ = io.WriteString(w, "done")
	}))
	t.Cleanup(func() {
		close(release)
		upstream.Close()
	})
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	for i := 0; i < maxConcurrentWebSocketAPIRequests; i++ {
		client.WriteJSON(t, map[string]any{
			"type":   "api.request",
			"id":     fmt.Sprintf("request-%d", i),
			"method": "GET",
			"path":   "/v1/chat/completions",
		})
	}
	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "overflow",
		"method": "GET",
		"path":   "/v1/chat/completions",
	})

	for {
		var envelope struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Message string `json:"message"`
		}
		client.ReadJSON(t, &envelope)
		if envelope.ID != "overflow" {
			continue
		}
		if envelope.Type != "api.error" || envelope.Message != "too many active api requests" {
			t.Fatalf("overflow envelope = %#v", envelope)
		}
		return
	}
}

func TestWebSocketAPIRequestObservesOpenAIProxyResponse(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, "data: ok\n\n")
	}))
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	bus := store.NewCommandBus(store.AppState{})
	transportUsed := make(chan struct{}, 1)
	upstreamProxy.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		select {
		case transportUsed <- struct{}{}:
		default:
		}
		return http.DefaultTransport.RoundTrip(r)
	}))
	handler := New(Options{Proxy: upstreamProxy, CommandBus: bus}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "request-1",
		"method":     "POST",
		"path":       "/v1/chat/completions",
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"stream":true}`)),
	})
	readWebSocketAPIResponse(t, client, "request-1")
	waitForActionType(t, bus, store.ActionTypeProxyResponseEnd, 3*time.Second)

	select {
	case <-transportUsed:
	default:
		t.Fatal("websocket proxy request did not use configured proxy transport")
	}

	want := []store.ActionType{
		store.ActionTypeProxyRequestStart,
		store.ActionTypeProxyResponseEnd,
	}
	for _, typ := range want {
		if !webSocketProxyLogHasType(bus, typ) {
			t.Fatalf("missing proxy action %q; log=%#v", typ, bus.Log())
		}
	}

	for _, entry := range bus.Log() {
		if entry.Action.Type == store.ActionTypeProxyResponseChunk {
			t.Fatalf("unexpected proxy response chunk action: %#v", entry.Action)
		}
		if entry.Action.Type != store.ActionTypeProxyRequestStart {
			continue
		}
		var payload store.ProxyRequestStartPayload
		if err := json.Unmarshal(entry.Action.Payload, &payload); err != nil {
			t.Fatalf("decode request-start payload: %v", err)
		}
		if payload.Path != "/v1/chat/completions" || payload.Role != "main" {
			t.Fatalf("request-start payload = %#v", payload)
		}
		return
	}
	t.Fatal("request-start action not found")
}

func TestWebSocketAPIRequestUsesProxyTargetResolver(t *testing.T) {
	t.Parallel()

	embedding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("upstream path = %q, want /v1/embeddings", r.URL.Path)
			http.Error(w, "bad path", http.StatusBadRequest)
			return
		}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"embedding":[0.1]}]}`)
	}))
	t.Cleanup(embedding.Close)

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "wrong upstream", http.StatusBadGateway)
	}))
	t.Cleanup(main.Close)

	upstreamProxy, err := proxy.New(main.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	upstreamProxy.SetTargetResolver(func(r *http.Request) (string, bool) {
		if r.URL.Path == "/v1/embeddings" {
			return embedding.URL, true
		}
		return "", false
	})
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "request-1",
		"method":     "POST",
		"path":       "/v1/embeddings",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"input":"hello"}`)),
	})

	var start struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Status int    `json:"status"`
	}
	client.ReadJSON(t, &start)
	if start.Type != "api.response.start" || start.ID != "request-1" {
		t.Fatalf("start envelope = %#v", start)
	}
	if start.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", start.Status)
	}
}

func TestWebSocketAPIRequestListsModelCatalog(t *testing.T) {
	t.Parallel()

	modelCatalog := catalog.NewDefault(t.TempDir())
	handler := New(Options{ModelCatalog: modelCatalog}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "request-1",
		"method": "GET",
		"path":   "/g0litellama/v1/models",
	})

	var start struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Status int    `json:"status"`
	}
	client.ReadJSON(t, &start)
	if start.Type != "api.response.start" || start.Status != http.StatusOK {
		t.Fatalf("start envelope = %#v", start)
	}
	var chunk struct {
		Type       string `json:"type"`
		ID         string `json:"id"`
		DataBase64 string `json:"dataBase64"`
	}
	client.ReadJSON(t, &chunk)
	body, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
	if err != nil {
		t.Fatalf("decode chunk: %v", err)
	}
	var response struct {
		Models []catalog.Entry `json:"models"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("decode models response: %v", err)
	}
	if len(response.Models) != 12 {
		t.Fatalf("models = %d, want 12", len(response.Models))
	}
	assertOptionalJuliaModel(t, response.Models)
}

type fakeRuntimeController struct {
	mu      sync.Mutex
	status  RuntimeStatus
	calls   []string
	configs []RuntimeControlConfig
	err     error
}

func (f *fakeRuntimeController) Start(ctx context.Context, mode RuntimeMode, config RuntimeControlConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, "start:"+string(mode))
	f.configs = append(f.configs, config)
	f.status.State = "running"
	f.status.Mode = string(mode)
	return f.err
}

func (f *fakeRuntimeController) Stop(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, "stop")
	f.status.State = "stopped"
	return f.err
}

func (f *fakeRuntimeController) Restart(ctx context.Context, mode RuntimeMode, config RuntimeControlConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, "restart:"+string(mode))
	f.configs = append(f.configs, config)
	f.status.State = "running"
	f.status.Mode = string(mode)
	return f.err
}

func (f *fakeRuntimeController) Status() RuntimeStatus {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.status
}

func (f *fakeRuntimeController) setStatus(status RuntimeStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.status = status
}

type panicRuntimeController struct{}

func (panicRuntimeController) Start(context.Context, RuntimeMode, RuntimeControlConfig) error {
	panic("runtime control panic")
}

func (panicRuntimeController) Stop(context.Context) error { panic("runtime control panic") }

func (panicRuntimeController) Restart(context.Context, RuntimeMode, RuntimeControlConfig) error {
	panic("runtime control panic")
}

func (panicRuntimeController) Status() RuntimeStatus { return RuntimeStatus{State: "unknown"} }

type panicStatusRuntimeController struct{}

func (panicStatusRuntimeController) Start(context.Context, RuntimeMode, RuntimeControlConfig) error {
	return nil
}

func (panicStatusRuntimeController) Stop(context.Context) error { return nil }

func (panicStatusRuntimeController) Restart(context.Context, RuntimeMode, RuntimeControlConfig) error {
	return nil
}

func (panicStatusRuntimeController) Status() RuntimeStatus { panic("status panic") }

type panicCreateRunnerController struct{}

func (panicCreateRunnerController) Snapshot() RunnerSnapshotResponse { return RunnerSnapshotResponse{} }

func (panicCreateRunnerController) CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error) {
	panic("api request panic")
}

func (panicCreateRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicCreateRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicCreateRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicCreateRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicCreateRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicCreateRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func waitForStatusSubscribers(t *testing.T, b *StatusBroadcaster, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		got := len(b.subscribers)
		b.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.mu.Lock()
	got := len(b.subscribers)
	b.mu.Unlock()
	t.Fatalf("status subscribers = %d, want %d", got, want)
}

func waitForLogSubscribers(t *testing.T, b *LogBroadcaster, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		got := len(b.subscribers)
		b.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.mu.Lock()
	got := len(b.subscribers)
	b.mu.Unlock()
	t.Fatalf("log subscribers = %d, want %d", got, want)
}

type panicWriteConn struct {
	net.Conn
}

func (panicWriteConn) Write([]byte) (int, error) {
	panic("write panic")
}

type blockingRuntimeController struct {
	status    RuntimeStatus
	startedCh chan struct{}
	cancelCh  chan struct{}
}

func newBlockingRuntimeController() *blockingRuntimeController {
	return &blockingRuntimeController{
		status:    RuntimeStatus{State: "stopped", Mode: "release"},
		startedCh: make(chan struct{}),
		cancelCh:  make(chan struct{}),
	}
}

func (c *blockingRuntimeController) Start(ctx context.Context, mode RuntimeMode, config RuntimeControlConfig) error {
	return c.block(ctx)
}

func (c *blockingRuntimeController) Stop(ctx context.Context) error {
	return nil
}

func (c *blockingRuntimeController) Restart(ctx context.Context, mode RuntimeMode, config RuntimeControlConfig) error {
	return c.block(ctx)
}

func (c *blockingRuntimeController) Status() RuntimeStatus {
	return c.status
}

func (c *blockingRuntimeController) block(ctx context.Context) error {
	close(c.startedCh)
	<-ctx.Done()
	close(c.cancelCh)
	return ctx.Err()
}

func (c *blockingRuntimeController) waitCancelled(t *testing.T) {
	t.Helper()
	select {
	case <-c.cancelCh:
	case <-time.After(2 * time.Second):
		t.Fatal("runtime control context was not cancelled")
	}
}

func TestWebSocketAPIRequestDropsSpoofedForwardingHeaders(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		userinfo      string
		authorization string
	}{
		{"headers", "", "Bearer stolen"},
		{"target-userinfo", "user:password@", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			seen := make(chan http.Header, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.Header.Clone()
				w.Header().Set("content-type", "application/json")
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			t.Cleanup(upstream.Close)
			upstreamProxy, err := proxy.New(strings.Replace(upstream.URL, "http://", "http://"+tc.userinfo, 1))
			if err != nil {
				t.Fatalf("new proxy: %v", err)
			}
			srv := New(Options{Proxy: upstreamProxy})
			t.Cleanup(srv.Close)
			httpServer := httptest.NewServer(srv.Handler())
			t.Cleanup(httpServer.Close)
			client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
			defer client.Close()

			client.WriteJSON(t, map[string]any{
				"type": "api.request", "id": "request-1", "method": "POST", "path": "/v1/chat/completions",
				"headers": map[string]string{
					"content-type":        "application/json",
					"x-forwarded-for":     "203.0.113.9",
					"x-real-ip":           "203.0.113.9",
					"forwarded":           "for=203.0.113.9",
					"cookie":              sessionCookieName + "=stolen",
					"authorization":       tc.authorization,
					"proxy-authorization": "Basic stolen",
				},
				"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"model":"m"}`)),
			})
			if response := readAPIResponse(t, client, "request-1"); response.status != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.status, http.StatusOK)
			}
			headers := <-seen
			for _, name := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "Cookie", "Authorization", "Proxy-Authorization"} {
				if got := headers.Get(name); got != "" {
					t.Fatalf("upstream saw spoofed %s = %q", name, got)
				}
			}
			if got := headers.Get("Content-Type"); got != "application/json" {
				t.Fatalf("upstream content-type = %q, want application/json", got)
			}
		})
	}
}

func TestWebSocketAPITunnelKeepsDesktopSessionAuthentication(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(New(Options{
		DesktopSession: session,
		AllowedOrigins: []string{"http://127.0.0.1:5173"},
	}).Handler())
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocketWithOriginAndCookie(
		t,
		httpServer.URL,
		"/g0litellama/v1/ws",
		"http://127.0.0.1:5173",
		sessionCookieName+"="+token,
	)
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "api.request", "id": "request-1", "method": "GET", "path": "/g0litellama/v1/status",
		"headers": map[string]string{"authorization": "Bearer " + token},
	})
	if response := readAPIResponse(t, client, "request-1"); response.status != http.StatusOK {
		t.Fatalf("authorized tunnel status = %d, want %d", response.status, http.StatusOK)
	}

	// The tunnel inherits the authenticated WebSocket context, so a request
	// without its own Authorization header stays authorized. Spoofed
	// forwarding headers are still dropped.
	client.WriteJSON(t, map[string]any{
		"type": "api.request", "id": "request-2", "method": "GET", "path": "/g0litellama/v1/status",
		"headers": map[string]string{"x-forwarded-for": "203.0.113.9"},
	})
	if response := readAPIResponse(t, client, "request-2"); response.status != http.StatusOK {
		t.Fatalf("session tunnel health = %d, want %d", response.status, http.StatusOK)
	}
}
