package tui

import (
	"context"
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
)

// --- active session lookup ---------------------------------------------------

func (m Model) activeChatSessionID() string {
	m.refreshChatSnapshot()
	return m.chatWorkspace.chatSnapshot.activeSessionID
}

// --- ensure active session ---------------------------------------------------

func (m *Model) ensureActiveChatSession() {
	m.ensureChatSnapshotLoaded()
	if m.chatWorkspace.chatSnapshot.activeSessionID != "" {
		if _, ok := m.chatSessionByID(m.chatWorkspace.chatSnapshot.activeSessionID); ok {
			return
		}
	}
	sessions := m.chatWorkspace.chatSnapshot.sessions
	if len(sessions) > 0 {
		if err := m.apiSelectChatSession(sessions[0].ID); err != nil {
			m.notice = fmt.Sprintf("select chat session: %v", err)
			return
		}
		m.chatWorkspace.chatSnapshot.activeSessionID = sessions[0].ID
		return
	}
	// No sessions: create one.
	id, _, err := m.apiCreateChatSession("Chat 1", false)
	if err != nil {
		m.notice = fmt.Sprintf("create chat session: %v", err)
		return
	}
	m.chatWorkspace.chatSnapshot.activeSessionID = id
}

// --- create / close / select sessions ----------------------------------------

func (m *Model) createChatSession() {
	if m.activeChatSessionID() != "" && !m.saveActiveChatSession() {
		return
	}
	label := fmt.Sprintf("Chat %d", len(m.chatWorkspace.chatSnapshot.sessions)+1)
	id, _, err := m.apiCreateChatSession(label, m.chatWorkspace.state.thinking)
	if err != nil {
		m.notice = fmt.Sprintf("create chat session: %v", err)
		return
	}
	m.chatWorkspace.chatSnapshot.activeSessionID = id
	m.loadActiveChatSession()
}

func (m *Model) closeActiveChatSession() {
	m.closeChatSession(m.activeChatSessionID())
}

func (m *Model) closeChatSession(id string) {
	if id == "" {
		m.chatWorkspace.state.draft = ""
		m.chatWorkspace.state.runnerID = ""
		m.chatWorkspace.state.messages = nil
		m.chatWorkspace.state.thinkingText = ""
		m.chatWorkspace.state.showThinking = false
		m.chatWorkspace.state.scrollBox = ScrollBox{Pinned: true}
		return
	}
	session, ok := m.chatSessionByID(id)
	if !ok {
		return
	}
	if err := m.apiCloseChatSession(id, session.Revision); err != nil {
		m.notice = fmt.Sprintf("close chat session: %v", err)
		return
	}
	m.loadActiveChatSession()
}

func (m *Model) selectChatSession(id string) {
	if id == "" {
		return
	}
	if m.activeChatSessionID() != "" && !m.saveActiveChatSession() {
		return
	}
	if err := m.apiSelectChatSession(id); err != nil {
		m.notice = fmt.Sprintf("select chat session: %v", err)
		return
	}
	m.chatWorkspace.chatSnapshot.activeSessionID = id
	m.loadActiveChatSession()
}

func (m *Model) selectRelativeChatSession(delta int) {
	m.refreshChatSnapshot()
	sessions := m.chatWorkspace.chatSnapshot.sessions
	if len(sessions) == 0 {
		return
	}
	activeID := m.chatWorkspace.chatSnapshot.activeSessionID
	index := 0
	for i, s := range sessions {
		if s.ID == activeID {
			index = i
			break
		}
	}
	next := (index + delta) % len(sessions)
	if next < 0 {
		next += len(sessions)
	}
	m.selectChatSession(sessions[next].ID)
}

// --- load / save active session ----------------------------------------------

func (m *Model) loadActiveChatSession() {
	m.reloadChatSessions()
	m.refreshChatSnapshot()
	session, ok := m.activeChatSessionSnapshot()
	if !ok {
		return
	}
	m.applyChatSessionToWorkspace(session)
}

