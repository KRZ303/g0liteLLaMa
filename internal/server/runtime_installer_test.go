package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

func TestRuntimeInstallerListRouteReportsCandidates(t *testing.T) {
	backendConfig := filepath.Join(t.TempDir(), "backends.json")
	if err := runtimeconfig.SetBackendResult(backendConfig, "llamacpp", "metal", runtimeconfig.BackendResult{Output: "probe failed"}); err != nil {
		t.Fatal(err)
	}
	disabled := false
	if _, err := runtimeconfig.SetBackendOverride(backendConfig, "llamacpp", "metal", &disabled, 0); err != nil {
		t.Fatal(err)
	}
	installer := &fakeRuntimeInstaller{
		candidates: []runtimeinstaller.Candidate{{
			Key:          "macos-arm64",
			Kind:         runtimeinstaller.KindLlamaCPP,
			Backend:      "metal",
			Label:        "macOS Apple Silicon",
			TargetFolder: "/repo/llama-runtimes/llama-macos-arm64",
			SourceURL:    "https://example.test/llama.tar.gz",
		}},
	}
	handler := New(Options{
		RuntimeInstaller:  installer,
		BackendConfigPath: backendConfig,
		HardwareCollector: fakeHardwareCollector{inventory: hardware.Inventory{
			OS: "darwin", GPUs: []hardware.GPU{{Vendor: "Apple"}},
		}},
	}).Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/runtime-installs", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body struct {
		Candidates []runtimeinstaller.Candidate `json:"candidates"`
		UVState    string                       `json:"uvState"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.UVState != "managed" || len(body.Candidates) != 1 ||
		body.Candidates[0].Key != "macos-arm64" || !body.Candidates[0].Recommended {
		t.Fatalf("body = %#v", body)
	}
}

func TestRuntimeInstallerListKeepsCandidatesWhenHardwareDetectionFails(t *testing.T) {
	handler := New(Options{
		RuntimeInstaller: &fakeRuntimeInstaller{candidates: []runtimeinstaller.Candidate{
			{Key: "linux-cpu-x64", Kind: runtimeinstaller.KindLlamaCPP, Backend: "cpu"},
		}},
		HardwareCollector: fakeHardwareCollector{err: errors.New("hardware detection failed")},
	}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/runtime-installs", nil))
	var body struct {
		Candidates []runtimeinstaller.Candidate `json:"candidates"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(body.Candidates) != 1 || !body.Candidates[0].Recommended {
		t.Fatalf("status = %d, candidates = %#v", rec.Code, body.Candidates)
	}
}

func TestRuntimeInstallerInstallRouteReturnsCancellableTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	installer := newBlockingRuntimeInstaller()
	server := New(Options{
		CommandBus:        bus,
		RuntimeInstaller:  installer,
		RunnerController:  &taskActionRunnerController{},
		RuntimeController: nil,
	})
	t.Cleanup(server.Close)
	handler := server.Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runtime-installs/macos-arm64/install", bytes.NewReader([]byte(`{}`)))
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
	if resp.TaskID == "" {
		t.Fatal("taskId empty")
	}
	select {
	case <-installer.reported:
	case <-time.After(5 * time.Second):
		t.Fatal("installer did not report progress")
	}
	progressRec := httptest.NewRecorder()
	handler.ServeHTTP(progressRec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/tasks/"+resp.TaskID, nil))
	var running store.Task
	if err := json.NewDecoder(progressRec.Body).Decode(&running); err != nil {
		t.Fatal(err)
	}
	if progressRec.Code != http.StatusOK || running.Progress.Percent != 25 || running.Progress.Message != "Downloading llama.zip · 4 bytes / 16 bytes" {
		t.Fatalf("progress status = %d, task = %+v", progressRec.Code, running)
	}
	duplicate := httptest.NewRecorder()
	handler.ServeHTTP(duplicate, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runtime-installs/macos-arm64/install", nil))
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want %d: %s", duplicate.Code, http.StatusConflict, duplicate.Body.String())
	}
	if len(bus.State().Tasks.Items) != 1 {
		t.Fatalf("duplicate created task: %#v", bus.State().Tasks.Items)
	}

	cancelRec := httptest.NewRecorder()
	cancelReq := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/tasks/"+resp.TaskID+"/cancel", bytes.NewReader([]byte(`{"message":"stop"}`)))
	cancelReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want %d: %s", cancelRec.Code, http.StatusOK, cancelRec.Body.String())
	}
	installer.waitCancelled(t)
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCancelled)
}

