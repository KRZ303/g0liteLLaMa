package tui

import (
	"fmt"
	"g0litellama/tui/shapes"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) runnerRowAt(x int, y int) (string, bool) {
	if m.activeTabID() != "runners" {
		return "", false
	}
	for _, hit := range m.runnersPage().Hits() {
		if hit.action == "runner-row" && y == hit.row && x >= hit.start && x < hit.end {
			return hit.payload, true
		}
	}
	return "", false
}

func (m Model) chatSessionTabAt(x int, y int) (string, bool) {
	if m.activeTabID() != "chat" {
		return "", false
	}
	for _, hit := range m.buttonHitRegistry() {
		if hit.action == "chat-session" && y == hit.row && x >= hit.start && x < hit.end {
			return hit.payload, true
		}
	}
	return "", false
}

func (m Model) handleBottomBarAction(x int, y int) (Model, tea.Cmd, bool) {
	if m.height <= 0 || y < m.height-1 {
		return m, nil, false
	}
	segment, ok := m.bottomActionAt(x)
	if !ok {
		return m, nil, false
	}
	if strings.HasPrefix(segment.id, "app:") {
		m.setActiveApp(strings.TrimPrefix(segment.id, "app:"))
		m.pressedAction = segment.id
		return m, nil, true
	}
	hit := buttonHit{
		action: segment.id,
		row:    y,
		start:  segment.start,
		end:    segment.end,
	}
	next, cmd, handled := m.handleBottomBarOrRunnerHit(hit)
	if handled {
		next.pressedAction = hit.action
		next.pressedPayload = hit.payload
	}
	return next, cmd, handled
}

func (m Model) bottomActionAt(x int) (bottomActionSegment, bool) {
	for _, segment := range m.bottomActionSegments() {
		if x >= segment.start && x < segment.end {
			return segment, true
		}
	}
	return bottomActionSegment{}, false
}

func (m Model) buttonHitAt(x int, y int) (buttonHit, bool) {
	for _, hit := range m.buttonHitRegistry() {
		if y == hit.row && x >= hit.start && x < hit.end {
			return hit, true
		}
	}
	return buttonHit{}, false
}

func (m Model) pressAndHandleButtonHit(hit buttonHit) (Model, tea.Cmd, bool) {
	m.pressedAction = hit.action
	m.pressedPayload = hit.payload
	next, cmd, handled := m.handleButtonHit(hit)
	if handled {
		next.pressedAction = hit.action
		next.pressedPayload = hit.payload
	}
	return next, cmd, handled
}

func (m Model) buttonPressed(action string, payload string) bool {
	if m.pressedAction != action {
		return false
	}
	return m.pressedPayload == payload
}

func (m Model) buttonHitRegistry() []buttonHit {
	hits := []buttonHit{}

	if m.contextMenu != nil {
		return m.contextMenuHits()
	}

	frame := m.shellFrame()
	hits = append(hits, frame.Hits...)

	if len(m.zombiePrompt) > 0 {
		return append(hits, m.zombiePromptHits()...)
	}
	if m.setupWorkspace.setupConfirm != nil {
		return append(hits, m.setupConfirmationHits()...)
	}
	if m.setupWorkspace.setupEdit != nil {
		return append(hits, m.setupEditHits()...)
	}
	if m.activeTabID() == "wizard" || m.launchWorkspace.state.ctxMenu != nil || m.launchWorkspace.state.optionModal != nil || m.launchWorkspace.state.commandEdit != nil {
		hits = append(hits, visiblePageHits(m, m.wizardPage().Hits())...)
		return hits
	}

	hits = append(hits, activePageHits(m)...)
	if m.activeTabID() == "chat" {
		hits = append(hits, m.chatExplicitHits()...)
	}
	return hits
}

