// Package control defines transport-independent application contracts.
package control

import (
	"context"
	"errors"
	"fmt"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/benchmark"
	"g0litellama/internal/catalog"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

type RuntimeMode string

const (
	RuntimeModeRelease RuntimeMode = "release"
	RuntimeModeDebug   RuntimeMode = "debug"
)

var (
	ErrRunnerNotFound   = errors.New("runner not found")
	ErrFileRunnerLocked = errors.New("file-sourced runner is locked")
	ErrBenchmarkActive  = errors.New("a benchmark is already running")
	ErrOperationActive  = errors.New("operation state path is already active")
)

const (
	MaintenanceResetConfirmation = "RESET APP STATE"
	ModelDeleteConfirmation      = "DELETE MODELS"
	RuntimeDeleteConfirmation    = "DELETE RUNTIME"
)

// LogEntry is a transport-free log projection for local consumers.
type LogEntry struct {
	Seq    uint64
	Source string
	Stream string
	Line   string
}

// LogSource exposes the current local log projection without exposing its
// transport or writer implementation.
type LogSource interface {
	Snapshot() []LogEntry
}

type RuntimeControlConfig struct {
	Upstream         string
	RuntimeExe       string
	RuntimeHost      string
	RuntimePort      *int
	ModelFile        string
	ModelID          string
	HuggingFaceToken *string
	ImportModel      *bool
	LaunchRuntime    *bool
	RuntimeVerbose   *bool
}

type RuntimeStatus struct {
	State       string
	Executable  string
	Version     string
	ModelID     string
	ModelFile   string
	Upstream    string
	Mode        string
	LogSequence uint64
	Detail      string
}

// LiteRTSettings is one immutable LiteRT-LM model configuration.
// UpstreamDefaults names unset fields whose values remain owned by LiteRT-LM.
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

type RunnerSpec struct {
	ID               string
	Runtime          string
	Role             string
	Backend          string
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
	RestartPolicy    string
	LiteRT           *LiteRTSettings
}

type RunnerPatch struct {
	Runtime          string
	Role             string
	Backend          string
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
	RestartPolicy    string
	LiteRT           *LiteRTSettings
}

type RunnerSnapshot struct {
	ID              string
	SourcePath      string
	Autostart       bool
	Projector       string
	Runtime         string
	Role            string
	Backend         string
	Device          string
	Executable      string
	Version         string
	ModelPath       string
	ModelID         string
	Host            string
	Port            int
	Launch          bool
	Implicit        bool
	Verbose         bool
	State           string
	PID             int
	Upstream        string
	Command         []string
	Capabilities    map[string]string
	LastError       string
	LogSequence     uint64
	Detail          string
	Health          string
	LastHealthCheck time.Time
	FirstHealthyAt  time.Time
	HealthFailures  int
	RestartPolicy   string
	RestartAttempts int
	LiteRT          *LiteRTSettings
}

type RunnerSnapshotResponse struct {
	Runners        []RunnerSnapshot
	Routes         map[string]string
	SelectedRoutes map[string]string
}

type RuntimeController interface {
	Start(context.Context, RuntimeMode, RuntimeControlConfig) error
	Stop(context.Context) error
	Restart(context.Context, RuntimeMode, RuntimeControlConfig) error
	Status() RuntimeStatus
}

type RunnerController interface {
	Snapshot() RunnerSnapshotResponse
	CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error)
	UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error)
	RouteRunner(context.Context, string, string) (RunnerSnapshot, error)
	StartRunner(context.Context, string) (RunnerSnapshot, error)
	StopRunner(context.Context, string) (RunnerSnapshot, error)
	RestartRunner(context.Context, string) (RunnerSnapshot, error)
	CloseRunner(context.Context, string) (RunnerSnapshot, error)
}

type RuntimeInstaller interface {
	List(context.Context) ([]runtimeinstaller.Candidate, error)
	UVState() string
	Install(context.Context, string) (runtimeinstaller.Candidate, error)
	Select(context.Context, string) (runtimeinstaller.Candidate, error)
	Delete(context.Context, string) error
}

type BackendProber interface {
	Run(context.Context, backendprobe.Request) error
}

// Operations owns long-running application work and its task projection. UI
// and HTTP code use it to translate requests without managing goroutines,
// cancellation, or task terminal states themselves.
type Operations interface {
	StartRunner(context.Context, store.ActionEnvelope) (Operation, error)
	CreateRunner(context.Context, OperationRequest, RunnerSpec) (Operation, error)
	UpdateRunner(context.Context, OperationRequest, string, RunnerPatch) (Operation, error)
	RouteRunner(context.Context, OperationRequest, string, string) (Operation, error)
	RunnerAction(context.Context, OperationRequest, string, string) (Operation, error)
	CreateAndStartRunner(context.Context, OperationRequest, RunnerSpec) (Operation, error)
	DownloadModel(context.Context, OperationRequest, catalog.DownloadRequest) (Operation, error)
	DownloadHuggingFace(context.Context, OperationRequest, catalog.HuggingFaceDownloadRequest) (Operation, error)
	InstallRuntime(context.Context, OperationRequest, string) (Operation, error)
	DeleteRuntime(context.Context, OperationRequest, string) (Operation, error)
	ProbeBackends(context.Context, OperationRequest, backendprobe.Request) (Operation, error)
	StartBenchmark(context.Context, OperationRequest, string, string, benchmark.EmbeddingOptions) (Operation, error)
	Cancel(context.Context, TaskCancellation) (TaskCancellationResult, error)
	Active(store.TaskID) bool
	Close()
}

// OperationRequest preserves the caller-visible task/action identifier while
// leaving lifecycle management to Operations.
type OperationRequest struct {
	ID     store.ActionID
	Source store.ActionSource
}

type Operation struct {
	ActionID store.ActionID
	TaskID   store.TaskID
	Revision store.StateRevision
	Done     <-chan OperationResult
	start    func()
	finish   func()
}

// Start begins the operation once. Task creation happens before Start so a
// caller can project accepted work before a UI command performs it.
func (o Operation) Start() {
	if o.start != nil {
		o.start()
	}
}

// Finish projects the operation result into its terminal task state once.
// Transports call it after receiving the result so local UI state observes the
// accepted task before a synchronous dependency can complete.
func (o Operation) Finish() {
	if o.finish != nil {
		o.finish()
	}
}

type OperationResult struct {
	Runner    RunnerSnapshot
	Model     catalog.Entry
	Candidate runtimeinstaller.Candidate
	Benchmark benchmark.Report
	Err       error
}

// OperationPanicError preserves a panic for transport boundaries that already
// own recovery and user-facing panic reporting.
type OperationPanicError struct {
	Value any
}

func (e *OperationPanicError) Error() string {
	return fmt.Sprintf("operation panic: %v", e.Value)
}

type OperationActiveError struct {
	StatePath store.StatePath
	TaskID    store.TaskID
}

func (e *OperationActiveError) Error() string {
	return fmt.Sprintf("operation state path %q is already active as task %q", e.StatePath, e.TaskID)
}

func (e *OperationActiveError) Unwrap() error { return ErrOperationActive }

type TaskCancellation struct {
	TaskID  store.TaskID
	Source  store.ActionSource
	Message string
}

type TaskCancellationResult struct {
	TaskID   store.TaskID
	Revision store.StateRevision
	Managed  bool
}

// MaintenanceService owns destructive setup operations after composition has
// bound application state and runner dependencies.
type MaintenanceService interface {
	Reset(context.Context) error
	EnsureNoActiveManagedRunners() error
	DeleteModels(context.Context, []string) ([]catalog.Entry, error)
}
