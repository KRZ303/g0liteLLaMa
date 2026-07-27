package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	widePanelGridMinWidth   = 150
	panelGridColumnGap      = 2
	runnerTerminalLogLimit  = 10
	wizardCLIOptionPageSize = 8
	tabBoxWidth             = 16
	wizardOptionLabelWidth  = 13
	wizardOptionBoxWidth    = 12
	wizardCLICommandWidth   = 10
	wizardCLIValueWidth     = 15
)

type panelSpec struct {
	title string
	lines []string
	color string
}

type panelPlacement struct {
	spec  panelSpec
	row   int
	col   int
	width int
}

type renderedPanelRange struct {
	start int
	end   int
}

func (m Model) View() tea.View {
	content := m.viewContent()
	for _, submodel := range m.submodels {
		if submodel == nil {
			continue
		}
		content = submodel.View(m, content)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m Model) viewContent() string {
	var content string
	if m.managedScreen {
		if m.height <= 0 {
			content = m.managedStartupView()
		} else {
			content = m.managedScreenView()
		}
	} else {
		content = m.fullView()
	}
	if len(m.zombiePrompt) > 0 {
		content = joinPanels(m.zombiePromptView(), content)
	}
	if m.setupWorkspace.setupConfirm != nil {
		content = joinPanels(m.setupConfirmationView(), content)
	}
	if m.commandPalette.Open {
		content = m.applyCommandPaletteOverlay(content)
	}
	if m.setupWorkspace.setupEdit != nil {
		content = m.applySetupEditOverlay(content)
	}
	return m.screenFrame(content)
}

func (m Model) screenFrame(content string) string {
	if m.managedScreen {
		content = clipManagedScreenContent(content, m.width, m.height)
	}
	style := lipgloss.NewStyle().Background(lipgloss.Color(m.palette().backdrop))
	if m.width > 0 {
		style = style.Width(m.width)
	}
	return style.Render(content)
}

func (m Model) fullView() string {
	var builder strings.Builder
	builder.WriteString(m.headerView())
	builder.WriteString("\n")
	if alert := m.dataErrorView(); alert != "" {
		builder.WriteString(alert)
		builder.WriteString("\n")
	}
	builder.WriteString("\n")

	builder.WriteString(m.activeContentView())
	if m.launchWorkspace.state.commandEdit != nil {
		builder.WriteString("\n")
		builder.WriteString(renderPanelSpec(m.wizardCommandEditSpec(), m.width))
	}
	return m.applyWizardOptionOverlay(pinFooterToBottom(builder.String(), m.footerView(), m.height))
}

func (m Model) managedScreenView() string {
	top := m.managedTopView()
	footer := m.footerView()
	if m.activeTabID() == "chat" {
		bodyHeight := m.chatManagedBodyHeight(top, footer)
		if bodyHeight <= 0 {
			topHeight := m.height - viewLineCount(footer) - 2
			if topHeight < 0 {
				topHeight = 0
			}
			return fitLinesToHeight(joinPanels(sliceRenderedLines(top, 0, topHeight), footer), m.height)
		}
		chat := m.chatView()
		offset := 0
		if count := viewLineCount(chat); count > bodyHeight {
			offset = count - bodyHeight
		}
		visibleBody := fitLinesToHeight(sliceRenderedLines(chat, offset, bodyHeight), bodyHeight)
		return m.applyWizardOptionOverlay(pinFooterToBottomClipped(joinPanels(top, visibleBody), footer, m.height))
	}

	bodyHeight := managedBodyHeight(m.height, top, footer)
	if bodyHeight <= 0 {
		topHeight := m.height - viewLineCount(footer) - 2
		if topHeight < 0 {
			topHeight = 0
		}
		return fitLinesToHeight(joinPanels(sliceRenderedLines(top, 0, topHeight), footer), m.height)
	}

	body := m.scrollableBodyView()
	visibleBody := sliceRenderedLines(body, m.scrollOffset, bodyHeight)
	if panels := renderedPanelPageRanges(body, bodyHeight); m.usesManagedPanelPagingLayout() && len(renderedPanelPageOffsets(panels, bodyHeight)) > 1 {
		visibleBody = sliceRenderedPanelPage(body, m.scrollOffset, bodyHeight, panels)
	}
	if strings.TrimSpace(visibleBody) == "" {
		visibleBody = mutedStyle.Render("No content in this pane.")
	}
	visibleBody = fitLinesToHeight(visibleBody, bodyHeight)

	return m.applyWizardOptionOverlay(pinFooterToBottomClipped(joinPanels(top, visibleBody), footer, m.height))
}

func (m Model) managedStartupView() string {
	content := []string{
		"Measuring terminal before drawing the TUI frame.",
		"Content will scroll inside the app, not the terminal.",
	}
	if m.connectionState != "" {
		content = append(content, "Connection: "+m.connectionState+" → "+m.connectionBaseURL)
	}
	return joinPanels(
		m.headerView(),
		renderPanel(
			"Managed screen",
			content,
			"45",
		),
	)
}

func (m Model) managedTopView() string {
	var builder strings.Builder
	builder.WriteString(m.headerView())
	if alert := m.dataErrorView(); alert != "" {
		builder.WriteString("\n")
		builder.WriteString(alert)
	}
	return builder.String()
}

// dataErrorPrefix marks the API-error row so tests and users can spot it.
const dataErrorPrefix = "! API error: "

// dataErrorView renders the last API-level failure from a background fetch or
// a user action. These errors mean the core answered, so F3 keeps them off the
// connection banner — without this row they were written and read by no view,
// and every API failure was silently swallowed. The row only exists while an
// error is set, so it costs no layout on the healthy path.
func (m Model) dataErrorView() string {
	parts := make([]string, 0, 2)
	if err := strings.TrimSpace(m.dataError); err != "" {
		parts = append(parts, err)
	}
	if err := strings.TrimSpace(m.launchDiscoveryError); err != "" {
		parts = append(parts, err)
	}
	if len(parts) == 0 {
		return ""
	}
	text := dataErrorPrefix + strings.Join(parts, " | ")
	style := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color(win98ActiveTitleText)).
		Background(lipgloss.Color(win98Error)).
		Padding(0, 1)
	if m.width > 2 {
		text = truncateToWidth(text, m.width-2)
		style = style.Width(m.width)
	}
	return style.Render(text)
}

