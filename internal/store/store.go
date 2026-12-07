// Package store provides shared Redux-style state management for g0liteLLaMa
// API. Actions dispatch through a CommandBus, and reducers produce
// new AppState revisions deterministically.
package store

import (
	"encoding/json"
	"slices"
	"time"

	"g0litellama/internal/catalog"
)

// StateRevision is a monotonically increasing revision counter incremented on
// every accepted action.
type StateRevision uint64

// ActionID uniquely identifies a single action.
type ActionID string

// ActionType categorises an action for routing to the correct reducer.
type ActionType string

// ActionTypeNewChatSession creates a chat session and marks it active.
const ActionTypeNewChatSession ActionType = "chat:new-session"

const (
	ActionTypeSelectChatSession ActionType = "chat:select-session"
	ActionTypeRenameChatSession ActionType = "chat:rename-session"
	ActionTypeCloseChatSession  ActionType = "chat:close-session"
	ActionTypeUpdateChatSession ActionType = "chat:update-session"
	// ActionTypeRunnerRegistrySet replaces durable runner intent. Live runner
	// projections remain ActionTypeProjectionRefresh data.
	ActionTypeRunnerRegistrySet ActionType = "runners:registry-set"
)

// ActionTypeProjectionRefresh commits server-observed read-model projections.
const ActionTypeProjectionRefresh ActionType = "projection:refresh"

const ActionTypeModelSuggestionDismiss ActionType = "models:dismiss-suggestion"

type ModelSuggestionDismissPayload struct {
	ID string `json:"id"`
}

// ActionTypeBackendOverride observes one committed backend-config override.
// The payload contains no raw file data or executable input.
const ActionTypeBackendOverride ActionType = "backend:override"

type BackendOverridePayload struct {
	Runtime        string `json:"runtime"`
	Backend        string `json:"backend"`
	Override       string `json:"override"`
	ConfigRevision uint64 `json:"configRevision"`
}

// NewChatSessionPayload creates a new chat session.
type NewChatSessionPayload struct {
	// Label is an optional human-readable session label.
	Label    string `json:"label,omitempty"`
	Thinking bool   `json:"thinking,omitempty"`
}

type SelectChatSessionPayload struct {
	ID string `json:"id"`
}

type RenameChatSessionPayload struct {
	ID               string  `json:"id"`
	Label            string  `json:"label"`
	ExpectedRevision *uint64 `json:"expectedRevision,omitempty"`
}

type CloseChatSessionPayload struct {
	ID               string  `json:"id"`
	ExpectedRevision *uint64 `json:"expectedRevision,omitempty"`
}

type UpdateChatSessionPayload struct {
	ID               string        `json:"id"`
	ExpectedRevision *uint64       `json:"expectedRevision,omitempty"`
	Label            string        `json:"label"`
	RunnerID         string        `json:"runnerId"`
	Messages         []ChatMessage `json:"messages"`
	Draft            string        `json:"draft"`
	SystemPrompt     string        `json:"systemPrompt"`
	TargetRole       string        `json:"targetRole"`
	Temperature      *float64      `json:"temperature"`
	TopP             *float64      `json:"topP"`
	TopK             *int          `json:"topK"`
	Seed             *int          `json:"seed"`
	MaxTokens        *int          `json:"maxTokens"`
	Stream           bool          `json:"stream"`
	Thinking         bool          `json:"thinking"`
	ReasoningEffort  string        `json:"reasoningEffort"`
	ThinkingText     string        `json:"thinkingText"`
	ShowThinking     bool          `json:"showThinking"`
	ScrollOffset     int           `json:"scrollOffset"`
	ScrollPinned     bool          `json:"scrollPinned"`
	Busy             bool          `json:"busy"`
	Status           string        `json:"status"`
	AssistantIndex   int           `json:"assistantIndex"`
}

// ActionSource identifies where the action originated.
type ActionSource string

const (
	SourceTUI    ActionSource = "tui" // Retained for persisted actions and API compatibility.
	SourceAPI    ActionSource = "api"
	SourceTask   ActionSource = "task"
	SourceOpenAI ActionSource = "openai-proxy"
	SourceSystem ActionSource = "system"
)

