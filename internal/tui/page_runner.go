package tui

import (
	"fmt"
	"g0litellama/internal/control"
	"g0litellama/internal/tui/shapes"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type RunnerPage struct {
	model  Model
	runner control.RunnerSnapshot
	view   string
	hits   []buttonHit
}

func (m Model) runnerPage(runner control.RunnerSnapshot) RunnersPage {
	m.selectOverviewRunner(runner.ID)
	return m.runnersPageForView(m.runnersOverviewView())
}

func (m Model) runnerPageForView(view string, runner control.RunnerSnapshot) RunnerPage {
	page := RunnerPage{model: m, runner: runner, view: view}
	page.hits = page.buildHits()
	return page
}

func (p *RunnerPage) Layout(shapes.Rect) {}
func (p RunnerPage) Bounds() shapes.Rect { return pageBounds(p.model) }
func (p RunnerPage) View() string        { return p.view }
func (p RunnerPage) Hits() []buttonHit   { return append([]buttonHit{}, p.hits...) }
func (p RunnerPage) Hit(row, col int) string {
	return hitActionAt(p.hits, row, col)
}
func (p *RunnerPage) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		_, cmd := p.model.updateKey(msg)
		return cmd
	case tea.MouseClickMsg:
		if hit, ok := pageButtonHitAt(p.hits, msg.X, msg.Y); ok {
			_, cmd, _ := p.model.handleButtonHit(hit)
			return cmd
		}
		_, cmd := p.model.updateRunnerBodyMouse(p.runner, msg.X, msg.Y)
		return cmd
	}
	return nil
}

func (p RunnerPage) buildHits() []buttonHit {
	hits := p.model.runnerPageActionHits(p.runner)
	if p.model.runnersWorkspace.edit != nil && p.model.runnersWorkspace.edit.runner.ID == p.runner.ID {
		hits = append(hits, p.model.runnerPageEditHits(p.runner)...)
	}
	return hits
}

func (m Model) runnerPageActionHits(runner control.RunnerSnapshot) []buttonHit {
	for _, placement := range m.runnerPagePanelPlacements(runner) {
		if placement.spec.title == "Routes / Controls" {
			return runnerActionHitsAt(m, runner, m.contentScreenRow(placement.contentRow(4)), placement.contentCol())
		}
	}
	return nil
}

func (m Model) runnerPageEditHits(runner control.RunnerSnapshot) []buttonHit {
	for _, placement := range m.runnerPagePanelPlacements(runner) {
		if !strings.HasPrefix(placement.spec.title, "Editing ") {
			continue
		}
		row := m.contentScreenRow(placement.contentRow(len(placement.spec.lines) - 1))
		return []buttonHit{
			{action: "runner-edit-save", row: row, start: 0, end: maxInt(1, m.width/2), payload: runner.ID},
			{action: "runner-edit-cancel", row: row, start: maxInt(1, m.width/2), end: maxInt(1, m.width), payload: runner.ID},
		}
	}
	return nil
}

func (m Model) runnerPagePanelPlacements(runner control.RunnerSnapshot) []panelPlacement {
	panels := []panelSpec{
		{"Runner " + runner.ID, m.runnerSummaryLines(runner), "82"},
		{"Routes / Controls", m.runnerRouteControlLines(runner), "45"},
	}
	if editor := m.runnerEditorSpec(runner); editor.title != "" {
		panels = append(panels, editor)
	}
	return m.panelGridPlacements(panels...)
}

func runnerActionHitsAt(m Model, runner control.RunnerSnapshot, row int, col int) []buttonHit {
	start := col + ansi.StringWidth("Actions s ")
	items := []struct {
		gap  string
		spec actionButtonHitSpec
	}{
		{spec: actionButtonHitSpec{label: "Start", action: "runner-start", payload: runner.ID}},
		{gap: " x ", spec: actionButtonHitSpec{label: "Stop", action: "runner-stop", payload: runner.ID}},
		{gap: " r ", spec: actionButtonHitSpec{label: "Restart", action: "runner-restart", payload: runner.ID}},
		{gap: " C ", spec: actionButtonHitSpec{label: "Edit Cmd", action: "runner-edit-command", payload: runner.ID}},
		{gap: " c ", spec: actionButtonHitSpec{label: "Close", action: "runner-close", payload: runner.ID}},
	}
	if _, ok := m.cancellableRunnerTask(runner.ID); ok {
		items = append(items, struct {
			gap  string
			spec actionButtonHitSpec
		}{gap: " k ", spec: actionButtonHitSpec{label: "Cancel", action: "runner-task-cancel", payload: runner.ID}})
	}
	hits := make([]buttonHit, 0, len(items))
	pos := start
	for _, item := range items {
		pos += ansi.StringWidth(item.gap)
		actionHits := m.actionButtonHits(row, pos, "", item.spec)
		if len(actionHits) == 0 {
			continue
		}
		hits = append(hits, actionHits[0])
		pos = actionHits[0].end
	}
	return hits
}

