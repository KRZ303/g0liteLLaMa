package appboot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"

	"g0litellama/internal/catalog"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/server"
	"g0litellama/internal/serviceconfig"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

func reconcileServiceRegistry(ctx context.Context, file serviceconfig.File, artifacts applicationArtifacts, runtime *supervisor.Supervisor, saved store.RunnerRegistry) (supervisor.RunnerRegistry, error) {
	registry := supervisoradapter.ToSupervisorRunnerRegistry(saved)
	if registry.Version != 0 && registry.Version != supervisor.RunnerRegistryVersion {
		return supervisor.RunnerRegistry{}, fmt.Errorf("unsupported runner registry version %d", registry.Version)
	}
	registry.Version = supervisor.RunnerRegistryVersion
	declared := make(map[string]supervisor.RunnerDefinition, len(file.Config.Runners))
	resolver := serviceArtifacts{file: file, application: artifacts}
	for index, runner := range file.Config.Runners {
		definition := resolver.runner(ctx, runner)
		if err := runtime.ValidateFileRunner(definition); err != nil {
			return supervisor.RunnerRegistry{}, fmt.Errorf("runners[%d] (%s): %w", index, runner.ID, err)
		}
		declared[runner.ID] = definition
	}

	retained := registry.Runners[:0]
	for _, existing := range registry.Runners {
		if existing.ID == supervisor.DefaultMainRunnerID && existing.RunnerOrigin == supervisor.RunnerOriginBootDefault {
			continue
		}
		if replacement, exists := declared[existing.ID]; exists {
			if existing.SourcePath == file.Path {
				replacement.FirstHealthyAt = existing.FirstHealthyAt
				declared[existing.ID] = replacement
			}
			continue
		}
		if existing.SourcePath == "" {
			if existing.MayBeUnmarkedBootDefault() && serviceUsesRunnerEndpoint(file.Config.Listen.Address, declared, existing) {
				existing.AvailabilityError = fmt.Errorf("%w: the service uses this runner's port %d; edit the runner to select another port", supervisor.ErrRunnerEndpointConflict, existing.Port)
			}
			retained = append(retained, existing)
		}
	}
	registry.Runners = retained
	for _, runner := range file.Config.Runners {
		registry.Runners = append(registry.Runners, declared[runner.ID])
	}

	if err := validateServiceEndpoints(file.Config.Listen.Address, registry.Runners); err != nil {
		return supervisor.RunnerRegistry{}, err
	}
	roles := make(map[string]supervisor.Role, len(registry.Runners))
	for _, runner := range registry.Runners {
		roles[runner.ID] = runner.Role
	}
	for role, id := range registry.Routes {
		if roles[id] != role {
			delete(registry.Routes, role)
		}
	}
	if !registry.ServiceRoutesInitialized && file.Config.Routes != nil {
		if registry.Routes == nil {
			registry.Routes = make(map[supervisor.Role]string)
		}
		for role, id := range file.Config.Routes {
			if registry.Routes[role] == "" {
				registry.Routes[role] = id
			}
		}
		registry.ServiceRoutesInitialized = true
	}
	return registry, nil
}

func serviceUsesRunnerEndpoint(address string, declared map[string]supervisor.RunnerDefinition, candidate supervisor.RunnerDefinition) bool {
	host := candidate.Host
	if host == "" {
		host = litert.DefaultRuntimeHost
	}
	listenerHost, listenerPort := serviceListenerEndpoint(address)
	if listenerPort == candidate.Port && platform.TCPHostsOverlap(host, listenerHost) {
		return true
	}
	for _, runner := range declared {
		if runner.Port == candidate.Port && platform.TCPHostsOverlap(host, runner.Host) {
			return true
		}
	}
	return false
}

func initializeServiceSettings(ctx context.Context, commandBus *store.CommandBus, config serviceconfig.Config) error {
	if len(config.Settings) == 0 {
		return nil
	}
	state := commandBus.State()
	if state.Settings.Version != 0 {
		return nil
	}
	var seed store.SettingsUpdatePayload
	if err := json.Unmarshal(config.Settings, &seed); err != nil {
		return err
	}
	if state.Wizard.Runtime != "" || state.Wizard.Backend != "" || len(state.Wizard.OptionOverrides) > 0 {
		seed.WizardDefaults = nil
		seed.WizardProfiles = nil
	}
	if state.UI.ActiveTab != "" {
		seed.UI = nil
	}
	_, err := commandBus.Dispatch(ctx, store.ActionEnvelope{
		Type: store.ActionTypeSettingsUpdate, Source: store.SourceSystem, Payload: store.MustPayload(seed),
	})
	return err
}

type serviceArtifacts struct {
	file        serviceconfig.File
	application applicationArtifacts
	catalog     []catalog.Entry
	runtimes    []runtimeinstaller.Candidate
}

