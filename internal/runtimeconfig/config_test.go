package runtimeconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestLoadMissingConfigKeepsBackendsVisible(t *testing.T) {
	t.Parallel()

	status, err := Load(filepath.Join(t.TempDir(), "backends.json"))
	if err != nil {
		t.Fatalf("load missing config: %v", err)
	}

	if status.Configured() {
		t.Fatal("missing config should not be marked configured")
	}
	for _, backend := range []string{"cpu", "gpu", "npu"} {
		if !status.Visible("litert", backend) {
			t.Fatalf("litert/%s hidden without config", backend)
		}
	}
}

func TestLoadRuntimeBackendResults(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "backends.json")
	contents := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "cpu": {"working": true},
      "npu": {"working": false}
    },
    "llamacpp": {
      "cpu": {"working": true},
      "cuda13": {"working": false}
    }
  }
}`
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	status, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	if !status.Configured() {
		t.Fatal("existing config should be marked configured")
	}
	if !status.Visible("litert", "cpu") {
		t.Fatal("working litert cpu backend should remain visible")
	}
	if status.Visible("litert", "npu") {
		t.Fatal("not-working litert npu backend should be hidden")
	}
	if status.Visible("llamacpp", "cuda13") {
		t.Fatal("not-working llama cuda13 backend should be hidden")
	}
	if !status.Visible("llamacpp", "openvino") {
		t.Fatal("unmentioned llama backend should remain visible")
	}
}

func TestWorkingBackendsEnumeratesConfiguredWorkingCombos(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "backends.json")
	contents := `{
  "version": 1,
  "runtimes": {
    " LiteRT ": {
      " GPU ": {
        "working": true,
        "command": "litert-lm run gemma4-e2b --backend=gpu",
        "model": "models/litert/main/gemma-4-E2B-it.litertlm",
        "testedAt": "2026-06-20T10:00:00Z",
        "output": "ok"
      },
      "npu": {"working": false}
    },
    "llamacpp": {
      "cuda13": {"working": false},
      "cpu": {
        "working": true,
        "command": "llama-server -m model.gguf",
        "model": "models/llamacpp/main/model.gguf"
      }
    }
  }
}`
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	status, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	combos := status.WorkingBackends()
	if len(combos) != 2 {
		t.Fatalf("working combos = %#v, want two entries", combos)
	}
	if combos[0].Runtime != "litert" || combos[0].Backend != "gpu" {
		t.Fatalf("first combo = %#v, want normalized litert/gpu", combos[0])
	}
	if combos[0].Result.Model != "models/litert/main/gemma-4-E2B-it.litertlm" {
		t.Fatalf("first combo model = %q, want preserved model", combos[0].Result.Model)
	}
	if combos[1].Runtime != "llamacpp" || combos[1].Backend != "cpu" {
		t.Fatalf("second combo = %#v, want normalized llamacpp/cpu", combos[1])
	}
}

func TestDefaultPathUsesRuntimeConfigDirectory(t *testing.T) {
	t.Parallel()

	got := DefaultPath("/repo")
	want := filepath.Join("/repo", "runtime-config", "backends.json")
	if got != want {
		t.Fatalf("default path = %q, want %q", got, want)
	}
}

func TestSetBackendWorkingCreatesAndPreservesBackendResults(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config", "backends.json")
	if err := SetBackendWorking(path, "llamacpp", "cuda13", false); err != nil {
		t.Fatalf("set missing backend config: %v", err)
	}

	status, err := Load(path)
	if err != nil {
		t.Fatalf("load created config: %v", err)
	}
	if status.Visible("llamacpp", "cuda13") {
		t.Fatal("created config should hide disabled llama cuda13 backend")
	}

	contents := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "gpu": {
        "working": true,
        "command": "litert-lm serve --backend gpu",
        "model": "models/litert/main/gemma.litertlm",
        "testedAt": "2026-06-20T10:00:00Z",
        "output": "probe ok"
      }
    }
  }
}`
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write existing config: %v", err)
	}

	if err := SetBackendWorking(path, " LiteRT ", " GPU ", false); err != nil {
		t.Fatalf("set existing backend config: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	var decoded fileConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode updated config: %v", err)
	}
	result := decoded.Runtimes["litert"]["gpu"]
	if result.Working {
		t.Fatal("updated backend should be disabled")
	}
	if result.Command != "litert-lm serve --backend gpu" {
		t.Fatalf("command = %q, want preserved command", result.Command)
	}
	if result.Model != "models/litert/main/gemma.litertlm" {
		t.Fatalf("model = %q, want preserved model", result.Model)
	}
	if result.Tested != "2026-06-20T10:00:00Z" {
		t.Fatalf("testedAt = %q, want preserved testedAt", result.Tested)
	}
	if result.Output != "probe ok" {
		t.Fatalf("output = %q, want preserved output", result.Output)
	}
}

func TestSetBackendWorkingSerializesConcurrentUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backends.json")

	const updates = 64
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, updates)
	for i := 0; i < updates; i++ {
		backend := "backend-" + strconv.Itoa(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- SetBackendWorking(path, "litert", backend, true)
		}()
	}

	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("set backend working: %v", err)
		}
	}

	status, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	for i := 0; i < updates; i++ {
		backend := "backend-" + strconv.Itoa(i)
		if !status.Visible("litert", backend) {
			t.Fatalf("%s missing or not working after concurrent updates", backend)
		}
		if _, ok := status.Result("litert", backend); !ok {
			t.Fatalf("%s missing after concurrent updates", backend)
		}
	}
}

func TestSetBackendWorkingPreservesInvalidConfig(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "backends.json")
	contents := []byte(`{"version": 1,`)
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}

	err := SetBackendWorking(path, "litert", "cpu", true)
	if err == nil {
		t.Fatal("set invalid backend config should fail")
	}
	if !strings.Contains(err.Error(), "decode backend config") {
		t.Fatalf("error = %q, want decode context", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("read invalid config: %v", readErr)
	}
	if string(got) != string(contents) {
		t.Fatalf("invalid config changed to %q", got)
	}
}
