package tui

import (
	"fmt"
	"g0litellama/tui/shapes"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"g0litellama/tui/apidata"
)

func (m Model) updateMouseWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.activeTabID() == "chat" {
		component := m.chatComponentLayout()
		if component.Hit(msg.Y, msg.X) == "" {
			return m, nil
		}
		m.chatWorkspace.state.scrollBox.ViewLines = component.TranscriptBounds().Rows
		m.chatWorkspace.state.scrollBox.SetLines(m.chatMessageLines())
		switch msg.Button {
		case tea.MouseWheelUp:
			m.chatWorkspace.state.scrollBox.ScrollUp(1)
		case tea.MouseWheelDown:
			m.chatWorkspace.state.scrollBox.ScrollDown(1)
		}
		return m, nil
	}
	if m.activeTabID() == "runners" {
		if !m.runnerLogBounds().Contains(shapes.Point{Row: msg.Y, Col: msg.X}) {
			return m, nil
		}
		m.syncRunnerLogBox()
		switch msg.Button {
		case tea.MouseWheelUp:
			m.runnersWorkspace.runnerLogBox.ScrollUp(1)
		case tea.MouseWheelDown:
			m.runnersWorkspace.runnerLogBox.ScrollDown(1)
		}
		return m, nil
	}
	return m, nil
}

func (m Model) updateMouse(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseRight {
		return m.updateRightClick(msg)
	}
	if msg.Button != tea.MouseLeft {
		return m, nil
	}

	if m.launchWorkspace.state.ctxMenu != nil {
		// Check button hits (context menu items) first.
		if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
			if next, cmd, handled := m.pressAndHandleButtonHit(hit); handled {
				return next, cmd
			}
		}
		// Outside click closes the menu.
		p := shapes.Point{Row: msg.Y, Col: msg.X}
		if !m.launchWorkspace.state.ctxMenu.popover.Contains(p) {
			m.launchWorkspace.state.ctxMenu = nil
		}
		return m, nil
	}
	if m.contextMenu != nil {
		if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
			if next, cmd, handled := m.pressAndHandleButtonHit(hit); handled {
				next.contextMenu = nil
				return next, cmd
			}
		}
		p := shapes.Point{Row: msg.Y, Col: msg.X}
		if !m.contextMenu.popover.Contains(p) {
			m.contextMenu = nil
		}
		return m, nil
	}
	if m.launchWorkspace.state.dropdown != "" {
		if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
			if next, cmd, handled := m.pressAndHandleButtonHit(hit); handled {
				return next, cmd
			}
		}
		p := shapes.Point{Row: msg.Y, Col: msg.X}
		if popover, ok := m.wizardDropdownPopover(""); !ok || !popover.Contains(p) {
			m.launchWorkspace.state.dropdown = ""
		}
		return m, nil
	}
	if m.activeTabID() == "chat" && m.chatSettingsPopupOpen() {
		return m.updateChatMouse(msg.X, msg.Y)
	}

	if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok && strings.HasPrefix(hit.action, "wizard-") {
		if next, cmd, handled := m.pressAndHandleButtonHit(hit); handled {
			return next, cmd
		}
	}
	if next, cmd, ok := m.handleBottomBarAction(msg.X, msg.Y); ok {
		return next, cmd
	}
	if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
		if next, cmd, handled := m.pressAndHandleButtonHit(hit); handled {
			return next, cmd
		}
	}
	if m.activeTabID() == "wizard" && m.wizardSelectorAreaContains("", msg.X, msg.Y) {
		return m, nil
	}
	if next, cmd, ok := m.handleGlobalMenuClick(msg.X, msg.Y); ok {
		return next, cmd
	}

	switch m.activeTabID() {
	case "dashboard":
		return m.updateDashboardMouse(msg.X, msg.Y), nil
	case "wizard":
		return m.updateWizardMouse(msg.X, msg.Y)
	case "setup":
		return m.updateSetupMouse(msg.X, msg.Y), nil
	case "runners":
		return m.updateRunnersMouse(msg.X, msg.Y)
	case "chat":
		return m.updateChatMouse(msg.X, msg.Y)
	default:
		if runner, ok := m.activeRunner(); ok {
			return m.updateRunnerBodyMouse(runner, msg.X, msg.Y)
		}
		return m, nil
	}
}

