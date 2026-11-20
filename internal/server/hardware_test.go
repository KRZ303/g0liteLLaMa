package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/hardware"
	"g0litellama/internal/launch"
)

func TestHardwareRouteReturnsInventory(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		HardwareCollector: fakeHardwareCollector{inventory: hardware.Inventory{
			OS:           "linux",
			OSVersion:    "Ubuntu 24.04.2 LTS",
			Architecture: "amd64",
			CPU: hardware.CPUInfo{
				Model:        "AMD Ryzen 9",
				LogicalCores: 16,
			},
			GPUs: []hardware.GPU{{
				ID:           "gpu-0",
				Name:         "NVIDIA GeForce RTX 4060",
				Vendor:       "NVIDIA",
				Kind:         "discrete",
				Accelerators: []string{"cuda"},
				CUDA: &hardware.CUDAInfo{
					DriverSupportedVersion: "12.4",
					DriverSupportedMajor:   12,
					DriverSupportedSource:  "nvidia-smi",
					ToolkitVersion:         "13.0",
					ToolkitMajor:           13,
					ToolkitSource:          "nvcc",
				},
			}},
			Accelerators: []hardware.Accelerator{{ID: "cpu", State: "available", Source: "runtime"}},
		}},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/hardware", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var inv hardware.Inventory
	if err := json.NewDecoder(rec.Body).Decode(&inv); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	if inv.OS != "linux" || len(inv.GPUs) != 1 || inv.GPUs[0].CUDA.ToolkitMajor != 13 {
		t.Fatalf("inventory = %#v, want linux with CUDA toolkit major 13", inv)
	}
}

func TestBackendReadinessRouteReturnsReadiness(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "backends.json")
	if err := os.WriteFile(configPath, []byte(`{
		"version": 1,
		"runtimes": {
			"llamacpp": {
				"cuda13": {"working": false, "output": "CUDA backend unavailable"}
			}
		}
	}`), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}
	handler := New(Options{
		BackendConfigPath: configPath,
		HardwareCollector: fakeHardwareCollector{inventory: hardware.Inventory{
			OS: "linux",
			GPUs: []hardware.GPU{{
				ID:     "gpu-0",
				Name:   "NVIDIA RTX 5090",
				Vendor: "NVIDIA",
				CUDA:   &hardware.CUDAInfo{DriverSupportedMajor: 12, ToolkitMajor: 13},
			}},
		}},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/backend-readiness", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var report backendreadiness.Report
	if err := json.NewDecoder(rec.Body).Decode(&report); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	for _, record := range report.Backends {
		if record.Runtime == "llamacpp" && record.Backend == "cuda" {
			if record.State != "missing" {
				t.Fatalf("cuda state = %q, want missing", record.State)
			}
			if record.Metadata["cudaToolkitMajor"] != "13" {
				t.Fatalf("cuda metadata = %#v, want toolkit major 13", record.Metadata)
			}
			return
		}
	}
	t.Fatalf("missing llamacpp/cuda readiness record: %#v", report.Backends)
}

func TestHardwareRouteRejectsPost(t *testing.T) {
	t.Parallel()

	handler := New(Options{HardwareCollector: fakeHardwareCollector{}}).Handler()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/hardware", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusMethodNotAllowed, rec.Body.String())
	}
	assertStructuredActionError(t, rec, "method not allowed", "unsupported")
}

func TestHardwareRouteReportsCollectorFailure(t *testing.T) {
	t.Parallel()

	handler := New(Options{HardwareCollector: fakeHardwareCollector{err: errors.New("boom")}}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/hardware", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	assertStructuredActionError(t, rec, "boom", "internal_error")
}

func TestHardwareRoutesShareOneScan(t *testing.T) {
	t.Parallel()

	var scans atomic.Int32
	service := launch.NewService(launch.Config{
		HardwareInventory: func(context.Context) (hardware.Inventory, error) {
			scans.Add(1)
			return hardware.Inventory{OS: "windows"}, nil
		},
	})
	server := New(Options{
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
		RuntimeInstaller:  &fakeRuntimeInstaller{},
		LaunchService:     service,
	})
	t.Cleanup(server.Close)
	handler := server.Handler()
	var requests sync.WaitGroup
	for _, path := range []string{"/hardware", "/backend-readiness", "/runtime-installs"} {
		requests.Go(func() {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/g0litellama/v1"+path, nil))
			if rec.Code != http.StatusOK {
				t.Errorf("%s returned %d: %s", path, rec.Code, rec.Body.String())
			}
		})
	}
	requests.Wait()
	if _, err := service.Inventory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := scans.Load(); got != 1 {
		t.Fatalf("hardware scans = %d, want 1", got)
	}
}

type fakeHardwareCollector struct {
	inventory hardware.Inventory
	err       error
}

func (c fakeHardwareCollector) Inventory(context.Context) (hardware.Inventory, error) {
	return c.inventory, c.err
}