func (m Model) noticeView() string {
	notice := strings.TrimSpace(m.notice)
	if notice == "" {
		return ""
	}
	if m.width > 0 {
		notice = truncateToWidth(notice, maxInt(1, m.width-noticeStyle.GetHorizontalFrameSize()))
	}
	return noticeStyle.Render(notice)
}

func (m Model) activeContentView() string {
	switch m.activeTabID() {
	case "install":
		return m.installView()
	case "dashboard":
		return m.dashboardView()
	case "wizard":
		return m.wizardBaseView()
	case "setup":
		return m.setupView()
	case "runners":
		return m.runnersOverviewView()
	case "chat":
		return m.chatView()
	case "benchmark":
		return m.benchmarkView()
	default:
		if runner, ok := m.activeRunner(); ok {
			m.selectOverviewRunner(runner.ID)
			return m.runnersOverviewView()
		}
		return renderPanel("Runner", []string{"No runner selected."}, "196")
	}
}

func (m Model) usesWidePanelGrid() bool {
	return m.width >= widePanelGridMinWidth
}

func (m Model) panelGridColumnWidth() int {
	return (m.width - panelGridColumnGap) / 2
}

func panelContentRow(panelTop int, line int) int {
	return panelTop + 2 + line
}

func panelContentCol(panelCol int) int {
	return panelCol + 2
}

func (m Model) contentScreenRow(localRow int) int {
	row := m.contentTopRow() + localRow
	if m.managedScreen && m.activeTabID() != "chat" {
		row -= m.scrollOffset
	}
	return row
}

func (p panelPlacement) contentRow(line int) int {
	return p.row + 2 + line
}

func (p panelPlacement) contentCol() int {
	return panelContentCol(p.col)
}