func (a *serviceArtifacts) runner(ctx context.Context, runner serviceconfig.Runner) supervisor.RunnerDefinition {
	definition := supervisor.RunnerDefinition{
		ID: runner.ID, Runtime: runner.Runtime, Role: runner.Role, Backend: runner.Backend, Device: runner.Device,
		Executable: a.path(runner.Executable), ModelPath: a.path(runner.ModelPath), ModelID: runner.ModelID,
		Host: litert.DefaultRuntimeHost, Port: runner.Port, Launch: true, RestartPolicy: runner.RestartPolicy,
		SourcePath: a.file.Path, Autostart: runner.Autostart, Args: runner.Args, Env: runner.Env,
		Projector: a.path(runner.Projector), LiteRT: runner.LiteRT,
	}
	var companion string
	if runner.ModelPath == "" {
		if a.catalog == nil {
			a.catalog = a.application.modelCatalog.Entries()
		}
		for _, model := range a.catalog {
			if model.ID != runner.ModelID || model.Runtime != string(runner.Runtime) || model.Role != string(runner.Role) {
				continue
			}
			definition.ModelPath = model.TargetPath
			if len(model.Companions) == 1 {
				companion = model.Companions[0].TargetPath
			}
			break
		}
		if definition.ModelPath == "" {
			definition.AvailabilityError = fmt.Errorf("catalog model %q is unavailable for this runtime and role; check modelId or supply modelPath", runner.ModelID)
		}
	}
	if definition.ModelID == "" {
		definition.ModelID = runner.ID
	}
	if definition.Executable == "" {
		switch runner.Runtime {
		case supervisor.RuntimeLiteRT:
			executable, err := selectedLiteRTExecutableResult(ctx, a.application.runtimeInstaller, startupRuntimeInspectionTimeout)
			definition.Executable = executable
			if err != nil {
				definition.AvailabilityError = errors.Join(definition.AvailabilityError, errors.New("managed LiteRT executable is unavailable; install or select LiteRT-LM, or supply executable"))
			}
		case supervisor.RuntimeLlamaCPP:
			definition.Executable = a.llamaExecutable(ctx, runner)
			if definition.Executable == "" {
				definition.AvailabilityError = errors.Join(definition.AvailabilityError, fmt.Errorf("llama.cpp executable is unavailable for backend %s and variant %q; install it or supply executable", runner.Backend, runner.Variant))
			}
		}
	}
	if runner.Runtime == supervisor.RuntimeLlamaCPP && companion != "" && definition.Projector == "" && !slices.Contains(runner.Args, "--no-mmproj") {
		definition.Projector = companion
	}
	if runner.Runtime == supervisor.RuntimeLiteRT && runner.Role == supervisor.RoleEmbedding && definition.ModelPath != "" && !litert.IsNativeEmbeddingModel(definition.ModelPath) {
		tokenizer := a.path(runner.Tokenizer)
		if tokenizer == "" {
			tokenizer = companion
		}
		if tokenizer == "" {
			definition.AvailabilityError = errors.Join(definition.AvailabilityError, errors.New("legacy LiteRT embedding needs a tokenizer file"))
		} else {
			definition.Executable = runtimeinstaller.ManagedLiteRTPython(definition.Executable, runtime.GOOS)
			threads := 0
			if runner.LiteRT != nil {
				threads = runner.LiteRT.CPUThreadCount
			}
			script := litert.EmbeddingServerScriptPath(filepath.Join(a.application.root, "runtime", "runners"), runner.ID)
			definition.Command = litert.EmbeddingServerCommand(definition.Executable, script, definition.Host, definition.Port,
				definition.ModelPath, tokenizer, definition.ModelID, string(runner.Backend), threads)
		}
	}
	return definition
}

func (a *serviceArtifacts) path(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(a.file.Path), path)
}

func (a *serviceArtifacts) llamaExecutable(ctx context.Context, runner serviceconfig.Runner) string {
	if runner.Variant != "" {
		path := runtimeinstaller.FindLlamaServerExecutable(filepath.Join(a.application.llamaRuntimeRoot, runner.Variant))
		if path != "" {
			return path
		}
	}
	if a.runtimes == nil {
		a.runtimes, _ = a.application.runtimeInstaller.List(ctx)
	}
	var fallback string
	for _, candidate := range a.runtimes {
		if candidate.Kind != runtimeinstaller.KindLlamaCPP || candidate.Backend != string(runner.Backend) || !candidate.Installed {
			continue
		}
		if runner.Variant != "" && candidate.Key != runner.Variant {
			continue
		}
		executable := runtimeinstaller.FindLlamaServerExecutable(candidate.TargetFolder)
		if executable == "" {
			continue
		}
		if candidate.Selected || runner.Variant != "" {
			return executable
		}
		if fallback == "" {
			fallback = executable
		}
	}
	return fallback
}

