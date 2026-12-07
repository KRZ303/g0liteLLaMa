package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
)

func TestStatusReturnsBackendEvidence(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t, "http://127.0.0.1:9381")
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}

	if body.State != "available" {
		t.Fatalf("body.state = %q", body.State)
	}
	if body.Persistence != "memory" {
		t.Fatalf("body.persistence = %q, want memory", body.Persistence)
	}
	assertBackendState(t, body.Backends, "cpu", "unknown")
	assertBackendState(t, body.Backends, "gpu", "unknown")
	assertBackendState(t, body.Backends, "npu", "unknown")
	assertBackendState(t, body.Backends, "cuda", "not-a-litert-backend")
}

func TestOpenAIProxyRejectsConfiguredListenerSelfRouteBeforeDial(t *testing.T) {
	upstreamProxy, err := proxy.New("http://127.0.0.1:9379")
	if err != nil {
		t.Fatal(err)
	}
	transport := &sentinelRoundTripper{}
	upstreamProxy.SetTransport(transport)
	handler := New(Options{Proxy: upstreamProxy, ListenerAddr: "127.0.0.1:9379"}).Handler()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	request.Host = "attacker.invalid"
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusLoopDetected || transport.calls != 0 {
		t.Fatalf("self-route response = %d, transport calls = %d", recorder.Code, transport.calls)
	}
}

func TestStatusReportsSQLitePersistence(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&testEventLog{}))
	srv := New(Options{CommandBus: bus})
	response := srv.statusResponse(context.Background())
	if response.Persistence != "sqlite" {
		t.Fatalf("persistence = %q, want sqlite", response.Persistence)
	}
}

func TestStatusReportsSQLitePersistenceError(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&statusErrorEventLog{}))
	srv := New(Options{CommandBus: bus})
	response := srv.statusResponse(context.Background())
	if response.Persistence != "sqlite" {
		t.Fatalf("persistence = %q, want sqlite", response.Persistence)
	}
	if !strings.Contains(response.PersistenceError, "disk unavailable") {
		t.Fatalf("persistence error = %q, want sticky backend error", response.PersistenceError)
	}
}

type statusErrorEventLog struct{ testEventLog }

func (*statusErrorEventLog) Err() error { return errors.New("disk unavailable") }

func TestStatusReportsUnavailableRuntime(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{
				State:  "unavailable",
				Detail: "litert-lm executable was not found",
			}
		},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if body.State != "unavailable" {
		t.Fatalf("body.state = %q, want unavailable", body.State)
	}
	if body.Runtime == nil || body.Runtime.State != "unavailable" {
		t.Fatalf("runtime = %#v", body.Runtime)
	}
}

func TestStatusReportsExternalRuntimeAsAvailable(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{
				State:  "external",
				Detail: "external runtime",
			}
		},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if body.State != "available" {
		t.Fatalf("body.state = %q, want available", body.State)
	}
	if body.Runtime == nil || body.Runtime.State != "external" {
		t.Fatalf("runtime = %#v", body.Runtime)
	}
	assertBackendState(t, body.Backends, "cpu", "unknown")
	assertBackendState(t, body.Backends, "gpu", "unknown")
	assertBackendState(t, body.Backends, "npu", "unknown")
}

func TestStatusRedactsRuntimeAndBackendDiagnostics(t *testing.T) {
	t.Parallel()
	runtimeDiagnostic := "runtime failed at https://runtime-user:runtime-diagnostic-secret@runtime.invalid/start?token=runtime-query-secret"
	backendDiagnostic := "probe failed: GET https://probe-user:probe-diagnostic-secret@runner.invalid/v1/models?token=probe-query-secret"
	runtimeStatus := RuntimeStatus{State: "running", Detail: runtimeDiagnostic}
	backendStatus := BackendStatus{Backend: "cpu", State: "unavailable", Detail: backendDiagnostic}
	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Options{
		Proxy:           upstreamProxy,
		RuntimeReporter: func() RuntimeStatus { return runtimeStatus },
		BackendReporter: func(context.Context) ([]BackendStatus, error) { return []BackendStatus{backendStatus}, nil },
	}).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	for _, leaked := range []string{"http://", "https://", "runtime-user", "runtime-diagnostic-secret", "runtime-query-secret", "probe-user", "probe-diagnostic-secret", "probe-query-secret"} {
		if strings.Contains(recorder.Body.String(), leaked) {
			t.Fatalf("status leaked %q: %s", leaked, recorder.Body.String())
		}
	}
	var response StatusResponse
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Detail != redactedCommandValue || response.Runtime == nil || response.Runtime.Detail != redactedCommandValue || len(response.Backends) != 1 || response.Backends[0].Detail != redactedCommandValue {
		t.Fatalf("redacted status = %#v", response)
	}
	if runtimeStatus.Detail != runtimeDiagnostic || backendStatus.Detail != backendDiagnostic {
		t.Fatalf("public status mapping mutated internal diagnostics: runtime=%#v backend=%#v", runtimeStatus, backendStatus)
	}
}

func TestStatusUsesBackendReporterWhenAvailable(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: "running"}
		},
		BackendReporter: func(context.Context) ([]BackendStatus, error) {
			return []BackendStatus{
				{Backend: "cpu", State: "available"},
				{Backend: "gpu", State: "available"},
				{Backend: "npu", State: "unavailable"},
				{Backend: "cuda", State: "not-a-litert-backend"},
			}, nil
		},
	}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	assertBackendState(t, body.Backends, "cpu", "available")
	assertBackendState(t, body.Backends, "gpu", "available")
	assertBackendState(t, body.Backends, "npu", "unavailable")
	assertBackendState(t, body.Backends, "cuda", "not-a-litert-backend")
}

func TestStatusCachesBackendReporterEvidence(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	calls := 0
	handler := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: "running"}
		},
		BackendReporter: func(context.Context) ([]BackendStatus, error) {
			calls++
			return []BackendStatus{
				{Backend: "cpu", State: "available"},
			}, nil
		},
	}).Handler()

	for range 2 {
		req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		var body StatusResponse
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		assertBackendState(t, body.Backends, "cpu", "available")
	}
	if calls != 1 {
		t.Fatalf("backend reporter calls = %d, want 1", calls)
	}
}

func TestStatusKeepsCachedBackendEvidenceWhenRefreshFails(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	var calls atomic.Int32
	refreshCalled := make(chan struct{}, 1)
	srv := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: "running"}
		},
		BackendReporter: func(context.Context) ([]BackendStatus, error) {
			if calls.Add(1) == 1 {
				return []BackendStatus{
					{Backend: "cpu", State: "available"},
				}, nil
			}
			refreshCalled <- struct{}{}
			return nil, errors.New("models endpoint unavailable")
		},
	})
	handler := srv.Handler()
	status := func() StatusResponse {
		req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		var body StatusResponse
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		return body
	}

	assertBackendState(t, status().Backends, "cpu", "available")

	srv.backendStatusMu.Lock()
	srv.backendStatusAt = time.Now().Add(-backendStatusCacheTTL - time.Second)
	srv.backendStatusMu.Unlock()

	assertBackendState(t, status().Backends, "cpu", "available")

	select {
	case <-refreshCalled:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for stale backend refresh")
	}
}

