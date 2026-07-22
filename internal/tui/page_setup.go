package tui

import (
	"fmt"
	"g0litellama/internal/backendprobe"
	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
	"g0litellama/internal/tui/shapes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type SetupPage struct {
	model Model
	view  string
	hits  []buttonHit
}

const setupBackendProbeKey = "backend-probe"

func (m Model) setupPage() SetupPage {
	return m.setupPageForView(m.setupView())
}

func (m Model) setupPageForView(view string) SetupPage {
	page := SetupPage{model: m, view: view}
	page.hits = page.buildHits()
	return page
}

func (p *SetupPage) Layout(shapes.Rect) {}
func (p SetupPage) Bounds() shapes.Rect { return pageBounds(p.model) }
func (p SetupPage) View() string        { return p.view }
func (p SetupPage) Hits() []buttonHit   { return append([]buttonHit{}, p.hits...) }
func (p SetupPage) Hit(row, col int) string {
	return hitActionAt(p.hits, row, col)
}
func (p *SetupPage) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		_, cmd, _ := p.model.updateSetupKey(msg)
		return cmd
	case tea.MouseClickMsg:
		if hit, ok := pageButtonHitAt(p.hits, msg.X, msg.Y); ok {
			_, cmd, _ := p.model.handleButtonHit(hit)
			return cmd
		}
		_ = p.model.updateSetupMouse(msg.X, msg.Y)
	}
	return nil
}

func (p SetupPage) buildHits() []buttonHit {
	return p.model.setupHits()
}

func (m Model) setupHits() []buttonHit {
	hits := []buttonHit{}
	placements := m.setupPanelPlacements()
	placementByTitle := func(title string) (panelPlacement, bool) {
		for _, placement := range placements {
			if placement.spec.title == title {
				return placement, true
			}
		}
		return panelPlacement{}, false
	}

	if placement, ok := placementByTitle("Backend Setup"); ok {
		for index := range m.setupBackendRows() {
			hits = append(hits, buttonHit{
				action:  "setup-backend",
				row:     m.contentScreenRow(placement.contentRow(4 + index)),
				start:   0,
				end:     maxInt(1, m.width),
				payload: strconv.Itoa(index),
			})
		}
	}

	if placement, ok := placementByTitle("Maintenance"); ok {
		if specs := m.setupMaintenanceButtonSpecs(); len(specs) > 0 {
			hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(3)), placement.contentCol(), " ", specs...)...)
		}
		probeLine := 4
		if task, ok := m.taskByStatePath(backendProbeStatePath()); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
			probeLine++
		}
		if specs := m.setupProbeButtonSpecs(); len(specs) > 0 {
			hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(probeLine)), placement.contentCol(), " ", specs...)...)
		}
	}

	return hits
}

func compactRenderedSpaces(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func (m Model) updateSetupMouse(_ int, y int) Model {
	index, ok := m.setupBackendIndexFromMouse(y)
	if !ok {
		return m
	}
	m.setupWorkspace.setupSelection = index
	return m.toggleSelectedSetupBackend()
}

func (m Model) setupBackendIndexFromMouse(y int) (int, bool) {
	for _, hit := range m.setupHits() {
		if hit.action != "setup-backend" || hit.row != y {
			continue
		}
		index, err := strconv.Atoi(hit.payload)
		if err != nil {
			return 0, false
		}
		return index, true
	}
	return 0, false
}

func (m Model) updateSetupKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	switch msg.Key().Code {
	case tea.KeyUp:
		m.setupWorkspace.setupSelection--
		m.clampSetupSelection()
		return m, nil, true
	case tea.KeyDown:
		m.setupWorkspace.setupSelection++
		m.clampSetupSelection()
		return m, nil, true
	case tea.KeyEnter, tea.KeySpace:
		return m.toggleSelectedSetupBackend(), nil, true
	default:
		if msg.Key().Text == " " {
			return m.toggleSelectedSetupBackend(), nil, true
		}
	}
	return m, nil, false
}

func (m Model) setupView() string {
	specs := m.setupPanelSpecs()
	rendered := make([]string, 0, len(specs))
	for _, spec := range specs {
		rendered = append(rendered, renderPanelSpec(spec, m.width))
	}
	return joinPanels(rendered...)
}

