package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"g0litellama/tui/apidata"
)

func (m Model) activeTabID() string {
	tabs := m.tabs()
	// A tab the user just selected outranks the mirrored setting until the
	// server snapshot catches up, so a stale snapshot cannot revert it.
	if m.localTab != "" {
		for _, t := range tabs {
			if t.id == m.localTab {
				return m.localTab
			}
		}
	}
	if m.mirror != nil {
		if activeTab := m.mirror.State().Settings.ActiveTab; activeTab != "" {
			for _, t := range tabs {
				if t.id == activeTab {
					return activeTab
				}
			}
			// Stored tab ID no longer exists in current tabs (e.g. runner was
			// closed). Fall through to the local fallback.
		}
	}
	if len(tabs) == 0 {
		return "dashboard"
	}
	if m.active < 0 || m.active >= len(tabs) {
		return tabs[0].id
	}
	return tabs[m.active].id
}

func (m Model) tabs() []tab {
	return []tab{
		{id: string(WorkspaceDashboard), label: "Dashboard"},
		{id: string(WorkspaceChat), label: m.chatTabLabel()},
		{id: string(WorkspaceRunners), label: "Runners"},
		{id: string(WorkspaceBenchmark), label: "Benchmark"},
		{id: string(WorkspaceLaunch), label: "Wizard"},
		{id: string(WorkspaceSetup), label: "Setup"},
		{id: string(WorkspaceInstall), label: "Install"},
	}
}

func appForTab(id string) string {
	switch {
	case id == string(WorkspaceInstall):
		return appInstall
	case id == string(WorkspaceLaunch):
		return appLaunch
	case id == string(WorkspaceSetup):
		return appSetup
	case id == string(WorkspaceRunners) || strings.HasPrefix(id, "runner:"):
		return appRunners
	case id == string(WorkspaceChat):
		return appChats
	case id == string(WorkspaceBenchmark):
		return appBenchmark
	default:
		return appDashboard
	}
}

func tabForApp(app string) string {
	switch app {
	case appInstall:
		return string(WorkspaceInstall)
	case appLaunch:
		return string(WorkspaceLaunch)
	case appSetup:
		return string(WorkspaceSetup)
	case appRunners:
		return string(WorkspaceRunners)
	case appChats:
		return string(WorkspaceChat)
	case appBenchmark:
		return string(WorkspaceBenchmark)
	default:
		return string(WorkspaceDashboard)
	}
}

func (m *Model) setActiveApp(app string) {
	m.activeApp = app
	m.setActiveTab(tabForApp(app))
}

func (m Model) activeAppID() string {
	return appForTab(m.activeTabID())
}

type bottomActionSegment struct {
	id    string
	label string
	start int
	end   int
}

func (s bottomActionSegment) clickable() bool {
	return s.id != "hint"
}

func shellApps() []bottomActionSegment {
	return []bottomActionSegment{
		{id: "menu", label: "G0!"},
		{id: "app:" + appInstall, label: "Install"},
		{id: "app:" + appSetup, label: "Setup"},
		{id: "app:" + appLaunch, label: "Wizard"},
		{id: "app:" + appDashboard, label: "Dash"},
		{id: "app:" + appChats, label: "Chat"},
		{id: "app:" + appRunners, label: "Runners"},
		{id: "app:" + appBenchmark, label: "Bench"},
	}
}

func (m Model) dashboardTabLabel() string {
	return fmt.Sprintf(
		"◆ Dashboard %d/%d running",
		m.runningRunnerCount(),
		len(m.snapshot.Runners),
	)
}

func (m Model) wizardTabLabel() string {
	return "◇ Launch Wizard"
}

func (m Model) chatTabLabel() string {
	runner, ok := m.selectedChatRunner()
	if !ok {
		return "○ Chat no " + m.chatTarget()
	}
	return runnerStateGlyph(runner.State) + " Chat " + runner.ID
}

func (m Model) logsTabLabel() string {
	return fmt.Sprintf("%s Logs %d", logSignalGlyph(len(m.logEntries)), len(m.logEntries))
}

func (m *Model) selectRuneTab(value string) bool {
	apps := map[string]string{
		"1": appInstall,
		"2": appSetup,
		"3": appLaunch,
		"4": appDashboard,
		"5": appChats,
		"6": appRunners,
		"7": appBenchmark,
	}
	app, ok := apps[value]
	if !ok {
		return false
	}
	m.setActiveApp(app)
	return true
}