func TestStatusStaleBackendRefreshStopsOnServerClose(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	var calls atomic.Int32
	refreshStarted := make(chan struct{})
	refreshCancelled := make(chan struct{})
	srv := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: "running"}
		},
		BackendReporter: func(ctx context.Context) ([]BackendStatus, error) {
			if calls.Add(1) == 1 {
				return []BackendStatus{{Backend: "cpu", State: "available"}}, nil
			}
			close(refreshStarted)
			<-ctx.Done()
			close(refreshCancelled)
			return nil, ctx.Err()
		},
	})
	handler := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	srv.backendStatusMu.Lock()
	srv.backendStatusAt = time.Now().Add(-backendStatusCacheTTL - time.Second)
	srv.backendStatusMu.Unlock()

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cached status = %d, want %d", rec.Code, http.StatusOK)
	}
	select {
	case <-refreshStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for stale backend refresh")
	}
	srv.Close()
	select {
	case <-refreshCancelled:
	case <-time.After(time.Second):
		t.Fatal("stale backend refresh was not cancelled by server close")
	}
}

func TestStatusFallsBackWhenBackendReporterFails(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: "running"}
		},
		BackendReporter: func(context.Context) ([]BackendStatus, error) {
			return nil, errors.New("models endpoint unavailable")
		},
	}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	assertBackendState(t, body.Backends, "cpu", "unknown")
	assertBackendState(t, body.Backends, "gpu", "unknown")
	assertBackendState(t, body.Backends, "npu", "unknown")
	assertBackendState(t, body.Backends, "cuda", "not-a-litert-backend")
}

func TestStatusDoesNotTreatLegacyCallbackAsMultimodalAvailabilityProof(t *testing.T) {
	t.Parallel()

	handler := newMultimodalTestHandler(t, func(
		context.Context,
		MultimodalRunRequest,
	) (MultimodalRunResponse, error) {
		return MultimodalRunResponse{}, nil
	})
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if body.Capabilities.Multimodal.State != "unavailable" {
		t.Fatalf(
			"multimodal state = %q, want unavailable",
			body.Capabilities.Multimodal.State,
		)
	}
	if body.Capabilities.Multimodal.Endpoint != "/g0litellama/v1/multimodal" {
		t.Fatalf("multimodal endpoint = %q", body.Capabilities.Multimodal.Endpoint)
	}
}

func TestStatusReportsMultimodalUnavailableWhenRuntimeUnavailable(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://127.0.0.1:9381")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{
		Proxy: upstreamProxy,
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: "unavailable"}
		},
		MultimodalRunner: func(
			context.Context,
			MultimodalRunRequest,
		) (MultimodalRunResponse, error) {
			return MultimodalRunResponse{}, nil
		},
	}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	var body StatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if body.Capabilities.Multimodal.State != "unavailable" {
		t.Fatalf(
			"multimodal state = %q, want unavailable",
			body.Capabilities.Multimodal.State,
		)
	}
}