func (m Model) setupPanelPlacements() []panelPlacement {
	specs := m.setupPanelSpecs()
	placements := make([]panelPlacement, 0, len(specs))
	row := 0
	for _, spec := range specs {
		rendered := renderPanelSpec(spec, m.width)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		placements = append(placements, panelPlacement{spec: spec, row: row, col: 0, width: m.width})
		row += viewLineCount(rendered) + 1
	}
	return placements
}

func (m Model) setupPanelSpecs() []panelSpec {
	return []panelSpec{
		{"Readiness Checklist", m.setupReadinessLines(), "214"},
		{"Backend Setup", m.setupBackendLines(), "82"},
		{"Hardware", m.setupHardwareLines(), "45"},
		{"Recommended runtimes", m.setupRecommendationLines(), "214"},
		{"Maintenance", m.setupMaintenanceLines(), "45"},
	}
}

func (m Model) setupReadinessLines() []string {
	return []string{
		m.setupHardwareReadinessLine(),
		m.setupProbeReadinessLine(),
		m.setupMaintenanceReadinessLine(),
	}
}

func (m Model) setupHardwareReadinessLine() string {
	inv := m.hardwareInventory
	if strings.TrimSpace(inv.OS+inv.Architecture+inv.CPU.Model) != "" || len(inv.GPUs) > 0 || len(inv.Accelerators) > 0 {
		return "OK Hardware ready"
	}
	return "! Hardware missing detection"
}

func (m Model) setupRuntimeReadinessLine() string {
	for _, candidate := range m.runtimeInstallCandidates {
		if task, ok := m.taskByStatePath(runtimeTaskStatePath(candidate.Key)); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
			return "* Runtime " + taskInlineStatus(task)
		}
	}
	for _, candidate := range m.runtimeInstallCandidates {
		if candidate.Selected {
			return "OK Runtime ready: " + fallback(candidate.Label, candidate.Key)
		}
	}
	for _, candidate := range m.runtimeInstallCandidates {
		if candidate.Installed {
			return "! Runtime selectable: " + fallback(candidate.Label, candidate.Key)
		}
	}
	if candidate, ok := m.firstInstallableRuntimeCandidate(); ok {
		return "! Runtime missing: " + fallback(candidate.Label, candidate.Key)
	}
	return "! Runtime missing prerequisites"
}

func (m Model) setupModelReadinessLine() string {
	for _, entry := range m.models {
		if task, ok := m.taskByStatePath(modelDownloadStatePath(entry.ID)); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
			return "* Required models " + taskInlineStatus(task)
		}
	}
	missing := len(m.missingRequiredModelDownloadRequests(catalog.DownloadSource{}))
	if missing == 0 {
		return "OK Required models ready"
	}
	return fmt.Sprintf("! Required models missing: %d", missing)
}

func (m Model) setupProbeReadinessLine() string {
	if task, ok := m.taskByStatePath(backendProbeStatePath()); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
		return "* Backend probes " + taskInlineStatus(task)
	}
	if len(m.backendReadiness.Backends) > 0 {
		return "OK Backend probes ready"
	}
	return "! Backend probes not run"
}

func (m Model) setupMaintenanceReadinessLine() string {
	return "OK Maintenance ready"
}

func (m Model) setupRuntimeButtonSpecs(candidate runtimeinstaller.Candidate) []actionButtonHitSpec {
	if task, ok := m.taskByStatePath(runtimeTaskStatePath(candidate.Key)); ok && taskActive(task.Status) {
		if _, ok := m.cancellableSetupTask(task.ID); ok {
			return []actionButtonHitSpec{{label: "Cancel", action: "setup-task-cancel", payload: string(task.ID)}}
		}
		return nil
	}
	if candidate.Installed {
		specs := []actionButtonHitSpec{{label: "Update", action: "setup-runtime-install", payload: candidate.Key}}
		if !candidate.Selected {
			specs = append(specs, actionButtonHitSpec{label: "Select", action: "setup-runtime-select", payload: candidate.Key})
		}
		return append(specs, actionButtonHitSpec{label: "Delete", action: "setup-runtime-delete", payload: candidate.Key})
	}
	if !candidate.Installed && len(candidate.MissingPrerequisites) == 0 {
		return []actionButtonHitSpec{{label: "Install", action: "setup-runtime-install", payload: candidate.Key}}
	}
	return nil
}

