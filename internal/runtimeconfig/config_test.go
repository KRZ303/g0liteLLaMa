package runtimeconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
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
	  "cpu": {
		"working": true,
		"command": "litert-lm run gemma4 --backend=cpu --prompt=ok",
		"model": "gemma.litertlm",
		"testedAt": "2026-08-08T10:00:00Z",
		"output": "generated token"
	  },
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
	if status.Visible("litert", "cpu") {
		t.Fatal("unsealed litert cpu diagnostic should not become visible")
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
	path := filepath.Join(t.TempDir(), "backends.json")
	result := authoritativeTestResult(t, filepath.Dir(path), "gemma-4")
	if err := SetAuthoritativeBackendResult(path, " LiteRT ", " GPU ", result); err != nil {
		t.Fatalf("write authoritative evidence: %v", err)
	}
	if err := SetBackendResult(path, "llamacpp", "metal", BackendResult{Working: true, Output: "loaded Metal backend"}); err != nil {
		t.Fatalf("write llama diagnostic: %v", err)
	}

	status, err := Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	combos := status.WorkingBackends()
	if len(combos) != 2 {
		t.Fatalf("working combos = %#v, want sealed LiteRT and diagnostic llama entries", combos)
	}
	if combos[0].Runtime != "litert" || combos[0].Backend != "gpu" {
		t.Fatalf("first combo = %#v, want normalized litert/gpu", combos[0])
	}
	if combos[0].Result.Model != result.Model {
		t.Fatalf("first combo model = %q, want preserved model", combos[0].Result.Model)
	}
}

