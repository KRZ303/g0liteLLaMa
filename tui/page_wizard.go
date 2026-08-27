package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/tui/shapes"
)

type WizardPage struct {
	model Model
	view  string
	hits  []buttonHit
}

func (m Model) wizardPage() WizardPage {
	page := WizardPage{model: m}
	page.view = m.wizardBaseView()
	page.hits = page.buildHits()
	return page
}

func (m Model) wizardPageForView(view string) WizardPage {
	page := WizardPage{model: m, view: view}
	page.hits = page.buildHits()
	return page
}

func (p *WizardPage) Layout(shapes.Rect) {}

func (p WizardPage) Bounds() shapes.Rect {
	return shapes.Rect{Row: p.model.contentTopRow(), Col: 0, Rows: p.model.height, Cols: p.model.width}
}

func (p WizardPage) Hit(row, col int) string {
	for _, hit := range p.hits {
		if row == hit.row && col >= hit.start && col < hit.end {
			return hit.action
		}
	}
	return ""
}

func (p *WizardPage) Update(tea.Msg) tea.Cmd {
	return nil
}

func (p WizardPage) View() string {
	return p.view
}

func (p WizardPage) Hits() []buttonHit {
	return append([]buttonHit{}, p.hits...)
}

func (p WizardPage) buildHits() []buttonHit {
	m := p.model
	hits := []buttonHit{}

	if m.launchWorkspace.state.ctxMenu != nil {
		return m.wizardContextMenuHits()
	}
	if m.launchWorkspace.state.optionModal != nil {
		return m.optionModalHits()
	}
	if m.launchWorkspace.state.commandEdit != nil {
		return m.wizardCommandEditHits()
	}

	hits = append(hits, m.wizardSelectorHits("")...)
	if m.launchWorkspace.state.dropdown != "" {
		return append(hits, m.wizardDropdownHits()...)
	}

	hits = append(hits, m.wizardChoiceActionHits()...)
	hits = append(hits, m.wizardCLIOptionHits()...)
	hits = append(hits, m.wizardCommandPreviewHits()...)
	return hits
}

func (m Model) wizardContextMenuHits() []buttonHit {
	if m.launchWorkspace.state.ctxMenu == nil {
		return nil
	}
	entries := []string{"ctx-reset-option", "ctx-inspect-argv", "ctx-close"}
	hits := make([]buttonHit, 0, len(entries))
	for index, action := range entries {
		hits = append(hits, buttonHit{
			action: action,
			row:    m.launchWorkspace.state.ctxMenu.popover.Rect.Row + 2 + index,
			start:  m.launchWorkspace.state.ctxMenu.popover.Rect.Col + 1,
			end:    m.launchWorkspace.state.ctxMenu.popover.Rect.Right() - 1,
		})
	}
	return hits
}

func (m Model) optionModalHits() []buttonHit {
	if m.launchWorkspace.state.optionModal == nil {
		return nil
	}
	popover := m.launchWorkspace.state.optionModal.popover
	hits := []buttonHit{}
	bodyStartRow := popover.Rect.Row + 2
	if samples := wizardOptionSamples(m.launchWorkspace.state.optionModal.option); len(samples) > 0 {
		specs := make([]actionButtonHitSpec, 0, len(samples))
		for _, sample := range samples {
			specs = append(specs, actionButtonHitSpec{label: sample, action: "modal-sample", payload: sample})
		}
		for index, line := range strings.Split(popover.Body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(ansi.Strip(line)), "Samples:") {
				row := bodyStartRow + index
				hits = append(hits, m.actionButtonHits(row, popover.Rect.Col+1+ansi.StringWidth("Samples: "), " ", specs...)...)
				break
			}
		}
	}
	bodyLines := strings.Split(popover.Body, "\n")
	controlRow := bodyStartRow + len(bodyLines) - 1
	hits = append(hits, m.actionButtonHits(controlRow, popover.Rect.Col+1, " ",
		actionButtonHitSpec{label: "Save", action: "modal-save"},
		actionButtonHitSpec{label: "Reset", action: "modal-clear"},
		actionButtonHitSpec{label: "X", action: "modal-close"},
	)...)
	return hits
}

func (m Model) wizardCommandEditHits() []buttonHit {
	if m.launchWorkspace.state.commandEdit == nil {
		return nil
	}
	spec := m.wizardCommandEditSpec()
	row := m.contentScreenRow(viewLineCount(m.wizardBaseView()) + 1 + panelContentRow(0, len(spec.lines)-1))
	return m.actionButtonHits(row, 2, " ",
		actionButtonHitSpec{label: "Save", action: "wizard-command-save"},
		actionButtonHitSpec{label: "X", action: "wizard-command-close"},
	)
}

func (m Model) wizardDropdownHits() []buttonHit {
	popover, ok := m.wizardDropdownPopover("")
	if !ok {
		return nil
	}
	options := m.wizardDropdownOptions()
	hits := make([]buttonHit, 0, len(options))
	for index, option := range options {
		if option.disabled {
			continue
		}
		hits = append(hits, buttonHit{
			action:  "wizard-dropdown-" + m.launchWorkspace.state.dropdown,
			row:     popover.Rect.Row + 2 + index,
			start:   popover.Rect.Col,
			end:     popover.Rect.Right(),
			payload: option.payload,
		})
	}
	return hits
}

