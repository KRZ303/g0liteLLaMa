package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/server"
	"g0litellama/internal/tui"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	root, err := os.MkdirTemp("", "g0litellama-tui-fixture-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create fixture temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(root)

	modelHost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fixture model"))
	}))
	defer modelHost.Close()

	modelCatalog, err := fixtureCatalog(root, modelHost.URL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create fixture catalog: %v\n", err)
		os.Exit(1)
	}
	llamaRoot, err := fixtureLlamaRuntimeRoot(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create fixture llama runtime: %v\n", err)
		os.Exit(1)
	}

	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		response := strings.Repeat("LONG_RESPONSE_TOKEN", 80)
		if strings.Contains(string(body), `"stream":true`) {
			w.Header().Set("content-type", "text/event-stream")
			if strings.Contains(string(body), `"thinking":true`) {
				_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"LIVE_THINKING_TOKEN\"}}]}\n\n")
				_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"THINKING_REQUEST_ENABLED\"}}]}\n\n")
			}
			if strings.Contains(string(body), "abort me") {
				_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"PARTIAL_ABORT_TOKEN\"}}]}\n\n")
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				time.Sleep(2 * time.Second)
				return
			}
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", response)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("content-type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, response)
	}))
	defer chatServer.Close()

	logs := server.NewLogBroadcaster(128)
	runnerController := newFakeRunnerController(logs)
	inventory := hardware.Inventory{
		OS:           "linux",
		Architecture: "amd64",
		CPU:          hardware.CPUInfo{Model: "Fixture CPU", LogicalCores: 8},
		Accelerators: []hardware.Accelerator{{ID: "cpu", State: "available", Source: "fixture"}},
	}
	model := tui.NewModel(tui.ModelOptions{
		RuntimeController: fakeRuntimeController{},
		RunnerController:  runnerController,
		RuntimeInstaller:  fakeRuntimeInstaller{},
		BackendProber:     fakeBackendProber{},
		Logs:              server.AdaptLogSource(logs),
		Catalog:           modelCatalog,
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{
			ModelCatalog:     modelCatalog,
			RunnerController: runnerController,
		}),
		Context:           ctx,
		ManagedScreen:     true,
		ChatEndpoint:      chatServer.URL + "/v1/chat/completions",
		LlamaRuntimeRoot:  llamaRoot,
		BackendConfigPath: filepath.Join(root, "backends.json"),
		HardwareInventory: inventory,
		BackendReadiness:  backendreadiness.Evaluate(inventory, runtimeconfig.Status{}),
	})

	program := tea.NewProgram(model, tea.WithContext(ctx))
	if _, err := program.Run(); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "run fixture TUI: %v\n", err)
		os.Exit(1)
	}
}

func fixtureCatalog(root string, baseURL string) (*catalog.Catalog, error) {
	options := []catalog.Option{
		catalog.WithBaseURL(baseURL),
		catalog.WithEntrySHA256("gemma4-gguf", "c7a3a8c7435ef8e4cf1ca2d261f7e09ca85de6cdb70f7c689a836680523a180c"),
	}
	for _, id := range []string{
		"qwen35-2b-gguf",
		"qwen35-08b-gguf",
		"qwen3-embedding-q8-mungert",
		"qwen3-embedding-iq4-mungert",
		"qwen3-reranker-q4km",
		"gemma4-litert",
		"embeddinggemma-litert",
	} {
		options = append(options, catalog.WithEntrySHA256(id, "f16d05ec6b29248d2c61adb1e9263f78e4f7bace1b955014a2d17872cfe4064d"))
	}
	modelCatalog := catalog.NewDefault(filepath.Join(root, "models"), options...)
	for _, entry := range modelCatalog.Entries() {
		if entry.ID == "gemma4-gguf" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(entry.TargetPath, []byte("fixture"), 0o644); err != nil {
			return nil, err
		}
	}
	return modelCatalog, nil
}

func fixtureLlamaRuntimeRoot(root string) (string, error) {
	bin := filepath.Join(root, "llama-runtimes", "llama-cpu", "bin", "llama-server")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		return "", err
	}
	return filepath.Join(root, "llama-runtimes"), nil
}

type fakeRuntimeController struct{}

func (fakeRuntimeController) Start(context.Context, control.RuntimeMode, control.RuntimeControlConfig) error {
	return nil
}

func (fakeRuntimeController) Stop(context.Context) error {
	return nil
}

func (fakeRuntimeController) Restart(context.Context, control.RuntimeMode, control.RuntimeControlConfig) error {
	return nil
}

func (fakeRuntimeController) Status() control.RuntimeStatus {
	return control.RuntimeStatus{
		State:    "idle",
		Upstream: "fixture",
		Detail:   "fixture runtime only",
	}
}

type fakeRuntimeInstaller struct{}

func (fakeRuntimeInstaller) List(context.Context) ([]runtimeinstaller.Candidate, error) {
	return []runtimeinstaller.Candidate{{
		Key:     "fixture-runtime",
		Kind:    runtimeinstaller.KindLlamaCPP,
		Backend: "cpu",
		Label:   "fixture runtime",
	}}, nil
}

func (fakeRuntimeInstaller) Install(context.Context, string) (runtimeinstaller.Candidate, error) {
	return runtimeinstaller.Candidate{Key: "fixture-runtime", Kind: runtimeinstaller.KindLlamaCPP, Backend: "cpu", Label: "fixture runtime", Installed: true}, nil
}

