package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/server"
	"g0litellama/internal/store"
	"g0litellama/internal/store/sqlite"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
	"g0litellama/internal/tui"
)

type launchMode string

const (
	g0liteLLaMaModeTUI      launchMode = "tui"
	g0liteLLaMaModeHeadless launchMode = "headless"
)

func main() {
	addr := flag.String("addr", platform.DefaultListenAddr, "g0liteLLaMa listen address")
	appRoot := flag.String("app-root", "", "application home; overrides G0LITELLAMA_HOME and defaults to ~/.g0liteLLaMa")
	allowUnsafeBind := flag.Bool("allow-unsafe-bind", false, "allow non-loopback listen address; unsafe, do not expose this localhost-only command API to a LAN")
	upstream := flag.String("upstream", platform.DefaultUpstreamURL, "litert-lm server URL")
	launchRuntime := flag.Bool("launch-runtime", true, "start and manage a litert-lm serve child process")
	runtimeExe := flag.String("runtime-exe", "", "path to litert-lm executable; defaults to PATH or bundled executable")
	runtimeHost := flag.String("runtime-host", litert.DefaultRuntimeHost, "litert-lm serve host")
	runtimePort := flag.Int("runtime-port", litert.DefaultRuntimePort, "litert-lm serve port")
	modelFile := flag.String("model-file", "", "local .litertlm file to import before serving; defaults under the configured model folder")
	modelID := flag.String("model-id", litert.DefaultModelID, "LiteRT-LM registry model ID")
	importModel := flag.Bool("import-model", true, "import -model-file into the LiteRT-LM registry when missing")
	runtimeVerbose := flag.Bool("runtime-verbose", false, "pass --verbose to litert-lm serve")
	headless := flag.Bool("headless", false, "run without the interactive terminal UI")
	flag.Parse()
	if err := validateListenAddr(*addr, *allowUnsafeBind); err != nil {
		log.Fatal(err)
	}
	executablePath, err := os.Executable()
	if err != nil {
		log.Fatalf("resolve executable path: %v", err)
	}
	artifacts, err := newApplicationArtifacts(*appRoot, executablePath)
	if err != nil {
		log.Fatalf("resolve application artifacts: %v", err)
	}
	if *modelFile == "" {
		*modelFile = artifacts.defaultModelFile
	}
	followRuntimeSelection := strings.TrimSpace(*runtimeExe) == ""
	if followRuntimeSelection {
		*runtimeExe = selectedLiteRTExecutable(artifacts.runtimeInstaller)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = runApplication(ctx, *addr, func(ctx context.Context, listener net.Listener) error {
		return runConfiguredApplication(ctx, listener, applicationOptions{
			mode:                   g0liteLLaMaMode(*headless),
			artifacts:              artifacts,
			upstream:               *upstream,
			launchRuntime:          *launchRuntime,
			runtimeExe:             *runtimeExe,
			runtimeHost:            *runtimeHost,
			runtimePort:            *runtimePort,
			modelFile:              *modelFile,
			modelID:                *modelID,
			importModel:            *importModel,
			runtimeVerbose:         *runtimeVerbose,
			followRuntimeSelection: followRuntimeSelection,
		})
	})
	if err != nil {
		log.Fatal(err)
	}
}

type applicationOptions struct {
	mode                   launchMode
	artifacts              applicationArtifacts
	upstream               string
	launchRuntime          bool
	runtimeExe             string
	runtimeHost            string
	runtimePort            int
	modelFile              string
	modelID                string
	importModel            bool
	runtimeVerbose         bool
	followRuntimeSelection bool
}

func runApplication(ctx context.Context, addr string, start func(context.Context, net.Listener) error) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	defer listener.Close()
	return start(ctx, listener)
}