// applyChatSessionToWorkspace loads a snapshot session into workspace state.
func (m *Model) applyChatSessionToWorkspace(session chatSessionSnapshot) {
	m.chatWorkspace.state.sessionRevision = session.Revision
	m.chatWorkspace.state.draft = session.Draft
	m.chatWorkspace.state.runnerID = session.RunnerID
	m.chatWorkspace.state.targetRole = strOrDefault(session.TargetRole, "main")
	if m.chatWorkspace.state.systemField.MaxWidth == 0 {
		m.chatWorkspace.state.systemField = NewTextAreaField(40, 8)
	}
	m.chatWorkspace.state.systemField.SetValue(session.SystemPrompt)
	m.chatWorkspace.state.temperature = floatSettingString(session.Temperature)
	m.chatWorkspace.state.topP = floatSettingString(session.TopP)
	m.chatWorkspace.state.topK = intSettingString(session.TopK)
	m.chatWorkspace.state.seed = intSettingString(session.Seed)
	m.chatWorkspace.state.maxTokens = intSettingString(session.MaxTokens)
	m.chatWorkspace.state.stream = session.Stream
	m.chatWorkspace.state.thinking = session.Thinking
	m.chatWorkspace.state.reasoningEffort = chatReasoningEffortValue(session.ReasoningEffort)
	m.chatWorkspace.state.thinkingText = session.ThinkingText
	m.chatWorkspace.state.showThinking = session.ShowThinking
	msgs := make([]chatMessage, len(session.Messages))
	copy(msgs, session.Messages)
	m.chatWorkspace.state.messages = msgs
	m.chatWorkspace.state.busy = session.Busy
	m.chatWorkspace.state.status = strOrDefault(session.Status, "idle")
	m.chatWorkspace.state.assistantIndex = session.AssistantIndex
	m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
	m.chatWorkspace.state.scrollBox.Offset = session.ScrollOffset
	m.chatWorkspace.state.scrollBox.Pinned = session.ScrollPinned
	m.chatWorkspace.state.scrollBox.ClampOffset()
}

func (m *Model) saveActiveChatSession() bool {
	return m.saveChatSession(m.activeChatSessionID())
}

func (m *Model) saveActiveChatSessionOrReload() bool {
	if m.saveActiveChatSession() {
		return true
	}
	m.loadActiveChatSession()
	return false
}

// --- mutation snapshot --------------------------------------------------------

type chatMutationSnapshot struct {
	sessionRevision  uint64
	draft            string
	pendingDraft     string
	messages         []chatMessage
	busy             bool
	status           string
	tokensPerSecond  float64
	streamStarted    time.Time
	assistantIndex   int
	cancel           context.CancelFunc
	activeRequestID  uint64
	canceledRequest  map[uint64]bool
	requestControls  map[string]chatRequestControl
	settingsDropdown string
	targetRole       string
	runnerID         string
	commandPopup     bool
	thinking         bool
	reasoningEffort  string
	showThinking     bool
	thinkingText     string
	temperature      string
	topP             string
	topK             string
	seed             string
	maxTokens        string
	stream           bool
	scrollBox        ScrollBox
}