func TestRuntimeInstallerSelectAndDeleteRoutes(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	installer := &fakeRuntimeInstaller{candidates: []runtimeinstaller.Candidate{{Key: "macos-arm64"}}}
	handler := New(Options{
		CommandBus:       bus,
		RuntimeInstaller: installer,
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{
			CommandBus: bus,
		}),
	}).Handler()

	selectRec := httptest.NewRecorder()
	handler.ServeHTTP(selectRec, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runtime-installs/macos-arm64/select", bytes.NewReader([]byte(`{}`))))
	if selectRec.Code != http.StatusOK {
		t.Fatalf("select status = %d, want %d: %s", selectRec.Code, http.StatusOK, selectRec.Body.String())
	}
	if installer.selected != "macos-arm64" {
		t.Fatalf("selected key = %q", installer.selected)
	}

	deleteRec := httptest.NewRecorder()
	handler.ServeHTTP(deleteRec, httptest.NewRequest(http.MethodDelete, "/g0litellama/v1/runtime-installs/macos-arm64", nil))
	if deleteRec.Code != http.StatusBadRequest {
		t.Fatalf("delete without confirm status = %d, want %d: %s", deleteRec.Code, http.StatusBadRequest, deleteRec.Body.String())
	}
	if installer.deleted != "" {
		t.Fatalf("delete ran without confirmation: %q", installer.deleted)
	}

	deleteRec = httptest.NewRecorder()
	deleteReq := httptest.NewRequest(http.MethodDelete, "/g0litellama/v1/runtime-installs/macos-arm64", bytes.NewReader([]byte(`{"confirm":"DELETE RUNTIME"}`)))
	deleteReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want %d: %s", deleteRec.Code, http.StatusOK, deleteRec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(deleteRec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode delete: %v", err)
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCompleted)
	if installer.deleted != "macos-arm64" {
		t.Fatalf("deleted key = %q", installer.deleted)
	}
}

func TestRuntimeInstallerInstallRouteRejectsUnknownCandidate(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{CommandBus: bus, RuntimeInstaller: &fakeRuntimeInstaller{}}).Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runtime-installs/missing/install", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if len(bus.State().Tasks.Items) != 0 {
		t.Fatalf("unexpected task created: %#v", bus.State().Tasks.Items)
	}
}

type fakeRuntimeInstaller struct {
	candidates []runtimeinstaller.Candidate
	selected   string
	deleted    string
}

func (f *fakeRuntimeInstaller) UVState() string { return "managed" }

func (f *fakeRuntimeInstaller) List(context.Context) ([]runtimeinstaller.Candidate, error) {
	return f.candidates, nil
}

func (f *fakeRuntimeInstaller) Install(context.Context, string) (runtimeinstaller.Candidate, error) {
	return runtimeinstaller.Candidate{}, nil
}

func (f *fakeRuntimeInstaller) Select(_ context.Context, key string) (runtimeinstaller.Candidate, error) {
	f.selected = key
	return runtimeinstaller.Candidate{Key: key}, nil
}

func (f *fakeRuntimeInstaller) Delete(_ context.Context, key string) error {
	f.deleted = key
	return nil
}

type blockingRuntimeInstaller struct {
	cancelled chan struct{}
	reported  chan struct{}
}

func newBlockingRuntimeInstaller() *blockingRuntimeInstaller {
	return &blockingRuntimeInstaller{cancelled: make(chan struct{}), reported: make(chan struct{})}
}

func (b *blockingRuntimeInstaller) UVState() string { return "first-install" }

func (b *blockingRuntimeInstaller) List(context.Context) ([]runtimeinstaller.Candidate, error) {
	return []runtimeinstaller.Candidate{{Key: "macos-arm64"}}, nil
}

func (b *blockingRuntimeInstaller) Install(ctx context.Context, key string) (runtimeinstaller.Candidate, error) {
	<-ctx.Done()
	close(b.cancelled)
	return runtimeinstaller.Candidate{}, ctx.Err()
}

func (b *blockingRuntimeInstaller) InstallWithProgress(ctx context.Context, key string, report func(runtimeinstaller.InstallProgress)) (runtimeinstaller.Candidate, error) {
	report(runtimeinstaller.InstallProgress{Percent: 25, Message: "Downloading llama.zip · 4 bytes / 16 bytes"})
	close(b.reported)
	return b.Install(ctx, key)
}

func (b *blockingRuntimeInstaller) Select(context.Context, string) (runtimeinstaller.Candidate, error) {
	return runtimeinstaller.Candidate{}, errors.New("not used")
}

func (b *blockingRuntimeInstaller) Delete(context.Context, string) error {
	return errors.New("not used")
}

func (b *blockingRuntimeInstaller) waitCancelled(t *testing.T) {
	t.Helper()
	select {
	case <-b.cancelled:
	case <-time.After(time.Second):
		t.Fatal("install context not cancelled")
	}
}