func (m Model) runnerRouteControlRow(runner control.RunnerSnapshot, line int) int {
	top := 0
	if !m.usesWidePanelGrid() {
		top += viewLineCount(renderPanelSpec(panelSpec{"Runner " + runner.ID, m.runnerSummaryLines(runner), "82"}, m.width)) + 1
	}
	return m.contentScreenRow(panelContentRow(top, line))
}

func (m Model) runnerRouteControlColumn(runner control.RunnerSnapshot) int {
	if !m.usesWidePanelGrid() {
		return 0
	}
	left := renderPanelSpec(panelSpec{"Runner " + runner.ID, m.runnerSummaryLines(runner), "82"}, m.panelGridColumnWidth())
	return ansi.StringWidth(strings.Split(left, "\n")[0]) + panelGridColumnGap
}

func (m Model) updateRunnerBodyMouse(_ control.RunnerSnapshot, _ int, _ int) (tea.Model, tea.Cmd) {
	return m, nil
}

func newRunnerEdit(
	runner control.RunnerSnapshot,
	field string,
	label string,
	value string,
	numeric bool,
) *runnerEdit {
	return &runnerEdit{
		runner:  runner,
		field:   field,
		label:   label,
		current: value,
		value:   "",
		numeric: numeric,
	}
}

func newCommandLineRunnerEdit(runner control.RunnerSnapshot) *runnerEdit {
	current := runnerCommandLine(runner.Command)
	edit := newRunnerEdit(runner, "commandLine", "Command", current, false)
	edit.value = current
	return edit
}

func newSecretRunnerEdit(
	runner control.RunnerSnapshot,
	field string,
	label string,
	value string,
) *runnerEdit {
	edit := newRunnerEdit(runner, field, label, value, false)
	edit.secret = true
	return edit
}

func (m Model) runnerView(runner control.RunnerSnapshot) string {
	panels := []panelSpec{
		panelSpec{"Runner " + runner.ID, m.runnerSummaryLines(runner), "82"},
		panelSpec{"Routes / Controls", m.runnerRouteControlLines(runner), "45"},
	}
	if editor := m.runnerEditorSpec(runner); editor.title != "" {
		panels = append(panels, editor)
	}
	return joinPanels(
		m.panelGrid(panels...),
		renderPanelSpec(m.runnerTerminalSpec(runner), m.width),
	)
}

func (m Model) runnerSummaryLines(runner control.RunnerSnapshot) []string {
	lines := []string{
		formatKV("State", fallback(runner.State, "unknown")),
		formatKV("Runtime", fallback(runner.Runtime, "unknown")),
		formatKV("Role", fallback(runner.Role, "unknown")),
		formatKV("Backend", fallback(runner.Backend, "default")),
		formatKV("Model path", fallback(runner.ModelPath, "not configured")),
		formatKV("Model ID", fallback(runner.ModelID, "not configured")),
		formatKV("Upstream", fallback(runner.Upstream, "unavailable")),
		formatKV("PID", fallbackInt(runner.PID, "not running")),
		formatKV("Command", fallback(runnerCommandLine(runner.Command), "not configured")),
	}
	if runner.Detail != "" {
		lines = append(lines, formatKV("Detail", runner.Detail))
	}
	return lines
}

func (m Model) runnerRouteControlLines(runner control.RunnerSnapshot) []string {
	basePath := "/g0litellama/v1/runners/" + runner.ID
	lines := []string{
		formatKV("Route", runnerRoleRoute(runner.Role)),
		formatKV("Upstream", fallback(runner.Upstream, "unavailable")),
		formatKV("Models", endpointPath(runner.Upstream, "/v1/models")),
		"",
		"Actions " +
			"s " + m.renderActionButton("Start", "runner-start", runner.ID, false) + " " +
			"x " + m.renderActionButton("Stop", "runner-stop", runner.ID, false) + " " +
			"r " + m.renderActionButton("Restart", "runner-restart", runner.ID, false) + " " +
			"C " + m.renderActionButton("Edit Cmd", "runner-edit-command", runner.ID, false) + " " +
			"c " + m.renderActionButton("Close", "runner-close", runner.ID, false) + m.runnerCancelActionLine(runner),
		"POST " + basePath + "/start",
		"POST " + basePath + "/stop",
		"POST " + basePath + "/restart",
		"POST " + basePath + "/close",
	}
	switch runner.Role {
	case "main":
		lines = append(lines, "OpenAI ---- "+runnerRoleRoute(runner.Role))
	case "embedding":
		lines = append(lines, "OpenAI ---- "+runnerRoleRoute(runner.Role))
	case "reranking":
		lines = append(lines, "OpenAI ---- "+runnerRoleRoute(runner.Role))
	}
	return lines
}

