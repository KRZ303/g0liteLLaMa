// Package appboot is the single composition root for the g0liteLLaMa core.
//
// The headless command and the desktop shell share one boot sequence.
package appboot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/account"
	"g0litellama/internal/backendprobe"
	"g0litellama/internal/benchmark"
	"g0litellama/internal/control"
	"g0litellama/internal/launch"
	"g0litellama/internal/launchrecovery"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/server"
	"g0litellama/internal/serviceconfig"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
	webassets "g0litellama/web"
)

// Mode selects which shape of the shared boot sequence runs.
type Mode string

const (
	// ModeHeadless serves the API and web UI without the desktop shell.
	ModeHeadless Mode = "headless"
	// ModeDesktopLauncher starts the installed desktop companion and exits.
	ModeDesktopLauncher Mode = "desktop"
	// ModeDesktopService is the core hosted inside the desktop shell's process.
	ModeDesktopService Mode = "desktop-service"
)

// SelectMode resolves the mutually exclusive launch flags into a Mode.
func SelectMode(headless bool, desktop bool) (Mode, error) {
	selected := 0
	for _, enabled := range []bool{headless, desktop} {
		if enabled {
			selected++
		}
	}
	if selected > 1 {
		return "", errors.New("--headless and --desktop are mutually exclusive")
	}
	switch {
	case desktop:
		return ModeDesktopLauncher, nil
	default:
		return ModeHeadless, nil
	}
}

// Config describes one boot of the core.
type Config struct {
	// Mode selects the boot shape; empty means ModeHeadless.
	Mode Mode
	// ServiceFile supplies the headless listener and declared runners.
	ServiceFile string
	// Addr is the listen address.
	Addr string
	// AppRoot overrides G0LITELLAMA_HOME.
	AppRoot string
	// AllowUnsafeBind permits non-loopback listen addresses.
	AllowUnsafeBind bool
	// AllowEphemeralPort permits port 0 in Addr.
	AllowEphemeralPort bool
	// Upstream is the litert-lm server URL.
	Upstream string
	// LaunchRuntime starts and manages a litert-lm serve child process.
	LaunchRuntime bool
	// RuntimeExe is the path to litert-lm; empty follows the installed selection.
	RuntimeExe string
	// RuntimeHost is the litert-lm serve host.
	RuntimeHost string
	// RuntimePort is the litert-lm serve port.
	RuntimePort int
	// ModelFile is a local .litertlm file to import before serving.
	ModelFile string
	// ModelID is the LiteRT-LM registry model ID.
	ModelID string
	// ImportModel imports ModelFile into the registry when missing.
	ImportModel bool
	// RuntimeVerbose passes --verbose to litert-lm serve.
	RuntimeVerbose bool
	// EmitReadiness writes the readiness record once the HTTP server listens.
	// A parent process waits on that record, so it also reserves stdout for the
	// readiness protocol and defers the default runner start until after it.
	EmitReadiness bool
	// ReadinessWriter receives the readiness record; required when
	// EmitReadiness is set.
	ReadinessWriter io.Writer
	// DesktopDevOrigin is the extra allowed origin for ModeDesktopService.
	DesktopDevOrigin string
	// Embedded marks a desktop core hosted inside the desktop shell's own
	// process. It suppresses the readiness record because no parent process
	// supervises it.
	Embedded bool
	// DesktopSession is the session the desktop shell owns. ModeDesktopService
	// requires one; other modes ignore it.
	DesktopSession *server.DesktopSession
	// NativeHost receives desktop native commands. Nil disables the routes.
	NativeHost server.NativeHost
	// OnListening runs once the listener is bound and serving has started. It
	// receives the exact loopback origin.
	OnListening func(baseURL string)
}

