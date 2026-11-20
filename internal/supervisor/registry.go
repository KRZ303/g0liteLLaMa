package supervisor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
)

const RunnerRegistryVersion = 1

const (
	RunnerOriginBootDefault = "boot-default"
	RunnerOriginUser        = "user"
)

var (
	ErrRunnerRegistryBusy        = errors.New("runner registry is busy")
	ErrFileRunnerLocked          = errors.New("file-sourced runner is locked")
	errRunnerPlatformUnavailable = errors.New("runner platform unavailable")
)

// RunnerDefinition is durable runner intent and its first healthy check.
type RunnerDefinition struct {
	ID             string          `json:"id"`
	RunnerOrigin   string          `json:"runnerOrigin,omitempty"`
	SourcePath     string          `json:"sourcePath,omitempty"`
	Autostart      bool            `json:"autostart,omitempty"`
	Projector      string          `json:"projector,omitempty"`
	Runtime        Runtime         `json:"runtime"`
	Role           Role            `json:"role"`
	Backend        Backend         `json:"backend"`
	Device         string          `json:"device,omitempty"`
	Executable     string          `json:"executable,omitempty"`
	ModelPath      string          `json:"modelPath,omitempty"`
	ModelID        string          `json:"modelId,omitempty"`
	Host           string          `json:"host,omitempty"`
	Port           int             `json:"port,omitempty"`
	Launch         bool            `json:"launch"`
	FirstHealthyAt time.Time       `json:"firstHealthyAt,omitzero"`
	Upstream       string          `json:"upstream,omitempty"`
	Command        []string        `json:"command,omitempty"`
	Verbose        bool            `json:"verbose,omitempty"`
	RestartPolicy  RestartPolicy   `json:"restartPolicy,omitempty"`
	LiteRT         *LiteRTSettings `json:"litert,omitempty"`

	Args              []string          `json:"-"`
	Env               map[string]string `json:"-"`
	AvailabilityError error             `json:"-"`
}

// MayBeUnmarkedBootDefault reports whether an older definition has the
// boot default's shape. Old databases did not distinguish it from user intent.
func (r RunnerDefinition) MayBeUnmarkedBootDefault() bool {
	if r.RunnerOrigin != "" || r.ID != DefaultMainRunnerID || r.SourcePath != "" ||
		r.Runtime != RuntimeLiteRT || r.Role != RoleMain || r.Backend != BackendCPU || r.Device != "" ||
		len(r.Command) != 0 || (r.RestartPolicy != "" && r.RestartPolicy != RestartNever) {
		return false
	}
	if r.Launch {
		return r.LiteRT == nil || reflect.DeepEqual(r.LiteRT, defaultLiteRTSettings(string(BackendCPU), ""))
	}
	return r.Host == litert.DefaultRuntimeHost && r.Port == litert.DefaultRuntimePort &&
		r.Upstream == configuredUpstream(false, "", r.Host, r.Port) && r.LiteRT == nil
}

// RunnerRegistry is versioned durable runner intent and explicit role
// selections. Live proxy routes remain in Snapshot.
type RunnerRegistry struct {
	Version                  int                `json:"version"`
	Runners                  []RunnerDefinition `json:"runners,omitempty"`
	Routes                   map[Role]string    `json:"routes,omitempty"`
	ServiceRoutesInitialized bool               `json:"serviceRoutesInitialized,omitempty"`
}

// RestoreIssue reports one unavailable or rejected durable definition. Restore
// continues after every issue so one bad entry cannot hide healthy runners.
type RestoreIssue struct {
	RunnerID string
	Err      error
}

func (s *Supervisor) RunnerRegistry() RunnerRegistry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	registry := RunnerRegistry{
		Version:                  RunnerRegistryVersion,
		Runners:                  make([]RunnerDefinition, 0, len(s.runners)),
		Routes:                   maps.Clone(s.selectedRoutes),
		ServiceRoutesInitialized: s.serviceRoutesInitialized,
	}
	for _, record := range s.runners {
		registry.Runners = append(registry.Runners, runnerDefinition(record))
	}
	sort.Slice(registry.Runners, func(i, j int) bool {
		return registry.Runners[i].ID < registry.Runners[j].ID
	})
	return registry
}