func TestStatusMultimodalCapabilityRequiresEligibleRunnerAndLiveBackend(t *testing.T) {
	root := t.TempDir()
	candidate := "litert-test"
	generation := filepath.ToSlash(filepath.Join(".generations", candidate, "generation-test"))
	target := filepath.Join(root, "litert-runtimes", filepath.FromSlash(generation))
	runtimePath := filepath.Join(target, "bin", "litert-lm")
	modelPath := filepath.Join(root, "gemma.litertlm")
	receiptPath := filepath.Join(target, ".complete.json")
	enginePath := filepath.Join(target, "tool", "litert-lm", "lib", "python3.13", "site-packages", "litert_lm", "engine.py")
	compatibilityPath := filepath.Join(target, ".g0litellama-litert-compat.json")
	runtimeBytes, modelBytes := []byte("runtime"), []byte("model")
	for path, contents := range map[string][]byte{
		runtimePath: runtimeBytes, modelPath: modelBytes, receiptPath: []byte("receipt"),
		enginePath: []byte("patched engine"), compatibilityPath: []byte("compatibility"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, contents, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	selection := `{"schemaVersion":1,"candidate":"` + candidate + `","generation":"` + generation + `"}`
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte(selection), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeSum, modelSum := sha256.Sum256(runtimeBytes), sha256.Sum256(modelBytes)
	fileIdentity := func(path string) runtimeconfig.FileIdentity {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return runtimeconfig.FileIdentity{Path: path, SHA256: fmt.Sprintf("%x", sha256.Sum256(contents))}
	}
	proof := runtimeconfig.BackendResult{
		Working:           true,
		Model:             modelPath,
		ModelID:           "gemma",
		ModelSHA256:       fmt.Sprintf("%x", modelSum),
		RuntimeExecutable: runtimePath,
		RuntimeSHA256:     fmt.Sprintf("%x", runtimeSum),
		Protocol:          "litert-run-v1",
		Tested:            time.Now().UTC().Format(time.RFC3339),
		Output:            "ok",
		Modalities:        []string{"text", "image", "audio"},
		ManagedRuntime: &runtimeconfig.ManagedRuntimeIdentity{
			Candidate: candidate, Generation: generation,
			GenerationReceipt: fileIdentity(receiptPath), PatchedEngine: fileIdentity(enginePath), CompatibilityReceipt: fileIdentity(compatibilityPath),
			RuntimeVersion: "0.20.0", APIVersion: "0.20.0", BuilderVersion: "0.20.0",
		},
	}
	textOnlyProof := proof
	textOnlyProof.Modalities = []string{"text"}
	ready := control.RunnerSnapshot{
		ID:         "named-litert",
		Runtime:    "litert",
		Role:       "main",
		Backend:    "gpu",
		Executable: proof.RuntimeExecutable,
		ModelPath:  proof.Model,
		ModelID:    proof.ModelID,
		Launch:     true,
		State:      "running",
		Health:     "healthy",
		Host:       "127.0.0.1",
		Port:       9000,
		Upstream:   "http://127.0.0.1:9000",
		LiteRT:     &control.LiteRTSettings{Backend: "gpu", VisionBackend: "gpu", AudioBackend: "gpu"},
	}
	tests := []struct {
		name         string
		runner       *control.RunnerSnapshot
		backend      string
		proof        *runtimeconfig.BackendResult
		diagnostic   bool
		forgedStatus bool
		runtimeState string
		wantState    string
		wantBackends []string
	}{
		{name: "non-default exact managed evidence", runner: &ready, backend: "gpu", proof: &proof, runtimeState: "unavailable", wantState: "available", wantBackends: []string{"gpu"}},
		{name: "text-only exact evidence", runner: &ready, backend: "gpu", proof: &textOnlyProof, wantState: "unknown"},
		{name: "model mismatch", runner: func() *control.RunnerSnapshot {
			runner := ready
			runner.ModelPath = "/models/other.litertlm"
			return &runner
		}(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "model ID mismatch", runner: func() *control.RunnerSnapshot { runner := ready; runner.ModelID = "other"; return &runner }(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "executable mismatch", runner: func() *control.RunnerSnapshot {
			runner := ready
			runner.Executable = "/opt/other-litert-lm"
			return &runner
		}(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "diagnostic-only forged status", runner: &ready, backend: "gpu", proof: &proof, diagnostic: true, forgedStatus: true, wantState: "unavailable"},
		{name: "stopped runner", runner: func() *control.RunnerSnapshot { runner := ready; runner.State = "stopped"; return &runner }(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "failed runner", runner: func() *control.RunnerSnapshot { runner := ready; runner.Health = "failed"; return &runner }(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "external runner", runner: func() *control.RunnerSnapshot { runner := ready; runner.Launch = false; return &runner }(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "incompatible runner", runner: func() *control.RunnerSnapshot { runner := ready; runner.Role = "embedding"; return &runner }(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "malformed recursive target", runner: func() *control.RunnerSnapshot { runner := ready; runner.Upstream = "://invalid"; return &runner }(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "forged recursive target", runner: func() *control.RunnerSnapshot {
			runner := ready
			runner.Upstream = "http://127.0.0.1:9379"
			return &runner
		}(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "legacy ID exact evidence", runner: func() *control.RunnerSnapshot { runner := ready; runner.ID = "litert-main"; return &runner }(), backend: "gpu", proof: &proof, wantState: "available", wantBackends: []string{"gpu"}},
		{name: "NPU without exact evidence", runner: func() *control.RunnerSnapshot {
			runner := ready
			runner.Backend = "npu"
			runner.LiteRT = &control.LiteRTSettings{Backend: "npu", VisionBackend: "npu", AudioBackend: "npu"}
			return &runner
		}(), backend: "gpu", proof: &proof, wantState: "unavailable"},
		{name: "NPU with exact evidence", runner: func() *control.RunnerSnapshot {
			runner := ready
			runner.Backend = "npu"
			runner.LiteRT = &control.LiteRTSettings{Backend: "npu", VisionBackend: "npu", AudioBackend: "npu"}
			return &runner
		}(), backend: "npu", proof: &proof, wantState: "available", wantBackends: []string{"npu"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := runtimeconfig.DefaultPath(t.TempDir())
			if test.proof != nil {
				var err error
				if test.diagnostic {
					err = runtimeconfig.SetBackendResult(path, "litert", test.backend, *test.proof)
				} else {
					err = runtimeconfig.SetAuthoritativeBackendResult(path, "litert", test.backend, *test.proof)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			options := Options{BackendConfigPath: path, BackendReporter: func(context.Context) ([]BackendStatus, error) {
				if test.forgedStatus {
					return []BackendStatus{{Backend: test.backend, State: "available"}}, nil
				}
				status, err := runtimeconfig.Load(path)
				return ReportBackends(status), err
			}}
			if test.runtimeState != "" {
				options.RuntimeReporter = func() RuntimeStatus { return RuntimeStatus{State: test.runtimeState} }
			}
			if test.runner != nil {
				options.RunnerController = staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{*test.runner}}}
			}
			recorder := httptest.NewRecorder()
			New(options).Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))
			var response StatusResponse
			if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
				t.Fatal(err)
			}
			if response.Capabilities.Multimodal.State != test.wantState || !reflect.DeepEqual(response.Capabilities.Multimodal.ImageBackends, test.wantBackends) || !reflect.DeepEqual(response.Capabilities.Multimodal.AudioBackends, test.wantBackends) {
				t.Fatalf("multimodal = %#v, want state %q and backends %#v", response.Capabilities.Multimodal, test.wantState, test.wantBackends)
			}
		})
	}
}

func TestModelsEndpointListsCatalog(t *testing.T) {
	t.Parallel()

	modelCatalog := catalog.NewDefault(t.TempDir())
	handler := New(Options{
		ModelCatalog: modelCatalog,
	}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/models", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body struct {
		Models               []catalog.Entry `json:"models"`
		DefaultSetupModelIDs []string        `json:"defaultSetupModelIDs"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode models: %v", err)
	}
	if len(body.Models) != 14 {
		t.Fatalf("models = %d, want 14", len(body.Models))
	}
	assertOptionalJuliaModel(t, body.Models)
	if body.Models[0].ID == "" || body.Models[0].TargetPath == "" {
		t.Fatalf("first model is incomplete: %#v", body.Models[0])
	}
	if !reflect.DeepEqual(body.DefaultSetupModelIDs, catalog.DefaultSetupModelIDs()) {
		t.Fatalf("default setup model IDs = %#v", body.DefaultSetupModelIDs)
	}
}

func TestModelsEndpointUsesCommandBusStateWhenConfigured(t *testing.T) {
	t.Parallel()

	const missingID = "gemma4-litert"
	const presentID = "qwen3-reranker-q4km"
	bus := store.NewCommandBus(store.AppState{
		Models: store.ModelsState{
			Models: []catalog.Entry{
				{ID: "state-model"},
				{ID: missingID, State: catalog.StateMissing},
				{ID: presentID, State: catalog.StatePresent},
			},
		},
		DismissedModelSuggestions: []string{missingID, presentID},
	})
	handler := New(Options{CommandBus: bus}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/models", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body catalog.ModelInventory
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode models: %v", err)
	}
	if len(body.Models) != 2 || body.Models[0].ID != "state-model" || body.Models[1].ID != presentID {
		t.Fatalf("models = %#v, want command-bus state without dismissed missing models", body.Models)
	}
	if len(body.Suggestions) != 1 || body.Suggestions[0].ID != "state-model" {
		t.Fatalf("suggestions = %#v, want only the visible model", body.Suggestions)
	}
	if !reflect.DeepEqual(body.DefaultSetupModelIDs, []string{"qwen3-embedding-iq4-mungert"}) {
		t.Fatalf("defaults = %#v, want only the visible default", body.DefaultSetupModelIDs)
	}
}

func TestModelDownloadEndpointDownloadsCatalogEntry(t *testing.T) {
	t.Setenv("HF_TOKEN", "hf_secret")

	var sawAuth string
	started := make(chan struct{})
	release := make(chan struct{})
	modelHost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		close(started)
		<-release
		_, _ = io.WriteString(w, "model-data")
	}))
	t.Cleanup(modelHost.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	modelCatalog := catalog.NewDefault(
		t.TempDir(),
		catalog.WithBaseURL(modelHost.URL),
		catalog.WithEntrySHA256("gemma4-gguf", "78af4dc485eb32a809e795bfca78a4f5313401b58d9bc81cc4d1b89445b97333"),
	)
	handler := New(Options{
		ModelCatalog: modelCatalog,
	}).Handler()
	requestContext, cancelRequest := context.WithCancel(context.Background())
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/models/download",
		strings.NewReader(`{"id":"gemma4-gguf"}`),
	).WithContext(requestContext)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	var accepted struct {
		TaskID store.TaskID `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&accepted); err != nil || accepted.TaskID == "" {
		t.Fatalf("decode accepted task: %#v, %v", accepted, err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("download did not reach upstream")
	}
	duplicate := httptest.NewRecorder()
	handler.ServeHTTP(duplicate, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/models/download", strings.NewReader(`{"id":"gemma4-gguf"}`)))
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want %d: %s", duplicate.Code, http.StatusConflict, duplicate.Body.String())
	}
	cancelRequest()
	close(release)
	deadline := time.Now().Add(time.Second)
	var downloaded catalog.Entry
	for time.Now().Before(deadline) {
		for _, entry := range modelCatalog.Entries() {
			if entry.ID == "gemma4-gguf" {
				downloaded = entry
			}
		}
		if downloaded.State == catalog.StatePresent {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if sawAuth != "Bearer hf_secret" || downloaded.State != catalog.StatePresent {
		t.Fatalf("authorization = %q, model = %#v", sawAuth, downloaded)
	}
}

func TestModelDownloadEndpointRejectsMalformedSourceAsBadRequest(t *testing.T) {
	modelCatalog := catalog.NewDefault(t.TempDir())
	handler := New(Options{
		ModelCatalog: modelCatalog,
	}).Handler()
	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/models/download",
		strings.NewReader(`{"id":"gemma4-litert","source":{"type":"nextcloud","publicShareUrl":"https://nextcloud.example/s/share-secret/%zz"}}`),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	assertStructuredActionError(t, rec, "invalid model download source: malformed nextcloud public share URL", ErrCodeBadRequest)
	if strings.Contains(rec.Body.String(), "share-secret") {
		t.Fatalf("response leaked source token: %s", rec.Body.String())
	}
}

func TestModelDownloadEndpointMapsOperationStatePathConflict(t *testing.T) {
	modelCatalog := catalog.NewDefault(t.TempDir())
	handler := New(Options{
		ModelCatalog: modelCatalog,
		Operations:   activeModelOperations{statePath: "models.gemma4-gguf.download", taskID: "existing-download"},
	}).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/models/download", strings.NewReader(`{"id":"gemma4-gguf"}`)))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
}

type activeModelOperations struct {
	control.Operations
	statePath store.StatePath
	taskID    store.TaskID
}

func (o activeModelOperations) DownloadModel(context.Context, control.OperationRequest, catalog.DownloadRequest) (control.Operation, error) {
	return control.Operation{}, &control.OperationActiveError{StatePath: o.statePath, TaskID: o.taskID}
}

func TestRunnerEndpointsCreateListAndControlRunner(t *testing.T) {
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

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners",
		strings.NewReader(`{
			"id": "embedding-llamacpp",
			"runtime": "llamacpp",
			"role": "embedding",
			"backend": "cpu",
			"executable": "/opt/llama-server",
			"modelPath": "models/llamacpp/embedding/Qwen3-Embedding-0.6B-q8_0.gguf",
			"modelId": "qwen3-embedding",
			"host": "127.0.0.1",
			"port": 9492,
			"launch": false,
			"verbose": true,
			"upstream": "http://127.0.0.1:9492"
		}`),
	)
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)

	if createRec.Code != http.StatusCreated {
		t.Fatalf(
			"create status = %d, want %d: %s",
			createRec.Code,
			http.StatusCreated,
			createRec.Body.String(),
		)
	}
	if strings.Contains(createRec.Body.String(), `"upstream"`) || strings.Contains(createRec.Body.String(), "http://127.0.0.1:9492") {
		t.Fatalf("create response leaked runner upstream: %s", createRec.Body.String())
	}
	var createBody struct {
		Runner RunnerSnapshot `json:"runner"`
	}
	if err := json.NewDecoder(createRec.Body).Decode(&createBody); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createBody.Runner.ID != "embedding-llamacpp" {
		t.Fatalf("runner id = %q", createBody.Runner.ID)
	}
	if createBody.Runner.State != "external" {
		t.Fatalf("runner state = %q, want external", createBody.Runner.State)
	}
	if createBody.Runner.Launch {
		t.Fatalf("runner launch = true, want false")
	}
	if !createBody.Runner.Verbose {
		t.Fatalf("runner verbose = false, want true")
	}

	patchReq := httptest.NewRequest(
		http.MethodPatch,
		"/g0litellama/v1/runners/embedding-llamacpp",
		strings.NewReader(`{
			"backend": "gpu",
			"port": 9592,
			"verbose": false,
			"modelId": "qwen3-embedding-gpu"
		}`),
	)
	patchRec := httptest.NewRecorder()
	handler.ServeHTTP(patchRec, patchReq)

	if patchRec.Code != http.StatusOK {
		t.Fatalf(
			"patch status = %d, want %d: %s",
			patchRec.Code,
			http.StatusOK,
			patchRec.Body.String(),
		)
	}
	var patchBody struct {
		Runner RunnerSnapshot `json:"runner"`
	}
	if err := json.NewDecoder(patchRec.Body).Decode(&patchBody); err != nil {
		t.Fatalf("decode patch response: %v", err)
	}
	if patchBody.Runner.Backend != "gpu" {
		t.Fatalf("patched backend = %q, want gpu", patchBody.Runner.Backend)
	}
	if patchBody.Runner.Port != 9592 {
		t.Fatalf("patched port = %d, want 9592", patchBody.Runner.Port)
	}
	if patchBody.Runner.ModelID != "qwen3-embedding-gpu" {
		t.Fatalf("patched model id = %q", patchBody.Runner.ModelID)
	}
	if patchBody.Runner.Launch {
		t.Fatalf("patched launch = true, want false")
	}
	if patchBody.Runner.Verbose {
		t.Fatalf("patched verbose = true, want false")
	}

	listReq := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/runners", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)

	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d", listRec.Code, http.StatusOK)
	}
	if strings.Contains(listRec.Body.String(), `"upstream"`) || strings.Contains(listRec.Body.String(), "http://127.0.0.1:9492") {
		t.Fatalf("list response leaked runner upstream: %s", listRec.Body.String())
	}
	var listBody RunnerSnapshotResponse
	if err := json.NewDecoder(listRec.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode runner list: %v", err)
	}
	if len(listBody.Runners) != 2 {
		t.Fatalf("runner count = %d, want 2", len(listBody.Runners))
	}
	if listBody.Routes["embedding"] != "embedding-llamacpp" {
		t.Fatalf("embedding route = %q", listBody.Routes["embedding"])
	}

	for _, action := range []string{"start", "restart", "stop"} {
		req := httptest.NewRequest(
			http.MethodPost,
			"/g0litellama/v1/runners/embedding-llamacpp/"+action,
			nil,
		)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf(
				"%s status = %d, want %d: %s",
				action,
				rec.Code,
				http.StatusOK,
				rec.Body.String(),
			)
		}
	}
}

func TestRunnerEndpointsRejectInvalidSpecs(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners",
		strings.NewReader(`{
			"id": "bad-backend",
			"runtime": "litert",
			"role": "main",
			"backend": "quantum",
			"host": "127.0.0.1",
			"port": 9492,
			"launch": false
		}`),
	)
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)

	if createRec.Code != http.StatusBadRequest {
		t.Fatalf("create status = %d, want %d: %s", createRec.Code, http.StatusBadRequest, createRec.Body.String())
	}
	assertStructuredActionError(t, createRec, `unsupported runner backend "quantum"`, ErrCodeBadRequest)

	validReq := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners",
		strings.NewReader(`{
			"id": "valid-runner",
			"runtime": "litert",
			"role": "main",
			"backend": "cpu",
			"host": "127.0.0.1",
			"port": 9492,
			"launch": false
		}`),
	)
	validRec := httptest.NewRecorder()
	handler.ServeHTTP(validRec, validReq)
	if validRec.Code != http.StatusCreated {
		t.Fatalf("valid create status = %d, want %d: %s", validRec.Code, http.StatusCreated, validRec.Body.String())
	}

	patchReq := httptest.NewRequest(
		http.MethodPatch,
		"/g0litellama/v1/runners/valid-runner",
		strings.NewReader(`{"port": 70000}`),
	)
	patchRec := httptest.NewRecorder()
	handler.ServeHTTP(patchRec, patchReq)

	if patchRec.Code != http.StatusBadRequest {
		t.Fatalf("patch status = %d, want %d: %s", patchRec.Code, http.StatusBadRequest, patchRec.Body.String())
	}
	assertStructuredActionError(t, patchRec, "runner port must be between 1 and 65535", ErrCodeBadRequest)
}

func TestRunnerPatchAcceptsCommandOverrides(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
	})
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()

	createReq := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners",
		strings.NewReader(`{
			"id": "main-llamacpp-command",
			"runtime": "llamacpp",
			"role": "main",
			"backend": "cpu",
			"modelPath": "models/llamacpp/main/gemma.gguf",
			"modelId": "gemma4-gguf",
			"host": "127.0.0.1",
			"port": 9491,
			"launch": false,
			"upstream": "http://127.0.0.1:9491"
		}`),
	)
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d: %s", createRec.Code, http.StatusCreated, createRec.Body.String())
	}

	commandLineReq := httptest.NewRequest(
		http.MethodPatch,
		"/g0litellama/v1/runners/main-llamacpp-command",
		strings.NewReader(`{
			"commandLine": "llama-server --host 127.0.0.1 --port 9491 --alias edited-main"
		}`),
	)
	commandLineRec := httptest.NewRecorder()
	handler.ServeHTTP(commandLineRec, commandLineReq)
	if commandLineRec.Code != http.StatusOK {
		t.Fatalf(
			"commandLine patch status = %d, want %d: %s",
			commandLineRec.Code,
			http.StatusOK,
			commandLineRec.Body.String(),
		)
	}
	var commandLineBody struct {
		Runner RunnerSnapshot `json:"runner"`
	}
	if err := json.NewDecoder(commandLineRec.Body).Decode(&commandLineBody); err != nil {
		t.Fatalf("decode commandLine patch response: %v", err)
	}
	if got := strings.Join(commandLineBody.Runner.Command, " "); got != "llama-server --host 127.0.0.1 --port 9491 --alias edited-main" {
		t.Fatalf("commandLine patch command = %q", got)
	}

	commandReq := httptest.NewRequest(
		http.MethodPatch,
		"/g0litellama/v1/runners/main-llamacpp-command",
		strings.NewReader(`{
			"command": ["custom-runner", "--host", "127.0.0.1", "--port", "9491", "--flag", "two words"]
		}`),
	)
	commandRec := httptest.NewRecorder()
	handler.ServeHTTP(commandRec, commandReq)
	if commandRec.Code != http.StatusOK {
		t.Fatalf(
			"command patch status = %d, want %d: %s",
			commandRec.Code,
			http.StatusOK,
			commandRec.Body.String(),
		)
	}
	var commandBody struct {
		Runner RunnerSnapshot `json:"runner"`
	}
	if err := json.NewDecoder(commandRec.Body).Decode(&commandBody); err != nil {
		t.Fatalf("decode command patch response: %v", err)
	}
	wantCommand := []string{"custom-runner", "--host", "127.0.0.1", "--port", "9491", "--flag", "two words"}
	if got := strings.Join(commandBody.Runner.Command, "\x00"); got != strings.Join(wantCommand, "\x00") {
		t.Fatalf("command patch command = %#v, want %#v", commandBody.Runner.Command, wantCommand)
	}
}

