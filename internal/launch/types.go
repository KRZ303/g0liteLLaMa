// Package launch owns reusable runner discovery and launch planning.
package launch

import (
	"context"
	"time"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

const (
	RuntimeLiteRT   = "litert"
	RuntimeLlamaCPP = "llamacpp"

	RoleMain      = "main"
	RoleEmbedding = "embedding"
	RoleReranking = "reranking"
	RoleDecision  = "decision"

	OffloadFit = "fit-to-memory"
	OffloadAll = "offload-all"
)

type Device struct {
	ID          string `json:"id"`
	Target      string `json:"target,omitempty"`
	Description string `json:"description,omitempty"`
	Verified    bool   `json:"verified"`
}

type RuntimeVariant struct {
	Name        string   `json:"name"`
	Backend     string   `json:"backend"`
	Executable  string   `json:"executable,omitempty"`
	Devices     []Device `json:"devices,omitempty"`
	Ready       bool     `json:"ready"`
	DeviceError string   `json:"error,omitempty"`
}

type Runtime struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Executable     string   `json:"executable,omitempty"`
	Installed      bool     `json:"installed"`
	Ready          bool     `json:"ready"`
	SupportedRoles []string `json:"supportedRoles"`
	Backends       []string `json:"backends"`
	Error          string   `json:"error,omitempty"`
}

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

type ProfileKey struct {
	Runtime string `json:"runtime"`
	Backend string `json:"backend"`
	Device  string `json:"device,omitempty"`
	Role    string `json:"role"`
}

type Discovery struct {
	Runtimes         []Runtime               `json:"runtimes"`
	Variants         []RuntimeVariant        `json:"variants"`
	Models           []catalog.Entry         `json:"models"`
	Options          []Option                `json:"options"`
	Profiles         []Profile               `json:"profiles"`
	DefaultSelection Selection               `json:"defaultSelection"`
	BackendReadiness backendreadiness.Report `json:"backendReadiness"`
	Errors           []string                `json:"errors"`
}

type Plan struct {
	ID             string             `json:"id"`
	ExpiresAt      time.Time          `json:"expiresAt"`
	Spec           control.RunnerSpec `json:"spec"`
	Argv           []string           `json:"argv"`
	DisplayCommand string             `json:"displayCommand"`
	Upstream       string             `json:"upstream"`
	RequestedPort  int                `json:"requestedPort"`
	BlockedPort    int                `json:"blockedPort,omitempty"`
	Warnings       []string           `json:"warnings"`
	Blockers       []string           `json:"blockers"`
	Model          catalog.Entry      `json:"model"`
}

type DiscoveryInput struct {
	RuntimeCandidates []runtimeinstaller.Candidate
	LiteRTExecutable  string
	LlamaRuntimeRoot  string
	Variants          []RuntimeVariant
	BackendStatus     runtimeconfig.Status
	BackendReadiness  backendreadiness.Report
	Models            []catalog.Entry
	Profiles          []Profile
	DefaultProfile    Profile
}

type PlanInput struct {
	Selection         Selection
	Models            []catalog.Entry
	Variants          []RuntimeVariant
	BackendStatus     runtimeconfig.Status
	BackendReadiness  backendreadiness.Report
	RuntimeCandidates []runtimeinstaller.Candidate
	LiteRTExecutable  string
	ExistingRunners   []control.RunnerSnapshot
	BusyPorts         map[int]bool
	PortBusy          func(string, int) bool
	RunnerRuntimeDir  string
}

type Config struct {
	Models            func() []catalog.Entry
	RuntimeCandidates func(context.Context) ([]runtimeinstaller.Candidate, error)
	Runners           func() control.RunnerSnapshotResponse
	Profiles          func() []Profile
	DefaultProfile    func() Profile
	SaveProfile       func(Profile) error
	ResetProfile      func(ProfileKey) error
	LiteRTExecutable  func() string
	HardwareInventory func(context.Context) (hardware.Inventory, error)
	LlamaRuntimeRoot  string
	LlamaCacheDir     string
	BackendConfigPath string
	PortBusy          func(string, int) bool
	Now               func() time.Time
	PlanTTL           time.Duration
	RunnerRuntimeDir  string
}
