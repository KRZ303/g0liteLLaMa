package tui

import (
	"fmt"
	"sort"
	"strings"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/clientstate"
)

// chatSessionSnapshot is the TUI's local copy of a chat session from the mirror.
// It mirrors clientstate.ChatSession but carries all fields needed by the Chat
// workspace so no store types are imported.
type chatSessionSnapshot struct {
	ID              string
	Revision        uint64
	Label           string
	Source          string
	RunnerID        string
	Messages        []chatMessage
	Draft           string
	SystemPrompt    string
	TargetRole      string
	Temperature     *float64
	TopP            *float64
	TopK            *int
	Seed            *int
	MaxTokens       *int
	Stream          bool
	Thinking        bool
	ReasoningEffort string
	ThinkingText    string
	ShowThinking    bool
	ScrollOffset    int
	ScrollPinned    bool
	Busy            bool
	Status          string
	AssistantIndex  int
	CreatedAt       string
	UpdatedAt       string
}

// chatSnapshot holds the TUI-side cache of all chat sessions and the active
// session ID. It is refreshed from the clientstate mirror.
type chatSnapshot struct {
	sessions        []chatSessionSnapshot
	activeSessionID string
}

// refreshChatSnapshot copies session data from the mirror into the TUI's local
// cache. If mirror is nil the snapshot is cleared.
func (m *Model) refreshChatSnapshot() {
	if m.mirror == nil {
		m.chatWorkspace.chatSnapshot = chatSnapshot{}
		return
	}
	state := m.mirror.State()
	if len(state.ChatSessions) == 0 && state.ChatActiveID == "" {
		// The mirror has not seen chat state yet (e.g. a session was just
		// created over HTTP and no snapshot refresh has run). Keep the
		// HTTP-fetched local snapshot instead of clobbering it.
		return
	}
	sessions := make([]chatSessionSnapshot, 0, len(state.ChatSessions))
	for id, cs := range state.ChatSessions {
		sessions = append(sessions, mirrorSessionToSnapshot(id, cs))
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].CreatedAt < sessions[j].CreatedAt
	})
	m.chatWorkspace.chatSnapshot = chatSnapshot{
		sessions:        sessions,
		activeSessionID: state.ChatActiveID,
	}
}

func mirrorSessionToSnapshot(id string, cs clientstate.ChatSession) chatSessionSnapshot {
	msgs := make([]chatMessage, len(cs.Messages))
	for i, m := range cs.Messages {
		msgs[i] = chatMessage{role: m.Role, content: m.Content, status: m.Status}
	}
	return chatSessionSnapshot{
		ID:              id,
		Revision:        cs.Revision,
		Label:           cs.Label,
		Source:          cs.Source,
		RunnerID:        cs.RunnerID,
		Messages:        msgs,
		Draft:           cs.Draft,
		SystemPrompt:    cs.SystemPrompt,
		TargetRole:      cs.TargetRole,
		Temperature:     cs.Temperature,
		TopP:            cs.TopP,
		TopK:            cs.TopK,
		Seed:            cs.Seed,
		MaxTokens:       cs.MaxTokens,
		Stream:          cs.Stream,
		Thinking:        cs.Thinking,
		ReasoningEffort: cs.ReasoningEffort,
		ThinkingText:    cs.ThinkingText,
		ShowThinking:    cs.ShowThinking,
		ScrollOffset:    cs.ScrollOffset,
		ScrollPinned:    cs.ScrollPinned,
		Busy:            cs.Busy,
		Status:          cs.Status,
		AssistantIndex:  cs.AssistantIndex,
		CreatedAt:       cs.CreatedAt,
		UpdatedAt:       cs.UpdatedAt,
	}
}

// activeChatSessionSnapshot returns the currently active session from the cache.
func (m Model) activeChatSessionSnapshot() (chatSessionSnapshot, bool) {
	activeID := m.chatWorkspace.chatSnapshot.activeSessionID
	if activeID == "" {
		return chatSessionSnapshot{}, false
	}
	for _, s := range m.chatWorkspace.chatSnapshot.sessions {
		if s.ID == activeID {
			return s, true
		}
	}
	return chatSessionSnapshot{}, false
}

// chatSessionByID returns a cached session by ID.
func (m Model) chatSessionByID(id string) (chatSessionSnapshot, bool) {
	for _, s := range m.chatWorkspace.chatSnapshot.sessions {
		if s.ID == id {
			return s, true
		}
	}
	return chatSessionSnapshot{}, false
}

