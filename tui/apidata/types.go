// Package apidata defines the TUI-local data types for g0liteLLaMa HTTP API
// payloads (matching the JSON schemas documented in API.md) plus pure
// presentation metadata for the Launch wizard. It has zero imports of
// g0litellama/internal packages: the TUI is an API consumer, and these shapes
// mirror the wire contract, not core internals.
package apidata

import "time"

// ── runtimes, roles, offload modes ──────────────────────────────────────────

const (
	RuntimeLiteRT   = "litert"
	RuntimeLlamaCPP = "llamacpp"

	RoleMain      = "main"
	RoleEmbedding = "embedding"
	RoleReranking = "reranking"

	OffloadFit = "fit-to-memory"
	OffloadAll = "offload-all"
)

// LiteRTBackends and LlamaBackends are the static backend menus shown before
// server discovery loads.
var (
	LiteRTBackends = []string{"cpu", "gpu", "npu"}
	LlamaBackends  = []string{"cpu", "gpu", "metal", "vulkan", "openvino", "cuda13", "cuda12", "sycl"}
)

// ── runners (GET /g0litellama/v1/runners, /state/runners) ───────────────────

// RunnerSnapshot mirrors the runner JSON shape served by the API.
type RunnerSnapshot struct {
	ID              string            `json:"id"`
	Runtime         string            `json:"runtime"`
	Role            string            `json:"role"`
	Backend         string            `json:"backend"`
	Device          string            `json:"device,omitempty"`
	Executable      string            `json:"executable,omitempty"`
	Version         string            `json:"version,omitempty"`
	ModelPath       string            `json:"modelPath,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	Host            string            `json:"host,omitempty"`
	Port            int               `json:"port,omitempty"`
	Launch          bool              `json:"launch"`
	Verbose         bool              `json:"verbose"`
	State           string            `json:"state"`
	PID             int               `json:"pid,omitempty"`
	Upstream        string            `json:"upstream,omitempty"`
	Command         []string          `json:"command,omitempty"`
	Capabilities    map[string]string `json:"capabilities,omitempty"`
	LastError       string            `json:"lastError,omitempty"`
	LogSequence     uint64            `json:"logSequence,omitempty"`
	Detail          string            `json:"detail,omitempty"`
	Health          string            `json:"health"`
	HealthFailures  int               `json:"healthFailures,omitempty"`
	RestartPolicy   string            `json:"restartPolicy"`
	RestartAttempts int               `json:"restartAttempts,omitempty"`
}

// RunnerSnapshotResponse is the runners + routes response shape.
type RunnerSnapshotResponse struct {
	Runners []RunnerSnapshot  `json:"runners"`
	Routes  map[string]string `json:"routes"`
}

// RunnerSpec is the runner creation payload (POST /g0litellama/v1/runners).
type RunnerSpec struct {
	ID               string   `json:"id,omitempty"`
	Runtime          string   `json:"runtime"`
	Role             string   `json:"role"`
	Backend          string   `json:"backend"`
	Device           string   `json:"device,omitempty"`
	Executable       string   `json:"executable,omitempty"`
	ModelPath        string   `json:"modelPath,omitempty"`
	ModelID          string   `json:"modelId,omitempty"`
	Host             string   `json:"host,omitempty"`
	Port             int      `json:"port,omitempty"`
	Launch           bool     `json:"launch"`
	Upstream         string   `json:"upstream,omitempty"`
	Command          []string `json:"command,omitempty"`
	CommandLine      string   `json:"commandLine,omitempty"`
	HuggingFaceToken string   `json:"huggingFaceToken,omitempty"`
	Verbose          bool     `json:"verbose,omitempty"`
	RestartPolicy    string   `json:"restartPolicy,omitempty"`
}

// RunnerPatch is the runner update payload (PATCH /g0litellama/v1/runners/{id}).
type RunnerPatch struct {
	Runtime          string   `json:"runtime,omitempty"`
	Role             string   `json:"role,omitempty"`
	Backend          string   `json:"backend,omitempty"`
	Device           *string  `json:"device,omitempty"`
	Executable       string   `json:"executable,omitempty"`
	ModelPath        string   `json:"modelPath,omitempty"`
	ModelID          string   `json:"modelId,omitempty"`
	Host             string   `json:"host,omitempty"`
	Port             *int     `json:"port,omitempty"`
	Launch           *bool    `json:"launch,omitempty"`
	Upstream         string   `json:"upstream,omitempty"`
	Command          []string `json:"command,omitempty"`
	CommandLine      *string  `json:"commandLine,omitempty"`
	HuggingFaceToken *string  `json:"huggingFaceToken,omitempty"`
	Verbose          *bool    `json:"verbose,omitempty"`
	RestartPolicy    string   `json:"restartPolicy,omitempty"`
}

// RuntimeStatus mirrors the legacy runtime status JSON shape.
type RuntimeStatus struct {
	State      string `json:"state,omitempty"`
	Executable string `json:"executable,omitempty"`
	Version    string `json:"version,omitempty"`
	ModelID    string `json:"modelId,omitempty"`
	ModelFile  string `json:"modelFile,omitempty"`
	Upstream   string `json:"upstream,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// LogEntry is one runtime log line from the WebSocket/logs API.
type LogEntry struct {
	Seq    uint64 `json:"seq"`
	Source string `json:"source"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

// ── model catalog (GET /g0litellama/v1/models) ──────────────────────────────

// CatalogState is a catalog entry state.
type CatalogState string

const (
	StateMissing     CatalogState = "missing"
	StatePresent     CatalogState = "present"
	StateDownloading CatalogState = "downloading"
	StateError       CatalogState = "error"
)

// CatalogEntry mirrors the model catalog entry JSON shape.
type CatalogEntry struct {
	ID              string       `json:"id"`
	Repo            string       `json:"repo"`
	Filename        string       `json:"filename"`
	TargetPath      string       `json:"targetPath"`
	Runtime         string       `json:"runtime"`
	Role            string       `json:"role"`
	Variant         string       `json:"variant"`
	Required        bool         `json:"required"`
	Source          string       `json:"source"`
	State           CatalogState `json:"state"`
	BytesDownloaded int64        `json:"bytesDownloaded,omitempty"`
	SizeBytes       int64        `json:"sizeBytes,omitempty"`
	SHA256          string       `json:"sha256"`
	LastError       string       `json:"lastError,omitempty"`
}

// DownloadSourceNextcloud is the Nextcloud download source type.
const DownloadSourceNextcloud = "nextcloud"

// DownloadSource selects an alternate model download source.
type DownloadSource struct {
	Type           string `json:"type,omitempty"`
	PublicShareURL string `json:"publicShareUrl,omitempty"`
}

// DownloadRequest is the model download payload.
type DownloadRequest struct {
	ID     string         `json:"id"`
	Source DownloadSource `json:"source,omitempty"`
}

// DefaultSetupModelIDs returns the default installer model selection.
func DefaultSetupModelIDs() []string {
	return []string{"gemma4-litert", "qwen3-embedding-iq4-mungert", "qwen3-reranker-q4km"}
}

// ── hardware (GET /g0litellama/v1/hardware) ─────────────────────────────────

type HardwareInventory struct {
	OS           string        `json:"os"`
	OSVersion    string        `json:"osVersion,omitempty"`
	Architecture string        `json:"architecture"`
	CPU          CPUInfo       `json:"cpu"`
	GPUs         []GPU         `json:"gpus"`
	Accelerators []Accelerator `json:"accelerators"`
}

type CPUInfo struct {
	Model        string `json:"model,omitempty"`
	LogicalCores int    `json:"logicalCores"`
}

type GPU struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Vendor       string    `json:"vendor"`
	Kind         string    `json:"kind"`
	Accelerators []string  `json:"accelerators"`
	CUDA         *CUDAInfo `json:"cuda,omitempty"`
}

type CUDAInfo struct {
	DriverSupportedVersion string `json:"driverSupportedVersion,omitempty"`
	ToolkitVersion         string `json:"toolkitVersion,omitempty"`
	DriverSupportedMajor   int    `json:"driverSupportedMajor,omitempty"`
	ToolkitMajor           int    `json:"toolkitMajor,omitempty"`
	DriverSupportedSource  string `json:"driverSupportedSource,omitempty"`
	ToolkitSource          string `json:"toolkitSource,omitempty"`
}

type Accelerator struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Source string `json:"source,omitempty"`
}

// ── backend readiness (GET /g0litellama/v1/backend-readiness) ───────────────

const (
	BackendStateAvailable   = "available"
	BackendStateLikely      = "likely"
	BackendStateMissing     = "missing"
	BackendStateUnsupported = "unsupported"
	BackendStateUnknown     = "unknown"
)

type BackendReadinessReport struct {
	Backends       []BackendReadinessRecord `json:"backends"`
	DoctorMessages []string                 `json:"doctorMessages,omitempty"`
	Revision       uint64                   `json:"revision"`
}

type BackendReadinessRecord struct {
	Key            string            `json:"key"`
	Runtime        string            `json:"runtime"`
	Backend        string            `json:"backend"`
	State          string            `json:"state"`
	DetectedState  string            `json:"detectedState"`
	DetectedDetail string            `json:"detectedDetail"`
	ProbeState     string            `json:"probeState"`
	ProbeDetail    string            `json:"probeDetail,omitempty"`
	ProbeMetadata  map[string]string `json:"probeMetadata,omitempty"`
	Override       string            `json:"operatorOverride"`
	EffectiveState string            `json:"effectiveState"`
	Devices        []string          `json:"devices"`
	LastEvidenceAt string            `json:"lastEvidenceAt,omitempty"`
	Reason         string            `json:"reason"`
	Sources        []string          `json:"sources"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	DoctorMessages []string          `json:"doctorMessages,omitempty"`
}

// BackendStatus is a server-evidence view over the readiness report that
// answers the override/visibility questions the Setup page renders. It
// replaces the legacy filesystem-config read.
type BackendStatus struct {
	report BackendReadinessReport
}

// NewBackendStatus builds a BackendStatus view from a readiness report.
func NewBackendStatus(report BackendReadinessReport) BackendStatus {
	return BackendStatus{report: report}
}

// Revision returns the readiness report revision.
func (s BackendStatus) Revision() uint64 { return s.report.Revision }

// Override reports the operator override for runtime/backend:
// (enabled, true) when an override is set, (false, false) when clear.
func (s BackendStatus) Override(runtimeName, backend string) (bool, bool) {
	for _, record := range s.report.Backends {
		if record.Runtime == runtimeName && record.Backend == backend {
			switch record.Override {
			case "enabled":
				return true, true
			case "disabled":
				return false, true
			}
			return false, false
		}
	}
	return false, false
}

// Visible reports whether the backend is effectively usable per server
// evidence (effective state available or likely).
func (s BackendStatus) Visible(runtimeName, backend string) bool {
	for _, record := range s.report.Backends {
		if record.Runtime == runtimeName && record.Backend == backend {
			return record.EffectiveState == BackendStateAvailable || record.EffectiveState == BackendStateLikely
		}
	}
	// Unknown backends stay visible; the server owns hard filtering.
	return true
}

// ── backend overrides (PATCH /g0litellama/v1/backend-overrides) ─────────────

const (
	BackendOverrideEnable  = "enable"
	BackendOverrideDisable = "disable"
	BackendOverrideClear   = "clear"
)

// BackendOverrideResult is the backend override response shape.
type BackendOverrideResult struct {
	Override string `json:"override"`
	Revision uint64 `json:"revision"`
}

// ── runtime installs (GET /g0litellama/v1/runtime-installs) ─────────────────

const KindLlamaCPP = "llamacpp"

type RuntimeInstallCandidate struct {
	Key                  string   `json:"key"`
	Kind                 string   `json:"kind"`
	Backend              string   `json:"backend"`
	Platform             string   `json:"platform"`
	Version              string   `json:"version"`
	UpdateState          string   `json:"updateState"`
	Label                string   `json:"label"`
	TargetFolder         string   `json:"targetFolder"`
	SourceURL            string   `json:"sourceUrl,omitempty"`
	SourcePackage        string   `json:"sourcePackage,omitempty"`
	SHA256               string   `json:"sha256,omitempty"`
	Installed            bool     `json:"installed"`
	Selected             bool     `json:"selected"`
	MissingPrerequisites []string `json:"missingPrerequisites,omitempty"`
}

// ── maintenance confirmation strings (API.md destructive routes) ────────────

const (
	MaintenanceResetConfirmation = "RESET APP STATE"
	ModelDeleteConfirmation      = "DELETE MODELS"
	RuntimeDeleteConfirmation    = "DELETE RUNTIME"
)

// ── wizard profiles (settings / launch profile routes) ──────────────────────

// WizardState mirrors the persisted wizard profile JSON shape.
type WizardState struct {
	Runtime         string            `json:"runtime,omitempty"`
	Backend         string            `json:"backend,omitempty"`
	Role            string            `json:"role,omitempty"`
	Device          string            `json:"device,omitempty"`
	Variant         string            `json:"variant,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	OffloadMode     string            `json:"offloadMode,omitempty"`
	OptionOverrides map[string]string `json:"optionOverrides"`
	CustomArgs      []string          `json:"customArgs,omitempty"`
	RemovedDefaults []string          `json:"removedDefaults,omitempty"`
}

// ── benchmarks (POST/GET /g0litellama/v1/benchmarks) ────────────────────────

const (
	BenchmarkDatasetName   = "Synthetic retrieval v1"
	BenchmarkDocumentCount = 24
	BenchmarkQueryCount    = 12
)

type BenchmarkReport struct {
	RunnerID       string                `json:"runnerId"`
	Role           string                `json:"role"`
	DurationMS     float64               `json:"durationMs"`
	Throughput     float64               `json:"throughput"`
	ThroughputUnit string                `json:"throughputUnit"`
	P50MS          float64               `json:"p50Ms"`
	P95MS          float64               `json:"p95Ms"`
	Hit1           float64               `json:"hitAt1"`
	Recall3        float64               `json:"recallAt3"`
	MRR            float64               `json:"mrr"`
	NDCG10         float64               `json:"ndcgAt10"`
	Cases          []BenchmarkCaseResult `json:"cases"`
}

type BenchmarkCaseResult struct {
	Query            string `json:"query"`
	RelevantDocument int    `json:"relevantDocument"`
	Rank             int    `json:"rank"`
}

// ── launch recovery (GET/POST /g0litellama/v1/launch/recovery) ──────────────

// RecoveryCandidate mirrors the restricted-port recovery candidate shape.
type RecoveryCandidate struct {
	ConfirmationID string     `json:"confirmationId,omitempty"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	Port           int        `json:"port"`
	PID            int        `json:"pid,omitempty"`
	Command        string     `json:"command,omitempty"`
	Killable       bool       `json:"killable"`
	Reason         string     `json:"reason,omitempty"`
}

// ── launch (GET /g0litellama/v1/launch/discovery, /plans, /profiles) ────────

// Selection is the launch selection payload.
type Selection struct {
	Runtime         string            `json:"runtime"`
	Backend         string            `json:"backend"`
	Role            string            `json:"role"`
	Variant         string            `json:"variant,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	Device          string            `json:"device,omitempty"`
	OffloadMode     string            `json:"offloadMode"`
	OptionOverrides map[string]string `json:"optionOverrides"`
	CustomArgs      []string          `json:"customArgs,omitempty"`
	RemovedDefaults []string          `json:"removedDefaults,omitempty"`
	PortAuto        bool              `json:"portAuto"`
	Port            int               `json:"port,omitempty"`
}

// Profile is a persisted wizard launch profile.
type Profile struct {
	Runtime         string            `json:"runtime"`
	Backend         string            `json:"backend"`
	Role            string            `json:"role"`
	Device          string            `json:"device,omitempty"`
	Variant         string            `json:"variant,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	OffloadMode     string            `json:"offloadMode"`
	OptionOverrides map[string]string `json:"optionOverrides"`
	CustomArgs      []string          `json:"customArgs,omitempty"`
	RemovedDefaults []string          `json:"removedDefaults,omitempty"`
}

// ProfileKey identifies a launch profile.
type ProfileKey struct {
	Runtime string `json:"runtime"`
	Backend string `json:"backend"`
	Device  string `json:"device,omitempty"`
	Role    string `json:"role"`
}

// Device is a discovered accelerator device.
type Device struct {
	ID          string `json:"id"`
	Target      string `json:"target,omitempty"`
	Description string `json:"description,omitempty"`
	Verified    bool   `json:"verified"`
}

// RuntimeVariant is a discovered runtime build variant.
type RuntimeVariant struct {
	Name        string   `json:"name"`
	Backend     string   `json:"backend"`
	Executable  string   `json:"executable,omitempty"`
	Devices     []Device `json:"devices,omitempty"`
	Ready       bool     `json:"ready"`
	DeviceError string   `json:"error,omitempty"`
}

// LaunchRuntime is a discovered runtime summary in the discovery response.
type LaunchRuntime struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Executable     string   `json:"executable,omitempty"`
	Installed      bool     `json:"installed"`
	Ready          bool     `json:"ready"`
	SupportedRoles []string `json:"supportedRoles"`
	Backends       []string `json:"backends"`
	Error          string   `json:"error,omitempty"`
}

