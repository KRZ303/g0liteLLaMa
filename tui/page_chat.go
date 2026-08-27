package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m Model) updateChatMouse(x int, y int) (tea.Model, tea.Cmd) {
	if m.chatSettingsPopupOpen() {
		if hit, ok := m.buttonHitAt(x, y); ok && isChatSettingsPopupAction(hit.action) {
			next, cmd, _ := m.pressAndHandleButtonHit(hit)
			return next, cmd
		}
		if m.chatSettingsPopupContains(x, y) {
			return m, nil
		}
		m.closeChatSettingsPopup()
		return m, nil
	}
	// Check scrollbar click first.
	if m.handleChatScrollbarClick(x, y) {
		return m, nil
	}
	if hit, ok := m.buttonHitAt(x, y); ok {
		next, cmd, _ := m.pressAndHandleButtonHit(hit)
		return next, cmd
	}
	m.chatWorkspace.state.settingsDropdown = ""
	m.chatWorkspace.state.settingsOpen = false
	m.chatWorkspace.state.targetDropdown = false
	m.chatWorkspace.state.commandPopup = false
	m.chatWorkspace.state.customField = ""
	m.chatWorkspace.state.customValue = ""
	return m, nil
}

// handleChatScrollbarClick computes the scrollbar position and scrolls the
// chat ScrollBox to the row corresponding to the click position.
func (m *Model) handleChatScrollbarClick(x, y int) bool {
	if m.activeTabID() != "chat" {
		return false
	}
	component := m.chatComponentLayout()
	if component.Hit(y, x) != "chat-scrollbar" {
		return false
	}

	m.chatWorkspace.state.scrollBox.ViewLines = component.TranscriptBounds().Rows
	m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())

	boxRow := y - component.TranscriptBounds().Row
	if boxRow < 0 || boxRow >= m.chatWorkspace.state.scrollBox.ViewLines {
		return false
	}

	// Arrow clicks: top row ▲ scrolls up 1, bottom row ▼ scrolls down 1.
	if boxRow == 0 {
		m.chatWorkspace.state.scrollBox.ScrollUp(1)
		return true
	}
	if boxRow == m.chatWorkspace.state.scrollBox.ViewLines-1 {
		m.chatWorkspace.state.scrollBox.ScrollDown(1)
		return true
	}

	// Track click: jump to exact proportional position.
	total := len(m.chatWorkspace.state.scrollBox.Lines)
	if total <= m.chatWorkspace.state.scrollBox.ViewLines {
		return true
	}
	maxOff := total - m.chatWorkspace.state.scrollBox.ViewLines
	// Track area excludes the first and last row (arrows).
	trackRows := m.chatWorkspace.state.scrollBox.ViewLines - 2
	trackRow := boxRow - 1
	if trackRows > 0 {
		m.chatWorkspace.state.scrollBox.Pinned = false
		m.chatWorkspace.state.scrollBox.Offset = trackRow * maxOff / trackRows
		m.chatWorkspace.state.scrollBox.ClampOffset()
	}
	return true
}

