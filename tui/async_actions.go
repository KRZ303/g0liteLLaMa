package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/clientstate"
)

// Every user action that needs the network returns a tea.Cmd instead of
// blocking Update, following the pattern F2 established for refreshMsg /
// setupDataMsg / launchDiscoveryMsg. Helpers that are called for effect from
// deep inside the page code have no tea.Cmd return path, so they enqueue their
// command here and Update drains the queue on the way out.

// mirrorCoalesceInterval is the window over which mirror change notifications
// are merged into a single reprojection.
const mirrorCoalesceInterval = 40 * time.Millisecond

// Host configuration fields saved through the install page.
const (
	hostConfigFieldHome  = "application home"
	hostConfigFieldModel = "model folder"
)

// mirrorCoalesceMsg fires once per coalescing window and performs the single
// deep clone plus reprojection for every mirror event in that window.
type mirrorCoalesceMsg struct{}

// tabSelectMsg reports the result of the ui:select-tab action dispatched off
// the event loop when the user switches tab.
type tabSelectMsg struct {
	tab string
	err error
}

// apiActionMsg reports the result of a fire-and-forget user action performed
// off the event loop.
type apiActionMsg struct {
	label       string
	notice      string
	invalidates bool
	err         error
}

// hostConfigSaveMsg reports the result of a host-configuration write.
type hostConfigSaveMsg struct {
	field    string
	resolved string
	err      error
}

// chatPersistMsg reports the result of a chat-session persistence round trip.
type chatPersistMsg struct {
	label        string
	sessionID    string
	revision     uint64
	reloadActive bool
	session      chatSessionSnapshot
	err          error
}

// Chat-session lifecycle operations issued off the event loop.
const (
	chatSessionOpCreate = "create"
	chatSessionOpSelect = "select"
	chatSessionOpClose  = "close"
)

// chatSessionOpMsg reports the result of a chat-session create, select, or
// close round trip. The command reads canonical server state, so the handler
// never needs a follow-up fetch.
type chatSessionOpMsg struct {
	op        string
	sessionID string
	session   chatSessionSnapshot
	sessions  []chatSessionSnapshot
	activeID  string
	err       error
}

// queueCmd appends a background command produced by a helper with no tea.Cmd
// return path. The slice is copied before appending so two copies of the model
// never append into a shared backing array.
func (m *Model) queueCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	queued := make([]tea.Cmd, len(m.pendingCmds), len(m.pendingCmds)+1)
	copy(queued, m.pendingCmds)
	m.pendingCmds = append(queued, cmd)
}

// takeQueuedCmds removes and returns the queued background commands.
func (m *Model) takeQueuedCmds() []tea.Cmd {
	if len(m.pendingCmds) == 0 {
		return nil
	}
	queued := m.pendingCmds
	m.pendingCmds = nil
	return queued
}

// noteDataError records a user-visible failure from an action or data fetch.
// The core answered, so this never touches the connection banner: F3 keeps the
// banner for transport failures on the background refresh path only.
func (m *Model) noteDataError(label string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	m.dataError = label + ": " + err.Error()
}

// scheduleMirrorCoalesce arms the mirror coalescing window.
func scheduleMirrorCoalesce() tea.Cmd {
	return tea.Tick(mirrorCoalesceInterval, func(time.Time) tea.Msg {
		return mirrorCoalesceMsg{}
	})
}

// acceptsStoredActiveTab reports whether a mirrored Settings.ActiveTab may
// overwrite the local tab selection. A snapshot fetched before the user's most
// recent selection still carries the old tab; applying it would revert the
// switch the user just made. Once the server snapshot agrees, the local
// override is released so remote tab changes are honoured again.
func (m *Model) acceptsStoredActiveTab(storedTab string) bool {
	if m.localTab == "" {
		return true
	}
	normalized, _ := normalizeStoredWorkspaceTab(storedTab)
	if normalized == m.localTab || storedTab == m.localTab {
		m.localTab = ""
		return true
	}
	return false
}

// selectTabCmd dispatches ui:select-tab through the HTTP action bus without
// blocking the tab switch on the round trip. The action-bus protocol is
// unchanged; only the moment it is spoken moves off the event loop.
func (m Model) selectTabCmd(id string) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil {
		return nil
	}
	body := map[string]any{"type": "ui:select-tab", "payload": map[string]any{"tab_id": id}}
	return func() tea.Msg {
		_, err := client.RequestBytes(ctx, http.MethodPost, "/g0litellama/v1/actions", body)
		return tabSelectMsg{tab: id, err: err}
	}
}

// cancelTaskCmd cancels a task off the event loop, on the model context so
// Ctrl-C interrupts it.
func (m Model) cancelTaskCmd(label string, taskID string, message string) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil || taskID == "" {
		return nil
	}
	return func() tea.Msg {
		body := map[string]string{"message": message}
		_, err := client.RequestBytes(ctx, http.MethodPost,
			fmt.Sprintf("/g0litellama/v1/tasks/%s/cancel", taskID), body)
		return apiActionMsg{label: label, err: err}
	}
}

