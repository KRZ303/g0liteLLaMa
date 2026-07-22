package tui

import (
	"fmt"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/tui/shapes"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type DashboardPage struct {
	model Model
	view  string
	hits  []buttonHit
}

func (m Model) dashboardPage() DashboardPage {
	return m.dashboardPageForView(m.dashboardView())
}

func (m Model) dashboardPageForView(view string) DashboardPage {
	page := DashboardPage{model: m, view: view}
	page.hits = page.buildHits()
	return page
}
func (p *DashboardPage) Layout(shapes.Rect) {}
func (p DashboardPage) Bounds() shapes.Rect { return pageBounds(p.model) }
func (p DashboardPage) View() string        { return p.view }
func (p DashboardPage) Hits() []buttonHit   { return append([]buttonHit{}, p.hits...) }
func (p DashboardPage) Hit(row, col int) string {
	return hitActionAt(p.hits, row, col)
}
func (p *DashboardPage) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		_, cmd, _ := p.model.updateDashboardKey(keyValue(msg))
		return cmd
	case tea.MouseClickMsg:
		if hit, ok := pageButtonHitAt(p.hits, msg.X, msg.Y); ok {
			_, cmd, _ := p.model.handleButtonHit(hit)
			return cmd
		}
		_, cmd := p.model.updateDashboardMouse(msg.X, msg.Y), tea.Cmd(nil)
		return cmd
	}
	return nil
}

func (p DashboardPage) buildHits() []buttonHit {
	return dashboardRouteHits(p.model)
}

func dashboardRouteHits(m Model) []buttonHit {
	hits := []buttonHit{}
	status := panelSpec{"Status", m.dashboardStatusLines(), "45"}
	placements := m.panelGridPlacements(status)
	if m.dashboardWorkspace.dashboardRunnerDropdown != "" {
		placements = m.panelGridPlacements(status, panelSpec{
			roleDisplayName(m.dashboardWorkspace.dashboardRunnerDropdown) + " runners",
			m.runnerDropdownItemLines(m.dashboardWorkspace.dashboardRunnerDropdown),
			"205",
		})
	}
	if len(placements) == 0 {
		return nil
	}
	statusPlacement := placements[0]
	slotLine := "Runner slots        " + strings.Join([]string{
		m.dashboardRunnerSlotLine("main"),
		m.dashboardRunnerSlotLine("embedding"),
		m.dashboardRunnerSlotLine("reranking"),
	}, " | ")
	for _, role := range []string{"main", "embedding", "reranking"} {
		slot := m.dashboardRunnerSlotLine(role)
		start := strings.Index(slotLine, slot)
		if start < 0 {
			continue
		}
		row := m.contentScreenRow(statusPlacement.contentRow(2))
		if row >= 0 && len(m.runnersForRole(role)) > 0 {
			hitStart := statusPlacement.contentCol() + ansi.StringWidth(slotLine[:start])
			if role == "main" {
				hitStart = 0
			}
			hits = append(hits, buttonHit{
				action:  "dashboard-route-open",
				row:     row,
				start:   hitStart,
				end:     minInt(maxInt(1, m.width), statusPlacement.contentCol()+ansi.StringWidth(slotLine[:start+len(slot)])),
				payload: role,
			})
		}
	}
	if m.dashboardWorkspace.dashboardRunnerDropdown == "" || len(placements) < 2 {
		return hits
	}
	dropdownPlacement := placements[1]
	for index, runner := range m.runnersForRole(m.dashboardWorkspace.dashboardRunnerDropdown) {
		row := m.contentScreenRow(dropdownPlacement.contentRow(index))
		hits = append(hits, buttonHit{
			action:  "dashboard-route-runner",
			row:     row,
			start:   dropdownPlacement.contentCol(),
			end:     minInt(maxInt(1, m.width), dropdownPlacement.col+dropdownPlacement.width),
			payload: m.dashboardWorkspace.dashboardRunnerDropdown + ":" + runner.ID,
		})
	}
	return hits
}

func dashboardRouteLabel(role string) string {
	if role == "reranking" {
		return "rerank"
	}
	return role
}

func (m Model) updateDashboardMouse(x int, y int) Model {
	for _, hit := range dashboardRouteHits(m) {
		if hit.action == "dashboard-route-open" && y == hit.row && x >= hit.start && x < hit.end && len(m.runnersForRole(hit.payload)) > 1 {
			m.dashboardWorkspace.dashboardRunnerDropdown = hit.payload
			m.dashboardWorkspace.dashboardModelDropdown = ""
			return m
		}
	}
	if y != m.dashboardModelRow() {
		return m
	}
	switch {
	case x >= dashboardModelRerankX:
		m.dashboardWorkspace.dashboardModelDropdown = "reranking"
	case x >= dashboardModelEmbedX:
		m.dashboardWorkspace.dashboardModelDropdown = "embedding"
	case x >= dashboardModelMainX:
		m.dashboardWorkspace.dashboardModelDropdown = "main"
	default:
		m.dashboardWorkspace.dashboardModelDropdown = ""
	}
	return m
}