func (m Model) wizardChoiceActionHits() []buttonHit {
	placement, ok := m.wizardPanelPlacement("Launch Wizard")
	if !ok {
		return nil
	}
	hits := []buttonHit{}
	contentCol := placement.contentCol()
	selectorCount := len(m.wizardSelectorLines())
	backendRow := m.contentScreenRow(placement.contentRow(selectorCount))
	backendOptions := m.litertBackendOptions()
	backendLabel := "LiteRT backend"
	if m.launchWorkspace.state.runtime == "llamacpp" {
		backendOptions = m.llamaTypeOptions()
		backendLabel = "llama type"
	}
	backendSpecs := make([]actionButtonHitSpec, 0, len(backendOptions))
	for _, option := range backendOptions {
		backendSpecs = append(backendSpecs, actionButtonHitSpec{label: option, action: "wizard-backend", payload: option})
	}
	hits = append(hits, m.actionButtonHits(backendRow, contentCol+ansi.StringWidth(backendLabel)+1, " ", backendSpecs...)...)

	nextLine := selectorCount + 1
	devices := m.wizardDevices()
	if len(devices) > 0 {
		row := m.contentScreenRow(placement.contentRow(nextLine))
		specs := make([]actionButtonHitSpec, 0, len(devices))
		for index, device := range devices {
			specs = append(specs, actionButtonHitSpec{label: llamaDeviceLabel(device), action: "wizard-gpu", payload: strconv.Itoa(index)})
		}
		hits = append(hits, m.actionButtonHits(row, contentCol+ansi.StringWidth("device "), " ", specs...)...)
	}
	if len(devices) > 0 || m.wizardDeviceError() != "" {
		nextLine++
	}
	if m.wizardOffloadApplies() {
		if m.wizardEffectiveOffloadMode() != "custom" {
			row := m.contentScreenRow(placement.contentRow(nextLine))
			hits = append(hits, m.actionButtonHits(row, contentCol+ansi.StringWidth("offload "), " ",
				actionButtonHitSpec{label: "fit-to-memory", action: "wizard-offload", payload: "fit-to-memory"},
				actionButtonHitSpec{label: "offload-all", action: "wizard-offload", payload: "offload-all"},
			)...)
		}
		nextLine++
	}
	row := m.contentScreenRow(placement.contentRow(nextLine))
	hits = append(hits, m.actionButtonHits(row, contentCol+ansi.StringWidth("Advanced options "), " ",
		actionButtonHitSpec{label: m.wizardAdvancedButtonLabel(), action: "wizard-advanced-toggle"},
	)...)
	nextLine++
	row = m.contentScreenRow(placement.contentRow(nextLine))
	hits = append(hits, m.actionButtonHits(row, contentCol+ansi.StringWidth("Profile "), " ",
		actionButtonHitSpec{label: "Reset Profile", action: "wizard-profile-reset"},
	)...)
	startRow := m.contentScreenRow(placement.contentRow(len(m.wizardChoiceLines()) - 1))
	hits = append(hits, m.actionButtonHits(startRow, contentCol, "", actionButtonHitSpec{label: "START", action: "wizard-start"})...)
	return hits
}

func (m Model) wizardCLIOptionHits() []buttonHit {
	if !m.launchWorkspace.state.advancedOpen {
		return nil
	}
	placement, ok := m.wizardPanelPlacement("CLI Options")
	if !ok {
		return nil
	}
	hits := []buttonHit{}
	start := 0
	end := maxInt(1, m.width)
	if m.usesWidePanelGrid() {
		start = maxInt(0, placement.col-1)
		end = minInt(maxInt(1, m.width), placement.col+placement.width)
	}
	for index, option := range m.visibleWizardCLIOptions() {
		row := m.contentScreenRow(placement.contentRow(index))
		hits = append(hits, buttonHit{
			action:  "wizard-option",
			row:     row,
			start:   start,
			end:     end,
			payload: option.ID,
		})
	}
	if totalPages := m.wizardCLIOptionPageCount(); totalPages > 1 {
		lines := m.wizardCLIOptionLines()
		row := m.contentScreenRow(placement.contentRow(len(lines) - 1))
		prefix := fmt.Sprintf("Page %d/%d ", m.currentWizardOptionPage()+1, totalPages)
		page := m.currentWizardOptionPage()
		hits = append(hits, m.actionButtonHits(row, placement.contentCol()+ansi.StringWidth(prefix), " ",
			actionButtonHitSpec{label: "Previous page", action: "wizard-options-prev", disabled: page == 0},
			actionButtonHitSpec{label: "Next page", action: "wizard-options-next", disabled: page == totalPages-1},
		)...)
	}
	return hits
}

func (m Model) wizardCommandPreviewHits() []buttonHit {
	if !m.launchWorkspace.state.advancedOpen {
		return nil
	}
	placement, ok := m.wizardPanelPlacement("Command Preview")
	if !ok {
		return nil
	}
	start := placement.contentCol()
	hits := []buttonHit{{
		action: "wizard-command-edit",
		row:    m.contentScreenRow(placement.row + 1),
		start:  start,
		end:    minInt(maxInt(1, m.width), start+ansi.StringWidth("Command Preview")),
	}}
	for index := range m.wizardCommandPreviewLines() {
		hits = append(hits, buttonHit{
			action: "wizard-command-edit",
			row:    m.contentScreenRow(placement.contentRow(index)),
			start:  start,
			end:    minInt(maxInt(start+1, m.width), placement.col+placement.width),
		})
	}
	return hits
}

func (p WizardPage) HitTargets() HitRegistry {
	var registry HitRegistry
	for _, hit := range p.hits {
		registry.Add(shapes.Rect{Row: hit.row, Col: hit.start, Rows: 1, Cols: maxInt(1, hit.end-hit.start)}, hit.action)
	}
	return registry
}

func wizardPageActionHit(hits []buttonHit, action string) (buttonHit, bool) {
	for _, hit := range hits {
		if hit.action == action {
			return hit, true
		}
	}
	return buttonHit{}, false
}