// hostConfigSaveCmd writes a host-configuration path off the event loop.
func (m Model) hostConfigSaveCmd(field string, path string) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil {
		return nil
	}
	body := apiHostConfigUpdateRequest{}
	switch field {
	case hostConfigFieldHome:
		body.ApplicationHome = &path
	case hostConfigFieldModel:
		body.ModelFolder = &path
	default:
		return nil
	}
	return func() tea.Msg {
		_, err := client.RequestJSON(ctx, http.MethodPatch,
			"/g0litellama/v1/host-configuration", body, nil)
		if err != nil {
			return hostConfigSaveMsg{field: field, err: err}
		}
		return hostConfigSaveMsg{field: field, resolved: path}
	}
}

// chatPersistChain serializes chat persistence in queue order. tea.Batch runs
// commands concurrently, so a plain mutex would serialize the round trips but
// not order them, and a stream delta could be applied after the terminal patch.
// Each queued persist reserves its slot on the event loop, where the order is
// the order the deltas arrived.
type chatPersistChain struct {
	mu   sync.Mutex
	prev chan struct{}
}

// reserve claims the next slot and returns the gate the caller must wait on
// plus the release that lets the following slot run.
func (c *chatPersistChain) reserve() (<-chan struct{}, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.prev
	if prev == nil {
		opened := make(chan struct{})
		close(opened)
		prev = opened
	}
	mine := make(chan struct{})
	c.prev = mine
	var once sync.Once
	return prev, func() { once.Do(func() { close(mine) }) }
}

func (m *Model) chatPersistOrder() *chatPersistChain {
	if m.chatPersistChain == nil {
		m.chatPersistChain = &chatPersistChain{}
	}
	return m.chatPersistChain
}

// queueChatPersist schedules a chat-session PATCH off the event loop.
//
// build receives the canonical server session and returns the patch body, so
// whole-field replacements (messages, thinkingText) are still built on server
// truth. The fetch and the patch run in the order the persists were queued:
// the event loop used to serialize them, and expectedRevision bookkeeping
// still depends on it.
func (m *Model) queueChatPersist(label string, sessionID string, reloadActive bool, build func(chatSessionSnapshot) (map[string]any, bool)) {
	client, ctx := m.apiClient, m.ctx
	if client == nil || sessionID == "" {
		return
	}
	wait, release := m.chatPersistOrder().reserve()
	cached, hasCached := m.chatSessionByID(sessionID)
	m.queueCmd(func() tea.Msg {
		defer release()
		select {
		case <-wait:
		case <-ctx.Done():
			return chatPersistMsg{label: label, sessionID: sessionID, err: ctx.Err()}
		}
		session, ok := fetchCanonicalChatSession(ctx, client, sessionID)
		if !ok {
			if !hasCached {
				return chatPersistMsg{label: label, sessionID: sessionID, err: errors.New("chat session is unavailable")}
			}
			session = cached
		}
		patch, ok := build(session)
		if !ok {
			return nil
		}
		patch["expectedRevision"] = session.Revision
		if _, err := client.RequestBytes(ctx, http.MethodPatch,
			"/g0litellama/v1/chat/sessions/"+sessionID, patch); err != nil {
			return chatPersistMsg{label: label, sessionID: sessionID, err: err}
		}
		result := chatPersistMsg{
			label:        label,
			sessionID:    sessionID,
			revision:     session.Revision + 1,
			reloadActive: reloadActive,
		}
		if reloadActive {
			// Read the finalized session inside the command so the event loop
			// never waits on a reload fetch.
			if canonical, ok := fetchCanonicalChatSession(ctx, client, sessionID); ok {
				result.session = canonical
			}
		}
		return result
	})
}

// fetchCanonicalChatSession reads the server-side session state.
func fetchCanonicalChatSession(ctx context.Context, client *apiclient.Client, id string) (chatSessionSnapshot, bool) {
	var cs clientstate.ChatSession
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/chat/sessions/"+id, nil, &cs); err != nil {
		return chatSessionSnapshot{}, false
	}
	return mirrorSessionToSnapshot(id, cs), true
}

