package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/store"
)

func TestNativeReadRoutesRejectUnsupportedMethodsWithStructuredErrors(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	tests := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/g0litellama/v1/health"},
		{http.MethodPost, "/g0litellama/v1/status"},
		{http.MethodPost, "/g0litellama/v1/hardware"},
		{http.MethodPost, "/g0litellama/v1/backend-readiness"},
		{http.MethodGet, "/g0litellama/v1/actions"},
		{http.MethodPost, "/g0litellama/v1/state"},
		{http.MethodPost, "/g0litellama/v1/state/runners"},
		{http.MethodPost, "/g0litellama/v1/state/models"},
		{http.MethodGet, "/g0litellama/v1/models/dismiss"},
		{http.MethodPost, "/g0litellama/v1/state/chat/sessions/missing"},
		{http.MethodPost, "/g0litellama/v1/events"},
		{http.MethodPost, "/g0litellama/v1/events/stream"},
		{http.MethodPost, "/g0litellama/v1/tasks/missing"},
		{http.MethodPost, "/g0litellama/v1/settings"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.path == "/g0litellama/v1/events/stream" {
				ctx, cancel := context.WithTimeout(req.Context(), 50*time.Millisecond)
				defer cancel()
				req = req.WithContext(ctx)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusMethodNotAllowed, rec.Body.String())
			}
			assertStructuredActionError(t, rec, "method not allowed", ErrCodeUnsupported)
		})
	}
}

func TestNativeCORSAllowsExpectedMethods(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)
	req := httptest.NewRequest(http.MethodOptions, "/g0litellama/v1/runners/LM-M-1", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	got := rec.Header().Get("Access-Control-Allow-Methods")
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodOptions, http.MethodDelete} {
		if !strings.Contains(got, method) {
			t.Fatalf("allow methods = %q, want %s", got, method)
		}
	}
}

func TestNativeRouteSpecsExposeCapabilityContractRoutes(t *testing.T) {
	t.Parallel()
	routes := map[string]bool{}
	for _, route := range nativeRouteSpecs() {
		routes[route.path] = true
	}

	for _, path := range []string{
		"/g0litellama/v1/health",
		"/g0litellama/v1/status",
		"/g0litellama/v1/hardware",
		"/g0litellama/v1/backend-readiness",
		"/g0litellama/v1/benchmarks",
		"/g0litellama/v1/benchmarks/{id}",
		"/g0litellama/v1/ws",
		"/g0litellama/v1/multimodal",
		"/g0litellama/v1/models/download",
		"/g0litellama/v1/models/delete",
		"/g0litellama/v1/models/dismiss",
		"/g0litellama/v1/models",
		"/g0litellama/v1/maintenance/reset",
		"/g0litellama/v1/runners",
		"/g0litellama/v1/actions",
		"/g0litellama/v1/state",
		"/g0litellama/v1/settings",
	} {
		if !routes[path] {
			t.Fatalf("native route %q missing from route specs", path)
		}
	}
}

func TestTaskEventResponsesUseLowerCamelJSON(t *testing.T) {
	t.Parallel()
	events := &testEventLog{}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(events))
	handler := New(Options{CommandBus: bus}).Handler()
	body := actionBody(t, store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	})
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dispatch status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("events status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	raw := rec.Body.String()
	for _, bad := range []string{"ActionID", "CreatedAt", "CorrelationID"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("events JSON contains exported key %q: %s", bad, raw)
		}
	}
	if !strings.Contains(raw, `"actionId"`) || !strings.Contains(raw, `"createdAt"`) {
		t.Fatalf("events JSON missing lower-camel keys: %s", raw)
	}
}

func TestEventStreamEnvelopeUsesLowerCamelJSON(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(store.StoredAction{
		Action:   store.ActionEnvelope{Type: store.ActionTypeSelectTab},
		Revision: 1,
	})
	if err != nil {
		t.Fatalf("marshal stored action: %v", err)
	}
	for _, bad := range []string{"Action", "Revision"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("stored action JSON contains exported key %q: %s", bad, string(raw))
		}
	}
	if !strings.Contains(string(raw), `"action"`) || !strings.Contains(string(raw), `"revision"`) {
		t.Fatalf("stored action JSON missing lower-camel keys: %s", string(raw))
	}
}