func (m Model) panelGridPlacements(panels ...panelSpec) []panelPlacement {
	if !m.usesWidePanelGrid() {
		placements := make([]panelPlacement, 0, len(panels))
		row := 0
		for _, panel := range panels {
			rendered := renderPanelSpec(panel, m.width)
			if strings.TrimSpace(rendered) == "" {
				continue
			}
			placements = append(placements, panelPlacement{spec: panel, row: row, col: 0, width: m.width})
			row += viewLineCount(rendered) + 1
		}
		return placements
	}

	columnWidth := m.panelGridColumnWidth()
	columnBalanceHeights := [2]int{}
	columnRows := [2]int{}
	columnCounts := [2]int{}
	placements := make([]panelPlacement, 0, len(panels))
	for _, panel := range panels {
		rendered := renderPanelSpec(panel, columnWidth)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		columnIndex := 0
		if columnBalanceHeights[1] < columnBalanceHeights[0] {
			columnIndex = 1
		}
		if columnCounts[columnIndex] > 0 {
			columnBalanceHeights[columnIndex] += 2
			columnRows[columnIndex]++
		}
		col := 0
		if columnIndex == 1 {
			col = columnWidth + panelGridColumnGap
		}
		placements = append(placements, panelPlacement{
			spec:  panel,
			row:   columnRows[columnIndex],
			col:   col,
			width: columnWidth,
		})
		height := viewLineCount(rendered)
		columnBalanceHeights[columnIndex] += height
		columnRows[columnIndex] += height
		columnCounts[columnIndex]++
	}
	return placements
}

func (m Model) panelGrid(panels ...panelSpec) string {
	width := m.width
	if !m.usesWidePanelGrid() {
		rendered := make([]string, 0, len(panels))
		for _, panel := range panels {
			rendered = append(rendered, renderPanelSpec(panel, width))
		}
		return joinPanels(rendered...)
	}

	columnWidth := m.panelGridColumnWidth()
	columns := [2][]string{}
	columnHeights := [2]int{}
	for _, panel := range panels {
		rendered := renderPanelSpec(panel, columnWidth)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		columnIndex := 0
		if columnHeights[1] < columnHeights[0] {
			columnIndex = 1
		}
		if len(columns[columnIndex]) > 0 {
			columnHeights[columnIndex] += 2
		}
		columns[columnIndex] = append(columns[columnIndex], rendered)
		columnHeights[columnIndex] += viewLineCount(rendered)
	}

	left := joinPanels(columns[0]...)
	right := joinPanels(columns[1]...)
	if strings.TrimSpace(right) == "" {
		return left
	}
	if strings.TrimSpace(left) == "" {
		return right
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", panelGridColumnGap), right)
}

func renderPanelSpec(panel panelSpec, width int) string {
	if strings.TrimSpace(panel.title) == "" && len(panel.lines) == 0 {
		return ""
	}
	return renderPanelWidth(panel.title, panel.lines, panel.color, width)
}

func renderPanel(title string, lines []string, color string) string {
	return renderPanelWidth(title, lines, color, 0)
}

func renderBox(lines []string, color string, width int) string {
	body := strings.Join(lines, "\n")
	if strings.TrimSpace(body) == "" {
		body = " "
	}
	background := panelBackgroundForAccent(color)
	style := lipgloss.NewStyle().
		Border(panelBorder).
		BorderForeground(lipgloss.Color(color)).
		BorderBackground(lipgloss.Color(background)).
		Foreground(lipgloss.Color(win98WindowText)).
		Background(lipgloss.Color(background)).
		Padding(0, 1)
	if width > style.GetHorizontalFrameSize() {
		style = style.Width(panelInnerWidth(width))
	}
	return style.Render(body)
}

func renderMenuPanel(title string, lines []string, palette tuiPalette) string {
	return renderMenuPanelWidth(title, lines, palette, 0)
}

func renderMenuPanelWidth(title string, lines []string, palette tuiPalette, width int) string {
	body := strings.Join(lines, "\n")
	if strings.TrimSpace(body) == "" {
		body = "No data."
	}
	style := lipgloss.NewStyle().
		Border(panelBorder).
		BorderForeground(lipgloss.Color(palette.menu)).
		BorderBackground(lipgloss.Color(palette.footerBG)).
		Background(lipgloss.Color(palette.footerBG)).
		Foreground(lipgloss.Color(palette.footerFG)).
		Padding(0, 1)
	if width > style.GetHorizontalFrameSize() {
		style = style.Width(panelInnerWidth(width))
	}
	return style.Render(subtitleStyle.Render(title) + "\n" + body)
}

func renderPanelWidth(title string, lines []string, color string, width int) string {
	body := strings.Join(lines, "\n")
	if strings.TrimSpace(body) == "" {
		body = "No data."
	}
	background := panelBackgroundForAccent(color)
	style := lipgloss.NewStyle().
		Border(panelBorder).
		BorderForeground(lipgloss.Color(color)).
		BorderBackground(lipgloss.Color(background)).
		Foreground(lipgloss.Color(win98WindowText)).
		Background(lipgloss.Color(background)).
		Padding(0, 1)
	if width > style.GetHorizontalFrameSize() {
		style = style.Width(panelInnerWidth(width))
	}
	return style.Render(subtitleStyle.Background(lipgloss.Color(background)).Render(title) + "\n" + body)
}

func panelInnerWidth(width int) int {
	if width <= 4 {
		return 0
	}
	return width - 4
}

func panelBodyWidth(width int) int {
	return panelInnerWidth(panelInnerWidth(width))
}

func panelBackgroundForAccent(color string) string {
	switch color {
	case win98Workspace:
		return win98Workspace
	case win98ButtonDark:
		return win98ButtonShadow
	default:
		return win98ButtonFace
	}
}

func renderCommandRail(lines []string) string {
	return mutedStyle.Render(strings.Join(lines, "\n"))
}

func truncateToWidth(value string, width int) string {
	if width <= 0 || lipgloss.Width(value) <= width {
		return value
	}
	runes := []rune(value)
	for len(runes) > 0 && lipgloss.Width(string(runes)) > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes)
}