func (m Model) runnerCancelActionLine(runner control.RunnerSnapshot) string {
	if _, ok := m.cancellableRunnerTask(runner.ID); ok {
		return " k " + m.renderActionButton("Cancel", "runner-task-cancel", runner.ID, false)
	}
	return ""
}

func (m Model) runnerSignalLines(runner control.RunnerSnapshot) []string {
	logCount := m.runnerLogCount(runner.ID)

	return []string{
		formatSignalLine(
			"State",
			runnerStateGlyph(runner.State),
			fallback(runner.State, "unknown"),
			runnerHealthMeter(runner),
		),
		formatSignalLine(
			"Route",
			runnerRouteGlyph(runner),
			fallback(runner.Role, "unknown"),
			runnerRoleRoute(runner.Role)+" -> "+fallback(runner.Upstream, "unavailable"),
		),
		formatSignalLine(
			"Process",
			runnerProcessGlyph(runner),
			runnerProcessState(runner),
			runnerLaunchMode(runner),
		),
		formatSignalLine(
			"Model",
			runnerModelGlyph(runner),
			fallback(runner.ModelID, "model"),
			fallback(runner.ModelPath, "not configured"),
		),
		formatSignalLine(
			"Caps",
			runnerCapabilitiesGlyph(runner),
			fmt.Sprintf("%d advertised", len(runner.Capabilities)),
			capabilitiesLine(runner.Capabilities),
		),
		formatSignalLine(
			"Logs",
			runnerLogsGlyph(runner, logCount),
			"seq "+fallbackUint(runner.LogSequence, "none"),
			fmt.Sprintf("cached entries: %d", logCount),
		),
		"Next action  " + runnerNextAction(runner),
		"Legend      ● ready  ◐ configured  ! attention",
	}
}

func (m Model) runnerLogCount(runnerID string) int {
	count := 0
	source := "runner:" + runnerID
	for _, entry := range m.logEntries {
		if entry.Source == source {
			count++
		}
	}
	return count
}

func (m Model) runnerHealthLines(runner control.RunnerSnapshot) []string {
	return []string{
		formatKV("State", statusBadge(runner.State)),
		formatKV("Runtime", fallback(runner.Runtime, "unknown")),
		formatKV("Role", fallback(runner.Role, "unknown")),
		formatKV("Backend", fallback(runner.Backend, "default")),
		formatKV("Launch", runnerLaunchMode(runner)),
		formatKV("Verbose", strconv.FormatBool(runner.Verbose)),
		formatKV("Process", fallbackInt(runner.PID, "not running")),
		formatKV("Health", runnerHealthMeter(runner)),
	}
}

func (m Model) runnerEndpointLines(runner control.RunnerSnapshot) []string {
	upstream := fallback(runner.Upstream, "unavailable")
	lines := []string{
		formatKV("Upstream", upstream),
		formatKV("Models", endpointPath(upstream, "/v1/models")),
	}
	switch runner.Role {
	case "main":
		lines = append(lines, formatKV("Chat", runnerRoleRoute(runner.Role)))
	case "embedding":
		lines = append(lines, formatKV("Embeddings", runnerRoleRoute(runner.Role)))
	case "reranking":
		lines = append(lines, formatKV("Rerank", runnerRoleRoute(runner.Role)))
	default:
		lines = append(lines, formatKV("OpenAI", runnerRoleRoute(runner.Role)))
	}
	return lines
}