// LockRunnerRegistry serializes live registry changes with their durable writes.
func (s *Supervisor) LockRunnerRegistry() (unlock func()) {
	s.registryMu.Lock()
	return s.registryMu.Unlock
}

// ResetRunnerRegistry clears idle registered runners after durable state resets.
func (s *Supervisor) ResetRunnerRegistry(reset func() error) error {
	s.registryMu.Lock()
	s.opMu.Lock()
	s.mu.Lock()
	changed := false
	defer func() {
		s.mu.Unlock()
		s.opMu.Unlock()
		s.registryMu.Unlock()
		if changed {
			s.publishStatusChange()
		}
	}()
	for id, record := range s.runners {
		if record.snapshot.SourcePath != "" {
			return fmt.Errorf("%w: remove the declaration for file-sourced runner %q from the service file before resetting", ErrRunnerRegistryBusy, id)
		}
		if record.launch && (record.cmd != nil || record.restarting ||
			record.snapshot.State == StateStarting || record.snapshot.State == StateRunning) {
			return fmt.Errorf("%w: stop managed runner %q before resetting", ErrRunnerRegistryBusy, id)
		}
	}
	if err := reset(); err != nil {
		return err
	}
	clear(s.routes)
	clear(s.selectedRoutes)
	s.serviceRoutesInitialized = false
	for id, record := range s.runners {
		if record.origin == RunnerOriginBootDefault && !record.launch {
			record.snapshot.FirstHealthyAt = time.Time{}
			record.firstHealthPending = false
			s.applyRouteForRecordLocked(record)
			continue
		}
		if record.healthCancel != nil {
			record.healthCancel()
		}
		delete(s.runners, id)
	}
	s.nextID = 0
	changed = true
	return nil
}

// RestoreRegistry recreates durable definitions without reusing any process or
// lifecycle state. Managed runners restore as created; invalid or missing local
// artifacts remain inspectable as unavailable. It is intended for startup.
func (s *Supervisor) RestoreRegistry(registry RunnerRegistry) []RestoreIssue {
	return s.restoreRegistry(registry, false)
}

// RestoreRegistryKeepingDefault restores durable definitions while retaining
// the configured legacy default runner for headless startup.
func (s *Supervisor) RestoreRegistryKeepingDefault(registry RunnerRegistry) []RestoreIssue {
	return s.restoreRegistry(registry, true)
}