func wizardPageContainsText(view string, text string) bool {
	return strings.Contains(ansi.Strip(view), text)
}
func (m Model) wizardSelectorHits(_ string) []buttonHit {
	selectors := []struct {
		kind   string
		label  string
		action string
	}{
		{kind: "runtime", label: "runtime", action: "wizard-runtime-open"},
		{kind: "role", label: "model role", action: "wizard-role-open"},
		{kind: "model", label: "model id", action: "wizard-model-open"},
	}
	placement, ok := m.wizardPanelPlacement("Launch Wizard")
	if !ok {
		return nil
	}
	contentCol := placement.contentCol()
	boxWidth := wizardSelectorBoxWidth(m.wizardContentWidth())
	singleLine := len(m.wizardSelectorLines()) == 1
	hits := []buttonHit{}
	for index, selector := range selectors {
		row := m.contentScreenRow(placement.contentRow(index))
		start := contentCol
		if singleLine {
			row = m.contentScreenRow(placement.contentRow(0))
			start += index * (boxWidth + 1)
		}
		hits = append(hits, buttonHit{
			action:  selector.action,
			row:     row,
			start:   start,
			end:     minInt(maxInt(1, m.width), start+boxWidth),
			payload: selector.kind,
		})
	}
	return hits
}

func (m Model) wizardSelectorAnchor(_ string, kind string) (shapes.Rect, bool) {
	for _, hit := range m.wizardSelectorHits("") {
		if hit.payload == kind {
			return shapes.Rect{Row: hit.row, Col: hit.start, Rows: 4, Cols: hit.end - hit.start}, true
		}
	}
	return shapes.Rect{}, false
}

func (m Model) wizardSelectorAreaContains(_ string, x int, y int) bool {
	placement, ok := m.wizardPanelPlacement("Launch Wizard")
	if !ok {
		return false
	}
	for _, hit := range m.wizardSelectorHits("") {
		if hit.row != y {
			continue
		}
		return x >= placement.col && x < placement.col+placement.width
	}
	return false
}

func (m Model) updateWizardMouse(x int, y int) (tea.Model, tea.Cmd) {
	if option, ok := m.wizardOptionFromMouse(x, y); ok {
		m.openOptionModal(option)
		return m, nil
	}
	if index, ok := m.wizardModelIndexFromMouse(x, y); ok {
		m.setWizardModelSelection(index)
		return m, nil
	}

	choiceOffset := y - panelContentRow(m.contentTopRow(), 0)
	switch {
	case choiceOffset >= 0 && choiceOffset <= 2:
		if x >= wizardRuntimeLlamaX {
			m.launchWorkspace.state.runtime = "llamacpp"
			m.launchWorkspace.state.backend = m.firstAvailableLlamaType()
		} else {
			m.launchWorkspace.state.runtime = "litert"
			m.launchWorkspace.state.backend = "cpu"
		}
		m.launchWorkspace.state.modelSelection = 0
		m.normalizeWizardSelection()
	case choiceOffset >= 3 && choiceOffset <= 5:
		m.setWizardVariantFromMouse(x)
	case choiceOffset >= 6 && choiceOffset <= 8:
		switch {
		case x >= wizardRoleRerankingX:
			m.setWizardRole("reranking")
		case x >= wizardRoleEmbeddingX:
			m.setWizardRole("embedding")
		case x >= wizardRoleMainX:
			m.setWizardRole("main")
		}
	case choiceOffset == 9:
		if x >= wizardStartX && x < wizardStartX+12 {
			next, cmd := m.startWizardRunnerTask()
			return next, cmd
		}
	}
	m.dispatchWizardState()
	return m, nil
}

func (m Model) wizardChoiceRow(line int) int {
	return panelContentRow(m.contentTopRow(), line)
}

func (m Model) wizardModelIndexFromMouse(x int, y int) (int, bool) {
	startX := 0
	startY := m.wizardLocalModelStartRow()
	if m.usesWidePanelGrid() {
		startX = m.panelGridColumnWidth() + panelGridColumnGap
	}
	if x < startX || y < startY {
		return 0, false
	}
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		return 0, false
	}
	index := y - startY
	if index < 0 || index >= len(candidates) {
		return 0, false
	}
	return index, true
}

func (m Model) wizardLocalModelStartRow() int {
	if placement, ok := m.wizardPanelPlacement("Local Models"); ok {
		return m.contentScreenRow(placement.contentRow(0))
	}
	return m.contentTopRow()
}

func (m Model) updateOptionModalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch msg.Key().Code {
	case tea.KeyEsc:
		m.launchWorkspace.state.optionModal = nil
		return m, nil
	case tea.KeyEnter:
		m.saveOptionModal()
		return m, nil
	}
	input, cmd := m.launchWorkspace.state.optionModal.input.Update(msg)
	m.launchWorkspace.state.optionModal.input = input
	m.refreshOptionModalBody()
	return m, cmd
}

func (m Model) updateOptionModalMouse(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	p := shapes.Point{Row: msg.Y, Col: msg.X}
	if m.launchWorkspace.state.optionModal.popover.Contains(p) {
		// Close button hit.
		if m.launchWorkspace.state.optionModal.popover.CloseHitTarget().Rect.Contains(p) {
			m.launchWorkspace.state.optionModal = nil
			return m, nil
		}
		// Check for save/reset/sample button hits (text-search for now).
		if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
			next, cmd, _ := m.pressAndHandleButtonHit(hit)
			return next, cmd
		}
		return m, nil
	}
	// Outside click closes.
	m.launchWorkspace.state.optionModal = nil
	return m, nil
}

func (m Model) updateWizardCommandEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch msg.Key().Code {
	case tea.KeyEsc:
		m.launchWorkspace.state.commandEdit = nil
		return m, nil
	case tea.KeyEnter:
		m.saveWizardCommandEdit()
		return m, nil
	}
	input, cmd := m.launchWorkspace.state.commandEdit.input.Update(msg)
	m.launchWorkspace.state.commandEdit.input = input
	return m, cmd
}

func (m Model) updateWizardCommandEditMouse(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
		next, cmd, _ := m.pressAndHandleButtonHit(hit)
		return next, cmd
	}
	return m, nil
}