// updateRightClick handles right-click events. On the wizard tab, if the
// click lands on a CLI option row, a context menu popover is opened.
func (m Model) updateRightClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if m.launchWorkspace.state.optionModal != nil || m.launchWorkspace.state.commandEdit != nil {
		return m, nil
	}
	if segment, ok := m.bottomActionAt(msg.X); ok && msg.Y == m.height-1 && strings.HasPrefix(segment.id, "app:") {
		app := strings.TrimPrefix(segment.id, "app:")
		return m.openContextMenu("app", app, appContextMenuTitle(app), []string{
			"Open",
		}, msg.X, msg.Y), nil
	}
	if runnerID, ok := m.runnerRowAt(msg.X, msg.Y); ok {
		return m.openContextMenu("runner", runnerID, "Runner "+runnerID, []string{
			"Start",
			"Stop",
			"Restart",
			"Edit Cmd",
			"Close",
		}, msg.X, msg.Y), nil
	}
	if sessionID, ok := m.chatSessionTabAt(msg.X, msg.Y); ok {
		return m.openContextMenu("chat", sessionID, "Chat", []string{
			"Select",
			"Rename",
			"New",
			"Change Runner",
			"Close",
		}, msg.X, msg.Y), nil
	}
	if m.activeTabID() != "wizard" {
		return m, nil
	}
	option, ok := m.wizardOptionFromMouse(msg.X, msg.Y)
	if !ok {
		return m, nil
	}

	width := 28
	overrides := m.launchWorkspace.state.optionOverrides
	value, hasOverride := overrides[option.ID]
	bodyLines := []string{
		"  Reset Option",
		"  Inspect Generated Argv",
	}
	body := strings.Join(bodyLines, "\n")

	popover := Popover{
		Title:  wizardOptionDisplayName(option),
		Body:   body,
		Width:  width,
		Height: len(bodyLines),
	}
	anchor := shapes.Rect{Row: msg.Y, Col: msg.X, Rows: 1, Cols: 1}
	viewport := shapes.Rect{Row: 0, Col: 0, Rows: m.height, Cols: m.width}
	popover.Layout(anchor, viewport)

	m2 := m
	m2.launchWorkspace.state.ctxMenu = &wizardContextMenu{
		option:  option,
		popover: popover,
	}
	// Derive the argv snippet for inspection.
	if hasOverride {
		flag := optionLabel(option)
		if value == "" {
			m2.launchWorkspace.state.ctxArgv = flag
		} else {
			m2.launchWorkspace.state.ctxArgv = flag + " " + value
		}
	} else {
		m2.launchWorkspace.state.ctxArgv = ""
	}
	return m2, nil
}

func (m Model) openContextMenu(kind string, payload string, title string, bodyLines []string, x int, y int) Model {
	popover := Popover{
		Title:  title,
		Body:   strings.Join(bodyLines, "\n"),
		Width:  24,
		Height: len(bodyLines),
	}
	anchor := shapes.Rect{Row: y, Col: x, Rows: 1, Cols: 1}
	viewport := shapes.Rect{Row: 0, Col: 0, Rows: m.height, Cols: m.width}
	popover.Layout(anchor, viewport)
	m.contextMenu = &contextActionMenu{kind: kind, payload: payload, popover: popover}
	return m
}

func (m Model) updateZombiePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	key := msg.Key()
	value := strings.ToLower(strings.TrimSpace(key.Text))
	if value == "" {
		value = strings.ToLower(strings.TrimSpace(msg.String()))
	}
	switch {
	case value == "y" || key.Code == tea.KeyEnter:
		next, cmd, _ := m.confirmZombieKill()
		return next, cmd
	case value == "n" || key.Code == tea.KeyEsc:
		return m.dismissZombiePrompt(), nil
	default:
		return m, nil
	}
}

// confirmZombieKill dismisses the prompt immediately and kills the candidate
// processes off the event loop. The modal owns the screen until the result
// message reports which ports were released.
func (m Model) confirmZombieKill() (Model, tea.Cmd, bool) {
	zombies := append([]zombieRunner(nil), m.zombiePrompt...)
	killer := m.killZombieRunner
	m.zombiePrompt = nil
	if killer == nil {
		m.notice = "no killable zombie runners; wizard will skip busy ports"
		return m, nil, true
	}
	targets := make([]zombieRunner, 0, len(zombies))
	for _, zombie := range zombies {
		if zombie.Killable && zombie.PID > 0 {
			targets = append(targets, zombie)
		}
	}
	if len(targets) == 0 {
		m.notice = "no killable zombie runners; wizard will skip busy ports"
		return m, nil, true
	}
	ctx := m.ctx
	return m, func() tea.Msg {
		result := zombieKillMsg{}
		for _, zombie := range targets {
			if err := killer(ctx, zombie); err != nil {
				result.failed++
				result.failedPorts = append(result.failedPorts, zombie.Port)
				continue
			}
			result.killed++
			result.killedPorts = append(result.killedPorts, zombie.Port)
		}
		return result
	}, true
}