func runConfiguredApplication(ctx context.Context, listener net.Listener, options applicationOptions) error {
	runCtx, cancel := context.WithCancel(ctx)
	logs := server.NewLogBroadcaster(512)
	statusEvents := server.NewStatusBroadcaster()
	modelCatalog := options.artifacts.modelCatalog
	stdoutTee, stderrTee := terminalLogTees(options.mode)
	startDefaultRunner := shouldStartDefaultRunner(options.mode)
	commandBus, commandBusCloser := newSharedCommandBus(options.artifacts.root)
	if options.mode == g0liteLLaMaModeTUI {
		if err := prepareInteractiveCommandBus(runCtx, commandBus); err != nil {
			return errors.Join(fmt.Errorf("prepare fresh interactive state: %w", err), closeStartupResources(cancel, nil, commandBusCloser))
		}
	}
	var supervisorLogf func(string, ...any)
	if options.mode == g0liteLLaMaModeHeadless {
		supervisorLogf = log.Printf
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch:     options.launchRuntime,
			Executable: options.runtimeExe,
			Host:       options.runtimeHost,
			Port:       options.runtimePort,
			Upstream:   options.upstream,
			ModelFile:  options.modelFile,
			ModelID:    options.modelID,
			Verbose:    options.runtimeVerbose,
		},
		DisableDefaultLiteRT: !startDefaultRunner,
		Logs:                 logs,
		StdoutTee:            stdoutTee,
		StderrTee:            stderrTee,
		ImportModel:          options.importModel,
		Context:              runCtx,
		OnStatusChange: func(supervisor.Snapshot) {
			statusEvents.Publish()
		},
		Logf: supervisorLogf,
	})
	for _, issue := range restoreRunnerRegistry(runtimeSupervisor, commandBus.State().RunnerRegistry, startDefaultRunner) {
		log.Printf("runner registry restore runner=%q: %v", issue.RunnerID, issue.Err)
	}

	initialUpstream := options.upstream
	if routedUpstream, ok := runtimeSupervisor.UpstreamForPath("/v1/chat/completions"); ok {
		initialUpstream = routedUpstream
	} else if status := runtimeSupervisor.LegacyStatus(); status.Upstream != "" {
		initialUpstream = status.Upstream
	}
	upstreamProxy, err := proxy.New(initialUpstream)
	if err != nil {
		return errors.Join(fmt.Errorf("create upstream proxy: %w", err), closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
	}
	upstreamProxy.SetTargetResolver(proxyTargetResolver(runtimeSupervisor))

	registryPersistence := persistRunnerRegistry(commandBus)
	runtimeController := supervisoradapter.NewRuntimeController(runtimeSupervisor).WithRegistryPersistence(registryPersistence)
	liteRTDefaults := liteRTDefaultsResolver(options.artifacts.runtimeInstaller, options.followRuntimeSelection, options.runtimeExe, options.modelFile)
	runnerController := supervisoradapter.NewRunnerController(runtimeSupervisor, liteRTDefaults).WithRegistryPersistence(registryPersistence)
	runtimeInstaller := options.artifacts.runtimeInstaller
	backendProber := options.artifacts.backendProber
	maintenance := control.NewMaintenanceService(control.MaintenanceOptions{
		CommandBus:        commandBus,
		BackendConfigPath: options.artifacts.backendConfigPath,
		ModelCatalog:      modelCatalog,
		RunnerController:  runnerController,
	})
	operations := control.NewOperations(control.OperationsOptions{
		Context:          runCtx,
		CommandBus:       commandBus,
		RunnerController: runnerController,
		ModelCatalog:     modelCatalog,
		RuntimeInstaller: runtimeInstaller,
		BackendProber:    backendProber,
		Maintenance:      maintenance,
	})

	apiServer := server.New(server.Options{
		Proxy:             upstreamProxy,
		RuntimeController: runtimeController,
		RunnerController:  runnerController,
		Logs:              logs,
		StatusEvents:      statusEvents,
		ModelCatalog:      modelCatalog,
		RuntimeInstaller:  runtimeInstaller,
		Operations:        operations,
		CommandBus:        commandBus,
		Maintenance:       maintenance,
		BackendConfigPath: options.artifacts.backendConfigPath,
		BackendReporter: func(ctx context.Context) ([]server.BackendStatus, error) {
			status := runtimeSupervisor.LegacyStatus()
			return server.ReportBackends(ctx, status.Upstream, status.ModelID)
		},
		MultimodalRunner: func(
			ctx context.Context,
			request server.MultimodalRunRequest,
		) (server.MultimodalRunResponse, error) {
			config := runtimeSupervisor.DefaultLiteRTConfig()
			return server.RunLiteRTMultimodal(ctx, server.LiteRTMultimodalConfig{
				RuntimeExe:       config.Executable,
				ModelFile:        config.ModelFile,
				ModelID:          config.ModelID,
				HuggingFaceToken: config.HuggingFaceToken,
				ImportModel:      config.ImportModel,
			}, request)
		},
	})
	httpServer := &http.Server{
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	lifecycle := applicationLifecycle{
		cancel:            cancel,
		apiServer:         apiServer,
		httpServer:        httpServer,
		runtimeSupervisor: runtimeSupervisor,
		operations:        operations,
		commandBusCloser:  commandBusCloser,
		shutdownTimeout:   5 * time.Second,
	}

	if startDefaultRunner {
		if err := runtimeSupervisor.StartRunner(runCtx, supervisor.DefaultMainRunnerID); err != nil {
			log.Printf("litert-lm runtime is not ready: %v", err)
		}
	}

	log.Printf("g0liteLLaMa listening on http://%s", listener.Addr())
	serverDone := make(chan error, 1)
	lifecycle.serverDone = serverDone
	go func() {
		err := httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serverDone <- err
		close(serverDone)
	}()

	var runErr error
	if options.mode == g0liteLLaMaModeTUI {
		tuiDone := make(chan error, 1)
		lifecycle.tuiDone = tuiDone
		go func() {
			err := tui.Run(runCtx, runtimeController, runnerController, server.AdaptLogSource(logs), modelCatalog, tui.WithCommandBus(commandBus), tui.WithMaintenanceService(maintenance), tui.WithRuntimeInstaller(runtimeInstaller), tui.WithLiteRTExecutable(func() string {
				executable, _ := liteRTDefaults()
				return executable
			}), tui.WithOperations(operations), tui.WithRuntimeDiscoveryPaths(options.artifacts.llamaRuntimeRoot, options.artifacts.backendConfigPath), tui.WithApplicationHome(options.artifacts.home))
			if errors.Is(err, context.Canceled) {
				err = nil
			}
			tuiDone <- err
			close(tuiDone)
		}()
		select {
		case <-runCtx.Done():
		case runErr = <-serverDone:
		case runErr = <-tuiDone:
		}
	} else {
		select {
		case <-runCtx.Done():
		case runErr = <-serverDone:
		}
	}
	return errors.Join(runErr, lifecycle.Close())
}

type applicationArtifacts struct {
	root              string
	home              platform.ApplicationHome
	defaultModelFile  string
	llamaRuntimeRoot  string
	backendConfigPath string
	modelCatalog      *catalog.Catalog
	runtimeInstaller  *runtimeinstaller.Installer
	backendProber     *backendprobe.Prober
}

func newApplicationArtifacts(explicitRoot string, executablePath string, installerConfigs ...runtimeinstaller.Config) (applicationArtifacts, error) {
	home, err := platform.ResolveApplicationHome(explicitRoot, executablePath)
	if err != nil {
		return applicationArtifacts{}, err
	}
	root := home.Path
	modelRoot := home.ModelPath
	if modelRoot == "" {
		modelRoot = filepath.Join(root, "models")
	}
	llamaRuntimeRoot := filepath.Join(root, "llama-runtimes")
	backendConfigPath := runtimeconfig.DefaultPath(root)
	if envRoot := strings.TrimSpace(os.Getenv("LLAMA_RUNTIME_ROOT")); envRoot != "" {
		llamaRuntimeRoot = applicationRelativePath(root, envRoot)
	}
	if envPath := strings.TrimSpace(os.Getenv("RUNTIME_BACKEND_CONFIG")); envPath != "" {
		backendConfigPath = applicationRelativePath(root, envPath)
	}
	installerConfig := runtimeinstaller.Config{}
	if len(installerConfigs) > 0 {
		installerConfig = installerConfigs[0]
	}
	installerConfig.Root = root
	installer := runtimeinstaller.New(installerConfig)
	return applicationArtifacts{
		root:              root,
		home:              home,
		defaultModelFile:  filepath.Join(modelRoot, litert.DefaultModelDirectory, litert.DefaultModelFileName),
		llamaRuntimeRoot:  llamaRuntimeRoot,
		backendConfigPath: backendConfigPath,
		modelCatalog:      catalog.NewDefault(modelRoot),
		runtimeInstaller:  installer,
		backendProber: backendprobe.New(backendprobe.Config{
			Root:              root,
			BackendConfigPath: backendConfigPath,
			RuntimeLister:     installer,
		}),
	}, nil
}

func applicationRelativePath(root string, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}

func selectedLiteRTExecutable(installer *runtimeinstaller.Installer) string {
	candidates, err := installer.List(context.Background())
	if err != nil {
		return ""
	}
	return runtimeinstaller.SelectedLiteRTExecutable(candidates)
}

func liteRTDefaultsResolver(installer *runtimeinstaller.Installer, followSelection bool, fallbackExecutable string, modelPath string) func() (string, string) {
	return func() (string, string) {
		executable := fallbackExecutable
		if followSelection {
			if selected := selectedLiteRTExecutable(installer); selected != "" {
				executable = selected
			}
		}
		return executable, modelPath
	}
}

func g0liteLLaMaMode(headless bool) launchMode {
	if headless {
		return g0liteLLaMaModeHeadless
	}
	return g0liteLLaMaModeTUI
}

func validateListenAddr(addr string, allowUnsafeBind bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("invalid listen address %q: port must be 1-65535", addr)
	}
	if strings.TrimSpace(host) != host {
		return fmt.Errorf("invalid listen address %q: host must not contain leading or trailing whitespace", addr)
	}
	if allowUnsafeBind {
		return nil
	}

	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("unsafe listen address %q: use a loopback address or pass -allow-unsafe-bind", addr)
}

