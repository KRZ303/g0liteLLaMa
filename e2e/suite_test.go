package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"g0litellama/internal/catalog"
)

func TestPlanRuntimeBackendCombosPrefersAcceleratorsOverCPU(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "runtime-config", "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "cpu": {"working": true},
      "gpu": {"working": true}
    },
    "llamacpp": {
      "cpu": {"working": true},
      "metal": {"working": true}
    }
  }
}`
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{RepoRoot: repoRoot, BackendConfigPath: configPath})
	if err != nil {
		t.Fatal(err)
	}
	for _, combo := range plan.Combos {
		if combo.ConfigBackend == "cpu" {
			t.Fatalf("plan includes CPU despite working accelerator: %#v", plan.Combos)
		}
	}
	want := []string{"litert/gpu/main", "llamacpp/metal/embedding", "llamacpp/metal/main", "llamacpp/metal/reranking"}
	if len(plan.Combos) != len(want) {
		t.Fatalf("combo count = %d, want %d: %#v", len(plan.Combos), len(want), plan.Combos)
	}
	for index, combo := range plan.Combos {
		if combo.Name() != want[index] {
			t.Fatalf("combo %d = %q, want %q", index, combo.Name(), want[index])
		}
	}
}

func TestPlanRuntimeBackendCombosReportsMissingConfigSkip(t *testing.T) {
	t.Parallel()

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          t.TempDir(),
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}
	if plan.ReadyCount() != 0 {
		t.Fatalf("ready combo count = %d, want 0", plan.ReadyCount())
	}
	if !strings.Contains(plan.SkipReason(), "backend config not found") {
		t.Fatalf("skip reason = %q, want missing backend config detail", plan.SkipReason())
	}
}

func TestPlanRuntimeBackendCombosEnumeratesWorkingCombosWithSkipReasons(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "native", "runtime-config", "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "cpu": {"working": true},
      "gpu": {"working": false}
    },
    "llamacpp": {
      "cuda13": {"working": true}
    }
  }
}`
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatalf("create config directory: %v", err)
	}
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          repoRoot,
		BackendConfigPath: configPath,
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}

	if len(plan.Combos) != 4 {
		t.Fatalf("plan combos = %#v, want four working combos", plan.Combos)
	}
	if got := plan.Combos[0].Name(); got != "litert/cpu/main" {
		t.Fatalf("first combo name = %q", got)
	}
	if !strings.Contains(plan.Combos[0].SkipReason, "missing model") {
		t.Fatalf("litert skip reason = %q, want missing model detail", plan.Combos[0].SkipReason)
	}
	if got := plan.Combos[1].Name(); got != "llamacpp/cuda13/embedding" {
		t.Fatalf("second combo name = %q", got)
	}
	if plan.Combos[1].SkipReason == "" {
		t.Fatal("llama embedding combo should report a missing prerequisite")
	}
	if got := plan.Combos[2].Name(); got != "llamacpp/cuda13/main" {
		t.Fatalf("third combo name = %q", got)
	}
	if got := plan.Combos[3].Name(); got != "llamacpp/cuda13/reranking" {
		t.Fatalf("fourth combo name = %q", got)
	}
	if plan.ReadyCount() != 0 {
		t.Fatalf("ready combo count = %d, want 0", plan.ReadyCount())
	}
}

func TestPlanRuntimeBackendCombosMarksReadyComboWhenPrerequisitesExist(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "native", "runtime-config", "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "cpu": {"working": true}
    }
  }
}`
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatalf("create config directory: %v", err)
	}
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	modelPath := filepath.Join(repoRoot, "models", "litert", "main", "gemma-4-E2B-it.litertlm")
	if err := os.MkdirAll(filepath.Dir(modelPath), 0o755); err != nil {
		t.Fatalf("create model directory: %v", err)
	}
	if err := os.WriteFile(modelPath, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write model: %v", err)
	}
	modelCatalog := catalog.NewDefault(
		filepath.Join(repoRoot, "models"),
		catalog.WithEntrySHA256("gemma4-litert", "1eec943f3fbf69947176e7c711415ad88a08184169f72cd31dca0ab071e14939"),
	)
	executable := filepath.Join(t.TempDir(), "litert-lm")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          repoRoot,
		BackendConfigPath: configPath,
		ModelCatalog:      modelCatalog,
		LiteRTExecutable:  executable,
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}
	if plan.ReadyCount() != 1 {
		t.Fatalf("ready combo count = %d, want 1", plan.ReadyCount())
	}
	if plan.Combos[0].SkipReason != "" {
		t.Fatalf("ready combo skip reason = %q, want empty", plan.Combos[0].SkipReason)
	}
	if plan.Combos[0].Executable != executable {
		t.Fatalf("combo executable = %q, want %q", plan.Combos[0].Executable, executable)
	}
}

func TestPlanRuntimeBackendCombosPrefersConfiguredModel(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configuredModelRelative := filepath.Join("custom", "configured.litertlm")
	configuredModel := filepath.Join(repoRoot, configuredModelRelative)
	if err := os.MkdirAll(filepath.Dir(configuredModel), 0o755); err != nil {
		t.Fatalf("create configured model directory: %v", err)
	}
	if err := os.WriteFile(configuredModel, []byte("configured model"), 0o644); err != nil {
		t.Fatalf("write configured model: %v", err)
	}
	catalogModel := filepath.Join(repoRoot, "models", "litert", "main", "gemma-4-E2B-it.litertlm")
	if err := os.MkdirAll(filepath.Dir(catalogModel), 0o755); err != nil {
		t.Fatalf("create catalog model directory: %v", err)
	}
	if err := os.WriteFile(catalogModel, []byte("catalog model"), 0o644); err != nil {
		t.Fatalf("write catalog model: %v", err)
	}

	configPath := filepath.Join(repoRoot, "native", "runtime-config", "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "cpu": {"working": true, "model": "` + filepath.ToSlash(configuredModelRelative) + `"}
    }
  }
}`
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatalf("create config directory: %v", err)
	}
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	executable := filepath.Join(t.TempDir(), "litert-lm")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          repoRoot,
		BackendConfigPath: configPath,
		LiteRTExecutable:  executable,
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}
	if plan.ReadyCount() != 1 {
		t.Fatalf("ready combo count = %d, want 1", plan.ReadyCount())
	}
	if got := plan.Combos[0].ModelPath; got != configuredModel {
		t.Fatalf("combo model path = %q, want configured model %q", got, configuredModel)
	}
	if plan.Combos[0].ModelID == "" {
		t.Fatal("configured model combo should keep a non-empty model id")
	}
}