func (m Model) updateChatKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch msg.String() {
	case "ctrl+n":
		next, cmd := m.runChatCommand("/new")
		return next, cmd
	case "ctrl+w":
		m.closeActiveChatSession()
		return m, nil
	case "ctrl+right":
		m.selectRelativeChatSession(1)
		return m, nil
	case "ctrl+left":
		m.selectRelativeChatSession(-1)
		return m, nil
	}
	if m.chatWorkspace.state.customField != "" {
		switch msg.Key().Code {
		case tea.KeyEsc:
			m.chatWorkspace.state.customField = ""
			m.chatWorkspace.state.customValue = ""
			m.chatWorkspace.state.settingsDropdown = ""
			return m, nil
		case tea.KeyEnter:
			if m.applyChatCustomValue() {
				m.chatWorkspace.state.customField = ""
				m.chatWorkspace.state.customValue = ""
				m.chatWorkspace.state.settingsDropdown = ""
			}
			return m, nil
		case tea.KeyBackspace:
			if len(m.chatWorkspace.state.customValue) > 0 {
				m.chatWorkspace.state.customValue = dropLastRune(m.chatWorkspace.state.customValue)
			}
			return m, nil
		}
		if msg.String() == "ctrl+h" {
			if len(m.chatWorkspace.state.customValue) > 0 {
				m.chatWorkspace.state.customValue = dropLastRune(m.chatWorkspace.state.customValue)
			}
			return m, nil
		}
		if msg.Key().Text != "" && isChatNumericInput(msg.Key().Text) {
			m.chatWorkspace.state.customValue += msg.Key().Text
		}
		return m, nil
	}
	if m.chatWorkspace.state.systemEditing {
		switch msg.Key().Code {
		case tea.KeyEsc:
			m.chatWorkspace.state.systemEditing = false
			m.chatWorkspace.state.systemField.Blur()
			return m, nil
		case tea.KeyEnter:
			if msg.Key().Mod&tea.ModShift == 0 {
				m.chatWorkspace.state.systemEditing = false
				m.chatWorkspace.state.systemField.Blur()
				m.chatWorkspace.state.settingsDropdown = ""
				return m, nil
			}
		}
		var cmd tea.Cmd
		m.chatWorkspace.state.systemField, cmd = m.chatWorkspace.state.systemField.Update(msg)
		return m, cmd
	}
	if m.handleChatSettingsKey(msg) {
		return m, nil
	}
	switch msg.Key().Code {
	case tea.KeyEsc:
		if m.chatWorkspace.state.commandPopup || m.chatWorkspace.state.targetDropdown || m.chatWorkspace.state.settingsOpen || m.chatWorkspace.state.settingsDropdown != "" {
			m.chatWorkspace.state.commandPopup = false
			m.chatWorkspace.state.targetDropdown = false
			m.chatWorkspace.state.settingsOpen = false
			m.chatWorkspace.state.settingsDropdown = ""
			return m, nil
		}
		return m, nil
	case tea.KeyPgUp:
		pageSize := m.chatScrollViewLines()
		m.chatWorkspace.state.scrollBox.ViewLines = pageSize
		m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
		m.chatWorkspace.state.scrollBox.ScrollUp(pageSize)
		return m, nil
	case tea.KeyUp:
		m.chatWorkspace.state.scrollBox.ViewLines = m.chatScrollViewLines()
		m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
		m.chatWorkspace.state.scrollBox.ScrollUp(1)
		return m, nil
	case tea.KeyPgDown:
		pageSize := m.chatScrollViewLines()
		m.chatWorkspace.state.scrollBox.ViewLines = pageSize
		m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
		m.chatWorkspace.state.scrollBox.ScrollDown(pageSize)
		return m, nil
	case tea.KeyDown:
		m.chatWorkspace.state.scrollBox.ViewLines = m.chatScrollViewLines()
		m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
		m.chatWorkspace.state.scrollBox.ScrollDown(1)
		return m, nil
	}
	if msg.String() == "ctrl+h" {
		if len(m.chatWorkspace.state.draft) > 0 {
			m.chatWorkspace.state.draft = dropLastRune(m.chatWorkspace.state.draft)
		}
		return m, nil
	}
	switch msg.Key().Code {
	case tea.KeyBackspace:
		if len(m.chatWorkspace.state.draft) > 0 {
			m.chatWorkspace.state.draft = dropLastRune(m.chatWorkspace.state.draft)
		}
		m.chatWorkspace.state.commandPopup = strings.HasPrefix(m.chatWorkspace.state.draft, "/")
		return m, nil
	case tea.KeyEnter:
		if msg.Key().Mod&tea.ModShift != 0 {
			m.chatWorkspace.state.draft += "\n"
			return m, nil
		}
		if m.chatWorkspace.state.commandPopup {
			if command := m.selectedChatCommand(); command != "" {
				return m.runChatCommand(command)
			}
			return m, nil
		}
		return m.submitChatPrompt()
	default:
		if msg.Key().Text == "" {
			return m, nil
		}
		if m.chatWorkspace.state.settingsDropdown != "" {
			return m, nil
		}
		m.chatWorkspace.state.draft += msg.Key().Text
		m.chatWorkspace.state.commandPopup = strings.HasPrefix(m.chatWorkspace.state.draft, "/")
		return m, nil
	}
}

func (m *Model) handleChatSettingsKey(msg tea.KeyPressMsg) bool {
	if !m.chatWorkspace.state.settingsOpen {
		return false
	}
	if msg.Key().Code != tea.KeyUp && msg.Key().Code != tea.KeyDown && msg.Key().Code != tea.KeyTab && msg.Key().Code != tea.KeyEnter {
		return false
	}
	if m.chatWorkspace.state.settingsDropdown != "" {
		options := m.chatDropdownOptions()
		if len(options) == 0 {
			return true
		}
		switch msg.Key().Code {
		case tea.KeyUp:
			m.chatWorkspace.state.dropdownIndex = (m.chatWorkspace.state.dropdownIndex - 1 + len(options)) % len(options)
		case tea.KeyDown, tea.KeyTab:
			m.chatWorkspace.state.dropdownIndex = (m.chatWorkspace.state.dropdownIndex + 1) % len(options)
		case tea.KeyEnter:
			m.applyChatDropdownOption(options[clampInt(m.chatWorkspace.state.dropdownIndex, 0, len(options)-1)].value)
		}
		return true
	}
	settings := m.chatSettingsSpecs()
	if len(settings) == 0 {
		return true
	}
	switch msg.Key().Code {
	case tea.KeyUp:
		m.chatWorkspace.state.settingsIndex = (m.chatWorkspace.state.settingsIndex - 1 + len(settings)) % len(settings)
	case tea.KeyDown, tea.KeyTab:
		m.chatWorkspace.state.settingsIndex = (m.chatWorkspace.state.settingsIndex + 1) % len(settings)
	case tea.KeyEnter:
		setting := settings[clampInt(m.chatWorkspace.state.settingsIndex, 0, len(settings)-1)]
		switch setting.action {
		case "chat-setting":
			m.openChatSetting(setting.payload, m.chatWorkspace.state.popupRow, m.chatWorkspace.state.popupColumn)
		case "chat-show-thinking":
			m.toggleChatThinkingPane()
		case "chat-settings-close":
			m.closeChatSettingsPopup()
		}
	}
	return true
}