// Option is a launch CLI option description.
type Option struct {
	ID          string   `json:"id"`
	Runtime     string   `json:"runtime"`
	Backends    []string `json:"backends,omitempty"`
	Roles       []string `json:"roles,omitempty"`
	Short       string   `json:"short,omitempty"`
	Long        string   `json:"long,omitempty"`
	Kind        string   `json:"kind"`
	DefaultText string   `json:"defaultText,omitempty"`
	Enums       []string `json:"enums,omitempty"`
	Description string   `json:"description"`
	Fixed       bool     `json:"fixed,omitempty"`
}

// Discovery is the launch discovery response.
type Discovery struct {
	Runtimes         []LaunchRuntime        `json:"runtimes"`
	Variants         []RuntimeVariant       `json:"variants"`
	Models           []CatalogEntry         `json:"models"`
	Options          []Option               `json:"options"`
	Profiles         []Profile              `json:"profiles"`
	DefaultSelection Selection              `json:"defaultSelection"`
	BackendReadiness BackendReadinessReport `json:"backendReadiness"`
	Errors           []string               `json:"errors"`
}

// Plan is a server-built launch plan. Argv and DisplayCommand are
// server-provided and rendered verbatim.
type LaunchLiteRTSettings struct {
	GPUDecodeStepsPerSync int      `json:"gpuDecodeStepsPerSync"`
	UpstreamDefaults      []string `json:"upstreamDefaults"`
}

type Plan struct {
	ID             string                `json:"id"`
	ExpiresAt      time.Time             `json:"expiresAt"`
	Spec           RunnerSpec            `json:"spec"`
	Argv           []string              `json:"argv"`
	DisplayCommand string                `json:"displayCommand"`
	Upstream       string                `json:"upstream"`
	RequestedPort  int                   `json:"requestedPort"`
	BlockedPort    int                   `json:"blockedPort,omitempty"`
	Warnings       []string              `json:"warnings"`
	Blockers       []string              `json:"blockers"`
	Model          CatalogEntry          `json:"model"`
	LiteRT         *LaunchLiteRTSettings `json:"litert,omitempty"`
}
