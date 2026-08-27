// Package clientstate provides a TUI-side state mirror fed exclusively through
// pkg/apiclient transports (HTTP snapshot fetch, SSE committed events, WS
// status). It never imports internal/store, keeping the TUI render path free of
// shared-memory reads from the in-process command bus.
package clientstate

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"g0litellama/pkg/apiclient"
)

// StateFamily names a category of mirrored projection.
type StateFamily string

const (
	FamilyRunners     StateFamily = "runners"
	FamilyTasks       StateFamily = "tasks"
	FamilyModels      StateFamily = "models"
	FamilyRuntime     StateFamily = "runtime"
	FamilySettings    StateFamily = "settings"
	FamilyChatSession StateFamily = "chatSessions"
	FamilyLogs        StateFamily = "logs"
)

// MirrorUpdate is a Bubble Tea message emitted every time the mirror's
// materialized state changes. The Changed field tells consumers which families
// were updated so renderers can be selective.
type MirrorUpdate struct {
	Changed []StateFamily
}

// RunnerSnapshot mirrors a server-reported runner.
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
	LastHealthCheck string            `json:"lastHealthCheck,omitempty"`
	HealthFailures  int               `json:"healthFailures,omitempty"`
	RestartPolicy   string            `json:"restartPolicy"`
	RestartAttempts int               `json:"restartAttempts,omitempty"`
}

// Route maps a role to a runner ID.
type Route struct {
	Role     string `json:"role"`
	RunnerID string `json:"runnerId"`
}

// TaskStatus is a task lifecycle status.
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskRunning   TaskStatus = "running"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
	TaskCancelled TaskStatus = "cancelled"
)

// TaskProgress holds completion metrics.
type TaskProgress struct {
	Percent   float64 `json:"percent"`
	Completed int     `json:"completed,omitempty"`
	Total     int     `json:"total,omitempty"`
	Message   string  `json:"message,omitempty"`
}

// Task mirrors a server task.
type Task struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"`
	Status    TaskStatus   `json:"status"`
	StatePath string       `json:"statePath"`
	Progress  TaskProgress `json:"progress"`
	Summary   string       `json:"summary,omitempty"`
	Error     string       `json:"error,omitempty"`
	CreatedAt string       `json:"createdAt,omitempty"`
	UpdatedAt string       `json:"updatedAt,omitempty"`
}

// ModelEntry mirrors a catalog entry.
type ModelEntry struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Status      string `json:"status"`
}

// RuntimeStatus mirrors server runtime status.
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

// Settings mirror server settings.
type Settings struct {
	Version        int            `json:"version"`
	ActiveTab      string         `json:"activeTab,omitempty"`
	ChatDefaults   map[string]any `json:"chatDefaults,omitempty"`
	WizardDefaults map[string]any `json:"wizardDefaults,omitempty"`
	WizardProfiles []any          `json:"wizardProfiles,omitempty"`
}

// ChatSession mirrors a server chat session.
type ChatSession struct {
	ID              string        `json:"id"`
	Revision        uint64        `json:"revision"`
	Label           string        `json:"label,omitempty"`
	Source          string        `json:"source"`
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
	CreatedAt       string        `json:"createdAt"`
	UpdatedAt       string        `json:"updatedAt"`
}

// ChatMessage is a single message within a chat session.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Status  string `json:"status,omitempty"`
}

// StateSnapshot is the full materialized state available to TUI renderers.
type StateSnapshot struct {
	Runners      []RunnerSnapshot       `json:"runners"`
	Routes       []Route                `json:"routes"`
	Tasks        []Task                 `json:"tasks"`
	Models       []ModelEntry           `json:"models"`
	Runtime      RuntimeStatus          `json:"runtime"`
	Settings     Settings               `json:"settings"`
	ChatSessions map[string]ChatSession `json:"chatSessions"`
	ChatActiveID string                 `json:"chatActiveId,omitempty"`
	Revision     int64                  `json:"revision"`
	// LogEntries are the most recent log entries received via WebSocket.
	// They are capped at maxMirrorLogEntries.
	LogEntries []LogEntry `json:"logEntries,omitempty"`
}

