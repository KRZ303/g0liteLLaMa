package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRunnerHTTPMethodsReturnStructuredOperationPanic(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"create", http.MethodPost, "/g0litellama/v1/runners", `{"id":"runner"}`},
		{"update", http.MethodPatch, "/g0litellama/v1/runners/runner", `{}`},
		{"route", http.MethodPost, "/g0litellama/v1/runners/runner/route", `{"role":"main"}`},
		{"start", http.MethodPost, "/g0litellama/v1/runners/runner/start", ""},
		{"stop", http.MethodPost, "/g0litellama/v1/runners/runner/stop", ""},
		{"restart", http.MethodPost, "/g0litellama/v1/runners/runner/restart", ""},
		{"close", http.MethodPost, "/g0litellama/v1/runners/runner/close", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := New(Options{RunnerController: panicOperationRunnerController{}})
			t.Cleanup(srv.Close)
			httpServer := httptest.NewServer(srv.Handler())
			t.Cleanup(httpServer.Close)
			client := httpServer.Client()
			client.Timeout = 2 * time.Second
			req, err := http.NewRequest(tc.method, httpServer.URL+tc.path, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			response, err := client.Do(req)
			if err != nil {
				t.Fatalf("operation panic dropped HTTP response: %v", err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", response.StatusCode)
			}
			if got := response.Header.Get("Content-Type"); got != "application/json" {
				t.Fatalf("content-type = %q, want application/json", got)
			}
			var body ActionAPIError
			if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
				t.Fatalf("decode structured panic response: %v", err)
			}
			if body.Code != ErrCodeInternal || body.Message != "runner operation panicked" {
				t.Fatalf("body = %#v, want sanitized internal_error", body)
			}
			health, err := client.Get(httpServer.URL + "/g0litellama/v1/health")
			if err != nil {
				t.Fatalf("server unusable after operation panic: %v", err)
			}
			defer health.Body.Close()
			if health.StatusCode != http.StatusOK {
				t.Fatalf("health status = %d, want 200", health.StatusCode)
			}
		})
	}
}

type panicOperationRunnerController struct{ panicCreateRunnerController }

func (panicOperationRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	panic("private operation details")
}

func (panicOperationRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	panic("private operation details")
}

func (panicOperationRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	panic("private operation details")
}

func (panicOperationRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	panic("private operation details")
}

func (panicOperationRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	panic("private operation details")
}

func (panicOperationRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	panic("private operation details")
}
