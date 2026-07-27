package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/proxy"
	"g0litellama/internal/server"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

const (
	realRuntimeEnv = "G0LITELLAMA_E2E_REAL"
	timeoutEnv     = "G0LITELLAMA_E2E_TIMEOUT_SECONDS"
)

type RuntimeBackendResult struct {
	RunnerID     string
	Endpoint     string
	ResponseText string
}

func SuiteOptionsFromEnvironment() SuiteOptions {
	repoRoot := findRepoRoot()
	return SuiteOptions{
		RepoRoot:          repoRoot,
		BackendConfigPath: os.Getenv("RUNTIME_BACKEND_CONFIG"),
		ModelRoot:         os.Getenv("G0LITELLAMA_E2E_MODEL_ROOT"),
		LiteRTExecutable:  os.Getenv("LITERT_LM_BIN"),
		LlamaExecutable:   os.Getenv("LLAMA_SERVER_BIN"),
		LiteRTRuntimeRoot: os.Getenv("LITERT_RUNTIME_ROOT"),
		LlamaRuntimeRoot:  os.Getenv("LLAMA_RUNTIME_ROOT"),
		ForceReal:         RealRuntimeE2EForced(),
	}
}

func RealRuntimeE2EForced() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(realRuntimeEnv))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func RuntimeBackendE2ETimeout() time.Duration {
	value := strings.TrimSpace(os.Getenv(timeoutEnv))
	if value == "" {
		return 4 * time.Minute
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return 4 * time.Minute
	}
	return time.Duration(seconds) * time.Second
}

func RunRuntimeBackendCombo(
	ctx context.Context,
	combo RuntimeBackendCombo,
) (RuntimeBackendResult, error) {
	if combo.SkipReason != "" {
		return RuntimeBackendResult{}, fmt.Errorf("combo prerequisites missing: %s", combo.SkipReason)
	}

	port, err := pickFreePort()
	if err != nil {
		return RuntimeBackendResult{}, err
	}

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
		Logs:                 server.NewLogBroadcaster(128),
		ImportModel:          true,
	})

	runnerID := comboRunnerID(combo)
	command := runtimeBackendCommand(combo, "127.0.0.1", port)
	createdID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:         runnerID,
		Runtime:    supervisor.Runtime(combo.Runtime),
		Role:       supervisor.Role(combo.Role),
		Backend:    supervisor.Backend(combo.RunnerBackend),
		Executable: combo.Executable,
		ModelPath:  combo.ModelPath,
		ModelID:    combo.ModelID,
		Host:       "127.0.0.1",
		Port:       port,
		Launch:     true,
		Command:    command,
	})
	if err != nil {
		return RuntimeBackendResult{}, fmt.Errorf("create runner: %w", err)
	}
	runnerID = createdID

	var result RuntimeBackendResult
	if err := withOptionalIsolatedHome(combo, func() error {
		backendProof := ""
		if combo.Runtime == "litert" {
			backendProof, err = runLiteRTBackendProbe(ctx, combo)
			if err != nil {
				return err
			}
		}
		if err := runtimeSupervisor.StartRunner(ctx, runnerID); err != nil {
			return fmt.Errorf("start runner: %w", err)
		}
		defer func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, _ = runtimeSupervisor.CloseRunner(closeCtx, runnerID)
		}()

		path := runtimeBackendPath(combo.Role)
		upstream, ok := runtimeSupervisor.UpstreamForPath(path)
		if !ok || strings.TrimSpace(upstream) == "" {
			return fmt.Errorf("runner did not register %s route", combo.Role)
		}
		upstreamProxy, err := proxy.New(upstream)
		if err != nil {
			return fmt.Errorf("create proxy: %w", err)
		}
		upstreamProxy.SetTargetResolver(func(r *http.Request) (string, bool) {
			return runtimeSupervisor.UpstreamForPath(r.URL.Path)
		})

		handler := server.New(server.Options{
			Proxy:            upstreamProxy,
			Logs:             server.NewLogBroadcaster(128),
			RunnerController: supervisoradapter.NewRunnerController(runtimeSupervisor),
		}).Handler()
		httpServer := httptest.NewServer(handler)
		defer httpServer.Close()

		endpoint := httpServer.URL + path
		responseText, err := postRuntimeEndpoint(ctx, endpoint, combo)
		if err != nil {
			return err
		}

		result = RuntimeBackendResult{
			RunnerID:     runnerID,
			Endpoint:     endpoint,
			ResponseText: strings.TrimPrefix(backendProof+"; "+responseText, "; "),
		}
		return nil
	}); err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = runtimeSupervisor.CloseRunner(closeCtx, runnerID)
		return RuntimeBackendResult{}, err
	}
	return result, nil
}