func (m Model) dismissZombiePrompt() Model {
	m.zombiePrompt = nil
	m.notice = "zombie runner cleanup skipped; wizard will skip busy ports"
	return m
}

func (m Model) updateSetupConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch msg.Key().Code {
	case tea.KeyEnter:
		next, cmd, _ := m.confirmSetupMaintenance()
		return next, cmd
	case tea.KeyEsc:
		return m.dismissSetupConfirmation(), nil
	case tea.KeyBackspace:
		if m.setupWorkspace.setupConfirm != nil && m.setupWorkspace.setupConfirm.typed != "" {
			m.setupWorkspace.setupConfirm.typed = dropLastRune(m.setupWorkspace.setupConfirm.typed)
		}
		return m, nil
	default:
		if m.setupWorkspace.setupConfirm != nil {
			value := keyValue(msg)
			if value != "" {
				m.setupWorkspace.setupConfirm.typed += value
			}
		}
		return m, nil
	}
}

func (m Model) confirmSetupMaintenance() (Model, tea.Cmd, bool) {
	if m.setupWorkspace.setupConfirm == nil {
		return m, nil, false
	}
	if strings.TrimSpace(m.setupWorkspace.setupConfirm.typed) != m.setupWorkspace.setupConfirm.confirm {
		m.notice = "type " + m.setupWorkspace.setupConfirm.confirm + " to confirm"
		return m, nil, true
	}
	action := m.setupWorkspace.setupConfirm.action
	payload := m.setupWorkspace.setupConfirm.payload
	m.setupWorkspace.setupConfirm = nil

	// HTTP path when apiClient is configured.
	if m.apiClient != nil {
		switch action {
		case "factory-reset":
			return m, m.apiFactoryReset(), true
		case "runtime-delete":
			return m, m.apiDeleteRuntime(payload), true
		case "model-delete":
			return m, m.apiDeleteModel(payload), true
		default:
			return m, func() tea.Msg {
				return setupMaintenanceMsg{action: action, payload: payload, err: fmt.Errorf("unknown maintenance action")}
			}, true
		}
	}

	return m, func() tea.Msg {
		return setupMaintenanceMsg{action: action, payload: payload, err: fmt.Errorf("unknown maintenance action")}
	}, true
}

