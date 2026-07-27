package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"g0litellama/internal/platform"
)

func TestHostConfigurationRouteReadsAndUpdatesSharedService(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	current := filepath.Join(home, ".g0liteLLaMa")
	service := platform.NewHostConfigurationService(platform.HostConfigurationOptions{
		Current:      platform.ApplicationHome{Path: current, Source: "environment", DefaultPath: current, ModelPath: filepath.Join(current, "models"), ModelSource: "application home", ConfigPath: filepath.Join(current, "config.json")},
		DatabasePath: filepath.Join(current, "g0litellama.db"), LlamaRuntimeRoot: filepath.Join(current, "llama-runtimes"), BackendConfigPath: filepath.Join(current, "runtime-config", "backends.json"),
	})
	handler := New(Options{HostConfiguration: service}).Handler()

	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/host-configuration", nil))
	if get.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", get.Code, get.Body.String())
	}
	var initial platform.HostConfiguration
	if err := json.NewDecoder(get.Body).Decode(&initial); err != nil || !initial.ApplicationHome.OverrideActive {
		t.Fatalf("GET response = %#v, %v", initial, err)
	}

	next := filepath.Join(home, "next home")
	patch := httptest.NewRecorder()
	handler.ServeHTTP(patch, httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/host-configuration", strings.NewReader(`{"applicationHome":`+quotedJSON(next)+`}`)))
	if patch.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d: %s", patch.Code, patch.Body.String())
	}
	var updated platform.HostConfiguration
	if err := json.NewDecoder(patch.Body).Decode(&updated); err != nil || updated.ApplicationHome.SavedNextStart != next || !updated.ApplicationHome.RestartRequired {
		t.Fatalf("PATCH response = %#v, %v", updated, err)
	}
	if _, err := os.Stat(next); !os.IsNotExist(err) {
		t.Fatalf("PATCH moved or created data: %v", err)
	}
}

func TestHostConfigurationRouteRejectsRelativeAndEmptyUpdates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	current := filepath.Join(home, ".g0liteLLaMa")
	service := platform.NewHostConfigurationService(platform.HostConfigurationOptions{Current: platform.ApplicationHome{Path: current, DefaultPath: current, ModelPath: filepath.Join(current, "models")}})
	handler := New(Options{HostConfiguration: service}).Handler()
	for _, body := range []string{`{}`, `{"modelFolder":"relative/models"}`} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/host-configuration", strings.NewReader(body)))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("PATCH %s status = %d: %s", body, recorder.Code, recorder.Body.String())
		}
	}
}

func TestHostConfigurationRouteReportsConfigWriteFailuresAsInternal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	current := filepath.Join(home, ".g0liteLLaMa")
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(current, "config.json")
	if err := os.WriteFile(configPath, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := platform.NewHostConfigurationService(platform.HostConfigurationOptions{Current: platform.ApplicationHome{
		Path: current, DefaultPath: current, ModelPath: filepath.Join(current, "models"), ConfigPath: configPath,
	}})
	handler := New(Options{HostConfiguration: service}).Handler()
	next := filepath.Join(home, "next")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/host-configuration", strings.NewReader(`{"applicationHome":`+quotedJSON(next)+`}`)))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("PATCH status = %d, want %d: %s", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
	}
}

func quotedJSON(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}
