package supervisoradapter

import (
	"context"
	"errors"
	"fmt"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
)

// RegistryPersistence is the controller consistency boundary: a successful
// desired-state change is not reported until its durable registry is accepted.
type RegistryPersistence func(context.Context, store.RunnerRegistry) error

func (persist RegistryPersistence) Save(ctx context.Context, registry supervisor.RunnerRegistry) error {
	return persist(ctx, toStoreRunnerRegistry(registry))
}

type RuntimeController struct {
	supervisor      *supervisor.Supervisor
	persistRegistry RegistryPersistence
}

var _ control.RuntimeController = RuntimeController{}

func NewRuntimeController(runtimeSupervisor *supervisor.Supervisor) RuntimeController {
	return RuntimeController{supervisor: runtimeSupervisor}
}

func (c RuntimeController) WithRegistryPersistence(persist RegistryPersistence) RuntimeController {
	c.persistRegistry = persist
	return c
}

func (c RuntimeController) Start(
	ctx context.Context,
	mode control.RuntimeMode,
	config control.RuntimeControlConfig,
) error {
	if err := c.supervisor.StartDefaultLiteRT(
		ctx,
		toSupervisorRuntimeMode(mode),
		toSupervisorLiteRTPatch(config),
	); err != nil {
		return runnerControlError(err)
	}
	return nil
}

func (c RuntimeController) Stop(ctx context.Context) error {
	if err := c.supervisor.StopRunner(ctx, supervisor.DefaultMainRunnerID); err != nil {
		return err
	}
	return nil
}

func (c RuntimeController) Restart(
	ctx context.Context,
	mode control.RuntimeMode,
	config control.RuntimeControlConfig,
) error {
	if err := c.supervisor.RestartDefaultLiteRT(
		ctx,
		toSupervisorRuntimeMode(mode),
		toSupervisorLiteRTPatch(config),
	); err != nil {
		return runnerControlError(err)
	}
	return nil
}

func (c RuntimeController) Status() control.RuntimeStatus {
	return toControlRuntimeStatus(c.supervisor.LegacyStatus())
}

type RunnerController struct {
	supervisor      *supervisor.Supervisor
	liteRTDefaults  func() (string, string)
	persistRegistry RegistryPersistence
}

var _ control.RunnerController = RunnerController{}

func (c RunnerController) WithRegistryPersistence(persist RegistryPersistence) RunnerController {
	c.persistRegistry = persist
	return c
}

func NewRunnerController(runtimeSupervisor *supervisor.Supervisor, defaults ...func() (string, string)) RunnerController {
	controller := RunnerController{supervisor: runtimeSupervisor}
	if len(defaults) > 0 {
		controller.liteRTDefaults = defaults[0]
	}
	return controller
}

func (c RunnerController) Snapshot() control.RunnerSnapshotResponse {
	return toControlRunnerSnapshotResponse(c.supervisor.Snapshot())
}

func (c RunnerController) CreateRunner(
	ctx context.Context,
	spec control.RunnerSpec,
) (control.RunnerSnapshot, error) {
	unlock := c.supervisor.LockRunnerRegistry()
	defer unlock()
	spec = c.withCreateDefaults(spec)
	previous := c.supervisor.RunnerRegistry()
	id, err := c.supervisor.CreateRunner(toSupervisorRunnerSpec(spec))
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	runner, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.persistChange(ctx, previous); err != nil {
		return control.RunnerSnapshot{}, err
	}
	return runner, nil
}

func (c RunnerController) UpdateRunner(
	ctx context.Context,
	id string,
	patch control.RunnerPatch,
) (control.RunnerSnapshot, error) {
	unlock := c.supervisor.LockRunnerRegistry()
	defer unlock()
	current, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if current.SourcePath != "" {
		return control.RunnerSnapshot{}, fmt.Errorf("%w: unlock runner %q to edit the service file", control.ErrFileRunnerLocked, id)
	}
	patch = c.withUpdateDefaults(current, patch)
	previous := c.supervisor.RunnerRegistry()
	if err := c.supervisor.UpdateRunner(id, toSupervisorRunnerPatch(patch)); err != nil {
		return control.RunnerSnapshot{}, runnerControlError(err)
	}
	runner, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.persistChange(ctx, previous); err != nil {
		return control.RunnerSnapshot{}, err
	}
	return runner, nil
}