func (m *Model) cycleChatTarget(delta int) {
	roles := []string{"main", "embedding", "reranking"}
	current := 0
	for index, role := range roles {
		if role == m.chatTarget() {
			current = index
			break
		}
	}
	next := (current + delta + len(roles)) % len(roles)
	m.chatWorkspace.state.targetRole = roles[next]
	m.chatWorkspace.state.targetDropdown = false
}

func (m *Model) selectChatTargetByKey(value string) bool {
	targets := map[string]string{
		"1": "main",
		"m": "main",
		"2": "embedding",
		"e": "embedding",
		"3": "reranking",
		"r": "reranking",
	}
	role, ok := targets[strings.ToLower(value)]
	if !ok {
		return false
	}
	m.chatWorkspace.state.targetRole = role
	m.chatWorkspace.state.targetDropdown = false
	return true
}

func (m Model) chatStatusLine() string {
	route := runnerRoleRoute(m.chatTarget())
	modelID := "not configured"
	if runner, ok := m.selectedChatRunner(); ok {
		modelID = fallback(runner.ModelID, runner.ID) + " " + runner.ID
	}
	return fmt.Sprintf("%s | %s | %s %s | %s", route, m.chatVisibleStatus(), m.chatThroughputText(), m.renderActionButton("Settings", "chat-settings", "", m.chatWorkspace.state.settingsOpen), modelID)
}

func (m Model) chatSessionTabsView() string {
	m.refreshChatSnapshot()
	sessions := m.localChatSessionsSnapshot()

	parts := []string{"Sessions:"}
	for index, session := range sessions {
		parts = append(parts, m.chatSessionTabText(session, index))
	}
	parts = append(parts, m.renderActionButton("+", "chat-new", "", false))
	line := strings.Join(parts, " ")
	if m.width > 0 && lipgloss.Width(line) > m.width {
		line = truncateToWidth(line, m.width)
	}
	return line
}

func (m Model) chatSessionTabLabel(session chatSessionSnapshot, index int) string {
	label := strings.TrimSpace(session.Label)
	if label == "" {
		label = fmt.Sprintf("Chat %d", index+1)
	}
	label += " X"
	if session.ID == m.activeChatSessionID() {
		return "[" + label + "]"
	}
	return label
}

func (m Model) chatSessionTabText(session chatSessionSnapshot, index int) string {
	label := m.chatSessionTabLabel(session, index)
	return m.renderActionButton(label, "chat-session", session.ID, session.ID == m.activeChatSessionID())
}

func (m Model) chatTranscriptWindowSize(top string, composer string) int {
	if m.height <= 0 {
		return 8
	}
	available := m.chatBodyTargetHeight()
	rows := available - viewLineCount(top) - viewLineCount(composer) - 2
	return maxInt(1, rows)
}

func (m Model) chatBodyTargetHeight() int {
	if m.managedScreen {
		return m.chatManagedBodyHeight(m.managedTopView(), m.footerView())
	}
	prefix := viewLineCount(m.headerView()) + 2
	return maxInt(0, m.height-prefix-viewLineCount(m.footerView()))
}

func (m Model) chatManagedBodyHeight(top string, footer string) int {
	bodyHeight := m.height - viewLineCount(top) - viewLineCount(footer) - 1
	if bodyHeight < 0 {
		return 0
	}
	return bodyHeight
}

func (m Model) chatRunnerLines() []string {
	runner, ok := m.selectedChatRunner()
	if !ok {
		return []string{
			"Target " + strings.Join(m.chatTargetTokens(), " "),
			"Selected runner: none",
			"Create or start a " + m.chatTarget() + " runner from Launch Wizard.",
			tabStyle.Render(formatKV("Thinking", boolOnOff(m.chatWorkspace.state.thinking)) + "    Settings [?]"),
		}
	}

	return []string{
		"Target " + strings.Join(m.chatTargetTokens(), " "),
		formatKV("Selected runner", runner.ID),
		formatKV("Route", runnerRoleRoute(runner.Role)),
		formatKV("Model", fallback(runner.ModelID, "not configured")),
		tabStyle.Render(formatKV("Thinking", boolOnOff(m.chatWorkspace.state.thinking)) + "    Settings [?]"),
	}
}

func (m Model) chatTargetTokens() []string {
	roles := []string{"main", "embedding", "reranking"}
	tokens := make([]string, 0, len(roles))
	for _, role := range roles {
		tokens = append(tokens, selectedToken(role, role == m.chatTarget()))
	}
	return tokens
}

func (m Model) chatTargetLines() []string {
	lines := make([]string, 0, 3)
	for index, role := range []string{"main", "embedding", "reranking"} {
		marker := " "
		if role == m.chatTarget() {
			marker = "●"
		}
		lines = append(lines, fmt.Sprintf("%s %d %s", marker, index+1, role))
	}
	return lines
}