// apiCreateChatSession creates a chat session through the HTTP API.
// Returns the created session ID and revision.
func (m *Model) apiCreateChatSession(label string, thinking bool) (string, uint64, error) {
	if m.apiClient == nil {
		return "", 0, fmt.Errorf("API client not available")
	}
	var result struct {
		Session struct {
			ID       string `json:"id"`
			Revision uint64 `json:"revision"`
		} `json:"session"`
	}
	body := map[string]any{"label": label, "thinking": thinking}
	_, err := m.apiClient.RequestJSON(m.ctx, "POST", "/g0litellama/v1/chat/sessions", body, &result)
	if err != nil {
		return "", 0, fmt.Errorf("create chat session: %w", err)
	}
	return result.Session.ID, result.Session.Revision, nil
}

// apiSelectChatSession selects a chat session through the HTTP API.
func (m *Model) apiSelectChatSession(id string) error {
	if m.apiClient == nil {
		return fmt.Errorf("API client not available")
	}
	_, err := m.apiClient.RequestBytes(m.ctx, "POST", "/g0litellama/v1/chat/sessions/"+id+"/select", nil)
	if err != nil {
		return fmt.Errorf("select chat session: %w", err)
	}
	return nil
}

// apiCloseChatSession closes a chat session through the HTTP API.
func (m *Model) apiCloseChatSession(id string, expectedRevision uint64) error {
	if m.apiClient == nil {
		return fmt.Errorf("API client not available")
	}
	body := map[string]any{"expectedRevision": expectedRevision}
	_, err := m.apiClient.RequestBytes(m.ctx, "DELETE", "/g0litellama/v1/chat/sessions/"+id, body)
	if err != nil {
		return fmt.Errorf("close chat session: %w", err)
	}
	return nil
}

// apiRenameChatSession renames a chat session through the HTTP API.
func (m *Model) apiRenameChatSession(id string, label string, expectedRevision uint64) error {
	if m.apiClient == nil {
		return fmt.Errorf("API client not available")
	}
	body := map[string]any{
		"expectedRevision": expectedRevision,
		"label":            label,
	}
	_, err := m.apiClient.RequestBytes(m.ctx, "PATCH", "/g0litellama/v1/chat/sessions/"+id, body)
	if err != nil {
		return fmt.Errorf("rename chat session: %w", err)
	}
	return nil
}

// apiPatchChatSession patches a chat session through the HTTP API.
func (m *Model) apiPatchChatSession(id string, expectedRevision uint64, patch map[string]any) error {
	if m.apiClient == nil {
		return fmt.Errorf("API client not available")
	}
	patch["expectedRevision"] = expectedRevision
	_, err := m.apiClient.RequestBytes(m.ctx, "PATCH", "/g0litellama/v1/chat/sessions/"+id, patch)
	if err != nil {
		return fmt.Errorf("patch chat session: %w", err)
	}
	// Track the server-side revision bump in the local cache so successive
	// patches carry a fresh expectedRevision.
	for i := range m.chatWorkspace.chatSnapshot.sessions {
		if m.chatWorkspace.chatSnapshot.sessions[i].ID == id {
			m.chatWorkspace.chatSnapshot.sessions[i].Revision = expectedRevision + 1
			break
		}
	}
	return nil
}

// apiFetchChatSession fetches the canonical chat session from the server.
func (m *Model) apiFetchChatSession(id string) (chatSessionSnapshot, error) {
	if m.apiClient == nil {
		return chatSessionSnapshot{}, fmt.Errorf("API client not available")
	}
	var cs clientstate.ChatSession
	_, err := m.apiClient.RequestJSON(m.ctx, "GET", "/g0litellama/v1/chat/sessions/"+id, nil, &cs)
	if err != nil {
		return chatSessionSnapshot{}, fmt.Errorf("fetch chat session: %w", err)
	}
	return mirrorSessionToSnapshot(id, cs), nil
}

// apiFetchChatSessions fetches all chat sessions from the server.
func (m *Model) apiFetchChatSessions() ([]chatSessionSnapshot, string, error) {
	if m.apiClient == nil {
		return nil, "", fmt.Errorf("API client not available")
	}
	var result struct {
		Sessions        map[string]clientstate.ChatSession `json:"sessions"`
		ActiveSessionID string                             `json:"activeSessionId"`
	}
	_, err := m.apiClient.RequestJSON(m.ctx, "GET", "/g0litellama/v1/chat/sessions", nil, &result)
	if err != nil {
		return nil, "", fmt.Errorf("fetch chat sessions: %w", err)
	}
	sessions := make([]chatSessionSnapshot, 0, len(result.Sessions))
	for id, cs := range result.Sessions {
		sessions = append(sessions, mirrorSessionToSnapshot(id, cs))
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].CreatedAt < sessions[j].CreatedAt
	})
	return sessions, result.ActiveSessionID, nil
}

