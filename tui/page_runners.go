package tui

import (
	"fmt"
	"g0litellama/tui/shapes"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"g0litellama/tui/apidata"
)

type RunnersPage struct {
	model Model
	view  string
	hits  []buttonHit
}

func (m Model) runnersPage() RunnersPage {
	return m.runnersPageForView(m.runnersOverviewView())
}

func (m Model) runnersPageForView(view string) RunnersPage {
	page := RunnersPage{model: m, view: view}
	page.hits = page.buildHits()
	return page
}

func (p *RunnersPage) Layout(shapes.Rect) {}
func (p RunnersPage) Bounds() shapes.Rect { return pageBounds(p.model) }
func (p RunnersPage) View() string        { return p.view }
func (p RunnersPage) Hits() []buttonHit   { return append([]buttonHit{}, p.hits...) }
func (p RunnersPage) Hit(row, col int) string {
	return hitActionAt(p.hits, row, col)
}
func (p *RunnersPage) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		_, cmd, _ := p.model.updateRunnersKeyMsg(msg)
		return cmd
	case tea.MouseClickMsg:
		if hit, ok := pageButtonHitAt(p.hits, msg.X, msg.Y); ok {
			_, cmd, _ := p.model.handleButtonHit(hit)
			return cmd
		}
		_, cmd := p.model.updateRunnersMouse(msg.X, msg.Y)
		return cmd
	case tea.MouseWheelMsg:
		_, cmd := p.model.updateMouseWheel(msg)
		return cmd
	}
	return nil
}

func (p RunnersPage) buildHits() []buttonHit {
	hits := dashboardRouteHits(p.model)
	hits = append(hits, runnerRowHits(p.model)...)
	if runner, ok := p.model.selectedOverviewRunner(); ok {
		hits = append(hits, p.model.runnersDetailActionHits(runner)...)
		if p.model.runnersWorkspace.edit != nil && p.model.runnersWorkspace.edit.runner.ID == runner.ID {
			hits = append(hits, p.model.runnersDetailEditHits(runner)...)
		}
		hits = append(hits, buttonHit{
			action:  "runner-log",
			row:     p.model.contentScreenRow(p.model.runnerLogBoxTopLocal(runner) + 1),
			start:   0,
			end:     maxInt(1, p.model.width),
			payload: runner.ID,
		})
	}
	return visiblePageHits(p.model, hits)
}

func visiblePageHits(m Model, hits []buttonHit) []buttonHit {
	if m.width <= 0 || m.height <= 0 || !m.managedScreen {
		return hits
	}
	minRow := 0
	maxRow := m.height
	if m.activeTabID() != "chat" && m.launchWorkspace.state.ctxMenu == nil && m.launchWorkspace.state.optionModal == nil && m.launchWorkspace.state.commandEdit == nil {
		minRow = m.contentTopRow()
		maxRow = minInt(maxRow, m.contentTopRow()+managedBodyHeight(m.height, m.managedTopView(), m.footerView()))
		if rows, ok := m.managedPanelInteractiveRows(); ok {
			maxRow = minInt(maxRow, minRow+rows)
		}
	}
	visible := make([]buttonHit, 0, len(hits))
	for _, hit := range hits {
		if hit.row < minRow || hit.row >= maxRow || hit.start < 0 || hit.start >= m.width || hit.start >= hit.end {
			continue
		}
		if hit.end > m.width {
			hit.end = m.width
		}
		visible = append(visible, hit)
	}
	return visible
}

func runnerRowHits(m Model) []buttonHit {
	hits := make([]buttonHit, 0, len(m.snapshot.Runners))
	tableTop := m.runnerTableTopLocal()
	for index, runner := range m.snapshot.Runners {
		row := m.contentScreenRow(tableTop + 2 + index)
		hits = append(hits, buttonHit{
			action:  "runner-row",
			row:     row,
			start:   0,
			end:     maxInt(1, m.width),
			payload: runner.ID,
		})
	}
	return hits
}

func (m Model) updateRunnersKey(value string) (Model, tea.Cmd, bool) {
	if role := m.dashboardRouteRole(); role != "" {
		index, err := strconv.Atoi(value)
		if err != nil {
			return m, nil, false
		}
		runners := m.runnersForRole(role)
		if index < 1 || index > len(runners) {
			return m, nil, true
		}
		runner := runners[index-1]
		m = m.closeDashboardRoute()
		return m, m.dashboardRouteCmd(role, runner), true
	}
	roleByKey := map[string]string{
		"m": "main",
		"e": "embedding",
		"r": "reranking",
	}
	role, ok := roleByKey[strings.ToLower(value)]
	if !ok || len(m.runnersForRole(role)) == 0 {
		return m, nil, false
	}
	m = m.openDashboardRoute(role)
	return m, nil, true
}