func (m Model) contextMenuHits() []buttonHit {
	if m.contextMenu == nil {
		return nil
	}
	entries := []struct {
		action  string
		payload string
	}{}
	switch m.contextMenu.kind {
	case "app":
		entries = append(entries, struct {
			action  string
			payload string
		}{"context-select-app", m.contextMenu.payload})
	case "runner":
		for _, action := range []string{"runner-start", "runner-stop", "runner-restart", "runner-edit-command", "runner-close"} {
			entries = append(entries, struct {
				action  string
				payload string
			}{action, m.contextMenu.payload})
		}
	case "chat":
		entries = append(entries,
			struct {
				action  string
				payload string
			}{"chat-session", m.contextMenu.payload},
			struct {
				action  string
				payload string
			}{"chat-rename", m.contextMenu.payload},
			struct {
				action  string
				payload string
			}{"chat-new", ""},
			struct {
				action  string
				payload string
			}{"chat-runner", m.contextMenu.payload},
			struct {
				action  string
				payload string
			}{"chat-close", m.contextMenu.payload},
		)
	}
	hits := make([]buttonHit, 0, len(entries))
	for index, entry := range entries {
		hits = append(hits, buttonHit{
			action:  entry.action,
			row:     m.contextMenu.popover.Rect.Row + 2 + index,
			start:   m.contextMenu.popover.Rect.Col + 1,
			end:     m.contextMenu.popover.Rect.Right() - 1,
			payload: entry.payload,
		})
	}
	return hits
}

func (m Model) zombiePromptHits() []buttonHit {
	lines := []string{}
	for _, zombie := range m.zombiePrompt {
		pid := "unknown"
		if zombie.PID > 0 {
			pid = strconv.Itoa(zombie.PID)
		}
		command := strings.TrimSpace(zombie.Command)
		if command != "" {
			command = " " + command
		}
		if !zombie.Killable {
			command += " (not auto-killable)"
		}
		lines = append(lines, fmt.Sprintf("PID %s - PORT %d%s", pid, zombie.Port, command))
	}
	lines = append(lines,
		"Kill known g0liteLLaMa runner processes before opening Launch Wizard?",
		"Yes No",
	)
	row := panelContentRow(0, len(lines)-1)
	return m.actionButtonHits(row, 2, " ",
		actionButtonHitSpec{label: "Yes", action: "zombie-kill"},
		actionButtonHitSpec{label: "No", action: "zombie-skip"},
	)
}

func (m Model) setupConfirmationHits() []buttonHit {
	if m.setupWorkspace.setupConfirm == nil {
		return nil
	}
	lineCount := len(m.setupWorkspace.setupConfirm.body)
	if m.setupWorkspace.setupConfirm.confirm != "" {
		lineCount += 2
	}
	row := panelContentRow(0, lineCount)
	return m.actionButtonHits(row, 2, " ",
		actionButtonHitSpec{label: "Confirm", action: "setup-confirm-run"},
		actionButtonHitSpec{label: "Cancel", action: "setup-confirm-cancel"},
	)
}

func (m Model) shellFrame() Frame {
	content := m.footerView()
	hits := m.bottomActionHits(maxInt(0, m.height-1))
	if m.globalMenuOpen {
		hits = append(hits, m.globalMenuHits()...)
	}
	return Frame{
		Content: content,
		Width:   m.width,
		Height:  viewLineCount(content),
		Hits:    hits,
	}
}