func (m Model) dismissSetupConfirmation() Model {
	m.setupWorkspace.setupConfirm = nil
	m.notice = "maintenance canceled"
	return m
}

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.activeTabID() == "chat" {
		value := msg.Key().Text
		if value == "" && len([]rune(msg.String())) == 1 {
			value = msg.String()
		}
		if m.chatComposerHandlesKey(msg) {
			return m.updateChatKey(msg)
		}
		if m.selectRuneTab(value) {
			return m, nil
		}
		if !chatKeyFallsThroughToGlobal(msg) {
			return m.updateChatKey(msg)
		}
	}
	if m.activeTabID() == "setup" {
		if next, cmd, ok := m.updateSetupKey(msg); ok {
			return next, cmd
		}
	}
	if m.activeTabID() == "install" {
		if next, cmd, ok := m.updateInstallKey(msg); ok {
			return next, cmd
		}
	}
	if m.activeTabID() == "runners" {
		if next, cmd, ok := m.updateRunnersKeyMsg(msg); ok {
			return next, cmd
		}
	}
	if m.activeTabID() == "benchmark" {
		if next, cmd, ok := m.updateBenchmarkKey(msg); ok {
			return next, cmd
		}
	}
	if m.managedScreen {
		if next, ok := m.updateScrollKey(msg); ok {
			return next, nil
		}
	}

	key := msg.Key()
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	if m.globalMenuOpen {
		switch key.Code {
		case tea.KeyEsc, tea.KeyF1:
			m.globalMenuOpen = false
			m.globalPaletteMenuOpen = false
			return m, nil
		default:
			return m, nil
		}
	}
	switch key.Code {
	case tea.KeyEsc:
		return m, nil
	case tea.KeyF1:
		m.globalMenuOpen = !m.globalMenuOpen
		m.globalPaletteMenuOpen = false
		return m, nil
	case tea.KeyRight:
		m.cycleTab(1)
		return m, nil
	case tea.KeyTab:
		if key.Mod.Contains(tea.ModShift) {
			m.cycleTab(-1)
		} else {
			m.cycleTab(1)
		}
		return m, nil
	case tea.KeyLeft:
		m.cycleTab(-1)
		return m, nil
	case tea.KeyBackspace, tea.KeyEnter:
		if m.activeTabID() == "wizard" && key.Code == tea.KeyEnter {
			next, cmd := m.startWizardRunnerTask()
			return next, cmd
		}
	}

	if msg.String() == "ctrl+h" {
		return m, nil
	}
	value := key.Text
	if value == "" && len([]rune(msg.String())) == 1 {
		value = msg.String()
	}
	if value == "" {
		return m, nil
	}
	if m.activeTabID() == "dashboard" {
		if next, cmd, ok := m.updateDashboardKey(value); ok {
			return next, cmd
		}
	}
	if m.selectRuneTab(value) {
		return m, nil
	}
	if m.activeTabID() == "wizard" {
		if value == "R" {
			m.resetWizardProfile()
			return m, nil
		}
		switch strings.ToLower(value) {
		case "t":
			m.toggleWizardRuntime()
			return m, nil
		case "b":
			m.cycleWizardVariant()
			return m, nil
		case "o":
			m.toggleWizardOffloadMode()
			return m, nil
		case "a":
			m.toggleWizardAdvanced()
			return m, nil
		case "m":
			m.setWizardRole("main")
			return m, nil
		case "e":
			m.setWizardRole("embedding")
			return m, nil
		case "r":
			m.setWizardRole("reranking")
			return m, nil
		case "k":
			if m.openApplicableWizardOption("cache-type-k") {
				return m, nil
			}
		case "c":
			m.openWizardCommandEdit()
			return m, nil
		case "n":
			m.cycleWizardModel(1)
			return m, nil
		case "p":
			m.cycleWizardModel(-1)
			return m, nil
		}
	}
	if m.activeTabID() == "install" {
		switch strings.ToLower(value) {
		case "k":
			if task, ok := m.firstCancellableSetupTask(); ok {
				return m.cancelSetupTask(task.ID, "setup cancellation requested"), nil
			}
			m.notice = "no cancellable setup task"
			return m, nil
		case "i":
			if candidate, ok := m.firstInstallableRuntimeCandidate(); ok {
				next, cmd, _ := m.startSetupRuntimeAction("install", candidate.Key)
				return next, cmd
			}
			m.notice = "no installable runtime"
			return m, nil
		case "s":
			if candidate, ok := m.firstSelectableRuntimeCandidate(); ok {
				next, cmd, _ := m.startSetupRuntimeAction("select", candidate.Key)
				return next, cmd
			}
			m.notice = "no installed runtime to select"
			return m, nil
		case "d":
			if request, ok := m.firstMissingModelDownloadRequest(); ok {
				next, cmd, _ := m.startSetupModelDownloads([]apidata.DownloadRequest{request})
				return next, cmd
			}
			m.notice = "no missing model"
			return m, nil
		case "a":
			next, cmd, _ := m.startSetupModelDownloads(m.defaultSetupModelDownloadRequests(m.setupSource()))
			return next, cmd
		case "r":
			next, cmd, _ := m.startSetupModelDownloads(m.missingRequiredModelDownloadRequests(m.setupSource()))
			return next, cmd
		case "n":
			m.setupWorkspace.setupEdit = m.newSecretSetupEdit("nextcloudSource", "Nextcloud source", setupSourceNoticeValue(m.setupWorkspace.setupSourceURL))
			return m, nil
		case "c":
			m.setupWorkspace.setupSourceURL = ""
			m.notice = "Nextcloud source cleared"
			return m, nil
		}
	}
	if m.activeTabID() == "setup" {
		switch strings.ToLower(value) {
		case "k":
			if task, ok := m.firstCancellableSetupTask(); ok {
				return m.cancelSetupTask(task.ID, "setup cancellation requested"), nil
			}
			m.notice = "no cancellable setup task"
			return m, nil
		case "p":
			next, cmd, _ := m.startSetupBackendProbe(false)
			return next, cmd
		case "f":
			next, cmd, _ := m.startSetupBackendProbe(true)
			return next, cmd
		}
	}
	if runner, ok := m.activeRunner(); ok {
		if value == "C" {
			m.runnersWorkspace.edit = newCommandLineRunnerEdit(runner)
			return m, nil
		}
		switch strings.ToLower(value) {
		case "b":
			backend := nextBackend(runner.Backend)
			return m, m.runnerUpdateCmd(
				runner,
				"backend",
				backend,
				apidata.RunnerPatch{Backend: backend},
			)
		case "p":
			m.runnersWorkspace.edit = newRunnerEdit(runner, "port", "Port", fallbackInt(runner.Port, ""), true)
			return m, nil
		case "h":
			m.runnersWorkspace.edit = newRunnerEdit(runner, "host", "Host", runner.Host, false)
			return m, nil
		case "i":
			m.runnersWorkspace.edit = newRunnerEdit(runner, "modelId", "Model ID", runner.ModelID, false)
			return m, nil
		case "m":
			m.runnersWorkspace.edit = newRunnerEdit(runner, "modelPath", "Model path", runner.ModelPath, false)
			return m, nil
		case "e":
			m.runnersWorkspace.edit = newRunnerEdit(runner, "executable", "Executable", runner.Executable, false)
			return m, nil
		case "u":
			m.runnersWorkspace.edit = newRunnerEdit(runner, "upstream", "Upstream", runner.Upstream, false)
			return m, nil
		case "f":
			m.runnersWorkspace.edit = newSecretRunnerEdit(runner, "huggingFaceToken", "HF token", "not shown")
			return m, nil
		case "l":
			launch := !runner.Launch
			value := "external"
			if launch {
				value = "managed"
			}
			return m, m.runnerUpdateCmd(
				runner,
				"launch",
				value,
				apidata.RunnerPatch{Launch: &launch},
			)
		case "v":
			verbose := !runner.Verbose
			return m, m.runnerUpdateCmd(
				runner,
				"verbose",
				strconv.FormatBool(verbose),
				apidata.RunnerPatch{Verbose: &verbose},
			)
		case "t":
			runtimeName := nextRuntime(runner.Runtime)
			return m, m.runnerUpdateCmd(
				runner,
				"runtime",
				runtimeName,
				apidata.RunnerPatch{Runtime: runtimeName},
			)
		case "o":
			role := nextRole(runner.Role)
			return m, m.runnerUpdateCmd(
				runner,
				"role",
				role,
				apidata.RunnerPatch{Role: role},
			)
		case "s":
			next, cmd, _ := m.startRunnerTask("start", runner.ID)
			return next, cmd
		case "x":
			next, cmd, _ := m.startRunnerTask("stop", runner.ID)
			return next, cmd
		case "r":
			next, cmd, _ := m.startRunnerTask("restart", runner.ID)
			return next, cmd
		case "c":
			next, cmd, _ := m.startRunnerTask("close", runner.ID)
			return next, cmd
		}
	}

	return m, nil
}