func TestWebSocketAPIRequestSupportsNativeActionRoutes(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	for _, tc := range []struct {
		name              string
		method            string
		path              string
		directHTTP        bool
		webSocketAPI      bool
		streaming         bool
		bodyCapClass      string
		errorShape        string
		body              []byte
		contentType       string
		wantDirectStatus  int
		wantWSStatus      int
		wantWSBodySnippet string
	}{
		{
			name:              "state",
			method:            http.MethodGet,
			path:              "/g0litellama/v1/state",
			directHTTP:        true,
			webSocketAPI:      true,
			bodyCapClass:      "none",
			errorShape:        "structured-json",
			wantDirectStatus:  http.StatusOK,
			wantWSStatus:      http.StatusOK,
			wantWSBodySnippet: `"revision"`,
		},
		{
			name:              "settings",
			method:            http.MethodGet,
			path:              "/g0litellama/v1/settings",
			directHTTP:        true,
			webSocketAPI:      true,
			bodyCapClass:      "none",
			errorShape:        "structured-json",
			wantDirectStatus:  http.StatusOK,
			wantWSStatus:      http.StatusOK,
			wantWSBodySnippet: `"version"`,
		},
		{
			name:              "events",
			method:            http.MethodGet,
			path:              "/g0litellama/v1/events",
			directHTTP:        true,
			webSocketAPI:      true,
			bodyCapClass:      "none",
			errorShape:        "structured-json",
			wantDirectStatus:  http.StatusOK,
			wantWSStatus:      http.StatusOK,
			wantWSBodySnippet: `[`,
		},
		{
			name:              "action-dispatch",
			method:            http.MethodPost,
			path:              "/g0litellama/v1/actions",
			directHTTP:        true,
			webSocketAPI:      true,
			bodyCapClass:      "native-1MiB",
			errorShape:        "structured-json",
			body:              actionBody(t, store.ActionEnvelope{Type: store.ActionTypeSelectTab, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}),
			contentType:       "application/json",
			wantDirectStatus:  http.StatusOK,
			wantWSStatus:      http.StatusOK,
			wantWSBodySnippet: `"revision"`,
		},
		{
			name:              "events-stream",
			method:            http.MethodGet,
			path:              "/g0litellama/v1/events/stream",
			directHTTP:        true,
			streaming:         true,
			bodyCapClass:      "none",
			errorShape:        "structured-json",
			wantDirectStatus:  http.StatusOK,
			wantWSStatus:      http.StatusNotImplemented,
			wantWSBodySnippet: `"error":"streaming native route not supported through api.request"`,
		},
		{
			name:              "websocket-upgrade",
			method:            http.MethodGet,
			path:              "/g0litellama/v1/ws",
			directHTTP:        true,
			bodyCapClass:      "none",
			errorShape:        "legacy-text",
			wantDirectStatus:  http.StatusBadRequest,
			wantWSStatus:      http.StatusBadRequest,
			wantWSBodySnippet: "websocket",
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if !tc.directHTTP {
				t.Fatalf("%s: direct HTTP must be declared", tc.name)
			}
			if tc.bodyCapClass == "" || tc.errorShape == "" {
				t.Fatalf("%s: capability metadata missing", tc.name)
			}
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(tc.body))
			if tc.streaming {
				ctx, cancel := context.WithTimeout(req.Context(), 50*time.Millisecond)
				defer cancel()
				req = req.WithContext(ctx)
			}
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantDirectStatus {
				t.Fatalf("%s direct status = %d, want %d: %s", tc.path, rec.Code, tc.wantDirectStatus, rec.Body.String())
			}

			request := map[string]any{
				"type":   "api.request",
				"id":     tc.name,
				"method": tc.method,
				"path":   tc.path,
			}
			if len(tc.body) > 0 {
				request["bodyBase64"] = base64.StdEncoding.EncodeToString(tc.body)
			}
			if tc.contentType != "" {
				request["headers"] = map[string]string{"content-type": tc.contentType}
			}
			client.WriteJSON(t, request)
			response := readAPIResponse(t, client, tc.name)
			if response.status != tc.wantWSStatus {
				t.Fatalf("%s status = %d, want %d: %s", tc.path, response.status, tc.wantWSStatus, string(response.body))
			}
			if tc.webSocketAPI != (response.status < http.StatusBadRequest) {
				t.Fatalf("%s websocket support = %v, want %v", tc.path, response.status < http.StatusBadRequest, tc.webSocketAPI)
			}
			if !strings.Contains(string(response.body), tc.wantWSBodySnippet) {
				t.Fatalf("%s body = %s, want %q", tc.path, string(response.body), tc.wantWSBodySnippet)
			}
		})
	}
}