// Boot resolves application artifacts, binds the listen address, and serves
// until ctx is done or the HTTP server exits.
func Boot(ctx context.Context, cfg Config) error {
	if cfg.Mode == "" {
		cfg.Mode = ModeHeadless
	}
	if cfg.Mode == ModeDesktopService {
		cfg.LaunchRuntime = false
	}
	var serviceFile *serviceconfig.File
	if cfg.ServiceFile != "" {
		if cfg.Mode != ModeHeadless {
			return errors.New("a service configuration requires headless mode")
		}
		file, err := serviceconfig.Open(cfg.ServiceFile)
		if err != nil {
			return fmt.Errorf("read service configuration: %w", err)
		}
		if err := validateServiceSettings(file.Config); err != nil {
			return err
		}
		serviceFile = &file
		cfg.Addr = file.Config.Listen.Address
		cfg.AllowUnsafeBind = true
		cfg.LaunchRuntime = false
		cfg.ImportModel = true
	}
	if err := ValidateListenAddr(cfg.Addr, cfg.AllowUnsafeBind, cfg.AllowEphemeralPort); err != nil {
		return err
	}
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	artifacts, err := newApplicationArtifacts(cfg.AppRoot, executablePath)
	if err != nil {
		return fmt.Errorf("resolve application artifacts: %w", err)
	}
	if cfg.Mode == ModeHeadless {
		if _, err := account.NewStore(artifacts.root).Load(); errors.Is(err, account.ErrNoAccount) {
			return errors.New("no account configured. Run g0litellama setup or g0litellama set-password before starting the core")
		} else if err != nil {
			return fmt.Errorf("load account: %w", err)
		}
	}
	followRuntimeSelection := strings.TrimSpace(cfg.RuntimeExe) == ""
	options := applicationOptions{
		mode:                   cfg.Mode,
		serviceFile:            serviceFile,
		artifacts:              artifacts,
		upstream:               cfg.Upstream,
		launchRuntime:          cfg.LaunchRuntime,
		runtimeExe:             cfg.RuntimeExe,
		runtimeHost:            cfg.RuntimeHost,
		runtimePort:            cfg.RuntimePort,
		modelFile:              cfg.ModelFile,
		modelID:                cfg.ModelID,
		importModel:            cfg.ImportModel,
		runtimeVerbose:         cfg.RuntimeVerbose,
		followRuntimeSelection: followRuntimeSelection,
		desktopDevOrigin:       cfg.DesktopDevOrigin,
		emitReadiness:          cfg.EmitReadiness,
		readinessWriter:        cfg.ReadinessWriter,
		embedded:               cfg.Embedded,
		desktopSession:         cfg.DesktopSession,
		nativeHost:             cfg.NativeHost,
		onListening:            cfg.OnListening,
	}
	if cfg.Mode == ModeDesktopService && cfg.Embedded {
		if _, err := account.NewStore(artifacts.root).Load(); errors.Is(err, account.ErrNoAccount) {
			return runDesktopFirstRun(ctx, cfg.Addr, options)
		}
	}
	if options.modelFile == "" {
		options.modelFile = artifacts.defaultModelFile
	}
	return runConfiguredApplication(ctx, cfg.Addr, options)
}

type applicationOptions struct {
	serviceFile            *serviceconfig.File
	mode                   Mode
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
	desktopDevOrigin       string
	// emitReadiness is true when a parent process waits on a readiness record.
	emitReadiness bool
	// readinessWriter receives the readiness record when emitReadiness is set.
	readinessWriter io.Writer
	// embedded marks a desktop core hosted in the shell's own process.
	embedded bool
	// desktopSession is the injected session for an embedded desktop core.
	desktopSession *server.DesktopSession
	// nativeHost receives desktop native commands.
	nativeHost server.NativeHost
	// onListening runs once the listener is bound and serving has started.
	onListening func(baseURL string)
}

type configuredApplication struct {
	ctx                context.Context
	listener           net.Listener
	apiOptions         server.Options
	lifecycle          applicationLifecycle
	restoreIssues      []supervisor.RestoreIssue
	startDefaultRunner func()
}