func (m Model) chatComposerHandlesKey(msg tea.KeyPressMsg) bool {
	if !m.chatWorkspace.state.inputFocused {
		return false
	}
	if m.chatWorkspace.state.settingsDropdown != "" || m.chatWorkspace.state.customField != "" || m.chatWorkspace.state.systemEditing {
		return true
	}
	if msg.Key().Text != "" {
		return true
	}
	switch msg.Key().Code {
	case tea.KeyEnter, tea.KeyBackspace, tea.KeyEsc, tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown:
		return true
	default:
		return strings.HasPrefix(msg.String(), "ctrl+")
	}
}

func (m Model) activeRunner() (apidata.RunnerSnapshot, bool) {
	id := strings.TrimPrefix(m.activeTabID(), "runner:")
	if id == m.activeTabID() {
		return apidata.RunnerSnapshot{}, false
	}
	return m.runnerByID(id)
}

func (m Model) activeRunnerID() string {
	if runner, ok := m.activeRunner(); ok {
		return runner.ID
	}
	return ""
}

func (m Model) palette() tuiPalette {
	palettes := tuiPalettes()
	for _, palette := range palettes {
		if palette.id == m.paletteID {
			return palette
		}
	}
	return palettes[0]
}

func (m Model) headerView() string {
	background := panelBackgroundForAccent(m.palette().header)
	statusStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(m.palette().footerFG)).
		Background(lipgloss.Color(background))
	separator := statusStyle.Render("  ")
	persistence := "Server"
	if m.connectionBaseURL == "" && m.apiClient == nil {
		persistence = "Memory"
	}
	parts := []string{
		titleStyle.Background(lipgloss.Color(background)).Render("◆ g0liteLLaMa"),
		statusStyle.Render("LiteRT: ") + runtimeUseBadge(m.runtimeAliveCount("litert"), background),
		statusStyle.Render("llama.cpp: ") + runtimeUseBadge(m.runtimeAliveCount("llamacpp"), background),
		statusStyle.Render(fmt.Sprintf("Runners: %d", len(m.snapshot.Runners))),
		statusStyle.Render("Persistence: " + persistence),
	}
	if m.connectionState != "" {
		connectionLabel := "sidecar"
		if !m.connectionIsSidecar {
			connectionLabel = "connect"
		}
		parts = append(parts, statusStyle.Render("["+connectionLabel+"] "+m.connectionState))
	}
	if m.width > 0 || m.height > 0 {
		parts = append(parts, statusStyle.Render(fmt.Sprintf("Viewport: %dx%d", m.width, m.height)))
	}
	if notice := strings.TrimSpace(m.notice); notice != "" {
		if m.width > 0 {
			// Budget: viewport minus border (2) and padding (2), minus the
			// parts already placed and the separator that precedes the
			// notice. Omitting the separator wrapped long notices onto a
			// second header row.
			used := lipgloss.Width(strings.Join(parts, separator)) + lipgloss.Width(separator)
			notice = truncateToWidth(notice, maxInt(0, m.width-4-used))
		}
		if notice != "" {
			parts = append(parts, statusStyle.Render(notice))
		}
	}

	style := lipgloss.NewStyle().
		Border(panelBorder).
		BorderForeground(lipgloss.Color(m.palette().header)).
		Background(lipgloss.Color(background)).
		Padding(0, 1)
	if m.width > 2 {
		style = style.Width(m.width)
	}
	return style.Render(strings.Join(parts, separator))
}

func (m Model) runnerByID(id string) (apidata.RunnerSnapshot, bool) {
	for _, runner := range m.snapshot.Runners {
		if runner.ID == id {
			return runner, true
		}
	}
	return apidata.RunnerSnapshot{}, false
}

func (m Model) runtimeAliveCount(runtimeName string) int {
	count := 0
	for _, runner := range m.snapshot.Runners {
		if runner.Runtime != runtimeName || !runnerIsAlive(runner) {
			continue
		}
		count++
	}
	return count
}

func runtimeUseBadge(alive int, background string) string {
	style := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color(runtimeUseBadgeColor(alive))).
		Background(lipgloss.Color(background))
	if alive > 0 {
		return style.Render("active")
	}
	return style.Render("idle")
}

func runtimeUseBadgeColor(alive int) string {
	if alive > 0 {
		return win98Running
	}
	return win98Error
}

