package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxyroute"
	"g0litellama/internal/runnerbackend"
)

const DefaultMainRunnerID = "main-litert"

const (
	runnerStartupTimeout      = 3 * time.Minute
	runnerStartupPollInterval = 250 * time.Millisecond
	runnerStopGracePeriod     = time.Second
	defaultHealthInterval     = 15 * time.Second
	defaultHealthTimeout      = 2 * time.Second
	defaultHealthFailures     = 3
	defaultRestartAttempts    = 3
	defaultRestartBackoff     = time.Second
	maxRestartBackoff         = 30 * time.Second
)

const DefaultLlamaExecutableName = "llama-server"

type Runtime string

const (
	RuntimeLiteRT   Runtime = "litert"
	RuntimeLlamaCPP Runtime = "llamacpp"
)

type Role string

const (
	RoleMain      Role = "main"
	RoleEmbedding Role = "embedding"
	RoleReranking Role = "reranking"
	RoleDecision  Role = "decision"
)

type Backend = runnerbackend.Backend

const (
	BackendCPU      Backend = runnerbackend.CPU
	BackendGPU      Backend = runnerbackend.GPU
	BackendNPU      Backend = runnerbackend.NPU
	BackendMetal    Backend = runnerbackend.Metal
	BackendVulkan   Backend = runnerbackend.Vulkan
	BackendCUDA     Backend = runnerbackend.CUDA
	BackendCUDA12   Backend = runnerbackend.CUDA12
	BackendCUDA13   Backend = runnerbackend.CUDA13
	BackendOpenVINO Backend = runnerbackend.OpenVINO
	BackendSYCL     Backend = runnerbackend.SYCL
)

type State string

const (
	StateCreated     State = "created"
	StateExternal    State = "external"
	StateStarting    State = "starting"
	StateRunning     State = "running"
	StateStopped     State = "stopped"
	StateExited      State = "exited"
	StateUnavailable State = "unavailable"
)

type HealthStatus string

const (
	HealthUnknown  HealthStatus = "unknown"
	HealthHealthy  HealthStatus = "healthy"
	HealthDegraded HealthStatus = "degraded"
	HealthFailed   HealthStatus = "failed"
)

type RestartPolicy string

const (
	RestartNever     RestartPolicy = "never"
	RestartOnFailure RestartPolicy = "on-failure"
)

type RuntimeMode string

const (
	RuntimeModeRelease RuntimeMode = "release"
	RuntimeModeDebug   RuntimeMode = "debug"
)

type Config struct {
	DefaultLiteRT        LiteRTConfig
	DisableDefaultLiteRT bool
	ServiceMode          bool
	ServiceListenAddr    string
	Logs                 LogSink
	StdoutTee            io.Writer
	StderrTee            io.Writer
	ImportModel          bool
	OnStatusChange       func(Snapshot)
	PersistFirstHealthy  func(RunnerRegistry) error
	Logf                 func(string, ...any)
	// Context owns background health work. Call Close when no parent context
	// exists, such as in short-lived embedding callers.
	Context                context.Context
	HealthInterval         time.Duration
	HealthTimeout          time.Duration
	HealthFailureThreshold int
	HealthProbe            func(context.Context, string) error
	Now                    func() time.Time
	RestartMaxAttempts     int
	RestartBackoff         time.Duration
	RestartWait            func(context.Context, time.Duration) error
	RunnerRuntimeDir       string
	LiteRTCacheDir         litert.CacheDir
	LlamaCacheDir          string
	PlatformOS             string
	PlatformArch           string
}

type LiteRTSettings struct {
	Backend               string   `json:"backend"`
	MaxNumTokens          int      `json:"maxNumTokens"`
	Cache                 string   `json:"cache"`
	CachePath             string   `json:"cachePath"`
	CPUThreadCount        int      `json:"cpuThreadCount"`
	GPUDecodeStepsPerSync int      `json:"gpuDecodeStepsPerSync"`
	SpeculativeDecoding   bool     `json:"speculativeDecoding"`
	ActivationDataType    string   `json:"activationDataType"`
	VisionBackend         string   `json:"visionBackend"`
	AudioBackend          string   `json:"audioBackend"`
	Thinking              bool     `json:"thinking"`
	ThinkingBudget        int      `json:"thinkingBudget"`
	UpstreamDefaults      []string `json:"upstreamDefaults"`
	ConfigPath            string   `json:"configPath,omitempty"`
}

type LiteRTConfig struct {
	Launch           bool
	Implicit         bool
	Executable       string
	Host             string
	Port             int
	Upstream         string
	ModelFile        string
	ModelID          string
	HuggingFaceToken string
	Verbose          bool
}

type LiteRTPatch struct {
	Launch           *bool
	Executable       string
	Host             string
	Port             int
	Upstream         string
	ModelPath        string
	ModelID          string
	HuggingFaceToken *string
	ImportModel      *bool
	Verbose          *bool
}

type DefaultLiteRTConfig struct {
	Launch           bool
	Executable       string
	Host             string
	Port             int
	Upstream         string
	ModelFile        string
	ModelID          string
	HuggingFaceToken string
	ImportModel      bool
	Verbose          bool
}

type RunnerSpec struct {
	ID               string
	Runtime          Runtime
	Role             Role
	Backend          Backend
	Device           string
	Executable       string
	ModelPath        string
	ModelID          string
	Host             string
	Port             int
	Launch           bool
	Upstream         string
	Command          []string
	CommandLine      string
	HuggingFaceToken string
	Verbose          bool
	RestartPolicy    RestartPolicy
	LiteRT           *LiteRTSettings

	fileSourced             bool
	fileArtifactUnavailable bool
}

type RunnerPatch struct {
	Runtime          Runtime
	Role             Role
	Backend          Backend
	Device           *string
	Executable       string
	ModelPath        string
	ModelID          string
	Host             string
	Port             *int
	Launch           *bool
	Upstream         string
	Command          []string
	CommandLine      *string
	HuggingFaceToken *string
	Verbose          *bool
	RestartPolicy    RestartPolicy
	LiteRT           *LiteRTSettings
}

type RunnerSnapshot struct {
	ID              string            `json:"id"`
	SourcePath      string            `json:"sourcePath,omitempty"`
	Autostart       bool              `json:"autostart,omitempty"`
	Projector       string            `json:"projector,omitempty"`
	Runtime         Runtime           `json:"runtime"`
	Role            Role              `json:"role"`
	Backend         Backend           `json:"backend"`
	Device          string            `json:"device,omitempty"`
	Executable      string            `json:"executable,omitempty"`
	Version         string            `json:"version,omitempty"`
	ModelPath       string            `json:"modelPath,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	Host            string            `json:"host,omitempty"`
	Port            int               `json:"port,omitempty"`
	Launch          bool              `json:"launch"`
	Implicit        bool              `json:"implicit,omitempty"`
	Verbose         bool              `json:"verbose"`
	State           State             `json:"state"`
	PID             int               `json:"pid,omitempty"`
	Upstream        string            `json:"upstream,omitempty"`
	Command         []string          `json:"command,omitempty"`
	Capabilities    map[string]string `json:"capabilities,omitempty"`
	LastError       string            `json:"lastError,omitempty"`
	LogSequence     uint64            `json:"logSequence,omitempty"`
	Detail          string            `json:"detail,omitempty"`
	Health          HealthStatus      `json:"health"`
	LastHealthCheck time.Time         `json:"lastHealthCheck,omitempty"`
	FirstHealthyAt  time.Time         `json:"firstHealthyAt,omitzero"`
	HealthFailures  int               `json:"healthFailures,omitempty"`
	RestartPolicy   RestartPolicy     `json:"restartPolicy"`
	RestartAttempts int               `json:"restartAttempts,omitempty"`
	LiteRT          *LiteRTSettings   `json:"litert,omitempty"`
}

type Snapshot struct {
	Runners        []RunnerSnapshot `json:"runners"`
	Routes         map[Role]string  `json:"routes"`
	SelectedRoutes map[Role]string  `json:"selectedRoutes,omitempty"`
}

type RuntimeStatus struct {
	State       string `json:"state"`
	Executable  string `json:"executable,omitempty"`
	Version     string `json:"version,omitempty"`
	ModelID     string `json:"modelId,omitempty"`
	ModelFile   string `json:"modelFile,omitempty"`
	Upstream    string `json:"upstream,omitempty"`
	Mode        string `json:"mode,omitempty"`
	LogSequence uint64 `json:"logSequence,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type LogSink interface {
	Writer(source string, stream string, tee io.Writer, secrets ...string) io.Writer
	LatestSeq() uint64
}