func terminalLogTees(mode launchMode) (io.Writer, io.Writer) {
	if mode == g0liteLLaMaModeHeadless {
		return os.Stdout, os.Stderr
	}
	return nil, nil
}

type applicationLifecycle struct {
	cancel            context.CancelFunc
	apiServer         *server.Server
	httpServer        *http.Server
	runtimeSupervisor *supervisor.Supervisor
	operations        control.Operations
	commandBusCloser  io.Closer
	serverDone        <-chan error
	tuiDone           <-chan error
	shutdownTimeout   time.Duration
}

func closeStartupResources(cancel context.CancelFunc, runtimeSupervisor *supervisor.Supervisor, commandBusCloser io.Closer) error {
	if cancel != nil {
		cancel()
	}
	if runtimeSupervisor != nil {
		runtimeSupervisor.Close()
	}
	if commandBusCloser != nil {
		return commandBusCloser.Close()
	}
	return nil
}

func (a applicationLifecycle) Close() error {
	if a.cancel != nil {
		a.cancel()
	}
	if a.runtimeSupervisor != nil {
		a.runtimeSupervisor.Close()
	}
	if a.operations != nil {
		a.operations.Close()
	}
	if a.apiServer != nil {
		a.apiServer.Close()
	}

	var shutdownErr error
	if a.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
		shutdownErr = a.httpServer.Shutdown(ctx)
		cancel()
		if shutdownErr != nil {
			shutdownErr = errors.Join(shutdownErr, a.httpServer.Close())
		}
	}
	serverErr := joinApplicationGoroutine("HTTP server", a.serverDone)
	tuiErr := joinApplicationGoroutine("TUI", a.tuiDone)

	var runnerErr error
	if a.runtimeSupervisor != nil {
		ctx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
		runnerErr = closeManagedRunners(ctx, a.runtimeSupervisor)
		cancel()
	}
	var persistenceErr error
	if a.commandBusCloser != nil {
		persistenceErr = a.commandBusCloser.Close()
	}
	return errors.Join(shutdownErr, serverErr, tuiErr, runnerErr, persistenceErr)
}