func wrapRenderedText(value string, width int) []string {
	if width <= 0 {
		return strings.Split(value, "\n")
	}
	return strings.Split(lipgloss.Wrap(value, width, ""), "\n")
}

func clipRenderedLine(value string, width int) string {
	if width <= 0 || ansi.StringWidth(value) <= width {
		return value
	}
	return ansi.Cut(value, 0, width)
}

func clipManagedScreenContent(value string, width int, height int) string {
	lines := strings.Split(value, "\n")
	if width > 0 {
		for i, line := range lines {
			lines[i] = clipRenderedLine(line, width)
		}
	}
	if height > 0 {
		if len(lines) > height {
			lines = lines[:height]
		}
		for len(lines) < height {
			lines = append(lines, "")
		}
	}
	return strings.Join(lines, "\n")
}

func centeredText(value string, width int) string {
	textWidth := lipgloss.Width(value)
	if width <= textWidth {
		return value
	}
	left := (width - textWidth) / 2
	right := width - textWidth - left
	return strings.Repeat(" ", left) + value + strings.Repeat(" ", right)
}

func padRight(value string, width int) string {
	textWidth := lipgloss.Width(value)
	if width <= textWidth {
		return truncateToWidth(value, width)
	}
	return value + strings.Repeat(" ", width-textWidth)
}

func padRightKnownWidth(value string, textWidth int, width int, background string) string {
	if width <= textWidth {
		return value
	}
	return value + styledGap(background, width-textWidth)
}

func styledGap(background string, width int) string {
	if width <= 0 {
		return ""
	}
	return lipgloss.NewStyle().
		Background(lipgloss.Color(background)).
		Render(strings.Repeat(" ", width))
}