type Supervisor struct {
	opMu       sync.Mutex
	mu         sync.RWMutex
	registryMu sync.Mutex

	runners        map[string]*runnerRecord
	routes         map[Role]string
	selectedRoutes map[Role]string

	serviceMode              bool
	serviceListenAddr        string
	serviceRoutesInitialized bool

	logs                LogSink
	stdoutTee           io.Writer
	stderrTee           io.Writer
	defaultLiteRT       LiteRTConfig
	importModel         bool
	onStatusChange      func(Snapshot)
	persistFirstHealthy func(RunnerRegistry) error
	logf                func(string, ...any)
	healthContext       context.Context
	healthCancel        context.CancelFunc
	healthInterval      time.Duration
	healthTimeout       time.Duration
	healthFailures      int
	healthProbe         func(context.Context, string) error
	now                 func() time.Time
	restartMaxAttempts  int
	restartBackoff      time.Duration
	restartWait         func(context.Context, time.Duration) error
	runnerRuntimeDir    string
	liteRTCacheDir      litert.CacheDir
	llamaCacheDir       string
	platformOS          string
	platformArch        string
	nextID              int
	// closed latches shutdown so a start racing teardown cannot publish a child
	// that the caller's shutdown snapshot never sees. Guarded by mu.
	closed bool
}

type runnerRecord struct {
	snapshot         RunnerSnapshot
	origin           string
	launch           bool
	executable       string
	commandOverride  []string
	huggingFaceToken string
	verbose          bool
	mode             RuntimeMode
	cmd              *exec.Cmd
	done             chan error
	stopped          bool

	args              []string
	env               map[string]string
	availabilityError error

	// stopGeneration increments on every explicit stop or close. A scheduled
	// restart captures it and aborts if it changed while the backoff ran.
	stopGeneration    uint64
	restarting        bool
	startSeq          uint64
	startCancel       context.CancelFunc
	healthCancel      context.CancelFunc
	healthUnavailable bool
	restartPending    bool
	// healthySince is when the runner last became continuously healthy. It is
	// cleared by any failure, restart, or process exit, and gates handing the
	// restart budget back. Guarded by mu.
	healthySince       time.Time
	firstHealthPending bool
}

type runnerStartConfig struct {
	snapshot         RunnerSnapshot
	executable       string
	commandOverride  []string
	args             []string
	env              map[string]string
	huggingFaceToken string
	verbose          bool
	mode             RuntimeMode
	importModel      bool
}

func New(config Config) *Supervisor {
	healthContext := config.Context
	if healthContext == nil {
		healthContext = context.Background()
	}
	healthContext, healthCancel := context.WithCancel(healthContext)
	supervisor := &Supervisor{
		runners:             map[string]*runnerRecord{},
		routes:              map[Role]string{},
		selectedRoutes:      map[Role]string{},
		serviceMode:         config.ServiceMode,
		serviceListenAddr:   config.ServiceListenAddr,
		logs:                config.Logs,
		stdoutTee:           config.StdoutTee,
		stderrTee:           config.StderrTee,
		defaultLiteRT:       config.DefaultLiteRT,
		importModel:         config.ImportModel,
		onStatusChange:      config.OnStatusChange,
		persistFirstHealthy: config.PersistFirstHealthy,
		logf:                config.Logf,
		healthContext:       healthContext,
		healthCancel:        healthCancel,
		healthInterval:      configuredDuration(config.HealthInterval, defaultHealthInterval),
		healthTimeout:       configuredDuration(config.HealthTimeout, defaultHealthTimeout),
		healthFailures:      configuredCount(config.HealthFailureThreshold, defaultHealthFailures),
		healthProbe:         config.HealthProbe,
		now:                 config.Now,
		restartMaxAttempts:  configuredCount(config.RestartMaxAttempts, defaultRestartAttempts),
		restartBackoff:      configuredDuration(config.RestartBackoff, defaultRestartBackoff),
		restartWait:         config.RestartWait,
		runnerRuntimeDir:    resolveRunnerRuntimeDir(config.RunnerRuntimeDir),
		liteRTCacheDir:      config.LiteRTCacheDir,
		llamaCacheDir:       config.LlamaCacheDir,
		platformOS:          firstNonEmpty(config.PlatformOS, runtime.GOOS),
		platformArch:        firstNonEmpty(config.PlatformArch, runtime.GOARCH),
	}
	if supervisor.healthProbe == nil {
		supervisor.healthProbe = supervisor.probeRunnerHealth
	}
	if supervisor.now == nil {
		supervisor.now = time.Now
	}
	if supervisor.restartWait == nil {
		supervisor.restartWait = waitForRestart
	}
	if !config.DisableDefaultLiteRT && !config.ServiceMode {
		supervisor.addDefaultLiteRTRunner(config.DefaultLiteRT)
	}
	return supervisor
}

func (s *Supervisor) addDefaultLiteRTRunner(config LiteRTConfig) {
	host := config.Host
	if host == "" {
		host = litert.DefaultRuntimeHost
	}
	port := config.Port
	if port == 0 {
		port = litert.DefaultRuntimePort
	}
	modelID := config.ModelID
	if modelID == "" {
		modelID = litert.DefaultModelID
	}

	state := StateCreated
	detail := "LiteRT-LM runtime has not been started yet."
	if !config.Launch {
		state = StateExternal
		detail = "g0liteLLaMa is proxying an externally managed LiteRT-LM server."
	}

	upstream := configuredUpstream(config.Launch, config.Upstream, host, port)
	var liteRTSettings *LiteRTSettings
	if config.Launch {
		liteRTSettings = defaultLiteRTSettings(string(BackendCPU), liteRTRunnerConfigPath(s.runnerRuntimeDir, DefaultMainRunnerID))
	}
	record := &runnerRecord{
		origin: RunnerOriginBootDefault,
		snapshot: RunnerSnapshot{
			ID:            DefaultMainRunnerID,
			Runtime:       RuntimeLiteRT,
			Role:          RoleMain,
			Backend:       BackendCPU,
			Executable:    config.Executable,
			ModelPath:     config.ModelFile,
			ModelID:       modelID,
			Host:          host,
			Port:          port,
			Launch:        config.Launch,
			Implicit:      config.Implicit && !config.Launch,
			Verbose:       config.Verbose,
			State:         state,
			Upstream:      upstream,
			Detail:        detail,
			Health:        HealthUnknown,
			RestartPolicy: RestartNever,
			LiteRT:        liteRTSettings,
		},
		launch:           config.Launch,
		executable:       config.Executable,
		huggingFaceToken: strings.TrimSpace(config.HuggingFaceToken),
		verbose:          config.Verbose,
		mode:             initialRuntimeMode(config.Verbose),
	}
	record.snapshot.Command = runnerCommandPreview(record)
	s.runners[DefaultMainRunnerID] = record
	s.applyRouteForRecordLocked(record)
	s.startHealthMonitor(record)
}

