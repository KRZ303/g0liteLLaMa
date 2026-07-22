package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"g0litellama/internal/store"
)

func TestHealthEndpointIsCheapWithoutOptionalControllers(t *testing.T) {
	handler := New(Options{
		RuntimeReporter: func() RuntimeStatus {
			t.Fatal("health endpoint called runtime status reporter")
			return RuntimeStatus{}
		},
		BackendReporter: func(context.Context) ([]BackendStatus, error) {
			t.Fatal("health endpoint called backend reporter")
			return nil, nil
		},
	}).Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]bool
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode health body: %v", err)
	}
	if len(body) != 1 || !body["ok"] {
		t.Fatalf("health body = %#v, want {ok:true}", body)
	}
}

func TestHealthEndpointRejectsUnsupportedMethodsWithStructuredError(t *testing.T) {
	handler := New(Options{}).Handler()
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/health", nil))

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusMethodNotAllowed, rec.Body.String())
	}
	assertStructuredActionError(t, rec, "method not allowed", ErrCodeUnsupported)
}

func TestRegisterNativeRoutesDispatchesOwnHandlers(t *testing.T) {
	handler := New(Options{CommandBus: store.NewCommandBus(store.AppState{})}).Handler()

	statusRec := httptest.NewRecorder()
	handler.ServeHTTP(statusRec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))
	if statusRec.Code != http.StatusOK {
		t.Fatalf("status route status = %d, want %d: %s", statusRec.Code, http.StatusOK, statusRec.Body.String())
	}
	var statusBody map[string]any
	if err := json.NewDecoder(statusRec.Body).Decode(&statusBody); err != nil {
		t.Fatalf("decode status body: %v", err)
	}
	if _, ok := statusBody["state"]; !ok {
		t.Fatalf("status route body = %#v, want status handler output", statusBody)
	}

	settingsRec := httptest.NewRecorder()
	handler.ServeHTTP(settingsRec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/settings", nil))
	if settingsRec.Code != http.StatusOK {
		t.Fatalf("settings route status = %d, want %d: %s", settingsRec.Code, http.StatusOK, settingsRec.Body.String())
	}
	var settingsBody map[string]any
	if err := json.NewDecoder(settingsRec.Body).Decode(&settingsBody); err != nil {
		t.Fatalf("decode settings body: %v", err)
	}
	if _, ok := settingsBody["state"]; ok {
		t.Fatalf("settings route body = %#v, want settings handler output", settingsBody)
	}
}
