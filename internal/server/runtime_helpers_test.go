package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestModelsEndpointHandlesBaseAndV1Upstreams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		upstream string
		want     string
	}{
		{
			name:     "base upstream",
			upstream: "http://127.0.0.1:9381",
			want:     "http://127.0.0.1:9381/v1/models",
		},
		{
			name:     "v1 upstream",
			upstream: "http://127.0.0.1:9381/v1",
			want:     "http://127.0.0.1:9381/v1/models",
		},
		{
			name:     "v1 upstream with trailing slash",
			upstream: "http://127.0.0.1:9381/v1/",
			want:     "http://127.0.0.1:9381/v1/models",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := modelsEndpoint(tt.upstream)
			if err != nil {
				t.Fatalf("modelsEndpoint() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("modelsEndpoint() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReportBackendsUsesCurrentModelStatus(t *testing.T) {
	t.Parallel()

	modelsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %q, want /v1/models", r.URL.Path)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"runtime-model,gpu"}]}`))
	}))
	defer modelsServer.Close()

	backends, err := ReportBackends(context.Background(), modelsServer.URL, "runtime-model")
	if err != nil {
		t.Fatalf("report backends: %v", err)
	}

	foundGPU := false
	for _, backend := range backends {
		if backend.Backend == "gpu" && backend.State == "available" {
			foundGPU = true
		}
	}
	if !foundGPU {
		t.Fatalf("backend evidence = %#v, want gpu available from current model id", backends)
	}
}

func TestRunLiteRTMultimodalUsesRequestModelAndConfiguredToken(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	exe := filepath.Join(t.TempDir(), "litert-lm")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\nprintf 'HF=%s\\n' \"$HF_TOKEN\"\n"), 0o755); err != nil {
		t.Fatalf("write helper: %v", err)
	}

	response, err := RunLiteRTMultimodal(context.Background(), LiteRTMultimodalConfig{
		RuntimeExe:       exe,
		ModelID:          "configured-model",
		HuggingFaceToken: "hf_secret",
		ImportModel:      false,
	}, MultimodalRunRequest{
		ModelID: "request-model",
		Prompt:  "describe",
		Backend: "cpu",
	})
	if err != nil {
		t.Fatalf("run multimodal: %v", err)
	}

	for _, want := range []string{"run", "request-model", "--backend=cpu", "--prompt=describe", "HF=[redacted]"} {
		if !strings.Contains(response.Text, want) {
			t.Fatalf("response text = %q, want %q", response.Text, want)
		}
	}
	if strings.Contains(response.Text, "configured-model") || strings.Contains(response.Text, "hf_secret") {
		t.Fatalf("response text leaked configured fallback values: %q", response.Text)
	}
}