func (m Model) selectedChatRunner() (apidata.RunnerSnapshot, bool) {
	if m.chatTarget() != "main" {
		return apidata.RunnerSnapshot{}, false
	}
	if strings.TrimSpace(m.chatWorkspace.state.runnerID) != "" {
		runner, ok := m.runnerByID(m.chatWorkspace.state.runnerID)
		if !ok || !chatRunnerEligible(runner) {
			return apidata.RunnerSnapshot{}, false
		}
		return runner, true
	}
	return m.defaultChatRunnerForRole("main")
}

func chatRunnerEligible(runner apidata.RunnerSnapshot) bool {
	return runner.Role == "main" && runner.Launch && runner.Capabilities["chat"] != "false"
}

func (m Model) defaultChatRunnerForRole(role string) (apidata.RunnerSnapshot, bool) {
	var fallbackRunner apidata.RunnerSnapshot
	hasFallback := false
	for _, runner := range m.snapshot.Runners {
		if runner.Role != role || !chatRunnerEligible(runner) {
			continue
		}
		if strings.EqualFold(runner.State, "running") {
			return runner, true
		}
		if !hasFallback {
			fallbackRunner = runner
			hasFallback = true
		}
	}
	return fallbackRunner, hasFallback
}

func (m Model) selectedRunnerForRole(role string) (apidata.RunnerSnapshot, bool) {
	if id := m.snapshot.Routes[role]; id != "" {
		if runner, ok := m.runnerByID(id); ok && runner.Role == role {
			return runner, true
		}
	}
	var fallbackRunner apidata.RunnerSnapshot
	hasFallback := false
	for _, runner := range m.snapshot.Runners {
		if runner.Role != role {
			continue
		}
		if strings.EqualFold(runner.State, "running") {
			return runner, true
		}
		if !hasFallback {
			fallbackRunner = runner
			hasFallback = true
		}
	}
	return fallbackRunner, hasFallback
}

func (m Model) chatTarget() string {
	if isWizardRole(m.chatWorkspace.state.targetRole) {
		return m.chatWorkspace.state.targetRole
	}
	return "main"
}

func (m *Model) cycleTab(delta int) {
	apps := rootWorkspaceApps()
	current := 0
	for index, app := range apps {
		if app == m.activeAppID() {
			current = index
			break
		}
	}
	next := (current + delta) % len(apps)
	if next < 0 {
		next += len(apps)
	}
	m.setActiveApp(apps[next])
}

func rootWorkspaceApps() []string {
	return []string{appInstall, appSetup, appLaunch, appDashboard, appChats, appRunners, appBenchmark}
}

// setActiveTab switches the workspace locally and dispatches ui:select-tab off
// the event loop. Tab switching is reachable from both key and mouse handlers,
// so it must never wait on the core: a blackholed sidecar used to freeze the
// TUI on every switch. localTab keeps the local choice authoritative until the
// server snapshot converges.
func (m *Model) setActiveTab(id string) {
	for index, item := range m.tabs() {
		if item.id == id {
			if m.active != index {
				m.resetScroll()
			}
			m.active = index
			m.activeApp = appForTab(id)
			m.localTab = id
			m.setChatInputFocused(id == "chat")
			m.queueCmd(m.selectTabCmd(id))
			return
		}
	}
}

func (m *Model) setChatInputFocused(focused bool) {
	m.chatWorkspace.state.inputFocused = focused
}

func (m Model) tabBar() string {
	tabs := m.tabs()
	parts := make([]string, 0, len(tabs))
	activeID := m.activeTabID()
	for index, item := range tabs {
		label := fmt.Sprintf("%d %s", index+1, item.label)
		style := lipgloss.NewStyle().
			Foreground(lipgloss.Color(m.palette().footerFG)).
			Background(lipgloss.Color(m.palette().tabBG))
		if item.id == activeID {
			style = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color(m.palette().footerFG)).
				Background(lipgloss.Color(m.palette().tabActiveBG))
		}
		parts = append(parts, style.Render(centeredText(label, tabBoxWidth)))
	}
	line := strings.Join(parts, " ")
	if m.width > 0 {
		return lipgloss.NewStyle().Width(m.width).Render(line)
	}
	return line
}

func (m Model) missionControlView() string {
	return renderPanelWidth("Mission control / Live state", m.missionControlLines(), "45", m.width)
}

