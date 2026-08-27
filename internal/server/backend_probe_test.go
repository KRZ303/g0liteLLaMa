package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func TestBackendProbeRouteCompletesTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	prober := &recordingBackendProber{}
	handler := New(Options{CommandBus: bus, Operations: backendProbeOperations(bus, prober)}).Handler()

	rec := httptest.NewRecorder()
	body := bytes.NewReader([]byte(`{"markFailed":true}`))
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/backend-probes", body)
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCompleted)
	if len(prober.requests) != 1 || !prober.requests[0].MarkFailed {
		t.Fatalf("probe requests = %#v", prober.requests)
	}
	task := bus.State().Tasks.Items[resp.TaskID]
	if task.Kind != store.TaskKindBackendProbe {
		t.Fatalf("task kind = %q, want %q", task.Kind, store.TaskKindBackendProbe)
	}
	if task.Progress.Message != "backend probe running" {
		t.Fatalf("task progress message = %q", task.Progress.Message)
	}
}

func TestBackendProbeRouteSeparatesManagedAndDiagnosticProbes(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	prober := &recordingBackendProber{}
	handler := New(Options{CommandBus: bus, Operations: backendProbeOperations(bus, prober)}).Handler()
	body := strings.NewReader(`{
		"managed":[{"runtime":"litert","backend":"cpu"}],
		"diagnostics":[{"runtime":"litert","backend":"gpu","command":["litert-lm","--version"]}]
	}`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/backend-probes", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	waitForTaskStatus(t, bus, response.TaskID, store.TaskCompleted)
	if len(prober.requests) != 1 || len(prober.requests[0].Managed) != 1 || len(prober.requests[0].Diagnostics) != 1 {
		t.Fatalf("probe requests = %#v", prober.requests)
	}
}

func TestBackendProbeRouteReturnsCancellableTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	prober := newBlockingBackendProber()
	handler := New(Options{CommandBus: bus, Operations: backendProbeOperations(bus, prober)}).Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/backend-probes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskRunning)

	cancelRec := httptest.NewRecorder()
	cancelReq := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/tasks/"+resp.TaskID+"/cancel", bytes.NewReader([]byte(`{"message":"stop"}`)))
	cancelReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want %d: %s", cancelRec.Code, http.StatusOK, cancelRec.Body.String())
	}
	prober.waitCancelled(t)
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCancelled)
}

func TestBackendProbeRouteRejectsInvalidAndOversizedBodiesBeforeTaskCreation(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{name: "unknown field", body: `{"unknown":true}`, want: http.StatusBadRequest},
		{name: "caller command in managed probe", body: `{"managed":[{"runtime":"litert","backend":"cpu","command":["litert-lm","run"]}]}`, want: http.StatusBadRequest},
		{name: "trailing value", body: `{"markFailed":true} {}`, want: http.StatusBadRequest},
		{name: "oversized", body: `{"markFailed":false,"padding":"` + strings.Repeat("x", maxNativeRequestBytes) + `"}`, want: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := store.NewCommandBus(store.AppState{})
			prober := &recordingBackendProber{}
			handler := New(Options{CommandBus: bus, Operations: backendProbeOperations(bus, prober)}).Handler()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/backend-probes", strings.NewReader(tc.body)))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if len(prober.requests) != 0 || bus.State().Revision != 0 {
				t.Fatalf("invalid request started probe: requests=%#v revision=%d", prober.requests, bus.State().Revision)
			}
		})
	}
}

func TestWebSocketBackendProbeRespectsNativeRequestLimit(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	prober := &recordingBackendProber{}
	httpServer := httptest.NewServer(New(Options{CommandBus: bus, Operations: backendProbeOperations(bus, prober)}).Handler())
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	body := `{"markFailed":false,"padding":"` + strings.Repeat("x", maxNativeRequestBytes) + `"}`
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "oversized-probe",
		"method":     http.MethodPost,
		"path":       "/g0litellama/v1/backend-probes",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(body)),
	})
	response := readAPIResponse(t, client, "oversized-probe")
	if response.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d: %s", response.status, http.StatusRequestEntityTooLarge, response.body)
	}
	if len(prober.requests) != 0 || bus.State().Revision != 0 {
		t.Fatalf("oversized websocket request started probe: requests=%#v revision=%d", prober.requests, bus.State().Revision)
	}
}

type recordingBackendProber struct {
	requests []backendprobe.Request
}

func backendProbeOperations(bus *store.CommandBus, prober control.BackendProber) control.Operations {
	return control.NewOperations(control.OperationsOptions{CommandBus: bus, BackendProber: prober})
}

func (p *recordingBackendProber) Run(_ context.Context, request backendprobe.Request) error {
	p.requests = append(p.requests, request)
	return nil
}

type blockingBackendProber struct {
	ready     chan struct{}
	cancelled chan struct{}
	once      sync.Once
}

func newBlockingBackendProber() *blockingBackendProber {
	return &blockingBackendProber{ready: make(chan struct{}), cancelled: make(chan struct{})}
}

func (p *blockingBackendProber) Run(ctx context.Context, _ backendprobe.Request) error {
	p.once.Do(func() { close(p.ready) })
	<-ctx.Done()
	close(p.cancelled)
	return ctx.Err()
}

func (p *blockingBackendProber) waitCancelled(t *testing.T) {
	t.Helper()
	select {
	case <-p.cancelled:
	case <-time.After(time.Second):
		t.Fatal("backend probe context not cancelled")
	}
}