func (m Model) chatExplicitHits() []buttonHit {
	hits := []buttonHit{}
	m.refreshChatSnapshot()
	sessions := m.localChatSessionsSnapshot()

	if len(sessions) > 0 {
		sessionRow := m.chatScreenRow(0)
		specs := make([]actionButtonHitSpec, 0, len(sessions)+1)
		for index, session := range sessions {
			specs = append(specs, actionButtonHitSpec{
				label:    m.chatSessionTabLabel(session, index),
				action:   "chat-session",
				payload:  session.ID,
				selected: session.ID == m.activeChatSessionID(),
			})
		}
		specs = append(specs, actionButtonHitSpec{label: "+", action: "chat-new"})
		sessionHits := m.actionButtonHits(sessionRow, ansi.StringWidth("Sessions: "), " ", specs...)
		for index, hit := range sessionHits {
			if index < len(sessions) {
				label := specs[index].label
				if closeOffset := strings.LastIndex(label, "X"); closeOffset >= 0 {
					closeStart := hit.start + 1 + ansi.StringWidth(label[:closeOffset])
					hits = append(hits, buttonHit{action: "chat-session-close", row: hit.row, start: closeStart, end: closeStart + 1, payload: hit.payload})
				}
			}
			hits = append(hits, hit)
		}
	}

	statusRow := m.chatScreenRow(1)
	statusPrefix := runnerRoleRoute(m.chatTarget()) + " | " + m.chatVisibleStatus() + " | " + m.chatThroughputText() + " "
	statusHits := m.actionButtonHits(statusRow, ansi.StringWidth(statusPrefix), "", actionButtonHitSpec{label: "Settings", action: "chat-settings", selected: m.chatWorkspace.state.settingsOpen})
	hits = append(hits, statusHits...)
	if runner, ok := m.selectedChatRunner(); ok && len(statusHits) > 0 {
		label := fallback(runner.ModelID, runner.ID) + " " + runner.ID
		runnerStart := statusHits[0].end + ansi.StringWidth(" | ")
		if runnerStart < m.width {
			hits = append(hits, buttonHit{
				action:  "chat-runner",
				row:     statusRow,
				start:   runnerStart,
				end:     minInt(m.width, runnerStart+ansi.StringWidth(label)),
				payload: "",
			})
		}
	}

	if m.chatWorkspace.state.settingsOpen && !m.chatWorkspace.state.commandPopup {
		hits = append(hits, m.chatSettingsHits()...)
	}
	if m.chatWorkspace.state.settingsDropdown != "" {
		popupRow := m.chatDropdownPopupScreenRow()
		start := m.chatSettingsPopupColumn() + 2
		width := 1
		for _, option := range m.chatDropdownOptions() {
			width = maxInt(width, ansi.StringWidth(option.label))
		}
		for index, option := range m.chatDropdownOptions() {
			hits = append(hits, buttonHit{action: "chat-dropdown-option", row: popupRow + index, start: start, end: start + width, payload: option.value})
		}
	}

	inputRow := m.chatInputHitRow()
	if inputRow >= 0 {
		label := ">"
		action := "chat-send"
		if m.chatWorkspace.state.busy {
			label = "Cancel"
			action = "chat-abort"
		}
		start, width := m.chatSendButtonBounds(label, action)
		hits = append(hits, buttonHit{action: action, row: inputRow, start: start, end: start + width})
		hits = append(hits, buttonHit{action: "chat-input", row: inputRow, start: 0, end: maxInt(1, m.width)})
	}
	return hits
}

func (m Model) chatScreenRow(localRow int) int {
	row := m.contentTopRow() + localRow
	if !m.managedScreen || m.height <= 0 {
		return row
	}
	bodyHeight := m.chatManagedBodyHeight(m.managedTopView(), m.footerView())
	if bodyHeight <= 0 {
		return row
	}
	if count := viewLineCount(m.chatView()); count > bodyHeight {
		row -= count - bodyHeight
	}
	return row
}

func (m Model) chatAnchorRow(row int) int {
	return row
}

func (m Model) chatDropdownPopupScreenRow() int {
	row := m.chatSettingsPopupScreenRow() + 2
	if m.chatWorkspace.state.settingsOpen {
		row += len(m.chatSettingsLines()) + 1
	}
	return row
}

func (m Model) chatSettingsPopupScreenRow() int {
	return m.chatScreenRow(maxInt(0, m.chatWorkspace.state.popupRow-m.contentTopRow()))
}

func (m Model) chatSettingsHits() []buttonHit {
	systemPrompt := strings.TrimSpace(m.chatWorkspace.state.systemField.Value())
	if systemPrompt == "" {
		systemPrompt = "empty"
	} else if len(systemPrompt) > 80 {
		systemPrompt = systemPrompt[:77] + "..."
	}
	settings := []actionButtonHitSpec{
		{label: "Thinking: " + boolOnOff(m.chatWorkspace.state.thinking), action: "chat-setting", payload: "thinking"},
		{label: "Target: " + m.chatTarget(), action: "chat-setting", payload: "target"},
		{label: "System: " + systemPrompt, action: "chat-setting", payload: "system"},
		{label: "Temperature: " + m.chatWorkspace.state.temperature, action: "chat-setting", payload: "temperature"},
		{label: "Top P: " + m.chatWorkspace.state.topP, action: "chat-setting", payload: "top-p"},
		{label: "Max Tokens: " + m.chatWorkspace.state.maxTokens, action: "chat-setting", payload: "max-tokens"},
		{label: "Stream: " + boolOnOff(m.chatWorkspace.state.stream), action: "chat-setting", payload: "stream"},
		{label: m.chatThinkingActionLabel(), action: "chat-show-thinking"},
		{label: "Close", action: "chat-close"},
	}
	bodyStart := m.chatSettingsPopupColumn() + 2
	popupRow := m.chatSettingsPopupScreenRow()
	hits := make([]buttonHit, 0, len(settings))
	for index, setting := range settings {
		hits = append(hits, m.actionButtonHits(popupRow+2+index, bodyStart, "", setting)...)
	}
	return hits
}