// Proxy observation action types. Dispatched by the proxy round tripper when
// observing OpenAI-compatible /v1/* traffic through the store.
const (
	ActionTypeProxyRequestStart ActionType = "proxy:request-start"
	// Deprecated: kept for replay compatibility of pre-aggregate proxy logs.
	ActionTypeProxyResponseChunk ActionType = "proxy:response-chunk"
	ActionTypeProxyResponseEnd   ActionType = "proxy:response-end"
	ActionTypeProxyResponseError ActionType = "proxy:response-error"
)

// ProxyRequestStartPayload is the payload for proxy:request-start actions.
type ProxyRequestStartPayload struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Role     string `json:"role"`
	Targeted bool   `json:"targeted,omitempty"`
}

// ProxyResponseChunkPayload is the payload for proxy:response-chunk actions.
type ProxyResponseChunkPayload struct {
	CorrelationID string `json:"correlationId"`
	Data          []byte `json:"data,omitempty"`
	DataBytes     int    `json:"dataBytes"`
	Index         int    `json:"index"`
	// Deprecated: kept for replay compatibility of pre-aggregate proxy logs.
	Truncated bool `json:"truncated,omitempty"`
}

// ProxyResponseEndPayload is the payload for proxy:response-end actions.
type ProxyResponseEndPayload struct {
	CorrelationID string `json:"correlationId"`
	StatusCode    int    `json:"statusCode"`
	ContentType   string `json:"contentType,omitempty"`
	TotalBytes    int    `json:"totalBytes"`
	ChunkCount    int    `json:"chunkCount"`
}

// ProxyResponseErrorPayload is the payload for proxy:response-error actions.
type ProxyResponseErrorPayload struct {
	CorrelationID string `json:"correlationId"`
	Error         string `json:"error"`
}

// ActionEnvelope wraps every action with routing, tracing, and timing metadata.
type ActionEnvelope struct {
	ID            ActionID        `json:"id"`
	Type          ActionType      `json:"type"`
	Source        ActionSource    `json:"source"`
	CorrelationID ActionID        `json:"correlationId,omitempty"`
	ParentID      ActionID        `json:"parentId,omitempty"`
	Time          time.Time       `json:"time"`
	Payload       json.RawMessage `json:"payload"`
}

// ViewportState holds the terminal dimensions.
type ViewportState struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// RunnerSnapshot mirrors the native runner API snapshot inside AppState.
type RunnerSnapshot struct {
	ID              string            `json:"id"`
	SourcePath      string            `json:"sourcePath,omitempty"`
	Autostart       bool              `json:"autostart,omitempty"`
	Projector       string            `json:"projector,omitempty"`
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
	Implicit        bool              `json:"implicit,omitempty"`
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
	LastHealthCheck time.Time         `json:"lastHealthCheck,omitempty"`
	FirstHealthyAt  time.Time         `json:"firstHealthyAt,omitzero"`
	HealthFailures  int               `json:"healthFailures,omitempty"`
	RestartPolicy   string            `json:"restartPolicy"`
	RestartAttempts int               `json:"restartAttempts,omitempty"`
	LiteRT          *LiteRTSettings   `json:"litert,omitempty"`
}

// RunnersState holds runner snapshots, serving routes, and explicit selections.
type RunnersState struct {
	ServiceMode    bool              `json:"serviceMode,omitempty"`
	Runners        []RunnerSnapshot  `json:"runners,omitempty"`
	Routes         map[string]string `json:"routes,omitempty"`
	SelectedRoutes map[string]string `json:"selectedRoutes,omitempty"`
}

// ModelsState holds model catalog entries current state.
type ModelsState struct {
	Models []catalog.Entry `json:"models,omitempty"`
}