func TestRunnerRouteEndpointSelectsActiveRoleRoute(t *testing.T) {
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

	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners/main-one/route",
		strings.NewReader(`{"role":"main"}`),
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("route status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got, ok := runtimeSupervisor.UpstreamForPath("/v1/chat/completions"); !ok || got != "http://127.0.0.1:9491" {
		t.Fatalf("main route = %q/%v, want main-one", got, ok)
	}
}

func TestRunnerRouteEndpointRejectsInvalidRole(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	if _, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:       "main-one",
		Runtime:  supervisor.RuntimeLlamaCPP,
		Role:     supervisor.RoleMain,
		Backend:  supervisor.BackendCPU,
		ModelID:  "main-one",
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: "http://127.0.0.1:9491",
	}); err != nil {
		t.Fatalf("create runner: %v", err)
	}
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()

	req := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners/main-one/route",
		strings.NewReader(`{"role":"bogus"}`),
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("route status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestRunnerCloseEndpointRemovesRunnerAndRoute(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
	})
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()

	runnerID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:       "embedding-llamacpp",
		Runtime:  supervisor.RuntimeLlamaCPP,
		Role:     supervisor.RoleEmbedding,
		Backend:  supervisor.BackendCPU,
		ModelID:  "qwen3-embedding",
		Host:     "127.0.0.1",
		Port:     9492,
		Launch:   false,
		Upstream: "http://127.0.0.1:9492",
	})
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	if runnerID != "embedding-llamacpp" {
		t.Fatalf("runner id = %q", runnerID)
	}

	closeReq := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners/embedding-llamacpp/close",
		nil,
	)
	closeRec := httptest.NewRecorder()
	handler.ServeHTTP(closeRec, closeReq)

	if closeRec.Code != http.StatusOK {
		t.Fatalf(
			"close status = %d, want %d: %s",
			closeRec.Code,
			http.StatusOK,
			closeRec.Body.String(),
		)
	}
	var closeBody struct {
		Runner RunnerSnapshot `json:"runner"`
	}
	if err := json.NewDecoder(closeRec.Body).Decode(&closeBody); err != nil {
		t.Fatalf("decode close response: %v", err)
	}
	if closeBody.Runner.ID != "embedding-llamacpp" {
		t.Fatalf("closed runner id = %q", closeBody.Runner.ID)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/runners", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d", listRec.Code, http.StatusOK)
	}
	var listBody RunnerSnapshotResponse
	if err := json.NewDecoder(listRec.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode runner list: %v", err)
	}
	if len(listBody.Runners) != 0 {
		t.Fatalf("runners = %#v, want none after close", listBody.Runners)
	}
	if got, ok := listBody.Routes["embedding"]; ok {
		t.Fatalf("embedding route = %q/%v, want removed after close", got, ok)
	}

	missingReq := httptest.NewRequest(
		http.MethodPost,
		"/g0litellama/v1/runners/missing-runner/close",
		nil,
	)
	missingRec := httptest.NewRecorder()
	handler.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf(
			"missing close status = %d, want %d: %s",
			missingRec.Code,
			http.StatusNotFound,
			missingRec.Body.String(),
		)
	}
}