func (m *Model) saveOptionModal() {
	if m.launchWorkspace.state.optionModal == nil {
		return
	}
	m.saveOptionModalValue(m.launchWorkspace.state.optionModal.input.Value())
}

func (m *Model) saveOptionModalValue(value string) {
	if m.launchWorkspace.state.optionModal == nil {
		return
	}
	value = strings.TrimSpace(value)
	if m.launchWorkspace.state.optionOverrides == nil {
		m.launchWorkspace.state.optionOverrides = map[string]string{}
	}
	if m.launchWorkspace.state.optionModal.option.ID == "gpu-decode-steps-per-sync" {
		if m.launchWorkspace.state.runtime != "litert" || m.launchWorkspace.state.backend != "gpu" || m.launchWorkspace.state.role != "main" {
			m.launchWorkspace.state.optionModal.error = "GPU decode steps are valid only for the LiteRT GPU main profile."
			m.refreshOptionModalBody()
			return
		}
		if validationError := validateGPUDecodeSteps(value); validationError != "" {
			m.launchWorkspace.state.optionModal.error = validationError
			m.refreshOptionModalBody()
			return
		}
		if value == "" {
			delete(m.launchWorkspace.state.optionOverrides, m.launchWorkspace.state.optionModal.option.ID)
			m.launchWorkspace.state.optionModal = nil
			m.dispatchWizardState()
			return
		}
	}
	if m.launchWorkspace.state.optionModal.option.Kind == "bool" && value == "" {
		delete(m.launchWorkspace.state.optionOverrides, m.launchWorkspace.state.optionModal.option.ID)
		m.launchWorkspace.state.optionModal = nil
		m.dispatchWizardState()
		return
	}
	m.launchWorkspace.state.optionOverrides[m.launchWorkspace.state.optionModal.option.ID] = value
	m.launchWorkspace.state.optionModal = nil
	m.dispatchWizardState()
}

func validateGPUDecodeSteps(value string) string {
	if value == "" {
		return ""
	}
	steps, err := strconv.Atoi(value)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) {
			return "GPU decode steps exceed the supported integer range."
		}
		return "GPU decode steps must be an integer."
	}
	if steps < 1 {
		return "GPU decode steps must be at least 1."
	}
	return ""
}

func (m *Model) saveWizardCommandEdit() {
	if m.launchWorkspace.state.commandEdit == nil {
		return
	}
	m.applyWizardCommandLine(m.launchWorkspace.state.commandEdit.input.Value())
	m.launchWorkspace.state.commandEdit = nil
}

func (m Model) wizardView() string {
	return m.wizardPage().View()
}

func (m Model) wizardBaseView() string {
	return m.panelGrid(m.wizardPanelSpecs()...)
}

func (m Model) wizardPanelPlacement(title string) (panelPlacement, bool) {
	for _, placement := range m.panelGridPlacements(m.wizardPanelSpecs()...) {
		if placement.spec.title == title {
			return placement, true
		}
	}
	return panelPlacement{}, false
}

func (m Model) wizardPanelSpecs() []panelSpec {
	launch := panelSpec{"Launch Wizard", m.wizardChoiceLines(), "214"}
	localModels := panelSpec{"Local Models", m.wizardLocalModelLines(), "45"}
	commandPreview := panelSpec{"Command Preview", m.wizardCommandPreviewLines(), "244"}
	panels := []panelSpec{launch, localModels}
	if m.launchWorkspace.state.advancedOpen {
		panels = append(panels, panelSpec{"CLI Options", m.wizardCLIOptionLines(), "82"})
		return append(panels, commandPreview)
	}
	if m.usesWidePanelGrid() {
		return append(panels, commandPreview)
	}
	return []panelSpec{launch, commandPreview, localModels}
}

func (m Model) wizardChoiceLines() []string {
	lines := m.wizardSelectorLines()
	lines = append(lines, m.wizardVariantToggleLine())
	if line := m.wizardGPUSelectorLine(); line != "" {
		lines = append(lines, line)
	}
	if line := m.wizardOffloadLine(); line != "" {
		lines = append(lines, line)
	}
	lines = append(lines, m.wizardAdvancedLine())
	lines = append(lines, m.wizardProfileResetLine())
	lines = append(lines, m.wizardStartLine())
	return lines
}

type wizardSelector struct {
	label string
	value string
}

func (m Model) wizardSelectorLines() []string {
	selectors := []wizardSelector{
		{label: "runtime", value: m.wizardRuntimeLabel() + " v"},
		{label: "model role", value: m.launchWorkspace.state.role + " v"},
		{label: "model id", value: m.wizardSelectedModelLabel() + " v"},
	}
	width := m.wizardContentWidth()
	boxWidth := wizardSelectorBoxWidth(width)
	gap := " "
	if width >= boxWidth*len(selectors)+len(selectors)-1 {
		boxes := make([]string, 0, len(selectors))
		for _, selector := range selectors {
			boxes = append(boxes, wizardSelectorBox(selector, boxWidth))
		}
		return []string{lipgloss.JoinHorizontal(lipgloss.Top, boxes[0], gap, boxes[1], gap, boxes[2])}
	}

	lines := make([]string, 0, len(selectors))
	for _, selector := range selectors {
		lines = append(lines, wizardSelectorBox(selector, minInt(boxWidth, width)))
	}
	return lines
}

func wizardSelectorBoxWidth(contentWidth int) int {
	if contentWidth >= 92 {
		return 30
	}
	if contentWidth >= 62 {
		return 24
	}
	return clampInt(contentWidth, 18, 20)
}

func wizardSelectorBox(selector wizardSelector, width int) string {
	inner := maxInt(1, width-2)
	text := truncateToWidth(selector.label+": "+selector.value, inner)
	style := lipgloss.NewStyle().
		Foreground(lipgloss.Color(win98WindowText)).
		Background(lipgloss.Color(win98ButtonLight))
	return style.Render(" " + padRight(text, inner) + " ")
}