func (m Model) setupModelButtonSpecs(entry catalog.Entry) []actionButtonHitSpec {
	if task, ok := m.taskByStatePath(modelDownloadStatePath(entry.ID)); ok && taskActive(task.Status) {
		if _, ok := m.cancellableSetupTask(task.ID); ok {
			return []actionButtonHitSpec{{label: "Cancel", action: "setup-task-cancel", payload: string(task.ID)}}
		}
		return nil
	}
	switch entry.State {
	case catalog.StateMissing, catalog.StateError:
		return []actionButtonHitSpec{{label: "Download", action: "setup-model-download", payload: entry.ID}}
	case catalog.StatePresent:
		return []actionButtonHitSpec{{label: "Delete", action: "setup-model-delete", payload: entry.ID}}
	default:
		return nil
	}
}

func (m Model) setupMaintenanceButtonSpecs() []actionButtonHitSpec {
	return []actionButtonHitSpec{{label: "Factory Reset", action: "setup-factory-reset"}}
}

func (m Model) setupProbeButtonSpecs() []actionButtonHitSpec {
	if task, ok := m.taskByStatePath(backendProbeStatePath()); ok && taskActive(task.Status) {
		if _, ok := m.cancellableSetupTask(task.ID); ok {
			return []actionButtonHitSpec{{label: "Cancel", action: "setup-task-cancel", payload: string(task.ID)}}
		}
		return nil
	}
	return []actionButtonHitSpec{
		{label: "Run Probes", action: "setup-backend-probe"},
		{label: "Mark Failed", action: "setup-backend-probe-mark-failed"},
	}
}

func (m Model) setupRuntimeLines() []string {
	if len(m.runtimeInstallCandidates) == 0 {
		return []string{"No runtime installer configured."}
	}
	lines := []string{"Runtime candidates"}
	for _, candidate := range m.runtimeInstallCandidates {
		state := setupRuntimeCandidateState(candidate)
		suffix := strings.Join(candidate.MissingPrerequisites, ",")
		if task, ok := m.taskByStatePath(runtimeTaskStatePath(candidate.Key)); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
			state = string(task.Status)
			suffix = taskInlineStatus(task)
		} else if errText := m.setupWorkspace.setupRuntimeErrors[candidate.Key]; errText != "" {
			state = "error"
			suffix = errText
		}
		lines = append(lines, fmt.Sprintf("%-18s %-9s %-10s %s", fallback(candidate.Label, candidate.Key), candidate.Backend, state, suffix))
		if specs := m.setupRuntimeButtonSpecs(candidate); len(specs) > 0 {
			lines = append(lines, setupActionButtonsLine(m, specs))
		}
		lines = append(lines, "")
	}
	return lines
}

func (m Model) setupModelLines() []string {
	if len(m.models) == 0 {
		return []string{"No model catalog configured."}
	}
	lines := []string{
		"Nextcloud source: " + setupSourceNoticeValue(m.setupWorkspace.setupSourceURL),
		setupActionButtonsLine(m, []actionButtonHitSpec{
			{label: "Set Nextcloud", action: "setup-source-edit"},
			{label: "Clear Source", action: "setup-source-clear"},
			{label: "Defaults", action: "setup-model-defaults"},
			{label: "Required", action: "setup-model-required"},
		}),
		"",
		"Catalog",
	}
	for _, entry := range m.models {
		lines = append(lines, modelCatalogLine(entry))
		if task, ok := m.taskByStatePath(modelDownloadStatePath(entry.ID)); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
			lines = append(lines, "  "+taskInlineStatus(task))
			if taskActive(task.Status) {
				if specs := m.setupModelButtonSpecs(entry); len(specs) > 0 {
					lines = append(lines, setupActionButtonsLine(m, specs))
				}
				continue
			}
		}
		if m.setupWorkspace.setupModelTasks[entry.ID] {
			// ponytail: fallback only for pre-task catalog commands; new Setup downloads use store.Tasks.
			lines = append(lines, "  downloading "+entry.ID)
			continue
		}
		if specs := m.setupModelButtonSpecs(entry); len(specs) > 0 {
			lines = append(lines, setupActionButtonsLine(m, specs))
		}
	}
	return lines
}