func (m Model) updateDashboardKey(value string) (Model, tea.Cmd, bool) {
	if m.dashboardWorkspace.dashboardRunnerDropdown != "" {
		index, err := strconv.Atoi(value)
		if err != nil {
			return m, nil, false
		}
		runners := m.runnersForRole(m.dashboardWorkspace.dashboardRunnerDropdown)
		if index < 1 || index > len(runners) {
			return m, nil, true
		}
		runner := runners[index-1]
		role := m.dashboardWorkspace.dashboardRunnerDropdown
		m.dashboardWorkspace.dashboardRunnerDropdown = ""
		return m, m.dashboardRouteCmd(role, runner), true
	}

	roleByKey := map[string]string{
		"m": "main",
		"e": "embedding",
		"r": "reranking",
	}
	role, ok := roleByKey[strings.ToLower(value)]
	if !ok || len(m.runnersForRole(role)) <= 1 {
		return m, nil, false
	}
	m.dashboardWorkspace.dashboardRunnerDropdown = role
	m.dashboardWorkspace.dashboardModelDropdown = ""
	return m, nil, true
}

func (m Model) dashboardModelRow() int {
	placements := m.panelGridPlacements(panelSpec{"Status", m.dashboardStatusLines(), "45"})
	if len(placements) == 0 {
		return -1
	}
	return m.contentScreenRow(placements[0].contentRow(3))
}

func (m Model) dashboardView() string {
	status := panelSpec{"Status", m.dashboardStatusLines(), "45"}
	if m.dashboardWorkspace.dashboardRunnerDropdown != "" {
		return m.panelGrid(
			status,
			panelSpec{
				roleDisplayName(m.dashboardWorkspace.dashboardRunnerDropdown) + " runners",
				m.runnerDropdownItemLines(m.dashboardWorkspace.dashboardRunnerDropdown),
				"205",
			},
		)
	}
	if m.dashboardWorkspace.dashboardModelDropdown == "" {
		return renderPanelSpec(status, m.width)
	}
	return m.panelGrid(
		status,
		panelSpec{
			roleDisplayName(m.dashboardWorkspace.dashboardModelDropdown) + " models",
			m.modelDropdownItemLines(m.dashboardWorkspace.dashboardModelDropdown),
			"205",
		},
	)
}

func (m Model) dashboardStatusLines() []string {
	return []string{
		fmt.Sprintf("Runners by runtime  LiteRT %d alive | llama.cpp %d alive", m.runtimeAliveCount("litert"), m.runtimeAliveCount("llamacpp")),
		fmt.Sprintf("Runners by role     Main %d alive | Embedding %d alive | Reranking %d alive", m.roleAliveCount("main"), m.roleAliveCount("embedding"), m.roleAliveCount("reranking")),
		"Runner slots        " + strings.Join([]string{
			m.dashboardRunnerSlotLine("main"),
			m.dashboardRunnerSlotLine("embedding"),
			m.dashboardRunnerSlotLine("reranking"),
		}, " | "),
		fmt.Sprintf(
			"Models              Main %d | Embedding %d | Reranking %d",
			m.presentModelCount("main"),
			m.presentModelCount("embedding"),
			m.presentModelCount("reranking"),
		),
	}
}

func (m Model) dashboardRunnerSlotLine(role string) string {
	return m.runnerRoleSlotLine(role, false)
}

func (m Model) runnerRoleSlotLine(role string, forceChoose bool) string {
	runnerID := m.snapshot.Routes[role]
	runner, ok := m.runnerByID(runnerID)
	if forceChoose {
		runner, ok = m.selectedRunnerForRole(role)
	}
	value := "none"
	if ok {
		value = runner.ID + " " + runner.State
	}
	if (forceChoose && len(m.runnersForRole(role)) > 0) || len(m.runnersForRole(role)) > 1 {
		value += "  [choose]"
	}
	label := role
	if forceChoose && role == "reranking" {
		label = "rerank"
	}
	return label + " " + value
}

func (m Model) dashboardRunnerSlotPrefix(role string) string {
	return role + " "
}

func (m Model) runnersForRole(role string) []control.RunnerSnapshot {
	runners := []control.RunnerSnapshot{}
	for _, runner := range m.snapshot.Runners {
		if runner.Role == role {
			runners = append(runners, runner)
		}
	}
	return runners
}