func (m Model) wizardRuntimeLabel() string {
	if m.launchWorkspace.state.runtime == "llamacpp" {
		return "llama.cpp"
	}
	return "litert"
}

func (m Model) wizardSelectedModelLabel() string {
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		return "(none)"
	}
	index := clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
	return candidates[index].ID
}

func (m Model) wizardLocalModelLines() []string {
	lines := []string{}
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		return []string{"no local models match this runtime, variant, and role"}
	}
	selected := clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
	for index, entry := range candidates {
		prefix := "  "
		if index == selected {
			prefix = "> "
		}
		line := prefix + entry.Filename
		if index == selected {
			lines = append(lines, m.fullWidthWizardLine(
				lipgloss.NewStyle().
					Bold(true).
					Foreground(lipgloss.Color(m.palette().actionFG)).
					Background(lipgloss.Color(m.palette().modelSelected)),
				line,
			))
			continue
		}
		lines = append(lines, m.fullWidthWizardLine(
			lipgloss.NewStyle().
				Foreground(lipgloss.Color(win98MutedText)).
				Background(lipgloss.Color(m.palette().modelBG)),
			line,
		))
	}
	return lines
}

func (m Model) wizardCLIOptionLines() []string {
	options := m.visibleWizardCLIOptions()
	if len(options) == 0 {
		return []string{"no options for selected runtime/backend/role"}
	}
	lines := make([]string, 0, len(options)+1)
	for _, option := range options {
		lines = append(lines, m.wizardCLIOptionLine(option))
	}
	if totalPages := m.wizardCLIOptionPageCount(); totalPages > 1 {
		lines = append(lines, m.fullWidthWizardLine(
			lipgloss.NewStyle().
				Foreground(lipgloss.Color(win98MutedText)).
				Background(lipgloss.Color(win98ButtonShadow)),
			fmt.Sprintf("Page %d/%d %s %s",
				m.currentWizardOptionPage()+1,
				totalPages,
				renderActionButton("Previous page", m.palette(), actionButtonState{Disabled: m.currentWizardOptionPage() == 0}),
				renderActionButton("Next page", m.palette(), actionButtonState{Disabled: m.currentWizardOptionPage() == totalPages-1}),
			),
		))
	}
	return lines
}

func (m Model) wizardCLIOptionLine(option wizardCLIOption) string {
	background := m.palette().cliRowBG

	commandText := wizardOptionButtonText(option)
	command := m.renderActionButton(wizardOptionDisplayName(option), "wizard-option", option.ID, false)
	commandVisibleWidth := ansi.StringWidth(commandText) + 2
	value := wizardCLIOptionValueText(m, option)
	description := singleLineText(option.Description)
	if value == "" {
		value = option.DefaultText
	}

	width := m.wizardContentWidth()
	commandWidth := commandVisibleWidth + 1
	if width <= 0 {
		return wizardCLIOptionANSI(m.palette().actionFG, background, true) +
			padRightKnownWidth(command, commandVisibleWidth, commandWidth, background) +
			wizardCLIOptionANSI(m.palette().variantHeader, background, false) +
			padRight(value, wizardCLIValueWidth) +
			wizardCLIOptionANSI(win98MutedText, background, false) +
			description +
			"\x1b[m"
	}

	descriptionWidth := maxInt(0, width-commandWidth-wizardCLIValueWidth)
	description = padRight(truncateToWidth(description, descriptionWidth), descriptionWidth)
	return wizardCLIOptionANSI(m.palette().actionFG, background, true) +
		padRightKnownWidth(command, commandVisibleWidth, commandWidth, background) +
		wizardCLIOptionANSI(m.palette().variantHeader, background, false) +
		padRight(value, wizardCLIValueWidth) +
		wizardCLIOptionANSI(win98MutedText, background, false) +
		description +
		"\x1b[m"
}

func (m Model) wizardCLICommandColumnWidth() int {
	width := wizardCLICommandWidth
	for _, option := range m.visibleWizardCLIOptions() {
		width = maxInt(width, ansi.StringWidth(wizardOptionButtonText(option))+3)
	}
	return width
}

func wizardCLIOptionValueText(m Model, option wizardCLIOption) string {
	value, ok := m.launchWorkspace.state.optionOverrides[option.ID]
	if !ok {
		return ""
	}
	if value == "" {
		return "on"
	}
	return value
}

func wizardCLIOptionANSI(fg string, bg string, bold bool) string {
	if bold {
		return fmt.Sprintf("\x1b[1;38;5;%s;48;5;%sm", fg, bg)
	}
	return fmt.Sprintf("\x1b[22;38;5;%s;48;5;%sm", fg, bg)
}

func (m Model) wizardCommandPreviewLines() []string {
	spec, _, err := m.wizardRunnerSpec()
	if err != nil {
		return []string{err.Error()}
	}
	lines := []string{}
	if line := m.wizardReadinessLine(); line != "" {
		lines = append(lines, line)
	}
	return append(lines, wizardCommandPreview(spec))
}

func (m Model) wizardCommandEditSpec() panelSpec {
	if m.launchWorkspace.state.commandEdit == nil {
		return panelSpec{}
	}
	return panelSpec{
		title: "Edit Command Preview",
		lines: []string{
			"Input",
			m.launchWorkspace.state.commandEdit.input.View(),
			"",
			m.renderActionButton("Save", "wizard-command-save", "", false) + " " +
				m.renderActionButton("X", "wizard-command-close", "", false),
		},
		color: win98ButtonShadow,
	}
}

