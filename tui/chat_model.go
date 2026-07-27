package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	chatStreamUIFlushInterval          = 50 * time.Millisecond
	chatStreamPersistenceFlushInterval = 750 * time.Millisecond
)

type chatSubmodel struct{}

func (chatSubmodel) Update(m Model, msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case chatCompletionMsg:
		return applyChatCompletionMsg(m, msg), nil, true
	case chatStreamStartMsg:
		return m, waitForChatStreamChunk(msg.sessionID, msg.requestID, msg.chunks), true
	case chatStreamChunkMsg:
		next, cmd := m.applyChatStreamChunk(msg)
		return next, cmd, true
	case chatStreamFlushMsg:
		next, cmd := m.applyChatStreamFlush(msg)
		return next, cmd, true
	default:
		return m, nil, false
	}
}

func (chatSubmodel) View(_ Model, content string) string {
	return content
}

func applyChatCompletionMsg(m Model, msg chatCompletionMsg) Model {
	if m.isCanceledChatRequest(msg.requestID) {
		return m
	}
	if msg.sessionID != "" && msg.sessionID != m.activeChatSessionID() {
		m.applyChatCompletionToStoredSession(msg)
		return m
	}
	m.chatWorkspace.state.busy = false
	m.clearChatRequestControl(msg.sessionID, msg.requestID)
	m.chatWorkspace.state.status = "idle"
	if msg.err != nil {
		m.chatWorkspace.state.status = "error"
		if m.chatWorkspace.state.assistantIndex < 0 {
			m.chatWorkspace.state.draft = fallback(m.chatWorkspace.state.pendingDraft, msg.prompt)
		}
		m.chatWorkspace.state.pendingDraft = ""
		m.notice = fmt.Sprintf("chat prompt failed: %v", msg.err)
		m.persistChatCompletion(msg)
		m.loadActiveChatSession()
		return m
	}
	m.chatWorkspace.state.pendingDraft = ""
	m.chatWorkspace.state.messages = append(m.chatWorkspace.state.messages, chatMessage{
		role:    "assistant",
		content: msg.response,
		status:  "final",
	})
	m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
	if m.chatWorkspace.state.scrollBox.Pinned {
		m.chatWorkspace.state.scrollBox.ScrollToBottom()
	}
	m.notice = "sent chat prompt through /v1/chat/completions"
	m.persistChatCompletion(msg)
	m.loadActiveChatSession()
	return m
}

func (m Model) applyChatStreamChunk(msg chatStreamChunkMsg) (Model, tea.Cmd) {
	if m.isCanceledChatRequest(msg.requestID) {
		return m, nil
	}
	if msg.sessionID != "" && msg.sessionID != m.activeChatSessionID() {
		cmd := m.applyStoredChatStreamChunk(msg)
		if msg.chunks == nil || msg.done || msg.err != nil {
			return m, cmd
		}
		return m, combineChatStreamCmds(waitForChatStreamChunk(msg.sessionID, msg.requestID, msg.chunks), cmd)
	}
	if msg.err != nil {
		terminal := "error"
		if msg.interrupted {
			terminal = "interrupted"
		}
		m.flushActiveChatStreamBuffer(msg.sessionID, msg.requestID, true)
		if !m.chatStreamReadyForTerminal(msg.sessionID, msg.requestID) {
			buffer := m.chatStreamBuffer(m.chatStreamSessionID(msg.sessionID), msg.requestID)
			buffer.terminalStatus = terminal
			buffer.terminalError = msg.err.Error()
			return m, m.scheduleChatStreamFlush(chatStreamPersistenceFlushInterval, msg.sessionID, msg.requestID)
		}
		m.persistChatStreamTerminal(m.chatStreamSessionID(msg.sessionID), terminal, msg.err.Error())
		m.clearChatRequestControl(msg.sessionID, msg.requestID)
		m.chatWorkspace.state.pendingDraft = ""
		m.notice = fmt.Sprintf("chat prompt failed: %v", msg.err)
		m.clearChatStreamBuffer(msg.sessionID, msg.requestID)
		return m, nil
	}
	if msg.done {
		m.flushActiveChatStreamBuffer(msg.sessionID, msg.requestID, true)
		if !m.chatStreamReadyForTerminal(msg.sessionID, msg.requestID) {
			m.chatStreamBuffer(m.chatStreamSessionID(msg.sessionID), msg.requestID).terminalStatus = "final"
			return m, m.scheduleChatStreamFlush(chatStreamPersistenceFlushInterval, msg.sessionID, msg.requestID)
		}
		m.persistChatStreamTerminal(m.chatStreamSessionID(msg.sessionID), "final", "")
		m.chatWorkspace.state.tokensPerSecond = 0
		m.clearChatRequestControl(msg.sessionID, msg.requestID)
		m.chatWorkspace.state.pendingDraft = ""
		m.notice = "sent chat prompt through /v1/chat/completions"
		m.clearChatStreamBuffer(msg.sessionID, msg.requestID)
		return m, nil
	}
	cmd := m.bufferActiveChatStreamChunk(msg)
	return m, combineChatStreamCmds(waitForNextChatStreamChunk(msg), cmd)
}