func singleLineText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func wrapWords(prefix string, words []string, width int) []string {
	if len(words) == 0 {
		return nil
	}
	if width <= 0 {
		return []string{prefix + " " + strings.Join(words, " ")}
	}
	lines := []string{}
	current := prefix
	for _, word := range words {
		next := current + " " + word
		if lipgloss.Width(next) > width && current != prefix {
			lines = append(lines, current)
			current = strings.Repeat(" ", lipgloss.Width(prefix)) + " " + word
			continue
		}
		current = next
	}
	return append(lines, current)
}

func joinPanels(panels ...string) string {
	visible := make([]string, 0, len(panels))
	for _, panel := range panels {
		if strings.TrimSpace(panel) == "" {
			continue
		}
		visible = append(visible, panel)
	}
	return strings.Join(visible, "\n\n")
}

func joinChatPanels(panels ...string) string {
	visible := make([]string, 0, len(panels))
	for _, panel := range panels {
		if strings.TrimSpace(panel) == "" {
			continue
		}
		visible = append(visible, panel)
	}
	return strings.Join(visible, "\n")
}

func managedBodyHeight(totalHeight int, top string, footer string) int {
	bodyHeight := totalHeight - viewLineCount(top) - viewLineCount(footer) - 4
	if bodyHeight < 0 {
		return 0
	}
	return bodyHeight
}

func (m Model) scrollPageSize() int {
	pageSize := managedBodyHeight(m.height, m.managedTopView(), m.commandRailSizingView())
	if pageSize < 1 {
		return 1
	}
	return pageSize
}

func (m Model) maxScrollOffset() int {
	if panels := m.managedPanelPageRanges(); len(panels) > 0 {
		offsets := renderedPanelPageOffsets(panels, m.managedPanelBodyHeight())
		return offsets[len(offsets)-1]
	}
	bodyHeight := managedBodyHeight(m.height, m.managedTopView(), m.commandRailSizingView())
	if bodyHeight <= 0 {
		return 0
	}
	lineCount := viewLineCount(m.scrollableBodyView())
	if lineCount <= bodyHeight {
		return 0
	}
	return lineCount - bodyHeight
}

func (m Model) scrollStatusLine() string {
	bodyHeight := managedBodyHeight(m.height, m.managedTopView(), m.commandRailSizingView())
	totalLines := viewLineCount(m.scrollableBodyView())
	if bodyHeight <= 0 || totalLines <= bodyHeight {
		return "Scroll: content fits | Up/Down PgUp/PgDn Home/End"
	}
	startLine := clampInt(m.scrollOffset, 0, m.maxScrollOffset()) + 1
	endLine := minInt(startLine+bodyHeight-1, totalLines)
	return fmt.Sprintf(
		"Scroll: lines %d-%d/%d | Up/Down line | PgUp/PgDn page | Home/End",
		startLine,
		endLine,
		totalLines,
	)
}

func (m Model) commandRailSizingView() string {
	return m.footerView()
}

func (m Model) scrollableBodyView() string {
	body := m.activeContentView()
	if m.launchWorkspace.state.commandEdit != nil {
		body = joinPanels(body, renderPanelSpec(m.wizardCommandEditSpec(), m.width))
	}
	return body
}

func (m *Model) resetScroll() {
	m.scrollOffset = 0
}

func (m *Model) clampScrollOffset() {
	if panels := m.managedPanelPageRanges(); len(panels) > 0 {
		offsets := renderedPanelPageOffsets(panels, m.managedPanelBodyHeight())
		m.scrollOffset = offsets[renderedPanelOffsetIndex(offsets, m.scrollOffset)]
		return
	}
	m.scrollOffset = clampInt(m.scrollOffset, 0, m.maxScrollOffset())
}

func (m Model) managedPanelPageRanges() []renderedPanelRange {
	if !m.managedScreen || m.height <= 0 || m.activeTabID() == "chat" || m.globalMenuOpen || !m.usesManagedPanelPagingLayout() {
		return nil
	}
	panels := renderedPanelPageRanges(m.scrollableBodyView(), m.managedPanelBodyHeight())
	if len(renderedPanelPageOffsets(panels, m.managedPanelBodyHeight())) < 2 {
		return nil
	}
	return panels
}