func (s *Supervisor) CreateRunner(spec RunnerSpec) (string, error) {
	s.mu.Lock()
	normalized, err := s.normalizeRunnerSpec(spec, s.nextRunnerIDLocked(spec))
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if _, exists := s.runners[normalized.ID]; exists {
		s.mu.Unlock()
		return "", fmt.Errorf("runner %q already exists", normalized.ID)
	}
	if normalized.Launch {
		if err := s.validateManagedEndpointLocked(normalized.ID, normalized.Host, normalized.Port); err != nil {
			s.mu.Unlock()
			return "", err
		}
	}

	record := &runnerRecord{
		origin: RunnerOriginUser,
		snapshot: RunnerSnapshot{
			ID:            normalized.ID,
			Runtime:       normalized.Runtime,
			Role:          normalized.Role,
			Backend:       normalized.Backend,
			Device:        normalized.Device,
			Executable:    normalized.Executable,
			ModelPath:     normalized.ModelPath,
			ModelID:       normalized.ModelID,
			Host:          normalized.Host,
			Port:          normalized.Port,
			Launch:        normalized.Launch,
			Verbose:       normalized.Verbose,
			State:         initialState(normalized.Launch),
			Upstream:      configuredUpstream(normalized.Launch, normalized.Upstream, normalized.Host, normalized.Port),
			Detail:        initialDetail(normalized.Launch),
			Health:        HealthUnknown,
			RestartPolicy: normalized.RestartPolicy,
			LiteRT:        cloneLiteRTSettings(normalized.LiteRT),
		},
		launch:           normalized.Launch,
		executable:       normalized.Executable,
		commandOverride:  append([]string(nil), normalized.Command...),
		huggingFaceToken: strings.TrimSpace(normalized.HuggingFaceToken),
		verbose:          normalized.Verbose,
		mode:             initialRuntimeMode(normalized.Verbose),
	}
	record.snapshot.Command = runnerCommandPreview(record)

	s.runners[record.snapshot.ID] = record
	if !record.launch && (!s.serviceMode || s.selectedRoutes[record.snapshot.Role] == "") {
		s.replaceRouteForRecordLocked(record)
	} else {
		s.applyRouteForRecordLocked(record)
	}
	s.mu.Unlock()
	s.publishStatusChange()
	s.startHealthMonitor(record)
	return record.snapshot.ID, nil
}

func (s *Supervisor) Runner(id string) (RunnerSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	record, ok := s.runners[id]
	if !ok {
		return RunnerSnapshot{}, false
	}

	return cloneRunnerSnapshot(record.snapshot), true
}

func (s *Supervisor) UpdateRunner(id string, patch RunnerPatch) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	record := s.runners[id]
	if record == nil {
		s.mu.Unlock()
		return fmt.Errorf("runner %q not found", id)
	}
	if record.snapshot.SourcePath != "" {
		s.mu.Unlock()
		return fileRunnerLocked(id)
	}
	if record.restarting {
		s.mu.Unlock()
		return fmt.Errorf("runner %q is restarting", id)
	}
	if record.cmd != nil || record.snapshot.State == StateRunning || record.snapshot.State == StateStarting {
		s.mu.Unlock()
		return fmt.Errorf("runner %q cannot be updated while %s", id, record.snapshot.State)
	}
	spec := recordSpec(record)
	applyRunnerPatch(&spec, patch)
	normalized, err := s.normalizeRunnerSpec(spec, spec.ID)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if normalized.Launch {
		if err := s.validateManagedEndpointLocked(normalized.ID, normalized.Host, normalized.Port); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	stopHealth := record.healthCancel
	record.healthCancel = nil
	// Cancel before replacement so the old probe cannot publish into the new record.
	if stopHealth != nil {
		stopHealth()
	}
	oldLiteRT := cloneLiteRTSettings(record.snapshot.LiteRT)

	oldRole := record.snapshot.Role
	record.origin = RunnerOriginUser
	if errors.Is(record.availabilityError, ErrRunnerEndpointConflict) {
		record.availabilityError = nil
	}
	record.launch = normalized.Launch
	record.executable = normalized.Executable
	record.commandOverride = append([]string(nil), normalized.Command...)
	if patch.HuggingFaceToken != nil {
		record.huggingFaceToken = strings.TrimSpace(*patch.HuggingFaceToken)
	}
	if patch.Verbose != nil {
		record.verbose = *patch.Verbose
	}
	record.mode = initialRuntimeMode(record.verbose)
	record.snapshot.Runtime = normalized.Runtime
	record.snapshot.Role = normalized.Role
	record.snapshot.Backend = normalized.Backend
	record.snapshot.Executable = normalized.Executable
	record.snapshot.ModelPath = normalized.ModelPath
	record.snapshot.ModelID = normalized.ModelID
	record.snapshot.Host = normalized.Host
	record.snapshot.Port = normalized.Port
	record.snapshot.Launch = normalized.Launch
	if normalized.Launch || patch.Upstream != "" || patch.Host != "" || patch.Port != nil {
		record.snapshot.Implicit = false
	}
	record.snapshot.Verbose = record.verbose
	record.snapshot.RestartPolicy = normalized.RestartPolicy
	record.snapshot.LiteRT = cloneLiteRTSettings(normalized.LiteRT)
	record.snapshot.PID = 0
	record.snapshot.Upstream = configuredUpstream(
		normalized.Launch,
		normalized.Upstream,
		normalized.Host,
		normalized.Port,
	)
	record.snapshot.State = initialState(normalized.Launch)
	record.snapshot.Detail = initialDetail(normalized.Launch)
	record.snapshot.LastError = ""
	if oldRole == RoleDecision {
		record.snapshot.Capabilities = nil
	}
	record.snapshot.Command = runnerCommandPreview(record)
	if oldRole != normalized.Role {
		s.removeRouteForRoleLocked(oldRole, record.snapshot.ID)
	}
	s.applyRouteForRecordLocked(record)
	s.mu.Unlock()
	var cleanupErr error
	if oldLiteRT != nil && oldLiteRT.ConfigPath != "" && (normalized.LiteRT == nil || normalized.LiteRT.ConfigPath != oldLiteRT.ConfigPath) {
		cleanupErr = removeLiteRTRuntimeDir(oldLiteRT)
	}
	// Publish and restore monitoring even when filesystem cleanup fails.
	s.publishStatusChange()
	s.startHealthMonitor(record)
	return cleanupErr
}

// writeLiteRTEmbeddingScript installs the embedded server script at the
// supervisor-owned path that command validation already pinned.
func writeLiteRTEmbeddingScript(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create LiteRT embedding runner directory: %w", err)
	}
	if err := os.WriteFile(path, litert.EmbeddingServerScript, 0o600); err != nil {
		return fmt.Errorf("write LiteRT embedding server script: %w", err)
	}
	return nil
}