func (c RunnerController) withCreateDefaults(spec control.RunnerSpec) control.RunnerSpec {
	runtimeName := spec.Runtime
	if runtimeName == "" {
		runtimeName = string(supervisor.RuntimeLiteRT)
	}
	if !spec.Launch || runtimeName != string(supervisor.RuntimeLiteRT) || c.liteRTDefaults == nil {
		return spec
	}
	executable, modelPath := c.liteRTDefaults()
	if spec.Executable == "" {
		spec.Executable = executable
	}
	if spec.ModelPath == "" {
		spec.ModelPath = modelPath
	}
	return spec
}

func (c RunnerController) withUpdateDefaults(current control.RunnerSnapshot, patch control.RunnerPatch) control.RunnerPatch {
	if c.liteRTDefaults == nil {
		return patch
	}
	runtimeName := current.Runtime
	if patch.Runtime != "" {
		runtimeName = patch.Runtime
	}
	launch := current.Launch
	if patch.Launch != nil {
		launch = *patch.Launch
	}
	if !launch || runtimeName != string(supervisor.RuntimeLiteRT) {
		return patch
	}
	executable, modelPath := c.liteRTDefaults()
	if patch.Executable == "" && (current.Executable == "" || current.Runtime != runtimeName) {
		patch.Executable = executable
	}
	if patch.ModelPath == "" && (current.ModelPath == "" || current.Runtime != runtimeName) {
		patch.ModelPath = modelPath
	}
	return patch
}