func (m Model) chatComposerTitle() string {
	return "Input"
}

func (m Model) chatComposerLines() []string {
	value := m.chatWorkspace.state.draft
	mode := "normal"
	if m.chatWorkspace.state.systemEditing {
		value = m.chatWorkspace.state.systemField.Value()
		mode = "system prompt"
	}
	state := "ready"
	if m.chatWorkspace.state.busy {
		state = "waiting for response"
	}
	if value == "" {
		value = "(empty)"
	}
	return []string{
		formatKV("Mode", mode),
		formatKV("Text", value),
		formatKV("State", state),
		"@ toggles system/input; Enter sends or saves system.",
	}
}

func (m Model) chatMessageLines() []string {
	if len(m.chatWorkspace.state.messages) == 0 {
		return nil
	}

	fullWidth := panelBodyWidth(m.width) - 1 // content before scrollbar
	lines := make([]string, 0, len(m.chatWorkspace.state.messages))
	for _, message := range m.chatWorkspace.state.messages {
		for _, line := range wrapRenderedText(message.content, maxInt(1, fullWidth-2)) {
			var rendered string
			switch message.role {
			case "user":
				rendered = lipgloss.NewStyle().Foreground(lipgloss.Color(win98ActiveTitleText)).Background(lipgloss.Color(win98ActiveTitle)).Padding(0, 1).Render(line)
				// Right-align user messages: prepend styled spaces.
				cw := lipgloss.Width(rendered)
				if cw < fullWidth {
					pad := lipgloss.NewStyle().Background(lipgloss.Color(win98ActiveTitle)).Render(strings.Repeat(" ", fullWidth-cw))
					rendered = pad + rendered
				}
			case "assistant":
				rendered = lipgloss.NewStyle().Foreground(lipgloss.Color(win98WindowText)).Background(lipgloss.Color(win98ButtonFace)).Padding(0, 1).Render(line)
				// Fill remaining width with styled spaces matching bg.
				cw := lipgloss.Width(rendered)
				if cw < fullWidth {
					pad := lipgloss.NewStyle().Background(lipgloss.Color(win98ButtonFace)).Render(strings.Repeat(" ", fullWidth-cw))
					rendered += pad
				}
			case "error":
				rendered = lipgloss.NewStyle().Foreground(lipgloss.Color(win98ActiveTitleText)).Background(lipgloss.Color(win98Error)).Padding(0, 1).Render(line)
				cw := lipgloss.Width(rendered)
				if cw < fullWidth {
					pad := lipgloss.NewStyle().Background(lipgloss.Color(win98Error)).Render(strings.Repeat(" ", fullWidth-cw))
					rendered += pad
				}
			default:
				rendered = lipgloss.NewStyle().Foreground(lipgloss.Color(win98WindowText)).Render(line)
			}
			lines = append(lines, clipRenderedLine(rendered, fullWidth))
		}
	}
	return lines
}

func (m Model) chatParityLines() []string {
	lines := []string{
		"TUI Enter -> POST " + m.chatEndpoint,
		"/v1/chat/completions -> main route",
		"/v1/embeddings -> embedding route",
		"/v1/rerank -> reranking route",
	}
	if runner, ok := m.selectedChatRunner(); ok {
		lines = append(
			lines,
			"Selected runner: "+runner.ID,
			"Route: "+m.chatTarget()+" -> "+runner.ID,
		)
	}
	return lines
}

func (m Model) chatSettingsLines() []string {
	settings := m.chatSettingsSpecs()
	lines := make([]string, 0, len(settings))
	for index, setting := range settings {
		lines = append(lines, m.renderActionButton(setting.label, setting.action, setting.payload, index == m.chatWorkspace.state.settingsIndex && m.chatWorkspace.state.settingsDropdown == ""))
	}
	return lines
}

func (m Model) chatSettingsSpecs() []actionButtonHitSpec {
	systemPrompt := strings.TrimSpace(m.chatWorkspace.state.systemField.Value())
	if systemPrompt == "" {
		systemPrompt = "empty"
	} else if len(systemPrompt) > 80 {
		systemPrompt = systemPrompt[:77] + "..."
	}
	settings := []actionButtonHitSpec{
		{label: "Target: " + m.chatTarget(), action: "chat-setting", payload: "target"},
		{label: "System: " + systemPrompt, action: "chat-setting", payload: "system"},
		{label: "Temperature: " + m.chatWorkspace.state.temperature, action: "chat-setting", payload: "temperature"},
		{label: "Top P: " + m.chatWorkspace.state.topP, action: "chat-setting", payload: "top-p"},
		{label: "Top K: " + m.chatWorkspace.state.topK, action: "chat-setting", payload: "top-k"},
		{label: "Seed: " + m.chatWorkspace.state.seed, action: "chat-setting", payload: "seed"},
		{label: "Max Tokens: " + m.chatWorkspace.state.maxTokens, action: "chat-setting", payload: "max-tokens"},
		{label: "Stream: " + boolOnOff(m.chatWorkspace.state.stream), action: "chat-setting", payload: "stream"},
		{label: m.chatThinkingActionLabel(), action: "chat-show-thinking"},
		{label: "Close", action: "chat-settings-close"},
	}
	if m.chatUsesLiteRT() {
		return append([]actionButtonHitSpec{{label: "Reasoning Effort: " + fallback(m.chatWorkspace.state.reasoningEffort, "default"), action: "chat-setting", payload: "reasoning-effort"}}, settings...)
	}
	return append([]actionButtonHitSpec{{label: "Thinking: " + boolOnOff(m.chatWorkspace.state.thinking), action: "chat-setting", payload: "thinking"}}, settings...)
}

