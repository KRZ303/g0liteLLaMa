package tui

import (
	"context"
	"fmt"
	"g0litellama/internal/store"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m Model) activeChatSessionID() string {
	if m.store == nil {
		return ""
	}
	return m.store.State().Chat.ActiveSessionID
}

func (m *Model) dispatchStoreAction(env store.ActionEnvelope, failureNotice string) bool {
	if m.store == nil {
		return false
	}
	if _, err := m.store.Dispatch(m.ctx, env); err != nil {
		m.notice = fmt.Sprintf("%s: %v", failureNotice, err)
		return false
	}
	return true
}

func (m *Model) ensureActiveChatSession() {
	if m.store == nil {
		return
	}
	state := m.store.State()
	if state.Chat.ActiveSessionID != "" {
		if session, ok := state.Chat.Sessions[state.Chat.ActiveSessionID]; ok && (session.Source == "" || session.Source == store.SourceTUI) {
			return
		}
	}
	sessions := localChatSessions(state.Chat.Sessions)
	if len(sessions) > 0 {
		m.dispatchStoreAction(store.ActionEnvelope{
			Type:    store.ActionTypeSelectChatSession,
			Source:  store.SourceTUI,
			Payload: store.MustPayload(store.SelectChatSessionPayload{ID: sessions[0].ID}),
		}, "select chat session failed")
		return
	}
	m.dispatchStoreAction(store.ActionEnvelope{
		Type:    store.ActionTypeNewChatSession,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.NewChatSessionPayload{Label: "Chat 1"}),
	}, "create chat session failed")
}

func (m *Model) createChatSession() {
	if m.activeChatSessionID() != "" && !m.saveActiveChatSession() {
		return
	}
	if m.store == nil {
		m.chatWorkspace.state.draft = ""
		m.chatWorkspace.state.runnerID = ""
		m.chatWorkspace.state.messages = nil
		m.chatWorkspace.state.thinkingText = ""
		m.chatWorkspace.state.showThinking = false
		m.chatWorkspace.state.scrollBox = ScrollBox{Pinned: true}
		return
	}
	if !m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeNewChatSession,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.NewChatSessionPayload{
			Label:    fmt.Sprintf("Chat %d", len(localChatSessions(m.store.State().Chat.Sessions))+1),
			Thinking: m.chatWorkspace.state.thinking,
		}),
	}, "create chat session failed") {
		return
	}
	m.loadActiveChatSession()
}

func (m *Model) closeActiveChatSession() {
	m.closeChatSession(m.activeChatSessionID())
}

func (m *Model) closeChatSession(id string) {
	if id == "" || m.store == nil {
		m.chatWorkspace.state.draft = ""
		m.chatWorkspace.state.runnerID = ""
		m.chatWorkspace.state.messages = nil
		m.chatWorkspace.state.thinkingText = ""
		m.chatWorkspace.state.showThinking = false
		m.chatWorkspace.state.scrollBox = ScrollBox{Pinned: true}
		return
	}
	if !m.dispatchStoreAction(store.ActionEnvelope{
		Type:    store.ActionTypeCloseChatSession,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.CloseChatSessionPayload{ID: id}),
	}, "close chat session failed") {
		return
	}
	m.loadActiveChatSession()
}

func (m *Model) selectChatSession(id string) {
	if m.store == nil || id == "" {
		return
	}
	if m.activeChatSessionID() != "" && !m.saveActiveChatSession() {
		return
	}
	if !m.dispatchStoreAction(store.ActionEnvelope{
		Type:    store.ActionTypeSelectChatSession,
		Source:  store.SourceTUI,
		Payload: store.MustPayload(store.SelectChatSessionPayload{ID: id}),
	}, "select chat session failed") {
		return
	}
	m.loadActiveChatSession()
}