func (s *Supervisor) withLiteRTDefaults(spec RunnerSpec) RunnerSpec {
	if !spec.Launch || spec.Runtime != RuntimeLiteRT {
		return spec
	}
	if !spec.fileSourced && strings.TrimSpace(spec.Executable) == "" {
		spec.Executable = s.defaultLiteRT.Executable
	}
	// Embedding runners never inherit the main model: importing under the main
	// model ID would repoint the shared LiteRT registry entry.
	if !spec.fileSourced && spec.Role != RoleEmbedding && strings.TrimSpace(spec.ModelPath) == "" {
		spec.ModelPath = s.defaultLiteRT.ModelFile
	}
	if !spec.fileSourced && spec.Role != RoleEmbedding && strings.TrimSpace(spec.ModelID) == "" {
		spec.ModelID = firstNonEmpty(s.defaultLiteRT.ModelID, litert.DefaultModelID)
	}
	if (spec.Role == RoleMain || litert.IsNativeEmbeddingModel(spec.ModelPath)) && spec.LiteRT == nil {
		spec.LiteRT = defaultLiteRTSettings(string(spec.Backend), "")
	}
	if spec.Role == RoleMain && spec.LiteRT != nil {
		if spec.Backend == BackendNPU {
			if slices.Contains(spec.LiteRT.UpstreamDefaults, "visionBackend") {
				spec.LiteRT.VisionBackend = string(BackendNPU)
				spec.LiteRT.UpstreamDefaults = slices.DeleteFunc(spec.LiteRT.UpstreamDefaults, func(field string) bool {
					return field == "visionBackend"
				})
			}
			if slices.Contains(spec.LiteRT.UpstreamDefaults, "audioBackend") {
				spec.LiteRT.AudioBackend = string(BackendNPU)
				spec.LiteRT.UpstreamDefaults = slices.DeleteFunc(spec.LiteRT.UpstreamDefaults, func(field string) bool {
					return field == "audioBackend"
				})
			}
		}
	}
	return spec
}

func defaultLiteRTSettings(backend, configPath string) *LiteRTSettings {
	return &LiteRTSettings{Backend: backend, ConfigPath: configPath, UpstreamDefaults: []string{
		"maxNumTokens", "cache", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType",
		"visionBackend", "audioBackend", "thinking", "thinkingBudget",
	}}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (s *Supervisor) RouteRunner(role Role, id string) (RunnerSnapshot, error) {
	if !isRole(role) {
		return RunnerSnapshot{}, fmt.Errorf("invalid runner role %q", role)
	}

	s.mu.Lock()
	runner, err := s.routeRecordLocked(role, id)
	if err != nil {
		s.mu.Unlock()
		return RunnerSnapshot{}, err
	}
	s.mu.Unlock()
	s.publishStatusChange()
	return runner, nil
}

func (s *Supervisor) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.snapshotLocked()
}

func (s *Supervisor) LegacyStatus() RuntimeStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	record := s.runners[DefaultMainRunnerID]
	if record == nil {
		return RuntimeStatus{
			State:  string(StateUnavailable),
			Detail: "default LiteRT runner is not configured",
		}
	}

	snapshot := record.snapshot
	status := RuntimeStatus{
		State:       string(snapshot.State),
		Executable:  snapshot.Executable,
		Version:     snapshot.Version,
		ModelID:     snapshot.ModelID,
		ModelFile:   snapshot.ModelPath,
		Upstream:    snapshot.Upstream,
		Mode:        string(record.mode),
		LogSequence: s.latestLogSeq(),
		Detail:      snapshot.Detail,
	}
	return status
}

func (s *Supervisor) UpstreamForPath(path string) (string, bool) {
	runner, ok := s.RoutedRunnerForPath(path)
	return runner.Upstream, ok
}

// RoutedRunnerForPath freezes route identity and upstream under one lock.
func (s *Supervisor) RoutedRunnerForPath(path string) (RunnerSnapshot, bool) {
	role := Role(proxyroute.RoleForPath(path))

	s.mu.RLock()
	defer s.mu.RUnlock()

	record := s.runners[s.routes[role]]
	if record == nil || !runnerCanRoute(record.snapshot) || record.snapshot.Upstream == "" {
		return RunnerSnapshot{}, false
	}
	return cloneRunnerSnapshot(record.snapshot), true
}

func (s *Supervisor) StartRunner(ctx context.Context, id string) error {
	s.opMu.Lock()
	record, err := s.recordForUpdate(id)
	if err != nil {
		s.opMu.Unlock()
		return err
	}
	if s.runnerRestarting(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is restarting", id)
	}
	startSeq, start, err := s.prepareRecordStartLocked(id, record, false, false)
	s.opMu.Unlock()
	if err != nil || !start {
		return err
	}

	return s.startRecord(ctx, record, startSeq)
}

func (s *Supervisor) StopRunner(ctx context.Context, id string) error {
	s.opMu.Lock()
	record, err := s.recordForUpdate(id)
	if err != nil {
		s.opMu.Unlock()
		return err
	}
	if s.runnerRestarting(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is restarting", id)
	}
	s.bumpStopGeneration(record)
	if !s.markRecordStopping(record) {
		// Caller cancellation must not abort process cleanup.
		err := s.stopRecord(context.Background(), record)
		s.opMu.Unlock()
		if err == nil {
			s.clearRunnerLogs(id)
		}
		return err
	}
	s.opMu.Unlock()
	err = s.stopRecord(context.Background(), record)
	if err == nil {
		s.clearRunnerLogs(id)
	}
	return err
}

func (s *Supervisor) CloseRunner(ctx context.Context, id string) (RunnerSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	record, err := s.recordForUpdate(id)
	if err != nil {
		return RunnerSnapshot{}, err
	}
	if record.snapshot.SourcePath != "" && !s.shuttingDown() {
		return RunnerSnapshot{}, fileRunnerLocked(id)
	}
	if s.runnerRestarting(record) {
		return RunnerSnapshot{}, fmt.Errorf("runner %q is restarting", id)
	}
	s.bumpStopGeneration(record)
	closed := s.runnerSnapshot(record)
	if err := s.stopRecord(ctx, record); err != nil {
		return RunnerSnapshot{}, err
	}
	if closed.State == StateRunning || closed.State == StateStarting {
		closed.State = StateStopped
		closed.Detail = "Runner process was stopped and closed."
		closed.LastError = ""
	}

	s.mu.Lock()
	if s.runners[id] == nil {
		s.mu.Unlock()
		return RunnerSnapshot{}, errRunnerNotFound(id)
	}
	s.removeRecordLocked(id)
	s.mu.Unlock()
	if err := removeLiteRTRuntimeDir(closed.LiteRT); err != nil {
		return RunnerSnapshot{}, err
	}
	if closed.Launch && closed.Runtime == RuntimeLiteRT && closed.Role == RoleEmbedding {
		if err := os.RemoveAll(filepath.Dir(litert.EmbeddingServerScriptPath(s.runnerRuntimeDir, id))); err != nil {
			return RunnerSnapshot{}, fmt.Errorf("remove LiteRT embedding runner directory: %w", err)
		}
	}
	s.publishStatusChange()
	return closed, nil
}

func (s *Supervisor) RestartRunner(ctx context.Context, id string) error {
	return s.restartRunner(ctx, id, nil, 0)
}

// restartScheduledRunner runs an automatic restart. The captured generation
// makes an explicit stop that arrives during the backoff win over the restart,
// even after the scheduled path already stopped the old process.
func (s *Supervisor) restartScheduledRunner(ctx context.Context, id string, record *runnerRecord, generation uint64) error {
	return s.restartRunner(ctx, id, record, generation)
}

