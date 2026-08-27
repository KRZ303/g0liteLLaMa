// Command g0litellama-tui-fixture runs the rendered E2E harness in the same
// two-process topology the product ships: a TUI process that spawns (or
// attaches to) a separate core process over HTTP.
//
// This is test scaffolding, not a shipped artifact. Unlike the shipped TUI
// binary (which must not import core internals), the fixture core embeds a real
// core — server.New wired with fake runner/runtime/installer controllers plus
// the real launch service, operations, maintenance, and catalog against
// on-disk fixtures — so the TUI exercises the genuine API surface.
// scripts/check-architecture.py exempts this "-fixture" command from the
// shipped-binary import ban.
//
// Modes, mirroring cmd/g0litellama-tui:
//
//	(no flags)            spawn this same binary with -headless as the core
//	                      child, then run the TUI against it
//	-headless             run only the fixture core, printing one readiness
//	                      JSON line on stdout before serving
//	--connect <url>       attach the TUI to a core the harness owns; the TUI
//	                      never terminates it
//
// Chat upstreams route on the request path and identify which core route
// reached them, so a spec can tell the global /v1/chat/completions route from
// the runner-targeted /g0litellama/v1/runners/{id}/chat/completions route.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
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
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/launch"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/server"
	"g0litellama/internal/store"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui"
	"g0litellama/tui/clientstate"
)

func main() {
	headless := flag.Bool("headless", false, "run only the fixture core process")
	addr := flag.String("addr", "127.0.0.1:0", "core listen address")
	connectURL := flag.String("connect", "", "attach the TUI to an already-running core at this URL")
	coreBinary := flag.String("core-binary", "", "path to the core binary (defaults to this executable)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	if *headless {
		err = runCore(ctx, *addr)
	} else {
		err = runTUI(ctx, strings.TrimSpace(*connectURL), *coreBinary)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "fixture: %v\n", err)
		os.Exit(1)
	}
}

// runTUI is the fixture's TUI half. It owns a real core child unless the
// harness supplied --connect, in which case the attached core is never
// signalled — exactly the ownership split the shipped binary implements.
func runTUI(ctx context.Context, connectURL string, coreBinary string) error {
	var baseURL string
	var core *coreProcess

	if connectURL != "" {
		baseURL = strings.TrimRight(connectURL, "/")
		if err := waitForCoreHealth(ctx, baseURL, coreHealthTimeout); err != nil {
			return fmt.Errorf("connect target %s: %w", baseURL, err)
		}
	} else {
		executable := coreBinary
		if strings.TrimSpace(executable) == "" {
			resolved, err := os.Executable()
			if err != nil {
				return fmt.Errorf("resolve fixture executable: %w", err)
			}
			executable = resolved
		}
		started, err := startCoreProcess(ctx, executable)
		if err != nil {
			return fmt.Errorf("start fixture core: %w", err)
		}
		core = started
		baseURL = core.baseURL
	}

	apiClient, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: baseURL})
	if err != nil {
		core.shutdown(coreShutdownGrace)
		return fmt.Errorf("create api client: %w", err)
	}

	events := make(chan tea.Msg, 64)
	send, sendTerminal := newEventSenders(ctx, events)

	mirror, err := clientstate.NewMirror(ctx, clientstate.MirrorOptions{
		BaseOrigin: baseURL,
		Listener: func(update clientstate.MirrorUpdate) {
			send(tui.MirrorUpdateMessage(update))
		},
		ConnectionListener: func(state clientstate.ConnectionState) {
			send(tui.ConnectionStateMessage(state))
		},
	})
	if err != nil {
		core.shutdown(coreShutdownGrace)
		return fmt.Errorf("create mirror: %w", err)
	}
	if _, err := mirror.Start(ctx); err != nil {
		core.shutdown(coreShutdownGrace)
		return fmt.Errorf("start mirror: %w", err)
	}

	if core != nil {
		go func() {
			waitErr := core.wait()
			sendTerminal(tui.SidecarExitMessage(waitErr, ""))
		}()
	}

	runErr := tui.Run(
		tui.WithContext(ctx),
		tui.WithAPIClient(apiClient),
		tui.WithMirror(mirror),
		tui.WithChatEndpoint(baseURL+"/v1/chat/completions"),
		tui.WithConnectionState(baseURL, core != nil),
		tui.WithEvents(events),
	)
	if errors.Is(runErr, context.Canceled) {
		runErr = nil
	}

	// Attached (--connect) mode owns no child, so this is a no-op and the
	// harness-controlled core survives the TUI.
	core.shutdown(coreShutdownGrace)
	return runErr
}

