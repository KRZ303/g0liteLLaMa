package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/proxy"
	"g0litellama/internal/server"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

// This test exercises the shipped supervisor and both embedding HTTP routes.
// It requires explicit runtime/model paths and never changes the installed selection.
func TestRealNativeLiteRTEmbeddingLifecycle(t *testing.T) {
	if os.Getenv("G0LITELLAMA_E2E_NATIVE_EMBEDDING") != "1" {
		t.Skip("set G0LITELLAMA_E2E_NATIVE_EMBEDDING=1 with LITERT_LM_BIN and LITERT_EMBEDDING_MODEL")
	}
	executable, err := filepath.Abs(os.Getenv("LITERT_LM_BIN"))
	if err != nil || os.Getenv("LITERT_LM_BIN") == "" {
		t.Fatal("LITERT_LM_BIN is required")
	}
	model, err := filepath.Abs(os.Getenv("LITERT_EMBEDDING_MODEL"))
	if err != nil || os.Getenv("LITERT_EMBEDDING_MODEL") == "" {
		t.Fatal("LITERT_EMBEDDING_MODEL is required")
	}
	version, err := exec.Command(executable, "--version").CombinedOutput()
	if err != nil || strings.TrimSpace(string(version)) != "litert-lm, version 0.19.2" {
		t.Fatalf("native embedding runtime version: %s (%v)", version, err)
	}
	modelHash := nativeEmbeddingFileHash(t, model)
	const expectedModelHash = "e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c"
	if modelHash != expectedModelHash {
		t.Fatalf("model SHA-256 = %s, want pinned EmbeddingGemma 2 %s", modelHash, expectedModelHash)
	}
	root := t.TempDir()
	t.Setenv("LITERT_LM_DIR", filepath.Join(root, "registry"))
	receipt := map[string]any{
		"sourceRevision": runtimeBackendRepositoryRevision(findRepoRoot()),
		"runtimeVersion": strings.TrimSpace(string(version)), "temporaryRoot": root,
		"executable": executable, "executableSHA256": nativeEmbeddingFileHash(t, executable),
		"model": model, "modelSHA256": modelHash,
	}
	for _, backend := range []string{"cpu", "gpu"} {
		t.Run(backend, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			logs := server.NewLogBroadcaster(4096)
			s := supervisor.New(supervisor.Config{
				DisableDefaultLiteRT: true, ImportModel: true, Logs: logs, Context: ctx,
				RunnerRuntimeDir: filepath.Join(root, "runners"),
			})
			defer s.Close()
			port, err := pickFreePort()
			if err != nil {
				t.Fatal(err)
			}
			id, err := s.CreateRunner(supervisor.RunnerSpec{
				ID: "native-embedding-" + backend, Runtime: supervisor.RuntimeLiteRT, Role: supervisor.RoleEmbedding,
				Backend: supervisor.Backend(backend), Executable: executable, ModelID: "embeddinggemma2-litert",
				ModelPath: model, Host: "127.0.0.1", Port: port, Launch: true, Verbose: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				closeCtx, closeCancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer closeCancel()
				_, _ = s.CloseRunner(closeCtx, id)
			}()
			if err := s.StartRunner(ctx, id); err != nil {
				t.Fatalf("start native embedding runner: %v", err)
			}
			upstream, ok := s.UpstreamForPath("/v1/embeddings")
			if !ok {
				t.Fatal("embedding route was not registered")
			}
			p, err := proxy.New(upstream)
			if err != nil {
				t.Fatal(err)
			}
			p.SetTargetResolver(func(r *http.Request) (string, bool) { return s.UpstreamForPath(r.URL.Path) })
			accountStore, password, err := createRuntimeAccount(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			apiServer := server.New(server.Options{Account: accountStore, Proxy: p, Logs: logs, RunnerController: supervisoradapter.NewRunnerController(s)})
			defer apiServer.Close()
			api := httptest.NewServer(apiServer.Handler())
			defer api.Close()
			client, err := loginRuntimeAccount(ctx, api.URL, password, 0)
			if err != nil {
				t.Fatal(err)
			}
			body := map[string]any{
				"model": "embeddinggemma2-litert," + backend,
				"input": []string{"task: search result | text: Paris is the capital of France.", "task: search query | text: What is the capital of France?"},
			}
			var exchanges []RuntimeBackendExchange
			var timings []float64
			var before [][]float64
			for index, path := range []string{"/v1/embeddings", "/g0litellama/v1/runners/" + id + "/embeddings"} {
				started := time.Now()
				response, exchange, err := postJSONWithReceipt(ctx, client, api.URL+path, body)
				if err != nil {
					t.Fatal(err)
				}
				timings = append(timings, time.Since(started).Seconds())
				exchanges = append(exchanges, exchange)
				vectors := nativeEmbeddingVectors(t, response)
				if index == 0 {
					before = vectors
				}
			}
			initial, _ := s.Runner(id)
			if initial.LiteRT == nil || initial.LiteRT.CachePath != "" {
				t.Fatalf("native runner has no config or uses a custom cache path: %#v", initial.LiteRT)
			}
			config, err := os.ReadFile(initial.LiteRT.ConfigPath)
			if err != nil || strings.Contains(string(config), "cache_dir") || strings.Contains(string(config), "gpu_decode_steps_per_sync") {
				t.Fatalf("unsupported upstream settings: %s (%v)", config, err)
			}
			cachePath := filepath.Join(root, "registry", "models", "embeddinggemma2-litert")
			cacheFiles, err := runtimeBackendCacheFiles(cachePath)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.RestartRunner(ctx, id); err != nil {
				t.Fatal(err)
			}
			response, exchange, err := postJSONWithReceipt(ctx, client, api.URL+"/g0litellama/v1/runners/"+id+"/embeddings", body)
			if err != nil {
				t.Fatal(err)
			}
			exchanges = append(exchanges, exchange)
			after := nativeEmbeddingVectors(t, response)
			var restartCosines []float64
			for index := range before {
				similarity := nativeEmbeddingCosine(before[index], after[index])
				if similarity < 0.9999 {
					t.Fatalf("restart changed vector %d: cosine %f", index, similarity)
				}
				restartCosines = append(restartCosines, similarity)
			}
			restarted, _ := s.Runner(id)
			if initial.PID <= 0 || restarted.PID <= 0 || initial.PID == restarted.PID {
				t.Fatalf("invalid restart PID evidence: %d -> %d", initial.PID, restarted.PID)
			}
			logEntries := logs.Snapshot()
			var logText strings.Builder
			for _, entry := range logEntries {
				logText.WriteString(entry.Line + "\n")
			}
			if backend == "gpu" && (!strings.Contains(logText.String(), "backend=Metal") || !strings.Contains(logText.String(), "LITERT_WEBGPU")) {
				t.Fatal("native logs lack Metal adapter and GPU delegate proof")
			}
			closeCtx, closeCancel := context.WithTimeout(context.Background(), 20*time.Second)
			_, err = s.CloseRunner(closeCtx, id)
			closeCancel()
			if err != nil {
				t.Fatal(err)
			}
			if connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
				connection.Close()
				t.Fatal("native embedding listener survived runner close")
			}
			afterClose, err := runtimeBackendCacheFiles(cachePath)
			if err != nil {
				t.Fatal(err)
			}
			reused, err := requireRuntimeBackendCacheFilesPreserved(cacheFiles, afterClose)
			if err != nil {
				t.Fatal(err)
			}
			receipt[backend] = map[string]any{"initialPID": initial.PID, "restartPID": restarted.PID, "listenerRemoved": true,
				"requestSeconds": timings, "restartCosines": restartCosines, "reusedCacheFiles": reused, "exchanges": exchanges, "logs": logEntries}
		})
	}
	if nativeEmbeddingFileHash(t, model) != modelHash {
		t.Fatal("source model changed during native embedding test")
	}
	encoded, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if output := os.Getenv("G0LITELLAMA_E2E_RECEIPT_DIR"); output != "" {
		if err := os.MkdirAll(output, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "native-embedding-lifecycle.json"), encoded, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("native embedding lifecycle receipt: %s", encoded)
}

func nativeEmbeddingVectors(t *testing.T, response []byte) [][]float64 {
	t.Helper()
	var decoded struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response, &decoded); err != nil || len(decoded.Data) != 2 {
		t.Fatalf("invalid native embedding response: %s (%v)", response, err)
	}
	vectors := make([][]float64, len(decoded.Data))
	for index, item := range decoded.Data {
		if len(item.Embedding) != 768 {
			t.Fatalf("vector %d has %d dimensions, want 768", index, len(item.Embedding))
		}
		var norm float64
		for _, value := range item.Embedding {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Fatalf("vector %d is not finite", index)
			}
			norm += value * value
		}
		if norm == 0 {
			t.Fatalf("vector %d is zero", index)
		}
		vectors[index] = item.Embedding
	}
	return vectors
}

func nativeEmbeddingCosine(left, right []float64) float64 {
	var dot, leftNorm, rightNorm float64
	for index := range left {
		dot += left[index] * right[index]
		leftNorm += left[index] * left[index]
		rightNorm += right[index] * right[index]
	}
	return dot / math.Sqrt(leftNorm*rightNorm)
}

func nativeEmbeddingFileHash(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(hash.Sum(nil))
}