func (s *Supervisor) restoreRegistry(registry RunnerRegistry, keepDefault bool) []RestoreIssue {
	if registry.Version == 0 {
		return nil
	}
	if registry.Version != RunnerRegistryVersion {
		return []RestoreIssue{{Err: fmt.Errorf("unsupported runner registry version %d", registry.Version)}}
	}

	definitions := append([]RunnerDefinition(nil), registry.Runners...)
	sort.SliceStable(definitions, func(i, j int) bool {
		return definitions[i].ID < definitions[j].ID
	})

	s.opMu.Lock()
	s.mu.Lock()
	var defaultRecord *runnerRecord
	if keepDefault {
		defaultRecord = s.runners[DefaultMainRunnerID]
		for _, definition := range definitions {
			if definition.ID == DefaultMainRunnerID && definition.SourcePath != "" {
				defaultRecord = nil
				break
			}
		}
	}
	// The map swap below drops every other record, so claim their health
	// monitors and live children here and tear them down once s.mu is released;
	// otherwise both outlive the restore.
	retiredMonitors := make([]context.CancelFunc, 0, len(s.runners))
	retiredProcesses := make([]*runnerRecord, 0, len(s.runners))
	for _, record := range s.runners {
		if record == defaultRecord {
			continue
		}
		if record.healthCancel != nil {
			retiredMonitors = append(retiredMonitors, record.healthCancel)
			record.healthCancel = nil
		}
		if record.cmd != nil && record.cmd.Process != nil {
			retiredProcesses = append(retiredProcesses, record)
		}
	}
	s.runners = make(map[string]*runnerRecord, len(definitions))
	s.routes = make(map[Role]string, len(registry.Routes))
	s.selectedRoutes = make(map[Role]string, len(registry.Routes))
	s.serviceRoutesInitialized = registry.ServiceRoutesInitialized
	s.nextID = 0
	issues := make([]RestoreIssue, 0)
	if defaultRecord != nil {
		s.runners[DefaultMainRunnerID] = defaultRecord
	}
	for index, definition := range definitions {
		if defaultRecord != nil && definition.ID == DefaultMainRunnerID {
			if defaultRecord.launch && defaultRecord.snapshot.FirstHealthyAt.IsZero() {
				defaultRecord.snapshot.FirstHealthyAt = definition.FirstHealthyAt
			}
			continue
		}
		record, issue := s.restoreRunnerDefinitionLocked(definition, index+1)
		if issue != nil {
			issues = append(issues, *issue)
		}
		if record == nil {
			continue
		}
		if _, exists := s.runners[record.snapshot.ID]; exists {
			issues = append(issues, RestoreIssue{
				RunnerID: record.snapshot.ID,
				Err:      fmt.Errorf("duplicate restored runner id %q", record.snapshot.ID),
			})
			continue
		}
		s.runners[record.snapshot.ID] = record
	}
	s.restoreNextIDLocked()

	roles := make([]Role, 0, len(registry.Routes))
	for role := range registry.Routes {
		roles = append(roles, role)
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i] < roles[j] })
	for _, role := range roles {
		id := registry.Routes[role]
		record := s.runners[id]
		if !isRole(role) || record == nil || record.snapshot.Role != role {
			issues = append(issues, RestoreIssue{
				RunnerID: id,
				Err:      fmt.Errorf("cannot restore route %q to runner %q", role, id),
			})
			continue
		}
		s.selectedRoutes[role] = id
		if isRouteable(record.snapshot.State) {
			s.routes[role] = id
		}
	}
	if defaultRecord != nil {
		s.applyRouteForRecordLocked(defaultRecord)
	}
	s.mu.Unlock()
	for _, cancel := range retiredMonitors {
		cancel()
	}
	// Release the lifecycle lock before stopping retired children. Each stop
	// can block for the full grace window, and the retired records are no
	// longer reachable from s.runners.
	s.opMu.Unlock()
	// stopRecord takes s.mu itself, so retired children are stopped only after
	// the restore has released it.
	for _, record := range retiredProcesses {
		if err := s.stopRecord(context.Background(), record); err != nil {
			issues = append(issues, RestoreIssue{RunnerID: record.snapshot.ID, Err: err})
		}
	}
	s.publishStatusChange()
	s.startRouteableHealthMonitors()
	return issues
}

// restoreNextIDLocked aligns the auto-ID counter with the highest numeric
// suffix already present, so a restored registry cannot collide with the next
// generated ID.
func (s *Supervisor) restoreNextIDLocked() {
	maxSuffix := 0
	for id := range s.runners {
		index := strings.LastIndexByte(id, '-')
		if index < 0 || index+1 >= len(id) {
			continue
		}
		value, err := strconv.Atoi(id[index+1:])
		if err == nil && value > maxSuffix {
			maxSuffix = value
		}
	}
	s.nextID = maxSuffix
}

func (s *Supervisor) restoreRunnerDefinitionLocked(definition RunnerDefinition, index int) (*runnerRecord, *RestoreIssue) {
	if errors.Is(definition.AvailabilityError, ErrRunnerEndpointConflict) {
		return unavailableRestoredRecord(definition, index, definition.AvailabilityError), &RestoreIssue{RunnerID: definition.ID, Err: definition.AvailabilityError}
	}
	normalized, err := s.normalizeRestoredRunner(definition)
	if err != nil {
		return unavailableRestoredRecord(definition, index, err), &RestoreIssue{RunnerID: definition.ID, Err: err}
	}
	return restoredRunnerRecord(definition, normalized)
}