func (m Model) missionControlLines() []string {
	runningRunners := m.runningRunnerCount()
	totalRunners := len(m.snapshot.Runners)
	requiredModels, presentModels := m.requiredModelCounts()

	return []string{
		"Active      " + m.activeMissionLine(),
		formatSignalLine(
			"Runtime",
			runtimeSignalGlyph(m.runtime.State),
			fallback(m.runtime.State, "unknown"),
			runtimeSignalMeter(m.runtime.State),
		),
		formatSignalLine(
			"Runners",
			runnerSignalGlyph(runningRunners, totalRunners),
			fmt.Sprintf("%d/%d active", runningRunners, totalRunners),
			statusMeter(runningRunners, totalRunners),
		),
		formatSignalLine(
			"Routes",
			routeSignalGlyph(len(m.snapshot.Routes)),
			fmt.Sprintf("%d wired", len(m.snapshot.Routes)),
			m.compactRouteSummary(),
		),
		formatSignalLine(
			"Models",
			modelSignalGlyph(presentModels, requiredModels),
			fmt.Sprintf("%d/%d present", presentModels, requiredModels),
			modelSignalMeter(presentModels, requiredModels),
		),
		"API        WebSocket api.request + shared controllers",
	}
}

func (m Model) activeMissionLine() string {
	switch m.activeTabID() {
	case "dashboard":
		return "◆ Dashboard / status.get + /g0litellama/v1/status"
	case "wizard":
		return "◇ Launch Wizard / RunnerController.CreateRunner"
	case "setup":
		return "◇ Setup / runtime-config/backends.json"
	case "chat":
		if runner, ok := m.selectedChatRunner(); ok {
			return "● Chat / " + runner.ID + " -> /v1/chat/completions"
		}
		return "○ Chat / no main runner"
	case "logs":
		return "● Logs / LogBroadcaster.Subscribe"
	default:
		runner, ok := m.activeRunner()
		if !ok {
			return "! Runner / no active runner"
		}
		return fmt.Sprintf(
			"%s Runner %s / %s -> %s",
			runnerStateGlyph(runner.State),
			runner.ID,
			runnerRoleRoute(runner.Role),
			fallback(runner.Upstream, "unavailable"),
		)
	}
}

func (m Model) compactRouteSummary() string {
	if len(m.snapshot.Routes) == 0 {
		return "Routes: none"
	}

	keys := make([]string, 0, len(m.snapshot.Routes))
	for key := range m.snapshot.Routes {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+" -> "+m.snapshot.Routes[key])
	}
	return strings.Join(parts, ", ")
}

func (m Model) commandRailView() string {
	return renderCommandRail(m.commandRailLines())
}

func (m Model) footerView() string {
	if !m.globalMenuOpen {
		return m.bottomActionBarView()
	}
	return joinPanels(m.globalMenuView(), m.bottomActionBarView())
}

func (m Model) globalMenuView() string {
	menu := m.globalMenuMainView()
	if !m.globalPaletteMenuOpen {
		return menu
	}
	paletteMenu := m.paletteMenuView()
	return lipgloss.JoinHorizontal(lipgloss.Top, menu, strings.Repeat(" ", panelGridColumnGap), paletteMenu)
}

func (m Model) globalMenuMainView() string {
	return renderPopoverMenu("Global menu", []string{
		"Next tab",
		"Previous tab",
		"Palette themes >",
		"Shift+drag selects terminal text",
		"Ctrl+C Quit",
	})
}

func (m Model) paletteMenuView() string {
	palettes := visibleTuiPalettes()
	lines := make([]string, 0, len(palettes))
	selectedStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color(m.palette().actionFG)).
		Background(lipgloss.Color(m.palette().actionBG)).
		Padding(0, 1)
	for _, palette := range palettes {
		label := palette.label
		if palette.id == m.paletteID {
			label = selectedStyle.Render("● " + label)
		} else {
			label = "  " + label
		}
		lines = append(lines, label)
	}
	return renderPopoverMenu("Palette choices", lines)
}

func renderPopoverMenu(title string, lines []string) string {
	width := lipgloss.Width(title) + 6
	for _, line := range lines {
		width = maxInt(width, lipgloss.Width(line))
	}
	width = maxInt(20, width)
	bodyStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(win98WindowText)).
		Background(lipgloss.Color(win98ButtonFace)).
		Width(width)
	bodyLines := make([]string, 0, len(lines))
	for _, line := range lines {
		bodyLines = append(bodyLines, bodyStyle.Render(line))
	}
	popover := Popover{
		Title:  title,
		Body:   strings.Join(bodyLines, "\n"),
		Width:  width,
		Height: maxInt(1, len(lines)),
	}
	return popover.Render()
}