func setupActionButtonsLine(m Model, specs []actionButtonHitSpec) string {
	buttons, _ := ButtonGroup{Buttons: actionButtonsFromSpecs(specs), Palette: m.palette(), Col: 2, Gap: " "}.View()
	return buttons
}

func actionButtonsFromSpecs(specs []actionButtonHitSpec) []Button {
	buttons := make([]Button, 0, len(specs))
	for _, spec := range specs {
		buttons = append(buttons, Button{
			Label:   spec.label,
			Action:  spec.action,
			Payload: spec.payload,
			State: actionButtonState{
				Selected: spec.selected,
			},
		})
	}
	return buttons
}

func setupRuntimeCandidateState(candidate runtimeinstaller.Candidate) string {
	if candidate.Selected {
		return "selected"
	}
	if candidate.Installed {
		return "installed"
	}
	if len(candidate.MissingPrerequisites) > 0 {
		return "missing prerequisite"
	}
	return "candidate"
}

func setupSourceNoticeValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "empty"
	}
	return "set"
}

func (m Model) setupMaintenanceLines() []string {
	lines := []string{
		"Backend probes update Launch Wizard choices.",
		"Config: " + m.backendConfigPath,
		"Factory reset clears database state and runtime-config/backends.json.",
		setupActionButtonsLine(m, m.setupMaintenanceButtonSpecs()),
	}
	if task, ok := m.taskByStatePath(backendProbeStatePath()); ok && (taskActive(task.Status) || taskProblem(task.Status)) {
		lines = append(lines, taskInlineStatus(task))
		if taskActive(task.Status) {
			return append(lines, setupActionButtonsLine(m, m.setupProbeButtonSpecs()))
		}
	}
	if m.setupWorkspace.setupProbeTasks[setupBackendProbeKey] {
		// ponytail: fallback only for pre-task probe commands; new Setup probes use store.Tasks.
		lines = append(lines, "backend probes running")
		return lines
	}
	return append(lines, setupActionButtonsLine(m, m.setupProbeButtonSpecs()))
}

func (m Model) setupSource() catalog.DownloadSource {
	if strings.TrimSpace(m.setupWorkspace.setupSourceURL) == "" {
		return catalog.DownloadSource{}
	}
	return catalog.DownloadSource{Type: catalog.DownloadSourceNextcloud, PublicShareURL: strings.TrimSpace(m.setupWorkspace.setupSourceURL)}
}

func (m Model) startSetupRuntimeAction(action string, key string) (Model, tea.Cmd, bool) {
	if task, ok := m.taskByStatePath(runtimeTaskStatePath(key)); ok && taskActive(task.Status) {
		m.notice = "runtime " + key + " already running"
		return m, nil, true
	}
	var taskID store.TaskID
	if action == "install" {
		taskID = store.TaskID("tui-runtime-install-" + taskIDPart(key))
	}
	m.setupWorkspace.setupRuntimeErrors = cloneStringMap(m.setupWorkspace.setupRuntimeErrors)
	delete(m.setupWorkspace.setupRuntimeErrors, key)
	if taskID != "" {
		if m.operations == nil {
			return m, func() tea.Msg {
				return runtimeInstallMsg{action: action, key: key, err: fmt.Errorf("operations are not configured")}
			}, true
		}
		op, err := m.operations.InstallRuntime(m.ctx, control.OperationRequest{ID: store.ActionID(taskID), Source: store.SourceTUI}, key)
		if err != nil {
			return m, func() tea.Msg { return runtimeInstallMsg{action: action, key: key, err: err} }, true
		}
		return m, runtimeOperationCmd(op, action, key), true
	}
	return m, m.runtimeInstallCmd(m.ctx, nil, action, key, taskID), true
}

