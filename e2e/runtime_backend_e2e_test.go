package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/supervisor"
)

func TestRealRuntimeBackendCombosAreResponsive(t *testing.T) {
	options := SuiteOptionsFromEnvironment()
	force := options.ForceReal

	plan, err := PlanRuntimeBackendCombos(options)
	if err != nil {
		t.Fatalf("plan runtime/backend combos: %v", err)
	}
	t.Logf("backend config: %s", plan.ConfigPath)

	if len(plan.Combos) == 0 {
		if force {
			t.Fatalf("no runtime/backend combos to test: %s", plan.SkipReason())
		}
		t.Skip(plan.SkipReason())
	}

	for _, combo := range plan.Combos {
		t.Logf("combo %s: model=%s executable=%s skip=%s", combo.Name(), combo.ModelPath, combo.Executable, combo.SkipReason)
	}

	readyCount := 0
	for _, combo := range plan.Combos {
		combo := combo
		t.Run(combo.Name(), func(t *testing.T) {
			if combo.SkipReason != "" {
				if force {
					t.Fatalf("combo prerequisites missing: %s", combo.SkipReason)
				}
				t.Skip(combo.SkipReason)
			}
			readyCount++

			ctx, cancel := context.WithTimeout(context.Background(), RuntimeBackendE2ETimeout())
			defer cancel()

			result, err := RunRuntimeBackendCombo(ctx, combo)
			if err != nil {
				t.Fatalf("run responsive combo: %v", err)
			}
			t.Logf(
				"combo %s responded through %s with runner %s: %q",
				combo.Name(),
				result.Endpoint,
				result.RunnerID,
				result.ResponseText,
			)
			receipt, err := json.Marshal(result.Receipt)
			if err != nil {
				t.Fatalf("encode runtime receipt: %v", err)
			}
			t.Logf("receipt=%s", receipt)
		})
	}

	if readyCount == 0 {
		if force {
			t.Fatalf("no runnable runtime/backend combos: %s", plan.SkipReason())
		}
		t.Skip(plan.SkipReason())
	}
}