func (m Model) chatUsesLiteRT() bool {
	runner, ok := m.selectedChatRunner()
	return ok && strings.EqualFold(runner.Runtime, "litert")
}

func (m Model) chatThinkingActionLabel() string {
	if m.chatWorkspace.state.showThinking {
		return "Hide Thinking"
	}
	return "Show Thinking"
}

func (m *Model) toggleChatThinkingPane() {
	m.commitActiveChatMutation(func(next *Model) {
		next.chatWorkspace.state.showThinking = !next.chatWorkspace.state.showThinking
	})
}

func (m Model) chatMessagesBoxView(rows int) string {
	box := m.chatWorkspace.state.scrollBox
	box.ViewLines = maxInt(1, rows)
	box.ContentBg = win98ButtonFace
	box.SetLines(m.chatMessageLines())
	if len(box.Lines) == 0 {
		empty := []string{mutedStyle.Render("No messages yet.")}
		for len(empty) < rows {
			empty = append(empty, "")
		}
		return renderBox(empty, win98ButtonShadow, m.width)
	}
	// Build a box where the scrollbar sits flush against the right border.
	// Line: │ <content> \x1b[48;5;24m<scrollbar2>\x1b[0m│
	// (left border + 1 space + content + 2-char scrollbar + right border)
	boxW := panelInnerWidth(m.width)        // total box width incl borders
	contentW := panelBodyWidth(m.width) - 1 // text before scrollbar = m.width - 9
	scrollContent := box.View(contentW)
	lines := strings.Split(scrollContent, "\n")

	borderStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(win98WindowText))
	topBorder := borderStyle.Render("┌" + strings.Repeat("─", maxInt(0, boxW-2)) + "┐")
	bottomBorder := borderStyle.Render("└" + strings.Repeat("─", maxInt(0, boxW-2)) + "┘")
	bodyBG := lipgloss.NewStyle().Background(lipgloss.Color(win98ButtonFace))

	var body strings.Builder
	for _, line := range lines {
		body.WriteString(borderStyle.Render("│"))
		body.WriteString(bodyBG.Render(" "))
		body.WriteString(line)
		body.WriteString(borderStyle.Render("│"))
		body.WriteString("\n")
	}

	return topBorder + "\n" + strings.TrimRight(body.String(), "\n") + "\n" + bottomBorder
}

func (m Model) chatThinkingBoxView(rows int) string {
	width := maxInt(1, panelBodyWidth(m.width)-3)
	lines := wrapRenderedText(strings.TrimSpace(m.chatWorkspace.state.thinkingText), width)
	if len(lines) == 0 || (len(lines) == 1 && strings.TrimSpace(lines[0]) == "") {
		lines = []string{mutedStyle.Render("No thinking yet.")}
	}
	box := ScrollBox{ViewLines: maxInt(1, rows), Pinned: true, ContentBg: win98ButtonFace}
	box.SetLines(lines)
	box.ScrollToBottom()
	return renderBox(append([]string{"Thinking stream"}, strings.Split(box.View(width), "\n")...), "243", m.width)
}

func (m Model) chatInputBoxView() string {
	placeholder := "Ready. Input your prompt"
	if m.chatWorkspace.state.busy {
		placeholder = "Wait..."
	}
	bodyWidth := maxInt(1, panelBodyWidth(m.width))
	control := m.chatSendLabel()
	controlWidth := lipgloss.Width(control)
	valueWidth := maxInt(1, bodyWidth-controlWidth-1)
	value := m.chatWorkspace.state.draft
	if strings.TrimSpace(value) == "" {
		value = mutedStyle.Render(placeholder)
	} else {
		value = strings.ReplaceAll(value, "\n", " / ")
		value = truncateToWidth(value, valueWidth)
	}
	line := value
	if pad := bodyWidth - lipgloss.Width(value) - controlWidth; pad > 0 {
		line += lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(win98ButtonFace)).
			Render(strings.Repeat(" ", pad))
	}
	if bodyWidth > controlWidth {
		line += control
	}
	return renderBox([]string{line, ""}, win98ButtonShadow, m.width)
}

func (m Model) chatSendLabel() string {
	if m.chatWorkspace.state.busy {
		return m.renderActionButton("Cancel", "chat-abort", "", false)
	}
	return m.renderActionButton(">", "chat-send", "", false)
}