// newEventSenders mirrors the shipped binary: superseded updates may be
// dropped, the core's exit may not.
func newEventSenders(ctx context.Context, events chan tea.Msg) (send, sendTerminal func(tea.Msg)) {
	send = func(msg tea.Msg) {
		select {
		case events <- msg:
		default:
		}
	}
	sendTerminal = func(msg tea.Msg) {
		select {
		case events <- msg:
		case <-ctx.Done():
		}
	}
	return send, sendTerminal
}

// runCore serves the fixture core on a real listener until the context ends.
func runCore(ctx context.Context, addr string) error {
	root, err := os.MkdirTemp("", "g0litellama-tui-fixture-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(root)

	modelHost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fixture model"))
	}))
	defer modelHost.Close()

	modelCatalog, err := fixtureCatalog(root, modelHost.URL)
	if err != nil {
		return fmt.Errorf("create catalog: %w", err)
	}
	llamaRoot, err := fixtureLlamaRuntimeRoot(root)
	if err != nil {
		return fmt.Errorf("create llama runtime: %w", err)
	}
	litertExe, err := fixtureLiteRTExecutable(root)
	if err != nil {
		return fmt.Errorf("create litert executable: %w", err)
	}
	backendConfigPath := filepath.Join(root, "backends.json")
	hostConfiguration := platform.NewHostConfigurationService(platform.HostConfigurationOptions{
		Current: platform.ApplicationHome{
			Path: root, DefaultPath: root, ModelPath: filepath.Join(root, "models"),
			ModelSource: "application home", ConfigPath: filepath.Join(root, "config.json"),
		},
		DatabasePath: filepath.Join(root, "g0litellama.db"), LlamaRuntimeRoot: llamaRoot,
		BackendConfigPath: backendConfigPath,
	})

	// Every chat target gets its own upstream, so a rendered assertion can tell
	// which core chat route was taken: the global proxy route, or the
	// runner-targeted route for one exact runner.
	mainChatServer := httptest.NewServer(newChatUpstream(mainRouteToken))
	defer mainChatServer.Close()
	upstreams := &chatUpstreamRegistry{}
	defer upstreams.Close()

	logs := server.NewLogBroadcaster(128)
	statusEvents := server.NewStatusBroadcaster()
	runnerController := newFakeRunnerController(logs, upstreams.For)
	commandBus := store.NewCommandBus(store.AppState{})
	inventory := fixtureInventory()
	hardwareCollector := staticHardware{inventory: inventory}

	maintenance := control.NewMaintenanceService(control.MaintenanceOptions{
		CommandBus:        commandBus,
		BackendConfigPath: backendConfigPath,
		ModelCatalog:      modelCatalog,
		RunnerController:  runnerController,
	})
	backendProber := fakeBackendProber{}
	operations := control.NewOperations(control.OperationsOptions{
		Context:          ctx,
		CommandBus:       commandBus,
		RunnerController: runnerController,
		ModelCatalog:     modelCatalog,
		RuntimeInstaller: fakeRuntimeInstaller{},
		BackendProber:    backendProber,
		Maintenance:      maintenance,
	})
	backendOverrides := control.NewBackendOverrides(backendConfigPath, commandBus)

	launchService := launch.NewService(launch.Config{
		Models:            modelCatalog.Entries,
		RuntimeCandidates: fakeRuntimeInstaller{}.List,
		Runners:           runnerController.Snapshot,
		Profiles:          func() []launch.Profile { return nil },
		DefaultProfile:    func() launch.Profile { return launch.Profile{} },
		SaveProfile:       func(launch.Profile) error { return nil },
		ResetProfile:      func(launch.ProfileKey) error { return nil },
		LiteRTExecutable:  func() string { return litertExe },
		HardwareInventory: hardwareCollector.Inventory,
		LlamaRuntimeRoot:  llamaRoot,
		BackendConfigPath: backendConfigPath,
	})

	upstreamProxy, err := proxy.New(mainChatServer.URL)
	if err != nil {
		return fmt.Errorf("create proxy: %w", err)
	}

	apiServer := server.New(server.Options{
		Proxy:             upstreamProxy,
		RuntimeController: fakeRuntimeController{},
		RunnerController:  runnerController,
		Logs:              logs,
		StatusEvents:      statusEvents,
		ModelCatalog:      modelCatalog,
		RuntimeInstaller:  fakeRuntimeInstaller{},
		Operations:        operations,
		CommandBus:        commandBus,
		Maintenance:       maintenance,
		LaunchService:     launchService,
		BackendConfigPath: backendConfigPath,
		BackendOverrides:  backendOverrides,
		HardwareCollector: hardwareCollector,
		HostConfiguration: hostConfiguration,
	})

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	// The gate adds fixture-only failure injection: a spec can pause the core so
	// it stops responding, then resume it at the same address.
	httpServer := &http.Server{Handler: newCoreGate().wrap(apiServer.Handler())}
	serveErr := make(chan error, 1)
	go func() {
		err := httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	coreBaseURL := "http://" + listener.Addr().String()
	if err := writeCoreReadiness(os.Stdout, coreBaseURL); err != nil {
		_ = httpServer.Close()
		return err
	}
	// A core the TUI owns publishes readiness only on the pipe its parent reads.
	// This optional file is how a rendered spec learns the pid of that owned
	// child so it can kill it.
	if err := publishCoreReadinessFile(os.Getenv(coreReadyFileEnv), coreBaseURL); err != nil {
		_ = httpServer.Close()
		return err
	}

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	<-serveErr
	return nil
}

