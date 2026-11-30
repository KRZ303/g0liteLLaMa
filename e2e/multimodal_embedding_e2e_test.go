package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/appboot"
	"g0litellama/internal/catalog"
	"g0litellama/internal/launch"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/server"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
	"g0litellama/pkg/apiclient"
)

func multimodalEmbeddingRoot(t *testing.T) string {
	t.Helper()
	if os.Getenv("G0LITELLAMA_E2E_MULTIMODAL") != "1" {
		t.Skip("set G0LITELLAMA_E2E_MULTIMODAL=1 with an isolated G0LITELLAMA_E2E_MULTIMODAL_ROOT")
	}
	root, err := filepath.Abs(os.Getenv("G0LITELLAMA_E2E_MULTIMODAL_ROOT"))
	if err != nil || os.Getenv("G0LITELLAMA_E2E_MULTIMODAL_ROOT") == "" || !strings.HasPrefix(filepath.Base(root), "g0-multimodal-") {
		t.Fatal("G0LITELLAMA_E2E_MULTIMODAL_ROOT must name a disposable g0-multimodal-* directory")
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Fatal("this physical receipt declares macOS arm64 only")
	}
	for _, name := range []string{"uv-cache", "uv-python", "registry", "tmp", "user-home"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", filepath.Join(root, "user-home"))
	t.Setenv("G0LITELLAMA_DB_PATH", "")
	t.Setenv("RUNTIME_BACKEND_CONFIG", "")
	t.Setenv("LLAMA_RUNTIME_ROOT", filepath.Join(root, "llama-runtimes"))
	t.Setenv("UV_CACHE_DIR", filepath.Join(root, "uv-cache"))
	t.Setenv("UV_PYTHON_INSTALL_DIR", filepath.Join(root, "uv-python"))
	t.Setenv("LITERT_LM_DIR", filepath.Join(root, "registry"))
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	return root
}

func writeMultimodalEmbeddingReceipt(t *testing.T, name string, value any) {
	t.Helper()
	dir := os.Getenv("G0LITELLAMA_E2E_RECEIPT_DIR")
	if dir == "" {
		t.Fatal("G0LITELLAMA_E2E_RECEIPT_DIR is required for physical evidence")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRealMultimodalEmbeddingCandidateInstall(t *testing.T) {
	root := multimodalEmbeddingRoot(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	installer := runtimeinstaller.New(runtimeinstaller.Config{Root: root})
	candidates, err := installer.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var installed []runtimeinstaller.Candidate
	for _, key := range []string{"litert-macos-arm64", "macos-arm64"} {
		var candidate runtimeinstaller.Candidate
		for _, item := range candidates {
			if item.Key == key {
				candidate = item
				break
			}
		}
		wantVersion := map[string]string{"litert-macos-arm64": "0.20.0", "macos-arm64": "b12774"}[key]
		if candidate.Version != wantVersion {
			t.Fatalf("candidate %s version %s, want pinned %s", key, candidate.Version, wantVersion)
		}
		if !candidate.Installed || candidate.UpdateState != "current" {
			candidate, err = installer.Install(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
		}
		if !candidate.Installed || !candidate.Selected {
			t.Fatalf("candidate is not installed and selected: %#v", candidate)
		}
		installed = append(installed, candidate)
	}
	selected, err := installer.SelectedLiteRT(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Identity.RuntimeVersion != "0.20.0" || selected.Identity.APIVersion != "0.20.0" || selected.Identity.BuilderVersion != "0.20.0" {
		t.Fatalf("unexpected LiteRT component versions: %#v", selected.Identity)
	}
	writeMultimodalEmbeddingReceipt(t, "runtime-installation.json", map[string]any{
		"sourceRevision": runtimeBackendRepositoryRevision(findRepoRoot()),
		"root":           root, "candidates": installed, "selectedLiteRT": selected,
	})
	t.Logf("isolated application-managed LiteRT and llama.cpp candidates: %s", root)
}

type multimodalEmbeddingExchange struct {
	Path          string          `json:"path"`
	Transport     string          `json:"transport"`
	RequestSHA256 string          `json:"requestSHA256"`
	RequestBytes  int             `json:"requestBytes"`
	Status        int             `json:"status"`
	Response      json.RawMessage `json:"response"`
	Seconds       float64         `json:"seconds"`
}

func multimodalEmbeddingHTTP(t *testing.T, ctx context.Context, client *http.Client, origin, path string, payload any, expected int, exchanges *[]multimodalEmbeddingExchange) []byte {
	t.Helper()
	var body []byte
	method := http.MethodGet
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		method = http.MethodPost
	}
	request, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	started := time.Now()
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 || !json.Valid(data) {
		t.Fatalf("%s returned an invalid bounded JSON response: %v", path, err)
	}
	if exchanges != nil {
		*exchanges = append(*exchanges, multimodalEmbeddingExchange{
			Path: path, Transport: "HTTP", RequestSHA256: fmt.Sprintf("%x", sha256.Sum256(body)),
			RequestBytes: len(body), Status: response.StatusCode, Response: data, Seconds: time.Since(started).Seconds(),
		})
	}
	if response.StatusCode != expected {
		t.Fatalf("%s status %d, want %d: %.1500s", path, response.StatusCode, expected, data)
	}
	return data
}

func multimodalEmbeddingVectors(t *testing.T, data []byte, count int) [][]float64 {
	t.Helper()
	var response struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &response); err != nil || len(response.Data) != count {
		t.Fatalf("embedding count: got %d, want %d (%v)", len(response.Data), count, err)
	}
	vectors := make([][]float64, count)
	for index, item := range response.Data {
		if item.Index != index || len(item.Embedding) != 768 {
			t.Fatalf("embedding %d index/dimensions: %d/%d", index, item.Index, len(item.Embedding))
		}
		var norm float64
		for _, value := range item.Embedding {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Fatalf("embedding %d is not finite", index)
			}
			norm += value * value
		}
		if math.Abs(norm-1) > 0.002 {
			t.Fatalf("embedding %d squared L2 norm = %f, want 1", index, norm)
		}
		vectors[index] = item.Embedding
	}
	return vectors
}

func multimodalEmbeddingWaitTask(t *testing.T, ctx context.Context, client *http.Client, origin string, action []byte) {
	t.Helper()
	var accepted struct {
		TaskID string `json:"taskId"`
	}
	if err := json.Unmarshal(action, &accepted); err != nil || accepted.TaskID == "" {
		t.Fatalf("launch returned no task: %s (%v)", action, err)
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		data := multimodalEmbeddingHTTP(t, ctx, client, origin, "/g0litellama/v1/state", nil, http.StatusOK, nil)
		var state struct {
			Tasks struct {
				Items map[string]struct {
					Status string `json:"status"`
					Error  string `json:"error"`
				} `json:"items"`
			} `json:"tasks"`
		}
		if err := json.Unmarshal(data, &state); err != nil {
			t.Fatal(err)
		}
		item := state.Tasks.Items[accepted.TaskID]
		switch item.Status {
		case "completed":
			return
		case "failed", "cancelled":
			t.Fatalf("launch task %s: %s", item.Status, item.Error)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
}

func multimodalEmbeddingWS(t *testing.T, ctx context.Context, client *http.Client, origin, path string, payload any, exchanges *[]multimodalEmbeddingExchange) []byte {
	t.Helper()
	const script = `
const request = JSON.parse(await Bun.stdin.text());
const ws = new WebSocket(request.origin.replace(/^http/, "ws") + "/g0litellama/v1/ws", {headers: {Cookie: request.cookie}});
let status = 0;
const chunks = [];
const timeout = setTimeout(() => { console.error("WebSocket inference timeout"); process.exit(1); }, 180000);
ws.onopen = () => ws.send(JSON.stringify({type:"api.request", id:"physical-media", method:"POST", path:request.path, headers:{"content-type":"application/json"}, bodyBase64:Buffer.from(JSON.stringify(request.body)).toString("base64")}));
ws.onmessage = event => {
  const message = JSON.parse(event.data);
  if (message.type === "error" || message.type === "api.error") { console.error(JSON.stringify(message)); process.exit(1); }
  if (message.id !== "physical-media") return;
  if (message.type === "api.response.start") status = message.status;
  if (message.type === "api.response.chunk") chunks.push(Buffer.from(message.dataBase64, "base64"));
  if (message.type === "api.response.end") { clearTimeout(timeout); console.log(JSON.stringify({status, body:Buffer.concat(chunks).toString()})); ws.close(); }
};
ws.onerror = () => { console.error("WebSocket connection failed"); process.exit(1); };
`
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	upgrade, err := http.NewRequest(http.MethodGet, origin+"/g0litellama/v1/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range client.Jar.Cookies(upgrade.URL) {
		upgrade.AddCookie(cookie)
	}
	input, _ := json.Marshal(map[string]any{"origin": origin, "path": path, "body": payload, "cookie": upgrade.Header.Get("Cookie")})
	command := exec.CommandContext(ctx, "bun", "-e", script)
	command.Stdin = bytes.NewReader(input)
	started := time.Now()
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("WebSocket embedding: %v: %.1500s", err, output)
	}
	var response struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(output, &response); err != nil || response.Status != http.StatusOK || !json.Valid([]byte(response.Body)) {
		t.Fatalf("WebSocket response: %.1500s (%v)", output, err)
	}
	*exchanges = append(*exchanges, multimodalEmbeddingExchange{
		Path: path, Transport: "WebSocket", RequestSHA256: fmt.Sprintf("%x", sha256.Sum256(body)), RequestBytes: len(body),
		Status: response.Status, Response: json.RawMessage(response.Body), Seconds: time.Since(started).Seconds(),
	})
	return []byte(response.Body)
}

func TestRealMultimodalEmbeddingApplicationRoutes(t *testing.T) {
	root := multimodalEmbeddingRoot(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	installer := runtimeinstaller.New(runtimeinstaller.Config{Root: root})
	selected, err := installer.SelectedLiteRT(ctx)
	if err != nil {
		t.Fatal(err)
	}
	llama := findNamedExecutable(filepath.Join(root, "llama-runtimes"), []string{"llama-server"})
	if llama == "" {
		t.Fatal("install the isolated llama.cpp candidate before physical inference")
	}
	artifacts := map[string]string{
		"models/litert/embedding/embeddinggemma-2-740m.litertlm":      "e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c",
		"models/llamacpp/embedding/embeddinggemma-2-Q8_0.gguf":        "2188ac1deca4b77dffefd603c2776a9d76d9d74ec01841392982ebb840b09135",
		"models/llamacpp/embedding/mmproj-embeddinggemma-2-Q8_0.gguf": "0531309472a6bc6f4b146c3736eee7795ec9db1903c25490d3c937490cef6dd8",
		"media/GoldenGate.png": "ff6b23c20b29e03631d5b27590abb7fd89f2998f08227aee21d58a491346b85b",
		"media/roses-are.wav":  "9e42e31cbc41cb3c31dc4ddb1dc05fef322c61b98cc03a38c06749b2db94f6b2",
	}
	for path, want := range artifacts {
		if actual := nativeEmbeddingFileHash(t, filepath.Join(root, path)); actual != want {
			t.Fatalf("%s hash %s, want %s", path, actual, want)
		}
	}
	readMedia := func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, "media", name))
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(data)
	}
	image := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + readMedia("GoldenGate.png")}}
	audio := map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": readMedia("roses-are-16k.wav"), "format": "wav"}}
	video := map[string]any{"type": "input_video", "input_video": map[string]any{"url": "data:video/mp4;base64," + readMedia("golden-gate-two-frames.mp4")}}
	wrapper := func(parts ...any) map[string]any { return map[string]any{"content": parts} }
	payload := func(items ...any) map[string]any { return map[string]any{"input": items, "encoding_format": "float"} }
	text := func(value string) map[string]any { return map[string]any{"type": "text", "text": value} }

	appHome := t.TempDir()
	for _, name := range []string{"models", "litert-runtimes", "llama-runtimes"} {
		if err := os.Symlink(filepath.Join(root, name), filepath.Join(appHome, name)); err != nil {
			t.Fatal(err)
		}
	}
	_, password, err := createRuntimeAccount(appHome)
	if err != nil {
		t.Fatal(err)
	}
	readinessReader, readinessWriter := io.Pipe()
	defer readinessReader.Close()
	defer readinessWriter.Close()
	coreDone := make(chan error, 1)
	go func() {
		bootErr := appboot.Boot(ctx, appboot.Config{
			Mode: appboot.ModeHeadless, Addr: "127.0.0.1:0", AppRoot: appHome, AllowEphemeralPort: true,
			Upstream: platform.DefaultUpstreamURL, RuntimeExe: selected.Executable,
			RuntimeHost: litert.DefaultRuntimeHost, RuntimePort: litert.DefaultRuntimePort,
			ModelID: litert.DefaultModelID, ImportModel: true, EmitReadiness: true, ReadinessWriter: readinessWriter,
		})
		_ = readinessWriter.CloseWithError(bootErr)
		coreDone <- bootErr
	}()
	defer func() {
		cancel()
		select {
		case err := <-coreDone:
			if err != nil {
				t.Errorf("stop isolated core: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("isolated core did not stop")
		}
	}()
	var ready struct {
		BaseURL string `json:"baseURL"`
	}
	if err := json.NewDecoder(readinessReader).Decode(&ready); err != nil || ready.BaseURL == "" {
		t.Fatalf("core readiness: %#v (%v)", ready, err)
	}
	client, err := loginRuntimeAccount(ctx, ready.BaseURL, password, 4*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	var logMu sync.Mutex
	var logs []apiclient.LogEntry
	subscription, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin: ready.BaseURL, CookieJar: client.Jar,
		OnLog: func(entry apiclient.LogEntry) { logMu.Lock(); logs = append(logs, entry); logMu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Stop()
	receipt := map[string]any{"sourceRevision": runtimeBackendRepositoryRevision(findRepoRoot()), "root": root,
		"selectedLiteRT": selected, "llamaExecutable": llama, "llamaExecutableSHA256": nativeEmbeddingFileHash(t, llama),
		"artifacts": artifacts, "modelFieldOmitted": true, "videoScope": "two still visual frames; no soundtrack or temporal-understanding claim"}
	defer func() {
		logMu.Lock()
		receipt["logs"] = append([]apiclient.LogEntry(nil), logs...)
		logMu.Unlock()
		writeMultimodalEmbeddingReceipt(t, "application-routes.json", receipt)
	}()
	for _, combo := range []struct{ runtime, backend, model string }{
		{"litert", "cpu", "embeddinggemma2-litert"},
		{"llamacpp", "metal", "embeddinggemma2-gguf"},
		{"litert", "gpu", "embeddinggemma2-litert"},
	} {
		t.Run(combo.runtime+"/"+combo.backend, func(t *testing.T) {
			var exchanges []multimodalEmbeddingExchange
			result := map[string]any{}
			defer func() { result["exchanges"] = exchanges; receipt[combo.runtime+"/"+combo.backend] = result }()
			selection := map[string]any{"runtime": combo.runtime, "backend": combo.backend, "role": "embedding", "modelId": combo.model,
				"portAuto": true, "offloadMode": "offload-all", "optionOverrides": map[string]string{}}
			if combo.runtime == "llamacpp" {
				selection["variant"] = "llama-macos-arm64"
			}
			planData := multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/g0litellama/v1/launch/plans", selection, http.StatusOK, &exchanges)
			var planned struct {
				Plan struct {
					ID       string   `json:"id"`
					Argv     []string `json:"argv"`
					Blockers []string `json:"blockers"`
					Spec     struct {
						ID   string `json:"id"`
						Port int    `json:"port"`
					} `json:"spec"`
				} `json:"plan"`
			}
			if err := json.Unmarshal(planData, &planned); err != nil || planned.Plan.ID == "" || len(planned.Plan.Blockers) != 0 {
				t.Fatalf("invalid physical launch plan: %s (%v)", planData, err)
			}
			runnerID, port := planned.Plan.Spec.ID, planned.Plan.Spec.Port
			closed := false
			defer func() {
				if !closed {
					closeCtx, closeCancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer closeCancel()
					request, _ := http.NewRequestWithContext(closeCtx, http.MethodPost, ready.BaseURL+"/g0litellama/v1/runners/"+runnerID+"/close", strings.NewReader("{}"))
					request.Header.Set("Content-Type", "application/json")
					response, err := client.Do(request)
					if err == nil {
						response.Body.Close()
					}
				}
			}()
			if combo.runtime == "llamacpp" {
				command := strings.Join(planned.Plan.Argv, " ")
				for _, want := range []string{"--pooling mean", "--mmproj", "--video-fps 1"} {
					if !strings.Contains(command, want) {
						t.Fatalf("launch command missing %s: %s", want, command)
					}
				}
			}
			action := multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/g0litellama/v1/launches", map[string]string{"planId": planned.Plan.ID}, http.StatusAccepted, &exchanges)
			multimodalEmbeddingWaitTask(t, ctx, client, ready.BaseURL, action)
			multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/g0litellama/v1/runners/"+runnerID+"/route", map[string]string{"role": "embedding"}, http.StatusOK, &exchanges)
			concrete := "/g0litellama/v1/runners/" + runnerID + "/embeddings"
			batch := payload(wrapper(image), wrapper(audio), wrapper(text("San Francisco and the Golden Gate Bridge.")))
			before := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, batch, http.StatusOK, &exchanges), 3)
			reversed := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/v1/embeddings", payload(wrapper(audio), wrapper(image)), http.StatusOK, &exchanges), 2)
			if nativeEmbeddingCosine(before[0], reversed[1]) < .9999 || nativeEmbeddingCosine(before[1], reversed[0]) < .9999 {
				t.Fatal("global route changed canonical grouping or batch order")
			}
			multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, payload(wrapper(text("San Francisco and the Golden Gate Bridge."), image)), http.StatusOK, &exchanges), 1)
			texts := map[string]any{"model": combo.model, "input": []string{
				"San Francisco and the Golden Gate Bridge.", "A cat playing with a ball.", "A dog running through grass.",
				"Roses are red, violets are blue, sugar is sweet, and so are you.", "White noise and a static hissing sound.", "A dog barking.",
			}, "encoding_format": "float"}
			textVectors := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/v1/embeddings", texts, http.StatusOK, &exchanges), 6)
			if nativeEmbeddingCosine(before[2], textVectors[0]) < .9999 {
				t.Fatal("canonical text wrapper changed existing text embeddings")
			}
			imageScores := []float64{nativeEmbeddingCosine(before[0], textVectors[0]), nativeEmbeddingCosine(before[0], textVectors[1]), nativeEmbeddingCosine(before[0], textVectors[2])}
			audioScores := []float64{nativeEmbeddingCosine(before[1], textVectors[3]), nativeEmbeddingCosine(before[1], textVectors[4]), nativeEmbeddingCosine(before[1], textVectors[5])}
			result["imageSemanticScores"], result["audioSemanticScores"] = imageScores, audioScores
			if imageScores[0] <= imageScores[1] || imageScores[0] <= imageScores[2] {
				t.Fatalf("image semantic ranking: %v", imageScores)
			}
			if audioScores[0] <= audioScores[1] || audioScores[0] <= audioScores[2] {
				t.Fatalf("audio semantic ranking: %v", audioScores)
			}
			for _, path := range []string{concrete, "/v1/embeddings"} {
				multimodalEmbeddingVectors(t, multimodalEmbeddingWS(t, ctx, client, ready.BaseURL, path, payload(wrapper(image)), &exchanges), 1)
				multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, path, payload(wrapper(map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.invalid/image.png"}})), http.StatusBadRequest, &exchanges)
				multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, path, payload(wrapper(map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not a PNG"))}})), http.StatusBadRequest, &exchanges)
			}
			truncatedPNG := payload(wrapper(map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n"))}}))
			decodeError := multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, truncatedPNG, http.StatusBadGateway, &exchanges)
			var failedDecode map[string]json.RawMessage
			_ = json.Unmarshal(decodeError, &failedDecode)
			if _, present := failedDecode["data"]; present {
				t.Fatal("truncated PNG produced embedding data")
			}
			if combo.runtime == "llamacpp" {
				videoVector := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, payload(wrapper(video)), http.StatusOK, &exchanges), 1)[0]
				videoScores := []float64{nativeEmbeddingCosine(videoVector, textVectors[0]), nativeEmbeddingCosine(videoVector, textVectors[1]), nativeEmbeddingCosine(videoVector, textVectors[2])}
				result["videoSemanticScores"] = videoScores
				if videoScores[0] <= videoScores[1] || videoScores[0] <= videoScores[2] {
					t.Fatalf("video still-image semantic ranking: %v", videoScores)
				}
				invalidDimensions := payload(wrapper(image))
				invalidDimensions["dimensions"] = 128
				multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, invalidDimensions, http.StatusBadRequest, &exchanges)
			} else {
				for _, path := range []string{concrete, "/v1/embeddings"} {
					data := multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, path, payload(wrapper(video)), http.StatusBadRequest, &exchanges)
					if !strings.Contains(strings.ToLower(string(data)), "video") {
						t.Fatalf("LiteRT video error is not explicit: %s", data)
					}
				}
			}
			oversized := map[string]any{"input": strings.Repeat("x", 32<<20)}
			multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, oversized, http.StatusRequestEntityTooLarge, &exchanges)
			cancelBody, _ := json.Marshal(payload(wrapper(image), wrapper(image), wrapper(image), wrapper(image)))
			cancelCtx, cancelRequest := context.WithCancel(ctx)
			cancelCtx = httptrace.WithClientTrace(cancelCtx, &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { cancelRequest() }})
			cancelled, _ := http.NewRequestWithContext(cancelCtx, http.MethodPost, ready.BaseURL+concrete, bytes.NewReader(cancelBody))
			cancelled.Header.Set("Content-Type", "application/json")
			response, cancelErr := client.Do(cancelled)
			if response != nil {
				response.Body.Close()
			}
			cancelRequest()
			if cancelErr == nil || cancelCtx.Err() != context.Canceled {
				t.Fatalf("request cancellation: %v", cancelErr)
			}
			multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, payload(wrapper(image)), http.StatusOK, &exchanges), 1)
			initialData := multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/g0litellama/v1/runners", nil, http.StatusOK, &exchanges)
			var initial struct {
				Runners []struct {
					ID  string `json:"id"`
					PID int    `json:"pid"`
				} `json:"runners"`
			}
			_ = json.Unmarshal(initialData, &initial)
			initialPID := 0
			for _, runner := range initial.Runners {
				if runner.ID == runnerID {
					initialPID = runner.PID
				}
			}
			restartedData := multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/g0litellama/v1/runners/"+runnerID+"/restart", map[string]any{}, http.StatusOK, &exchanges)
			var restarted struct {
				Runner struct {
					PID int `json:"pid"`
				} `json:"runner"`
			}
			_ = json.Unmarshal(restartedData, &restarted)
			if initialPID <= 0 || restarted.Runner.PID <= 0 || initialPID == restarted.Runner.PID {
				t.Fatal("restart did not replace the runtime process")
			}
			after := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, concrete, payload(wrapper(image), wrapper(audio)), http.StatusOK, &exchanges), 2)
			if nativeEmbeddingCosine(before[0], after[0]) < .9999 || nativeEmbeddingCosine(before[1], after[1]) < .9999 {
				t.Fatal("restart changed media vectors")
			}
			multimodalEmbeddingHTTP(t, ctx, client, ready.BaseURL, "/g0litellama/v1/runners/"+runnerID+"/close", map[string]any{}, http.StatusOK, &exchanges)
			closed = true
			if connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
				connection.Close()
				t.Fatal("embedding listener survived close")
			}
			result["initialPID"], result["restartPID"], result["listenerRemoved"] = initialPID, restarted.Runner.PID, true
			result["groupingAndOrder"], result["httpCancellationThenFollowup"], result["restartMediaCosines"] = true, true, []float64{nativeEmbeddingCosine(before[0], after[0]), nativeEmbeddingCosine(before[1], after[1])}
			result["backendDisposition"] = combo.backend
			if combo.runtime == "litert" && combo.backend == "gpu" {
				result["backendDisposition"] = "GPU text with CPU vision/audio encoders; hybrid"
			}
			t.Logf("%s/%s image=%v audio=%v", combo.runtime, combo.backend, imageScores, audioScores)
		})
	}
	for path, want := range artifacts {
		if nativeEmbeddingFileHash(t, filepath.Join(root, path)) != want {
			t.Fatalf("artifact changed: %s", path)
		}
	}
}