// RuntimeState mirrors the native runtime status inside AppState.
type RuntimeState struct {
	State       string `json:"state,omitempty"`
	Executable  string `json:"executable,omitempty"`
	Version     string `json:"version,omitempty"`
	ModelID     string `json:"modelId,omitempty"`
	ModelFile   string `json:"modelFile,omitempty"`
	Upstream    string `json:"upstream,omitempty"`
	Mode        string `json:"mode,omitempty"`
	LogSequence uint64 `json:"logSequence,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// ProjectionRefreshPayload replaces available server-observed projections.
type ProjectionRefreshPayload struct {
	Runners *RunnersState `json:"runners,omitempty"`
	Models  *ModelsState  `json:"models,omitempty"`
	Runtime *RuntimeState `json:"runtime,omitempty"`
}

const ChatStateVersion = 1

// ChatSession is the canonical chat projection. Source records migration provenance.
type ChatSession struct {
	ID              string        `json:"id"`
	Revision        uint64        `json:"revision"`
	Label           string        `json:"label,omitempty"`
	Source          ActionSource  `json:"source"`
	RunnerID        string        `json:"runnerId,omitempty"`
	Messages        []ChatMessage `json:"messages,omitempty"`
	Draft           string        `json:"draft,omitempty"`
	SystemPrompt    string        `json:"systemPrompt,omitempty"`
	TargetRole      string        `json:"targetRole"`
	Temperature     *float64      `json:"temperature,omitempty"`
	TopP            *float64      `json:"topP,omitempty"`
	TopK            *int          `json:"topK,omitempty"`
	Seed            *int          `json:"seed,omitempty"`
	MaxTokens       *int          `json:"maxTokens,omitempty"`
	Stream          bool          `json:"stream"`
	Thinking        bool          `json:"thinking,omitempty"`
	ReasoningEffort string        `json:"reasoningEffort,omitempty"`
	ThinkingText    string        `json:"thinkingText,omitempty"`
	ShowThinking    bool          `json:"showThinking,omitempty"`
	ScrollOffset    int           `json:"scrollOffset,omitempty"`
	ScrollPinned    bool          `json:"scrollPinned,omitempty"`
	Busy            bool          `json:"busy,omitempty"`
	Status          string        `json:"status,omitempty"`
	AssistantIndex  int           `json:"assistantIndex,omitempty"`
	CreatedAt       time.Time     `json:"createdAt"`
	UpdatedAt       time.Time     `json:"updatedAt"`
}

// ChatMessage is a single message within a chat session.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Status  string `json:"status,omitempty"`
}

// ChatState holds chat sessions.
type ChatState struct {
	Version         int                    `json:"version"`
	Sessions        map[string]ChatSession `json:"sessions,omitempty"`
	ActiveSessionID string                 `json:"activeSessionId,omitempty"`
}

// WizardState holds launch wizard selections that should survive process restart.
type WizardState struct {
	Runtime         string            `json:"runtime,omitempty"`
	Backend         string            `json:"backend,omitempty"`
	Role            string            `json:"role,omitempty"`
	Device          string            `json:"device,omitempty"`
	Variant         string            `json:"variant,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	OffloadMode     string            `json:"offloadMode,omitempty"`
	OptionOverrides map[string]string `json:"optionOverrides"`
	CustomArgs      []string          `json:"customArgs,omitzero"`
	RemovedDefaults []string          `json:"removedDefaults,omitzero"`
}

const SettingsVersion = 2

// SettingsState is the versioned persisted app settings schema.
type SettingsState struct {
	Version        int               `json:"version"`
	ChatDefaults   ChatSettingsState `json:"chatDefaults"`
	WizardDefaults WizardState       `json:"wizardDefaults"`
	WizardProfiles []WizardState     `json:"wizardProfiles"`
	UI             UISettingsState   `json:"ui"`
}

type ChatSettingsState struct {
	TargetRole string `json:"targetRole"`
	Stream     bool   `json:"stream"`
	Thinking   bool   `json:"thinking"`
}

type UISettingsState struct {
	ActiveTab string `json:"activeTab,omitempty"`
}

// TaskState holds active task tracking.
type TaskState struct {
	Items map[string]Task `json:"items,omitempty"`
}

// UIState holds user-interface-local state.
type UIState struct {
	ActiveTab string `json:"activeTab"`
}