func runnerOperationLines(runner control.RunnerSnapshot) []string {
	basePath := "/g0litellama/v1/runners/" + runner.ID
	runtimeRoleBackend := fmt.Sprintf(
		"%s / %s / %s",
		fallback(runner.Runtime, "runtime"),
		fallback(runner.Role, "role"),
		fallback(runner.Backend, "backend"),
	)

	return []string{
		fmt.Sprintf(
			"%s %s  %s",
			runnerStateGlyph(runner.State),
			runner.ID,
			statusBadge(runner.State),
		),
		"Model file -> Runtime -> Upstream -> Route",
		formatKV("Model file", fallback(runner.ModelPath, "not configured")),
		formatKV("Runtime", runtimeRoleBackend),
		formatKV("Upstream", fallback(runner.Upstream, "unavailable")),
		formatKV("API route", runnerRoleRoute(runner.Role)),
		"",
		"Controller parity:",
		"RunnerController.StartRunner / StopRunner / RestartRunner / CloseRunner / UpdateRunner",
		"WebSocket api.request parity:",
		"POST " + basePath + "/start",
		"POST " + basePath + "/stop",
		"POST " + basePath + "/restart",
		"POST " + basePath + "/close",
		"PATCH " + basePath,
	}
}

func runnerSettingsMatrixLines(runner control.RunnerSnapshot) []string {
	return []string{
		"Key  Setting       Current                         Patch/API",
		runnerSettingsMatrixLine(
			"b",
			"Backend",
			fallback(runner.Backend, "default"),
			"backend",
		),
		runnerSettingsMatrixLine(
			"p",
			"Port",
			fallbackInt(runner.Port, "auto"),
			"port",
		),
		runnerSettingsMatrixLine(
			"h",
			"Host",
			fallback(runner.Host, "127.0.0.1"),
			"host",
		),
		runnerSettingsMatrixLine(
			"i",
			"Model ID",
			fallback(runner.ModelID, "not configured"),
			"modelId",
		),
		runnerSettingsMatrixLine(
			"m",
			"Model path",
			fallback(runner.ModelPath, "not configured"),
			"modelPath",
		),
		runnerSettingsMatrixLine(
			"e",
			"Executable",
			fallback(runner.Executable, "auto-discover"),
			"executable",
		),
		runnerSettingsMatrixLine(
			"u",
			"Upstream",
			fallback(runner.Upstream, "unavailable"),
			"upstream",
		),
		runnerSettingsMatrixLine(
			"C",
			"Command",
			fallback(runnerCommandLine(runner.Command), "not configured"),
			"commandLine",
		),
		runnerSettingsMatrixLine(
			"f",
			"HF token",
			"not shown",
			"huggingFaceToken",
		),
		runnerSettingsMatrixLine(
			"l",
			"Launch",
			runnerLaunchMode(runner),
			"launch",
		),
		runnerSettingsMatrixLine(
			"v",
			"Verbose",
			strconv.FormatBool(runner.Verbose),
			"verbose",
		),
		runnerSettingsMatrixLine(
			"t",
			"Runtime",
			fallback(runner.Runtime, "unknown"),
			"runtime",
		),
		runnerSettingsMatrixLine(
			"o",
			"Role",
			fallback(runner.Role, "unknown"),
			"role",
		),
		"PATCH /g0litellama/v1/runners/" + runner.ID,
	}
}

func runnerSettingsMatrixLine(
	key string,
	setting string,
	current string,
	patchField string,
) string {
	return fmt.Sprintf(
		"%-4s %-13s %-31s %s -> RunnerController.UpdateRunner",
		key,
		setting,
		current,
		patchField,
	)
}

func (m Model) runnerControlLines(runner control.RunnerSnapshot) []string {
	basePath := "/g0litellama/v1/runners/" + runner.ID
	return []string{
		"Controls",
		"Actions",
		"s Start   x Stop   r Restart   C Edit Cmd   c Close",
		"POST " + basePath + "/start",
		"POST " + basePath + "/stop",
		"POST " + basePath + "/restart",
		"POST " + basePath + "/close",
		"",
		"Edit settings",
		"Settings editor",
		"b Backend CPU/GPU   l Launch managed/external   v Verbose",
		"t Runtime   o Role",
		"p Port   h Host   i Model ID   C Command",
		"m Model path   e Executable   u Upstream   f HF token",
		"PATCH " + basePath,
	}
}

func runnerCapabilityLines(runner control.RunnerSnapshot) []string {
	if len(runner.Capabilities) == 0 {
		return []string{"none advertised"}
	}

	keys := make([]string, 0, len(runner.Capabilities))
	for key := range runner.Capabilities {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+runner.Capabilities[key])
	}
	return lines
}

func (m Model) runnerLogLines(runnerID string, limit int) []string {
	filtered := make([]control.LogEntry, 0, len(m.logEntries))
	source := "runner:" + runnerID
	for _, entry := range m.logEntries {
		if entry.Source == source {
			filtered = append(filtered, entry)
		}
	}
	if len(filtered) == 0 {
		return []string{"No runner logs yet."}
	}

	start := 0
	if limit > 0 {
		start = len(filtered) - limit
		if start < 0 {
			start = 0
		}
	}
	lines := make([]string, 0, len(filtered[start:]))
	for _, entry := range filtered[start:] {
		lines = append(lines, formatLogEntry(entry))
	}
	return lines
}