func (m Model) bottomActionBarView() string {
	palette := m.palette()
	line, _ := m.bottomActionLayout(maxInt(0, m.height-1))
	if m.width > 0 {
		line = truncateToWidth(line, maxInt(0, m.width-2))
	}
	style := lipgloss.NewStyle().
		Padding(0, 1).
		Foreground(lipgloss.Color(palette.footerFG)).
		Background(lipgloss.Color(palette.footerBG))
	if m.width > 0 {
		style = style.Width(m.width)
	}
	return style.Render(line)
}

func (m Model) renderBottomActionSegment(segment bottomActionSegment) string {
	return m.bottomActionButton(segment).View(m.palette())
}

func (m Model) bottomActionSelected(segment bottomActionSegment) bool {
	return (segment.id == "menu" && m.globalMenuOpen) || segment.id == "app:"+m.activeAppID()
}

func (m Model) bottomActionPayload(segment bottomActionSegment) string {
	if strings.HasPrefix(segment.id, "runner-") {
		return m.selectedRunnerActionID()
	}
	return segment.label
}

func (m Model) selectedRunnerActionID() string {
	if runner, ok := m.activeRunner(); ok {
		return runner.ID
	}
	if runner, ok := m.selectedOverviewRunner(); ok && m.activeTabID() == string(WorkspaceRunners) {
		return runner.ID
	}
	return ""
}

func (m Model) renderActionButton(label string, action string, payload string, selected bool) string {
	return renderActionButton(label, m.palette(), actionButtonState{
		Selected: selected,
		Pressed:  m.buttonPressed(action, payload),
	})
}

func (m Model) bottomActionSegments() []bottomActionSegment {
	_, placements := m.bottomActionLayout(0)
	segments := make([]bottomActionSegment, 0, len(placements))
	for _, placement := range placements {
		id := placement.Button.Action
		if id == "" {
			id = "hint"
		}
		segments = append(segments, bottomActionSegment{
			id:    id,
			label: placement.Button.Label,
			start: placement.Start,
			end:   placement.End,
		})
	}
	return segments
}

func (m Model) bottomActionItems() []bottomActionSegment {
	items := shellApps()
	if len(m.managedPanelPageRanges()) > 0 {
		active := "app:" + m.activeAppID()
		withArrows := make([]bottomActionSegment, 0, len(items)+2)
		for _, item := range items {
			if item.id == active {
				withArrows = append(withArrows, bottomActionSegment{id: "panel-up", label: "▲"})
			}
			withArrows = append(withArrows, item)
			if item.id == active {
				withArrows = append(withArrows, bottomActionSegment{id: "panel-down", label: "▼"})
			}
		}
		items = withArrows
	}
	switch m.activeTabID() {
	case "runners":
		if runner, ok := m.selectedOverviewRunner(); ok {
			items = append(items,
				bottomActionSegment{id: "hint", label: fmt.Sprintf("Runner %s", runner.ID)},
				bottomActionSegment{id: "runner-start", label: "Start"},
				bottomActionSegment{id: "runner-stop", label: "Stop"},
				bottomActionSegment{id: "runner-restart", label: "Restart"},
			)
			if _, ok := m.cancellableRunnerTask(runner.ID); ok {
				items = append(items, bottomActionSegment{id: "runner-task-cancel", label: "K Cancel"})
			}
			items = append(items, bottomActionSegment{id: "runner-edit-command", label: "Edit Cmd"})
		}
	case "chat":
		items = append(items,
			bottomActionSegment{id: "chat-clear", label: "Clear"},
			bottomActionSegment{id: "chat-new", label: "New"},
			bottomActionSegment{id: "chat-show-thinking", label: m.chatThinkingActionLabel()},
			bottomActionSegment{id: "chat-runner", label: "Runner"},
		)
	default:
		if runner, ok := m.activeRunner(); ok {
			items = append(items,
				bottomActionSegment{id: "hint", label: fmt.Sprintf("Runner %s", runner.ID)},
				bottomActionSegment{id: "runner-start", label: "Start"},
				bottomActionSegment{id: "runner-stop", label: "Stop"},
				bottomActionSegment{id: "runner-restart", label: "Restart"},
				bottomActionSegment{id: "runner-edit-command", label: "Edit Cmd"},
			)
		}
	}
	if summary := taskFooterSummary(m.activeOrProblemTasks()); summary != "" {
		items = append(items, bottomActionSegment{id: "hint", label: summary})
	}
	return items
}