// LogEntry is a log line received over the WebSocket subscription.
type LogEntry struct {
	Seq    int64  `json:"seq"`
	Source string `json:"source"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

const maxMirrorLogEntries = 512

// MirrorListener receives state-change notifications.
type MirrorListener func(update MirrorUpdate)

// ConnectionState is the mirror's view of the live event-stream connection.
type ConnectionState string

const (
	ConnectionConnecting   ConnectionState = "connecting"
	ConnectionConnected    ConnectionState = "connected"
	ConnectionReconnecting ConnectionState = "reconnecting"
	ConnectionLost         ConnectionState = "lost"
)

// connectionLostAttempts is the number of consecutive reconnect attempts after
// which the connection is reported as lost rather than reconnecting.
const connectionLostAttempts = 3

// ConnectionListener receives event-stream connection lifecycle transitions.
type ConnectionListener func(state ConnectionState)

// MirrorOptions configures the client-side state mirror.
type MirrorOptions struct {
	// BaseOrigin is the HTTP API origin, e.g. "http://127.0.0.1:9379".
	BaseOrigin string
	// Listener is called on the mirror's goroutine when state families change.
	// It should send a tea.Msg into the Bubble Tea event loop.
	Listener MirrorListener
	// ConnectionListener is called on the subscription's goroutine when the
	// live event stream changes connection state. It should send a tea.Msg
	// into the Bubble Tea event loop.
	ConnectionListener ConnectionListener
}

// Mirror is a client-side projection state mirror. It fetches the initial
// state snapshot over HTTP and applies committed SSE events to stay current.
// It is safe for concurrent use.
type Mirror struct {
	opts MirrorOptions

	mu    sync.RWMutex
	state StateSnapshot

	// lastConfirmedRevision tracks the highest revision applied from the event stream.
	lastConfirmedRevision int64

	// reconnectAttempts counts consecutive event-stream reconnect attempts
	// since the last established connection.
	reconnectAttempts int

	client *apiclient.Client
}

// NewMirror creates a new Mirror and starts fetching the initial snapshot.
// It returns the immature mirror (caller must call Start to begin the SSE
// subscription). The initial HTTP snapshot is fetched synchronously; errors
// are returned.
func NewMirror(ctx context.Context, opts MirrorOptions) (*Mirror, error) {
	client, err := apiclient.NewClient(apiclient.ClientOptions{
		BaseOrigin: opts.BaseOrigin,
	})
	if err != nil {
		return nil, fmt.Errorf("clientstate: create apiclient: %w", err)
	}

	m := &Mirror{
		opts:   opts,
		client: client,
	}

	if err := m.fetchSnapshot(ctx); err != nil {
		return nil, fmt.Errorf("clientstate: initial snapshot: %w", err)
	}

	return m, nil
}

// Start begins the live subscriptions that keep the mirror current between
// snapshot ticks: the SSE committed-event stream (feeding OnCommittedEvent /
// OnGap) and the WebSocket logs/status stream (feeding PushLog). Both run in
// background goroutines owned by apiclient and stop when ctx is cancelled.
//
// The returned stop function cancels both subscriptions; the caller may also
// simply cancel ctx. Errors starting either subscription are returned and no
// subscription is left running.
func (m *Mirror) Start(ctx context.Context) (func(), error) {
	events, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin: m.opts.BaseOrigin,
		After:      m.Revision(),
		OnEvent:    m.OnCommittedEvent,
		OnGap:      m.OnGap,
		OnState:    m.onEventState,
	})
	if err != nil {
		return nil, fmt.Errorf("clientstate: subscribe events: %w", err)
	}

	logs, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin: m.opts.BaseOrigin,
		OnLog:      m.PushLog,
	})
	if err != nil {
		events.Stop()
		return nil, fmt.Errorf("clientstate: subscribe logs: %w", err)
	}

	go func() {
		<-ctx.Done()
		events.Stop()
		logs.Stop()
	}()

	return func() {
		events.Stop()
		logs.Stop()
	}, nil
}

// onEventState maps apiclient event-stream lifecycle transitions onto the four
// connection states the TUI banner renders. A stream that keeps failing to
// reconnect escalates from reconnecting to lost; it never terminates the TUI,
// because a --connect target may come back.
func (m *Mirror) onEventState(state apiclient.EventConnectionState) {
	listener := m.opts.ConnectionListener
	if listener == nil {
		return
	}

	m.mu.Lock()
	switch state {
	case apiclient.EventConnected:
		m.reconnectAttempts = 0
	case apiclient.EventReconnecting:
		m.reconnectAttempts++
	}
	attempts := m.reconnectAttempts
	m.mu.Unlock()

	switch state {
	case apiclient.EventConnecting:
		listener(ConnectionConnecting)
	case apiclient.EventConnected:
		listener(ConnectionConnected)
	case apiclient.EventReconnecting:
		if attempts >= connectionLostAttempts {
			listener(ConnectionLost)
			return
		}
		listener(ConnectionReconnecting)
	case apiclient.EventStopped:
		listener(ConnectionLost)
	}
}

// Refresh re-fetches the state snapshot over HTTP. The TUI calls this on its
// tick so the mirror tracks server state even between SSE deliveries.
func (m *Mirror) Refresh(ctx context.Context) error {
	return m.fetchSnapshot(ctx)
}

// State returns a copy of the current materialized state.
func (m *Mirror) State() StateSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cloneStateLocked()
}

// Revision returns the highest confirmed revision.
func (m *Mirror) Revision() int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastConfirmedRevision
}

// fetchSnapshot fetches the initial state from GET /g0litellama/v1/state and
// populates the mirror. It returns immediately on first success.
func (m *Mirror) fetchSnapshot(ctx context.Context) error {
	var raw map[string]any
	_, err := m.client.RequestJSON(ctx, "GET", "/g0litellama/v1/state", nil, &raw)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.applyRawStateLocked(raw)
	return nil
}

// applyRawStateLocked decodes a raw state map into the mirror's typed snapshot.
// Caller must hold m.mu.
func (m *Mirror) applyRawStateLocked(raw map[string]any) {
	// Revision
	if rev, ok := raw["revision"].(float64); ok {
		m.lastConfirmedRevision = int64(rev)
		m.state.Revision = int64(rev)
	}

	// Runners
	if runners, ok := raw["runners"].(map[string]any); ok {
		if rawRunners, ok := runners["runners"]; ok {
			m.state.Runners = decodeRunnerSnapshots(rawRunners)
		}
		if rawRoutes, ok := runners["routes"]; ok {
			m.state.Routes = decodeRoutes(rawRoutes)
		}
	}

	// Tasks
	if tasks, ok := raw["tasks"].(map[string]any); ok {
		if items, ok := tasks["items"]; ok {
			m.state.Tasks = decodeTasks(items)
		}
	}

	// Models
	if models, ok := raw["models"].(map[string]any); ok {
		if modelList, ok := models["models"]; ok {
			m.state.Models = decodeModelEntries(modelList)
		}
	}

	// Runtime
	if runtime, ok := raw["runtime"].(map[string]any); ok {
		m.state.Runtime = decodeRuntimeStatus(runtime)
	}

	// Settings
	if settings, ok := raw["settings"].(map[string]any); ok {
		m.state.Settings = decodeSettings(settings)
	}

	// Chat sessions
	if chat, ok := raw["chat"].(map[string]any); ok {
		if sessions, ok := chat["sessions"].(map[string]any); ok {
			m.state.ChatSessions = decodeChatSessions(sessions)
		}
		if active, ok := chat["activeSessionId"].(string); ok {
			m.state.ChatActiveID = active
		}
	}
}

// applyCommittedEvent applies one committed event from the SSE stream.
// If the event carries a projection refresh payload it updates the relevant
// families. Returns the list of changed families.
func (m *Mirror) applyCommittedEvent(event apiclient.CommittedEvent) []StateFamily {
	m.mu.Lock()
	defer m.mu.Unlock()

	changed := m.applyEventLocked(event)
	if len(changed) > 0 {
		m.lastConfirmedRevision = event.Revision
		m.state.Revision = event.Revision
	}
	return changed
}

func (m *Mirror) applyEventLocked(event apiclient.CommittedEvent) []StateFamily {
	payload, ok := event.Action.Payload.(map[string]any)
	if !ok {
		return nil
	}

	var changed []StateFamily

	switch event.Action.Type {
	case "projection:refresh":
		if runners, ok := payload["runners"].(map[string]any); ok {
			if rawRunners, ok := runners["runners"]; ok {
				m.state.Runners = decodeRunnerSnapshots(rawRunners)
			}
			if rawRoutes, ok := runners["routes"]; ok {
				m.state.Routes = decodeRoutes(rawRoutes)
			}
			changed = append(changed, FamilyRunners)
		}
		if models, ok := payload["models"].(map[string]any); ok {
			if modelList, ok := models["models"]; ok {
				m.state.Models = decodeModelEntries(modelList)
			}
			changed = append(changed, FamilyModels)
		}
		if runtime, ok := payload["runtime"].(map[string]any); ok {
			m.state.Runtime = decodeRuntimeStatus(runtime)
			changed = append(changed, FamilyRuntime)
		}

	// Task lifecycle events
	case "task:create", "task:progress", "task:complete", "task:fail", "task:cancel":
		m.refreshTasksFromPayloadLocked(payload, event.Action.Type)
		changed = append(changed, FamilyTasks)

	// Chat session events
	case "chat:new-session":
		m.applyChatNewSessionLocked(payload)
		changed = append(changed, FamilyChatSession)
	case "chat:select-session":
		if sid, ok := payload["id"].(string); ok && sid != "" {
			m.state.ChatActiveID = sid
		}
		changed = append(changed, FamilyChatSession)
	case "chat:rename-session":
		if sid, ok := payload["id"].(string); ok {
			if cs, ok := m.state.ChatSessions[sid]; ok {
				if label, ok := payload["label"].(string); ok {
					cs.Label = label
					m.state.ChatSessions[sid] = cs
				}
			}
		}
		changed = append(changed, FamilyChatSession)
	case "chat:close-session":
		if sid, ok := payload["id"].(string); ok {
			delete(m.state.ChatSessions, sid)
			if m.state.ChatActiveID == sid {
				m.state.ChatActiveID = ""
			}
		}
		changed = append(changed, FamilyChatSession)
	case "chat:update-session":
		if sid, ok := payload["id"].(string); ok {
			if cs, ok := m.state.ChatSessions[sid]; ok {
				m.applyChatSessionPatchLocked(&cs, payload)
				m.state.ChatSessions[sid] = cs
			}
		}
		changed = append(changed, FamilyChatSession)

	// Settings / tab selection
	case "viewport.selectTab":
		if tab, ok := payload["tabId"].(string); ok {
			m.state.Settings.ActiveTab = tab
			changed = append(changed, FamilySettings)
		}

	// Runner lifecycle
	case "runner:start", "runners:registry-set":
		changed = append(changed, FamilyRunners)

	// Backend overrides
	case "backend:override":
		changed = append(changed, FamilySettings)
	}

	return deduplicateFamilies(changed)
}

func (m *Mirror) refreshTasksFromPayloadLocked(payload map[string]any, actionType string) {
	// For task events the mirror applies a simple merge: if the payload has
	// task-level fields, update the matching entry or append a new one.
	taskID, _ := payload["taskId"].(string)
	if taskID == "" {
		return
	}

	// Derive status from event type when not in payload.
	status, _ := payload["status"].(string)
	if status == "" {
		switch actionType {
		case "task:create":
			status = "running"
		case "task:progress":
			status = "running"
		case "task:complete":
			status = "completed"
		case "task:fail":
			status = "failed"
		case "task:cancel":
			status = "cancelled"
		}
	}
	summary, _ := payload["summary"].(string)
	errStr, _ := payload["error"].(string)
	kind, _ := payload["kind"].(string)
	statePath, _ := payload["statePath"].(string)

	updated := Task{
		ID:        taskID,
		Kind:      kind,
		Status:    TaskStatus(status),
		StatePath: statePath,
		Summary:   summary,
		Error:     errStr,
	}

	if progress, ok := payload["progress"].(map[string]any); ok {
		if pct, ok := progress["percent"].(float64); ok {
			updated.Progress.Percent = pct
		}
		if msg, ok := progress["message"].(string); ok {
			updated.Progress.Message = msg
		}
		if completed, ok := progress["completed"].(float64); ok {
			updated.Progress.Completed = int(completed)
		}
		if total, ok := progress["total"].(float64); ok {
			updated.Progress.Total = int(total)
		}
	}

	// Merge: find and replace, or append
	found := false
	for i, t := range m.state.Tasks {
		if t.ID == taskID {
			// Preserve fields not in this event
			if updated.CreatedAt == "" {
				updated.CreatedAt = t.CreatedAt
			}
			if updated.UpdatedAt == "" {
				updated.UpdatedAt = t.UpdatedAt
			}
			if updated.Kind == "" {
				updated.Kind = t.Kind
			}
			if updated.StatePath == "" {
				updated.StatePath = t.StatePath
			}
			m.state.Tasks[i] = updated
			found = true
			break
		}
	}
	if !found {
		m.state.Tasks = append(m.state.Tasks, updated)
	}
}

// OnCommittedEvent is the SSE event handler. It applies the event and, if
// any families changed, invokes the configured listener on its own goroutine.
func (m *Mirror) OnCommittedEvent(event apiclient.CommittedEvent) error {
	changed := m.applyCommittedEvent(event)
	if len(changed) > 0 && m.opts.Listener != nil {
		m.opts.Listener(MirrorUpdate{Changed: changed})
	}
	return nil
}

// OnGap handles an SSE gap. It refetches the full snapshot.
func (m *Mirror) OnGap(gap apiclient.EventGap) error {
	m.mu.Lock()
	// Accept the gap revision as our new anchor; any missed events
	// are covered by the snapshot refetch below.
	if gap.Revision > m.lastConfirmedRevision {
		m.lastConfirmedRevision = gap.Revision
	}
	m.mu.Unlock()

	// Refetch snapshot synchronously. The caller (SSE loop) owns the
	// goroutine context.
	if err := m.fetchSnapshot(context.Background()); err != nil {
		return fmt.Errorf("clientstate: gap refetch: %w", err)
	}

	if m.opts.Listener != nil {
		m.opts.Listener(MirrorUpdate{
			Changed: []StateFamily{
				FamilyRunners, FamilyTasks, FamilyModels,
				FamilyRuntime, FamilySettings, FamilyChatSession,
			},
		})
	}
	return nil
}

// PushLog appends a log entry received over the WebSocket subscription.
// Entries are capped at maxMirrorLogEntries. The listener is notified with
// FamilyLogs when the entry is added.
func (m *Mirror) PushLog(entry apiclient.LogEntry) {
	m.mu.Lock()
	le := LogEntry{
		Seq:    entry.Seq,
		Source: entry.Source,
		Stream: entry.Stream,
		Line:   entry.Line,
	}
	m.state.LogEntries = append(m.state.LogEntries, le)
	if len(m.state.LogEntries) > maxMirrorLogEntries {
		// Drop oldest entries, keep the cap.
		drop := len(m.state.LogEntries) - maxMirrorLogEntries
		m.state.LogEntries = m.state.LogEntries[drop:]
	}
	m.mu.Unlock()

	if m.opts.Listener != nil {
		m.opts.Listener(MirrorUpdate{Changed: []StateFamily{FamilyLogs}})
	}
}

// cloneStateLocked returns a deep copy of the state snapshot. Caller must hold m.mu.
func (m *Mirror) cloneStateLocked() StateSnapshot {
	s := StateSnapshot{
		Revision: m.state.Revision,
	}
	s.Runners = append([]RunnerSnapshot(nil), m.state.Runners...)
	for i := range s.Runners {
		if s.Runners[i].Capabilities != nil {
			cp := make(map[string]string, len(m.state.Runners[i].Capabilities))
			for k, v := range m.state.Runners[i].Capabilities {
				cp[k] = v
			}
			s.Runners[i].Capabilities = cp
		}
		s.Runners[i].Command = append([]string(nil), m.state.Runners[i].Command...)
	}
	s.Routes = append([]Route(nil), m.state.Routes...)
	s.Tasks = append([]Task(nil), m.state.Tasks...)
	s.Models = append([]ModelEntry(nil), m.state.Models...)
	s.LogEntries = append([]LogEntry(nil), m.state.LogEntries...)
	s.Runtime = m.state.Runtime
	s.Settings = m.state.Settings
	s.ChatActiveID = m.state.ChatActiveID
	if m.state.ChatSessions != nil {
		s.ChatSessions = make(map[string]ChatSession, len(m.state.ChatSessions))
		for k, v := range m.state.ChatSessions {
			v.Messages = append([]ChatMessage(nil), v.Messages...)
			s.ChatSessions[k] = v
		}
	}
	return s
}

// decodeRunnerSnapshots decodes a JSON array of runner snapshots.
func decodeRunnerSnapshots(raw any) []RunnerSnapshot {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]RunnerSnapshot, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rs := RunnerSnapshot{}
		rs.ID, _ = m["id"].(string)
		rs.Runtime, _ = m["runtime"].(string)
		rs.Role, _ = m["role"].(string)
		rs.Backend, _ = m["backend"].(string)
		rs.Device, _ = m["device"].(string)
		rs.Executable, _ = m["executable"].(string)
		rs.Version, _ = m["version"].(string)
		rs.ModelPath, _ = m["modelPath"].(string)
		rs.ModelID, _ = m["modelId"].(string)
		rs.Host, _ = m["host"].(string)
		if port, ok := m["port"].(float64); ok {
			rs.Port = int(port)
		}
		if launch, ok := m["launch"].(bool); ok {
			rs.Launch = launch
		}
		if verbose, ok := m["verbose"].(bool); ok {
			rs.Verbose = verbose
		}
		rs.State, _ = m["state"].(string)
		if pid, ok := m["pid"].(float64); ok {
			rs.PID = int(pid)
		}
		rs.Upstream, _ = m["upstream"].(string)
		if cmd, ok := m["command"].([]any); ok {
			rs.Command = make([]string, len(cmd))
			for i, c := range cmd {
				rs.Command[i], _ = c.(string)
			}
		}
		if caps, ok := m["capabilities"].(map[string]any); ok {
			rs.Capabilities = make(map[string]string, len(caps))
			for k, v := range caps {
				if s, ok := v.(string); ok {
					rs.Capabilities[k] = s
				}
			}
		}
		rs.LastError, _ = m["lastError"].(string)
		if ls, ok := m["logSequence"].(float64); ok {
			rs.LogSequence = uint64(ls)
		}
		rs.Detail, _ = m["detail"].(string)
		rs.Health, _ = m["health"].(string)
		rs.LastHealthCheck, _ = m["lastHealthCheck"].(string)
		if hf, ok := m["healthFailures"].(float64); ok {
			rs.HealthFailures = int(hf)
		}
		rs.RestartPolicy, _ = m["restartPolicy"].(string)
		if ra, ok := m["restartAttempts"].(float64); ok {
			rs.RestartAttempts = int(ra)
		}
		out = append(out, rs)
	}
	return out
}

// decodeRoutes decodes a JSON map of role->runnerID routes.
func decodeRoutes(raw any) []Route {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	out := make([]Route, 0, len(m))
	for role, rid := range m {
		if s, ok := rid.(string); ok {
			out = append(out, Route{Role: role, RunnerID: s})
		}
	}
	return out
}

// decodeTasks decodes a JSON map of task ID -> task object.
func decodeTasks(raw any) []Task {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	out := make([]Task, 0, len(m))
	for id, item := range m {
		tm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		t := Task{ID: id}
		t.Kind, _ = tm["kind"].(string)
		if s, ok := tm["status"].(string); ok {
			t.Status = TaskStatus(s)
		}
		t.StatePath, _ = tm["statePath"].(string)
		t.Summary, _ = tm["summary"].(string)
		t.Error, _ = tm["error"].(string)
		t.CreatedAt, _ = tm["createdAt"].(string)
		t.UpdatedAt, _ = tm["updatedAt"].(string)
		if progress, ok := tm["progress"].(map[string]any); ok {
			if pct, ok := progress["percent"].(float64); ok {
				t.Progress.Percent = pct
			}
			if msg, ok := progress["message"].(string); ok {
				t.Progress.Message = msg
			}
			if completed, ok := progress["completed"].(float64); ok {
				t.Progress.Completed = int(completed)
			}
			if total, ok := progress["total"].(float64); ok {
				t.Progress.Total = int(total)
			}
		}
		out = append(out, t)
	}
	return out
}

// decodeModelEntries decodes a JSON array of model entries.
func decodeModelEntries(raw any) []ModelEntry {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]ModelEntry, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := ModelEntry{}
		entry.ID, _ = m["id"].(string)
		entry.DisplayName, _ = m["displayName"].(string)
		if sz, ok := m["size"].(float64); ok {
			entry.Size = int64(sz)
		}
		entry.Status, _ = m["status"].(string)
		out = append(out, entry)
	}
	return out
}

// decodeRuntimeStatus decodes a runtime status object.
func decodeRuntimeStatus(raw map[string]any) RuntimeStatus {
	return RuntimeStatus{
		State:      stringField(raw, "state"),
		Executable: stringField(raw, "executable"),
		Version:    stringField(raw, "version"),
		ModelID:    stringField(raw, "modelId"),
		ModelFile:  stringField(raw, "modelFile"),
		Upstream:   stringField(raw, "upstream"),
		Mode:       stringField(raw, "mode"),
		Detail:     stringField(raw, "detail"),
	}
}

// decodeSettings decodes settings.
func decodeSettings(raw map[string]any) Settings {
	s := Settings{}
	if v, ok := raw["version"].(float64); ok {
		s.Version = int(v)
	}
	if ui, ok := raw["ui"].(map[string]any); ok {
		s.ActiveTab, _ = ui["activeTab"].(string)
	}
	if cd, ok := raw["chatDefaults"].(map[string]any); ok {
		s.ChatDefaults = cd
	}
	if wd, ok := raw["wizardDefaults"].(map[string]any); ok {
		s.WizardDefaults = wd
	}
	if wp, ok := raw["wizardProfiles"].([]any); ok {
		s.WizardProfiles = wp
	}
	return s
}

// decodeChatSessions decodes a JSON map of session ID -> session.
func decodeChatSessions(raw map[string]any) map[string]ChatSession {
	out := make(map[string]ChatSession, len(raw))
	for id, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		cs := ChatSession{ID: id}
		if rev, ok := m["revision"].(float64); ok {
			cs.Revision = uint64(rev)
		}
		cs.Label, _ = m["label"].(string)
		cs.Source, _ = m["source"].(string)
		cs.RunnerID, _ = m["runnerId"].(string)
		cs.Draft, _ = m["draft"].(string)
		cs.SystemPrompt, _ = m["systemPrompt"].(string)
		cs.TargetRole, _ = m["targetRole"].(string)
		if stream, ok := m["stream"].(bool); ok {
			cs.Stream = stream
		}
		if thinking, ok := m["thinking"].(bool); ok {
			cs.Thinking = thinking
		}
		cs.ReasoningEffort, _ = m["reasoningEffort"].(string)
		cs.ThinkingText, _ = m["thinkingText"].(string)
		if showThinking, ok := m["showThinking"].(bool); ok {
			cs.ShowThinking = showThinking
		}
		cs.CreatedAt, _ = m["createdAt"].(string)
		cs.UpdatedAt, _ = m["updatedAt"].(string)
		if temp, ok := m["temperature"].(float64); ok {
			cs.Temperature = &temp
		}
		if topP, ok := m["topP"].(float64); ok {
			cs.TopP = &topP
		}
		if topK, ok := m["topK"].(float64); ok {
			value := int(topK)
			cs.TopK = &value
		}
		if seed, ok := m["seed"].(float64); ok {
			value := int(seed)
			cs.Seed = &value
		}
		if maxToks, ok := m["maxTokens"].(float64); ok {
			mt := int(maxToks)
			cs.MaxTokens = &mt
		}
		if so, ok := m["scrollOffset"].(float64); ok {
			cs.ScrollOffset = int(so)
		}
		if sp, ok := m["scrollPinned"].(bool); ok {
			cs.ScrollPinned = sp
		}
		if busy, ok := m["busy"].(bool); ok {
			cs.Busy = busy
		}
		cs.Status, _ = m["status"].(string)
		if ai, ok := m["assistantIndex"].(float64); ok {
			cs.AssistantIndex = int(ai)
		}
		if msgs, ok := m["messages"].([]any); ok {
			cs.Messages = make([]ChatMessage, 0, len(msgs))
			for _, msg := range msgs {
				mmsg, ok := msg.(map[string]any)
				if !ok {
					continue
				}
				cm := ChatMessage{}
				cm.Role, _ = mmsg["role"].(string)
				cm.Content, _ = mmsg["content"].(string)
				cm.Status, _ = mmsg["status"].(string)
				cs.Messages = append(cs.Messages, cm)
			}
		}
		out[id] = cs
	}
	return out
}

func stringField(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func deduplicateFamilies(families []StateFamily) []StateFamily {
	seen := make(map[StateFamily]bool, len(families))
	out := make([]StateFamily, 0, len(families))
	for _, f := range families {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// applyChatNewSessionLocked creates a new chat session from an SSE event payload.
func (m *Mirror) applyChatNewSessionLocked(payload map[string]any) {
	// The action ID is the session ID.
	sessionID, _ := payload["label"].(string) // fallback; real ID comes from action ID
	_ = sessionID
	// We can't derive the session ID from just the payload in this path;
	// the mirror relies on full snapshot for new sessions.
	// Mark as changed so consumers do a refetch.
}

// applyChatSessionPatchLocked patches an in-memory chat session from an event payload.
func (m *Mirror) applyChatSessionPatchLocked(cs *ChatSession, payload map[string]any) {
	if v, ok := payload["label"].(string); ok {
		cs.Label = v
	}
	if v, ok := payload["runnerId"].(string); ok {
		cs.RunnerID = v
	}
	if v, ok := payload["draft"].(string); ok {
		cs.Draft = v
	}
	if v, ok := payload["systemPrompt"].(string); ok {
		cs.SystemPrompt = v
	}
	if v, ok := payload["targetRole"].(string); ok {
		cs.TargetRole = v
	}
	if v, ok := payload["stream"].(bool); ok {
		cs.Stream = v
	}
	if v, ok := payload["thinking"].(bool); ok {
		cs.Thinking = v
	}
	if v, ok := payload["reasoningEffort"].(string); ok {
		cs.ReasoningEffort = v
	}
	if value, present := payload["topK"]; present {
		cs.TopK = nil
		if number, ok := value.(float64); ok {
			integer := int(number)
			cs.TopK = &integer
		}
	}
	if value, present := payload["seed"]; present {
		cs.Seed = nil
		if number, ok := value.(float64); ok {
			integer := int(number)
			cs.Seed = &integer
		}
	}
	if msgs, ok := payload["messages"].([]any); ok {
		cs.Messages = make([]ChatMessage, 0, len(msgs))
		for _, msg := range msgs {
			if mmsg, ok := msg.(map[string]any); ok {
				cm := ChatMessage{}
				cm.Role, _ = mmsg["role"].(string)
				cm.Content, _ = mmsg["content"].(string)
				cm.Status, _ = mmsg["status"].(string)
				cs.Messages = append(cs.Messages, cm)
			}
		}
	}
}

// StateJSON returns the JSON representation of the current state for test assertions.
func (m *Mirror) StateJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return json.Marshal(m.state)
}