func (m Model) startSetupModelDownloads(requests []catalog.DownloadRequest) (Model, tea.Cmd, bool) {
	if len(requests) == 0 {
		m.notice = "no setup models to download"
		return m, nil, true
	}
	for _, request := range requests {
		if task, ok := m.taskByStatePath(modelDownloadStatePath(request.ID)); ok && taskActive(task.Status) {
			m.notice = "download " + request.ID + " already running"
			return m, nil, true
		}
	}
	if m.operations == nil {
		return m, func() tea.Msg {
			return modelDownloadMsg{err: fmt.Errorf("operations are not configured")}
		}, true
	}
	operations := make([]control.Operation, 0, len(requests))
	for _, request := range requests {
		taskID := store.TaskID("tui-model-download-" + taskIDPart(request.ID))
		op, err := m.operations.DownloadModel(m.ctx, control.OperationRequest{ID: store.ActionID(taskID), Source: store.SourceTUI}, request)
		if err != nil {
			return m, func() tea.Msg { return modelDownloadMsg{id: request.ID, err: err} }, true
		}
		operations = append(operations, op)
	}
	return m, modelDownloadOperationsCmd(operations, requests), true
}

func (m Model) startSetupBackendProbe(markFailed bool) (Model, tea.Cmd, bool) {
	if task, ok := m.taskByStatePath(backendProbeStatePath()); ok && taskActive(task.Status) {
		m.notice = "backend probes already running"
		return m, nil, true
	}
	taskID := store.TaskID("tui-backend-probe")
	if m.operations == nil {
		return m, func() tea.Msg {
			return backendProbeMsg{markFailed: markFailed, err: fmt.Errorf("operations are not configured")}
		}, true
	}
	op, err := m.operations.ProbeBackends(m.ctx, control.OperationRequest{ID: store.ActionID(taskID), Source: store.SourceTUI}, backendprobe.Request{MarkFailed: markFailed})
	if err != nil {
		return m, func() tea.Msg { return backendProbeMsg{markFailed: markFailed, err: err} }, true
	}
	return m, backendProbeOperationCmd(op, markFailed), true
}

func (m Model) openSetupConfirmation(action string, payload string) Model {
	switch action {
	case "factory-reset":
		m.setupWorkspace.setupConfirm = &setupConfirmation{
			action:  action,
			title:   "Confirm factory reset",
			confirm: control.MaintenanceResetConfirmation,
			body: []string{
				"This clears database state and runtime-config/backends.json.",
				"Models and runtimes stay unless deleted separately.",
			},
		}
	case "runtime-delete":
		m.setupWorkspace.setupConfirm = &setupConfirmation{
			action:  action,
			payload: payload,
			title:   "Confirm runtime delete",
			confirm: control.RuntimeDeleteConfirmation,
			body: []string{
				"Delete runtime " + payload + " from repo-local runtime folders.",
				"Active managed runners must be stopped first.",
			},
		}
	case "model-delete":
		m.setupWorkspace.setupConfirm = &setupConfirmation{
			action:  action,
			payload: payload,
			title:   "Confirm model delete",
			confirm: control.ModelDeleteConfirmation,
			body: []string{
				"Delete model " + payload + " from the catalog model root.",
				"Placeholder files are preserved.",
			},
		}
	}
	return m
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in)+1)
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	for key, value := range in {
		out[key] = value
	}
	return out
}

func (m Model) firstInstallableRuntimeCandidate() (runtimeinstaller.Candidate, bool) {
	for _, candidate := range m.runtimeInstallCandidates {
		if task, ok := m.taskByStatePath(runtimeTaskStatePath(candidate.Key)); ok && taskActive(task.Status) {
			continue
		}
		if !candidate.Installed && len(candidate.MissingPrerequisites) == 0 {
			return candidate, true
		}
	}
	return runtimeinstaller.Candidate{}, false
}

func (m Model) firstSelectableRuntimeCandidate() (runtimeinstaller.Candidate, bool) {
	for _, candidate := range m.runtimeInstallCandidates {
		if task, ok := m.taskByStatePath(runtimeTaskStatePath(candidate.Key)); ok && taskActive(task.Status) {
			continue
		}
		if candidate.Installed && !candidate.Selected {
			return candidate, true
		}
	}
	return runtimeinstaller.Candidate{}, false
}

func (m Model) firstMissingModelDownloadRequest() (catalog.DownloadRequest, bool) {
	for _, entry := range m.models {
		if task, ok := m.taskByStatePath(modelDownloadStatePath(entry.ID)); ok && taskActive(task.Status) {
			continue
		}
		if entry.State == catalog.StateMissing || entry.State == catalog.StateError {
			return m.modelDownloadRequest(entry.ID, m.setupSource()), true
		}
	}
	return catalog.DownloadRequest{}, false
}