func TestRealMultimodalEmbeddingCPUPlan(t *testing.T) {
	root := multimodalEmbeddingRoot(t)
	t.Setenv("LLAMA_ARG_LOG_VERBOSITY", "5")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	llama := findNamedExecutable(filepath.Join(root, "llama-runtimes"), []string{"llama-server"})
	if llama == "" {
		t.Fatal("isolated llama.cpp executable is missing")
	}
	port, err := pickFreePort()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := launch.BuildPlan(launch.PlanInput{
		Selection:        launch.Selection{Runtime: "llamacpp", Backend: "cpu", Role: "embedding", ModelID: "embeddinggemma2-gguf", Variant: "physical-cpu-fixture", Port: port},
		Models:           catalog.NewDefault(filepath.Join(root, "models")).Entries(),
		Variants:         []launch.RuntimeVariant{{Name: "physical-cpu-fixture", Backend: "cpu", Executable: llama, Ready: true}},
		RunnerRuntimeDir: filepath.Join(root, "cpu-fixture-runners"),
	})
	if err != nil || len(plan.Blockers) != 0 {
		t.Fatalf("CPU launch plan: %#v (%v)", plan, err)
	}
	command := strings.Join(plan.Argv, " ")
	for _, flag := range []string{"--pooling mean", "--n-gpu-layers 0", "--no-mmproj-offload", "--video-fps 1"} {
		if !strings.Contains(command, flag) {
			t.Fatalf("CPU plan missing %s: %s", flag, command)
		}
	}
	logs := server.NewLogBroadcaster(8192)
	s := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true, Context: ctx, Logs: logs, RunnerRuntimeDir: filepath.Join(root, "cpu-fixture-runners")})
	defer s.Close()
	controller := supervisoradapter.NewRunnerController(s)
	runner, err := controller.CreateRunner(ctx, plan.Spec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer closeCancel()
		_, _ = s.CloseRunner(closeCtx, runner.ID)
	}()
	if err := s.StartRunner(ctx, runner.ID); err != nil {
		t.Fatal(err)
	}
	initial, ok := s.Runner(runner.ID)
	if !ok || initial.PID <= 0 || !reflect.DeepEqual(initial.Command, plan.Spec.Command) {
		t.Fatalf("CPU runtime did not execute its frozen plan: %#v", initial)
	}
	p, err := proxy.New(initial.Upstream)
	if err != nil {
		t.Fatal(err)
	}
	p.SetRunnerTargetResolver(func(r *http.Request) (proxy.Target, bool) {
		selected, ok := s.RoutedRunnerForPath(r.URL.Path)
		return proxy.Target{Upstream: selected.Upstream, Runtime: string(selected.Runtime), ModelID: selected.ModelID, Managed: selected.Launch}, ok
	})
	accountStore, password, err := createRuntimeAccount(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	apiServer := server.New(server.Options{Account: accountStore, Proxy: p, Logs: logs, RunnerController: controller})
	defer apiServer.Close()
	api := httptest.NewServer(apiServer.Handler())
	defer api.Close()
	part := func(kind, name, mediaType string) map[string]any {
		data, err := os.ReadFile(filepath.Join(root, "media", name))
		if err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		if kind == "input_audio" {
			return map[string]any{"type": kind, kind: map[string]any{"data": encoded, "format": "wav"}}
		}
		return map[string]any{"type": kind, kind: map[string]any{"url": "data:" + mediaType + ";base64," + encoded}}
	}
	image := part("image_url", "GoldenGate.png", "image/png")
	audio := part("input_audio", "roses-are-16k.wav", "audio/wav")
	video := part("input_video", "golden-gate-two-frames.mp4", "video/mp4")
	body := map[string]any{"input": []any{map[string]any{"content": []any{image}}, map[string]any{"content": []any{audio}}, map[string]any{"content": []any{video}}}, "encoding_format": "float"}
	client, err := loginRuntimeAccount(ctx, api.URL, password, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	var exchanges []multimodalEmbeddingExchange
	before := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, api.URL, "/g0litellama/v1/runners/"+runner.ID+"/embeddings", body, http.StatusOK, &exchanges), 3)
	text := map[string]any{"input": []string{"San Francisco and the Golden Gate Bridge.", "A cat playing with a ball.", "Roses are red, violets are blue, sugar is sweet, and so are you.", "White noise and a static hissing sound."}, "model": "embeddinggemma2-gguf"}
	textVectors := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, api.URL, "/v1/embeddings", text, http.StatusOK, &exchanges), 4)
	scores := [][]float64{{nativeEmbeddingCosine(before[0], textVectors[0]), nativeEmbeddingCosine(before[0], textVectors[1])}, {nativeEmbeddingCosine(before[1], textVectors[2]), nativeEmbeddingCosine(before[1], textVectors[3])}, {nativeEmbeddingCosine(before[2], textVectors[0]), nativeEmbeddingCosine(before[2], textVectors[1])}}
	for index, score := range scores {
		if score[0] <= score[1] {
			t.Fatalf("CPU modality %d semantic ranking: %v", index, score)
		}
	}
	if err := s.RestartRunner(ctx, runner.ID); err != nil {
		t.Fatal(err)
	}
	restarted, _ := s.Runner(runner.ID)
	if restarted.PID <= 0 || restarted.PID == initial.PID || !reflect.DeepEqual(restarted.Command, plan.Spec.Command) {
		t.Fatal("CPU restart did not preserve the validated command")
	}
	after := multimodalEmbeddingVectors(t, multimodalEmbeddingHTTP(t, ctx, client, api.URL, "/v1/embeddings", body, http.StatusOK, &exchanges), 3)
	var cosines []float64
	for index := range before {
		cosine := nativeEmbeddingCosine(before[index], after[index])
		cosines = append(cosines, cosine)
		if cosine < .9999 {
			t.Fatalf("CPU restart changed modality %d: %f", index, cosine)
		}
	}
	if _, err := s.CloseRunner(ctx, runner.ID); err != nil {
		t.Fatal(err)
	}
	if connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
		connection.Close()
		t.Fatal("CPU fixture listener survived close")
	}
	writeMultimodalEmbeddingReceipt(t, "cpu-fixture-plan.json", map[string]any{"sourceRevision": runtimeBackendRepositoryRevision(findRepoRoot()), "scope": "supplemental CPU execution using fixture inventory for the installed macOS executable; no production discovery or UI acceptance claim", "plan": plan, "initialPID": initial.PID, "restartPID": restarted.PID, "semanticScores": scores, "restartCosines": cosines, "listenerRemoved": true, "exchanges": exchanges, "logs": logs.Snapshot()})
	t.Logf("supplemental CPU image/audio/video semantics: %v", scores)
}