func TestOpenAIModelsEndpointListsRoutedRunnerModels(t *testing.T) {
	t.Parallel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	for _, spec := range []supervisor.RunnerSpec{
		{
			ID:       "main-one",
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
			ID:       "embed-one",
			Runtime:  supervisor.RuntimeLlamaCPP,
			Role:     supervisor.RoleEmbedding,
			Backend:  supervisor.BackendCPU,
			ModelID:  "embed-model",
			Host:     "127.0.0.1",
			Port:     9492,
			Launch:   false,
			Upstream: "http://127.0.0.1:9492",
		},
		{
			ID:       "rerank-one",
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
			t.Fatalf("create runner %s: %v", spec.ID, err)
		}
	}
	handler := New(Options{
		RunnerController: testRunnerController{supervisor: runtimeSupervisor},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode models: %v", err)
	}
	if body.Object != "list" {
		t.Fatalf("object = %q, want list", body.Object)
	}
	got := map[string]bool{}
	for _, item := range body.Data {
		if item.Object != "model" || item.OwnedBy != "g0litellama" {
			t.Fatalf("model item = %#v", item)
		}
		got[item.ID] = true
	}
	for _, want := range []string{"main-model", "embed-model", "rerank-model"} {
		if !got[want] {
			t.Fatalf("models = %#v, missing %s", got, want)
		}
	}
}

func TestOpenAIProxyStreamsThroughRoutedMainSlot(t *testing.T) {
	t.Parallel()

	var sawPath string
	var sawBody string
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		sawPath = r.URL.Path
		sawBody = string(body)
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(main.Close)
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "wrong upstream", http.StatusBadGateway)
	}))
	t.Cleanup(fallback.Close)

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	if _, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:       "main-one",
		Runtime:  supervisor.RuntimeLlamaCPP,
		Role:     supervisor.RoleMain,
		Backend:  supervisor.BackendCPU,
		ModelID:  "main-model",
		Host:     "127.0.0.1",
		Port:     9491,
		Launch:   false,
		Upstream: main.URL,
	}); err != nil {
		t.Fatalf("create runner: %v", err)
	}
	upstreamProxy, err := proxy.New(fallback.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	upstreamProxy.SetTargetResolver(func(r *http.Request) (string, bool) {
		return runtimeSupervisor.UpstreamForPath(r.URL.Path)
	})
	handler := New(Options{Proxy: upstreamProxy}).Handler()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"stream":true}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if sawPath != "/v1/chat/completions" {
		t.Fatalf("path = %q, want /v1/chat/completions", sawPath)
	}
	if sawBody != `{"stream":true}` {
		t.Fatalf("body = %q, want stream request", sawBody)
	}
	if rec.Body.String() != "data: one\n\ndata: [DONE]\n\n" {
		t.Fatalf("stream body = %q", rec.Body.String())
	}
}