func (m Model) usesManagedPanelPagingLayout() bool {
	return !m.usesWidePanelGrid() || m.activeTabID() == "install" || m.activeTabID() == "setup"
}

func (m Model) managedPanelBodyHeight() int {
	return managedBodyHeight(m.height, m.managedTopView(), "footer")
}

func (m Model) managedPanelInteractiveRows() (int, bool) {
	panels := m.managedPanelPageRanges()
	if len(panels) == 0 {
		return 0, false
	}
	bodyHeight := m.managedPanelBodyHeight()
	index := renderedPanelIndex(panels, m.scrollOffset)
	if panels[index].end+1-panels[index].start > bodyHeight {
		return maxInt(0, bodyHeight-1), true
	}
	visible := sliceRenderedPanelPage(m.scrollableBodyView(), m.scrollOffset, bodyHeight, panels)
	return viewLineCount(visible), true
}

func renderedPanelPageRanges(value string, height int) []renderedPanelRange {
	if height <= 0 || viewLineCount(value) <= height {
		return nil
	}
	lines := strings.Split(value, "\n")
	panels := make([]renderedPanelRange, 0)
	start := -1
	for row, line := range lines {
		plain := strings.TrimSpace(ansi.Strip(line))
		switch {
		case start < 0 && strings.HasPrefix(plain, "┌") && strings.HasSuffix(plain, "┐"):
			start = row
		case start >= 0 && strings.HasPrefix(plain, "└") && strings.HasSuffix(plain, "┘"):
			panels = append(panels, renderedPanelRange{start: start, end: row})
			start = -1
		}
	}
	if start >= 0 || len(panels) == 0 || panels[0].start != 0 || panels[len(panels)-1].end != len(lines)-1 {
		return nil
	}
	return panels
}

func renderedPanelPageOffsets(panels []renderedPanelRange, height int) []int {
	if height <= 0 {
		return nil
	}
	offsets := make([]int, 0, len(panels))
	contentRows := maxInt(1, height-3)
	for _, panel := range panels {
		if panel.end+1-panel.start <= height {
			offsets = append(offsets, panel.start)
			continue
		}
		contentLines := maxInt(1, panel.end-panel.start-2)
		for page := 0; page*contentRows < contentLines; page++ {
			offsets = append(offsets, panel.start+page*contentRows)
		}
	}
	return offsets
}

func renderedPanelOffsetIndex(offsets []int, offset int) int {
	index := 0
	for i, pageOffset := range offsets {
		if pageOffset > offset {
			break
		}
		index = i
	}
	return index
}

func renderedPanelIndex(panels []renderedPanelRange, offset int) int {
	index := 0
	for i, panel := range panels {
		if panel.start > offset {
			break
		}
		index = i
	}
	return index
}

func sliceRenderedPanelPage(value string, offset int, height int, panels []renderedPanelRange) string {
	lines := strings.Split(value, "\n")
	index := renderedPanelIndex(panels, offset)
	start := panels[index].start
	end := panels[index].end + 1
	if end-start > height {
		if height == 1 {
			return lines[start]
		}
		if height == 2 {
			return strings.Join(append([]string{lines[start]}, lines[end-1]), "\n")
		}
		contentStart := minInt(end-1, offset+2)
		contentEnd := minInt(end-1, contentStart+height-3)
		page := append([]string{}, lines[start:minInt(start+2, end-1)]...)
		page = append(page, lines[contentStart:contentEnd]...)
		return strings.Join(append(page, lines[end-1]), "\n")
	}
	for _, panel := range panels[index+1:] {
		if panel.end+1-start > height {
			break
		}
		end = panel.end + 1
	}
	return strings.Join(lines[start:end], "\n")
}

func sliceRenderedLines(value string, offset int, height int) string {
	if height <= 0 || value == "" {
		return ""
	}
	lines := strings.Split(value, "\n")
	offset = clampInt(offset, 0, maxInt(0, len(lines)-height))
	end := offset + height
	if end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[offset:end], "\n")
}

