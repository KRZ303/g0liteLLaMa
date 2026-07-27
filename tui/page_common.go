package tui

import (
	"g0litellama/tui/shapes"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"g0litellama/tui/apidata"
	"github.com/charmbracelet/x/ansi"
)

func pageBounds(m Model) shapes.Rect {
	return shapes.Rect{Row: m.contentTopRow(), Col: 0, Rows: maxInt(0, m.height-m.contentTopRow()), Cols: maxInt(0, m.width)}
}

func hitActionAt(hits []buttonHit, row int, col int) string {
	if hit, ok := pageButtonHitAt(hits, col, row); ok {
		return hit.action
	}
	return ""
}

func pageButtonHitAt(hits []buttonHit, x int, y int) (buttonHit, bool) {
	for _, hit := range hits {
		if y == hit.row && x >= hit.start && x < hit.end {
			return hit, true
		}
	}
	return buttonHit{}, false
}
func keyValue(msg tea.KeyPressMsg) string {
	value := msg.Key().Text
	if value == "" && len([]rune(msg.String())) == 1 {
		value = msg.String()
	}
	return value
}

type actionButtonHitSpec struct {
	label    string
	action   string
	payload  string
	selected bool
	disabled bool
}

func linePrefixEnd(view string, row int, prefix string) (int, bool) {
	lines := strings.Split(view, "\n")
	if row < 0 || row >= len(lines) {
		return 0, false
	}
	plain := ansi.Strip(lines[row])
	start := strings.Index(plain, prefix)
	if start < 0 {
		return 0, false
	}
	return ansi.StringWidth(plain[:start+len(prefix)]), true
}

func linePrefixStart(view string, row int, prefix string) (int, bool) {
	lines := strings.Split(view, "\n")
	if row < 0 || row >= len(lines) {
		return 0, false
	}
	plain := ansi.Strip(lines[row])
	start := strings.Index(plain, prefix)
	if start < 0 {
		return 0, false
	}
	return ansi.StringWidth(plain[:start]), true
}

func (m Model) actionButtonHits(row int, start int, gap string, specs ...actionButtonHitSpec) []buttonHit {
	return m.actionButtonHitsMax(row, start, gap, 0, specs...)
}

func (m Model) actionButtonHitsMax(row int, start int, gap string, maxWidth int, specs ...actionButtonHitSpec) []buttonHit {
	if row < 0 || start < 0 {
		return nil
	}
	buttons := make([]Button, 0, len(specs))
	for _, spec := range specs {
		buttons = append(buttons, Button{
			Label:   spec.label,
			Action:  spec.action,
			Payload: spec.payload,
			State: actionButtonState{
				Selected: spec.selected,
				Disabled: spec.disabled,
				Pressed:  m.buttonPressed(spec.action, spec.payload),
			},
		})
	}
	_, placements := ButtonGroup{Buttons: buttons, Palette: m.palette(), Row: row, Col: start, Gap: gap, MaxWidth: maxWidth}.View()
	hits := make([]buttonHit, 0, len(placements))
	for _, placement := range placements {
		if placement.Button.State.Disabled {
			continue
		}
		hits = append(hits, placement.Hit())
	}
	return hits
}

func activePageHits(m Model) []buttonHit {
	switch m.activeTabID() {
	case "install":
		return visiblePageHits(m, m.installPage().Hits())
	case "dashboard":
		return visiblePageHits(m, m.dashboardPage().Hits())
	case "setup":
		return visiblePageHits(m, m.setupPage().Hits())
	case "runners":
		return visiblePageHits(m, m.runnersPage().Hits())
	case "benchmark":
		return visiblePageHits(m, m.benchmarkPage().Hits())
	default:
		if runner, ok := m.activeRunner(); ok {
			m.selectOverviewRunner(runner.ID)
			return visiblePageHits(m, m.runnersPage().Hits())
		}
	}
	return nil
}

func (m Model) dispatchPageHit(hit buttonHit) (Model, tea.Cmd, bool) {
	switch hit.action {
	case "install-home", "install-app", "install-next":
		return m.saveInstallHome(hit.payload), nil, true
	case "install-custom":
		return m.openApplicationHomeEdit(), nil, true
	case "install-model-home", "install-model-app", "install-model-next":
		return m.saveInstallModel(hit.payload), nil, true
	case "install-model-custom":
		return m.openModelPathEdit(), nil, true
	case "dashboard-route-open":
		return m.openDashboardRoute(hit.payload), nil, true
	case "benchmark-role":
		m.setBenchmarkRole(hit.payload)
		return m, nil, true
	case "benchmark-prev":
		m.cycleBenchmarkRunner(-1)
		return m, nil, true
	case "benchmark-next":
		m.cycleBenchmarkRunner(1)
		return m, nil, true
	case "benchmark-run":
		m, cmd := m.startBenchmark()
		return m, cmd, true
	case "benchmark-cancel":
		return m.cancelBenchmark(), nil, true
	case "setup-backend":
		index, err := strconv.Atoi(hit.payload)
		if err != nil {
			return m, nil, false
		}
		m.setupWorkspace.setupSelection = index
		return m.toggleSelectedSetupBackend(), nil, true
	case "setup-runtime-install":
		return m.startSetupRuntimeAction("install", hit.payload)
	case "setup-runtime-select":
		return m.startSetupRuntimeAction("select", hit.payload)
	case "setup-runtime-delete":
		return m.openSetupConfirmation("runtime-delete", hit.payload), nil, true
	case "setup-task-cancel":
		return m.cancelSetupTask(string(hit.payload), "setup cancellation requested"), nil, true
	case "setup-model-download":
		return m.startSetupModelDownloads([]apidata.DownloadRequest{m.modelDownloadRequest(hit.payload, m.setupSource())})
	case "setup-model-delete":
		return m.openSetupConfirmation("model-delete", hit.payload), nil, true
	case "setup-model-defaults":
		return m.startSetupModelDownloads(m.defaultSetupModelDownloadRequests(m.setupSource()))
	case "setup-model-required":
		return m.startSetupModelDownloads(m.missingRequiredModelDownloadRequests(m.setupSource()))
	case "setup-source-edit":
		m.setupWorkspace.setupEdit = m.newSecretSetupEdit("nextcloudSource", "Nextcloud source", setupSourceNoticeValue(m.setupWorkspace.setupSourceURL))
		return m, nil, true
	case "setup-source-clear":
		m.setupWorkspace.setupSourceURL = ""
		m.notice = "Nextcloud source cleared"
		return m, nil, true
	case "setup-backend-probe":
		return m.startSetupBackendProbe(false)
	case "setup-backend-probe-mark-failed":
		return m.startSetupBackendProbe(true)
	case "setup-factory-reset":
		return m.openSetupConfirmation("factory-reset", ""), nil, true
	case "runner-row":
		m.pressedAction = "runner-row"
		m.pressedPayload = hit.payload
		m.selectOverviewRunner(hit.payload)
		return m, nil, true
	case "runner-edit-save":
		if m.runnersWorkspace.edit == nil {
			return m, nil, false
		}
		next, cmd := m.updateEditKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		if model, ok := next.(Model); ok {
			return model, cmd, true
		}
		return m, cmd, true
	case "runner-edit-cancel":
		m.runnersWorkspace.edit = nil
		return m, nil, true
	}
	if strings.HasPrefix(hit.action, "runner-") {
		return m.handleBottomBarOrRunnerHit(hit)
	}
	return m, nil, false
}