func (c RunnerController) RouteRunner(
	ctx context.Context,
	role string,
	id string,
) (control.RunnerSnapshot, error) {
	unlock := c.supervisor.LockRunnerRegistry()
	defer unlock()
	previous := c.supervisor.RunnerRegistry()
	runner, err := c.supervisor.RouteRunner(supervisor.Role(role), id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.persistChange(ctx, previous); err != nil {
		return control.RunnerSnapshot{}, err
	}
	return toControlRunnerSnapshot(runner), nil
}

func (c RunnerController) StartRunner(
	ctx context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.supervisor.StartRunner(ctx, id); err != nil {
		return control.RunnerSnapshot{}, err
	}
	runner, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	return runner, nil
}

func (c RunnerController) StopRunner(
	ctx context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.supervisor.StopRunner(ctx, id); err != nil {
		return control.RunnerSnapshot{}, err
	}
	runner, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	return runner, nil
}

func (c RunnerController) RestartRunner(
	ctx context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	if _, err := c.runner(id); err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.supervisor.RestartRunner(ctx, id); err != nil {
		return control.RunnerSnapshot{}, err
	}
	runner, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	return runner, nil
}

func (c RunnerController) CloseRunner(
	ctx context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	unlock := c.supervisor.LockRunnerRegistry()
	defer unlock()
	current, err := c.runner(id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if current.SourcePath != "" {
		return control.RunnerSnapshot{}, fmt.Errorf("%w: remove runner %q from the service file to delete it", control.ErrFileRunnerLocked, id)
	}
	previous := c.supervisor.RunnerRegistry()
	// Closing removes the runner record, so a client disconnect must not
	// abort it midway. The shutdown path calls the supervisor directly and
	// keeps its own bounded context.
	closeCtx := context.WithoutCancel(ctx)
	runner, err := c.supervisor.CloseRunner(closeCtx, id)
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	if err := c.persistChange(closeCtx, previous); err != nil {
		return control.RunnerSnapshot{}, err
	}
	return toControlRunnerSnapshot(runner), nil
}

func (c RunnerController) persistChange(ctx context.Context, previous supervisor.RunnerRegistry) error {
	if c.persistRegistry == nil {
		return nil
	}
	if err := c.persistRegistry.Save(ctx, c.supervisor.RunnerRegistry()); err != nil {
		return errors.Join(err, c.restoreRegistry(previous))
	}
	return nil
}

func (c RunnerController) restoreRegistry(registry supervisor.RunnerRegistry) error {
	issues := c.supervisor.RestoreRegistry(registry)
	var err error
	for _, issue := range issues {
		err = errors.Join(err, issue.Err)
	}
	return err
}

func (c RunnerController) ResetRunnerRegistry(reset func() error) error {
	err := c.supervisor.ResetRunnerRegistry(reset)
	if errors.Is(err, supervisor.ErrRunnerRegistryBusy) {
		return &control.MaintenanceError{Kind: control.MaintenanceConflict, Err: err}
	}
	return err
}

func runnerControlError(err error) error {
	if errors.Is(err, supervisor.ErrFileRunnerLocked) {
		return fmt.Errorf("%w: use the runner controls", control.ErrFileRunnerLocked)
	}
	return err
}

func (c RuntimeController) persist(ctx context.Context) error {
	if c.persistRegistry == nil {
		return nil
	}
	return c.persistRegistry(ctx, toStoreRunnerRegistry(c.supervisor.RunnerRegistry()))
}

func (c RunnerController) runner(id string) (control.RunnerSnapshot, error) {
	runner, ok := c.supervisor.Runner(id)
	if !ok {
		return control.RunnerSnapshot{}, fmt.Errorf("%w: %s", control.ErrRunnerNotFound, id)
	}
	return toControlRunnerSnapshot(runner), nil
}

func toSupervisorRuntimeMode(mode control.RuntimeMode) supervisor.RuntimeMode {
	if mode == control.RuntimeModeDebug {
		return supervisor.RuntimeModeDebug
	}

	return supervisor.RuntimeModeRelease
}

func toSupervisorLiteRTPatch(config control.RuntimeControlConfig) supervisor.LiteRTPatch {
	return supervisor.LiteRTPatch{
		Launch:           config.LaunchRuntime,
		Executable:       config.RuntimeExe,
		Host:             config.RuntimeHost,
		Port:             intValue(config.RuntimePort),
		Upstream:         config.Upstream,
		ModelPath:        config.ModelFile,
		ModelID:          config.ModelID,
		HuggingFaceToken: config.HuggingFaceToken,
		ImportModel:      config.ImportModel,
		Verbose:          config.RuntimeVerbose,
	}
}

func toControlRuntimeStatus(status supervisor.RuntimeStatus) control.RuntimeStatus {
	return control.RuntimeStatus{
		State:       status.State,
		Executable:  status.Executable,
		Version:     status.Version,
		ModelID:     status.ModelID,
		ModelFile:   status.ModelFile,
		Upstream:    status.Upstream,
		Mode:        status.Mode,
		LogSequence: status.LogSequence,
		Detail:      status.Detail,
	}
}

func toSupervisorRunnerSpec(spec control.RunnerSpec) supervisor.RunnerSpec {
	return supervisor.RunnerSpec{
		ID:               spec.ID,
		Runtime:          supervisor.Runtime(spec.Runtime),
		Role:             supervisor.Role(spec.Role),
		Backend:          supervisor.Backend(spec.Backend),
		Device:           spec.Device,
		Executable:       spec.Executable,
		ModelPath:        spec.ModelPath,
		ModelID:          spec.ModelID,
		Host:             spec.Host,
		Port:             spec.Port,
		Launch:           spec.Launch,
		Upstream:         spec.Upstream,
		Command:          append([]string(nil), spec.Command...),
		CommandLine:      spec.CommandLine,
		HuggingFaceToken: spec.HuggingFaceToken,
		Verbose:          spec.Verbose,
		RestartPolicy:    supervisor.RestartPolicy(spec.RestartPolicy),
		LiteRT:           toSupervisorLiteRTSettings(spec.LiteRT),
	}
}

// RestoreRunnerRegistry converts persisted intent into supervisor-owned types
// before startup exposes chat or runner state.
func RestoreRunnerRegistry(runtimeSupervisor *supervisor.Supervisor, registry store.RunnerRegistry) []supervisor.RestoreIssue {
	return runtimeSupervisor.RestoreRegistry(ToSupervisorRunnerRegistry(registry))
}

// RestoreRunnerRegistryKeepingDefault retains the configured default runner
// while restoring persisted definitions for headless startup.
func RestoreRunnerRegistryKeepingDefault(runtimeSupervisor *supervisor.Supervisor, registry store.RunnerRegistry) []supervisor.RestoreIssue {
	return runtimeSupervisor.RestoreRegistryKeepingDefault(ToSupervisorRunnerRegistry(registry))
}

func toStoreRunnerRegistry(registry supervisor.RunnerRegistry) store.RunnerRegistry {
	result := store.RunnerRegistry{
		Version:                  registry.Version,
		Runners:                  make([]store.RunnerDefinition, 0, len(registry.Runners)),
		Routes:                   make(map[string]string, len(registry.Routes)),
		ServiceRoutesInitialized: registry.ServiceRoutesInitialized,
	}
	for _, runner := range registry.Runners {
		result.Runners = append(result.Runners, store.RunnerDefinition{
			ID:             runner.ID,
			RunnerOrigin:   runner.RunnerOrigin,
			SourcePath:     runner.SourcePath,
			Autostart:      runner.Autostart,
			Projector:      runner.Projector,
			Runtime:        string(runner.Runtime),
			Role:           string(runner.Role),
			Backend:        string(runner.Backend),
			Device:         runner.Device,
			Executable:     runner.Executable,
			ModelPath:      runner.ModelPath,
			ModelID:        runner.ModelID,
			Host:           runner.Host,
			Port:           runner.Port,
			Launch:         runner.Launch,
			FirstHealthyAt: runner.FirstHealthyAt,
			Upstream:       runner.Upstream,
			Command:        append([]string(nil), runner.Command...),
			Verbose:        runner.Verbose,
			RestartPolicy:  string(runner.RestartPolicy),
			LiteRT:         toStoreLiteRTSettings(runner.LiteRT),
		})
	}
	for role, id := range registry.Routes {
		result.Routes[string(role)] = id
	}
	return result
}

// ToSupervisorRunnerRegistry restores persisted intent before optional service reconciliation.
func ToSupervisorRunnerRegistry(registry store.RunnerRegistry) supervisor.RunnerRegistry {
	result := supervisor.RunnerRegistry{
		Version:                  registry.Version,
		Runners:                  make([]supervisor.RunnerDefinition, 0, len(registry.Runners)),
		Routes:                   make(map[supervisor.Role]string, len(registry.Routes)),
		ServiceRoutesInitialized: registry.ServiceRoutesInitialized,
	}
	for _, runner := range registry.Runners {
		definition := supervisor.RunnerDefinition{
			ID:             runner.ID,
			RunnerOrigin:   runner.RunnerOrigin,
			SourcePath:     runner.SourcePath,
			Autostart:      runner.Autostart,
			Projector:      runner.Projector,
			Runtime:        supervisor.Runtime(runner.Runtime),
			Role:           supervisor.Role(runner.Role),
			Backend:        supervisor.Backend(runner.Backend),
			Device:         runner.Device,
			Executable:     runner.Executable,
			ModelPath:      runner.ModelPath,
			ModelID:        runner.ModelID,
			Host:           runner.Host,
			Port:           runner.Port,
			Launch:         runner.Launch,
			FirstHealthyAt: runner.FirstHealthyAt,
			Upstream:       runner.Upstream,
			Command:        append([]string(nil), runner.Command...),
			Verbose:        runner.Verbose,
			RestartPolicy:  supervisor.RestartPolicy(runner.RestartPolicy),
			LiteRT:         toSupervisorStoreLiteRTSettings(runner.LiteRT),
		}
		if definition.SourcePath != "" {
			definition.AvailabilityError = fmt.Errorf("runner %q requires its service file; start with -config %q", definition.ID, definition.SourcePath)
		}
		result.Runners = append(result.Runners, definition)
	}
	for role, id := range registry.Routes {
		result.Routes[supervisor.Role(role)] = id
	}
	return result
}

func toSupervisorRunnerPatch(patch control.RunnerPatch) supervisor.RunnerPatch {
	return supervisor.RunnerPatch{
		Runtime:          supervisor.Runtime(patch.Runtime),
		Role:             supervisor.Role(patch.Role),
		Backend:          supervisor.Backend(patch.Backend),
		Device:           patch.Device,
		Executable:       patch.Executable,
		ModelPath:        patch.ModelPath,
		ModelID:          patch.ModelID,
		Host:             patch.Host,
		Port:             cloneInt(patch.Port),
		Launch:           patch.Launch,
		Upstream:         patch.Upstream,
		Command:          append([]string(nil), patch.Command...),
		CommandLine:      patch.CommandLine,
		HuggingFaceToken: patch.HuggingFaceToken,
		Verbose:          patch.Verbose,
		RestartPolicy:    supervisor.RestartPolicy(patch.RestartPolicy),
		LiteRT:           toSupervisorLiteRTSettings(patch.LiteRT),
	}
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func toControlRunnerSnapshotResponse(snapshot supervisor.Snapshot) control.RunnerSnapshotResponse {
	runners := make([]control.RunnerSnapshot, 0, len(snapshot.Runners))
	for _, runner := range snapshot.Runners {
		runners = append(runners, toControlRunnerSnapshot(runner))
	}
	routes := make(map[string]string, len(snapshot.Routes))
	for role, id := range snapshot.Routes {
		routes[string(role)] = id
	}
	selectedRoutes := make(map[string]string, len(snapshot.SelectedRoutes))
	for role, id := range snapshot.SelectedRoutes {
		selectedRoutes[string(role)] = id
	}
	return control.RunnerSnapshotResponse{
		Runners:        runners,
		Routes:         routes,
		SelectedRoutes: selectedRoutes,
	}
}

// Keep this conversion explicit: supervisor owns typed runtime state while control owns application contracts.
func toControlRunnerSnapshot(snapshot supervisor.RunnerSnapshot) control.RunnerSnapshot {
	return control.RunnerSnapshot{
		ID:              snapshot.ID,
		SourcePath:      snapshot.SourcePath,
		Autostart:       snapshot.Autostart,
		Projector:       snapshot.Projector,
		Runtime:         string(snapshot.Runtime),
		Role:            string(snapshot.Role),
		Backend:         string(snapshot.Backend),
		Device:          snapshot.Device,
		Executable:      snapshot.Executable,
		Version:         snapshot.Version,
		ModelPath:       snapshot.ModelPath,
		ModelID:         snapshot.ModelID,
		Host:            snapshot.Host,
		Port:            snapshot.Port,
		Launch:          snapshot.Launch,
		Implicit:        snapshot.Implicit,
		Verbose:         snapshot.Verbose,
		State:           string(snapshot.State),
		PID:             snapshot.PID,
		Upstream:        snapshot.Upstream,
		Command:         append([]string(nil), snapshot.Command...),
		Capabilities:    cloneStringMap(snapshot.Capabilities),
		LastError:       snapshot.LastError,
		LogSequence:     snapshot.LogSequence,
		Detail:          snapshot.Detail,
		Health:          string(snapshot.Health),
		LastHealthCheck: snapshot.LastHealthCheck,
		FirstHealthyAt:  snapshot.FirstHealthyAt,
		HealthFailures:  snapshot.HealthFailures,
		RestartPolicy:   string(snapshot.RestartPolicy),
		RestartAttempts: snapshot.RestartAttempts,
		LiteRT:          toControlLiteRTSettings(snapshot.LiteRT),
	}
}

func toSupervisorLiteRTSettings(settings *control.LiteRTSettings) *supervisor.LiteRTSettings {
	if settings == nil {
		return nil
	}
	return &supervisor.LiteRTSettings{
		Backend: settings.Backend, MaxNumTokens: settings.MaxNumTokens, Cache: settings.Cache,
		CachePath: settings.CachePath, CPUThreadCount: settings.CPUThreadCount,
		GPUDecodeStepsPerSync: settings.GPUDecodeStepsPerSync,
		SpeculativeDecoding:   settings.SpeculativeDecoding, ActivationDataType: settings.ActivationDataType,
		VisionBackend: settings.VisionBackend, AudioBackend: settings.AudioBackend, Thinking: settings.Thinking,
		ThinkingBudget: settings.ThinkingBudget, UpstreamDefaults: append([]string(nil), settings.UpstreamDefaults...),
		ConfigPath: settings.ConfigPath,
	}
}

func toControlLiteRTSettings(settings *supervisor.LiteRTSettings) *control.LiteRTSettings {
	if settings == nil {
		return nil
	}
	return &control.LiteRTSettings{
		Backend: settings.Backend, MaxNumTokens: settings.MaxNumTokens, Cache: settings.Cache,
		CachePath: settings.CachePath, CPUThreadCount: settings.CPUThreadCount,
		GPUDecodeStepsPerSync: settings.GPUDecodeStepsPerSync,
		SpeculativeDecoding:   settings.SpeculativeDecoding, ActivationDataType: settings.ActivationDataType,
		VisionBackend: settings.VisionBackend, AudioBackend: settings.AudioBackend, Thinking: settings.Thinking,
		ThinkingBudget: settings.ThinkingBudget, UpstreamDefaults: append([]string(nil), settings.UpstreamDefaults...),
		ConfigPath: settings.ConfigPath,
	}
}

func toStoreLiteRTSettings(settings *supervisor.LiteRTSettings) *store.LiteRTSettings {
	if settings == nil {
		return nil
	}
	return &store.LiteRTSettings{
		Backend: settings.Backend, MaxNumTokens: settings.MaxNumTokens, Cache: settings.Cache,
		CachePath: settings.CachePath, CPUThreadCount: settings.CPUThreadCount,
		GPUDecodeStepsPerSync: settings.GPUDecodeStepsPerSync,
		SpeculativeDecoding:   settings.SpeculativeDecoding, ActivationDataType: settings.ActivationDataType,
		VisionBackend: settings.VisionBackend, AudioBackend: settings.AudioBackend, Thinking: settings.Thinking,
		ThinkingBudget: settings.ThinkingBudget, UpstreamDefaults: append([]string(nil), settings.UpstreamDefaults...),
	}
}

func toSupervisorStoreLiteRTSettings(settings *store.LiteRTSettings) *supervisor.LiteRTSettings {
	if settings == nil {
		return nil
	}
	return &supervisor.LiteRTSettings{
		Backend: settings.Backend, MaxNumTokens: settings.MaxNumTokens, Cache: settings.Cache,
		CachePath: settings.CachePath, CPUThreadCount: settings.CPUThreadCount,
		GPUDecodeStepsPerSync: settings.GPUDecodeStepsPerSync,
		SpeculativeDecoding:   settings.SpeculativeDecoding, ActivationDataType: settings.ActivationDataType,
		VisionBackend: settings.VisionBackend, AudioBackend: settings.AudioBackend, Thinking: settings.Thinking,
		ThinkingBudget: settings.ThinkingBudget, UpstreamDefaults: append([]string(nil), settings.UpstreamDefaults...),
	}
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}