func (m Model) setupHardwareLines() []string {
	inv := m.hardwareInventory
	lines := []string{"OS " + strings.Join(nonEmptyStrings([]string{inv.OS, inv.OSVersion, inv.Architecture}), " ")}
	cpu := "CPU"
	if strings.TrimSpace(inv.CPU.Model) != "" {
		cpu += " " + strings.TrimSpace(inv.CPU.Model)
	}
	if inv.CPU.LogicalCores > 0 {
		cpu += fmt.Sprintf(" %d cores", inv.CPU.LogicalCores)
	}
	lines = append(lines, strings.TrimSpace(cpu))
	if len(inv.GPUs) == 0 {
		lines = append(lines, "GPU none detected")
	}
	for _, gpu := range inv.GPUs {
		parts := []string{"GPU", gpu.Name, gpu.Vendor, gpu.Kind}
		if len(gpu.Accelerators) > 0 {
			parts = append(parts, "accel="+strings.Join(gpu.Accelerators, ","))
		}
		lines = append(lines, strings.Join(nonEmptyStrings(parts), " "))
	}
	if len(inv.Accelerators) == 0 {
		lines = append(lines, "Accelerators none detected")
		return lines
	}
	accelerators := make([]string, 0, len(inv.Accelerators))
	for _, accelerator := range inv.Accelerators {
		accelerators = append(accelerators, strings.TrimSpace(accelerator.ID+" "+accelerator.State))
	}
	lines = append(lines, "Accelerators "+strings.Join(accelerators, ", "))
	return lines
}

func (m Model) setupRecommendationLines() []string {
	recommendations := m.setupRuntimeRecommendations()
	lines := make([]string, 0, len(recommendations))
	for _, recommendation := range recommendations {
		if recommendation.Label != "" {
			lines = append(lines, fmt.Sprintf(
				"%-12s %-9s %-8s %-9s %s - %s",
				recommendation.Label,
				recommendation.Runtime,
				recommendation.Backend,
				recommendation.State,
				recommendation.Install,
				recommendation.Reason,
			))
			continue
		}
		lines = append(lines, fmt.Sprintf(
			"%-9s %-8s %-9s %s - %s",
			recommendation.Runtime,
			recommendation.Backend,
			recommendation.State,
			recommendation.Install,
			recommendation.Reason,
		))
	}
	return lines
}

type setupRecommendation struct {
	Label   string
	Runtime string
	Backend string
	State   string
	Install string
	Reason  string
}

func (m Model) setupRuntimeRecommendations() []setupRecommendation {
	var out []setupRecommendation
	cpu := m.readinessRecord("llamacpp", "cpu")
	if cpu.State == "" {
		cpu = backendreadinessRecord("llamacpp", "cpu", "available", "CPU backend works without GPU acceleration.")
	}
	out = append(out, m.setupRecommendation("CPU fallback", cpu, "cpu"))

	metal := m.readinessRecord("llamacpp", "metal")
	if m.hardwareInventory.OS == "darwin" && (hasSetupAccelerator(m.hardwareInventory, "metal") || hasSetupVendor(m.hardwareInventory, "apple")) {
		out = append(out, m.setupRecommendation("", metal, "metal"))
	}

	cuda := m.readinessRecord("llamacpp", "cuda")
	if m.hardwareInventory.OS == "windows" && hasSetupVendor(m.hardwareInventory, "nvidia") {
		majors := uniqueNonEmptyStrings([]string{cuda.Metadata["cudaToolkitMajor"], cuda.Metadata["cudaDriverSupportedMajor"]})
		if len(majors) == 0 {
			out = append(out, m.setupRecommendation("", cuda, "cuda"))
		}
		for _, major := range majors {
			out = append(out, m.setupRecommendation("", cuda, "cuda"+major))
		}
	}

	openvino := m.readinessRecord("llamacpp", "openvino")
	if m.hardwareInventory.OS == "windows" && (hasSetupVendor(m.hardwareInventory, "intel") || strings.Contains(strings.ToLower(m.hardwareInventory.CPU.Model), "intel") || hasSetupAccelerator(m.hardwareInventory, "openvino")) {
		out = append(out, m.setupRecommendation("", openvino, "openvino"))
	}
	return out
}