func TestWebSocketAPIRequestForNativeActionRoutesKeepsStructuredErrors(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type": "api.request",
		"id":   "bad-state-method",
		"path": "/g0litellama/v1/state",
		// Default method is GET, so make the unsupported method explicit.
		"method": http.MethodPost,
	})
	response := readAPIResponse(t, client, "bad-state-method")
	if response.status != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d: %s", response.status, http.StatusMethodNotAllowed, string(response.body))
	}
	var apiErr ActionAPIError
	if err := json.Unmarshal(response.body, &apiErr); err != nil {
		t.Fatalf("decode action api error: %v; body=%s", err, string(response.body))
	}
	if apiErr.Message != "method not allowed" || apiErr.Code != ErrCodeUnsupported {
		t.Fatalf("api error = %#v, want method not allowed/%s", apiErr, ErrCodeUnsupported)
	}
}

func TestWebSocketAPIRequestDocumentsUnsupportedWebSocketRoute(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "ws-route",
		"method": http.MethodGet,
		"path":   "/g0litellama/v1/ws",
	})
	response := readAPIResponse(t, client, "ws-route")
	if response.status < http.StatusBadRequest {
		t.Fatalf("/ws api.request status = %d, want unsupported error", response.status)
	}
	if !strings.Contains(string(response.body), "websocket") {
		t.Fatalf("/ws api.request body = %q, want websocket unsupported text", response.body)
	}
}

func TestDirectNativeControlErrorsAreStructured(t *testing.T) {
	t.Parallel()
	handler := New(Options{}).Handler()

	for _, tc := range []struct {
		method  string
		path    string
		status  int
		message string
		code    string
	}{
		{http.MethodPost, "/g0litellama/v1/models", http.StatusMethodNotAllowed, "method not allowed", ErrCodeUnsupported},
		{http.MethodGet, "/g0litellama/v1/models", http.StatusServiceUnavailable, "model catalog is not configured", ErrCodeInternal},
		{http.MethodGet, "/g0litellama/v1/models/download", http.StatusMethodNotAllowed, "method not allowed", ErrCodeUnsupported},
		{http.MethodPost, "/g0litellama/v1/models/download", http.StatusServiceUnavailable, "model catalog is not configured", ErrCodeInternal},
		{http.MethodGet, "/g0litellama/v1/runners", http.StatusServiceUnavailable, "runner controller is not configured", ErrCodeInternal},
		{http.MethodGet, "/g0litellama/v1/multimodal", http.StatusMethodNotAllowed, "method not allowed", ErrCodeUnsupported},
		{http.MethodPost, "/g0litellama/v1/multimodal", http.StatusBadRequest, "decode multimodal request", ErrCodeBadRequest},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s %s status = %d, want %d: %s", tc.method, tc.path, rec.Code, tc.status, rec.Body.String())
		}
		assertStructuredActionError(t, rec, tc.message, tc.code)
	}
}

func assertStructuredActionError(t *testing.T, rec *httptest.ResponseRecorder, message, code string) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json; body=%s", got, rec.Body.String())
	}
	var apiErr ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&apiErr); err != nil {
		t.Fatalf("decode action api error: %v", err)
	}
	if apiErr.Message != message || apiErr.Code != code {
		t.Fatalf("api error = %#v, want %q/%q", apiErr, message, code)
	}
}

type testEventLog struct {
	events []store.StoredEvent
}

func (l *testEventLog) AppendAction(store.ActionEnvelope) error {
	return nil
}

func (l *testEventLog) AppendEvents(events []store.StoredEvent) error {
	l.events = append(l.events, events...)
	return nil
}

func (l *testEventLog) Since(after store.StateRevision) ([]store.StoredEvent, error) {
	out := make([]store.StoredEvent, 0, len(l.events))
	for _, event := range l.events {
		if event.Revision > after {
			out = append(out, event)
		}
	}
	return out, nil
}