func TestRuntimeBackendCommandDisablesLlamaReasoning(t *testing.T) {
	t.Parallel()

	command := runtimeBackendCommand(RuntimeBackendCombo{
		Runtime:       "llamacpp",
		ConfigBackend: "metal",
		RunnerBackend: "metal",
		Role:          "main",
		ModelID:       "qwen35-08b-gguf",
		ModelPath:     "/models/qwen.gguf",
		Executable:    "/bin/llama-server",
	}, "127.0.0.1", 9482)

	if !stringSliceContainsSequence(command, "--reasoning", "off") {
		t.Fatalf("command = %#v, want --reasoning off", command)
	}
	if !stringSliceContainsSequence(command, "--n-gpu-layers", "999") {
		t.Fatalf("command = %#v, want metal GPU offload", command)
	}
}

func TestLiteRTBackendProbeCommandUsesSelectedBackendAndSixteenKContext(t *testing.T) {
	t.Parallel()

	command := liteRTBackendProbeCommand(context.Background(), RuntimeBackendCombo{
		Runtime:       "litert",
		ConfigBackend: "gpu",
		ModelID:       "gemma4-litert",
		Executable:    "/bin/litert-lm",
	})

	if !stringSliceContainsSequence(command.Args, "run", "gemma4-litert", "--backend=gpu", "--max-num-tokens=16384") {
		t.Fatalf("command = %#v, want selected GPU backend and 16384-token context", command.Args)
	}
}

func TestRuntimeChatRequestDisablesThinking(t *testing.T) {
	t.Parallel()

	var payload map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"OK"}}]}`)
	}))
	t.Cleanup(upstream.Close)

	if _, err := postChatCompletion(context.Background(), upstream.URL, "gemma4-litert"); err != nil {
		t.Fatal(err)
	}
	if payload["thinking"] != false {
		t.Fatalf("thinking = %#v, want false", payload["thinking"])
	}
	kwargs, ok := payload["chat_template_kwargs"].(map[string]any)
	if !ok || kwargs["enable_thinking"] != false {
		t.Fatalf("chat_template_kwargs = %#v, want enable_thinking false", payload["chat_template_kwargs"])
	}
}

func TestRuntimeBackendCommandAddsRoleFlags(t *testing.T) {
	t.Parallel()

	embedding := runtimeBackendCommand(RuntimeBackendCombo{
		Runtime: "llamacpp", Role: "embedding", ModelID: "embedding", ModelPath: "/models/embedding.gguf", Executable: "/bin/llama-server",
	}, "127.0.0.1", 9482)
	if !stringSliceContainsSequence(embedding, "--embedding", "--pooling", "last") {
		t.Fatalf("embedding command = %#v, want embedding pooling last", embedding)
	}

	reranking := runtimeBackendCommand(RuntimeBackendCombo{
		Runtime: "llamacpp", Role: "reranking", ModelID: "reranker", ModelPath: "/models/reranker.gguf", Executable: "/bin/llama-server",
	}, "127.0.0.1", 9483)
	if !stringSliceContainsSequence(reranking, "--embedding", "--pooling", "rank", "--reranking") {
		t.Fatalf("reranking command = %#v, want reranking flags", reranking)
	}
}

func stringSliceContainsSequence(values []string, want ...string) bool {
	if len(want) == 0 || len(values) < len(want) {
		return false
	}
	for index := 0; index <= len(values)-len(want); index++ {
		matches := true
		for offset := range want {
			if values[index+offset] != want[offset] {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}