func prepareConfiguredApplication(ctx context.Context, addr string, options applicationOptions, listener net.Listener) (_ *configuredApplication, resultErr error) {
	logs := server.NewLogBroadcaster(server.ActivityLogCapacity)
	ctx = platform.WithCommandLogs(ctx, logs.CommandWriter)
	if options.launchRuntime && options.followRuntimeSelection {
		selected, err := selectedLiteRTExecutableResult(ctx, options.artifacts.runtimeInstaller, startupRuntimeInspectionTimeout)
		if err != nil {
			return nil, fmt.Errorf("resolve selected managed LiteRT runtime: %w", err)
		}
		options.runtimeExe = selected
	}
	options.runtimeExe = canonicalExistingPath(options.runtimeExe)
	options.modelFile = canonicalExistingPath(options.modelFile)
	emitReadiness := options.emitReadiness && !options.embedded
	commandBus, commandBusCloser, err := newSharedCommandBus(options.artifacts.root)
	if err != nil {
		return nil, fmt.Errorf("open %s persistence: %w", options.mode, err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	statusEvents := server.NewStatusBroadcaster()
	modelCatalog := options.artifacts.modelCatalog
	stdoutTee, stderrTee := terminalLogTees(options.mode, emitReadiness)
	startDefaultRunner := options.serviceFile == nil && shouldStartDefaultRunner(options.mode)
	var supervisorLogf func(string, ...any)
	if options.mode == ModeHeadless {
		supervisorLogf = log.Printf
	}
	registryPersistence := persistRunnerRegistry(commandBus)
	runtimeSupervisor := supervisor.New(supervisor.Config{
		DefaultLiteRT: supervisor.LiteRTConfig{
			Launch:     options.launchRuntime,
			Implicit:   implicitDefaultRunner(options),
			Executable: options.runtimeExe,
			Host:       options.runtimeHost,
			Port:       options.runtimePort,
			Upstream:   options.upstream,
			ModelFile:  options.modelFile,
			ModelID:    options.modelID,
			Verbose:    options.runtimeVerbose,
		},
		DisableDefaultLiteRT: !startDefaultRunner,
		ServiceMode:          options.serviceFile != nil,
		ServiceListenAddr:    addr,
		Logs:                 logs,
		StdoutTee:            stdoutTee,
		StderrTee:            stderrTee,
		ImportModel:          options.importModel,
		Context:              runCtx,
		OnStatusChange: func(supervisor.Snapshot) {
			statusEvents.Publish()
		},
		PersistFirstHealthy: func(registry supervisor.RunnerRegistry) error {
			return registryPersistence.Save(runCtx, registry)
		},
		Logf:             supervisorLogf,
		RunnerRuntimeDir: filepath.Join(options.artifacts.root, "runtime", "runners"),
		LiteRTCacheDir:   litert.CacheDir(options.artifacts.home.SavedLiteRTCache()),
		LlamaCacheDir:    options.artifacts.home.SavedLlamaCache(),
	})
	var serviceRegistry supervisor.RunnerRegistry
	if options.serviceFile != nil {
		serviceRegistry, err = reconcileServiceRegistry(runCtx, *options.serviceFile, options.artifacts, runtimeSupervisor, commandBus.State().RunnerRegistry)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("prepare service runners: %w", err), closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
		}
	}
	if listener == nil {
		listener, err = net.Listen("tcp", addr)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("listen on %s: %w", addr, err), closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
		}
		defer func() {
			if resultErr != nil {
				_ = listener.Close()
			}
		}()
	}
	if options.mode == ModeDesktopService {
		if err := validateDesktopDevOriginHost(options.desktopDevOrigin, desktopBaseURL(listener)); err != nil {
			return nil, errors.Join(err, closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
		}
	}
	var restoreIssues []supervisor.RestoreIssue
	if options.serviceFile == nil {
		restoreIssues = restoreRunnerRegistry(runtimeSupervisor, commandBus.State().RunnerRegistry, startDefaultRunner)
	} else {
		restoreIssues = runtimeSupervisor.RestoreRegistry(serviceRegistry)
		if err := initializeServiceSettings(runCtx, commandBus, options.serviceFile.Config); err != nil {
			return nil, errors.Join(fmt.Errorf("seed service settings: %w", err), closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
		}
		if err := registryPersistence.Save(runCtx, runtimeSupervisor.RunnerRegistry()); err != nil {
			return nil, errors.Join(fmt.Errorf("save service runner registry: %w", err), closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
		}
	}
	if !emitReadiness {
		logRestoreIssues(restoreIssues)
	}

	initialUpstream := options.upstream
	if routedUpstream, ok := runtimeSupervisor.UpstreamForPath("/v1/chat/completions"); ok {
		initialUpstream = routedUpstream
	} else if status := runtimeSupervisor.LegacyStatus(); status.Upstream != "" {
		initialUpstream = status.Upstream
	}
	if initialUpstream == "" {
		initialUpstream = platform.DefaultUpstreamURL
	}
	upstreamProxy, err := proxy.New(initialUpstream)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("create upstream proxy: %w", err), closeStartupResources(cancel, runtimeSupervisor, commandBusCloser))
	}
	upstreamProxy.SetRunnerTargetResolver(proxyTargetResolver(runtimeSupervisor))

	runtimeController := supervisoradapter.NewRuntimeController(runtimeSupervisor).WithRegistryPersistence(registryPersistence)
	liteRTDefaults := liteRTDefaultsResolver(runCtx, options.artifacts.runtimeInstaller, options.followRuntimeSelection, options.runtimeExe, options.modelFile)
	runnerController := supervisoradapter.NewRunnerController(runtimeSupervisor, liteRTDefaults).WithRegistryPersistence(registryPersistence)
	runtimeInstaller := options.artifacts.runtimeInstaller
	backendOverrides := control.NewBackendOverrides(options.artifacts.backendConfigPath, commandBus)
	maintenance := control.NewMaintenanceService(control.MaintenanceOptions{
		CommandBus:          commandBus,
		BackendConfigPath:   options.artifacts.backendConfigPath,
		ModelCatalog:        modelCatalog,
		RunnerController:    runnerController,
		ResetRunnerRegistry: runnerController.ResetRunnerRegistry,
	})
	benchmarkService := benchmark.NewService(nil)
	backendProber := backendprobe.New(backendprobe.Config{
		Root:              options.artifacts.root,
		BackendConfigPath: options.artifacts.backendConfigPath,
		RuntimeLister:     runtimeInstaller,
		LiteRTCacheDir:    options.artifacts.home.SavedLiteRTCache(),
		LlamaCacheDir:     options.artifacts.home.SavedLlamaCache(),
		ManagedLiteRT: func(ctx context.Context) (backendprobe.ManagedRuntime, error) {
			selected, err := runtimeInstaller.SelectedLiteRT(ctx)
			if err != nil {
				return backendprobe.ManagedRuntime{}, err
			}
			return backendprobe.ManagedRuntime{
				Executable: selected.Executable, Model: options.modelFile, ModelID: options.modelID, Identity: selected.Identity,
			}, nil
		},
	})
	operations := control.NewOperations(control.OperationsOptions{
		Context:          runCtx,
		CommandBus:       commandBus,
		RunnerController: runnerController,
		ModelCatalog:     modelCatalog,
		RuntimeInstaller: runtimeInstaller,
		BackendProber:    backendProber,
		Maintenance:      maintenance,
		Benchmark:        benchmarkService,
	})
	launchService := launch.NewService(launch.Config{
		Models:            modelCatalog.Entries,
		RuntimeCandidates: runtimeInstaller.List,
		Runners:           runnerController.Snapshot,
		Profiles: func() []launch.Profile {
			settings := store.EffectiveSettings(commandBus.State())
			profiles := make([]launch.Profile, len(settings.WizardProfiles))
			for index, profile := range settings.WizardProfiles {
				profiles[index] = launchProfileFromStore(profile)
			}
			return profiles
		},
		DefaultProfile: func() launch.Profile {
			return launchProfileFromStore(store.EffectiveSettings(commandBus.State()).WizardDefaults)
		},
		SaveProfile: func(profile launch.Profile) error {
			_, err := commandBus.Dispatch(runCtx, store.ActionEnvelope{
				Type:    store.ActionTypeWizard,
				Source:  store.SourceAPI,
				Payload: store.MustPayload(store.WizardStatePayload{Profile: storeProfileFromLaunch(profile)}),
			})
			return err
		},
		ResetProfile: func(key launch.ProfileKey) error {
			_, err := commandBus.Dispatch(runCtx, store.ActionEnvelope{
				Type:   store.ActionTypeWizard,
				Source: store.SourceAPI,
				Payload: store.MustPayload(store.WizardStatePayload{
					Profile: storeProfileFromLaunch(launch.Profile{
						Runtime: key.Runtime,
						Backend: key.Backend,
						Device:  key.Device,
						Role:    key.Role,
					}),
					ResetProfile: true,
				}),
			})
			return err
		},
		LiteRTExecutable: func() string {
			executable, _ := liteRTDefaults()
			return executable
		},
		LlamaRuntimeRoot:  options.artifacts.llamaRuntimeRoot,
		LlamaCacheDir:     options.artifacts.home.SavedLlamaCache(),
		BackendConfigPath: options.artifacts.backendConfigPath,
		PortBusy:          launch.PortIsBusy,
		RunnerRuntimeDir:  filepath.Join(options.artifacts.root, "runtime", "runners"),
	})
	allowedRecoveryExecutables := managedRunnerExecutables(runCtx, runtimeInstaller, runnerController, liteRTDefaults)
	launchRecovery := launchrecovery.New(launchrecovery.Options{
		AllowedExecutables: allowedRecoveryExecutables,
	})

	apiOptions := appServerOptions(listener, options)
	apiOptions.Proxy = upstreamProxy
	apiOptions.RuntimeController = runtimeController
	apiOptions.RunnerController = runnerController
	apiOptions.Logs = logs
	apiOptions.StatusEvents = statusEvents
	apiOptions.ModelCatalog = modelCatalog
	apiOptions.RuntimeInstaller = runtimeInstaller
	apiOptions.Operations = operations
	apiOptions.Benchmark = benchmarkService
	apiOptions.CommandBus = commandBus
	apiOptions.Maintenance = maintenance
	apiOptions.LaunchService = launchService
	apiOptions.LaunchRecovery = launchRecovery
	apiOptions.BackendConfigPath = options.artifacts.backendConfigPath
	apiOptions.BackendOverrides = backendOverrides
	apiOptions.BackendReporter = func(ctx context.Context) ([]server.BackendStatus, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		status, err := runtimeconfig.Load(options.artifacts.backendConfigPath)
		if err != nil {
			return nil, fmt.Errorf("load backend probe evidence: %w", err)
		}
		return server.ReportBackends(status), nil
	}
	apiOptions.MultimodalRunner = func(
		ctx context.Context,
		request server.MultimodalRunRequest,
	) (server.MultimodalRunResponse, error) {
		config := runtimeSupervisor.DefaultLiteRTConfig()
		ctx = platform.WithCommandLogSource(ctx, "runner:"+supervisor.DefaultMainRunnerID)
		return server.RunLiteRTMultimodal(ctx, server.LiteRTMultimodalConfig{
			RuntimeExe:       config.Executable,
			ModelFile:        config.ModelFile,
			ModelID:          config.ModelID,
			HuggingFaceToken: config.HuggingFaceToken,
			ImportModel:      config.ImportModel,
			CacheDir:         litert.CacheDir(options.artifacts.home.SavedLiteRTCache()),
		}, request)
	}
	if options.serviceFile != nil {
		apiOptions.AccessPolicy = options.serviceFile.Config.Policy
		apiOptions.FileRunners = fileRunnerSource(*options.serviceFile, options.artifacts, runtimeSupervisor)
	}
	app := &configuredApplication{
		ctx:           runCtx,
		listener:      listener,
		apiOptions:    apiOptions,
		restoreIssues: restoreIssues,
		lifecycle: applicationLifecycle{
			cancel:            cancel,
			runtimeSupervisor: runtimeSupervisor,
			operations:        operations,
			commandBusCloser:  commandBusCloser,
			shutdownTimeout:   applicationShutdownTimeout,
		},
	}
	if startDefaultRunner {
		app.startDefaultRunner = func() {
			if err := runtimeSupervisor.StartRunner(runCtx, supervisor.DefaultMainRunnerID); err != nil {
				log.Printf("litert-lm runtime is not ready: %v", err)
			}
		}
	}
	return app, nil
}

func appServerOptions(listener net.Listener, options applicationOptions) server.Options {
	var allowedOrigins []string
	if options.mode == ModeDesktopService && options.desktopDevOrigin != "" {
		allowedOrigins = []string{options.desktopDevOrigin}
	}
	return server.Options{
		AllowedOrigins:    allowedOrigins,
		Account:           account.NewStore(options.artifacts.root),
		DesktopSession:    options.desktopSession,
		ServeUI:           true,
		UIAssets:          webassets.Assets(),
		AllowDevScripts:   options.desktopDevOrigin != "",
		NativeHost:        options.nativeHost,
		HostConfiguration: options.artifacts.hostConfiguration,
		ListenerAddr:      listener.Addr().String(),
	}
}

func runConfiguredApplication(ctx context.Context, addr string, options applicationOptions) error {
	if options.mode == ModeDesktopService && options.desktopSession == nil {
		return errors.New("desktop service mode requires a desktop session")
	}
	if options.desktopSession != nil {
		defer options.desktopSession.Close()
	}
	app, err := prepareConfiguredApplication(ctx, addr, options, nil)
	if err != nil {
		return err
	}
	listener := app.listener
	defer listener.Close()
	lifecycle := app.lifecycle
	lifecycle.apiServer = server.New(app.apiOptions)

	// An embedded desktop core has no parent waiting on a readiness record.
	emitReadiness := options.emitReadiness && !options.embedded
	if app.startDefaultRunner != nil && !emitReadiness && !options.embedded {
		// Foreground core: nothing waits on a readiness budget, and the listener
		// must not answer before the runtime is up, so callers never see an
		// "available" status ahead of a serving runtime. Failure is non-fatal.
		app.startDefaultRunner()
	}

	lifecycle.httpServer, lifecycle.serverDone = serveHTTP(app.ctx, listener, lifecycle.apiServer.Handler())

	if emitReadiness {
		if err := writeReadinessRecord(options.readinessWriter, listener); err != nil {
			return errors.Join(fmt.Errorf("%s: %w", readinessFailureLabel(options.mode), err), lifecycle.Close())
		}
		logRestoreIssues(app.restoreIssues)
		if app.startDefaultRunner != nil {
			// Supervised core: the managed runtime starts only after the server
			// is listening and readiness is on the wire, because model load can
			// take minutes and must never gate the parent's readiness budget.
			// Failure stays non-fatal.
			runnerStartDone := make(chan struct{})
			lifecycle.runnerStartDone = runnerStartDone
			go func() {
				defer close(runnerStartDone)
				app.startDefaultRunner()
			}()
		}
	} else {
		if options.mode == ModeHeadless {
			log.Printf("g0liteLLaMa web UI: %s/", desktopBaseURL(listener))
		} else {
			log.Printf("g0liteLLaMa listening on %s", desktopBaseURL(listener))
		}
		if options.embedded && app.startDefaultRunner != nil {
			// The embedded shell must show its window before a model load can
			// delay startup, so the managed runtime starts asynchronously.
			runnerStartDone := make(chan struct{})
			lifecycle.runnerStartDone = runnerStartDone
			go func() {
				defer close(runnerStartDone)
				app.startDefaultRunner()
			}()
		}
	}

	if options.serviceFile != nil {
		lifecycle.runnerStartDone = startServiceRunners(app.ctx, lifecycle.runtimeSupervisor, options.serviceFile.Config.Runners)
	}

	if options.embedded && options.onListening != nil {
		options.onListening(desktopBaseURL(listener))
	}

	var runErr error
	select {
	case <-app.ctx.Done():
	case runErr = <-lifecycle.serverDone:
	}
	return errors.Join(runErr, lifecycle.Close())
}

func serveHTTP(ctx context.Context, listener net.Listener, handler http.Handler) (*http.Server, <-chan error) {
	httpServer := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	done := make(chan error, 1)
	go func() {
		err := httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
		close(done)
	}()
	return httpServer, done
}

func canonicalExistingPath(path string) string {
	path = strings.TrimSpace(path)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

// terminalLogTees decides where managed-runtime output is mirrored. When this
// process emits a readiness record on stdout, stdout belongs to the readiness
// protocol alone and managed-runtime output must never share that pipe or it
// corrupts the record the parent parses.
func terminalLogTees(mode Mode, emitsReadiness bool) (io.Writer, io.Writer) {
	if mode == ModeHeadless {
		if emitsReadiness {
			return os.Stderr, os.Stderr
		}
		return os.Stdout, os.Stderr
	}
	return nil, nil
}

func shouldStartDefaultRunner(mode Mode) bool {
	return mode == ModeHeadless
}

func implicitDefaultRunner(options applicationOptions) bool {
	return !options.launchRuntime && options.upstream == "" &&
		(options.runtimeHost == "" || options.runtimeHost == litert.DefaultRuntimeHost) &&
		(options.runtimePort == 0 || options.runtimePort == litert.DefaultRuntimePort)
}

func restoreRunnerRegistry(runtimeSupervisor *supervisor.Supervisor, registry store.RunnerRegistry, keepDefault bool) []supervisor.RestoreIssue {
	if keepDefault {
		return supervisoradapter.RestoreRunnerRegistryKeepingDefault(runtimeSupervisor, registry)
	}
	return supervisoradapter.RestoreRunnerRegistry(runtimeSupervisor, registry)
}

// logRestoreIssues reports restored runners the supervisor could not rebuild.
// It runs after the readiness record when this boot emits one, so no ordinary
// log line ever precedes the record a parent parses.
func logRestoreIssues(issues []supervisor.RestoreIssue) {
	for _, issue := range issues {
		log.Printf("runner registry restore runner=%q: %v", issue.RunnerID, issue.Err)
	}
}

func proxyTargetResolver(runtimeSupervisor *supervisor.Supervisor) proxy.RunnerTargetResolver {
	return func(r *http.Request) (proxy.Target, bool) {
		runner, ok := runtimeSupervisor.RoutedRunnerForPath(r.URL.Path)
		return proxy.Target{
			Upstream: runner.Upstream,
			Runtime:  string(runner.Runtime),
			ModelID:  runner.ModelID,
			Managed:  runner.Launch,
		}, ok
	}
}

// ValidateListenAddr rejects listen addresses the core refuses to bind.
func ValidateListenAddr(addr string, allowUnsafeBind bool, allowEphemeral bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	portNumber, err := strconv.Atoi(port)
	minimumPort := 1
	if allowEphemeral {
		minimumPort = 0
	}
	if err != nil || portNumber < minimumPort || portNumber > 65535 {
		return fmt.Errorf("invalid listen address %q: port must be %d-65535", addr, minimumPort)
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