func TestOpenAIProxyReturns501WithoutRoutedRunner(t *testing.T) {
	t.Parallel()

	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "fallback")
	}))
	t.Cleanup(fallback.Close)
	upstreamProxy, err := proxy.New(fallback.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	upstreamProxy.SetTargetResolver(func(r *http.Request) (string, bool) {
		return "", false
	})
	handler := New(Options{Proxy: upstreamProxy}).Handler()

	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no routed runner") {
		t.Fatalf("body = %q, want clear route error", rec.Body.String())
	}
}

func TestOpenAIProxyResolvesOneTargetPerRequest(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "first:"+r.URL.Path+"?"+r.URL.RawQuery)
	}))
	t.Cleanup(first.Close)
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "second:"+r.URL.Path+"?"+r.URL.RawQuery)
	}))
	t.Cleanup(second.Close)
	upstreamProxy, err := proxy.New(second.URL)
	if err != nil {
		t.Fatal(err)
	}
	resolutions := 0
	upstreamProxy.SetTargetResolver(func(*http.Request) (string, bool) {
		resolutions++
		if resolutions == 1 {
			return first.URL + "/base", true
		}
		return second.URL, true
	})
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/chat/completions?stream=1", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "first:/base/v1/chat/completions?stream=1" || resolutions != 1 {
		t.Fatalf("first response = %d %q; resolutions = %d", rec.Code, rec.Body.String(), resolutions)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "second:/v1/chat/completions?" || resolutions != 2 {
		t.Fatalf("second response = %d %q; resolutions = %d", rec.Code, rec.Body.String(), resolutions)
	}
}

func TestOpenAIProxyEmptySelectedTargetFailsClosed(t *testing.T) {
	fallbackHits := 0
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fallbackHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer fallback.Close()
	upstreamProxy, err := proxy.New(fallback.URL)
	if err != nil {
		t.Fatal(err)
	}
	upstreamProxy.SetTargetResolver(func(*http.Request) (string, bool) { return "", true })
	handler := New(Options{Proxy: upstreamProxy}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil))
	if rec.Code != http.StatusBadGateway || fallbackHits != 0 {
		t.Fatalf("response = %d %q; fallback hits = %d", rec.Code, rec.Body.String(), fallbackHits)
	}
}

func TestCancelledRunnerHTTPWaitLeavesOperationOwned(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := newCloseBlockingRunnerController()
	operations := control.NewOperations(control.OperationsOptions{CommandBus: bus, RunnerController: controller})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(controller.releaseCh) }) }
	defer func() { release(); operations.Close() }()
	s := New(Options{Operations: operations})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	taskID := make(chan store.TaskID, 1)
	done := make(chan error, 1)
	go func() {
		_, err := s.runRunnerOperation(ctx, func(request control.OperationRequest) (control.Operation, error) {
			taskID <- store.TaskID(request.ID)
			return operations.RunnerAction(ctx, request, "start", "runner")
		})
		done <- err
	}()
	select {
	case <-controller.startedCh:
	case <-time.After(time.Second):
		t.Fatal("runner operation did not start")
	}
	id := <-taskID
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handler error = %v, want context canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled handler remained blocked on operation")
	}
	controller.waitCancelled(t)
	if !operations.Active(id) {
		t.Fatal("operation ownership ended before runner returned")
	}
	release()
	waitForTaskStatus(t, bus, string(id), store.TaskCancelled)
	deadline := time.Now().Add(time.Second)
	for operations.Active(id) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if operations.Active(id) {
		t.Fatal("completed operation retained task ownership")
	}
}