func (s *Supervisor) restartRunner(ctx context.Context, id string, scheduled *runnerRecord, generation uint64) error {
	s.opMu.Lock()
	record, err := s.recordForUpdate(id)
	if err != nil {
		s.opMu.Unlock()
		return err
	}
	if scheduled != nil && !s.scheduledRestartAllowed(scheduled, generation) {
		s.opMu.Unlock()
		return nil
	}
	if s.runnerStopping(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is stopping", id)
	}
	if !s.markRecordRestarting(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is restarting", id)
	}
	s.markRecordStopping(record)
	s.opMu.Unlock()
	if err := s.stopRecord(context.Background(), record); err != nil {
		s.clearRecordRestarting(record)
		return err
	}
	s.clearRunnerLogs(id)
	s.opMu.Lock()
	if scheduled != nil && !s.scheduledRestartAllowed(scheduled, generation) {
		s.opMu.Unlock()
		s.clearRecordRestarting(record)
		return nil
	}
	startSeq, start, err := s.prepareRecordStartLocked(id, record, true, false)
	s.opMu.Unlock()
	if err != nil || !start {
		s.clearRecordRestarting(record)
		return err
	}
	defer s.clearRecordRestarting(record)

	return s.startRecord(ctx, record, startSeq)
}

func (s *Supervisor) StartDefaultLiteRT(
	ctx context.Context,
	mode RuntimeMode,
	patch LiteRTPatch,
) error {
	if s.serviceMode {
		return errors.New("legacy runtime start is unavailable in service mode; use the runner controls")
	}
	s.opMu.Lock()
	record, err := s.recordForUpdate(DefaultMainRunnerID)
	if err != nil {
		s.opMu.Unlock()
		return err
	}
	if record.snapshot.SourcePath != "" {
		s.opMu.Unlock()
		return fileRunnerLocked(DefaultMainRunnerID)
	}
	if s.runnerStopping(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is stopping", DefaultMainRunnerID)
	}
	if s.runnerRestarting(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is restarting", DefaultMainRunnerID)
	}
	if s.runnerState(record) == StateStarting {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is starting", DefaultMainRunnerID)
	}
	if err := s.applyDefaultLiteRTPatch(record, mode, patch); err != nil {
		s.opMu.Unlock()
		return err
	}
	startSeq, start, err := s.prepareRecordStartLocked(DefaultMainRunnerID, record, false, true)
	s.opMu.Unlock()
	if err != nil || !start {
		return err
	}

	return s.startRecord(ctx, record, startSeq)
}

func (s *Supervisor) RestartDefaultLiteRT(
	ctx context.Context,
	mode RuntimeMode,
	patch LiteRTPatch,
) error {
	if s.serviceMode {
		return errors.New("legacy runtime restart is unavailable in service mode; use the runner controls")
	}
	s.opMu.Lock()
	record, err := s.recordForUpdate(DefaultMainRunnerID)
	if err != nil {
		s.opMu.Unlock()
		return err
	}
	if record.snapshot.SourcePath != "" {
		s.opMu.Unlock()
		return fileRunnerLocked(DefaultMainRunnerID)
	}
	if s.runnerStopping(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is stopping", DefaultMainRunnerID)
	}
	if !s.markRecordRestarting(record) {
		s.opMu.Unlock()
		return fmt.Errorf("runner %q is restarting", DefaultMainRunnerID)
	}
	s.markRecordStopping(record)
	s.opMu.Unlock()
	if err := s.stopRecord(context.Background(), record); err != nil {
		s.clearRecordRestarting(record)
		return err
	}
	s.opMu.Lock()
	if err := s.applyDefaultLiteRTPatch(record, mode, patch); err != nil {
		s.clearRecordRestarting(record)
		s.opMu.Unlock()
		return err
	}
	startSeq, start, err := s.prepareRecordStartLocked(DefaultMainRunnerID, record, true, true)
	s.opMu.Unlock()
	if err != nil || !start {
		s.clearRecordRestarting(record)
		return err
	}
	defer s.clearRecordRestarting(record)

	return s.startRecord(ctx, record, startSeq)
}

func (s *Supervisor) DefaultLiteRTConfig() DefaultLiteRTConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()

	record := s.runners[DefaultMainRunnerID]
	if record == nil {
		return DefaultLiteRTConfig{}
	}

	return DefaultLiteRTConfig{
		Launch:           record.launch,
		Executable:       record.executable,
		Host:             record.snapshot.Host,
		Port:             record.snapshot.Port,
		Upstream:         record.snapshot.Upstream,
		ModelFile:        record.snapshot.ModelPath,
		ModelID:          record.snapshot.ModelID,
		HuggingFaceToken: record.huggingFaceToken,
		ImportModel:      s.importModel,
		Verbose:          record.verbose,
	}
}

func (s *Supervisor) startRecord(ctx context.Context, record *runnerRecord, startSeq uint64) error {
	startCtx, cancel := context.WithCancel(ctx)
	if !s.publishStartCancel(record, startSeq, cancel) {
		cancel()
		return s.startStoppedError(s.runnerSnapshot(record).ID)
	}
	defer s.clearStartCancel(record, startSeq, cancel)

	config := s.runnerStartConfig(record)
	switch config.snapshot.Runtime {
	case RuntimeLiteRT:
		return s.startLiteRTRunner(startCtx, record, startSeq, config)
	case RuntimeLlamaCPP:
		return s.startLlamaRunner(startCtx, record, startSeq, config)
	default:
		err := fmt.Errorf("runtime %q cannot be started yet", config.snapshot.Runtime)
		s.markStartUnavailable(record, startSeq, err)
		return err
	}
}

func (s *Supervisor) startLlamaRunner(
	ctx context.Context,
	record *runnerRecord,
	startSeq uint64,
	config runnerStartConfig,
) error {
	snapshot := config.snapshot
	command := append([]string(nil), config.commandOverride...)
	if len(command) == 0 {
		exe := config.executable
		if snapshot.SourcePath == "" {
			path, err := findExecutable(exe, DefaultLlamaExecutableName)
			if err != nil {
				s.markStartUnavailable(record, startSeq, err)
				return err
			}
			exe = path
		}
		if strings.TrimSpace(snapshot.ModelPath) == "" {
			err := errors.New("llama.cpp model path is required")
			s.markStartUnavailable(record, startSeq, err)
			return err
		}
		if stat, err := os.Stat(snapshot.ModelPath); err != nil || stat.IsDir() {
			if err == nil {
				err = fmt.Errorf("%s is a directory", snapshot.ModelPath)
			}
			err = fmt.Errorf("llama.cpp model file %q is not usable: %w", snapshot.ModelPath, err)
			s.markStartUnavailable(record, startSeq, err)
			return err
		}
		command = buildLlamaServerCommand(ctx, exe, snapshot, config.args).Args
	}

	exe := command[0]
	ctx = platform.WithCommandLogSource(ctx, "runner:"+snapshot.ID)
	version := detectExecutableVersion(ctx, exe, platform.LlamaCacheEnv, s.llamaCacheDir, config.env)
	if !s.updateStartingRecord(record, startSeq, func(next *RunnerSnapshot) {
		next.State = StateStarting
		next.Executable = exe
		next.Version = version
		next.Upstream = litert.BuildUpstreamURL(snapshot.Host, snapshot.Port)
		next.Command = append([]string(nil), command...)
		next.Detail = "Starting llama.cpp OpenAI-compatible server."
		next.LastError = ""
	}) {
		return s.startStoppedError(snapshot.ID)
	}

	processCtx := context.WithoutCancel(ctx)
	cmd, err := s.commandContext(processCtx, command, snapshot)
	if err != nil {
		s.markStartUnavailable(record, startSeq, err)
		return err
	}
	platform.SetCommandEnvironment(cmd, config.env)
	if s.startStopped(record, startSeq) {
		return s.startStoppedError(snapshot.ID)
	}
	s.setRunnerOutput(cmd, snapshot)
	if err := startManagedProcess(cmd); err != nil {
		err := fmt.Errorf("start llama-server: %w", err)
		s.markStartUnavailable(record, startSeq, err)
		return err
	}

	done := make(chan error, 1)
	upstream := litert.BuildUpstreamURL(snapshot.Host, snapshot.Port)
	if !s.publishStartedProcess(record, startSeq, cmd, done, upstream, "Waiting for llama.cpp OpenAI-compatible server.") {
		killUnpublishedProcess(cmd)
		return s.startStoppedError(snapshot.ID)
	}

	go s.wait(processCtx, snapshot.ID, cmd, done)
	capabilities, err := s.waitForRunnerReady(ctx, upstream, done, decisionModelID(snapshot))
	if err != nil {
		s.handleStartupFailure(record, startSeq, done, err)
		return err
	}
	if !s.markStartHealthy(record, startSeq, "llama.cpp server process is serving.", capabilities) {
		return s.startStoppedError(snapshot.ID)
	}
	s.startHealthMonitor(record)
	return nil
}