func TestDigestRegularFileCachesAndDetectsReplacement(t *testing.T) {
	regularFileDigestCache.reset()
	t.Cleanup(regularFileDigestCache.reset)
	root := t.TempDir()
	path := filepath.Join(root, "model.litertlm")
	modified := time.Now().Add(-time.Hour).Round(time.Second)
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	first, err := digestRegularFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := digestRegularFile(path); err != nil || second != first || regularFileDigestCache.len() != 1 {
		t.Fatalf("cached digest = %q, %v; cache size=%d", second, err, regularFileDigestCache.len())
	}
	replacement := filepath.Join(root, "replacement")
	if err := os.WriteFile(replacement, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, modified, modified); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	replaced, err := digestRegularFile(path)
	if err != nil || replaced == first {
		t.Fatalf("replacement digest = %q, %v; want changed", replaced, err)
	}
	for index := 0; index < maxDigestCacheEntries+8; index++ {
		candidate := filepath.Join(root, strconv.Itoa(index))
		if err := os.WriteFile(candidate, []byte(strconv.Itoa(index)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := digestRegularFile(candidate); err != nil {
			t.Fatal(err)
		}
	}
	if regularFileDigestCache.len() > maxDigestCacheEntries {
		t.Fatalf("digest cache size = %d, want <= %d", regularFileDigestCache.len(), maxDigestCacheEntries)
	}
}

func authoritativeTestResult(t *testing.T, root, modelContents string) BackendResult {
	t.Helper()
	candidate := "litert-test"
	generation := filepath.ToSlash(filepath.Join(".generations", candidate, "generation-test"))
	generationRoot := filepath.Join(root, "litert-runtimes", filepath.FromSlash(generation))
	executable := filepath.Join(generationRoot, "bin", platformLiteRTExecutableName())
	model := filepath.Join(root, "model.litertlm")
	receipt := filepath.Join(generationRoot, ".complete.json")
	engine := filepath.Join(generationRoot, "tool", "litert-lm", "lib", "python3.13", "site-packages", "litert_lm", "engine.py")
	compatibility := filepath.Join(generationRoot, ".g0litellama-litert-v015-compat.json")
	for path, contents := range map[string]string{
		executable: "runtime", model: modelContents,
		receipt: `{"schemaVersion":1,"candidate":"litert-test","version":"0.15.0"}`,
		engine:  "patched engine", compatibility: "compatibility receipt",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	selection, err := json.Marshal(map[string]any{"schemaVersion": 1, "candidate": candidate, "generation": generation})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), selection, 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeDigest, err := digestRegularFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	modelDigest, err := digestRegularFile(model)
	if err != nil {
		t.Fatal(err)
	}
	fileIdentity := func(path string) FileIdentity {
		digest, digestErr := digestRegularFile(path)
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		return FileIdentity{Path: path, SHA256: digest}
	}
	return BackendResult{
		Working: true, Command: executable + " run gemma4-e2b --backend=gpu",
		Model: model, ModelID: "gemma4-e2b", ModelSHA256: modelDigest,
		RuntimeExecutable: executable, RuntimeSHA256: runtimeDigest,
		Protocol: "litert-run-v1", Tested: time.Now().UTC().Format(time.RFC3339), Output: "ok",
		Modalities: []string{"text"},
		ManagedRuntime: &ManagedRuntimeIdentity{
			Candidate: candidate, Generation: generation,
			GenerationReceipt: fileIdentity(receipt), PatchedEngine: fileIdentity(engine), CompatibilityReceipt: fileIdentity(compatibility),
			RuntimeVersion: "0.15.0", APIVersion: "0.15.0", BuilderVersion: "0.15.0",
		},
	}
}

func TestAuthoritativeEvidenceRequiresManagedRuntimeIdentity(t *testing.T) {
	root := t.TempDir()
	result := authoritativeTestResult(t, root, "model")
	result.ManagedRuntime = nil
	if err := SetAuthoritativeBackendResult(filepath.Join(root, "backends.json"), "litert", "cpu", result); err == nil {
		t.Fatal("authoritative evidence without an immutable managed runtime identity succeeded")
	}
}

func TestAuthoritativeEvidenceAcceptsSelectedExecutableSymlinkTarget(t *testing.T) {
	root := t.TempDir()
	result := authoritativeTestResult(t, root, "model")
	generationRoot := filepath.Dir(filepath.Dir(result.RuntimeExecutable))
	toolExecutable := filepath.Join(generationRoot, "tool", "litert-lm", "bin", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(toolExecutable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(result.RuntimeExecutable, toolExecutable); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "tool", "litert-lm", "bin", "litert-lm"), result.RuntimeExecutable); err != nil {
		t.Fatal(err)
	}
	result.RuntimeExecutable = toolExecutable
	result.Command = toolExecutable + " run gemma4-e2b --backend=cpu"
	runtimeDigest, err := digestRegularFile(toolExecutable)
	if err != nil {
		t.Fatal(err)
	}
	result.RuntimeSHA256 = runtimeDigest
	if err := SetAuthoritativeBackendResult(filepath.Join(root, "backends.json"), "litert", "cpu", result); err != nil {
		t.Fatalf("authoritative evidence rejected selected executable symlink target: %v", err)
	}
}

func TestAuthoritativeEvidenceRejectsDriftedPlatformExecutable(t *testing.T) {
	root := t.TempDir()
	result := authoritativeTestResult(t, root, "model")
	generationRoot := filepath.Dir(filepath.Dir(result.RuntimeExecutable))
	oldExecutable := filepath.Join(generationRoot, "tool", "old", "litert-lm")
	newExecutable := filepath.Join(generationRoot, "tool", "new", "litert-lm")
	for _, path := range []string{oldExecutable, newExecutable} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(result.RuntimeExecutable, oldExecutable); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newExecutable, []byte("new runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(newExecutable, result.RuntimeExecutable); err != nil {
		t.Fatal(err)
	}
	alternateName := "litert-lm.exe"
	if runtime.GOOS == "windows" {
		alternateName = "litert-lm"
	}
	if err := os.Symlink(oldExecutable, filepath.Join(generationRoot, "bin", alternateName)); err != nil {
		t.Fatal(err)
	}
	result.RuntimeExecutable = oldExecutable
	result.Command = oldExecutable + " run gemma4-e2b --backend=cpu"
	if err := SetAuthoritativeBackendResult(filepath.Join(root, "backends.json"), "litert", "cpu", result); err == nil {
		t.Fatal("authoritative evidence accepted an alternate wrapper after the platform wrapper drifted")
	}
}

func platformLiteRTExecutableName() string {
	if runtime.GOOS == "windows" {
		return "litert-lm.exe"
	}
	return "litert-lm"
}

func TestAuthoritativeEvidenceRejectsForgedOrMismatchedRecords(t *testing.T) {
	basePath := filepath.Join(t.TempDir(), "backends.json")
	if err := SetAuthoritativeBackendResult(basePath, "litert", "cpu", authoritativeTestResult(t, filepath.Dir(basePath), "exact")); err != nil {
		t.Fatal(err)
	}
	baseConfig, err := readFileConfig(basePath)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(basePath + ".evidence-key")
	if err != nil {
		t.Fatal(err)
	}

	tests := map[string]func(*fileConfig){
		"version only": func(config *fileConfig) {
			result := config.Evidence["litert"]["cpu"]
			result.Command = result.RuntimeExecutable + " --version"
			config.Evidence["litert"]["cpu"] = result
		},
		"runtime mismatch": func(config *fileConfig) {
			result := config.Evidence["litert"]["cpu"]
			result.RuntimeExecutable = "/other/litert-lm"
			config.Evidence["litert"]["cpu"] = result
		},
		"model mismatch": func(config *fileConfig) {
			result := config.Evidence["litert"]["cpu"]
			result.Model = "/models/other.litertlm"
			config.Evidence["litert"]["cpu"] = result
		},
		"backend mismatch": func(config *fileConfig) {
			config.Evidence["litert"]["gpu"] = config.Evidence["litert"]["cpu"]
			delete(config.Evidence["litert"], "cpu")
		},
		"edited diagnostic": func(config *fileConfig) {
			config.Evidence = nil
			result := config.Runtimes["litert"]["cpu"]
			result.Command = result.RuntimeExecutable + " run edited --backend=cpu"
			config.Runtimes["litert"]["cpu"] = result
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "backends.json")
			config := baseConfig
			config.Runtimes = normalizedRuntimeResults(baseConfig.Runtimes)
			config.Evidence = normalizedRuntimeResults(baseConfig.Evidence)
			mutate(&config)
			data, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path+".evidence-key", key, 0o600); err != nil {
				t.Fatal(err)
			}
			status, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := status.WorkingBackends(); len(got) != 0 {
				t.Fatalf("forged evidence accepted: %#v", got)
			}
		})
	}
}

