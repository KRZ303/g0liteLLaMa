package server

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/runtimeconfig"
)

func TestReportBackendsUsesCompleteLiveProbeEvidence(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "backends.json")
	candidate := "litert-test"
	generation := filepath.ToSlash(filepath.Join(".generations", candidate, "generation-test"))
	generationRoot := filepath.Join(root, "litert-runtimes", filepath.FromSlash(generation))
	executable := filepath.Join(generationRoot, "bin", "litert-lm")
	model := filepath.Join(root, "model.litertlm")
	receipt := filepath.Join(generationRoot, ".complete.json")
	engine := filepath.Join(generationRoot, "tool", "litert-lm", "lib", "python3.13", "site-packages", "litert_lm", "engine.py")
	compatibility := filepath.Join(generationRoot, ".g0litellama-litert-v015-compat.json")
	runtimeBytes, modelBytes := []byte("runtime"), []byte("model")
	for name, contents := range map[string][]byte{
		executable: runtimeBytes, model: modelBytes, receipt: []byte("receipt"),
		engine: []byte("patched engine"), compatibility: []byte("compatibility receipt"),
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, contents, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	selection := fmt.Sprintf(`{"schemaVersion":1,"candidate":%q,"generation":%q}`, candidate, generation)
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte(selection), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeSum, modelSum := sha256.Sum256(runtimeBytes), sha256.Sum256(modelBytes)
	fileIdentity := func(name string) runtimeconfig.FileIdentity {
		contents, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return runtimeconfig.FileIdentity{Path: name, SHA256: fmt.Sprintf("%x", sha256.Sum256(contents))}
	}
	err := runtimeconfig.SetAuthoritativeBackendResult(path, "litert", "gpu", runtimeconfig.BackendResult{
		Working: true, Command: "litert-lm run runtime-model --backend=gpu --prompt=ok",
		Model: model, ModelID: "runtime-model", ModelSHA256: fmt.Sprintf("%x", modelSum),
		RuntimeExecutable: executable, RuntimeSHA256: fmt.Sprintf("%x", runtimeSum),
		Protocol: "litert-run-v1", Tested: time.Now().UTC().Format(time.RFC3339), Output: "generated token",
		Modalities: []string{"text"},
		ManagedRuntime: &runtimeconfig.ManagedRuntimeIdentity{
			Candidate: candidate, Generation: generation,
			GenerationReceipt: fileIdentity(receipt), PatchedEngine: fileIdentity(engine), CompatibilityReceipt: fileIdentity(compatibility),
			RuntimeVersion: "0.15.0", APIVersion: "0.15.0", BuilderVersion: "0.15.0",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	backends := ReportBackends(status)

	foundGPU := false
	for _, backend := range backends {
		if backend.Backend == "gpu" && backend.State == "available" {
			foundGPU = true
		}
	}
	if !foundGPU {
		t.Fatalf("backend evidence = %#v, want gpu available from live model probe", backends)
	}
}

func TestRunLiteRTMultimodalDoesNotFallBackToPATH(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := RunLiteRTMultimodal(context.Background(), LiteRTMultimodalConfig{}, MultimodalRunRequest{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "selected managed LiteRT executable is unavailable") {
		t.Fatalf("error = %v", err)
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