const (
	// mainRouteToken marks a completion served through the core's global
	// /v1/chat/completions proxy route.
	mainRouteToken = "MAIN_ROUTE_TOKEN"
	// unroutedPathToken is what an upstream answers on any path the core is
	// not supposed to forward to it.
	unroutedPathToken = "FIXTURE_UNROUTED_PATH"
)

// runnerRouteToken marks a completion served through the core's
// /g0litellama/v1/runners/{id}/chat/completions route for one exact runner.
func runnerRouteToken(runnerID string) string {
	return "ROUTE_" + runnerID
}

// chatUpstreamRegistry hands every managed runner its own inference upstream,
// so the runner id in the request path decides which upstream answers.
type chatUpstreamRegistry struct {
	mu      sync.Mutex
	servers map[string]*httptest.Server
}

func (r *chatUpstreamRegistry) For(runnerID string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.servers == nil {
		r.servers = map[string]*httptest.Server{}
	}
	if existing, ok := r.servers[runnerID]; ok {
		return existing.URL
	}
	server := httptest.NewServer(newChatUpstream(runnerRouteToken(runnerID)))
	r.servers[runnerID] = server
	return server.URL
}

func (r *chatUpstreamRegistry) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, server := range r.servers {
		server.Close()
	}
	r.servers = nil
}

// newChatUpstream builds one fixture inference upstream. It routes on the
// request path: only the OpenAI-compatible inference paths are served, and
// every completion carries routeToken so a rendered spec can prove which core
// route reached this upstream.
func newChatUpstream(routeToken string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		serveChat(w, r, routeToken)
	})
	mux.HandleFunc("/v1/embeddings", serveEmbeddings)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, unroutedPathToken+" "+r.URL.Path, http.StatusNotFound)
	})
	return mux
}