func joinApplicationGoroutine(name string, done <-chan error) error {
	if done == nil {
		return nil
	}
	var joined error
	for err := range done {
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
			joined = errors.Join(joined, fmt.Errorf("%s: %w", name, err))
		}
	}
	return joined
}

func closeManagedRunners(ctx context.Context, runtimeSupervisor *supervisor.Supervisor) error {
	var joined error
	for _, runner := range runtimeSupervisor.Snapshot().Runners {
		if !runner.Launch {
			continue
		}
		if _, err := runtimeSupervisor.CloseRunner(ctx, runner.ID); err != nil && !errors.Is(err, context.Canceled) {
			joined = errors.Join(joined, fmt.Errorf("close runner %s: %w", runner.ID, err))
		}
	}
	return joined
}

// newSharedCommandBus constructs the shared CommandBus with SQLite persistence
// for use by both the HTTP server and the TUI. Returns nil closer if
// persistence cannot be opened.
func newSharedCommandBus(root string) (*store.CommandBus, io.Closer) {
	dbPath, err := sqlite.DBPathForRoot(root)
	if err != nil {
		log.Printf("persistence: resolve db path: %v — continuing without persistence", err)
		return store.NewCommandBus(store.AppState{}), nil
	}
	bus, s := sqlite.NewCommandBus(dbPath, log.Printf)
	if s == nil {
		return bus, nil
	}
	return bus, sharedCommandBusCloser{bus: bus, store: s}
}