func (s *Supervisor) startLiteRTRunner(
	ctx context.Context,
	record *runnerRecord,
	startSeq uint64,
	config runnerStartConfig,
) error {
	snapshot := config.snapshot
	if snapshot.LiteRT != nil {
		configPath, err := s.writeLiteRTRunnerConfig(snapshot)
		if err != nil {
			s.markStartUnavailable(record, startSeq, err)
			return err
		}
		snapshot.LiteRT.ConfigPath = configPath
	}
	modelFile := snapshot.ModelPath
	if modelFile == "" {
		modelFile = litert.FindDefaultModelFile()
	}
	command := append([]string(nil), config.commandOverride...)
	if len(command) == 0 {
		exe := config.executable
		if snapshot.SourcePath == "" {
			path, err := findLiteRTExecutable(exe)
			if err != nil {
				s.markStartUnavailable(record, startSeq, err)
				return err
			}
			exe = path
		}
		command = buildLiteRTServeCommand(exe, snapshot, config.mode == RuntimeModeDebug || config.verbose)
	}
	exe := command[0]
	ctx = platform.WithCommandLogSource(ctx, "runner:"+snapshot.ID)
	cacheDir := s.liteRTCacheDir
	if value, ok := runnerEnvironmentValue(config.env, platform.LiteRTCacheEnv); ok {
		cacheDir = litert.CacheDir(value)
	}
	version := detectExecutableVersion(ctx, exe, platform.LiteRTCacheEnv, string(cacheDir), config.env)

	if !s.updateStartingRecord(record, startSeq, func(next *RunnerSnapshot) {
		next.State = StateStarting
		next.Executable = exe
		next.Version = version
		next.ModelPath = modelFile
		next.Upstream = litert.BuildUpstreamURL(snapshot.Host, snapshot.Port)
		next.Command = append([]string(nil), command...)
		next.LiteRT = cloneLiteRTSettings(snapshot.LiteRT)
		next.Detail = "Starting LiteRT-LM OpenAI-compatible server."
		next.LastError = ""
	}) {
		return s.startStoppedError(snapshot.ID)
	}

	if snapshot.Role == RoleEmbedding && !litert.IsNativeEmbeddingModel(snapshot.ModelPath) {
		if err := writeLiteRTEmbeddingScript(command[1]); err != nil {
			s.markStartUnavailable(record, startSeq, err)
			return err
		}
	} else if config.importModel || snapshot.SourcePath != "" || snapshot.Role == RoleEmbedding {
		err := cacheDir.EnsureModelImportedWithEnvironment(
			ctx,
			exe,
			modelFile,
			snapshot.ModelID,
			config.huggingFaceToken,
			config.env,
		)
		if err != nil {
			if s.startStopped(record, startSeq) {
				return err
			}
			s.markStartUnavailable(record, startSeq, err)
			return err
		}
	}
	if s.startStopped(record, startSeq) {
		return s.startStoppedError(snapshot.ID)
	}

	serveVerbose := config.mode == RuntimeModeDebug || config.verbose
	processCtx := context.WithoutCancel(ctx)
	if len(config.commandOverride) == 0 {
		command = buildLiteRTServeCommand(exe, snapshot, serveVerbose)
	}
	cmd, err := s.commandContext(processCtx, command, snapshot)
	if err != nil {
		s.markStartUnavailable(record, startSeq, err)
		return err
	}
	platform.SetCommandEnvironment(cmd, config.env)
	if s.startStopped(record, startSeq) {
		return s.startStoppedError(snapshot.ID)
	}
	s.setRunnerOutput(cmd, snapshot)
	if err := startManagedProcess(cmd); err != nil {
		err := fmt.Errorf("start litert-lm serve: %w", err)
		s.markStartUnavailable(record, startSeq, err)
		return err
	}

	done := make(chan error, 1)
	upstream := litert.BuildUpstreamURL(snapshot.Host, snapshot.Port)
	if !s.publishStartedProcess(record, startSeq, cmd, done, upstream, "Waiting for LiteRT-LM OpenAI-compatible server.") {
		killUnpublishedProcess(cmd)
		return s.startStoppedError(snapshot.ID)
	}

	go s.wait(processCtx, snapshot.ID, cmd, done)
	if _, err := s.waitForRunnerReady(ctx, upstream, done, ""); err != nil {
		s.handleStartupFailure(record, startSeq, done, err)
		return err
	}
	if !s.markStartHealthy(record, startSeq, "LiteRT-LM server process is serving.", nil) {
		return s.startStoppedError(snapshot.ID)
	}
	s.startHealthMonitor(record)
	return nil
}

func (s *Supervisor) runnerStartConfig(record *runnerRecord) runnerStartConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return runnerStartConfig{
		snapshot:         cloneRunnerSnapshot(record.snapshot),
		executable:       record.executable,
		commandOverride:  append([]string(nil), record.commandOverride...),
		args:             slices.Clone(record.args),
		env:              maps.Clone(record.env),
		huggingFaceToken: record.huggingFaceToken,
		verbose:          record.verbose,
		mode:             record.mode,
		importModel:      s.importModel,
	}
}

// recordForUpdate returns a live runnerRecord pointer. Callers must hold opMu
// before calling it and keep opMu held while mutating lifecycle fields through
// that pointer; s.mu only protects each individual read/write.
func (s *Supervisor) recordForUpdate(id string) (*runnerRecord, error) {
	s.mu.RLock()
	record := s.runners[id]
	s.mu.RUnlock()
	if record == nil {
		return nil, fmt.Errorf("runner %q not found", id)
	}
	return record, nil
}