func TestRealLiteRTCPUThreadsAndNPUDisposition(t *testing.T) {
	options := SuiteOptionsFromEnvironment()
	plan, err := PlanRuntimeBackendCombos(options)
	if err != nil {
		t.Fatalf("plan runtime/backend combos: %v", err)
	}
	var selected *RuntimeBackendCombo
	var npu *RuntimeBackendCombo
	for index := range plan.Combos {
		combo := &plan.Combos[index]
		if combo.Runtime != "litert" || (combo.Role != "" && combo.Role != "main") || combo.SkipReason != "" {
			continue
		}
		if selected == nil {
			selected = combo
		}
		if combo.RunnerBackend == "npu" {
			npu = combo
		}
	}
	if selected == nil {
		if options.ForceReal {
			t.Fatalf("no runnable LiteRT main combo: %s", plan.SkipReason())
		}
		t.Skip("no runnable LiteRT main combo")
	}

	t.Run("cpu-six-threads", func(t *testing.T) {
		combo := *selected
		combo.ConfigBackend = "cpu"
		combo.RunnerBackend = "cpu"
		ctx, cancel := context.WithTimeout(context.Background(), RuntimeBackendE2ETimeout())
		defer cancel()
		result, err := RunRuntimeBackendCombo(ctx, combo)
		if err != nil {
			t.Fatalf("run CPU combo: %v", err)
		}
		cache := result.Receipt.Cache
		if result.Receipt.RepositoryRevision == "" || result.Receipt.RepositoryRevision != combo.RepositoryRevision {
			t.Fatalf("CPU repository revision = %q, want %q", result.Receipt.RepositoryRevision, combo.RepositoryRevision)
		}
		if cache == nil || cache.Initial.Backend != "cpu" || cache.Initial.CPUThreadCount != 6 ||
			cache.Restart.Backend != "cpu" || cache.Restart.CPUThreadCount != 6 {
			t.Fatalf("CPU option receipt = %#v", cache)
		}
		assertRuntimeBackendCacheSecurityReceipt(t, cache.Initial)
		assertRuntimeBackendCacheSecurityReceipt(t, cache.Restart)
		encoded, err := json.Marshal(result.Receipt)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("CPU six-thread physical receipt: %s", encoded)
	})

	t.Run("npu-application-or-typed-unavailable", func(t *testing.T) {
		if npu != nil {
			ctx, cancel := context.WithTimeout(context.Background(), RuntimeBackendE2ETimeout())
			defer cancel()
			result, err := RunRuntimeBackendCombo(ctx, *npu)
			if err != nil {
				t.Fatalf("run NPU application combo: %v", err)
			}
			cache := result.Receipt.Cache
			modalities := result.Receipt.Modalities
			probe := result.Receipt.ExternalLiteRTProbe
			if result.Receipt.Backend != "npu" || modalities == nil || modalities.Backend != "npu" ||
				modalities.VisionBackend != "npu" || modalities.AudioBackend != "npu" {
				t.Fatalf("NPU receipt = %#v", result.Receipt)
			}
			if cache == nil || cache.Initial.Backend != "npu" || cache.Initial.VisionBackend != "npu" ||
				cache.Initial.AudioBackend != "npu" || !cache.CleanupRemoved {
				t.Fatalf("NPU cache receipt = %#v", cache)
			}
			assertRuntimeBackendCacheSecurityReceipt(t, cache.Initial)
			assertRuntimeBackendCacheSecurityReceipt(t, cache.Restart)
			if probe == nil || probe.HardwareIdentity == "" || probe.RuntimeDeviceProof == "" {
				t.Fatalf("NPU physical probe receipt = %#v", probe)
			}
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), RuntimeBackendE2ETimeout())
		defer cancel()
		err := withOptionalIsolatedHome(*selected, func() error {
			if err := litert.EnsureModelImported(ctx, selected.Executable, selected.ModelPath, selected.ModelID); err != nil {
				return err
			}
			command := litert.BuildRunCommandContext(ctx, selected.Executable, litert.RunRequest{
				ModelID:      selected.ModelID,
				Backend:      "npu",
				Prompt:       "Reply with exactly " + liteRTBackendProbeSentinel,
				MaxNumTokens: 1024,
				Cache:        "disk",
			})
			output, runErr := command.CombinedOutput()
			message := strings.TrimSpace(string(output))
			if err := validateLiteRTNPUDisposition(message, runtime.GOOS); err != nil {
				return err
			}
			t.Logf("NPU physical disposition (CLI exit=%v): %s", runErr, message)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func assertRuntimeBackendCacheSecurityReceipt(t *testing.T, state RuntimeBackendCacheState) {
	t.Helper()
	if state.OwnerOnlyProtectedACL {
		t.Fatalf("upstream cache receipt must not claim a custom protected ACL: %#v", state)
	}
	if runtime.GOOS == "windows" {
		if state.DirectoryMode != "" {
			t.Fatalf("Windows cache receipt must not claim POSIX permissions: %#v", state)
		}
		return
	}
	if state.DirectoryMode == "" {
		t.Fatalf("upstream cache directory permissions were not recorded: %#v", state)
	}
}

func validateLiteRTNPUDisposition(message, goos string) error {
	lower := strings.ToLower(strings.TrimSpace(message))
	if strings.Contains(lower, "cpuaccelerator") {
		return fmt.Errorf("NPU probe unexpectedly succeeded or fell back: %s", message)
	}
	if strings.EqualFold(strings.TrimSpace(message), liteRTBackendProbeSentinel) {
		return fmt.Errorf("NPU probe returned a success sentinel without physical device evidence on %s", goos)
	}
	if strings.EqualFold(goos, "windows") {
		if strings.Contains(lower, "npu") &&
			(strings.Contains(lower, "unavailable") || strings.Contains(lower, "not available") || strings.Contains(lower, "unsupported") || strings.Contains(lower, "not supported")) {
			return nil
		}
		return fmt.Errorf("Windows NPU probe lacks supported or hardware-unavailable evidence: %s", message)
	}
	if !strings.Contains(lower, "runtimeerror: npu is supported only for intel openvino on windows") ||
		!strings.Contains(lower, "current platform is '"+strings.ToLower(goos)+"'") {
		return fmt.Errorf("NPU failure lacks typed platform-unavailable evidence: %s", message)
	}
	return nil
}

func TestValidateLiteRTNPUDisposition(t *testing.T) {
	message := "RuntimeError: NPU is supported only for Intel OpenVINO on Windows. Current platform is 'darwin'."
	if err := validateLiteRTNPUDisposition(message, "darwin"); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		liteRTBackendProbeSentinel,
		message + " CpuAccelerator",
		"NPU failed",
	} {
		if err := validateLiteRTNPUDisposition(invalid, "darwin"); err == nil {
			t.Fatalf("invalid NPU disposition accepted: %q", invalid)
		}
	}
	if err := validateLiteRTNPUDisposition(liteRTBackendProbeSentinel, "windows"); err == nil {
		t.Fatal("Windows sentinel-only NPU success was accepted")
	}
	if err := validateLiteRTNPUDisposition("RuntimeError: NPU hardware unavailable", "windows"); err != nil {
		t.Fatalf("Windows unavailable NPU disposition: %v", err)
	}
	if err := validateLiteRTNPUDisposition("RuntimeError: NPU inference failed", "windows"); err == nil {
		t.Fatal("generic Windows NPU failure accepted as hardware unavailable")
	}
	if err := validateLiteRTNPUDisposition(liteRTBackendProbeSentinel+" CpuAccelerator", "windows"); err == nil {
		t.Fatal("Windows CPU fallback accepted as NPU support")
	}
}

func TestRuntimeBackendE2ETimeoutDefaultsToPracticalBound(t *testing.T) {
	t.Setenv(timeoutEnv, "")

	if got := RuntimeBackendE2ETimeout(); got != 4*time.Minute {
		t.Fatalf("default runtime/backend E2E timeout = %v, want 4m", got)
	}
}

func TestPrepareRuntimeBackendCacheUsesAbsentDefaultPath(t *testing.T) {
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	combo := RuntimeBackendCombo{
		Runtime:       "litert",
		Role:          "main",
		RunnerBackend: "gpu",
		ModelID:       "test-model",
		ModelPath:     modelPath,
	}
	root, cachePath, settings, err := prepareRuntimeBackendCache(&combo)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if root == "" || !filepath.IsAbs(cachePath) || filepath.Clean(cachePath) != cachePath {
		t.Fatalf("cache root=%q path=%q", root, cachePath)
	}
	if _, err := os.Lstat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("default cache path should start absent: %v", err)
	}
	if settings == nil || settings.Backend != "gpu" || settings.VisionBackend != "gpu" || settings.AudioBackend != "cpu" || settings.MaxNumTokens != 16384 ||
		settings.Cache != "disk" || settings.CachePath != "" || cachePath != filepath.Join(root, "registry", "models", combo.ModelID) {
		t.Fatalf("managed LiteRT settings = %#v", settings)
	}
	resolvedModel, err := filepath.EvalSymlinks(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	if combo.ModelPath != resolvedModel || combo.liteRTRegistryDir != filepath.Join(root, "registry") {
		t.Fatalf("model source or isolated registry changed unexpectedly: %#v", combo)
	}
	entries, err := os.ReadDir(filepath.Dir(modelPath))
	if err != nil || len(entries) != 1 || entries[0].Name() != "model.litertlm" {
		t.Fatalf("cache preparation wrote into the source model directory: %v, %v", entries, err)
	}
	for _, field := range settings.UpstreamDefaults {
		if field == "maxNumTokens" || field == "cache" || field == "visionBackend" || field == "audioBackend" {
			t.Fatalf("required setting %q was left at upstream default", field)
		}
	}
}

func TestPrepareRuntimeBackendCachePinsCPUThreads(t *testing.T) {
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	combo := RuntimeBackendCombo{
		Runtime:       "litert",
		Role:          "main",
		RunnerBackend: "cpu",
		ModelID:       "test-model",
		ModelPath:     modelPath,
	}
	root, _, settings, err := prepareRuntimeBackendCache(&combo)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if settings == nil || settings.Backend != "cpu" || settings.VisionBackend != "cpu" || settings.AudioBackend != "cpu" || settings.CPUThreadCount != 6 {
		t.Fatalf("CPU settings = %#v", settings)
	}
	if slices.Contains(settings.UpstreamDefaults, "cpuThreadCount") {
		t.Fatalf("CPU thread count left at upstream default: %#v", settings.UpstreamDefaults)
	}
}

func TestRuntimeBackendSilentWAV(t *testing.T) {
	wav := runtimeBackendSilentWAV()
	if len(wav) != 44+16000*2 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[36:40]) != "data" {
		t.Fatalf("invalid silent WAV header: length=%d header=%q", len(wav), wav[:44])
	}
}

func TestRuntimeBackendCacheStateRecordsConfigFilesAndReuse(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "custom-cache")
	if err := os.MkdirAll(filepath.Join(cachePath, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cachePath, "model.litertlm_1_5.xnnpack_cache"), []byte("cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cachePath, "nested", "model.litertlm_1_5_mldrift_program_cache.bin"), []byte("state"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "runner.json")
	config, err := json.Marshal(map[string]any{"models": map[string]any{
		"fixture": map[string]any{
			"backend":        "gpu",
			"vision_backend": "gpu",
			"audio_backend":  "cpu",
			"max_num_tokens": 16384,
			"cache":          "disk",
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, config, 0o600); err != nil {
		t.Fatal(err)
	}
	runner := supervisor.RunnerSnapshot{
		ModelID: "fixture",
		Command: []string{"litert-lm", "serve", "--config", configPath},
		LiteRT: &supervisor.LiteRTSettings{
			Backend:       "gpu",
			VisionBackend: "gpu",
			AudioBackend:  "cpu",
			ConfigPath:    configPath,
		},
	}
	state, err := runtimeBackendCacheState(runner, cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if state.ConfigPath != configPath || state.Backend != "gpu" || state.VisionBackend != "gpu" || state.AudioBackend != "cpu" || state.MaxNumTokens != 16384 || state.Mode != "disk" ||
		state.CachePath != cachePath || (runtime.GOOS != "windows" && state.DirectoryMode != "0700") || state.OwnerOnlyProtectedACL || len(state.Files) != 2 {
		t.Fatalf("cache state = %#v", state)
	}
	if state.Files[0] != (RuntimeBackendCacheFile{Path: "model.litertlm_1_5.xnnpack_cache", Size: 5}) ||
		state.Files[1] != (RuntimeBackendCacheFile{Path: "nested/model.litertlm_1_5_mldrift_program_cache.bin", Size: 5}) {
		t.Fatalf("cache files = %#v", state.Files)
	}
	reused, err := requireRuntimeBackendCacheFilesPreserved(state.Files, append([]RuntimeBackendCacheFile(nil), state.Files...))
	if err != nil || len(reused) != 2 || reused[0] != "model.litertlm_1_5.xnnpack_cache" || reused[1] != "nested/model.litertlm_1_5_mldrift_program_cache.bin" {
		t.Fatalf("cache reuse = %v, %v", reused, err)
	}
	grown := append([]RuntimeBackendCacheFile(nil), state.Files...)
	grown[0].Size++
	if _, err := requireRuntimeBackendCacheFilesPreserved(state.Files, grown); err != nil {
		t.Fatalf("grown cache file rejected: %v", err)
	}
	truncated := append([]RuntimeBackendCacheFile(nil), state.Files...)
	truncated[0].Size--
	if _, err := requireRuntimeBackendCacheFilesPreserved(state.Files, truncated); err == nil ||
		!strings.Contains(err.Error(), "truncated") {
		t.Fatalf("truncated cache size error = %v", err)
	}
	if _, err := requireRuntimeBackendCacheFilesPreserved(state.Files, state.Files[1:]); err == nil ||
		!strings.Contains(err.Error(), "disappeared") {
		t.Fatalf("missing cache file error = %v", err)
	}
	runner.Command = []string{"litert-lm", "serve"}
	if _, err := runtimeBackendCacheState(runner, cachePath); err == nil || !strings.Contains(err.Error(), "does not use private config") {
		t.Fatalf("missing private config command error = %v", err)
	}
	runner.Command = []string{"litert-lm", "serve", "--config", configPath}
	wrongConfig := strings.Replace(string(config), "16384", "4096", 1)
	if err := os.WriteFile(configPath, []byte(wrongConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runtimeBackendCacheState(runner, cachePath); err == nil || !strings.Contains(err.Error(), "want 16384") {
		t.Fatalf("wrong max_num_tokens error = %v", err)
	}
	withCacheDir := strings.Replace(string(config), `"cache":"disk"`, `"cache":"disk","cache_dir":""`, 1)
	if err := os.WriteFile(configPath, []byte(withCacheDir), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runtimeBackendCacheState(runner, cachePath); err == nil || !strings.Contains(err.Error(), "must not contain cache_dir") {
		t.Fatalf("patched cache directory accepted: %v", err)
	}
}

func TestRuntimeBackendCacheFilesRequireActualRuntimeCache(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"model.litertlm", "metadata.json"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("not cache data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runtimeBackendCacheFiles(root); err == nil || !strings.Contains(err.Error(), "no non-empty runtime-created data file") {
		t.Fatalf("model or metadata accepted as cache evidence: %v", err)
	}
}

func TestIsolatedLiteRTRegistryRestoresInheritedEnvironment(t *testing.T) {
	t.Setenv("LITERT_LM_DIR", "inherited-registry")
	registry := filepath.Join(t.TempDir(), "registry")
	combo := RuntimeBackendCombo{Runtime: "litert", liteRTRegistryDir: registry}
	if err := withOptionalIsolatedHome(combo, func() error {
		if got := os.Getenv("LITERT_LM_DIR"); got != registry {
			t.Fatalf("registry = %q, want %q", got, registry)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("LITERT_LM_DIR"); got != "inherited-registry" {
		t.Fatalf("registry environment was not restored: %q", got)
	}
}

func TestPostRerankWithReceiptRecordsExactExchange(t *testing.T) {
	t.Parallel()
	const responseBody = `{"model":"fixture","results":[{"index":1},{"index":0},{"index":2}]}`
	var receivedBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
			return
		}
		receivedBody = string(body)
		_, _ = io.WriteString(w, responseBody)
	}))
	t.Cleanup(upstream.Close)

	result, receipt, err := postRerankWithReceipt(context.Background(), upstream.Client(), upstream.URL+"/v1/rerank", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if result != "3 ranks; top index 1" || receipt.Method != http.MethodPost || receipt.Path != "/v1/rerank" || receipt.Status != http.StatusOK {
		t.Fatalf("rerank receipt = %#v, result = %q", receipt, result)
	}
	if receipt.Request != receivedBody || receipt.Response != responseBody {
		t.Fatalf("rerank exchange = %#v, received request = %q", receipt, receivedBody)
	}
	var request struct {
		Documents []string `json:"documents"`
	}
	if err := json.Unmarshal([]byte(receipt.Request), &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Documents) != 3 ||
		request.Documents[0] != "France is a country in Europe, but this document does not name its capital." ||
		request.Documents[1] != "Paris is the capital of France." ||
		request.Documents[2] != "Bananas grow in warm climates." {
		t.Fatalf("rerank documents = %#v", request.Documents)
	}
}

func TestRequireSameRerankOrderRejectsCompleteOrderChange(t *testing.T) {
	t.Parallel()
	initial := RuntimeBackendExchange{Response: `{"results":[{"index":1},{"index":0},{"index":2}]}`}
	if err := requireSameRerankOrder(initial, initial); err != nil {
		t.Fatalf("stable order rejected: %v", err)
	}
	restart := RuntimeBackendExchange{Response: `{"results":[{"index":1},{"index":2},{"index":0}]}`}
	if err := requireSameRerankOrder(initial, restart); err == nil || !strings.Contains(err.Error(), "initial=[1 0 2] restart=[1 2 0]") {
		t.Fatalf("order comparison error = %v", err)
	}
}

func TestRuntimeBackendProcessReceiptRecordsProcessState(t *testing.T) {
	t.Parallel()
	exchange := RuntimeBackendExchange{Method: http.MethodPost, Path: "/v1/rerank", Request: `{}`, Status: 200, Response: `{}`}
	receipt := runtimeBackendProcessReceipt(supervisor.RunnerSnapshot{
		PID:     42,
		Command: []string{"litert-lm", "serve"},
		State:   supervisor.StateRunning,
		Health:  supervisor.HealthHealthy,
	}, exchange)
	if receipt.PID != 42 || receipt.State != "running" || receipt.Health != "healthy" || receipt.Exchange != exchange {
		t.Fatalf("process receipt = %#v", receipt)
	}
	if len(receipt.Command) != 2 || receipt.Command[0] != "litert-lm" {
		t.Fatalf("process command = %#v", receipt.Command)
	}
}

func TestManagedLiteRTRerankerDispositionRecordsUpstreamBoundary(t *testing.T) {
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
		PlatformOS:           "darwin",
		PlatformArch:         "arm64",
	})
	t.Cleanup(runtimeSupervisor.Close)

	disposition, err := managedLiteRTRerankerDisposition(runtimeSupervisor, RuntimeBackendCombo{
		Runtime:       "litert",
		ConfigBackend: "cpu",
		RunnerBackend: "cpu",
		ModelID:       "fixture",
		ModelPath:     "/models/fixture.litertlm",
		Executable:    "litert-lm",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(disposition, "exposes no /v1/rerank") || !strings.Contains(disposition, "dedicated LiteRT reranker") {
		t.Fatalf("dedicated reranker disposition = %q", disposition)
	}
}