func (m Model) chatSettingsPopupOpen() bool {
	return m.chatWorkspace.state.settingsOpen || m.chatWorkspace.state.settingsDropdown != "" || m.chatWorkspace.state.customField != "" || m.chatWorkspace.state.systemEditing
}

func isChatSettingsPopupAction(action string) bool {
	switch action {
	case "chat-settings", "chat-setting", "chat-dropdown-option", "chat-show-thinking", "chat-settings-close":
		return true
	default:
		return false
	}
}

func (m Model) chatSettingsPopupColumn() int {
	width := lipgloss.Width(firstRenderedLine(m.chatPopupView()))
	return clampInt(m.chatWorkspace.state.popupColumn, 0, maxInt(0, m.width-width))
}

func (m Model) chatSettingsPopupContains(x int, y int) bool {
	view := m.chatPopupView()
	row := m.chatSettingsPopupScreenRow()
	column := m.chatSettingsPopupColumn()
	return y >= row && y < row+viewLineCount(view) && x >= column && x < column+lipgloss.Width(firstRenderedLine(view))
}

func (m *Model) closeChatSettingsPopup() {
	m.chatWorkspace.state.settingsOpen = false
	m.chatWorkspace.state.settingsDropdown = ""
	m.chatWorkspace.state.customField = ""
	m.chatWorkspace.state.customValue = ""
	m.chatWorkspace.state.systemEditing = false
	m.chatWorkspace.state.systemField.Blur()
}

func (m Model) chatInputHitRow() int {
	inputLines := viewLineCount(m.chatInputBoxView())
	return m.chatScreenRow(maxInt(0, viewLineCount(m.chatView())-inputLines+1))
}

func (m Model) chatSendButtonBounds(label string, action string) (int, int) {
	bodyWidth := maxInt(1, panelBodyWidth(m.width))
	controlWidth := actionButtonWidth(label, m.palette(), actionButtonState{Pressed: m.buttonPressed(action, "")})
	valueWidth := maxInt(1, bodyWidth-controlWidth-1)
	value := m.chatWorkspace.state.draft
	if strings.TrimSpace(value) == "" {
		if m.chatWorkspace.state.busy {
			value = "Wait..."
		} else {
			value = "Ready. Input your prompt"
		}
	} else {
		value = strings.ReplaceAll(value, "\n", " / ")
		value = truncateToWidth(value, valueWidth)
	}
	start := 2 + lipgloss.Width(value)
	if pad := bodyWidth - lipgloss.Width(value) - controlWidth; pad > 0 {
		start += pad
	}
	return start, controlWidth
}