func (fakeRuntimeInstaller) Select(context.Context, string) (runtimeinstaller.Candidate, error) {
	return runtimeinstaller.Candidate{Key: "fixture-runtime", Kind: runtimeinstaller.KindLlamaCPP, Backend: "cpu", Label: "fixture runtime", Installed: true, Selected: true}, nil
}

func (fakeRuntimeInstaller) Delete(context.Context, string) error {
	return nil
}

type fakeBackendProber struct{}

func (fakeBackendProber) Run(context.Context, backendprobe.Request) error {
	return nil
}

type fakeRunnerController struct {
	mu      sync.Mutex
	logs    *server.LogBroadcaster
	runners []control.RunnerSnapshot
	routes  map[string]string
}

const fixtureRestoredRunnerID = "REST-M-1"

func newFakeRunnerController(logs *server.LogBroadcaster) *fakeRunnerController {
	controller := &fakeRunnerController{logs: logs, routes: map[string]string{}}
	if os.Getenv("G0LITELLAMA_TUI_FIXTURE_MODE") == "restored" {
		controller.runners = []control.RunnerSnapshot{{
			ID:         fixtureRestoredRunnerID,
			Runtime:    "litert",
			Role:       "main",
			Backend:    "cpu",
			Executable: "/fixture/litert-lm",
			ModelPath:  "/fixture/restored-main.litertlm",
			ModelID:    "fixture-restored-main",
			Host:       "127.0.0.1",
			Port:       9481,
			State:      "stopped",
			Upstream:   "http://127.0.0.1:9481",
		}}
		controller.routes["main"] = fixtureRestoredRunnerID
	}
	return controller
}

func (c *fakeRunnerController) Snapshot() control.RunnerSnapshotResponse {
	c.mu.Lock()
	defer c.mu.Unlock()

	runners := append([]control.RunnerSnapshot{}, c.runners...)
	routes := map[string]string{}
	for role, id := range c.routes {
		routes[role] = id
	}
	return control.RunnerSnapshotResponse{Runners: runners, Routes: routes}
}

func (c *fakeRunnerController) CreateRunner(
	_ context.Context,
	spec control.RunnerSpec,
) (control.RunnerSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	runner := snapshotFromSpec(spec, "created")
	c.runners = append(c.runners, runner)
	c.routes[runner.Role] = runner.ID
	if c.logs != nil {
		for i := 0; i < 24; i++ {
			c.logs.Publish("runner:"+runner.ID, "stdout", fmt.Sprintf("%s fixture log %02d", runner.ID, i))
		}
	}
	return runner, nil
}

func (c *fakeRunnerController) UpdateRunner(
	_ context.Context,
	id string,
	patch control.RunnerPatch,
) (control.RunnerSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	index := c.index(id)
	if index < 0 {
		return control.RunnerSnapshot{}, control.ErrRunnerNotFound
	}
	if patch.CommandLine != nil {
		c.runners[index].Command = strings.Fields(*patch.CommandLine)
	}
	return c.runners[index], nil
}

func (c *fakeRunnerController) RouteRunner(
	_ context.Context,
	role string,
	id string,
) (control.RunnerSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	index := c.index(id)
	if index < 0 {
		return control.RunnerSnapshot{}, control.ErrRunnerNotFound
	}
	if c.runners[index].Role != role {
		return control.RunnerSnapshot{}, fmt.Errorf("runner %q role %q does not match route %q", id, c.runners[index].Role, role)
	}
	c.routes[role] = id
	return c.runners[index], nil
}

func (c *fakeRunnerController) StartRunner(ctx context.Context, id string) (control.RunnerSnapshot, error) {
	if id == fixtureRestoredRunnerID {
		<-ctx.Done()
		return control.RunnerSnapshot{}, ctx.Err()
	}
	return c.setState(id, "running")
}

func (c *fakeRunnerController) StopRunner(_ context.Context, id string) (control.RunnerSnapshot, error) {
	return c.setState(id, "stopped")
}

func (c *fakeRunnerController) RestartRunner(_ context.Context, id string) (control.RunnerSnapshot, error) {
	return c.setState(id, "running")
}

func (c *fakeRunnerController) CloseRunner(_ context.Context, id string) (control.RunnerSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	index := c.index(id)
	if index < 0 {
		return control.RunnerSnapshot{}, control.ErrRunnerNotFound
	}
	runner := c.runners[index]
	c.runners = append(c.runners[:index], c.runners[index+1:]...)
	if c.routes[runner.Role] == runner.ID {
		delete(c.routes, runner.Role)
	}
	return runner, nil
}

func (c *fakeRunnerController) setState(id string, state string) (control.RunnerSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	index := c.index(id)
	if index < 0 {
		return control.RunnerSnapshot{}, control.ErrRunnerNotFound
	}
	c.runners[index].State = state
	c.routes[c.runners[index].Role] = id
	return c.runners[index], nil
}

func (c *fakeRunnerController) index(id string) int {
	for index, runner := range c.runners {
		if runner.ID == id {
			return index
		}
	}
	return -1
}

func snapshotFromSpec(spec control.RunnerSpec, state string) control.RunnerSnapshot {
	return control.RunnerSnapshot{
		ID:         spec.ID,
		Runtime:    spec.Runtime,
		Role:       spec.Role,
		Backend:    spec.Backend,
		Device:     spec.Device,
		Executable: spec.Executable,
		ModelPath:  spec.ModelPath,
		ModelID:    spec.ModelID,
		Host:       spec.Host,
		Port:       spec.Port,
		Launch:     spec.Launch,
		Verbose:    spec.Verbose,
		State:      state,
		Upstream:   spec.Upstream,
		Command:    append([]string{}, spec.Command...),
	}
}