func (s *Supervisor) prepareRecordStartLocked(
	id string,
	record *runnerRecord,
	interruptStarting bool,
	markValidationUnavailable bool,
) (uint64, bool, error) {
	if s.shuttingDown() {
		return 0, false, errSupervisorClosed
	}
	if s.runnerStopping(record) {
		return 0, false, fmt.Errorf("runner %q is stopping", id)
	}
	state := s.runnerState(record)
	if state == StateRunning {
		return 0, false, nil
	}
	if state == StateStarting && !interruptStarting {
		return 0, false, fmt.Errorf("runner %q is starting", id)
	}
	snapshot := s.runnerSnapshot(record)
	if record.availabilityError != nil && (snapshot.Role == RoleDecision || errors.Is(record.availabilityError, ErrRunnerEndpointConflict)) {
		return 0, false, record.availabilityError
	}
	if snapshot.SourcePath != "" {
		if err := validateRunnerArtifacts(snapshot, record.executable, record.commandOverride, record.availabilityError); err != nil {
			s.markUnavailable(record, err)
			return 0, false, err
		}
	}
	if snapshot.Launch && snapshot.Runtime == RuntimeLiteRT {
		if err := litert.ValidateModelID(snapshot.ModelID); err != nil {
			if markValidationUnavailable {
				s.markUnavailable(record, err)
			}
			return 0, false, err
		}
	}
	if err := s.validateManagedEndpointStart(id); err != nil {
		if markValidationUnavailable {
			s.markUnavailable(record, err)
		}
		return 0, false, err
	}
	if !record.launch {
		s.updateRecord(record, func(snapshot *RunnerSnapshot) {
			snapshot.State = StateExternal
			snapshot.Upstream = configuredUpstream(false, snapshot.Upstream, snapshot.Host, snapshot.Port)
			snapshot.Detail = "g0liteLLaMa is proxying an externally managed runner."
			snapshot.LastError = ""
		})
		return 0, false, nil
	}
	return s.beginRecordStart(record), true, nil
}

// startStoppedError names why a start stopped short. Shutdown is called out so
// callers racing teardown can tell a clean rejection from a real failure.
func (s *Supervisor) startStoppedError(id string) error {
	if s.shuttingDown() {
		return fmt.Errorf("runner %q start was stopped: %w", id, errSupervisorClosed)
	}
	return fmt.Errorf("runner %q start was stopped", id)
}

func (s *Supervisor) shuttingDown() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.closed
}

func (s *Supervisor) runnerRestarting(record *runnerRecord) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return record.restarting
}

func (s *Supervisor) markRecordRestarting(record *runnerRecord) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.restarting {
		return false
	}
	record.restarting = true
	return true
}

func (s *Supervisor) clearRecordRestarting(record *runnerRecord) {
	s.mu.Lock()
	record.restarting = false
	s.mu.Unlock()
}

func (s *Supervisor) runnerState(record *runnerRecord) State {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return record.snapshot.State
}

func (s *Supervisor) runnerStopping(record *runnerRecord) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return record.stopped && record.cmd != nil && record.cmd.Process != nil
}

func (s *Supervisor) markRecordStopping(record *runnerRecord) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.cmd != nil && record.cmd.Process != nil {
		record.stopped = true
		return true
	}
	return false
}

// bumpStopGeneration records an explicit stop so a restart scheduled before it
// cannot revive the runner. Callers hold opMu.
func (s *Supervisor) bumpStopGeneration(record *runnerRecord) {
	s.mu.Lock()
	record.stopGeneration++
	s.mu.Unlock()
}

// scheduledRestartAllowed reports whether an automatic restart may still
// start. The caller holds opMu, so an explicit stop cannot interleave between
// this check and beginRecordStart.
func (s *Supervisor) scheduledRestartAllowed(record *runnerRecord, generation uint64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return !s.closed &&
		s.runners[record.snapshot.ID] == record &&
		record.stopGeneration == generation
}

func (s *Supervisor) runnerSnapshot(record *runnerRecord) RunnerSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return cloneRunnerSnapshot(record.snapshot)
}

func (s *Supervisor) updateRecord(record *runnerRecord, update func(*RunnerSnapshot)) {
	s.mu.Lock()
	update(&record.snapshot)
	s.applyRouteForRecordLocked(record)
	s.mu.Unlock()
	s.publishStatusChange()
}

func (s *Supervisor) beginRecordStart(record *runnerRecord) uint64 {
	s.mu.Lock()
	record.startSeq++
	startSeq := record.startSeq
	record.stopped = false
	record.healthySince = time.Time{}
	record.startCancel = nil
	record.snapshot.State = StateStarting
	record.snapshot.Detail = "Runner startup requested."
	record.snapshot.LastError = ""
	if record.snapshot.Role == RoleDecision {
		record.snapshot.Capabilities = nil
	}
	s.mu.Unlock()
	s.publishStatusChange()
	return startSeq
}

func (s *Supervisor) publishStartCancel(record *runnerRecord, startSeq uint64, cancel context.CancelFunc) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.startStoppedLocked(record, startSeq) {
		return false
	}
	record.startCancel = cancel
	return true
}

func (s *Supervisor) clearStartCancel(record *runnerRecord, startSeq uint64, cancel context.CancelFunc) {
	s.mu.Lock()
	if s.runners[record.snapshot.ID] == record && record.startSeq == startSeq {
		record.startCancel = nil
	}
	s.mu.Unlock()
	// Release the per-start context on the success path too. Cancel is
	// idempotent, and the child was started with a detached context.
	if cancel != nil {
		cancel()
	}
}

func (s *Supervisor) updateStartingRecord(record *runnerRecord, startSeq uint64, update func(*RunnerSnapshot)) bool {
	s.mu.Lock()
	if s.startStoppedLocked(record, startSeq) {
		s.mu.Unlock()
		return false
	}
	update(&record.snapshot)
	s.applyRouteForRecordLocked(record)
	s.mu.Unlock()
	s.publishStatusChange()
	return true
}

func (s *Supervisor) publishStartedProcess(
	record *runnerRecord,
	startSeq uint64,
	cmd *exec.Cmd,
	done chan error,
	upstream string,
	detail string,
) bool {
	s.mu.Lock()
	// Refusing to publish after Close is what keeps a start that raced teardown
	// from leaking a child: both callers kill the unpublished process.
	if s.closed || s.startStoppedLocked(record, startSeq) {
		s.mu.Unlock()
		return false
	}
	record.cmd = cmd
	record.done = done
	record.stopped = false
	record.snapshot.State = StateStarting
	record.snapshot.PID = cmd.Process.Pid
	record.snapshot.Command = append([]string(nil), cmd.Args...)
	record.snapshot.Upstream = upstream
	record.snapshot.Detail = detail
	record.snapshot.LastError = ""
	s.mu.Unlock()
	s.publishStatusChange()
	return true
}

func (s *Supervisor) startStopped(record *runnerRecord, startSeq uint64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.startStoppedLocked(record, startSeq)
}

func (s *Supervisor) startStoppedLocked(record *runnerRecord, startSeq uint64) bool {
	return s.closed ||
		s.runners[record.snapshot.ID] != record ||
		record.startSeq != startSeq ||
		record.stopped
}

func (s *Supervisor) markStartUnavailable(record *runnerRecord, startSeq uint64, err error) bool {
	var snapshot RunnerSnapshot
	if !s.updateStartingRecord(record, startSeq, func(next *RunnerSnapshot) {
		next.State = StateUnavailable
		next.LastError = err.Error()
		next.Detail = err.Error()
		snapshot = cloneRunnerSnapshot(*next)
	}) {
		return false
	}
	s.logUnavailable(snapshot, err)
	return true
}

func (s *Supervisor) markUnavailable(record *runnerRecord, err error) {
	s.logUnavailable(s.runnerSnapshot(record), err)
	s.updateRecord(record, func(snapshot *RunnerSnapshot) {
		snapshot.State = StateUnavailable
		snapshot.LastError = err.Error()
		snapshot.Detail = err.Error()
	})
}

func (s *Supervisor) logUnavailable(snapshot RunnerSnapshot, err error) {
	if s.logf == nil {
		return
	}
	s.logf(
		"runner lifecycle event=unavailable runner_id=%q runtime=%q role=%q upstream=%q error=%q",
		snapshot.ID,
		snapshot.Runtime,
		snapshot.Role,
		snapshot.Upstream,
		err.Error(),
	)
}