func (m Model) applyChatStreamFlush(msg chatStreamFlushMsg) (Model, tea.Cmd) {
	if m.isCanceledChatRequest(msg.requestID) {
		return m, nil
	}
	if msg.sessionID != "" && msg.sessionID != m.activeChatSessionID() {
		m.flushStoredChatStreamBuffer(msg.sessionID, msg.requestID, false)
		m.finishBufferedChatTerminal(msg.sessionID, msg.requestID)
		return m, nil
	}
	sessionID := m.chatStreamSessionID(msg.sessionID)
	m.flushActiveChatStreamBuffer(sessionID, msg.requestID, false)
	if m.finishBufferedChatTerminal(sessionID, msg.requestID) {
		return m, nil
	}
	return m, m.scheduleActiveChatPersistenceFlush(sessionID, msg.requestID)
}

func (m *Model) bufferActiveChatStreamChunk(msg chatStreamChunkMsg) tea.Cmd {
	if msg.content == "" && msg.thinking == "" {
		return nil
	}
	sessionID := m.chatStreamSessionID(msg.sessionID)
	buffer := m.chatStreamBuffer(sessionID, msg.requestID)
	buffer.pendingContent += msg.content
	buffer.pendingThinking += msg.thinking
	if msg.chunks == nil || buffer.lastUIFlush.IsZero() || !m.nowTime().Before(buffer.lastUIFlush.Add(chatStreamUIFlushInterval)) {
		m.flushActiveChatStreamBuffer(sessionID, msg.requestID, msg.chunks == nil)
		return m.scheduleActiveChatPersistenceFlush(sessionID, msg.requestID)
	}
	if buffer.uiFlushScheduled {
		return nil
	}
	buffer.uiFlushScheduled = true
	return m.scheduleChatStreamFlush(buffer.lastUIFlush.Add(chatStreamUIFlushInterval).Sub(m.nowTime()), sessionID, msg.requestID)
}

func (m *Model) flushActiveChatStreamBuffer(sessionID string, requestID uint64, forcePersist bool) bool {
	sessionID = m.chatStreamSessionID(sessionID)
	buffer, ok := m.chatWorkspace.state.streamBuffers[chatStreamBufferKey(sessionID, requestID)]
	if !ok {
		return false
	}
	content := buffer.pendingContent
	thinking := buffer.pendingThinking
	buffer.pendingContent = ""
	buffer.pendingThinking = ""
	buffer.uiFlushScheduled = false
	changed := content != "" || thinking != ""
	if changed {
		buffer.lastUIFlush = m.nowTime()
		buffer.unpersistedContent += content
		buffer.unpersistedThinking += thinking
	}
	if thinking != "" {
		m.chatWorkspace.state.thinkingText += thinking
	}
	if content != "" {
		m.chatWorkspace.state.status = "responding"
		if m.chatWorkspace.state.assistantIndex < 0 || m.chatWorkspace.state.assistantIndex >= len(m.chatWorkspace.state.messages) {
			m.chatWorkspace.state.messages = append(m.chatWorkspace.state.messages, chatMessage{role: "assistant", status: "partial"})
			m.chatWorkspace.state.assistantIndex = len(m.chatWorkspace.state.messages) - 1
		}
		m.chatWorkspace.state.messages[m.chatWorkspace.state.assistantIndex].status = "partial"
		m.chatWorkspace.state.messages[m.chatWorkspace.state.assistantIndex].content += content
		elapsed := m.nowTime().Sub(m.chatWorkspace.state.streamStarted).Seconds()
		if elapsed > 0 {
			m.chatWorkspace.state.tokensPerSecond = float64(len(strings.Fields(m.chatWorkspace.state.messages[m.chatWorkspace.state.assistantIndex].content))) / elapsed
		}
		m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
		if m.chatWorkspace.state.scrollBox.Pinned {
			m.chatWorkspace.state.scrollBox.ScrollToBottom()
		}
	}
	buffer.pendingPersistence = buffer.unpersistedContent != "" || buffer.unpersistedThinking != ""
	if buffer.pendingPersistence && (forcePersist || buffer.lastPersistenceFlush.IsZero() || !m.nowTime().Before(buffer.lastPersistenceFlush.Add(chatStreamPersistenceFlushInterval))) {
		if m.persistChatStreamDelta(sessionID, buffer.unpersistedContent, buffer.unpersistedThinking) {
			buffer.unpersistedContent = ""
			buffer.unpersistedThinking = ""
			buffer.pendingPersistence = false
			buffer.persistenceScheduled = false
			buffer.lastPersistenceFlush = m.nowTime()
			return true
		}
	}
	return changed
}