func chatKeyFallsThroughToGlobal(msg tea.KeyPressMsg) bool {
	switch msg.Key().Code {
	case tea.KeyEsc, tea.KeyF1, tea.KeyRight, tea.KeyTab, tea.KeyLeft:
		return true
	default:
		return false
	}
}

func (m Model) updateScrollKey(msg tea.KeyPressMsg) (Model, bool) {
	if panels := m.managedPanelPageRanges(); len(panels) > 0 {
		offsets := renderedPanelPageOffsets(panels, m.managedPanelBodyHeight())
		index := renderedPanelOffsetIndex(offsets, m.scrollOffset)
		switch msg.Key().Code {
		case tea.KeyUp, tea.KeyPgUp:
			index--
		case tea.KeyDown, tea.KeyPgDown:
			index++
		case tea.KeyHome:
			index = 0
		case tea.KeyEnd:
			index = len(offsets) - 1
		default:
			return m, false
		}
		m.scrollOffset = offsets[clampInt(index, 0, len(offsets)-1)]
		return m, true
	}
	switch msg.Key().Code {
	case tea.KeyUp:
		m.scrollOffset--
	case tea.KeyDown:
		m.scrollOffset++
	case tea.KeyPgUp:
		m.scrollOffset -= m.scrollPageSize()
	case tea.KeyPgDown:
		m.scrollOffset += m.scrollPageSize()
	case tea.KeyHome:
		m.scrollOffset = 0
	case tea.KeyEnd:
		m.scrollOffset = m.maxScrollOffset()
	default:
		return m, false
	}
	m.clampScrollOffset()
	return m, true
}