func (m Model) chatMutationSnapshot() chatMutationSnapshot {
	canceled := map[uint64]bool(nil)
	if m.chatWorkspace.state.canceledRequest != nil {
		canceled = make(map[uint64]bool, len(m.chatWorkspace.state.canceledRequest))
		for id, value := range m.chatWorkspace.state.canceledRequest {
			canceled[id] = value
		}
	}
	controls := map[string]chatRequestControl(nil)
	if m.chatWorkspace.state.requestControls != nil {
		controls = make(map[string]chatRequestControl, len(m.chatWorkspace.state.requestControls))
		for id, control := range m.chatWorkspace.state.requestControls {
			controls[id] = control
		}
	}
	return chatMutationSnapshot{
		sessionRevision:  m.chatWorkspace.state.sessionRevision,
		draft:            m.chatWorkspace.state.draft,
		pendingDraft:     m.chatWorkspace.state.pendingDraft,
		messages:         append([]chatMessage(nil), m.chatWorkspace.state.messages...),
		busy:             m.chatWorkspace.state.busy,
		status:           m.chatWorkspace.state.status,
		tokensPerSecond:  m.chatWorkspace.state.tokensPerSecond,
		streamStarted:    m.chatWorkspace.state.streamStarted,
		assistantIndex:   m.chatWorkspace.state.assistantIndex,
		cancel:           m.chatWorkspace.state.cancel,
		activeRequestID:  m.chatWorkspace.state.activeRequestID,
		canceledRequest:  canceled,
		requestControls:  controls,
		settingsDropdown: m.chatWorkspace.state.settingsDropdown,
		targetRole:       m.chatWorkspace.state.targetRole,
		runnerID:         m.chatWorkspace.state.runnerID,
		commandPopup:     m.chatWorkspace.state.commandPopup,
		thinking:         m.chatWorkspace.state.thinking,
		reasoningEffort:  m.chatWorkspace.state.reasoningEffort,
		showThinking:     m.chatWorkspace.state.showThinking,
		thinkingText:     m.chatWorkspace.state.thinkingText,
		temperature:      m.chatWorkspace.state.temperature,
		topP:             m.chatWorkspace.state.topP,
		topK:             m.chatWorkspace.state.topK,
		seed:             m.chatWorkspace.state.seed,
		maxTokens:        m.chatWorkspace.state.maxTokens,
		stream:           m.chatWorkspace.state.stream,
		scrollBox:        m.chatWorkspace.state.scrollBox,
	}
}

func (m *Model) restoreChatMutationSnapshot(snapshot chatMutationSnapshot) {
	m.chatWorkspace.state.sessionRevision = snapshot.sessionRevision
	m.chatWorkspace.state.draft = snapshot.draft
	m.chatWorkspace.state.pendingDraft = snapshot.pendingDraft
	m.chatWorkspace.state.messages = append([]chatMessage(nil), snapshot.messages...)
	m.chatWorkspace.state.busy = snapshot.busy
	m.chatWorkspace.state.status = snapshot.status
	m.chatWorkspace.state.tokensPerSecond = snapshot.tokensPerSecond
	m.chatWorkspace.state.streamStarted = snapshot.streamStarted
	m.chatWorkspace.state.assistantIndex = snapshot.assistantIndex
	m.chatWorkspace.state.cancel = snapshot.cancel
	m.chatWorkspace.state.activeRequestID = snapshot.activeRequestID
	m.chatWorkspace.state.canceledRequest = snapshot.canceledRequest
	m.chatWorkspace.state.requestControls = snapshot.requestControls
	m.chatWorkspace.state.settingsDropdown = snapshot.settingsDropdown
	m.chatWorkspace.state.targetRole = snapshot.targetRole
	m.chatWorkspace.state.runnerID = snapshot.runnerID
	m.chatWorkspace.state.commandPopup = snapshot.commandPopup
	m.chatWorkspace.state.thinking = snapshot.thinking
	m.chatWorkspace.state.reasoningEffort = snapshot.reasoningEffort
	m.chatWorkspace.state.showThinking = snapshot.showThinking
	m.chatWorkspace.state.thinkingText = snapshot.thinkingText
	m.chatWorkspace.state.temperature = snapshot.temperature
	m.chatWorkspace.state.topP = snapshot.topP
	m.chatWorkspace.state.topK = snapshot.topK
	m.chatWorkspace.state.seed = snapshot.seed
	m.chatWorkspace.state.maxTokens = snapshot.maxTokens
	m.chatWorkspace.state.stream = snapshot.stream
	m.chatWorkspace.state.scrollBox = snapshot.scrollBox
}