func TestAuthoritativeEvidenceSurvivesRestartThenExpiresOrRejectsTamper(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "backends.json")
	tested := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	result := authoritativeTestResult(t, root, "model")
	result.Tested = tested.Format(time.RFC3339)
	if err := SetAuthoritativeBackendResult(path, "litert", "gpu", result); err != nil {
		t.Fatal(err)
	}
	for restart := 0; restart < 2; restart++ {
		status, err := loadAt(path, tested.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := status.AuthoritativeResult("litert", "gpu"); !ok {
			t.Fatalf("fresh evidence missing after restart %d", restart)
		}
	}
	stale, err := loadAt(path, tested.Add(AuthoritativeEvidenceTTL+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := stale.AuthoritativeResult("litert", "gpu"); ok {
		t.Fatal("expired evidence remained authoritative")
	}
	if err := os.WriteFile(result.Model, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	tampered, err := loadAt(path, tested.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tampered.AuthoritativeResult("litert", "gpu"); ok {
		t.Fatal("tampered model digest remained authoritative")
	}
}

func TestAuthoritativeEvidenceInvalidatesManagedRuntimeChanges(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*testing.T, string, string, BackendResult)
	}{
		{name: "selection switch", mutate: func(t *testing.T, root, _ string, _ BackendResult) {
			selection, err := json.Marshal(map[string]any{
				"schemaVersion": 1,
				"candidate":     "litert-other",
				"generation":    ".generations/litert-other/generation-other",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), selection, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "generation receipt tamper", mutate: func(t *testing.T, _, _ string, result BackendResult) {
			if err := os.WriteFile(result.ManagedRuntime.GenerationReceipt.Path, []byte("tampered generation receipt"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "patched engine tamper", mutate: func(t *testing.T, _, _ string, result BackendResult) {
			if err := os.WriteFile(result.ManagedRuntime.PatchedEngine.Path, []byte("tampered engine"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "compatibility receipt tamper", mutate: func(t *testing.T, _, _ string, result BackendResult) {
			if err := os.WriteFile(result.ManagedRuntime.CompatibilityReceipt.Path, []byte("tampered compatibility receipt"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "component version mismatch", mutate: func(t *testing.T, _, path string, _ BackendResult) {
			config, err := readFileConfig(path)
			if err != nil {
				t.Fatal(err)
			}
			key, err := os.ReadFile(path + ".evidence-key")
			if err != nil {
				t.Fatal(err)
			}
			sealed := config.Evidence["litert"]["gpu"]
			sealed.ManagedRuntime.RuntimeVersion = "0.14.0"
			sealed.Signature = signEvidence(key, "litert", "gpu", sealed)
			config.Evidence["litert"]["gpu"] = sealed
			data, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			regularFileDigestCache.reset()
			root := t.TempDir()
			path := filepath.Join(root, "backends.json")
			result := authoritativeTestResult(t, root, "model")
			if err := SetAuthoritativeBackendResult(path, "litert", "gpu", result); err != nil {
				t.Fatal(err)
			}
			test.mutate(t, root, path, result)
			status, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := status.AuthoritativeResult("litert", "gpu"); ok {
				t.Fatal("changed managed runtime remained authoritative")
			}
		})
	}
}

func TestFailedAuthoritativeResultClearsPriorEvidence(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "backends.json")
	result := authoritativeTestResult(t, root, "model")
	if err := SetAuthoritativeBackendResult(path, "litert", "cpu", result); err != nil {
		t.Fatal(err)
	}
	result.Working = false
	result.Output = "inference failed"
	if err := SetAuthoritativeBackendResult(path, "litert", "cpu", result); err != nil {
		t.Fatal(err)
	}
	status, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := status.AuthoritativeResult("litert", "cpu"); ok {
		t.Fatal("failed authoritative probe left capability evidence")
	}
	diagnostic, ok := status.Result("litert", "cpu")
	if !ok || diagnostic.Working || diagnostic.Output != "inference failed" {
		t.Fatalf("failed diagnostic = %#v ok=%v", diagnostic, ok)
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
		if result, ok := status.Result("litert", backend); !ok || !result.Working {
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

func TestBackendOverrideCASPreservesProbeEvidence(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "backends.json")
	probe := BackendResult{Working: false, Command: "llama-server --version", Tested: "2026-07-23T10:00:00Z", Output: "missing driver"}
	if err := SetBackendResult(path, "llamacpp", "cuda13", probe); err != nil {
		t.Fatal(err)
	}
	enabled := true
	revision, err := SetBackendOverride(path, "llamacpp", "cuda13", &enabled, 0)
	if err != nil || revision != 1 {
		t.Fatalf("override revision=%d err=%v", revision, err)
	}
	status, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Visible("llamacpp", "cuda13") {
		t.Fatal("manual enable should affect launch visibility")
	}
	if got, ok := status.Result("llamacpp", "cuda13"); !ok || !reflect.DeepEqual(got, probe) {
		t.Fatalf("probe changed: %#v", got)
	}
	if _, err := SetBackendOverride(path, "llamacpp", "cuda13", nil, 0); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale write err=%v", err)
	}
	if revision, err = SetBackendOverride(path, "llamacpp", "cuda13", nil, 1); err != nil || revision != 2 {
		t.Fatalf("clear revision=%d err=%v", revision, err)
	}
}

func TestBackendOverrideRejectsUnknownAndSerializesCAS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backends.json")
	value := false
	if _, err := SetBackendOverride(path, "unknown", "cpu", &value, 0); err == nil {
		t.Fatal("unknown pair accepted")
	}
	results := make(chan error, 2)
	for _, backend := range []string{"cpu", "gpu"} {
		go func() { _, err := SetBackendOverride(path, "litert", backend, &value, 0); results <- err }()
	}
	var successes, conflicts int
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else if errors.Is(err, ErrRevisionConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
	}
}

func TestAtomicWriterFailureLeavesTargetAndCleansTemporaryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "backends.json")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(target, []byte("replacement"), 0o644); err == nil {
		t.Fatal("rename over directory should fail")
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		t.Fatalf("target changed: info=%v err=%v", info, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "backends.json" {
		t.Fatalf("temporary file leaked: %#v", entries)
	}
}