func runLiteRTBackendProbe(ctx context.Context, combo RuntimeBackendCombo) (string, error) {
	if err := litert.EnsureModelImported(ctx, combo.Executable, combo.ModelPath, combo.ModelID); err != nil {
		return "", fmt.Errorf("import LiteRT model for backend probe: %w", err)
	}
	command := liteRTBackendProbeCommand(ctx, combo)
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("LiteRT %s real response: %w: %s", combo.ConfigBackend, err, strings.TrimSpace(string(output)))
	}
	response := strings.TrimSpace(string(output))
	if !strings.Contains(strings.ToUpper(response), "OK") {
		return "", fmt.Errorf("LiteRT %s real response did not contain OK: %s", combo.ConfigBackend, response)
	}
	return "LiteRT " + combo.ConfigBackend + " real response: " + response, nil
}

func liteRTBackendProbeCommand(ctx context.Context, combo RuntimeBackendCombo) *exec.Cmd {
	temperature := 0.0
	return litert.BuildRunCommandContext(ctx, combo.Executable, litert.RunRequest{
		ModelID:      combo.ModelID,
		Backend:      combo.ConfigBackend,
		Prompt:       "Reply with exactly OK.",
		MaxNumTokens: 16384,
		Temperature:  &temperature,
		Cache:        "disk",
	})
}

func runtimeBackendPath(role string) string {
	switch role {
	case "embedding":
		return "/v1/embeddings"
	case "reranking":
		return "/v1/rerank"
	default:
		return "/v1/chat/completions"
	}
}

func postRuntimeEndpoint(ctx context.Context, endpoint string, combo RuntimeBackendCombo) (string, error) {
	switch combo.Role {
	case "embedding":
		return postEmbedding(ctx, endpoint, combo.ModelID)
	case "reranking":
		return postRerank(ctx, endpoint, combo.ModelID)
	default:
		content, err := postChatCompletion(ctx, endpoint, combo.ModelID)
		if err != nil {
			return "", err
		}
		adapterEndpoint := strings.TrimSuffix(endpoint, "/v1/chat/completions") + "/v1/rerank"
		rerankResult, err := postRerank(ctx, adapterEndpoint, combo.ModelID)
		if err != nil {
			return "", fmt.Errorf("main-model rerank adapter: %w", err)
		}
		return content + "; main-model rerank: " + rerankResult, nil
	}
}

func postEmbedding(ctx context.Context, endpoint string, modelID string) (string, error) {
	body, err := postJSON(ctx, endpoint, map[string]any{"model": modelID, "input": []string{"hello", "world"}})
	if err != nil {
		return "", fmt.Errorf("embedding: %w", err)
	}
	var decoded struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil || len(decoded.Data) != 2 || len(decoded.Data[0].Embedding) == 0 ||
		len(decoded.Data[1].Embedding) != len(decoded.Data[0].Embedding) {
		return "", fmt.Errorf("invalid embedding response: %s", strings.TrimSpace(string(body)))
	}
	return fmt.Sprintf("2 vectors x %d dimensions", len(decoded.Data[0].Embedding)), nil
}