func (m Model) handleButtonHit(hit buttonHit) (Model, tea.Cmd, bool) {
	if next, cmd, handled := m.dispatchPageHit(hit); handled {
		if m.contextMenu != nil {
			next.contextMenu = nil
		}
		return next, cmd, true
	}

	switch hit.action {
	case "setup-edit-save":
		return m.commitSetupEdit(), nil, true
	case "setup-edit-cancel":
		m.setupWorkspace.setupEdit = nil
		return m, nil, true
	case "menu", "next", "previous", "quit", "runner-start", "runner-stop", "runner-restart", "runner-task-cancel", "runner-edit-command", "runner-close", "chat-clear", "chat-new", "chat-show-thinking", "chat-close", "chat-session-close", "chat-session":
		next, cmd, handled := m.handleBottomBarOrRunnerHit(hit)
		if handled {
			next.contextMenu = nil
		}
		return next, cmd, handled
	case "context-select-app":
		m.setActiveApp(hit.payload)
		m.contextMenu = nil
		return m, nil, true
	case "chat-runner":
		if hit.payload != "" {
			m.selectChatSession(hit.payload)
		}
		m.openChatSetting("runner", m.chatAnchorRow(hit.row), hit.start)
		m.contextMenu = nil
		return m, nil, true
	case "chat-rename":
		if hit.payload != "" {
			m.selectChatSession(hit.payload)
		}
		m.chatWorkspace.state.draft = "/rename "
		m.chatWorkspace.state.inputFocused = true
		m.contextMenu = nil
		return m, nil, true
	case "zombie-kill":
		return m.confirmZombieKill()
	case "zombie-skip":
		return m.dismissZombiePrompt(), nil, true
	case "setup-confirm-run":
		return m.confirmSetupMaintenance()
	case "setup-confirm-cancel":
		return m.dismissSetupConfirmation(), nil, true
	case "global-next":
		m.cycleTab(1)
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	case "global-previous":
		m.cycleTab(-1)
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	case "global-palette":
		m.globalPaletteMenuOpen = true
		return m, nil, true
	case "global-palette-select":
		m.paletteID = hit.payload
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	case "global-quit":
		m.globalPaletteMenuOpen = false
		return m, tea.Quit, true
	case "wizard-runtime-open":
		m.launchWorkspace.state.dropdown = "runtime"
		return m, nil, true
	case "wizard-role-open":
		m.launchWorkspace.state.dropdown = "role"
		return m, nil, true
	case "wizard-model-open":
		m.launchWorkspace.state.dropdown = "model"
		return m, nil, true
	case "wizard-dropdown-runtime":
		m.changeWizardRuntime(hit.payload)
		m.launchWorkspace.state.dropdown = ""
		return m, nil, true
	case "wizard-dropdown-role":
		m.setWizardRole(hit.payload)
		m.launchWorkspace.state.dropdown = ""
		return m, nil, true
	case "wizard-dropdown-model":
		index, _ := strconv.Atoi(hit.payload)
		m.setWizardModelSelection(index)
		m.launchWorkspace.state.dropdown = ""
		return m, nil, true
	case "wizard-backend":
		m.changeWizardBackend(hit.payload)
		return m, nil, true
	case "wizard-gpu":
		index, _ := strconv.Atoi(hit.payload)
		m.setWizardGPUSelection(index)
		return m, nil, true
	case "wizard-offload":
		m.setWizardOffloadMode(hit.payload)
		return m, nil, true
	case "wizard-advanced-toggle":
		m.toggleWizardAdvanced()
		return m, nil, true
	case "wizard-profile-reset":
		m.resetWizardProfile()
		return m, nil, true
	case "wizard-option":
		if option, ok := m.visibleWizardOptionByID(hit.payload); ok {
			m.openOptionModalAt(option, hit.row+1, hit.start)
			return m, nil, true
		}
	case "wizard-options-prev":
		m.pageWizardOptions(-1)
		return m, nil, true
	case "wizard-options-next":
		m.pageWizardOptions(1)
		return m, nil, true
	case "wizard-command-edit":
		m.openWizardCommandEdit()
		return m, nil, true
	case "wizard-command-save":
		m.saveWizardCommandEdit()
		return m, nil, true
	case "wizard-command-close":
		m.launchWorkspace.state.commandEdit = nil
		return m, nil, true
	case "wizard-start":
		next, cmd := m.startWizardRunnerTask()
		return next, cmd, true
	case "dashboard-route-runner":
		role, id, ok := strings.Cut(hit.payload, ":")
		if !ok {
			return m, nil, true
		}
		m.dashboardWorkspace.dashboardRunnerDropdown = ""
		if runner, ok := m.runnerByID(id); ok {
			return m, m.dashboardRouteCmd(role, runner), true
		}
		return m, nil, true
	case "chat-target":
		if isWizardRole(hit.payload) {
			m.chatWorkspace.state.targetRole = hit.payload
			m.chatWorkspace.state.targetDropdown = false
		}
		return m, nil, true
	case "chat-system":
		m.chatWorkspace.state.systemEditing = true
		m.chatWorkspace.state.settingsOpen = false
		m.chatWorkspace.state.targetDropdown = false
		return m, nil, true
	case "chat-thinking":
		m.chatWorkspace.state.thinking = !m.chatWorkspace.state.thinking
		return m, nil, true
	case "chat-settings":
		m.chatWorkspace.state.settingsOpen = !m.chatWorkspace.state.settingsOpen
		m.chatWorkspace.state.targetDropdown = false
		m.chatWorkspace.state.settingsDropdown = ""
		m.chatWorkspace.state.popupRow = m.chatAnchorRow(hit.row) + 1
		m.chatWorkspace.state.popupColumn = hit.start
		return m, nil, true
	case "chat-settings-close":
		m.closeChatSettingsPopup()
		return m, nil, true
	case "chat-setting":
		m.openChatSetting(hit.payload, m.chatAnchorRow(hit.row), hit.start)
		return m, nil, true
	case "chat-dropdown-option":
		m.applyChatDropdownOption(hit.payload)
		return m, nil, true
	case "chat-command":
		next, cmd := m.runChatCommand(hit.payload)
		return next, cmd, true
	case "chat-input":
		m.chatWorkspace.state.inputFocused = true
		return m, nil, true
	case "chat-send":
		next, cmd := m.submitChatPrompt()
		return next, cmd, true
	case "chat-abort":
		next, cmd := m.runChatCommand("/stop")
		return next, cmd, true
	case "ctx-reset-option":
		if m.launchWorkspace.state.ctxMenu != nil {
			delete(m.launchWorkspace.state.optionOverrides, m.launchWorkspace.state.ctxMenu.option.ID)
			m.launchWorkspace.state.ctxMenu = nil
			m.dispatchWizardState()
		}
		return m, nil, true
	case "ctx-inspect-argv":
		if m.launchWorkspace.state.ctxMenu != nil {
			m.openInspectArgv(m.launchWorkspace.state.ctxMenu.option)
			m.launchWorkspace.state.ctxMenu = nil
		}
		return m, nil, true
	case "ctx-close":
		m.launchWorkspace.state.ctxMenu = nil
		return m, nil, true
	case "modal-save":
		m.saveOptionModal()
		return m, nil, true
	case "modal-sample":
		m.saveOptionModalValue(hit.payload)
		return m, nil, true
	case "modal-clear":
		if m.launchWorkspace.state.optionModal != nil {
			delete(m.launchWorkspace.state.optionOverrides, m.launchWorkspace.state.optionModal.option.ID)
			m.launchWorkspace.state.optionModal = nil
		}
		return m, nil, true
	case "modal-close":
		m.launchWorkspace.state.optionModal = nil
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) handleBottomBarOrRunnerHit(hit buttonHit) (Model, tea.Cmd, bool) {
	switch hit.action {
	case "menu":
		m.globalMenuOpen = !m.globalMenuOpen
		m.globalPaletteMenuOpen = false
		return m, nil, true
	case "next":
		m.cycleTab(1)
		return m, nil, true
	case "previous":
		m.cycleTab(-1)
		return m, nil, true
	case "panel-up":
		return m.pageManagedPanel(-1), nil, true
	case "panel-down":
		return m.pageManagedPanel(1), nil, true
	case "quit":
		return m, tea.Quit, true
	case "runner-start":
		if runner, ok := m.runnerByID(fallback(hit.payload, m.activeRunnerID())); ok {
			next, cmd, _ := m.startRunnerTask("start", runner.ID)
			return next, cmd, true
		}
	case "runner-stop":
		if runner, ok := m.runnerByID(fallback(hit.payload, m.activeRunnerID())); ok {
			next, cmd, _ := m.startRunnerTask("stop", runner.ID)
			return next, cmd, true
		}
	case "runner-restart":
		if runner, ok := m.runnerByID(fallback(hit.payload, m.activeRunnerID())); ok {
			next, cmd, _ := m.startRunnerTask("restart", runner.ID)
			return next, cmd, true
		}
	case "runner-task-cancel":
		if runner, ok := m.runnerByID(fallback(hit.payload, m.activeRunnerID())); ok {
			next, cmd := m.cancelRunnerTask(runner.ID)
			return next, cmd, true
		}
	case "runner-edit-command":
		if runner, ok := m.runnerByID(fallback(hit.payload, m.activeRunnerID())); ok {
			m.runnersWorkspace.edit = newCommandLineRunnerEdit(runner)
			return m, nil, true
		}
	case "runner-close":
		if runner, ok := m.runnerByID(fallback(hit.payload, m.activeRunnerID())); ok {
			next, cmd, _ := m.startRunnerTask("close", runner.ID)
			return next, cmd, true
		}
	case "chat-clear":
		next, cmd := m.runChatCommand("/clear")
		return next, cmd, true
	case "chat-new":
		next, cmd := m.runChatCommand("/new")
		return next, cmd, true
	case "chat-show-thinking":
		m.toggleChatThinkingPane()
		return m, nil, true
	case "chat-runner":
		row := m.chatAnchorRow(hit.row)
		if m.height > 0 && row >= m.height-1 {
			optionCount := len(m.runnersForRole(m.chatTarget()))
			inputRow := m.chatInputHitRow()
			if inputRow >= 0 {
				row = maxInt(m.contentTopRow(), inputRow-optionCount-4)
			} else {
				row = maxInt(0, m.height-optionCount-10)
			}
		}
		m.openChatSetting("runner", row, hit.start)
		return m, nil, true
	case "chat-close", "chat-session-close":
		m.closeChatSession(fallback(hit.payload, m.activeChatSessionID()))
		return m, nil, true
	case "chat-session":
		m.selectChatSession(hit.payload)
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) handleGlobalMenuClick(x int, y int) (Model, tea.Cmd, bool) {
	if !m.globalMenuOpen || m.height <= 0 {
		return m, nil, false
	}
	menuTop := m.globalMenuTopRow()
	if y < menuTop || y >= m.height-1 {
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	}
	menuWidth := lipgloss.Width(firstRenderedLine(m.globalMenuMainView()))
	paletteX := menuWidth + panelGridColumnGap
	if m.globalPaletteMenuOpen && x >= paletteX {
		paletteRight := paletteX + lipgloss.Width(firstRenderedLine(m.paletteMenuView()))
		if x < paletteRight {
			index := y - menuTop - 2
			palettes := visibleTuiPalettes()
			if index >= 0 && index < len(palettes) {
				m.paletteID = palettes[index].id
				m.globalMenuOpen = false
				m.globalPaletteMenuOpen = false
				return m, nil, true
			}
		}
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	}
	if x >= menuWidth {
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	}

	switch y - menuTop {
	case 2:
		m.cycleTab(1)
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	case 3:
		m.cycleTab(-1)
		m.globalMenuOpen = false
		m.globalPaletteMenuOpen = false
		return m, nil, true
	case 4:
		m.globalPaletteMenuOpen = true
		return m, nil, true
	case 5:
		m.globalPaletteMenuOpen = false
		return m, tea.Quit, true
	default:
		return m, nil, false
	}
}
func (m Model) globalMenuTopRow() int {
	return maxInt(0, m.height-viewLineCount(m.footerView()))
}

func (m Model) bottomActionHits(row int) []buttonHit {
	_, placements := m.bottomActionLayout(row)
	hits := make([]buttonHit, 0, len(placements))
	for _, placement := range placements {
		if placement.Button.Action == "" {
			continue
		}
		hits = append(hits, placement.Hit())
	}
	return hits
}

func (m Model) globalMenuHits() []buttonHit {
	if !m.globalMenuOpen || m.height <= 0 {
		return nil
	}
	menuTop := m.globalMenuTopRow()
	menuPopover := Popover{
		Rect: shapes.Rect{
			Row:  menuTop,
			Col:  0,
			Rows: viewLineCount(m.globalMenuMainView()),
			Cols: lipgloss.Width(firstRenderedLine(m.globalMenuMainView())),
		},
	}
	entries := []Button{
		{Label: "Next tab", Action: "global-next"},
		{Label: "Previous tab", Action: "global-previous"},
		{Label: "Palette themes", Action: "global-palette"},
		{Label: "Ctrl+C Quit", Action: "global-quit"},
	}
	hits := make([]buttonHit, 0, len(entries)+len(visibleTuiPalettes()))
	for index, entry := range entries {
		hits = append(hits, buttonHit{
			action: entry.Action,
			row:    menuPopover.Rect.Row + 2 + index,
			start:  menuPopover.Rect.Col,
			end:    menuPopover.Rect.Right(),
		})
	}
	if !m.globalPaletteMenuOpen {
		return hits
	}
	palettePopover := Popover{
		Rect: shapes.Rect{
			Row:  menuTop,
			Col:  menuPopover.Rect.Right() + panelGridColumnGap,
			Rows: viewLineCount(m.paletteMenuView()),
			Cols: lipgloss.Width(firstRenderedLine(m.paletteMenuView())),
		},
	}
	for index, palette := range visibleTuiPalettes() {
		hits = append(hits, buttonHit{
			action:  "global-palette-select",
			row:     palettePopover.Rect.Row + 2 + index,
			start:   palettePopover.Rect.Col,
			end:     palettePopover.Rect.Right(),
			payload: palette.id,
		})
	}
	return hits
}