func prepareInteractiveCommandBus(ctx context.Context, commandBus *store.CommandBus) error {
	settings := store.EffectiveSettings(commandBus.State())
	if err := commandBus.Reset(ctx); err != nil {
		return err
	}
	stream := settings.ChatDefaults.Stream
	thinking := settings.ChatDefaults.Thinking
	profiles := settings.WizardProfiles
	_, err := commandBus.Dispatch(ctx, store.ActionEnvelope{
		Type:   store.ActionTypeSettingsUpdate,
		Source: store.SourceSystem,
		Payload: store.MustPayload(store.SettingsUpdatePayload{
			ChatDefaults: &store.ChatSettingsPatch{
				TargetRole: settings.ChatDefaults.TargetRole,
				Stream:     &stream,
				Thinking:   &thinking,
			},
			WizardDefaults: &store.WizardSettingsPatch{
				Runtime:         settings.WizardDefaults.Runtime,
				Backend:         settings.WizardDefaults.Backend,
				Role:            settings.WizardDefaults.Role,
				Device:          settings.WizardDefaults.Device,
				Variant:         settings.WizardDefaults.Variant,
				ModelID:         settings.WizardDefaults.ModelID,
				OffloadMode:     settings.WizardDefaults.OffloadMode,
				OptionOverrides: settings.WizardDefaults.OptionOverrides,
				CustomArgs:      settings.WizardDefaults.CustomArgs,
				RemovedDefaults: settings.WizardDefaults.RemovedDefaults,
			},
			WizardProfiles: &profiles,
			UI:             &store.UISettingsPatch{ActiveTab: settings.UI.ActiveTab},
		}),
	})
	return err
}

func persistRunnerRegistry(commandBus *store.CommandBus) supervisoradapter.RegistryPersistence {
	return func(ctx context.Context, registry store.RunnerRegistry) error {
		_, err := commandBus.Dispatch(ctx, store.ActionEnvelope{
			Type:    store.ActionTypeRunnerRegistrySet,
			Source:  store.SourceSystem,
			Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: registry}),
		})
		return err
	}
}

type sharedCommandBusCloser struct {
	bus   *store.CommandBus
	store io.Closer
}

func (c sharedCommandBusCloser) Close() error {
	var busErr error
	if c.bus != nil {
		busErr = c.bus.Close()
	}
	var storeErr error
	if c.store != nil {
		storeErr = c.store.Close()
	}
	return errors.Join(busErr, storeErr)
}

func shouldStartDefaultRunner(mode launchMode) bool {
	return mode == g0liteLLaMaModeHeadless
}

func restoreRunnerRegistry(runtimeSupervisor *supervisor.Supervisor, registry store.RunnerRegistry, keepDefault bool) []supervisor.RestoreIssue {
	if keepDefault {
		return supervisoradapter.RestoreRunnerRegistryKeepingDefault(runtimeSupervisor, registry)
	}
	return supervisoradapter.RestoreRunnerRegistry(runtimeSupervisor, registry)
}

func proxyTargetResolver(runtimeSupervisor *supervisor.Supervisor) proxy.TargetResolver {
	return func(r *http.Request) (string, bool) {
		return runtimeSupervisor.UpstreamForPath(r.URL.Path)
	}
}