func (m Model) chatPopupTitle() string {
	if m.chatWorkspace.state.commandPopup {
		return "Commands"
	}
	if m.chatWorkspace.state.systemEditing {
		return "System"
	}
	if m.chatWorkspace.state.settingsOpen {
		return "Settings"
	}
	return "Menu"
}

func (m Model) chatPopupLines() []string {
	var child []string
	if m.chatWorkspace.state.customField != "" {
		value := m.chatWorkspace.state.customValue
		if value == "" {
			value = mutedStyle.Render("type value")
		}
		child = []string{value, "Enter applies. Esc cancels."}
	}
	if m.chatWorkspace.state.commandPopup {
		prefix := strings.TrimPrefix(m.chatWorkspace.state.draft, "/")
		var lines []string
		for _, command := range chatCommandNames() {
			if strings.HasPrefix(strings.TrimPrefix(command, "/"), prefix) {
				lines = append(lines, command)
			}
		}
		if len(lines) == 0 {
			return []string{"No commands."}
		}
		return lines
	}
	if m.chatWorkspace.state.systemEditing {
		value := strings.TrimSpace(m.chatWorkspace.state.systemField.Value())
		if value == "" {
			child = []string{mutedStyle.Render("empty"), "Enter saves. Shift+Enter newline."}
		} else {
			child = append(strings.Split(value, "\n"), "Enter saves. Shift+Enter newline.")
		}
	}
	options := m.chatDropdownOptions()
	if len(child) == 0 && len(options) > 0 {
		child = make([]string, 0, len(options))
		for index, option := range options {
			child = append(child, selectedToken(option.label, index == m.chatWorkspace.state.dropdownIndex))
		}
	}
	if m.chatWorkspace.state.settingsOpen {
		lines := m.chatSettingsLines()
		if len(child) > 0 {
			lines = append(lines, "")
			lines = append(lines, child...)
		}
		return lines
	}
	return child
}

func (m Model) chatPopupView() string {
	return renderMenuPanel(m.chatPopupTitle(), m.chatPopupLines(), m.palette())
}

type chatDropdownOption struct {
	label string
	value string
}

func (m Model) chatDropdownOptions() []chatDropdownOption {
	switch m.chatWorkspace.state.settingsDropdown {
	case "thinking":
		return []chatDropdownOption{{"on", "thinking:on"}, {"off", "thinking:off"}}
	case "reasoning":
		return []chatDropdownOption{{"default", "reasoning:"}, {"none", "reasoning:none"}, {"minimal", "reasoning:minimal"}, {"low", "reasoning:low"}, {"medium", "reasoning:medium"}, {"high", "reasoning:high"}, {"xhigh", "reasoning:xhigh"}}
	case "target":
		return []chatDropdownOption{{"main", "target:main"}, {"embedding", "target:embedding"}, {"reranking", "target:reranking"}}
	case "runner":
		runners := m.runnersForRole(m.chatTarget())
		options := make([]chatDropdownOption, 0, len(runners))
		for _, runner := range runners {
			options = append(options, chatDropdownOption{m.runnerDisplayLabel(runner) + " " + runner.ID, "runner:" + runner.ID})
		}
		return options
	case "temp":
		return []chatDropdownOption{{"default", "temp:default"}, {"0.2", "temp:0.2"}, {"0.7", "temp:0.7"}, {"1.0", "temp:1.0"}, {"custom...", "temp:custom"}}
	case "top-p":
		return []chatDropdownOption{{"default", "top-p:default"}, {"0.8", "top-p:0.8"}, {"0.9", "top-p:0.9"}, {"1.0", "top-p:1.0"}, {"custom...", "top-p:custom"}}
	case "top-k":
		return []chatDropdownOption{{"default", "top-k:default"}, {"10", "top-k:10"}, {"20", "top-k:20"}, {"40", "top-k:40"}, {"64", "top-k:64"}, {"custom...", "top-k:custom"}}
	case "seed":
		return []chatDropdownOption{{"default", "seed:default"}, {"0", "seed:0"}, {"1", "seed:1"}, {"42", "seed:42"}, {"custom...", "seed:custom"}}
	case "max":
		return []chatDropdownOption{{"default", "max:default"}, {"256", "max:256"}, {"1024", "max:1024"}, {"4096", "max:4096"}, {"custom...", "max:custom"}}
	case "stream":
		return []chatDropdownOption{{"on", "stream:on"}, {"off", "stream:off"}}
	default:
		return nil
	}
}

