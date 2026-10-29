package tui

import (
	"fmt"
	"sort"
	"strings"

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

// applyChatSnapshot copies session data from a mirror projection into the
// TUI's local cache. It runs once per projection, so session lookups such as
// activeChatSessionID are pure reads instead of deep clones.
func (m *Model) applyChatSnapshot(state clientstate.StateSnapshot) {
	if len(state.ChatSessions) == 0 && state.ChatActiveID == "" && m.chatWorkspace.chatSnapshot.activeSessionID == "" {
		m.chatWorkspace.chatSnapshot = chatSnapshot{}
		return
	}
	if len(state.ChatSessions) == 0 && state.ChatActiveID == "" {
		// The mirror has not seen the locally selected session yet (e.g. a
		// session created over HTTP). Keep the local snapshot.
		return
	}
	sessions := make([]chatSessionSnapshot, 0, len(state.ChatSessions))
	for id, cs := range state.ChatSessions {
		sessions = append(sessions, mirrorSessionToSnapshot(id, cs))
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].CreatedAt < sessions[j].CreatedAt
	})
	activeID := state.ChatActiveID
	if pending := m.chatWorkspace.pendingActiveSessionID; pending != "" {
		if state.ChatActiveID == pending {
			m.chatWorkspace.pendingActiveSessionID = ""
		} else {
			// A snapshot fetched before the server applied the local choice
			// must not revert the session the user just selected.
			activeID = pending
		}
	}
	m.chatWorkspace.chatSnapshot = chatSnapshot{
		sessions:        sessions,
		activeSessionID: activeID,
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

// apiFetchChatSessions fetches all chat sessions from the server.
func (m *Model) apiFetchChatSessions() ([]chatSessionSnapshot, string, error) {
	if m.apiClient == nil {
		return nil, "", fmt.Errorf("API client not available")
	}
	sessions, activeID, err := fetchChatSessionList(m.ctx, m.apiClient)
	if err != nil {
		return nil, "", fmt.Errorf("fetch chat sessions: %w", err)
	}
	return sessions, activeID, nil
}

// ensureChatSnapshotLoaded fetches chat sessions from the server if
// the local cache is empty and the API client is available. It is only used
// during construction, before the Bubble Tea program starts; the running
// program reprojects sessions from applyMirrorState.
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

// localChatSessionsSnapshot returns the cached chat sessions sorted by creation time.
func (m Model) localChatSessionsSnapshot() []chatSessionSnapshot {
	return m.chatWorkspace.chatSnapshot.sessions
}

// Public action envelopes (POST /g0litellama/v1/actions) are dispatched off
// the Bubble Tea event loop; see selectTabCmd in async_actions.go.