func (m Model) setupRecommendation(label string, record backendreadiness.Record, backend string) setupRecommendation {
	state := record.State
	if state == "" {
		state = backendreadiness.StateUnknown
	}
	reason := strings.TrimSpace(record.Reason)
	if reason == "" {
		reason = "readiness unknown."
	}
	return setupRecommendation{
		Label:   label,
		Runtime: "llama.cpp",
		Backend: backend,
		State:   state,
		Install: m.setupRuntimeInstallState("llamacpp", backend),
		Reason:  reason,
	}
}

func (m Model) readinessRecord(runtimeName string, backend string) backendreadiness.Record {
	for _, record := range m.backendReadiness.Backends {
		if record.Runtime == runtimeName && record.Backend == backend {
			return record
		}
	}
	return backendreadiness.Record{Runtime: runtimeName, Backend: backend}
}

func (m Model) setupRuntimeInstallState(runtimeName string, backend string) string {
	if runtimeName != "llamacpp" {
		return "candidate"
	}
	if selected, err := os.ReadFile(filepath.Join(resolveLlamaRuntimeRoot(m.llamaRuntimeRoot), ".selected")); err == nil && llamaRuntimeType(strings.TrimSpace(string(selected))) == backend {
		return "selected"
	}
	for _, variant := range m.llamaRuntimeVariants {
		if variant.Backend == backend {
			return "installed"
		}
	}
	return "candidate"
}

func backendreadinessRecord(runtimeName string, backend string, state string, reason string) backendreadiness.Record {
	return backendreadiness.Record{Runtime: runtimeName, Backend: backend, State: state, Reason: reason}
}

func hasSetupVendor(inv hardware.Inventory, vendor string) bool {
	vendor = strings.ToLower(vendor)
	for _, gpu := range inv.GPUs {
		if strings.Contains(strings.ToLower(gpu.Vendor), vendor) || strings.Contains(strings.ToLower(gpu.Name), vendor) {
			return true
		}
	}
	return false
}

func hasSetupAccelerator(inv hardware.Inventory, id string) bool {
	id = strings.ToLower(id)
	for _, accelerator := range inv.Accelerators {
		if strings.Contains(strings.ToLower(accelerator.ID), id) && accelerator.State != backendreadiness.StateMissing {
			return true
		}
	}
	for _, gpu := range inv.GPUs {
		for _, accelerator := range gpu.Accelerators {
			if strings.Contains(strings.ToLower(accelerator), id) {
				return true
			}
		}
	}
	return false
}

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func (m Model) setupBackendLines() []string {
	rows := m.setupBackendRows()
	selected := clampInt(m.setupWorkspace.setupSelection, 0, len(rows)-1)
	lines := []string{
		"Up/Down selects a backend; Enter/Space toggles enabled state.",
		"Click a backend row to toggle it.",
		"Disabled backends are hidden from Launch Wizard choices.",
		"Runtime     Backend   State      Devices",
	}
	for index, row := range rows {
		marker := " "
		if index == selected {
			marker = ">"
		}
		lines = append(lines, fmt.Sprintf(
			"%s %-10s %-9s %-10s %s",
			marker,
			row.RuntimeLabel,
			row.Backend,
			m.setupBackendState(row),
			m.setupBackendDeviceText(row),
		))
	}
	lines = append(lines, "", "Config: "+m.backendConfigPath)
	return lines
}

func (m Model) setupBackendDeviceText(row setupBackendRow) string {
	devices, discoveryError := m.setupBackendDevices(row)
	if len(devices) > 0 {
		return strings.Join(devices, ", ")
	}
	if discoveryError != "" {
		return "discovery error: " + singleLineText(discoveryError)
	}
	return "none detected"
}