func (m Model) pageManagedPanel(delta int) Model {
	panels := m.managedPanelPageRanges()
	if len(panels) == 0 {
		return m
	}
	offsets := renderedPanelPageOffsets(panels, m.managedPanelBodyHeight())
	index := clampInt(renderedPanelOffsetIndex(offsets, m.scrollOffset)+delta, 0, len(offsets)-1)
	m.scrollOffset = offsets[index]
	return m
}

func (m Model) updateEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	edit := *m.runnersWorkspace.edit
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	key := msg.Key()
	switch key.Code {
	case tea.KeyEsc:
		m.runnersWorkspace.edit = nil
		return m, nil
	case tea.KeyBackspace:
		if len(m.runnersWorkspace.edit.value) > 0 {
			m.runnersWorkspace.edit.value = dropLastRune(m.runnersWorkspace.edit.value)
		}
		return m, nil
	case tea.KeyEnter:
		m.runnersWorkspace.edit = nil
		patch, value, err := runnerEditPatch(edit)
		if err != nil {
			return m, func() tea.Msg {
				return runnerUpdateMsg{
					field:  edit.field,
					value:  edit.value,
					runner: edit.runner,
					err:    err,
				}
			}
		}
		return m, m.runnerUpdateCmd(edit.runner, edit.field, value, patch)
	default:
		if msg.String() == "ctrl+h" {
			if len(m.runnersWorkspace.edit.value) > 0 {
				m.runnersWorkspace.edit.value = dropLastRune(m.runnersWorkspace.edit.value)
			}
			return m, nil
		}
		input := key.Text
		if input == "" || edit.numeric && !isDigits(input) {
			return m, nil
		}
		m.runnersWorkspace.edit.value += input
		return m, nil
	}
}

func (m Model) updateSetupEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	edit := *m.setupWorkspace.setupEdit
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	key := msg.Key()
	switch key.Code {
	case tea.KeyEsc:
		m.setupWorkspace.setupEdit = nil
		return m, nil
	case tea.KeyBackspace:
		if len(m.setupWorkspace.setupEdit.value) > 0 {
			m.setupWorkspace.setupEdit.value = dropLastRune(m.setupWorkspace.setupEdit.value)
		}
		return m, nil
	case tea.KeyEnter:
		return m.commitSetupEdit(), nil
	default:
		if msg.String() == "ctrl+h" {
			if len(m.setupWorkspace.setupEdit.value) > 0 {
				m.setupWorkspace.setupEdit.value = dropLastRune(m.setupWorkspace.setupEdit.value)
			}
			return m, nil
		}
		input := key.Text
		if input == "" || edit.numeric && !isDigits(input) {
			return m, nil
		}
		m.setupWorkspace.setupEdit.value += input
		return m, nil
	}
}

func (m Model) commitSetupEdit() Model {
	if m.setupWorkspace.setupEdit == nil {
		return m
	}
	edit := *m.setupWorkspace.setupEdit
	m.setupWorkspace.setupEdit = nil
	value, err := m.applySetupEdit(edit)
	if err != nil {
		switch edit.field {
		case "applicationHome":
			m.notice = "application home failed: " + err.Error()
		case "modelPath":
			m.notice = "model folder failed: " + err.Error()
		default:
			m.notice = fmt.Sprintf("setup source %s failed: %v", edit.field, err)
		}
		return m
	}
	switch edit.field {
	case "applicationHome":
		m.notice = "application home saved; restart required"
		if m.applicationHome.Source == "flag" || m.applicationHome.Source == "environment" {
			m.notice = "future application home saved; remove override and restart"
		}
	case "modelPath":
		m.notice = "model folder saved; restart required"
	default:
		m.notice = fmt.Sprintf("setup source %s %s", edit.field, value)
	}
	return m
}

func dropLastRune(value string) string {
	runes := []rune(value)
	if len(runes) == 0 {
		return ""
	}
	return string(runes[:len(runes)-1])
}