func (m Model) optionModalSpec() panelSpec {
	if m.launchWorkspace.state.optionModal == nil {
		return panelSpec{}
	}
	option := m.launchWorkspace.state.optionModal.option
	lines := []string{
		option.Long,
		option.Description,
		formatKV("Default", fallback(option.DefaultText, "none")),
	}
	if option.Short != "" {
		lines = append([]string{formatKV("Shortcut", option.Short)}, lines...)
	}
	if len(option.Enums) > 0 {
		lines = append(lines, formatKV("Enum", strings.Join(option.Enums, ", ")))
	}
	lines = append(lines,
		"",
		"Input",
		m.launchWorkspace.state.optionModal.input.View(),
		"",
		m.renderActionButton("Save", "modal-save", "", false)+" "+
			m.renderActionButton("Reset", "modal-clear", "", false)+" "+
			m.renderActionButton("X", "modal-close", "", false),
	)
	return panelSpec{
		title: "CLI Option " + wizardOptionDisplayName(option),
		lines: lines,
		color: win98ButtonShadow,
	}
}

func (m Model) optionModalView() string {
	if m.launchWorkspace.state.optionModal == nil {
		return ""
	}
	return m.launchWorkspace.state.optionModal.popover.Render()
}

func (m Model) buildOptionModalBody(option wizardCLIOption, input TextAreaField, width int, validationError string) string {
	lines := []string{
		option.Long,
		truncateToWidth(option.Description, width),
		formatKV("Default", fallback(option.DefaultText, "none")),
	}
	if option.Short != "" {
		lines = append([]string{formatKV("Shortcut", option.Short)}, lines...)
	}
	if samples := wizardOptionSamples(option); len(samples) > 0 {
		buttons := make([]string, 0, len(samples))
		for _, sample := range samples {
			buttons = append(buttons, m.renderActionButton(sample, "modal-sample", sample, false))
		}
		lines = append(lines, wrapWords("Samples:", buttons, width)...)
	}
	lines = append(lines,
		"",
		"Input",
		input.View(),
	)
	if validationError != "" {
		lines = append(lines, "! "+validationError)
	}
	lines = append(lines, "", m.renderActionButton("Save", "modal-save", "", false)+" "+
		m.renderActionButton("Reset", "modal-clear", "", false)+" "+
		m.renderActionButton("X", "modal-close", "", false))
	return strings.Join(lines, "\n")
}

func (m Model) applyWizardOptionOverlay(view string) string {
	switch {
	case m.launchWorkspace.state.optionModal != nil:
		return m.launchWorkspace.state.optionModal.popover.Apply(view)
	case m.launchWorkspace.state.ctxMenu != nil:
		return m.launchWorkspace.state.ctxMenu.popover.Apply(view)
	case m.contextMenu != nil:
		return m.contextMenu.popover.Apply(view)
	case m.launchWorkspace.state.dropdown != "":
		popover, ok := m.wizardDropdownPopover(view)
		if !ok {
			return view
		}
		return popover.Apply(view)
	}
	return view
}

type wizardDropdownOption struct {
	label    string
	payload  string
	disabled bool
}

func (m Model) wizardDropdownOptions() []wizardDropdownOption {
	switch m.launchWorkspace.state.dropdown {
	case "runtime":
		return []wizardDropdownOption{
			{label: selectedToken("litert", m.launchWorkspace.state.runtime == "litert"), payload: "litert"},
			{label: selectedToken("llama.cpp", m.launchWorkspace.state.runtime == "llamacpp"), payload: "llamacpp"},
		}
	case "role":
		return []wizardDropdownOption{
			{label: selectedToken("main", m.launchWorkspace.state.role == "main"), payload: "main"},
			{label: selectedToken("embedding", m.launchWorkspace.state.role == "embedding"), payload: "embedding"},
			{label: selectedToken("reranking", m.launchWorkspace.state.role == "reranking"), payload: "reranking"},
		}
	case "model":
		candidates := m.wizardCandidateModels()
		if len(candidates) == 0 {
			return []wizardDropdownOption{{label: "(no matching models)", disabled: true}}
		}
		selected := clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
		options := make([]wizardDropdownOption, 0, len(candidates))
		for index, entry := range candidates {
			options = append(options, wizardDropdownOption{
				label:   selectedToken(entry.ID, index == selected),
				payload: strconv.Itoa(index),
			})
		}
		return options
	default:
		return nil
	}
}

func (m Model) wizardDropdownPopover(_ string) (Popover, bool) {
	anchor, ok := m.wizardSelectorAnchor("", m.launchWorkspace.state.dropdown)
	if !ok {
		return Popover{}, false
	}
	options := m.wizardDropdownOptions()
	lines := make([]string, 0, len(options))
	for _, option := range options {
		lines = append(lines, option.label)
	}
	body := strings.Join(lines, "\n")
	popover := Popover{
		Title:  "Select " + m.launchWorkspace.state.dropdown,
		Body:   body,
		Width:  clampInt(maxLineWidth(lines)+4, 22, 42),
		Height: maxInt(1, len(lines)),
	}
	viewport := shapes.Rect{Row: 0, Col: 0, Rows: m.height, Cols: m.width}
	popover.Layout(anchor, viewport)
	return popover, true
}

func maxLineWidth(lines []string) int {
	width := 0
	for _, line := range lines {
		width = maxInt(width, lipgloss.Width(line))
	}
	return width
}

func (m Model) wizardOptionFromMouse(x int, y int) (wizardCLIOption, bool) {
	for _, hit := range m.wizardCLIOptionHits() {
		if hit.action != "wizard-option" || y != hit.row || x < hit.start || x >= hit.end {
			continue
		}
		for _, option := range m.visibleWizardCLIOptions() {
			if option.ID == hit.payload {
				return option, true
			}
		}
	}
	return wizardCLIOption{}, false
}

func (m *Model) openOptionModal(option wizardCLIOption) {
	m.openOptionModalAt(option, m.contentTopRow()+1, 0)
}