// ValidateFileRunner checks the declaration independently of installed artifacts.
func (s *Supervisor) ValidateFileRunner(definition RunnerDefinition) error {
	_, err := s.normalizeRestoredRunner(definition)
	if errors.Is(err, errRunnerPlatformUnavailable) {
		return nil
	}
	return err
}

// ReplaceFileRunner commits a new file definition before changing its idle live record.
// The save callback must only update the file.
func (s *Supervisor) ReplaceFileRunner(definition RunnerDefinition, save func() error) error {
	unlock := s.LockRunnerRegistry()
	defer unlock()
	s.opMu.Lock()
	s.mu.Lock()
	changed := false
	defer func() {
		s.mu.Unlock()
		s.opMu.Unlock()
		if changed {
			s.publishStatusChange()
		}
	}()
	if s.closed {
		return errSupervisorClosed
	}
	current := s.runners[definition.ID]
	if current == nil {
		return errRunnerNotFound(definition.ID)
	}
	if definition.SourcePath == "" || current.snapshot.SourcePath != definition.SourcePath {
		return fmt.Errorf("%w: runner %q does not belong to this service file", ErrFileRunnerLocked, definition.ID)
	}
	if current.cmd != nil || current.restarting || current.snapshot.State == StateStarting || current.snapshot.State == StateRunning {
		return fmt.Errorf("%w: stop runner %q before saving", ErrRunnerRegistryBusy, definition.ID)
	}
	normalized, err := s.normalizeRestoredRunner(definition)
	if err != nil && !errors.Is(err, errRunnerPlatformUnavailable) {
		return err
	}
	definition.FirstHealthyAt = current.snapshot.FirstHealthyAt
	var next *runnerRecord
	if err == nil {
		next, _ = restoredRunnerRecord(definition, normalized)
	} else {
		next = unavailableRestoredRecord(definition, 0, err)
	}
	if next.launch {
		if err := s.validateManagedEndpointLocked(definition.ID, next.snapshot.Host, next.snapshot.Port); err != nil {
			return err
		}
	}
	if err := save(); err != nil {
		return err
	}
	if current.healthCancel != nil {
		current.healthCancel()
	}
	if current.snapshot.Role != next.snapshot.Role {
		s.removeRouteForRoleLocked(current.snapshot.Role, definition.ID)
	}
	s.runners[definition.ID] = next
	s.applyRouteForRecordLocked(next)
	changed = true
	return nil
}

func (s *Supervisor) normalizeRestoredRunner(definition RunnerDefinition) (RunnerSpec, error) {
	if definition.SourcePath != "" && definition.Runtime == RuntimeLlamaCPP {
		device, explicit, err := explicitLlamaDevice(definition.Args)
		if err != nil {
			return RunnerSpec{}, err
		}
		if want := llamaDevice(definition.Backend, strings.TrimSpace(definition.Device)); explicit && want != "" && device != want {
			return RunnerSpec{}, errors.New("args contains a --device that conflicts with the runner's device")
		}
		if definition.Backend == BackendOpenVINO && strings.TrimSpace(definition.Device) != "" {
			if value, ok := runnerEnvironmentValue(definition.Env, "GGML_OPENVINO_DEVICE"); ok && value != strings.TrimSpace(definition.Device) {
				return RunnerSpec{}, errors.New("env.GGML_OPENVINO_DEVICE conflicts with the runner's device")
			}
		}
	}
	if definition.Runtime == RuntimeLiteRT {
		if value, ok := runnerEnvironmentValue(definition.Env, platform.LiteRTCacheEnv); ok && !filepath.IsAbs(value) {
			return RunnerSpec{}, fmt.Errorf("env.%s must be a nonempty absolute path", platform.LiteRTCacheEnv)
		}
	}
	spec := RunnerSpec{
		ID:            definition.ID,
		Runtime:       definition.Runtime,
		Role:          definition.Role,
		Backend:       definition.Backend,
		Device:        definition.Device,
		Executable:    definition.Executable,
		ModelPath:     definition.ModelPath,
		ModelID:       definition.ModelID,
		Host:          definition.Host,
		Port:          definition.Port,
		Launch:        definition.Launch,
		Upstream:      definition.Upstream,
		Command:       append([]string(nil), definition.Command...),
		Verbose:       definition.Verbose,
		RestartPolicy: definition.RestartPolicy,
		LiteRT:        cloneLiteRTSettings(definition.LiteRT),

		fileSourced:             definition.SourcePath != "",
		fileArtifactUnavailable: definition.AvailabilityError != nil,
	}
	if spec.Launch && spec.Runtime == RuntimeLiteRT && (spec.Role == RoleMain || litert.IsNativeEmbeddingModel(spec.ModelPath)) {
		spec.Command = withoutLiteRTConfigArguments(spec.Command)
		if spec.LiteRT != nil {
			spec.LiteRT.ConfigPath = ""
			if !spec.fileSourced {
				spec.LiteRT.CachePath = ""
				spec.LiteRT.GPUDecodeStepsPerSync = 0
				if !slices.Contains(spec.LiteRT.UpstreamDefaults, "gpuDecodeStepsPerSync") {
					spec.LiteRT.UpstreamDefaults = append(spec.LiteRT.UpstreamDefaults, "gpuDecodeStepsPerSync")
				}
			}
		}
	}
	return s.normalizeRunnerSpec(spec, spec.ID)
}