func (m *Model) commitActiveChatMutation(apply func(*Model)) bool {
	snapshot := m.chatMutationSnapshot()
	apply(m)
	if m.saveActiveChatSession() {
		return true
	}
	m.restoreChatMutationSnapshot(snapshot)
	return false
}

// --- save session -------------------------------------------------------------

// saveChatSession persists the workspace state for a session. The PATCH runs
// off the Bubble Tea event loop, so the local edit is applied optimistically
// and chatPersistMsg reloads server truth if the core rejects it.
func (m *Model) saveChatSession(id string) bool {
	if id == "" {
		return false
	}
	patch := m.buildPatchBody()
	m.queueChatPersist("save chat session", id, false, func(chatSessionSnapshot) (map[string]any, bool) {
		return patch, true
	})
	return true
}

// --- request controls (TUI-local) ---------------------------------------------

func (m *Model) setChatRequestControl(sessionID string, requestID uint64, cancel context.CancelFunc) {
	sessionID = m.chatStreamSessionID(sessionID)
	if sessionID == "" || requestID == 0 {
		return
	}
	if m.chatWorkspace.state.requestControls == nil {
		m.chatWorkspace.state.requestControls = map[string]chatRequestControl{}
	}
	m.chatWorkspace.state.requestControls[sessionID] = chatRequestControl{requestID: requestID, cancel: cancel}
	m.chatWorkspace.state.activeRequestID = requestID
	m.chatWorkspace.state.cancel = cancel
}

func (m *Model) clearChatRequestControl(sessionID string, requestID uint64) {
	sessionID = m.chatStreamSessionID(sessionID)
	if sessionID == "" {
		return
	}
	if control, ok := m.chatWorkspace.state.requestControls[sessionID]; ok && (requestID == 0 || control.requestID == requestID) {
		delete(m.chatWorkspace.state.requestControls, sessionID)
	}
	if sessionID == m.activeChatSessionID() && (requestID == 0 || m.chatWorkspace.state.activeRequestID == requestID) {
		m.chatWorkspace.state.activeRequestID = 0
		m.chatWorkspace.state.cancel = nil
	}
}

func floatSettingString(value *float64) string {
	if value == nil {
		return "default"
	}
	return strconv.FormatFloat(*value, 'g', -1, 64)
}

func intSettingString(value *int) string {
	if value == nil {
		return "default"
	}
	return strconv.Itoa(*value)
}

// --- completion persistence ----------------------------------------------------

func (m *Model) applyChatCompletionToStoredSession(msg chatCompletionMsg) {
	defer m.clearChatRequestControl(msg.sessionID, msg.requestID)
	m.persistChatCompletion(msg)
}

// Persistence patches replace whole fields (messages, thinkingText), so they
// must be built on the canonical server session: the cached snapshot only
// tracks revisions between patches and would drop everything written since it
// was fetched. queueChatPersist fetches it inside the command goroutine and
// hands it to the patch builder, so the read no longer blocks Update either.

func (m *Model) persistChatCompletion(msg chatCompletionMsg) bool {
	sessionID := m.chatStreamSessionID(msg.sessionID)
	if sessionID == "" {
		return false
	}
	m.queueChatPersist("save chat completion", sessionID, false, func(session chatSessionSnapshot) (map[string]any, bool) {
		patch := map[string]any{
			"busy":           false,
			"assistantIndex": -1,
		}
		if msg.err != nil {
			patch["status"] = "error"
			if session.Draft == "" {
				patch["draft"] = msg.prompt
			}
		} else {
			patch["status"] = "idle"
			newMsgs := make([]map[string]string, len(session.Messages)+1)
			for i, stored := range session.Messages {
				newMsgs[i] = map[string]string{"role": stored.role, "content": stored.content, "status": stored.status}
			}
			newMsgs[len(session.Messages)] = map[string]string{"role": "assistant", "content": msg.response, "status": "final"}
			patch["messages"] = newMsgs
		}
		return patch, true
	})
	return true
}