// serveChat reproduces the streaming behavior the chat E2E asserts. routeToken
// identifies the upstream that answered.
func serveChat(w http.ResponseWriter, r *http.Request, routeToken string) {
	body, _ := io.ReadAll(r.Body)
	// Prompt-driven failure injection: an inference error while the core's own
	// connection stays healthy, which is what the degraded-path specs assert
	// must not escalate the connection banner.
	if failure, ok := chatFailureForPrompt(string(body)); ok {
		http.Error(w, failure, http.StatusInternalServerError)
		return
	}
	// The route token repeats with the payload so it stays visible wherever the
	// rendered transcript happens to be scrolled.
	response := strings.Repeat(routeToken+" LONG_RESPONSE_TOKEN ", 80)
	if strings.Contains(string(body), `"stream":true`) {
		w.Header().Set("content-type", "text/event-stream")
		thinkingEnabled := strings.Contains(string(body), `"thinking":true`) ||
			strings.Contains(string(body), `"reasoning_effort":`) && !strings.Contains(string(body), `"reasoning_effort":"none"`)
		if thinkingEnabled {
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
}

const (
	// chatFailPrompt is the marker that makes the inference upstream reject a
	// completion. The core turns that rejection into its own API error, which is
	// what the degraded-path specs observe in the rendered terminal.
	chatFailPrompt = "FAIL_ME"
	// chatFailToken marks the rejection in the upstream's response body.
	chatFailToken = "CHAT_ERROR_TOKEN"
)

// chatFailureForPrompt maps the injected prompt marker onto the error body the
// upstream answers with.
func chatFailureForPrompt(body string) (string, bool) {
	if strings.Contains(body, chatFailPrompt) {
		return chatFailToken + " fixture upstream rejected the prompt", true
	}
	return "", false
}

func serveEmbeddings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[0.1,0.2,0.3]}]}`)
}

func fixtureInventory() hardware.Inventory {
	return hardware.Inventory{
		OS:           "linux",
		Architecture: "amd64",
		CPU:          hardware.CPUInfo{Model: "Fixture CPU", LogicalCores: 8},
		Accelerators: []hardware.Accelerator{{ID: "cpu", State: "available", Source: "fixture"}},
	}
}

type staticHardware struct {
	inventory hardware.Inventory
}

func (s staticHardware) Inventory(context.Context) (hardware.Inventory, error) {
	return s.inventory, nil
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

func fixtureLiteRTExecutable(root string) (string, error) {
	bin := filepath.Join(root, "litert-runtimes", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		return "", err
	}
	return bin, nil
}

type fakeRuntimeController struct{}

func (fakeRuntimeController) Start(context.Context, control.RuntimeMode, control.RuntimeControlConfig) error {
	return nil
}
func (fakeRuntimeController) Stop(context.Context) error { return nil }
func (fakeRuntimeController) Restart(context.Context, control.RuntimeMode, control.RuntimeControlConfig) error {
	return nil
}
func (fakeRuntimeController) Status() control.RuntimeStatus {
	return control.RuntimeStatus{State: "idle", Upstream: "fixture", Detail: "fixture runtime only"}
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
func (fakeRuntimeInstaller) Delete(context.Context, string) error { return nil }

type fakeBackendProber struct{}

func (fakeBackendProber) Run(context.Context, backendprobe.Request) error { return nil }

type fakeRunnerController struct {
	mu          sync.Mutex
	logs        *server.LogBroadcaster
	upstreamFor func(runnerID string) string
	runners     []control.RunnerSnapshot
	routes      map[string]string
}

const fixtureRestoredRunnerID = "REST-M-1"

func newFakeRunnerController(logs *server.LogBroadcaster, upstreamFor func(string) string) *fakeRunnerController {
	controller := &fakeRunnerController{logs: logs, upstreamFor: upstreamFor, routes: map[string]string{}}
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
			Upstream:   upstreamFor(fixtureRestoredRunnerID),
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

func (c *fakeRunnerController) CreateRunner(_ context.Context, spec control.RunnerSpec) (control.RunnerSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	runner := snapshotFromSpec(spec, "created")
	runner.Upstream = c.upstreamFor(runner.ID)
	// Targeted runner inference only resolves launch-managed healthy runners,
	// so the fake reports health the same way a live managed runner would.
	runner.Health = "healthy"
	c.runners = append(c.runners, runner)
	c.routes[runner.Role] = runner.ID
	if c.logs != nil {
		for i := 0; i < 24; i++ {
			c.logs.Publish("runner:"+runner.ID, "stdout", fmt.Sprintf("%s fixture log %02d", runner.ID, i))
		}
	}
	return runner, nil
}

func (c *fakeRunnerController) UpdateRunner(_ context.Context, id string, patch control.RunnerPatch) (control.RunnerSnapshot, error) {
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

func (c *fakeRunnerController) RouteRunner(_ context.Context, role string, id string) (control.RunnerSnapshot, error) {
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
	if state == "running" {
		c.runners[index].Health = "healthy"
	}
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