func (s *Supervisor) applyDefaultLiteRTPatch(
	record *runnerRecord,
	mode RuntimeMode,
	patch LiteRTPatch,
) error {
	if !isRuntimeMode(mode) {
		return fmt.Errorf("runtime mode must be %q or %q", RuntimeModeRelease, RuntimeModeDebug)
	}
	if patch.Port != 0 && !isValidPort(patch.Port) {
		return errors.New("runtime port must be between 1 and 65535")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record.mode = mode
	if patch.Launch != nil {
		record.launch = *patch.Launch
		record.snapshot.Launch = record.launch
	}
	if record.launch || patch.Upstream != "" || patch.Host != "" || patch.Port > 0 {
		record.snapshot.Implicit = false
	}
	if patch.Executable != "" {
		record.executable = patch.Executable
		record.snapshot.Executable = patch.Executable
	}
	if patch.Host != "" {
		record.snapshot.Host = patch.Host
	}
	if patch.Port > 0 {
		record.snapshot.Port = patch.Port
	}
	if patch.ModelPath != "" {
		record.snapshot.ModelPath = patch.ModelPath
	}
	if patch.ModelID != "" {
		record.snapshot.ModelID = patch.ModelID
	}
	if patch.HuggingFaceToken != nil {
		record.huggingFaceToken = strings.TrimSpace(*patch.HuggingFaceToken)
	}
	if patch.ImportModel != nil {
		s.importModel = *patch.ImportModel
	}
	if patch.Verbose != nil {
		record.verbose = *patch.Verbose
		record.snapshot.Verbose = record.verbose
	}

	upstream := patch.Upstream
	if upstream == "" {
		upstream = record.snapshot.Upstream
	}
	record.snapshot.Upstream = configuredUpstream(record.launch, upstream, record.snapshot.Host, record.snapshot.Port)
	return nil
}

func (s *Supervisor) writer(id string, stream string, tee io.Writer, secrets ...string) io.Writer {
	if s.logs == nil {
		if len(secrets) > 0 {
			// The tee requires the line-oriented redaction sink for private output.
			return nil
		}
		return tee
	}
	return s.logs.Writer("runner:"+id, stream, tee, secrets...)
}

func (s *Supervisor) setRunnerOutput(cmd *exec.Cmd, snapshot RunnerSnapshot) {
	var secrets []string
	if snapshot.SourcePath != "" {
		secrets = runnerCommandSecrets(cmd)
	}
	cmd.Stdout = s.writer(snapshot.ID, "stdout", s.stdoutTee, secrets...)
	cmd.Stderr = s.writer(snapshot.ID, "stderr", s.stderrTee, secrets...)
}

func (s *Supervisor) clearRunnerLogs(id string) {
	if clearer, ok := s.logs.(interface{ ClearSource(string) }); ok {
		clearer.ClearSource("runner:" + id)
	}
}

func (s *Supervisor) publishStatusChange() {
	if s.onStatusChange == nil {
		return
	}
	s.onStatusChange(s.Snapshot())
}

func (s *Supervisor) snapshotLocked() Snapshot {
	runners := make([]RunnerSnapshot, 0, len(s.runners))
	for _, record := range s.runners {
		snapshot := cloneRunnerSnapshot(record.snapshot)
		if s.logs != nil && snapshot.LogSequence == 0 {
			snapshot.LogSequence = s.logs.LatestSeq()
		}
		runners = append(runners, snapshot)
	}
	sort.Slice(runners, func(i int, j int) bool {
		return runners[i].ID < runners[j].ID
	})

	return Snapshot{
		Runners:        runners,
		Routes:         maps.Clone(s.routes),
		SelectedRoutes: maps.Clone(s.selectedRoutes),
	}
}

func cloneRunnerSnapshot(snapshot RunnerSnapshot) RunnerSnapshot {
	snapshot.Command = append([]string(nil), snapshot.Command...)
	snapshot.LiteRT = cloneLiteRTSettings(snapshot.LiteRT)
	if snapshot.Capabilities != nil {
		capabilities := make(map[string]string, len(snapshot.Capabilities))
		for key, value := range snapshot.Capabilities {
			capabilities[key] = value
		}
		snapshot.Capabilities = capabilities
	}
	return snapshot
}

func recordSpec(record *runnerRecord) RunnerSpec {
	return RunnerSpec{
		ID:               record.snapshot.ID,
		Runtime:          record.snapshot.Runtime,
		Role:             record.snapshot.Role,
		Backend:          record.snapshot.Backend,
		Device:           record.snapshot.Device,
		Executable:       record.executable,
		ModelPath:        record.snapshot.ModelPath,
		ModelID:          record.snapshot.ModelID,
		Host:             record.snapshot.Host,
		Port:             record.snapshot.Port,
		Launch:           record.launch,
		Upstream:         record.snapshot.Upstream,
		Command:          append([]string(nil), record.commandOverride...),
		HuggingFaceToken: record.huggingFaceToken,
		Verbose:          record.verbose,
		RestartPolicy:    record.snapshot.RestartPolicy,
		LiteRT:           cloneLiteRTSettings(record.snapshot.LiteRT),
	}
}

func applyRunnerPatch(spec *RunnerSpec, patch RunnerPatch) {
	if patch.Runtime != "" {
		spec.Runtime = patch.Runtime
	}
	if patch.Role != "" {
		spec.Role = patch.Role
	}
	if patch.Backend != "" {
		spec.Backend = patch.Backend
	}
	if patch.Device != nil {
		spec.Device = *patch.Device
	}
	if patch.Executable != "" {
		spec.Executable = patch.Executable
	}
	if patch.ModelPath != "" {
		spec.ModelPath = patch.ModelPath
	}
	if patch.ModelID != "" {
		spec.ModelID = patch.ModelID
	}
	if patch.Host != "" {
		spec.Host = patch.Host
	}
	if patch.Port != nil {
		spec.Port = *patch.Port
	}
	if patch.Launch != nil {
		spec.Launch = *patch.Launch
	}
	if patch.Upstream != "" {
		spec.Upstream = patch.Upstream
	}
	if patch.CommandLine != nil {
		spec.Command = nil
		spec.CommandLine = *patch.CommandLine
	} else if patch.Command != nil {
		spec.Command = append([]string(nil), patch.Command...)
		spec.CommandLine = ""
	}
	if patch.HuggingFaceToken != nil {
		spec.HuggingFaceToken = strings.TrimSpace(*patch.HuggingFaceToken)
	}
	if patch.Verbose != nil {
		spec.Verbose = *patch.Verbose
	}
	if patch.RestartPolicy != "" {
		spec.RestartPolicy = patch.RestartPolicy
	}
	if patch.LiteRT != nil {
		spec.LiteRT = cloneLiteRTSettings(patch.LiteRT)
	}
}

func (s *Supervisor) latestLogSeq() uint64 {
	if s.logs == nil {
		return 0
	}
	return s.logs.LatestSeq()
}

func (s *Supervisor) nextRunnerIDLocked(spec RunnerSpec) string {
	if strings.TrimSpace(spec.ID) != "" {
		return strings.TrimSpace(spec.ID)
	}
	role := spec.Role
	if role == "" {
		role = RoleMain
	}
	runtimeName := spec.Runtime
	if runtimeName == "" {
		runtimeName = RuntimeLiteRT
	}
	for {
		s.nextID++
		candidate := string(role) + "-" + string(runtimeName) + "-" + strconv.Itoa(s.nextID)
		if role == RoleDecision {
			candidate = "LM-D-" + strconv.Itoa(s.nextID)
		}
		if _, exists := s.runners[candidate]; !exists {
			return candidate
		}
	}
}