// --- stream persistence ---------------------------------------------------------

func (m *Model) applyStoredChatStreamChunk(msg chatStreamChunkMsg) tea.Cmd {
	if msg.sessionID == "" {
		return nil
	}
	switch {
	case msg.err != nil:
		terminal := "error"
		if msg.interrupted {
			terminal = "interrupted"
		}
		m.flushStoredChatStreamBuffer(msg.sessionID, msg.requestID, true)
		if !m.chatStreamReadyForTerminal(msg.sessionID, msg.requestID) {
			buffer := m.chatStreamBuffer(msg.sessionID, msg.requestID)
			buffer.terminalStatus = terminal
			buffer.terminalError = msg.err.Error()
			return m.scheduleChatStreamFlush(chatStreamPersistenceFlushInterval, msg.sessionID, msg.requestID)
		}
		m.persistChatStreamTerminal(msg.sessionID, terminal, msg.err.Error())
		m.clearChatStreamBuffer(msg.sessionID, msg.requestID)
		m.clearChatRequestControl(msg.sessionID, msg.requestID)
	case msg.done:
		m.flushStoredChatStreamBuffer(msg.sessionID, msg.requestID, true)
		if !m.chatStreamReadyForTerminal(msg.sessionID, msg.requestID) {
			m.chatStreamBuffer(msg.sessionID, msg.requestID).terminalStatus = "final"
			return m.scheduleChatStreamFlush(chatStreamPersistenceFlushInterval, msg.sessionID, msg.requestID)
		}
		m.persistChatStreamTerminal(msg.sessionID, "final", "")
		m.clearChatStreamBuffer(msg.sessionID, msg.requestID)
		m.clearChatRequestControl(msg.sessionID, msg.requestID)
	case msg.content != "":
		return m.bufferStoredChatStreamChunk(msg)
	case msg.thinking != "":
		return m.bufferStoredChatStreamChunk(msg)
	}
	return nil
}

func (m *Model) bufferStoredChatStreamChunk(msg chatStreamChunkMsg) tea.Cmd {
	buffer := m.chatStreamBuffer(msg.sessionID, msg.requestID)
	buffer.pendingContent += msg.content
	buffer.pendingThinking += msg.thinking
	if msg.chunks == nil || !buffer.lastPersistenceFlush.IsZero() && !m.nowTime().Before(buffer.lastPersistenceFlush.Add(chatStreamPersistenceFlushInterval)) {
		m.flushStoredChatStreamBuffer(msg.sessionID, msg.requestID, msg.chunks == nil)
		return nil
	}
	if buffer.persistenceScheduled {
		return nil
	}
	buffer.persistenceScheduled = true
	delay := chatStreamPersistenceFlushInterval
	if !buffer.lastPersistenceFlush.IsZero() {
		delay = buffer.lastPersistenceFlush.Add(chatStreamPersistenceFlushInterval).Sub(m.nowTime())
	}
	return m.scheduleChatStreamFlush(delay, msg.sessionID, msg.requestID)
}

func (m *Model) flushStoredChatStreamBuffer(sessionID string, requestID uint64, forcePersist bool) bool {
	if sessionID == "" {
		return false
	}
	buffer, ok := m.chatWorkspace.state.streamBuffers[chatStreamBufferKey(sessionID, requestID)]
	if !ok {
		return false
	}
	content := buffer.pendingContent
	thinking := buffer.pendingThinking
	buffer.pendingContent = ""
	buffer.pendingThinking = ""
	buffer.persistenceScheduled = false
	buffer.unpersistedContent += content
	buffer.unpersistedThinking += thinking
	if buffer.unpersistedContent == "" && buffer.unpersistedThinking == "" {
		buffer.persistenceScheduled = false
		return false
	}
	if forcePersist || buffer.lastPersistenceFlush.IsZero() || !m.nowTime().Before(buffer.lastPersistenceFlush.Add(chatStreamPersistenceFlushInterval)) {
		if m.persistChatStreamDelta(sessionID, buffer.unpersistedContent, buffer.unpersistedThinking) {
			buffer.unpersistedContent = ""
			buffer.unpersistedThinking = ""
			buffer.lastPersistenceFlush = m.nowTime()
			return true
		}
	}
	return false
}