func (m Model) setupBackendDevices(row setupBackendRow) ([]string, string) {
	if m.readinessState(row.Runtime, row.Backend) == backendreadiness.StateMissing {
		return nil, ""
	}
	if row.Runtime == "llamacpp" {
		var devices []string
		var discoveryError string
		for _, variant := range m.llamaRuntimeVariants {
			backend := variant.Backend
			if backend == "" {
				backend = llamaRuntimeType(variant.Name)
			}
			if backend != row.Backend {
				continue
			}
			for _, device := range variant.Devices {
				devices = append(devices, llamaDeviceLabel(device))
			}
			if discoveryError == "" {
				discoveryError = variant.DeviceError
			}
		}
		return uniqueNonEmptyStrings(devices), discoveryError
	}
	switch row.Backend {
	case "cpu":
		label := strings.TrimSpace(m.hardwareInventory.CPU.Model)
		if label == "" && m.hardwareInventory.CPU.LogicalCores > 0 {
			label = fmt.Sprintf("CPU (%d cores)", m.hardwareInventory.CPU.LogicalCores)
		}
		return uniqueNonEmptyStrings([]string{label}), ""
	case "gpu":
		devices := make([]string, 0, len(m.hardwareInventory.GPUs))
		for _, gpu := range m.hardwareInventory.GPUs {
			devices = append(devices, strings.TrimSpace(strings.TrimSpace(gpu.ID)+" "+strings.TrimSpace(gpu.Name)))
		}
		return uniqueNonEmptyStrings(devices), ""
	case "npu":
		var devices []string
		for _, accelerator := range m.hardwareInventory.Accelerators {
			identity := strings.ToLower(accelerator.ID + " " + accelerator.Source)
			if accelerator.State != backendreadiness.StateMissing && (strings.Contains(identity, "npu") || strings.Contains(identity, "neural")) {
				devices = append(devices, accelerator.ID)
			}
		}
		return uniqueNonEmptyStrings(devices), ""
	default:
		return nil, ""
	}
}

func (m Model) setupBackendState(row setupBackendRow) string {
	if m.backendStatus.Visible(row.Runtime, row.Backend) {
		return "enabled"
	}
	return "disabled"
}

func (m Model) toggleSelectedSetupBackend() Model {
	row, ok := m.selectedSetupBackend()
	if !ok {
		return m
	}
	nextWorking := !m.backendStatus.Visible(row.Runtime, row.Backend)
	if err := runtimeconfig.SetBackendWorking(
		m.backendConfigPath,
		row.Runtime,
		row.Backend,
		nextWorking,
	); err != nil {
		m.notice = fmt.Sprintf("update %s/%s backend failed: %v", row.Runtime, row.Backend, err)
		return m
	}

	m.invalidateBackendStatusCache()
	m.refresh()
	state := "disabled"
	if nextWorking {
		state = "enabled"
	}
	m.notice = fmt.Sprintf("%s %s/%s backend", state, row.Runtime, row.Backend)
	return m
}

func (m Model) selectedSetupBackend() (setupBackendRow, bool) {
	rows := m.setupBackendRows()
	if len(rows) == 0 {
		return setupBackendRow{}, false
	}
	index := clampInt(m.setupWorkspace.setupSelection, 0, len(rows)-1)
	return rows[index], true
}

func (m *Model) clampSetupSelection() {
	rows := m.setupBackendRows()
	if len(rows) == 0 {
		m.setupWorkspace.setupSelection = 0
		return
	}
	m.setupWorkspace.setupSelection = clampInt(m.setupWorkspace.setupSelection, 0, len(rows)-1)
}

func (m Model) setupBackendRows() []setupBackendRow {
	llamaOptions := m.availableLlamaTypeOptions()
	rows := make([]setupBackendRow, 0, len(litertBackendOptions())+len(llamaOptions))
	for _, backend := range litertBackendOptions() {
		rows = append(rows, setupBackendRow{
			Runtime:      "litert",
			RuntimeLabel: "LiteRT",
			Backend:      backend,
		})
	}
	for _, backend := range llamaOptions {
		rows = append(rows, setupBackendRow{
			Runtime:      "llamacpp",
			RuntimeLabel: "llama.cpp",
			Backend:      backend,
		})
	}
	return rows
}

func (m Model) roleAliveCount(role string) int {
	count := 0
	for _, runner := range m.snapshot.Runners {
		if runner.Role != role || !runnerIsAlive(runner) {
			continue
		}
		count++
	}
	return count
}

func runnerIsAlive(runner control.RunnerSnapshot) bool {
	return strings.EqualFold(runner.State, "running")
}
func (m Model) presentModelCount(role string) int {
	count := 0
	for _, entry := range m.models {
		if entry.Role == role && entry.State == catalog.StatePresent {
			count++
		}
	}
	return count
}