func (m *Model) openChatSetting(field string, row int, column int) {
	switch field {
	case "temperature":
		field = "temp"
	case "max-tokens":
		field = "max"
	case "reasoning-effort":
		field = "reasoning"
	}
	m.chatWorkspace.state.commandPopup = false
	m.chatWorkspace.state.targetDropdown = false
	settingsWasOpen := m.chatWorkspace.state.settingsOpen
	if !settingsWasOpen {
		m.chatWorkspace.state.popupRow = row + 1
		m.chatWorkspace.state.popupColumn = column
	}
	m.chatWorkspace.state.settingsOpen = settingsWasOpen || field != "runner"
	m.chatWorkspace.state.customField = ""
	m.chatWorkspace.state.customValue = ""
	if field == "system" {
		m.chatWorkspace.state.systemEditing = true
		m.chatWorkspace.state.settingsDropdown = ""
		popupWidth := maxInt(40, m.width-m.chatWorkspace.state.popupColumn-4)
		existing := m.chatWorkspace.state.systemField.Value()
		m.chatWorkspace.state.systemField = NewTextAreaField(popupWidth, 8)
		m.chatWorkspace.state.systemField.SetValue(existing)
		m.chatWorkspace.state.systemField.Focus()
		return
	}
	m.chatWorkspace.state.systemEditing = false
	m.chatWorkspace.state.settingsDropdown = field
	m.chatWorkspace.state.dropdownIndex = 0
}

func (m *Model) applyChatDropdownOption(payload string) {
	field, value, ok := strings.Cut(payload, ":")
	if !ok {
		return
	}
	if value == "custom" && (field == "temp" || field == "top-p" || field == "top-k" || field == "seed" || field == "max") {
		m.chatWorkspace.state.customField = field
		m.chatWorkspace.state.customValue = ""
		return
	}
	if !m.commitActiveChatMutation(func(next *Model) {
		switch field {
		case "thinking":
			next.chatWorkspace.state.thinking = value == "on"
		case "reasoning":
			next.chatWorkspace.state.reasoningEffort = chatReasoningEffortValue(value)
			if value != "" {
				next.chatWorkspace.state.thinking = value != "none"
			}
		case "target":
			if isWizardRole(value) {
				next.chatWorkspace.state.targetRole = value
				next.chatWorkspace.state.runnerID = ""
			}
		case "runner":
			if runner, ok := next.runnerByID(value); ok && runner.Role == next.chatTarget() {
				next.chatWorkspace.state.runnerID = value
				if strings.EqualFold(runner.Runtime, "llamacpp") {
					next.chatWorkspace.state.reasoningEffort = ""
				}
			}
		case "temp":
			next.chatWorkspace.state.temperature = value
		case "top-p":
			next.chatWorkspace.state.topP = value
		case "top-k":
			next.chatWorkspace.state.topK = value
		case "seed":
			next.chatWorkspace.state.seed = value
		case "max":
			next.chatWorkspace.state.maxTokens = value
		case "stream":
			next.chatWorkspace.state.stream = value == "on"
		}
	}) {
		return
	}
	m.chatWorkspace.state.settingsDropdown = ""
}

func (m *Model) applyChatCustomValue() bool {
	value := strings.TrimSpace(m.chatWorkspace.state.customValue)
	if value == "" {
		return false
	}
	field := m.chatWorkspace.state.customField
	if field != "temp" && field != "top-p" && field != "top-k" && field != "seed" && field != "max" {
		return false
	}
	if field == "top-k" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed <= 0 {
			m.notice = "Top K must be a positive integer."
			return false
		}
	}
	if field == "seed" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 0 {
			m.notice = "Seed must be a non-negative integer."
			return false
		}
	}
	return m.commitActiveChatMutation(func(next *Model) {
		switch field {
		case "temp":
			next.chatWorkspace.state.temperature = value
		case "top-p":
			next.chatWorkspace.state.topP = value
		case "top-k":
			next.chatWorkspace.state.topK = value
		case "seed":
			next.chatWorkspace.state.seed = value
		case "max":
			next.chatWorkspace.state.maxTokens = value
		}
	})
}

func isChatNumericInput(value string) bool {
	for _, char := range value {
		if (char < '0' || char > '9') && char != '.' {
			return false
		}
	}
	return true
}

func (m Model) chatVisibleStatus() string {
	if strings.TrimSpace(m.chatWorkspace.state.status) == "" {
		return "idle"
	}
	return m.chatWorkspace.state.status
}

func (m Model) chatThroughputText() string {
	if m.chatWorkspace.state.tokensPerSecond <= 0 || m.chatVisibleStatus() == "idle" {
		return "0 tok/s"
	}
	return fmt.Sprintf("%.0f tok/s", m.chatWorkspace.state.tokensPerSecond)
}

func chatCommandNames() []string {
	return []string{"/clear", "/stop", "/new", "/rename", "/settings"}
}

func (m Model) selectedChatCommand() string {
	prefix := strings.TrimPrefix(m.chatWorkspace.state.draft, "/")
	for _, command := range chatCommandNames() {
		if strings.HasPrefix(strings.TrimPrefix(command, "/"), prefix) {
			return command
		}
	}
	return ""
}