func TestCorsHeadersAllowLocalWebUI(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t, "http://127.0.0.1:9381")
	req := httptest.NewRequest(http.MethodOptions, "/v1/chat/completions", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:5173" {
		t.Fatalf("allow origin = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, "POST") {
		t.Fatalf("allow methods = %q", got)
	}
}

func TestCORSPreflightAllowedOrigin(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t, "http://127.0.0.1:9381")
	req := httptest.NewRequest(http.MethodOptions, "/v1/chat/completions", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	assertCORSAllowed(t, rec, "http://127.0.0.1:5173")
}

func TestCORSPreflightDisallowedOrigin(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t, "http://127.0.0.1:9381")
	req := httptest.NewRequest(http.MethodOptions, "/v1/chat/completions", nil)
	req.Header.Set("Origin", "https://example.test")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	assertNoCORSAllowHeaders(t, rec)
}

func TestCORSNoOriginDoesNotAdvertiseAllowHeaders(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t, "http://127.0.0.1:9381")
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	assertNoCORSAllowHeaders(t, rec)
}

func TestCORSTrailingSlashConfiguredOrigin(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		AllowedOrigins: []string{"http://127.0.0.1:5173/"},
	}).Handler()
	req := httptest.NewRequest(http.MethodOptions, "/g0litellama/v1/status", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	assertCORSAllowed(t, rec, "http://127.0.0.1:5173")
}

func TestCORSOriginMatchesRequestHost(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		host, origin string
		want         int
	}{
		{"[::1]", "http://[::1]", http.StatusOK},
		{"localhost:9379", "http://localhost:9379", http.StatusOK},
		{"127.0.0.1:9379", "http://localhost:9379", http.StatusForbidden},
		{"127.0.0.1:9379", "http://localhost:9380", http.StatusForbidden},
		{"127.0.0.1:9379", "http://localhost.evil.example:9379", http.StatusForbidden},
		{"workbench.example:8443", "https://workbench.example:8443", http.StatusOK},
		{"workbench.example:8443", "https://workbench.example", http.StatusForbidden},
		{"workbench.example", "https://workbench.example?", http.StatusForbidden},
		{"workbench.example", "https://workbench.example/path", http.StatusForbidden},
		{"workbench.example", "https://foreign.example", http.StatusForbidden},
		{"workbench.example", "http://localhost:5173", http.StatusOK},
	} {
		handler := New(Options{ListenerAddr: "127.0.0.1:9379"}).Handler()
		req := httptest.NewRequest(http.MethodGet, healthPath, nil)
		req.Host = test.host
		req.Header.Set("Origin", test.origin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.want {
			t.Errorf("Host %s with Origin %s returned %d, want %d", test.host, test.origin, rec.Code, test.want)
		}
	}
}

func TestCORSTrailingSlashRequestOriginEchoesNormalizedOrigin(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		AllowedOrigins: []string{"http://127.0.0.1:5173"},
	}).Handler()
	req := httptest.NewRequest(http.MethodOptions, "/g0litellama/v1/status", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173/")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	assertCORSAllowed(t, rec, "http://127.0.0.1:5173")
}

func assertCORSAllowed(t *testing.T, rec *httptest.ResponseRecorder, origin string) {
	t.Helper()
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
		t.Fatalf("allow origin = %q, want %q", got, origin)
	}
	if got := rec.Header().Get("Vary"); got != "Origin" {
		t.Fatalf("vary = %q, want Origin", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "content-type" {
		t.Fatalf("allow headers = %q, want content-type", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, http.MethodPost) {
		t.Fatalf("allow methods = %q, want POST", got)
	}
}

func assertNoCORSAllowHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, header := range []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Headers",
		"Access-Control-Allow-Methods",
	} {
		if got := rec.Header().Get(header); got != "" {
			t.Fatalf("%s = %q, want empty", header, got)
		}
	}
}

func TestUpstreamFailureReportsLastError(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t, "http://127.0.0.1:1")
	proxyReq := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	proxyRec := httptest.NewRecorder()

	handler.ServeHTTP(proxyRec, proxyReq)

	if proxyRec.Code != http.StatusBadGateway {
		t.Fatalf("proxy status = %d, want %d", proxyRec.Code, http.StatusBadGateway)
	}

	statusReq := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil)
	statusRec := httptest.NewRecorder()

	handler.ServeHTTP(statusRec, statusReq)

	var body StatusResponse
	if err := json.NewDecoder(statusRec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !strings.Contains(body.Detail, "last upstream error") {
		t.Fatalf("detail = %q", body.Detail)
	}
}