// ensureChatSnapshotLoaded fetches chat sessions from the server if
// the local cache is empty and the API client is available.
func (m *Model) ensureChatSnapshotLoaded() {
	if len(m.chatWorkspace.chatSnapshot.sessions) > 0 {
		return
	}
	if m.apiClient == nil {
		return
	}
	sessions, activeID, err := m.apiFetchChatSessions()
	if err != nil {
		m.notice = fmt.Sprintf("load chat sessions: %v", err)
		return
	}
	m.chatWorkspace.chatSnapshot.sessions = sessions
	m.chatWorkspace.chatSnapshot.activeSessionID = activeID
}

// reloadChatSessions drops the cached session list and re-fetches it from the
// server (mirror refresh + session list route).
func (m *Model) reloadChatSessions() {
	if m.mirror != nil {
		_ = m.mirror.Refresh(m.ctx)
	}
	m.chatWorkspace.chatSnapshot.sessions = nil
	m.ensureChatSnapshotLoaded()
}

// buildPatchBody builds a PATCH body map from the chat workspace state for
// persisting to the server. Only non-zero/dirty fields are included.
func (m Model) buildPatchBody() map[string]any {
	body := map[string]any{}
	ws := m.chatWorkspace.state

	if ws.draft != "" || m.chatWorkspace.chatSnapshot.activeSessionID != "" {
		body["draft"] = ws.draft
	}
	if ws.runnerID != "" {
		body["runnerId"] = ws.runnerID
	}
	if len(ws.messages) > 0 {
		msgs := make([]map[string]string, len(ws.messages))
		for i, msg := range ws.messages {
			status := msg.status
			if status == "" {
				if msg.role == "error" {
					status = "error"
				} else {
					status = "final"
				}
			}
			msgs[i] = map[string]string{"role": msg.role, "content": msg.content, "status": status}
		}
		body["messages"] = msgs
	}
	sysPrompt := strings.TrimSpace(ws.systemField.Value())
	if sysPrompt != "" {
		body["systemPrompt"] = sysPrompt
	}
	if ws.targetRole != "" {
		body["targetRole"] = ws.targetRole
	}
	if ws.temperature != "default" {
		if t := optionalFloatSetting(ws.temperature); t != nil {
			body["temperature"] = *t
		} else {
			body["temperature"] = nil
		}
	}
	if ws.topP != "default" {
		if t := optionalFloatSetting(ws.topP); t != nil {
			body["topP"] = *t
		} else {
			body["topP"] = nil
		}
	}
	if value := optionalIntSetting(ws.topK); value != nil {
		body["topK"] = *value
	} else {
		body["topK"] = nil
	}
	if value := optionalNonNegativeIntSetting(ws.seed); value != nil {
		body["seed"] = *value
	} else {
		body["seed"] = nil
	}
	if ws.maxTokens != "default" {
		if t := optionalIntSetting(ws.maxTokens); t != nil {
			body["maxTokens"] = *t
		} else {
			body["maxTokens"] = nil
		}
	}
	body["stream"] = ws.stream
	body["thinking"] = ws.thinking
	body["reasoningEffort"] = ws.reasoningEffort
	body["thinkingText"] = ws.thinkingText
	body["showThinking"] = ws.showThinking
	body["scrollOffset"] = ws.scrollBox.Offset
	body["scrollPinned"] = ws.scrollBox.Pinned
	body["busy"] = ws.busy
	body["status"] = ws.status
	body["assistantIndex"] = ws.assistantIndex

	return body
}

// chatSnapshotSessions converts cached sessions to the format needed by view helpers.
func (m Model) chatSnapshotSessions() []chatSessionSnapshot {
	return m.chatWorkspace.chatSnapshot.sessions
}

// handleChatAPIError handles a chat API error uniformly.
func (m *Model) handleChatAPIError(operation string, err error) {
	if err == nil {
		return
	}
	var apiErr *apiclient.APIError
	if fmtErr := fmt.Sprintf(""); false {
		_ = fmtErr
	}
	m.notice = fmt.Sprintf("%s: %v", operation, err)
	_ = apiErr // may inspect for revision conflicts
}

// localChatSessionsSnapshot returns the cached chat sessions sorted by creation time.
func (m Model) localChatSessionsSnapshot() []chatSessionSnapshot {
	return m.chatWorkspace.chatSnapshot.sessions
}

// Public action envelopes (POST /g0litellama/v1/actions) are dispatched off
// the Bubble Tea event loop; see selectTabCmd in async_actions.go.