func postRerank(ctx context.Context, endpoint string, modelID string) (string, error) {
	body, err := postJSON(ctx, endpoint, map[string]any{
		"model":     modelID,
		"query":     "capital of France",
		"documents": []string{"Berlin is in Germany.", "Paris is the capital of France.", "Madrid is in Spain."},
		"top_n":     3,
	})
	if err != nil {
		return "", fmt.Errorf("rerank: %w", err)
	}
	var decoded struct {
		Results []struct {
			Index int `json:"index"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil || len(decoded.Results) != 3 {
		return "", fmt.Errorf("invalid rerank response: %s", strings.TrimSpace(string(body)))
	}
	seen := [3]bool{}
	for _, result := range decoded.Results {
		if result.Index < 0 || result.Index >= len(seen) || seen[result.Index] {
			return "", fmt.Errorf("invalid rerank indexes: %s", strings.TrimSpace(string(body)))
		}
		seen[result.Index] = true
	}
	if decoded.Results[0].Index != 1 {
		return "", fmt.Errorf("rerank chose index %d, want relevant index 1: %s", decoded.Results[0].Index, strings.TrimSpace(string(body)))
	}
	return fmt.Sprintf("3 ranks; top index %d", decoded.Results[0].Index), nil
}

func postJSON(ctx context.Context, endpoint string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode payload: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	request.Header.Set("content-type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("post request: %w", err)
	}
	defer response.Body.Close()
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return nil, fmt.Errorf("read response: %w", readErr)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return responseBody, nil
}

func postChatCompletion(ctx context.Context, endpoint string, modelID string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model": modelID,
		"messages": []map[string]string{
			{"role": "user", "content": "Say OK."},
		},
		"stream":   false,
		"thinking": false,
		"chat_template_kwargs": map[string]any{
			"enable_thinking": false,
		},
	})
	if err != nil {
		return "", fmt.Errorf("encode chat payload: %w", err)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return "", fmt.Errorf("create chat request: %w", err)
	}
	request.Header.Set("content-type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("post chat completion: %w", err)
	}
	defer response.Body.Close()

	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return "", fmt.Errorf("read chat response: %w", readErr)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("chat completion status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var decoded struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &decoded); err != nil {
		return "", fmt.Errorf("decode chat response: %w: %s", err, strings.TrimSpace(string(responseBody)))
	}
	if len(decoded.Choices) == 0 {
		return "", fmt.Errorf("chat response had no choices: %s", strings.TrimSpace(string(responseBody)))
	}
	content := strings.TrimSpace(decoded.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("chat response had empty assistant content: %s", strings.TrimSpace(string(responseBody)))
	}
	return content, nil
}

func runtimeBackendCommand(combo RuntimeBackendCombo, host string, port int) []string {
	if combo.Runtime != "llamacpp" {
		return nil
	}
	modelID := combo.ModelID
	if modelID == "" {
		modelID = comboRunnerID(combo)
	}
	command := []string{
		combo.Executable,
		"-m",
		combo.ModelPath,
		"--alias",
		modelID,
		"--host",
		host,
		"--port",
		strconv.Itoa(port),
		"--reasoning",
		"off",
	}
	if llamaBackendUsesGPU(combo.RunnerBackend) {
		command = append(command, "--n-gpu-layers", "999")
	}
	switch combo.Role {
	case "embedding":
		command = append(command, "--embedding", "--pooling", "last")
	case "reranking":
		command = append(command, "--embedding", "--pooling", "rank", "--reranking")
	}
	return command
}

func llamaBackendUsesGPU(backend string) bool {
	switch backend {
	case "gpu", "metal", "vulkan", "cuda", "openvino", "sycl", "npu":
		return true
	default:
		return false
	}
}

func comboRunnerID(combo RuntimeBackendCombo) string {
	role := combo.Role
	if role == "" {
		role = "main"
	}
	return strings.NewReplacer("/", "-", "_", "-").Replace(
		"e2e-" + combo.Runtime + "-" + combo.ConfigBackend + "-" + role,
	)
}

func withOptionalIsolatedHome(combo RuntimeBackendCombo, run func() error) error {
	if combo.Runtime != "litert" {
		return run()
	}
	if strings.TrimSpace(os.Getenv("G0LITELLAMA_E2E_LITERT_HOME")) != "" {
		return run()
	}

	home, err := os.MkdirTemp("", "g0litellama-e2e-home.")
	if err != nil {
		return fmt.Errorf("create isolated LiteRT home: %w", err)
	}
	defer os.RemoveAll(home)

	previous, hadPrevious := os.LookupEnv("HOME")
	if err := os.Setenv("HOME", home); err != nil {
		return fmt.Errorf("set isolated HOME: %w", err)
	}
	defer func() {
		if hadPrevious {
			_ = os.Setenv("HOME", previous)
		} else {
			_ = os.Unsetenv("HOME")
		}
	}()
	return run()
}

func pickFreePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("pick free port: %w", err)
	}
	defer listener.Close()

	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("free port listener address was %T", listener.Addr())
	}
	return address.Port, nil
}