func runnerEnvironmentValue(env map[string]string, name string) (string, bool) {
	for key, value := range env {
		if key == name || (runtime.GOOS == "windows" && strings.EqualFold(key, name)) {
			return value, true
		}
	}
	return "", false
}

func restoredRunnerRecord(definition RunnerDefinition, normalized RunnerSpec) (*runnerRecord, *RestoreIssue) {
	record := newRunnerRecord(normalized)
	record.snapshot.FirstHealthyAt = definition.FirstHealthyAt
	record.origin = definition.RunnerOrigin
	record.snapshot.SourcePath = definition.SourcePath
	record.snapshot.Autostart = definition.Autostart
	record.snapshot.Projector = definition.Projector
	record.args = slices.Clone(definition.Args)
	record.env = maps.Clone(definition.Env)
	record.availabilityError = definition.AvailabilityError
	record.snapshot.Command = runnerCommandPreview(record)
	if err := validateRunnerArtifacts(record.snapshot, record.executable, record.commandOverride, record.availabilityError); err != nil {
		record.snapshot.State = StateUnavailable
		record.snapshot.LastError = err.Error()
		record.snapshot.Detail = err.Error()
		record.snapshot.Health = HealthFailed
		return record, &RestoreIssue{RunnerID: record.snapshot.ID, Err: err}
	}
	return record, nil
}

func newRunnerRecord(spec RunnerSpec) *runnerRecord {
	record := &runnerRecord{
		snapshot: RunnerSnapshot{
			ID:            spec.ID,
			Runtime:       spec.Runtime,
			Role:          spec.Role,
			Backend:       spec.Backend,
			Device:        spec.Device,
			Executable:    spec.Executable,
			ModelPath:     spec.ModelPath,
			ModelID:       spec.ModelID,
			Host:          spec.Host,
			Port:          spec.Port,
			Launch:        spec.Launch,
			Verbose:       spec.Verbose,
			State:         initialState(spec.Launch),
			Upstream:      configuredUpstream(spec.Launch, spec.Upstream, spec.Host, spec.Port),
			Detail:        initialDetail(spec.Launch),
			Health:        HealthUnknown,
			RestartPolicy: spec.RestartPolicy,
			LiteRT:        cloneLiteRTSettings(spec.LiteRT),
		},
		launch:          spec.Launch,
		executable:      spec.Executable,
		commandOverride: append([]string(nil), spec.Command...),
		verbose:         spec.Verbose,
		mode:            initialRuntimeMode(spec.Verbose),
	}
	return record
}