func (m Model) runnerTerminalSpec(runner control.RunnerSnapshot) panelSpec {
	return panelSpec{
		title: "Terminal / Logs",
		lines: m.runnerTerminalLines(runner),
		color: "244",
	}
}

func (m Model) runnerTerminalLines(runner control.RunnerSnapshot) []string {
	lines := []string{
		formatKV("Command", fallback(runnerCommandLine(runner.Command), "not configured")),
		"",
	}
	lines = append(lines, m.runnerLogLines(runner.ID, runnerTerminalLogLimit)...)
	return lines
}

func (m *Model) syncRunnerLogBox() {
	runner, ok := m.selectedOverviewRunner()
	if !ok {
		m.runnersWorkspace.selectedRunnerID = ""
		m.runnersWorkspace.runnerLogBox = ScrollBox{Pinned: true}
		return
	}
	if m.runnersWorkspace.selectedRunnerID != "" && m.runnersWorkspace.selectedRunnerID != runner.ID {
		m.runnersWorkspace.runnerLogBox = ScrollBox{Pinned: true}
	}
	if m.runnersWorkspace.selectedRunnerID == "" || m.runnersWorkspace.selectedRunnerID != runner.ID {
		m.runnersWorkspace.selectedRunnerID = runner.ID
	}
	m.runnersWorkspace.runnerLogBox.ViewLines = m.runnerLogViewLines()
	m.runnersWorkspace.runnerLogBox.SetLines(m.runnerLogBoxLines(runner))
}
func (m Model) runnerLogBoxView(runner control.RunnerSnapshot) string {
	box := m.runnersWorkspace.runnerLogBox
	box.ViewLines = m.runnerLogViewLines()
	box.ContentBg = win98ButtonFace
	box.SetLines(m.runnerLogBoxLines(runner))
	lines := append(
		[]string{"Terminal / Logs " + runner.ID + "  Up/Down PgUp/PgDn Home/End"},
		strings.Split(box.View(m.runnerLogContentWidth()), "\n")...,
	)
	return renderBox(lines, "244", m.width)
}

func (m Model) runnerLogBoxLines(runner control.RunnerSnapshot) []string {
	lines := []string{
		formatKV("Command", fallback(runnerCommandLine(runner.Command), "not configured")),
		"",
	}
	lines = append(lines, m.runnerLogLines(runner.ID, 0)...)
	width := m.runnerLogContentWidth()
	wrapped := make([]string, 0, len(lines))
	for _, line := range lines {
		wrapped = append(wrapped, wrapRenderedText(line, width)...)
	}
	return wrapped
}

func (m Model) runnerLogViewLines() int {
	if m.height <= 0 {
		return 8
	}
	return clampInt(m.height/3, 4, 12)
}

func (m Model) runnerLogContentWidth() int {
	return maxInt(1, panelBodyWidth(m.width)-3)
}

func (m Model) runnerLogBounds() shapes.Rect {
	runner, ok := m.selectedOverviewRunner()
	if !ok {
		return shapes.Rect{}
	}
	top := m.contentScreenRow(m.runnerLogBoxTopLocal(runner) + 1)
	return shapes.Rect{Row: top, Col: 0, Rows: m.runnerLogViewLines() + 2, Cols: maxInt(1, m.width)}
}

func (m Model) runnerEditorView(runner control.RunnerSnapshot) string {
	return renderPanelSpec(m.runnerEditorSpec(runner), 0)
}

func (m Model) runnerEditorSpec(runner control.RunnerSnapshot) panelSpec {
	if m.runnersWorkspace.edit == nil || m.runnersWorkspace.edit.runner.ID != runner.ID {
		return panelSpec{}
	}
	newValue := m.runnersWorkspace.edit.value
	if m.runnersWorkspace.edit.secret {
		newValue = secretEditValue(m.runnersWorkspace.edit.value)
	}
	return panelSpec{
		"Editing " + m.runnersWorkspace.edit.label + " for " + runner.ID,
		[]string{
			formatKV("Current", fallback(m.runnersWorkspace.edit.current, "not configured")),
			"",
			"New value",
			newValue,
			"Enter saves through PATCH /g0litellama/v1/runners/{id}; Esc cancels.",
		},
		"205",
	}
}