func fitLinesToHeight(value string, height int) string {
	if height <= 0 {
		return ""
	}
	lines := []string{}
	if value != "" {
		lines = strings.Split(value, "\n")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func pinFooterToBottom(body string, footer string, height int) string {
	if height <= 0 {
		return joinPanels(body, footer)
	}
	footerLines := strings.Split(footer, "\n")
	if len(footerLines) > height {
		return strings.Join(footerLines[len(footerLines)-height:], "\n")
	}
	bodyHeight := height - len(footerLines)
	bodyLines := []string{}
	if body != "" {
		bodyLines = strings.Split(body, "\n")
	}
	if len(bodyLines) > bodyHeight {
		return joinPanels(body, footer)
	}
	for len(bodyLines) < bodyHeight {
		bodyLines = append(bodyLines, "")
	}
	return strings.Join(append(bodyLines, footerLines...), "\n")
}

func pinFooterToBottomClipped(body string, footer string, height int) string {
	if height <= 0 {
		return joinPanels(body, footer)
	}
	footerLines := strings.Split(footer, "\n")
	if len(footerLines) > height {
		return strings.Join(footerLines[len(footerLines)-height:], "\n")
	}
	bodyHeight := height - len(footerLines)
	bodyLines := []string{}
	if body != "" {
		bodyLines = strings.Split(body, "\n")
	}
	if len(bodyLines) > bodyHeight {
		bodyLines = bodyLines[:bodyHeight]
	}
	for len(bodyLines) < bodyHeight {
		bodyLines = append(bodyLines, "")
	}
	return strings.Join(append(bodyLines, footerLines...), "\n")
}

func viewLineCount(value string) int {
	if value == "" {
		return 0
	}
	return strings.Count(value, "\n") + 1
}

func firstRenderedLine(value string) string {
	if value == "" {
		return ""
	}
	line, _, _ := strings.Cut(value, "\n")
	return line
}
func clampInt(value int, minimum int, maximum int) int {
	if maximum < minimum {
		return minimum
	}
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

func maxInt(left int, right int) int {
	if left > right {
		return left
	}
	return right
}

func strOrDefault(val, def string) string {
	if val == "" {
		return def
	}
	return val
}

func mapOrDefault(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func minInt(left int, right int) int {
	if left < right {
		return left
	}
	return right
}

func boolOnOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}

func formatKV(label string, value string) string {
	return fmt.Sprintf("%-14s %s", label+":", value)
}

func fallback(value string, fallbackValue string) string {
	if strings.TrimSpace(value) == "" {
		return fallbackValue
	}
	return value
}

func fallbackInt(value int, fallbackValue string) string {
	if value == 0 {
		return fallbackValue
	}
	return fmt.Sprintf("%d", value)
}

func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func fallbackUint(value uint64, fallbackValue string) string {
	if value == 0 {
		return fallbackValue
	}
	return fmt.Sprintf("%d", value)
}
func (m Model) zombiePromptView() string {
	lines := []string{"Zombie runners found. Kill?"}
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
			command += " (skip if not a known runner)"
		}
		lines = append(lines, fmt.Sprintf("PID %s - PORT %d%s", pid, zombie.Port, command))
	}
	lines = append(lines,
		m.renderActionButton("Yes", "zombie-kill", "", false)+" "+
			m.renderActionButton("No", "zombie-skip", "", false),
	)
	return renderPanel("Runner cleanup", lines, "214")
}

func (m Model) setupConfirmationView() string {
	if m.setupWorkspace.setupConfirm == nil {
		return ""
	}
	lines := append([]string{}, m.setupWorkspace.setupConfirm.body...)
	if m.setupWorkspace.setupConfirm.confirm != "" {
		lines = append(lines,
			"Type "+m.setupWorkspace.setupConfirm.confirm+" to confirm.",
			"Input: "+m.setupWorkspace.setupConfirm.typed,
		)
	}
	lines = append(lines,
		m.renderActionButton("Confirm", "setup-confirm-run", "", false)+" "+
			m.renderActionButton("Cancel", "setup-confirm-cancel", "", false),
	)
	return renderPanel(m.setupWorkspace.setupConfirm.title, lines, "214")
}