func (m Model) bottomActionButton(segment bottomActionSegment) Button {
	action := ""
	if segment.clickable() {
		action = segment.id
	}
	paging := len(m.managedPanelPageRanges()) > 0
	active := segment.id == "app:"+m.activeAppID()
	return Button{
		Label:       segment.label,
		Action:      action,
		Payload:     m.bottomActionPayload(segment),
		Plain:       !segment.clickable(),
		JoinedLeft:  paging && (active || segment.id == "panel-down"),
		JoinedRight: paging && (active || segment.id == "panel-up"),
		State: actionButtonState{
			Selected: m.bottomActionSelected(segment) || segment.id == "panel-up" || segment.id == "panel-down",
			Pressed:  m.buttonPressed(segment.id, m.bottomActionPayload(segment)),
		},
	}
}

func (m Model) bottomActionLayout(row int) (string, []ButtonPlacement) {
	items := m.bottomActionItems()
	buttons := make([]Button, 0, len(items))
	for _, item := range items {
		buttons = append(buttons, m.bottomActionButton(item))
	}
	limit := 0
	if m.width > 0 {
		limit = maxInt(0, m.width-2)
	}
	return ButtonGroup{
		Buttons:  buttons,
		Palette:  m.palette(),
		Row:      row,
		Col:      1,
		MaxWidth: limit,
	}.View()
}

func renderActionButton(label string, palette tuiPalette, state actionButtonState) string {
	return Button{Label: label, State: state}.View(palette)
}

func actionButtonWidth(label string, palette tuiPalette, state actionButtonState) int {
	return Button{Label: label, State: state}.Width(palette)
}

func (m Model) commandRailLines() []string {
	scrollLine := ""
	if m.managedScreen {
		scrollLine = m.scrollStatusLine()
	}
	return m.commandRailLinesWithScrollLine(scrollLine)
}

func (m Model) commandRailViewWithScrollLine(scrollLine string) string {
	return renderCommandRail(m.commandRailLinesWithScrollLine(scrollLine))
}

func (m Model) commandRailLinesWithScrollLine(scrollLine string) []string {
	lines := []string{
		"Global: Tab/Right next app | Shift+Tab/Left previous app | 1-5 apps | Ctrl+C quit",
	}
	if m.managedScreen && strings.TrimSpace(scrollLine) != "" {
		lines = append(lines, scrollLine)
	}

	switch m.activeTabID() {
	case "dashboard":
		lines = append(
			lines,
			"Dashboard: specs + topology + runnable backends",
			"API: status.get + /g0litellama/v1/status",
		)
	case "wizard":
		lines = append(
			lines,
			"Launch Wizard: t Runtime | b Variant | m/e/r Role | n/p Model | c Command | Enter create",
			"API: RunnerController.CreateRunner + POST /g0litellama/v1/runners",
			"API: WebSocket api.request POST /g0litellama/v1/runners",
		)
	case "setup":
		lines = append(
			lines,
			"Setup: Up/Down backend | Enter/Space toggle enabled state",
			"Config: "+m.setupBackendConfigPath(),
			"Launch Wizard reads the updated runtime backend status immediately",
		)
	case "chat":
		lines = append(
			lines,
			"Chat: type prompt | Enter send | Backspace edit",
			"API: POST /v1/chat/completions through supervisor route authority",
		)
	case "logs":
		lines = append(
			lines,
			"Logs: live broadcaster cache | WebSocket logs.subscribe parity",
			"API: LogBroadcaster + logs.subscribe",
		)
	default:
		runner, ok := m.activeRunner()
		if !ok {
			lines = append(lines, "Runner: no active runner")
			return lines
		}
		basePath := "/g0litellama/v1/runners/" + runner.ID
		lines = append(
			lines,
			fmt.Sprintf("Runner %s: s Start | x Stop | r Restart | C Edit Cmd | c Close", runner.ID),
			"Edit: b/p/h/i/m/e/u/f/C/l/v/t/o",
			"API: RunnerController + "+basePath,
			"Route: "+runnerRoleRoute(runner.Role)+" -> "+fallback(runner.Upstream, "unavailable"),
		)
	}

	return lines
}

func (m Model) contentTopRow() int {
	return viewLineCount(m.managedTopView()) + 1
}

func (m Model) tabBarRow() int {
	return viewLineCount(m.headerView())
}

func appContextMenuTitle(app string) string {
	switch app {
	case appLaunch:
		return "Launch"
	case appSetup:
		return "Setup"
	case appRunners:
		return "Runners"
	case appChats:
		return "Chat"
	default:
		return "Dashboard"
	}
}