func (m *Model) openOptionModalAt(option wizardCLIOption, row int, column int) {
	width := clampInt(m.width-column-2, 46, 74)
	// Visible lines for the textarea: enough for oversize input without
	// pushing the popover off-screen.
	inputHeight := clampInt(m.height/5, 3, 8)
	input := NewTextAreaField(width-4, inputHeight)
	input.SetValue(m.launchWorkspace.state.optionOverrides[option.ID])
	input.Focus()

	body := m.buildOptionModalBody(option, input, width, "")
	bodyLines := strings.Split(body, "\n")

	popover := Popover{
		Title:  "CLI Option " + wizardOptionDisplayName(option),
		Body:   body,
		Width:  width,
		Height: len(bodyLines),
	}
	anchor := shapes.Rect{Row: row, Col: column, Rows: 1, Cols: width}
	viewport := shapes.Rect{Row: 0, Col: 0, Rows: m.height, Cols: m.width}
	popover.Layout(anchor, viewport)

	m.launchWorkspace.state.optionModal = &optionModal{option: option, input: input, popover: popover, anchor: anchor}
}

func (m *Model) refreshOptionModalBody() {
	if m.launchWorkspace.state.optionModal == nil {
		return
	}
	width := m.launchWorkspace.state.optionModal.popover.Width
	body := m.buildOptionModalBody(m.launchWorkspace.state.optionModal.option, m.launchWorkspace.state.optionModal.input, width, m.launchWorkspace.state.optionModal.error)
	m.launchWorkspace.state.optionModal.popover.Body = body
	m.launchWorkspace.state.optionModal.popover.Height = len(strings.Split(body, "\n"))
	m.launchWorkspace.state.optionModal.popover.Layout(
		m.launchWorkspace.state.optionModal.anchor,
		shapes.Rect{Row: 0, Col: 0, Rows: m.height, Cols: m.width},
	)
}

func (m *Model) openWizardCommandEdit() {
	width := clampInt(m.wizardContentWidth(), 40, m.width-4)
	visibleHeight := clampInt(m.height/6, 3, 6)
	input := NewTextAreaField(width, visibleHeight)
	input.SetValue(strings.Join(m.currentWizardCommandArgs(), " "))
	input.Focus()
	m.launchWorkspace.state.commandEdit = &wizardCommandEdit{input: input}
	if m.managedScreen {
		m.scrollOffset = m.maxScrollOffset()
	}
}

func (m *Model) toggleWizardAdvanced() {
	m.launchWorkspace.state.advancedOpen = !m.launchWorkspace.state.advancedOpen
	if !m.launchWorkspace.state.advancedOpen {
		m.launchWorkspace.state.optionModal = nil
		m.launchWorkspace.state.commandEdit = nil
		m.launchWorkspace.state.ctxMenu = nil
	}
}

// openInspectArgv sets the notice to show the generated command-line flag
// for the given option based on its current override value.
func (m *Model) openInspectArgv(option wizardCLIOption) {
	flag := optionLabel(option)
	value, hasOverride := m.launchWorkspace.state.optionOverrides[option.ID]
	if !hasOverride {
		m.notice = fmt.Sprintf("%s: using default (%s)", flag, fallback(option.DefaultText, "none"))
		return
	}
	if value == "" {
		m.notice = fmt.Sprintf("%s (bool flag, enabled)", flag)
	} else {
		m.notice = fmt.Sprintf("%s %s", flag, value)
	}
}

func (m *Model) openApplicableWizardOption(id string) bool {
	for _, option := range m.allWizardCLIOptions() {
		if option.ID == id {
			m.openOptionModal(option)
			return true
		}
	}
	return false
}

func (m Model) visibleWizardOptionByID(id string) (wizardCLIOption, bool) {
	for _, option := range m.visibleWizardCLIOptions() {
		if option.ID == id {
			return option, true
		}
	}
	return m.wizardOptionByID(id)
}

func (m Model) wizardOptionBar(
	label string,
	options []wizardOption,
	background string,
	header string,
	button string,
	selected string,
) string {
	_ = header
	_ = button
	_ = selected
	parts := []string{label}
	for _, option := range options {
		parts = append(parts, m.renderActionButton(option.label, "wizard-backend", option.label, option.selected))
	}
	return m.fullWidthWizardLine(
		lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(background)),
		strings.Join(parts, " "),
	)
}

func (m Model) wizardStartLine() string {
	return m.fullWidthWizardLine(
		lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(m.palette().runtimeBG)),
		m.renderActionButton("START", "wizard-start", "", false),
	)
}

func (m Model) wizardAdvancedLine() string {
	return m.fullWidthWizardLine(
		lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(m.palette().variantBG)),
		"Advanced options "+m.renderActionButton(m.wizardAdvancedButtonLabel(), "wizard-advanced-toggle", "", false),
	)
}

func (m Model) wizardProfileResetLine() string {
	return m.fullWidthWizardLine(
		lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(m.palette().variantBG)),
		"Profile "+m.renderActionButton("Reset Profile", "wizard-profile-reset", "", false)+" (Shift+R)",
	)
}

func (m Model) wizardAdvancedButtonLabel() string {
	if m.launchWorkspace.state.advancedOpen {
		return "Hide"
	}
	return "Show"
}

func (m Model) fullWidthWizardLine(style lipgloss.Style, line string) string {
	width := m.wizardContentWidth()
	if width <= 0 {
		return style.Render(line)
	}
	line = truncateToWidth(line, width)
	style = style.Width(width)
	return style.Render(line)
}

func (m Model) wizardContentWidth() int {
	width := m.width
	if m.usesWidePanelGrid() {
		width = m.panelGridColumnWidth()
	}
	return panelBodyWidth(width)
}