func (m Model) runnerDropdownItemLines(role string) []string {
	runners := m.runnersForRole(role)
	if len(runners) == 0 {
		return []string{"No " + role + " runners."}
	}
	lines := make([]string, 0, len(runners))
	active := m.snapshot.Routes[role]
	for index, runner := range runners {
		marker := " "
		if runner.ID == active {
			marker = "●"
		}
		lines = append(lines, fmt.Sprintf("%s %d %s  %s  %s", marker, index+1, runner.ID, runner.State, runner.Runtime))
	}
	return lines
}

func (m Model) modelDropdownLines(role string) []string {
	title := roleDisplayName(role) + " models"
	return append([]string{title}, m.modelDropdownItemLines(role)...)
}

func (m Model) modelDropdownItemLines(role string) []string {
	lines := []string{}
	found := false
	for _, entry := range m.models {
		if entry.Role != role || entry.State != catalog.StatePresent {
			continue
		}
		found = true
		lines = append(lines, "• "+entry.ID+"  "+entry.Filename)
	}
	if !found {
		lines = append(lines, "No local "+role+" models.")
	}
	return lines
}

func roleDisplayName(role string) string {
	switch role {
	case "embedding":
		return "Embedding"
	case "reranking":
		return "Reranking"
	default:
		return "Main"
	}
}

func (m Model) signalBoardLines() []string {
	runningRunners := m.runningRunnerCount()
	totalRunners := len(m.snapshot.Runners)
	routedCount := len(m.snapshot.Routes)
	requiredModels, presentModels := m.requiredModelCounts()

	return []string{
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
			routeSignalGlyph(routedCount),
			fmt.Sprintf("%d wired", routedCount),
			routeSignalMeter(routedCount, totalRunners),
		),
		formatSignalLine(
			"Models",
			modelSignalGlyph(presentModels, requiredModels),
			fmt.Sprintf("%d/%d present", presentModels, requiredModels),
			modelSignalMeter(presentModels, requiredModels),
		),
		formatSignalLine(
			"Readiness",
			readinessSignalGlyph(m.backendReadiness),
			readinessSignalState(m.backendReadiness),
			readinessSignalMeter(m.backendReadiness),
		),
		formatSignalLine(
			"Logs",
			logSignalGlyph(len(m.logEntries)),
			fmt.Sprintf("%d cached", len(m.logEntries)),
			"latest: "+m.latestLogSource(),
		),
		"Next action  " + m.dashboardNextAction(),
		"Legend      ● ready  ◐ partial  ! attention",
	}
}

func (m Model) runningRunnerCount() int {
	running := 0
	for _, runner := range m.snapshot.Runners {
		if strings.EqualFold(runner.State, "running") {
			running++
		}
	}
	return running
}

func (m Model) requiredModelCounts() (int, int) {
	required := 0
	present := 0
	for _, entry := range m.models {
		if !entry.Required {
			continue
		}
		required++
		if entry.State == catalog.StatePresent {
			present++
		}
	}
	return required, present
}

func (m Model) latestLogSource() string {
	if len(m.logEntries) == 0 {
		return "none"
	}
	latest := m.logEntries[len(m.logEntries)-1]
	return latest.Source + "/" + latest.Stream
}

func (m Model) dashboardNextAction() string {
	for _, runner := range m.snapshot.Runners {
		if strings.EqualFold(runner.State, "running") {
			return fmt.Sprintf("open Runners and select %s or Setup for downloads", runner.ID)
		}
	}
	for _, runner := range m.snapshot.Runners {
		if strings.TrimSpace(runner.ID) != "" {
			return fmt.Sprintf("open Runners and select %s, then press s to start", runner.ID)
		}
	}
	return "open Launch and create a runner"
}

func (m Model) systemHealthLines() []string {
	configured := len(m.snapshot.Runners)
	routes := len(m.snapshot.Routes)
	running := 0
	for _, runner := range m.snapshot.Runners {
		if strings.EqualFold(runner.State, "running") {
			running++
		}
	}

	lines := []string{
		"Specs",
		formatKV("Runtime", statusBadge(m.runtime.State)),
		formatKV("Mode", fallback(m.runtime.Mode, "release")),
		formatKV("Version", fallback(m.runtime.Version, "unknown")),
		formatKV("Model", fallback(m.runtime.ModelID, "unconfigured")),
		formatKV("Model file", fallback(m.runtime.ModelFile, "not configured")),
		formatKV("Health", statusMeter(running, configured)),
		fmt.Sprintf("configured runners: %d", configured),
		fmt.Sprintf("runnable routes: %d", routes),
		formatKV("Logs", fmt.Sprintf("%d entries", len(m.logEntries))),
	}
	if m.runtime.Detail != "" {
		lines = append(lines, formatKV("Detail", m.runtime.Detail))
	}
	return lines
}