func startServiceRunners(ctx context.Context, runtime *supervisor.Supervisor, runners []serviceconfig.Runner) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var starts sync.WaitGroup
		for _, runner := range runners {
			if !runner.Autostart {
				continue
			}
			starts.Go(func() {
				if err := runtime.StartRunner(ctx, runner.ID); err != nil && ctx.Err() == nil {
					log.Printf("service runner %q is not ready: %v", runner.ID, err)
				}
			})
		}
		starts.Wait()
	}()
	return done
}

func fileRunnerSource(file serviceconfig.File, artifacts applicationArtifacts, runtime *supervisor.Supervisor) *server.FileRunnerSource {
	return &server.FileRunnerSource{
		Read: func(id string) (server.FileRunnerDefinition, error) {
			for _, runner := range runtime.Snapshot().Runners {
				if runner.ID == id && runner.SourcePath == file.Path {
					definition, revision, err := file.ReadRunner(id)
					return server.FileRunnerDefinition{Path: file.Path, Revision: revision, Definition: definition}, fileRunnerError(err)
				}
			}
			return server.FileRunnerDefinition{}, fileRunnerError(serviceconfig.ErrNotFound)
		},
		Save: func(ctx context.Context, id, revision string, entry json.RawMessage) error {
			config, runner, write, err := file.PrepareRunner(id, revision, entry)
			if err != nil {
				return fileRunnerError(err)
			}
			if err := validateServiceSettings(config); err != nil {
				return fileRunnerError(err)
			}
			resolver := serviceArtifacts{file: file, application: artifacts}
			definition := resolver.runner(ctx, runner)
			if err := runtime.ValidateFileRunner(definition); err != nil {
				return fileRunnerError(fmt.Errorf("%w: %v", serviceconfig.ErrInvalid, err))
			}
			if err := ctx.Err(); err != nil {
				return fileRunnerError(err)
			}
			return fileRunnerError(runtime.ReplaceFileRunner(definition, write))
		},
	}
}

func validateServiceSettings(config serviceconfig.Config) error {
	if len(config.Settings) == 0 {
		return nil
	}
	if err := server.ValidateSettingsSeed(config.Settings); err != nil {
		return fmt.Errorf("%w: settings: %v", serviceconfig.ErrInvalid, err)
	}
	return nil
}

func validateServiceEndpoints(address string, definitions []supervisor.RunnerDefinition) error {
	listenerHost, listenerPort := serviceListenerEndpoint(address)
	byPort := make(map[int][]supervisor.RunnerDefinition)
	for _, runner := range definitions {
		if !runner.Launch || runner.Port == 0 || errors.Is(runner.AvailabilityError, supervisor.ErrRunnerEndpointConflict) {
			continue
		}
		host := runner.Host
		if host == "" {
			host = litert.DefaultRuntimeHost
		}
		if runner.Port == listenerPort && platform.TCPHostsOverlap(host, listenerHost) {
			return fmt.Errorf("runner %q port %d conflicts with listen.address", runner.ID, runner.Port)
		}
		for _, other := range byPort[runner.Port] {
			if platform.TCPHostsOverlap(host, other.Host) {
				return fmt.Errorf("runner %q port %d conflicts with runner %q", runner.ID, runner.Port, other.ID)
			}
		}
		runner.Host = host
		byPort[runner.Port] = append(byPort[runner.Port], runner)
	}
	return nil
}

func serviceListenerEndpoint(address string) (string, int) {
	host, port, _ := net.SplitHostPort(address)
	value, _ := strconv.Atoi(port)
	return host, value
}

func fileRunnerError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, serviceconfig.ErrNotFound):
		return &server.ActionAPIError{Status: http.StatusNotFound, Code: server.ErrCodeNotFound, Message: err.Error()}
	case errors.Is(err, serviceconfig.ErrConflict):
		return &server.ActionAPIError{Status: http.StatusConflict, Code: "service_file_conflict", Message: err.Error()}
	case errors.Is(err, supervisor.ErrRunnerRegistryBusy), errors.Is(err, supervisor.ErrFileRunnerLocked):
		return &server.ActionAPIError{Status: http.StatusConflict, Code: "runner_locked", Message: err.Error()}
	case errors.Is(err, serviceconfig.ErrInvalid), errors.Is(err, supervisor.ErrRunnerEndpointConflict):
		return &server.ActionAPIError{Status: http.StatusBadRequest, Code: server.ErrCodeBadRequest, Message: err.Error()}
	default:
		return &server.ActionAPIError{Status: http.StatusInternalServerError, Code: "service_file_write_failed", Message: err.Error()}
	}
}