func unavailableRestoredRecord(definition RunnerDefinition, index int, err error) *runnerRecord {
	id := strings.TrimSpace(definition.ID)
	if id == "" {
		id = fmt.Sprintf("unavailable-%d", index)
	}
	record := &runnerRecord{
		origin: definition.RunnerOrigin,
		snapshot: RunnerSnapshot{
			ID:             id,
			SourcePath:     definition.SourcePath,
			Autostart:      definition.Autostart,
			Projector:      definition.Projector,
			Runtime:        definition.Runtime,
			Role:           definition.Role,
			Backend:        definition.Backend,
			Device:         definition.Device,
			Executable:     definition.Executable,
			ModelPath:      definition.ModelPath,
			ModelID:        definition.ModelID,
			Host:           definition.Host,
			Port:           definition.Port,
			Launch:         definition.Launch,
			FirstHealthyAt: definition.FirstHealthyAt,
			Upstream:       definition.Upstream,
			Command:        append([]string(nil), definition.Command...),
			Verbose:        definition.Verbose,
			State:          StateUnavailable,
			LastError:      err.Error(),
			Detail:         err.Error(),
			Health:         HealthFailed,
			RestartPolicy:  definition.RestartPolicy,
			LiteRT:         cloneLiteRTSettings(definition.LiteRT),
		},
		launch:          definition.Launch,
		executable:      definition.Executable,
		commandOverride: append([]string(nil), definition.Command...),
		verbose:         definition.Verbose,
		mode:            initialRuntimeMode(definition.Verbose),

		args:              slices.Clone(definition.Args),
		env:               maps.Clone(definition.Env),
		availabilityError: err,
	}
	return record
}

func validateRunnerArtifacts(snapshot RunnerSnapshot, executable string, command []string, availabilityError error) error {
	if availabilityError != nil {
		return availabilityError
	}
	if !snapshot.Launch {
		return nil
	}
	if len(command) > 0 {
		executable = command[0]
	}
	if _, err := platform.ResolveExecutablePath(executable); err != nil {
		return fmt.Errorf("restored runner executable %q is unavailable: %w", executable, err)
	}
	if strings.TrimSpace(snapshot.ModelPath) == "" {
		return fmt.Errorf("restored runner model path is required")
	}
	if err := validateRunnerFile("model", snapshot.ModelPath); err != nil {
		return err
	}
	if snapshot.Projector != "" {
		return validateRunnerFile("projector", snapshot.Projector)
	}
	if snapshot.SourcePath != "" && snapshot.Runtime == RuntimeLiteRT && snapshot.Role == RoleEmbedding &&
		!litert.IsNativeEmbeddingModel(snapshot.ModelPath) && len(command) > 9 {
		return validateRunnerFile("tokenizer", command[9])
	}
	return nil
}

func validateRunnerFile(artifact, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("runner %s file %q is unavailable: %w", artifact, path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("runner %s file %q must be a regular file", artifact, path)
	}
	return nil
}

func runnerDefinition(record *runnerRecord) RunnerDefinition {
	litertSettings := cloneLiteRTSettings(record.snapshot.LiteRT)
	if litertSettings != nil {
		litertSettings.ConfigPath = ""
	}
	return RunnerDefinition{
		ID:             record.snapshot.ID,
		RunnerOrigin:   record.origin,
		SourcePath:     record.snapshot.SourcePath,
		Autostart:      record.snapshot.Autostart,
		Projector:      record.snapshot.Projector,
		Runtime:        record.snapshot.Runtime,
		Role:           record.snapshot.Role,
		Backend:        record.snapshot.Backend,
		Device:         record.snapshot.Device,
		Executable:     record.executable,
		ModelPath:      record.snapshot.ModelPath,
		ModelID:        record.snapshot.ModelID,
		Host:           record.snapshot.Host,
		Port:           record.snapshot.Port,
		Launch:         record.launch,
		FirstHealthyAt: record.snapshot.FirstHealthyAt,
		Upstream:       record.snapshot.Upstream,
		Command:        append([]string(nil), record.commandOverride...),
		Verbose:        record.verbose,
		RestartPolicy:  record.snapshot.RestartPolicy,
		LiteRT:         litertSettings,

		Args:              slices.Clone(record.args),
		Env:               maps.Clone(record.env),
		AvailabilityError: record.availabilityError,
	}
}
