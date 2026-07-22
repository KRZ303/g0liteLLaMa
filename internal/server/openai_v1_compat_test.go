package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"g0litellama/internal/proxy"
	"g0litellama/internal/supervisor"
)

func TestOpenAIV1ModelsAggregationShape(t *testing.T) {
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	for _, spec := range []supervisor.RunnerSpec{
		{
			ID:       "main-runner",
			Runtime:  supervisor.RuntimeLlamaCPP,
			Role:     supervisor.RoleMain,
			Backend:  supervisor.BackendCPU,
			ModelID:  "main-model",
			Host:     "127.0.0.1",
			Port:     9491,
			Launch:   false,
			Upstream: "http://127.0.0.1:9491",
		},
		{
			ID:       "embedding-runner",
			Runtime:  supervisor.RuntimeLlamaCPP,
			Role:     supervisor.RoleEmbedding,
			Backend:  supervisor.BackendCPU,
			ModelID:  "embedding-model",
			Host:     "127.0.0.1",
			Port:     9492,
			Launch:   false,
			Upstream: "http://127.0.0.1:9492",
		},
		{
			ID:       "rerank-runner",
			Runtime:  supervisor.RuntimeLlamaCPP,
			Role:     supervisor.RoleReranking,
			Backend:  supervisor.BackendCPU,
			ModelID:  "rerank-model",
			Host:     "127.0.0.1",
			Port:     9493,
			Launch:   false,
			Upstream: "http://127.0.0.1:9493",
		},
	} {
		if _, err := runtimeSupervisor.CreateRunner(spec); err != nil {
			t.Fatalf("create %s runner: %v", spec.Role, err)
		}
	}

	handler := New(Options{RunnerController: testRunnerController{supervisor: runtimeSupervisor}}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content-type = %q, want application/json", got)
	}
	var body openAIModelsResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Object != "list" {
		t.Fatalf("object = %q, want list", body.Object)
	}
	gotIDs := make([]string, 0, len(body.Data))
	for _, model := range body.Data {
		if model.Object != "model" {
			t.Fatalf("model %q object = %q, want model", model.ID, model.Object)
		}
		if model.OwnedBy != "g0litellama" {
			t.Fatalf("model %q owned_by = %q, want g0litellama", model.ID, model.OwnedBy)
		}
		gotIDs = append(gotIDs, model.ID)
	}
	wantIDs := []string{"main-model", "embedding-model", "rerank-model"}
	if len(gotIDs) != len(wantIDs) {
		t.Fatalf("model ids = %#v, want %#v", gotIDs, wantIDs)
	}
	for i, want := range wantIDs {
		if gotIDs[i] != want {
			t.Fatalf("model ids = %#v, want %#v", gotIDs, wantIDs)
		}
	}
}

func TestOpenAIV1ModelsLocalErrorsUseOpenAIEnvelope(t *testing.T) {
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

			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, httptest.NewRequest(tc.method, "/v1/models", nil))

			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			assertOpenAIErrorEnvelope(t, rec.Header().Get("Content-Type"), rec.Body.Bytes(), tc.message, tc.typ, tc.code)
		})
	}
}

func TestOpenAIV1ModelsPreservesProxiedUpstreamError(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("upstream path = %q, want /v1/models", r.URL.Path)
		}
		w.Header().Set("content-type", "application/problem+json")
		w.Header().Set("x-upstream-error", "preserved")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"upstream":true}`)
	}))
	t.Cleanup(upstream.Close)

	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadGateway, rec.Body.String())
	}
	if got := rec.Header().Get("content-type"); got != "application/problem+json" {
		t.Fatalf("content-type = %q, want upstream type", got)
	}
	if got := rec.Header().Get("x-upstream-error"); got != "preserved" {
		t.Fatalf("x-upstream-error = %q, want preserved", got)
	}
	if rec.Body.String() != `{"upstream":true}` {
		t.Fatalf("body = %q, want upstream body", rec.Body.String())
	}
}

func assertOpenAIErrorEnvelope(t *testing.T, contentType string, body []byte, message, typ, code string) {
	t.Helper()

	if contentType != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json; body=%s", contentType, string(body))
	}
	var envelope struct {
		Error struct {
			Message string  `json:"message"`
			Type    string  `json:"type"`
			Param   *string `json:"param"`
			Code    string  `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode OpenAI error envelope: %v; body=%s", err, string(body))
	}
	if envelope.Error.Message != message || envelope.Error.Type != typ || envelope.Error.Code != code || envelope.Error.Param != nil {
		t.Fatalf("OpenAI error = %#v, want message=%q type=%q code=%q param=nil", envelope.Error, message, typ, code)
	}
}