func (m Model) wizardVariantToggleLine() string {
	if m.launchWorkspace.state.runtime == "llamacpp" {
		backendOptions := m.llamaTypeOptions()
		options := make([]wizardOption, 0, len(backendOptions))
		for _, option := range backendOptions {
			options = append(options, wizardOption{
				label:    option,
				selected: m.launchWorkspace.state.backend == option,
			})
		}
		return m.wizardOptionBar(
			"llama type",
			options,
			m.palette().variantBG,
			m.palette().variantHeader,
			m.palette().variantButton,
			m.palette().variantSelected,
		)
	}
	backendOptions := m.litertBackendOptions()
	options := make([]wizardOption, 0, len(backendOptions))
	for _, option := range backendOptions {
		options = append(options, wizardOption{
			label:    option,
			selected: m.launchWorkspace.state.backend == option,
		})
	}
	return m.wizardOptionBar(
		"LiteRT backend",
		options,
		m.palette().variantBG,
		m.palette().variantHeader,
		m.palette().variantButton,
		m.palette().variantSelected,
	)
}

func (m Model) wizardOffloadLine() string {
	if !m.wizardOffloadApplies() {
		return ""
	}
	mode := m.wizardEffectiveOffloadMode()
	if mode == "custom" {
		return "offload custom overrides active"
	}
	return strings.Join([]string{
		"offload",
		m.renderActionButton("fit-to-memory", "wizard-offload", "fit-to-memory", mode == "fit-to-memory"),
		m.renderActionButton("offload-all", "wizard-offload", "offload-all", mode == "offload-all"),
	}, " ")
}

func (m Model) wizardGPUSelectorLine() string {
	devices := m.wizardDevices()
	if len(devices) == 0 {
		if err := m.wizardDeviceError(); err != "" {
			return "device probe failed: " + err
		}
		return ""
	}
	buttons := make([]string, 0, len(devices))
	for index, device := range devices {
		buttons = append(buttons, m.renderActionButton(llamaDeviceLabel(device), "wizard-gpu", strconv.Itoa(index), index == m.launchWorkspace.state.gpuSelection))
	}
	return "device " + strings.Join(buttons, " ")
}

func llamaDeviceLabel(device llamaDevice) string {
	if strings.HasPrefix(strings.ToUpper(device.ID), "OPENVINO") {
		return device.Target
	}
	if device.Description == "" {
		return device.ID
	}
	return device.ID + " " + device.Description
}

func (m Model) wizardReadinessLine() string {
	var parts []string
	var backends []string
	if m.launchWorkspace.state.runtime == "llamacpp" {
		backends = m.llamaTypeOptions()
	} else {
		backends = m.litertBackendOptions()
	}
	for _, backend := range backends {
		state := m.readinessState(m.launchWorkspace.state.runtime, backend)
		if state != "" {
			parts = append(parts, backend+":"+readinessStateLetter(state))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "readiness " + strings.Join(parts, " ")
}

func (m Model) wizardSelectionLines() []string {
	variant := m.wizardVariantLabel()
	lines := []string{
		formatKV("Runtime", m.launchWorkspace.state.runtime),
		formatKV("Variant", variant),
		formatKV("Variants", strings.Join(m.wizardVariantNames(), ", ")),
		formatKV("Role", m.launchWorkspace.state.role),
		formatKV("Route", runnerRoleRoute(m.launchWorkspace.state.role)),
		"",
		"t Runtime toggle litert/llamacpp",
		"b Variant cycle after runtime selection",
		"m/e/r Role main/embedding/reranking",
		"n/p Model cycle downloaded applicable models",
		"Enter creates through RunnerController.CreateRunner",
		"POST /g0litellama/v1/runners",
		"WebSocket api.request POST /g0litellama/v1/runners",
	}
	if m.launchWorkspace.state.runtime == "llamacpp" && len(m.llamaRuntimeVariants) == 0 {
		lines = append(lines, "", "Install llama runtime folders under llama-runtimes first.")
	}
	return lines
}

func (m Model) wizardVariantNames() []string {
	if m.launchWorkspace.state.runtime == "llamacpp" {
		if len(m.llamaRuntimeVariants) == 0 {
			return []string{"none installed"}
		}
		names := make([]string, 0, len(m.llamaRuntimeVariants))
		for _, variant := range m.llamaRuntimeVariants {
			names = append(names, variant.Name)
		}
		return names
	}
	return m.litertBackendOptions()
}

func (m Model) wizardModelLines() []string {
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		return []string{
			fmt.Sprintf(
				"No downloaded %s/%s models.",
				m.launchWorkspace.state.runtime,
				m.launchWorkspace.state.role,
			),
			"Download or place a matching model, then refresh will show it here.",
		}
	}

	selectedIndex := clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
	lines := make([]string, 0, len(candidates)+1)
	for index, entry := range candidates {
		marker := " "
		if index == selectedIndex {
			marker = ">"
		}
		lines = append(lines, fmt.Sprintf(
			"%s %s  %s  %s",
			marker,
			entry.ID,
			entry.Filename,
			entry.TargetPath,
		))
	}
	return lines
}

func (m Model) wizardDryRunLines() []string {
	spec, entry, err := m.wizardRunnerSpec()
	if err != nil {
		return []string{
			"Selected runner unavailable.",
			err.Error(),
		}
	}

	return []string{
		formatKV("ID", spec.ID),
		formatKV("Role", spec.Role),
		formatKV("Runtime", spec.Runtime),
		formatKV("Backend", spec.Backend),
		formatKV("Variant", m.wizardVariantLabel()),
		formatKV("Model", spec.ModelID),
		formatKV("Catalog entry", entry.ID),
		formatKV("Model path", spec.ModelPath),
		formatKV("Executable", fallback(spec.Executable, "default runtime executable")),
		formatKV("Host", spec.Host),
		formatKV("Port", strconv.Itoa(spec.Port)),
		formatKV("API route", runnerRoleRoute(spec.Role)),
		formatKV("Launch", runnerSpecLaunchMode(spec)),
		formatKV("Upstream", spec.Upstream),
		"",
		"Command preview",
		wizardCommandPreview(spec),
	}
}