// fetchChatSessionList reads all canonical chat sessions.
func fetchChatSessionList(ctx context.Context, client *apiclient.Client) ([]chatSessionSnapshot, string, error) {
	var result struct {
		Sessions        map[string]clientstate.ChatSession `json:"sessions"`
		ActiveSessionID string                             `json:"activeSessionId"`
	}
	if _, err := client.RequestJSON(ctx, http.MethodGet, "/g0litellama/v1/chat/sessions", nil, &result); err != nil {
		return nil, "", err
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

// createChatSessionCmd creates a chat session off the event loop.
func (m Model) createChatSessionCmd(label string, thinking bool) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil {
		return nil
	}
	return func() tea.Msg {
		var result struct {
			Session clientstate.ChatSession `json:"session"`
		}
		body := map[string]any{"label": label, "thinking": thinking}
		if _, err := client.RequestJSON(ctx, http.MethodPost, "/g0litellama/v1/chat/sessions", body, &result); err != nil {
			return chatSessionOpMsg{op: chatSessionOpCreate, err: err}
		}
		id := result.Session.ID
		if id == "" {
			return chatSessionOpMsg{op: chatSessionOpCreate, err: errors.New("chat session response carried no id")}
		}
		return chatSessionOpMsg{
			op:        chatSessionOpCreate,
			sessionID: id,
			session:   mirrorSessionToSnapshot(id, result.Session),
		}
	}
}

// selectChatSessionCmd selects a chat session off the event loop and returns
// the canonical session it now points at.
func (m Model) selectChatSessionCmd(id string) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil || id == "" {
		return nil
	}
	return func() tea.Msg {
		if _, err := client.RequestBytes(ctx, http.MethodPost, "/g0litellama/v1/chat/sessions/"+id+"/select", nil); err != nil {
			return chatSessionOpMsg{op: chatSessionOpSelect, sessionID: id, err: err}
		}
		session, ok := fetchCanonicalChatSession(ctx, client, id)
		if !ok {
			return chatSessionOpMsg{op: chatSessionOpSelect, sessionID: id, err: errors.New("chat session is unavailable")}
		}
		return chatSessionOpMsg{op: chatSessionOpSelect, sessionID: id, session: session}
	}
}

// closeChatSessionCmd closes a chat session off the event loop and returns the
// session list the server leaves behind.
func (m Model) closeChatSessionCmd(id string, expectedRevision uint64) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil || id == "" {
		return nil
	}
	return func() tea.Msg {
		body := map[string]any{"expectedRevision": expectedRevision}
		if _, err := client.RequestBytes(ctx, http.MethodDelete, "/g0litellama/v1/chat/sessions/"+id, body); err != nil {
			return chatSessionOpMsg{op: chatSessionOpClose, sessionID: id, err: err}
		}
		sessions, activeID, err := fetchChatSessionList(ctx, client)
		if err != nil {
			return chatSessionOpMsg{op: chatSessionOpClose, sessionID: id, err: err}
		}
		return chatSessionOpMsg{
			op:        chatSessionOpClose,
			sessionID: id,
			sessions:  sessions,
			activeID:  activeID,
		}
	}
}

// applyChatPersistResult folds a completed persistence round trip back into
// the model: revision bookkeeping on success, a visible error otherwise. A
// terminal persist carries the finalized canonical session, so the reload uses
// server truth without another event-loop fetch.
func (m *Model) applyChatPersistResult(msg chatPersistMsg) {
	if msg.err != nil {
		m.noteDataError(msg.label, msg.err)
		m.notice = fmt.Sprintf("%s: %v", msg.label, msg.err)
		// The optimistic local edit was not accepted; reload server truth.
		if msg.sessionID == m.activeChatSessionID() {
			m.requestChatSessionReload()
		}
		return
	}
	for i := range m.chatWorkspace.chatSnapshot.sessions {
		if m.chatWorkspace.chatSnapshot.sessions[i].ID == msg.sessionID {
			m.chatWorkspace.chatSnapshot.sessions[i].Revision = msg.revision
			break
		}
	}
	if msg.sessionID == m.activeChatSessionID() {
		m.chatWorkspace.state.sessionRevision = msg.revision
		if msg.reloadActive {
			if msg.session.ID == "" {
				m.requestChatSessionReload()
				return
			}
			m.upsertChatSessionSnapshot(msg.session)
			m.applyChatSessionToWorkspace(msg.session)
		}
	}
}

// requestChatSessionReload queues a canonical read so the next result reloads
// server truth for the active session. It is the async fallback when a persist
// or fetch did not return the session itself.
func (m *Model) requestChatSessionReload() {
	id := m.activeChatSessionID()
	if id == "" {
		return
	}
	m.queueCmd(m.reloadChatSessionCmd(id))
}

// reloadChatSessionCmd reads one canonical chat session off the event loop.
func (m Model) reloadChatSessionCmd(id string) tea.Cmd {
	client, ctx := m.apiClient, m.ctx
	if client == nil || id == "" {
		return nil
	}
	return func() tea.Msg {
		session, ok := fetchCanonicalChatSession(ctx, client, id)
		if !ok {
			return chatSessionOpMsg{op: chatSessionOpSelect, sessionID: id, err: errors.New("chat session is unavailable")}
		}
		return chatSessionOpMsg{op: chatSessionOpSelect, sessionID: id, session: session}
	}
}