func (m *Model) selectRelativeChatSession(delta int) {
	if m.store == nil {
		return
	}
	sessions := localChatSessions(m.store.State().Chat.Sessions)
	if len(sessions) == 0 {
		return
	}
	activeID := m.activeChatSessionID()
	index := 0
	for i, session := range sessions {
		if session.ID == activeID {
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

func (m *Model) loadActiveChatSession() {
	if m.store == nil {
		return
	}
	state := m.store.State()
	session, ok := state.Chat.Sessions[state.Chat.ActiveSessionID]
	if !ok {
		return
	}
	m.chatWorkspace.state.draft = session.Draft
	m.chatWorkspace.state.runnerID = session.RunnerID
	m.chatWorkspace.state.thinking = session.Thinking
	m.chatWorkspace.state.thinkingText = session.ThinkingText
	m.chatWorkspace.state.showThinking = session.ShowThinking
	m.chatWorkspace.state.messages = chatMessagesFromStore(session.Messages)
	m.chatWorkspace.state.busy = session.Busy
	m.chatWorkspace.state.status = strOrDefault(session.Status, "idle")
	m.chatWorkspace.state.assistantIndex = session.AssistantIndex
	m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
	m.chatWorkspace.state.scrollBox.Offset = session.ScrollOffset
	m.chatWorkspace.state.scrollBox.Pinned = session.ScrollPinned
	m.chatWorkspace.state.scrollBox.ClampOffset()
	m.loadActiveChatRequestControl(session)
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

type chatMutationSnapshot struct {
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
	showThinking     bool
	thinkingText     string
	temperature      string
	topP             string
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
		showThinking:     m.chatWorkspace.state.showThinking,
		thinkingText:     m.chatWorkspace.state.thinkingText,
		temperature:      m.chatWorkspace.state.temperature,
		topP:             m.chatWorkspace.state.topP,
		maxTokens:        m.chatWorkspace.state.maxTokens,
		stream:           m.chatWorkspace.state.stream,
		scrollBox:        m.chatWorkspace.state.scrollBox,
	}
}

func (m *Model) restoreChatMutationSnapshot(snapshot chatMutationSnapshot) {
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
	m.chatWorkspace.state.showThinking = snapshot.showThinking
	m.chatWorkspace.state.thinkingText = snapshot.thinkingText
	m.chatWorkspace.state.temperature = snapshot.temperature
	m.chatWorkspace.state.topP = snapshot.topP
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

func (m *Model) saveChatSession(id string) bool {
	if m.store == nil || id == "" {
		return false
	}
	return m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeUpdateChatSession,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.UpdateChatSessionPayload{
			ID:             id,
			RunnerID:       strings.TrimSpace(m.chatWorkspace.state.runnerID),
			Messages:       chatMessagesToStore(m.chatWorkspace.state.messages),
			Draft:          m.chatWorkspace.state.draft,
			Thinking:       m.chatWorkspace.state.thinking,
			ThinkingText:   m.chatWorkspace.state.thinkingText,
			ShowThinking:   m.chatWorkspace.state.showThinking,
			ScrollOffset:   m.chatWorkspace.state.scrollBox.Offset,
			ScrollPinned:   m.chatWorkspace.state.scrollBox.Pinned,
			Busy:           m.chatWorkspace.state.busy,
			Status:         m.chatWorkspace.state.status,
			AssistantIndex: m.chatWorkspace.state.assistantIndex,
		}),
	}, "save chat session failed")
}

func (m *Model) loadActiveChatRequestControl(session store.ChatSession) {
	control, ok := m.chatWorkspace.state.requestControls[session.ID]
	if !ok || !session.Busy || control.requestID == 0 {
		if !session.Busy && m.chatWorkspace.state.requestControls != nil {
			delete(m.chatWorkspace.state.requestControls, session.ID)
		}
		m.chatWorkspace.state.activeRequestID = 0
		m.chatWorkspace.state.cancel = nil
		return
	}
	m.chatWorkspace.state.activeRequestID = control.requestID
	m.chatWorkspace.state.cancel = control.cancel
}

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

func sortedChatSessions(sessions map[string]store.ChatSession) []store.ChatSession {
	out := make([]store.ChatSession, 0, len(sessions))
	for _, session := range sessions {
		out = append(out, session)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func localChatSessions(sessions map[string]store.ChatSession) []store.ChatSession {
	all := sortedChatSessions(sessions)
	out := make([]store.ChatSession, 0, len(all))
	for _, session := range all {
		if session.Source == "" || session.Source == store.SourceTUI {
			out = append(out, session)
		}
	}
	return out
}

func chatMessagesToStore(messages []chatMessage) []store.ChatMessage {
	if len(messages) == 0 {
		return nil
	}
	out := make([]store.ChatMessage, 0, len(messages))
	for _, message := range messages {
		out = append(out, store.ChatMessage{Role: message.role, Content: message.content})
	}
	return out
}

func chatMessagesFromStore(messages []store.ChatMessage) []chatMessage {
	if len(messages) == 0 {
		return nil
	}
	out := make([]chatMessage, 0, len(messages))
	for _, message := range messages {
		out = append(out, chatMessage{role: message.Role, content: message.Content})
	}
	return out
}

func (m *Model) applyChatCompletionToStoredSession(msg chatCompletionMsg) {
	if m.store == nil || msg.sessionID == "" {
		return
	}
	defer m.clearChatRequestControl(msg.sessionID, msg.requestID)
	session, ok := m.store.State().Chat.Sessions[msg.sessionID]
	if !ok {
		return
	}
	session.Busy = false
	session.Status = "idle"
	if msg.err != nil {
		session.Status = "error"
		if session.AssistantIndex < 0 {
			session.Draft = fallback(session.Draft, msg.prompt)
		}
	} else {
		session.Messages = append(session.Messages, store.ChatMessage{Role: "assistant", Content: msg.response})
		session.Draft = ""
	}
	session.AssistantIndex = -1
	m.saveStoredChatSession(session)
}

func (m *Model) applyStoredChatStreamChunk(msg chatStreamChunkMsg) tea.Cmd {
	if m.store == nil || msg.sessionID == "" {
		return nil
	}
	session, ok := m.store.State().Chat.Sessions[msg.sessionID]
	if !ok {
		return nil
	}
	switch {
	case msg.err != nil:
		m.flushStoredChatStreamBuffer(msg.sessionID, msg.requestID, true)
		session = m.store.State().Chat.Sessions[msg.sessionID]
		session.Busy = false
		session.Status = "error"
		if session.AssistantIndex >= 0 && session.AssistantIndex < len(session.Messages) {
			session.Messages[session.AssistantIndex].Content += "\n[error: " + msg.err.Error() + "]"
		} else {
			session.Messages = append(session.Messages, store.ChatMessage{Role: "error", Content: msg.err.Error()})
		}
		session.AssistantIndex = -1
		m.clearChatStreamBuffer(msg.sessionID, msg.requestID)
		m.clearChatRequestControl(msg.sessionID, msg.requestID)
	case msg.done:
		m.flushStoredChatStreamBuffer(msg.sessionID, msg.requestID, true)
		session = m.store.State().Chat.Sessions[msg.sessionID]
		session.Busy = false
		session.Status = "idle"
		session.AssistantIndex = -1
		m.clearChatStreamBuffer(msg.sessionID, msg.requestID)
		m.clearChatRequestControl(msg.sessionID, msg.requestID)
	case msg.content != "":
		return m.bufferStoredChatStreamChunk(msg)
	case msg.thinking != "":
		return m.bufferStoredChatStreamChunk(msg)
	default:
		return nil
	}
	m.saveStoredChatSession(session)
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
	if m.store == nil || sessionID == "" {
		return false
	}
	buffer, ok := m.chatWorkspace.state.streamBuffers[chatStreamBufferKey(sessionID, requestID)]
	if !ok || (buffer.pendingContent == "" && buffer.pendingThinking == "") {
		if ok {
			buffer.persistenceScheduled = false
		}
		return false
	}
	session, ok := m.store.State().Chat.Sessions[sessionID]
	if !ok {
		return false
	}
	if buffer.pendingThinking != "" {
		session.ThinkingText += buffer.pendingThinking
	}
	if buffer.pendingContent != "" {
		session.Status = "responding"
		session.Busy = true
		if session.AssistantIndex < 0 || session.AssistantIndex >= len(session.Messages) {
			session.Messages = append(session.Messages, store.ChatMessage{Role: "assistant"})
			session.AssistantIndex = len(session.Messages) - 1
		}
		session.Messages[session.AssistantIndex].Content += buffer.pendingContent
	}
	buffer.pendingContent = ""
	buffer.pendingThinking = ""
	buffer.persistenceScheduled = false
	if forcePersist || buffer.lastPersistenceFlush.IsZero() || !m.nowTime().Before(buffer.lastPersistenceFlush.Add(chatStreamPersistenceFlushInterval)) {
		m.saveStoredChatSession(session)
		buffer.lastPersistenceFlush = m.nowTime()
		return true
	}
	return false
}

func (m *Model) saveStoredChatSession(session store.ChatSession) {
	if m.store == nil || session.ID == "" {
		return
	}
	m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeUpdateChatSession,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.UpdateChatSessionPayload{
			ID:             session.ID,
			RunnerID:       session.RunnerID,
			Messages:       session.Messages,
			Draft:          session.Draft,
			Thinking:       session.Thinking,
			ThinkingText:   session.ThinkingText,
			ShowThinking:   session.ShowThinking,
			ScrollOffset:   session.ScrollOffset,
			ScrollPinned:   session.ScrollPinned,
			Busy:           session.Busy,
			Status:         session.Status,
			AssistantIndex: session.AssistantIndex,
		}),
	}, "save chat session failed")
}
