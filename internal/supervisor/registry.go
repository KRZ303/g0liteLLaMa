package supervisor

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
)

const RunnerRegistryVersion = 1

// RunnerDefinition is durable runner intent. Live process and observation
// fields deliberately live only in RunnerSnapshot.
type RunnerDefinition struct {
	ID            string          `json:"id"`
	Runtime       Runtime         `json:"runtime"`
	Role          Role            `json:"role"`
	Backend       Backend         `json:"backend"`
	Device        string          `json:"device,omitempty"`
	Executable    string          `json:"executable,omitempty"`
	ModelPath     string          `json:"modelPath,omitempty"`
	ModelID       string          `json:"modelId,omitempty"`
	Host          string          `json:"host,omitempty"`
	Port          int             `json:"port,omitempty"`
	Launch        bool            `json:"launch"`
	Upstream      string          `json:"upstream,omitempty"`
	Command       []string        `json:"command,omitempty"`
	Verbose       bool            `json:"verbose,omitempty"`
	RestartPolicy RestartPolicy   `json:"restartPolicy,omitempty"`
	LiteRT        *LiteRTSettings `json:"litert,omitempty"`
}

// RunnerRegistry is versioned durable runner intent and explicit role
// selections. Live proxy routes remain in Snapshot.
type RunnerRegistry struct {
	Version int                `json:"version"`
	Runners []RunnerDefinition `json:"runners,omitempty"`
	Routes  map[Role]string    `json:"routes,omitempty"`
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
		Version: RunnerRegistryVersion,
		Runners: make([]RunnerDefinition, 0, len(s.runners)),
		Routes:  make(map[Role]string, len(s.selectedRoutes)),
	}
	for _, record := range s.runners {
		registry.Runners = append(registry.Runners, runnerDefinition(record))
	}
	sort.Slice(registry.Runners, func(i, j int) bool {
		return registry.Runners[i].ID < registry.Runners[j].ID
	})
	for role, id := range s.selectedRoutes {
		registry.Routes[role] = id
	}
	return registry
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
	s.nextID = 0
	issues := make([]RestoreIssue, 0)
	if defaultRecord != nil {
		s.runners[DefaultMainRunnerID] = defaultRecord
	}
	for index, definition := range definitions {
		if defaultRecord != nil && definition.ID == DefaultMainRunnerID {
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
	}
	if spec.Launch && spec.Runtime == RuntimeLiteRT && (spec.Role == RoleMain || litert.IsNativeEmbeddingModel(spec.ModelPath)) {
		spec.Command = withoutLiteRTConfigArguments(spec.Command)
		if spec.LiteRT != nil {
			spec.LiteRT.ConfigPath = ""
			spec.LiteRT.CachePath = ""
			spec.LiteRT.GPUDecodeStepsPerSync = 0
			if !slices.Contains(spec.LiteRT.UpstreamDefaults, "gpuDecodeStepsPerSync") {
				spec.LiteRT.UpstreamDefaults = append(spec.LiteRT.UpstreamDefaults, "gpuDecodeStepsPerSync")
			}
		}
	}
	normalized, err := s.normalizeRunnerSpec(spec, spec.ID)
	if err != nil {
		return unavailableRestoredRecord(definition, index, err), &RestoreIssue{RunnerID: definition.ID, Err: err}
	}
	record := newRunnerRecord(normalized)
	if err := validateRestoredManagedArtifacts(normalized); err != nil {
		record.snapshot.State = StateUnavailable
		record.snapshot.LastError = err.Error()
		record.snapshot.Detail = err.Error()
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
	record.snapshot.Command = runnerCommandPreview(record)
	return record
}

func unavailableRestoredRecord(definition RunnerDefinition, index int, err error) *runnerRecord {
	id := strings.TrimSpace(definition.ID)
	if id == "" {
		id = fmt.Sprintf("unavailable-%d", index)
	}
	record := &runnerRecord{
		snapshot: RunnerSnapshot{
			ID:            id,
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
			State:         StateUnavailable,
			LastError:     err.Error(),
			Detail:        err.Error(),
			Health:        HealthFailed,
			RestartPolicy: definition.RestartPolicy,
			LiteRT:        cloneLiteRTSettings(definition.LiteRT),
		},
		launch:          definition.Launch,
		executable:      definition.Executable,
		commandOverride: append([]string(nil), definition.Command...),
		verbose:         definition.Verbose,
		mode:            initialRuntimeMode(definition.Verbose),
	}
	return record
}

func validateRestoredManagedArtifacts(spec RunnerSpec) error {
	if !spec.Launch {
		return nil
	}
	executable := spec.Executable
	if len(spec.Command) > 0 {
		executable = spec.Command[0]
	}
	if _, err := platform.ResolveExecutablePath(executable); err != nil {
		return fmt.Errorf("restored runner executable %q is unavailable: %w", executable, err)
	}
	if strings.TrimSpace(spec.ModelPath) == "" {
		return fmt.Errorf("restored runner model path is required")
	}
	info, err := os.Stat(spec.ModelPath)
	if err != nil {
		return fmt.Errorf("restored runner model file %q is unavailable: %w", spec.ModelPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("restored runner model file %q is a directory", spec.ModelPath)
	}
	return nil
}

func runnerDefinition(record *runnerRecord) RunnerDefinition {
	litertSettings := cloneLiteRTSettings(record.snapshot.LiteRT)
	if litertSettings != nil {
		litertSettings.ConfigPath = ""
	}
	return RunnerDefinition{
		ID:            record.snapshot.ID,
		Runtime:       record.snapshot.Runtime,
		Role:          record.snapshot.Role,
		Backend:       record.snapshot.Backend,
		Device:        record.snapshot.Device,
		Executable:    record.executable,
		ModelPath:     record.snapshot.ModelPath,
		ModelID:       record.snapshot.ModelID,
		Host:          record.snapshot.Host,
		Port:          record.snapshot.Port,
		Launch:        record.launch,
		Upstream:      record.snapshot.Upstream,
		Command:       append([]string(nil), record.commandOverride...),
		Verbose:       record.verbose,
		RestartPolicy: record.snapshot.RestartPolicy,
		LiteRT:        litertSettings,
	}
}
