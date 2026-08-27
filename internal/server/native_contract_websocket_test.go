package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
)

func TestWebSocketNativeAPIRequestDoesNotEmitProxyObservation(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{CommandBus: bus}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "request-1",
		"method": "GET",
		"path":   "/g0litellama/v1/status",
	})
	readWebSocketAPIResponse(t, client, "request-1")

	for _, entry := range bus.Log() {
		if strings.HasPrefix(string(entry.Action.Type), "proxy:") {
			t.Fatalf("native websocket request emitted proxy action %q", entry.Action.Type)
		}
	}
}

func TestWebSocketNativeAPIRequestUsesHTTPRouteMap(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{})
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	if _, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:       "route-map-runner",
		Runtime:  supervisor.RuntimeLlamaCPP,
		Role:     supervisor.RoleMain,
		Backend:  supervisor.BackendCPU,
		ModelID:  "route-map-model",
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
	}); err != nil {
		t.Fatalf("create route-map runner: %v", err)
	}
	handler := New(Options{
		CommandBus:       bus,
		ModelCatalog:     catalog.NewDefault(t.TempDir()),
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
		MultimodalRunner: func(
			_ context.Context,
			_ MultimodalRunRequest,
		) (MultimodalRunResponse, error) {
			return MultimodalRunResponse{Text: "image summary"}, nil
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{
			name:       "status",
			method:     http.MethodGet,
			path:       "/g0litellama/v1/status",
			wantStatus: http.StatusOK,
			wantBody:   `"state"`,
		},
		{
			name:       "models",
			method:     http.MethodGet,
			path:       "/g0litellama/v1/models",
			wantStatus: http.StatusOK,
			wantBody:   `"models"`,
		},
		{
			name:       "model download",
			method:     http.MethodPost,
			path:       "/g0litellama/v1/models/download",
			body:       `{invalid`,
			wantStatus: http.StatusBadRequest,
			wantBody:   "decode model download request",
		},
		{
			name:       "runners",
			method:     http.MethodGet,
			path:       "/g0litellama/v1/runners",
			wantStatus: http.StatusOK,
			wantBody:   `"runners"`,
		},
		{
			name:       "actions",
			method:     http.MethodPost,
			path:       "/g0litellama/v1/actions",
			body:       `{"type":"ui:select-tab","payload":{"tab_id":"models"}}`,
			wantStatus: http.StatusOK,
			wantBody:   `"revision"`,
		},
		{
			name:       "multimodal",
			method:     http.MethodPost,
			path:       "/g0litellama/v1/multimodal",
			body:       `{"runnerId":"selected","prompt":"Describe","modelId":"gemma4-e2b"}`,
			wantStatus: http.StatusOK,
			wantBody:   "image summary",
		},
	}

	for _, tc := range tests {
		client.WriteJSON(t, map[string]any{
			"type":       "api.request",
			"id":         tc.name,
			"method":     tc.method,
			"path":       tc.path,
			"headers":    map[string]string{"content-type": "application/json"},
			"bodyBase64": base64.StdEncoding.EncodeToString([]byte(tc.body)),
		})
		response := readAPIResponse(t, client, tc.name)
		if response.status != tc.wantStatus {
			t.Fatalf("%s status = %d, want %d: %s", tc.path, response.status, tc.wantStatus, string(response.body))
		}
		if !strings.Contains(string(response.body), tc.wantBody) {
			t.Fatalf("%s body = %s, want %q", tc.path, string(response.body), tc.wantBody)
		}
	}
}

func TestWebSocketNativeAPIRequestMatchesStructuredHTTPError(t *testing.T) {
	t.Parallel()

	handler := New(Options{}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	directReq := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/runners", nil)
	directRec := httptest.NewRecorder()
	handler.ServeHTTP(directRec, directReq)

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "runners-error",
		"method": http.MethodGet,
		"path":   "/g0litellama/v1/runners",
	})
	response := readAPIResponse(t, client, "runners-error")
	if response.status != directRec.Code {
		t.Fatalf("status = %d, want direct %d: %s", response.status, directRec.Code, string(response.body))
	}
	if string(response.body) != directRec.Body.String() {
		t.Fatalf("body = %s, want direct %s", string(response.body), directRec.Body.String())
	}
	var apiErr ActionAPIError
	if err := json.Unmarshal(response.body, &apiErr); err != nil {
		t.Fatalf("decode api error: %v; body=%s", err, string(response.body))
	}
	if apiErr.Message != "runner controller is not configured" || apiErr.Code != ErrCodeInternal {
		t.Fatalf("api error = %#v, want runner controller/internal_error", apiErr)
	}
}

func TestWebSocketNativeAPIRequestUsesDefaultHTTPBodyCap(t *testing.T) {
	t.Parallel()

	handler := newActionTestServer(t)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	body := `{"type":"ui:select-tab","payload":{"tab_id":"` + strings.Repeat("x", maxNativeRequestBytes) + `"}}`
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "oversized-native-action",
		"method":     http.MethodPost,
		"path":       "/g0litellama/v1/actions",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(body)),
	})

	response := readAPIResponse(t, client, "oversized-native-action")
	if response.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d: %s", response.status, http.StatusRequestEntityTooLarge, string(response.body))
	}
	if !strings.Contains(string(response.body), "request body too large") {
		t.Fatalf("body = %q, want request body too large", response.body)
	}
}