func (m Model) runChatCommand(command string) (Model, tea.Cmd) {
	switch {
	case command == "/clear":
		m.commitActiveChatMutation(func(next *Model) {
			next.chatWorkspace.state.messages = nil
			next.chatWorkspace.state.thinkingText = ""
		})
	case command == "/stop":
		if !m.chatWorkspace.state.busy {
			break
		}
		sessionID := m.activeChatSessionID()
		requestID := m.chatWorkspace.state.activeRequestID
		cancel := m.chatWorkspace.state.cancel
		if requestID != 0 {
			cancel = m.cancelActiveChatRequest()
		}
		m.flushActiveChatStreamBuffer(sessionID, requestID, true)
		if m.chatStreamReadyForTerminal(sessionID, requestID) {
			m.persistChatStreamTerminal(sessionID, "interrupted", "")
			m.clearChatStreamBuffer(sessionID, requestID)
		} else {
			m.chatStreamBuffer(sessionID, requestID).terminalStatus = "interrupted"
		}
		if cancel != nil {
			cancel()
		}
		m.chatWorkspace.state.cancel = nil
	case command == "/new":
		m.createChatSession()
	case strings.HasPrefix(command, "/rename "):
		label := strings.TrimSpace(strings.TrimPrefix(command, "/rename "))
		if label == "" {
			break
		}
		rev := m.chatWorkspace.state.sessionRevision
		if rev == 0 {
			if s, ok := m.activeChatSessionSnapshot(); ok {
				rev = s.Revision
			}
		}
		if err := m.apiRenameChatSession(m.activeChatSessionID(), label, rev); err != nil {
			m.notice = fmt.Sprintf("rename chat session: %v", err)
		} else {
			m.loadActiveChatSession()
		}
	case command == "/settings":
		m.chatWorkspace.state.settingsOpen = true
		if m.chatUsesLiteRT() {
			m.chatWorkspace.state.settingsDropdown = "reasoning"
		} else {
			m.chatWorkspace.state.settingsDropdown = "thinking"
		}
	}
	m.chatWorkspace.state.commandPopup = false
	return m, nil
}

func (m *Model) cancelActiveChatRequest() context.CancelFunc {
	if m.chatWorkspace.state.activeRequestID == 0 {
		return nil
	}
	if m.chatWorkspace.state.canceledRequest == nil {
		m.chatWorkspace.state.canceledRequest = make(map[uint64]bool)
	}
	requestID := m.chatWorkspace.state.activeRequestID
	cancel := m.chatWorkspace.state.cancel
	m.chatWorkspace.state.canceledRequest[requestID] = true
	m.clearChatRequestControl(m.activeChatSessionID(), requestID)
	return cancel
}

func (m Model) isCanceledChatRequest(requestID uint64) bool {
	return requestID != 0 && m.chatWorkspace.state.canceledRequest != nil && m.chatWorkspace.state.canceledRequest[requestID]
}

func (m Model) submitChatPrompt() (Model, tea.Cmd) {
	prompt := strings.TrimSpace(m.chatWorkspace.state.draft)
	if prompt == "" || m.chatWorkspace.state.busy {
		return m, nil
	}
	if strings.HasPrefix(prompt, "/rename ") {
		return m.runChatCommand(prompt)
	}
	sessionID := m.activeChatSessionID()
	runner, ok := m.selectedChatRunner()
	if !ok {
		m.chatWorkspace.state.status = "error"
		m.notice = "chat prompt failed: selected runner is missing or incompatible"
		return m, nil
	}
	if !strings.EqualFold(runner.State, "running") {
		m.chatWorkspace.state.status = "error"
		m.notice = "chat prompt failed: selected runner is not running"
		return m, nil
	}
	var history []chatMessage
	if !m.commitActiveChatMutation(func(next *Model) {
		next.chatWorkspace.state.draft = ""
		next.chatWorkspace.state.runnerID = runner.ID
		next.chatWorkspace.state.pendingDraft = prompt
		next.chatWorkspace.state.commandPopup = false
		next.chatWorkspace.state.busy = true
		next.chatWorkspace.state.status = "processing"
		next.chatWorkspace.state.tokensPerSecond = 0
		next.chatWorkspace.state.streamStarted = next.nowTime()
		next.chatWorkspace.state.assistantIndex = -1
		next.chatWorkspace.state.messages = append(next.chatWorkspace.state.messages, chatMessage{
			role:    "user",
			content: prompt,
			status:  "final",
		})
		history = append([]chatMessage(nil), next.chatWorkspace.state.messages...)
		next.chatWorkspace.state.scrollBox.SetLines(next.chatMessageLines())
		next.chatWorkspace.state.scrollBox.ScrollToBottom()
	}) {
		return m, nil
	}
	m.chatWorkspace.state.requestSeq++
	requestID := m.chatWorkspace.state.requestSeq
	m.chatWorkspace.state.activeRequestID = requestID
	if m.chatWorkspace.state.canceledRequest != nil {
		delete(m.chatWorkspace.state.canceledRequest, requestID)
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.setChatRequestControl(sessionID, requestID, cancel)
	return m, m.chatCompletionCmd(ctx, sessionID, requestID, history, prompt, runner)
}

// chatScrollViewLines computes the number of visible rows available for the
// chat transcript ScrollBox based on the current model state and window size.
func (m Model) chatScrollViewLines() int {
	if m.height <= 0 {
		return 8
	}
	available := m.chatBodyTargetHeight()
	// Top = status line (1) + settings box (4 rows with border)
	// Input = input box (4 rows with border)
	// Subtract 2 for gap padding
	return maxInt(1, available-1-4-4-2)
}