func (m Model) runtimeTopologyLines() []string {
	return []string{
		formatKV("g0liteLLaMa API", "127.0.0.1:9379 /g0litellama/v1/*"),
		formatKV("Control WS", "ws://127.0.0.1:9379/g0litellama/v1/ws"),
		formatKV("runtime upstream", fallback(m.runtime.Upstream, "unavailable")),
		formatKV("Executable", fallback(m.runtime.Executable, "not configured")),
		"api.request => g0liteLLaMa controllers => runner supervisor",
	}
}

func (m Model) topologyGraphLines() []string {
	lines := []string{
		"◉ API client",
		"│  api.request / ws://127.0.0.1:9379/g0litellama/v1/ws",
		"▼",
		"◆ g0liteLLaMa API",
		"│  127.0.0.1:9379 /g0litellama/v1/*",
		"▼",
		"◇ Runner supervisor",
		fmt.Sprintf("│  routes=%d runners=%d", len(m.snapshot.Routes), len(m.snapshot.Runners)),
	}

	if len(m.snapshot.Routes) == 0 {
		return append(lines,
			"└─ no routes wired",
			"Legend: ● running  ◐ configured  ! attention  ○ idle",
		)
	}

	keys := make([]string, 0, len(m.snapshot.Routes))
	for key := range m.snapshot.Routes {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for index, key := range keys {
		branch := "├─"
		detailPrefix := "│ "
		if index == len(keys)-1 {
			branch = "└─"
			detailPrefix = "  "
		}

		runnerID := m.snapshot.Routes[key]
		glyph := "○"
		upstream := "unavailable"
		if runner, ok := m.runnerByID(runnerID); ok {
			glyph = runnerStateGlyph(runner.State)
			upstream = fallback(runner.Upstream, "unavailable")
		}

		lines = append(
			lines,
			fmt.Sprintf("%s %s => %s %s", branch, key, glyph, runnerID),
			detailPrefix+" "+upstream,
		)
	}

	return append(lines, "Legend: ● running  ◐ configured  ! attention  ○ idle")
}

func (m Model) backendMatrixLines() []string {
	if len(m.snapshot.Runners) == 0 {
		return []string{"No runners configured."}
	}

	lines := make([]string, 0, 1+len(m.snapshot.Runners)*9)
	lines = append(lines, "Runnable backends - Runner backend cards")
	for index, runner := range m.snapshot.Runners {
		if index > 0 {
			lines = append(lines, "")
		}

		runtimeRole := fmt.Sprintf(
			"%s / %s",
			fallback(runner.Runtime, "runtime"),
			fallback(runner.Role, "role"),
		)
		lines = append(lines,
			fmt.Sprintf(
				"%s %s  %s",
				runnerStateGlyph(runner.State),
				runner.ID,
				statusBadge(runner.State),
			),
			formatKV("Runtime/Role", runtimeRole),
			formatKV("Backend", fallback(runner.Backend, "backend")),
			formatKV("Model", fallback(runner.ModelID, fallback(runner.ModelPath, "model"))),
			formatKV("Launch", runnerLaunchMode(runner)),
			formatKV("Health", runnerHealthMeter(runner)),
			formatKV("Route", fallback(runner.Upstream, "unavailable")),
			formatKV("Caps", capabilitiesLine(runner.Capabilities)),
		)
	}
	return lines
}

func (m Model) routeMapLines() []string {
	if len(m.snapshot.Routes) == 0 {
		return []string{"No route authority configured."}
	}

	keys := make([]string, 0, len(m.snapshot.Routes))
	for key := range m.snapshot.Routes {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		runnerID := m.snapshot.Routes[key]
		upstream := "unavailable"
		if runner, ok := m.runnerByID(runnerID); ok {
			upstream = fallback(runner.Upstream, "unavailable")
		}
		lines = append(lines, fmt.Sprintf("%s -> %s => %s", key, runnerID, upstream))
	}
	return lines
}

func (m Model) recentActivityLines(limit int) []string {
	if len(m.logEntries) == 0 {
		return []string{"No runtime output yet."}
	}

	start := len(m.logEntries) - limit
	if start < 0 {
		start = 0
	}
	lines := make([]string, 0, len(m.logEntries[start:]))
	for _, entry := range m.logEntries[start:] {
		lines = append(lines, formatLogEntry(entry))
	}
	return lines
}