// --- stream delta / terminal persistence ---------------------------------------

func (m *Model) persistChatStreamDelta(sessionID, content, thinking string) bool {
	if sessionID == "" || content == "" && thinking == "" {
		return false
	}
	m.queueChatPersist("save chat stream", sessionID, false, func(session chatSessionSnapshot) (map[string]any, bool) {
		patch := map[string]any{}
		if thinking != "" {
			patch["thinkingText"] = session.ThinkingText + thinking
		}
		if content != "" {
			patch["busy"] = true
			patch["status"] = "responding"
			newMsgs := make([]map[string]string, len(session.Messages))
			for i, stored := range session.Messages {
				newMsgs[i] = map[string]string{"role": stored.role, "content": stored.content, "status": stored.status}
			}
			if session.AssistantIndex < 0 || session.AssistantIndex >= len(session.Messages) || session.Messages[session.AssistantIndex].role != "assistant" {
				newMsgs = append(newMsgs, map[string]string{"role": "assistant", "content": content, "status": "partial"})
				patch["assistantIndex"] = len(newMsgs) - 1
			} else {
				patch["assistantIndex"] = session.AssistantIndex
				newMsgs[session.AssistantIndex]["content"] = newMsgs[session.AssistantIndex]["content"] + content
				newMsgs[session.AssistantIndex]["status"] = "partial"
			}
			patch["messages"] = newMsgs
		}
		return patch, true
	})
	return true
}

func (m *Model) persistChatStreamTerminal(sessionID, terminal, errorText string) bool {
	if sessionID == "" {
		return false
	}
	// reloadActive: the workspace copy is not canonical, so once the terminal
	// patch lands the finalized session is reloaded, keeping busy, status and
	// message states from staying stuck on the streaming values.
	m.queueChatPersist("finalize chat stream", sessionID, true, func(session chatSessionSnapshot) (map[string]any, bool) {
		patch := map[string]any{
			"busy":           false,
			"assistantIndex": -1,
		}
		if terminal == "error" {
			patch["status"] = "error"
			if session.AssistantIndex >= 0 && session.AssistantIndex < len(session.Messages) {
				newMsgs := make([]map[string]string, len(session.Messages))
				for i, stored := range session.Messages {
					newMsgs[i] = map[string]string{"role": stored.role, "content": stored.content, "status": stored.status}
				}
				newMsgs[session.AssistantIndex]["content"] = newMsgs[session.AssistantIndex]["content"] + "\n[error: " + errorText + "]"
				newMsgs[session.AssistantIndex]["status"] = "error"
				patch["messages"] = newMsgs
			} else {
				newMsgs := make([]map[string]string, len(session.Messages)+1)
				for i, stored := range session.Messages {
					newMsgs[i] = map[string]string{"role": stored.role, "content": stored.content, "status": stored.status}
				}
				newMsgs[len(session.Messages)] = map[string]string{"role": "error", "content": errorText, "status": "error"}
				patch["messages"] = newMsgs
			}
		} else {
			patch["status"] = "idle"
			if terminal == "interrupted" {
				patch["status"] = "interrupted"
			}
			if session.AssistantIndex >= 0 && session.AssistantIndex < len(session.Messages) {
				newMsgs := make([]map[string]string, len(session.Messages))
				for i, stored := range session.Messages {
					newMsgs[i] = map[string]string{"role": stored.role, "content": stored.content, "status": stored.status}
				}
				newMsgs[session.AssistantIndex]["status"] = terminal
				patch["messages"] = newMsgs
			}
		}
		return patch, true
	})
	return true
}