// AppState is the root application state. All substates are defined upfront so
// the state shape is stable across implementation slices.
type AppState struct {
	Revision       StateRevision  `json:"revision"`
	Viewport       ViewportState  `json:"viewport,omitempty"`
	Runners        RunnersState   `json:"runners,omitempty"`
	RunnerRegistry RunnerRegistry `json:"runnerRegistry,omitempty"`
	Models         ModelsState    `json:"models,omitempty"`
	Runtime        RuntimeState   `json:"runtime,omitempty"`
	Chat           ChatState      `json:"chat,omitempty"`
	Wizard         WizardState    `json:"wizard,omitempty"`
	Settings       SettingsState  `json:"settings,omitempty"`
	Tasks          TaskState      `json:"tasks,omitempty"`
	UI             UIState        `json:"ui,omitempty"`

	DismissedModelSuggestions []string `json:"dismissedModelSuggestions,omitempty"`
}

// CloneAppState returns a deep copy that shares no mutable state with the
// input. Persistence boundaries use it so a caller cannot mutate a buffered
// snapshot after handing it over.
func CloneAppState(state AppState) AppState {
	return cloneAppState(state)
}

func cloneAppState(state AppState) AppState {
	state.Runners.Runners = append([]RunnerSnapshot(nil), state.Runners.Runners...)
	for i := range state.Runners.Runners {
		state.Runners.Runners[i].Command = append([]string(nil), state.Runners.Runners[i].Command...)
		state.Runners.Runners[i].Capabilities = cloneStringMap(state.Runners.Runners[i].Capabilities)
		state.Runners.Runners[i].LiteRT = cloneLiteRTSettings(state.Runners.Runners[i].LiteRT)
	}
	state.Runners.Routes = cloneStringMap(state.Runners.Routes)
	state.Runners.SelectedRoutes = cloneStringMap(state.Runners.SelectedRoutes)
	state.RunnerRegistry = cloneRunnerRegistry(state.RunnerRegistry)
	state.DismissedModelSuggestions = slices.Clone(state.DismissedModelSuggestions)
	state.Models.Models = append([]catalog.Entry(nil), state.Models.Models...)
	for i := range state.Models.Models {
		state.Models.Models[i].InputModalities = append([]string(nil), state.Models.Models[i].InputModalities...)
		state.Models.Models[i].Companions = append([]catalog.Companion(nil), state.Models.Models[i].Companions...)
	}

	if state.Chat.Sessions != nil {
		sessions := make(map[string]ChatSession, len(state.Chat.Sessions))
		for id, session := range state.Chat.Sessions {
			session.Messages = append([]ChatMessage(nil), session.Messages...)
			session.Temperature = cloneFloat64Pointer(session.Temperature)
			session.TopP = cloneFloat64Pointer(session.TopP)
			session.TopK = cloneIntPointer(session.TopK)
			session.Seed = cloneIntPointer(session.Seed)
			session.MaxTokens = cloneIntPointer(session.MaxTokens)
			sessions[id] = session
		}
		state.Chat.Sessions = sessions
	}

	state.Wizard.OptionOverrides = cloneStringMap(state.Wizard.OptionOverrides)
	state.Wizard.CustomArgs = slices.Clone(state.Wizard.CustomArgs)
	state.Wizard.RemovedDefaults = slices.Clone(state.Wizard.RemovedDefaults)
	state.Settings.WizardDefaults.OptionOverrides = cloneStringMap(state.Settings.WizardDefaults.OptionOverrides)
	state.Settings.WizardDefaults.CustomArgs = slices.Clone(state.Settings.WizardDefaults.CustomArgs)
	state.Settings.WizardDefaults.RemovedDefaults = slices.Clone(state.Settings.WizardDefaults.RemovedDefaults)
	if state.Settings.WizardProfiles != nil {
		state.Settings.WizardProfiles = cloneWizardProfiles(state.Settings.WizardProfiles)
	}

	if state.Tasks.Items != nil {
		items := make(map[string]Task, len(state.Tasks.Items))
		for id, task := range state.Tasks.Items {
			task.Events = append([]TaskEvent(nil), task.Events...)
			items[id] = task
		}
		state.Tasks.Items = items
	}

	return state
}

func cloneFloat64Pointer(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