func TestSuccessfulProxyRequestClearsStatusLastError(t *testing.T) {
	t.Parallel()

	upstreamProxy, err := proxy.New("http://example.test")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	calls := 0
	upstreamProxy.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("upstream dial failed")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"data":[]}`)),
			Request:    r,
		}, nil
	}))
	handler := New(Options{Proxy: upstreamProxy}).Handler()

	failureRec := httptest.NewRecorder()
	handler.ServeHTTP(failureRec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if failureRec.Code != http.StatusBadGateway {
		t.Fatalf("failure status = %d, want %d", failureRec.Code, http.StatusBadGateway)
	}

	successRec := httptest.NewRecorder()
	handler.ServeHTTP(successRec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if successRec.Code != http.StatusOK {
		t.Fatalf("success status = %d, want %d", successRec.Code, http.StatusOK)
	}

	statusRec := httptest.NewRecorder()
	handler.ServeHTTP(statusRec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))

	var body StatusResponse
	if err := json.NewDecoder(statusRec.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if strings.Contains(body.Detail, "last upstream error") || strings.Contains(body.Detail, "upstream dial failed") {
		t.Fatalf("detail = %q, want no stale upstream error", body.Detail)
	}
}

func newTestHandler(t *testing.T, upstream string) http.Handler {
	t.Helper()

	upstreamProxy, err := proxy.New(upstream)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	return New(Options{Proxy: upstreamProxy}).Handler()
}

func assertBackendState(
	t *testing.T,
	backends []BackendStatus,
	backend string,
	state string,
) {
	t.Helper()

	for _, item := range backends {
		if item.Backend == backend {
			if item.State != state {
				t.Fatalf("%s state = %q, want %q", backend, item.State, state)
			}
			return
		}
	}

	t.Fatalf("backend %q not found in %#v", backend, backends)
}

type testRunnerController struct {
	supervisor *supervisor.Supervisor
}

func (c testRunnerController) Snapshot() RunnerSnapshotResponse {
	return testRunnerSnapshotResponse(c.supervisor.Snapshot())
}

func (c testRunnerController) CreateRunner(
	ctx context.Context,
	spec RunnerSpec,
) (RunnerSnapshot, error) {
	id, err := c.supervisor.CreateRunner(testSupervisorRunnerSpec(spec))
	if err != nil {
		return RunnerSnapshot{}, err
	}
	return c.runner(id)
}

func (c testRunnerController) UpdateRunner(
	ctx context.Context,
	id string,
	patch RunnerPatch,
) (RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return RunnerSnapshot{}, err
	}
	if err := c.supervisor.UpdateRunner(id, testSupervisorRunnerPatch(patch)); err != nil {
		return RunnerSnapshot{}, err
	}
	return c.runner(id)
}

func (c testRunnerController) RouteRunner(
	ctx context.Context,
	role string,
	id string,
) (RunnerSnapshot, error) {
	runner, err := c.supervisor.RouteRunner(supervisor.Role(role), id)
	if err != nil {
		return RunnerSnapshot{}, err
	}
	return testRunnerSnapshot(runner), nil
}

func (c testRunnerController) StartRunner(
	ctx context.Context,
	id string,
) (RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return RunnerSnapshot{}, err
	}
	if err := c.supervisor.StartRunner(ctx, id); err != nil {
		return RunnerSnapshot{}, err
	}
	return c.runner(id)
}

func (c testRunnerController) StopRunner(
	ctx context.Context,
	id string,
) (RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return RunnerSnapshot{}, err
	}
	if err := c.supervisor.StopRunner(ctx, id); err != nil {
		return RunnerSnapshot{}, err
	}
	return c.runner(id)
}

func (c testRunnerController) RestartRunner(
	ctx context.Context,
	id string,
) (RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return RunnerSnapshot{}, err
	}
	if err := c.supervisor.RestartRunner(ctx, id); err != nil {
		return RunnerSnapshot{}, err
	}
	return c.runner(id)
}

func (c testRunnerController) CloseRunner(
	ctx context.Context,
	id string,
) (RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return RunnerSnapshot{}, err
	}
	runner, err := c.supervisor.CloseRunner(ctx, id)
	if err != nil {
		return RunnerSnapshot{}, err
	}
	return testRunnerSnapshot(runner), nil
}

func (c testRunnerController) runner(id string) (RunnerSnapshot, error) {
	runner, ok := c.supervisor.Runner(id)
	if !ok {
		return RunnerSnapshot{}, fmt.Errorf("%w: %s", ErrRunnerNotFound, id)
	}
	return testRunnerSnapshot(runner), nil
}

func testSupervisorRunnerSpec(spec RunnerSpec) supervisor.RunnerSpec {
	return supervisor.RunnerSpec{
		ID:               spec.ID,
		Runtime:          supervisor.Runtime(spec.Runtime),
		Role:             supervisor.Role(spec.Role),
		Backend:          supervisor.Backend(spec.Backend),
		Executable:       spec.Executable,
		ModelPath:        spec.ModelPath,
		ModelID:          spec.ModelID,
		Host:             spec.Host,
		Port:             spec.Port,
		Launch:           spec.Launch,
		Upstream:         spec.Upstream,
		Command:          append([]string(nil), spec.Command...),
		CommandLine:      spec.CommandLine,
		HuggingFaceToken: spec.HuggingFaceToken,
		Verbose:          spec.Verbose,
	}
}

func testSupervisorRunnerPatch(patch RunnerPatch) supervisor.RunnerPatch {
	return supervisor.RunnerPatch{
		Runtime:          supervisor.Runtime(patch.Runtime),
		Role:             supervisor.Role(patch.Role),
		Backend:          supervisor.Backend(patch.Backend),
		Executable:       patch.Executable,
		ModelPath:        patch.ModelPath,
		ModelID:          patch.ModelID,
		Host:             patch.Host,
		Port:             cloneInt(patch.Port),
		Launch:           patch.Launch,
		Upstream:         patch.Upstream,
		Command:          append([]string(nil), patch.Command...),
		CommandLine:      patch.CommandLine,
		HuggingFaceToken: patch.HuggingFaceToken,
		Verbose:          patch.Verbose,
	}
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func testRunnerSnapshotResponse(snapshot supervisor.Snapshot) RunnerSnapshotResponse {
	runners := make([]RunnerSnapshot, 0, len(snapshot.Runners))
	for _, runner := range snapshot.Runners {
		runners = append(runners, testRunnerSnapshot(runner))
	}
	routes := make(map[string]string, len(snapshot.Routes))
	for role, id := range snapshot.Routes {
		routes[string(role)] = id
	}
	return RunnerSnapshotResponse{
		Runners: runners,
		Routes:  routes,
	}
}

func TestRunnerRoutesReturnMethodErrorBeforeMediaError(t *testing.T) {
	t.Parallel()

	handler := New(Options{RunnerController: staticRunnerController{}}).Handler()
	for _, test := range []struct {
		name        string
		method      string
		path        string
		contentType string
		want        int
	}{
		{"create non-json", http.MethodPost, "/g0litellama/v1/runners", "text/plain", http.StatusUnsupportedMediaType},
		{"patch non-json", http.MethodPatch, "/g0litellama/v1/runners/one", "text/plain", http.StatusUnsupportedMediaType},
		{"unsupported method", http.MethodPut, "/g0litellama/v1/runners", "text/plain", http.StatusMethodNotAllowed},
		{"json media parameter", http.MethodPost, "/g0litellama/v1/runners", "application/json; charset=utf-8", http.StatusBadRequest},
		{"json prefix is not json", http.MethodPost, "/g0litellama/v1/runners", "application/json-patch+json", http.StatusUnsupportedMediaType},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.path, strings.NewReader("{}"))
			request.Header.Set("Content-Type", test.contentType)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}

func testRunnerSnapshot(snapshot supervisor.RunnerSnapshot) RunnerSnapshot {
	return RunnerSnapshot{
		ID:           snapshot.ID,
		Runtime:      string(snapshot.Runtime),
		Role:         string(snapshot.Role),
		Backend:      string(snapshot.Backend),
		Executable:   snapshot.Executable,
		Version:      snapshot.Version,
		ModelPath:    snapshot.ModelPath,
		ModelID:      snapshot.ModelID,
		Host:         snapshot.Host,
		Port:         snapshot.Port,
		Launch:       snapshot.Launch,
		Verbose:      snapshot.Verbose,
		State:        string(snapshot.State),
		PID:          snapshot.PID,
		Upstream:     snapshot.Upstream,
		Command:      snapshot.Command,
		Capabilities: snapshot.Capabilities,
		LastError:    snapshot.LastError,
		LogSequence:  snapshot.LogSequence,
		Detail:       snapshot.Detail,
	}
}