func (m Model) updateRunnersKeyMsg(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if len(m.snapshot.Runners) > 0 {
		m.syncRunnerLogBox()
		switch msg.Key().Code {
		case tea.KeyUp:
			m.selectRelativeOverviewRunner(-1)
			return m, nil, true
		case tea.KeyDown:
			m.selectRelativeOverviewRunner(1)
			return m, nil, true
		case tea.KeyEnter:
			if runner, ok := m.selectedOverviewRunner(); ok {
				m.notice = "runner detail " + runner.ID
			}
			return m, nil, true
		case tea.KeyPgUp:
			m.runnersWorkspace.runnerLogBox.ScrollUp(m.runnersWorkspace.runnerLogBox.ViewLines)
			return m, nil, true
		case tea.KeyPgDown:
			m.runnersWorkspace.runnerLogBox.ScrollDown(m.runnersWorkspace.runnerLogBox.ViewLines)
			return m, nil, true
		case tea.KeyHome:
			m.runnersWorkspace.runnerLogBox.Pinned = false
			m.runnersWorkspace.runnerLogBox.Offset = 0
			return m, nil, true
		case tea.KeyEnd:
			m.runnersWorkspace.runnerLogBox.ScrollToBottom()
			return m, nil, true
		}
	}
	value := msg.Key().Text
	if value == "" && len([]rune(msg.String())) == 1 {
		value = msg.String()
	}
	if value == "C" {
		if runner, ok := m.selectedOverviewRunner(); ok {
			m.runnersWorkspace.edit = newCommandLineRunnerEdit(runner)
			return m, nil, true
		}
	}
	switch strings.ToLower(value) {
	case "n":
		m.selectRelativeOverviewRunner(1)
		return m, nil, true
	case "p":
		m.selectRelativeOverviewRunner(-1)
		return m, nil, true
	case "s":
		if runner, ok := m.selectedOverviewRunner(); ok {
			next, cmd, _ := m.startRunnerTask("start", runner.ID)
			return next, cmd, true
		}
	case "x":
		if runner, ok := m.selectedOverviewRunner(); ok {
			next, cmd, _ := m.startRunnerTask("stop", runner.ID)
			return next, cmd, true
		}
	case "r":
		if runner, ok := m.selectedOverviewRunner(); ok {
			next, cmd, _ := m.startRunnerTask("restart", runner.ID)
			return next, cmd, true
		}
	case "k":
		if runner, ok := m.selectedOverviewRunner(); ok {
			next, cmd := m.cancelRunnerTask(runner.ID)
			return next, cmd, true
		}
	case "c":
		if runner, ok := m.selectedOverviewRunner(); ok {
			next, cmd, _ := m.startRunnerTask("close", runner.ID)
			return next, cmd, true
		}
	case "l":
		m.runnersWorkspace.runnerLogBox.ScrollToBottom()
		m.notice = "runner logs focused"
		return m, nil, true
	default:
		return m.updateRunnersKey(value)
	}
	return m, nil, false
}

func (m Model) updateRunnersMouse(x int, y int) (tea.Model, tea.Cmd) {
	if id, ok := m.runnerRowAt(x, y); ok {
		m.pressedAction = "runner-row"
		m.pressedPayload = id
		m.selectOverviewRunner(id)
		return m, nil
	}
	for _, hit := range dashboardRouteHits(m) {
		if hit.action == "dashboard-route-open" && y == hit.row && x >= hit.start && x < hit.end && len(m.runnersForRole(hit.payload)) > 0 {
			m = m.openDashboardRoute(hit.payload)
			return m, nil
		}
	}
	return m, nil
}

func (m *Model) selectOverviewRunner(id string) {
	if _, ok := m.runnerByID(id); !ok {
		// The mirror snapshot has not caught up with this runner yet. Remember
		// the request; applyMirrorState replays it once the runner appears.
		m.pendingRunnerSelection = id
		return
	}
	m.pendingRunnerSelection = ""
	if m.runnersWorkspace.selectedRunnerID != id {
		m.runnersWorkspace.runnerLogBox = ScrollBox{Pinned: true}
	}
	m.runnersWorkspace.selectedRunnerID = id
	m.syncRunnerLogBox()
}

func (m *Model) selectRelativeOverviewRunner(delta int) {
	if len(m.snapshot.Runners) == 0 {
		return
	}
	current := m.selectedOverviewRunnerIndex()
	next := (current + delta) % len(m.snapshot.Runners)
	if next < 0 {
		next += len(m.snapshot.Runners)
	}
	m.selectOverviewRunner(m.snapshot.Runners[next].ID)
}

func (m Model) selectedOverviewRunnerIndex() int {
	for index, runner := range m.snapshot.Runners {
		if runner.ID == m.runnersWorkspace.selectedRunnerID {
			return index
		}
	}
	return 0
}

func (m Model) selectedOverviewRunner() (apidata.RunnerSnapshot, bool) {
	if len(m.snapshot.Runners) == 0 {
		return apidata.RunnerSnapshot{}, false
	}
	if runner, ok := m.runnerByID(m.runnersWorkspace.selectedRunnerID); ok {
		return runner, true
	}
	return m.snapshot.Runners[0], true
}

func (m Model) runnersOverviewView() string {
	dashboard := m.runnersDashboardView()
	if runner, ok := m.selectedOverviewRunner(); ok {
		return joinPanels(dashboard, m.runnerTableView(), m.runnerLogBoxView(runner), m.runnerDetailView(runner))
	}
	return dashboard
}