func (m *Model) scheduleActiveChatPersistenceFlush(sessionID string, requestID uint64) tea.Cmd {
	buffer, ok := m.chatWorkspace.state.streamBuffers[chatStreamBufferKey(m.chatStreamSessionID(sessionID), requestID)]
	if !ok || !buffer.pendingPersistence || buffer.persistenceScheduled {
		return nil
	}
	delay := chatStreamPersistenceFlushInterval
	if !buffer.lastPersistenceFlush.IsZero() {
		delay = buffer.lastPersistenceFlush.Add(chatStreamPersistenceFlushInterval).Sub(m.nowTime())
	}
	buffer.persistenceScheduled = true
	return m.scheduleChatStreamFlush(delay, sessionID, requestID)
}

func (m *Model) chatStreamBuffer(sessionID string, requestID uint64) *chatStreamBuffer {
	if m.chatWorkspace.state.streamBuffers == nil {
		m.chatWorkspace.state.streamBuffers = map[string]*chatStreamBuffer{}
	}
	key := chatStreamBufferKey(sessionID, requestID)
	buffer := m.chatWorkspace.state.streamBuffers[key]
	if buffer == nil {
		buffer = &chatStreamBuffer{}
		m.chatWorkspace.state.streamBuffers[key] = buffer
	}
	return buffer
}

func (m *Model) clearChatStreamBuffer(sessionID string, requestID uint64) {
	if m.chatWorkspace.state.streamBuffers == nil {
		return
	}
	delete(m.chatWorkspace.state.streamBuffers, chatStreamBufferKey(m.chatStreamSessionID(sessionID), requestID))
}

func chatStreamBufferKey(sessionID string, requestID uint64) string {
	return sessionID + ":" + strconv.FormatUint(requestID, 10)
}

func (m Model) chatStreamSessionID(sessionID string) string {
	return fallback(sessionID, m.activeChatSessionID())
}

func (m Model) chatStreamReadyForTerminal(sessionID string, requestID uint64) bool {
	buffer := m.chatWorkspace.state.streamBuffers[chatStreamBufferKey(m.chatStreamSessionID(sessionID), requestID)]
	return buffer == nil || buffer.pendingContent == "" && buffer.pendingThinking == "" && buffer.unpersistedContent == "" && buffer.unpersistedThinking == ""
}

func (m *Model) finishBufferedChatTerminal(sessionID string, requestID uint64) bool {
	buffer := m.chatWorkspace.state.streamBuffers[chatStreamBufferKey(m.chatStreamSessionID(sessionID), requestID)]
	if buffer == nil || buffer.terminalStatus == "" || !m.chatStreamReadyForTerminal(sessionID, requestID) {
		return false
	}
	if !m.persistChatStreamTerminal(m.chatStreamSessionID(sessionID), buffer.terminalStatus, buffer.terminalError) {
		return false
	}
	m.clearChatRequestControl(sessionID, requestID)
	m.clearChatStreamBuffer(sessionID, requestID)
	return true
}

func (m Model) nowTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func defaultChatStreamFlushScheduler(delay time.Duration, sessionID string, requestID uint64) tea.Cmd {
	if delay <= 0 {
		return func() tea.Msg {
			return chatStreamFlushMsg{sessionID: sessionID, requestID: requestID}
		}
	}
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return chatStreamFlushMsg{sessionID: sessionID, requestID: requestID}
	})
}

func (m Model) scheduleChatStreamFlush(delay time.Duration, sessionID string, requestID uint64) tea.Cmd {
	if m.streamFlushScheduler == nil {
		return defaultChatStreamFlushScheduler(delay, sessionID, requestID)
	}
	return m.streamFlushScheduler(delay, sessionID, requestID)
}

func waitForNextChatStreamChunk(msg chatStreamChunkMsg) tea.Cmd {
	if msg.chunks == nil {
		return nil
	}
	return waitForChatStreamChunk(msg.sessionID, msg.requestID, msg.chunks)
}

func combineChatStreamCmds(cmds ...tea.Cmd) tea.Cmd {
	filtered := make([]tea.Cmd, 0, len(cmds))
	for _, cmd := range cmds {
		if cmd != nil {
			filtered = append(filtered, cmd)
		}
	}
	switch len(filtered) {
	case 0:
		return nil
	case 1:
		return filtered[0]
	default:
		return tea.Batch(filtered...)
	}
}