func (m Model) runnersDashboardView() string {
	overview := panelSpec{"Runners Overview", m.runnersOverviewLines(), "45"}
	if role := m.dashboardRouteRole(); role != "" {
		return m.panelGrid(
			overview,
			panelSpec{
				roleDisplayName(role) + " runners",
				m.runnerDropdownItemLines(role),
				"205",
			},
		)
	}
	return renderPanelSpec(overview, m.width)
}

func (m Model) runnerTableTopLocal() int {
	return viewLineCount(m.runnersDashboardView()) + 1
}

func (m Model) runnerLogBoxTopLocal(_ apidata.RunnerSnapshot) int {
	return m.runnerTableTopLocal() + viewLineCount(m.runnerTableView()) + 1
}

func (m Model) runnerDetailTopLocal(runner apidata.RunnerSnapshot) int {
	return m.runnerLogBoxTopLocal(runner) + viewLineCount(m.runnerLogBoxView(runner)) + 1
}

func (m Model) runnersDetailActionHits(runner apidata.RunnerSnapshot) []buttonHit {
	detailTop := m.runnerDetailTopLocal(runner)
	for _, placement := range m.runnerDetailPanelPlacements(runner) {
		if placement.spec.title == "Routes / Controls" {
			row := m.contentScreenRow(detailTop + placement.contentRow(4))
			return runnerActionHitsAt(m, runner, row, placement.contentCol())
		}
	}
	return nil
}

func (m Model) runnersDetailEditHits(runner apidata.RunnerSnapshot) []buttonHit {
	detailTop := m.runnerDetailTopLocal(runner)
	for _, placement := range m.runnerDetailPanelPlacements(runner) {
		if !strings.HasPrefix(placement.spec.title, "Editing ") {
			continue
		}
		row := m.contentScreenRow(detailTop + placement.contentRow(len(placement.spec.lines)-1))
		return []buttonHit{
			{action: "runner-edit-save", row: row, start: 0, end: maxInt(1, m.width/2), payload: runner.ID},
			{action: "runner-edit-cancel", row: row, start: maxInt(1, m.width/2), end: maxInt(1, m.width), payload: runner.ID},
		}
	}
	return nil
}

func (m Model) runnerDetailPanelPlacements(runner apidata.RunnerSnapshot) []panelPlacement {
	panels := []panelSpec{
		{"Runner " + runner.ID, m.runnerSummaryLines(runner), "82"},
		{"Routes / Controls", m.runnerRouteControlLines(runner), "45"},
	}
	if editor := m.runnerEditorSpec(runner); editor.title != "" {
		panels = append(panels, editor)
	}
	return m.panelGridPlacements(panels...)
}

func (m Model) runnersOverviewLines() []string {
	lines := []string{
		"Role defaults",
		m.runnerRoleSlotLine("main", true),
		m.runnerRoleSlotLine("embedding", true),
		m.runnerRoleSlotLine("reranking", true),
	}
	if len(m.snapshot.Runners) == 0 {
		return append(lines, "No runners yet.")
	}
	return lines
}

func (m Model) runnerTableView() string {
	return renderBox(m.runnerTableLines(), "205", m.width)
}

func (m Model) runnerTableLines() []string {
	if len(m.snapshot.Runners) == 0 {
		return []string{"No runners yet."}
	}
	lines := []string{
		"  ID       Runtime  Role       Backend State     Port  Route                 Task",
	}
	selected, _ := m.selectedOverviewRunner()
	for _, runner := range m.snapshot.Runners {
		marker := " "
		if runner.ID == selected.ID {
			marker = ">"
		}
		lines = append(lines, fmt.Sprintf(
			"%s %-8s %-8s %-10s %-7s %-9s %-5s %-21s %s",
			marker,
			truncateToWidth(runner.ID, 8),
			truncateToWidth(fallback(runner.Runtime, "-"), 8),
			truncateToWidth(fallback(runner.Role, "-"), 10),
			truncateToWidth(fallback(runner.Backend, "-"), 7),
			truncateToWidth(fallback(runner.State, "-"), 9),
			truncateToWidth(fallbackInt(runner.Port, "-"), 5),
			truncateToWidth(runnerRoleRoute(runner.Role), 21),
			m.runnerTaskSummary(runner),
		))
	}
	lines = append(lines, "Keys Up/Down select  Enter detail  l logs  s Start  x Stop  r Restart  C Edit Cmd  c Close")
	return lines
}

func (m Model) runnerTaskSummary(runner apidata.RunnerSnapshot) string {
	prefix := "runners." + runner.ID + "."
	if task, ok := m.taskByStatePathPrefix(prefix); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
		return string(task.Status)
	}
	return "-"
}

func (m Model) runnerDetailView(runner apidata.RunnerSnapshot) string {
	panels := []panelSpec{
		{"Runner " + runner.ID, m.runnerSummaryLines(runner), "82"},
		{"Routes / Controls", m.runnerRouteControlLines(runner), "45"},
	}
	if editor := m.runnerEditorSpec(runner); editor.title != "" {
		panels = append(panels, editor)
	}
	return m.panelGrid(panels...)
}
