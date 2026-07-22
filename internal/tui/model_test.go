package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

func TestRunEnablesAlternateScreenAndMouseRenderer(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{})
	view := model.View()
	if !view.AltScreen {
		t.Fatal("View must request alternate screen")
	}
	if view.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("View mouse mode = %v, want %v", view.MouseMode, tea.MouseModeCellMotion)
	}
}

func TestWithRuntimeDiscoveryPathsInjectsExplicitPaths(t *testing.T) {
	t.Parallel()

	options := runOptions{}
	WithRuntimeDiscoveryPaths("/app/llama-runtimes", "/app/runtime-config/backends.json")(&options)
	if options.llamaRuntimeRoot != "/app/llama-runtimes" {
		t.Fatalf("llama runtime root = %q", options.llamaRuntimeRoot)
	}
	if options.backendConfigPath != "/app/runtime-config/backends.json" {
		t.Fatalf("backend config path = %q", options.backendConfigPath)
	}
}

type recordingSubmodel struct {
	updateCalled bool
	viewCalled   bool
}

func (s *recordingSubmodel) Update(m Model, msg tea.Msg) (Model, tea.Cmd, bool) {
	s.updateCalled = true
	if msg, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = msg.Width
		m.height = msg.Height
		m.clampScrollOffset()
		return m, nil, true
	}
	return m, nil, false
}

func (s *recordingSubmodel) View(_ Model, content string) string {
	s.viewCalled = true
	return content
}

func TestModelRoutesThroughSubmodelSeam(t *testing.T) {
	t.Parallel()

	submodel := &recordingSubmodel{}
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.submodels = []tuiSubmodel{submodel}

	next, cmd := model.Update(tea.WindowSizeMsg{Width: 111, Height: 27})
	if cmd != nil {
		t.Fatalf("window-size submodel returned command")
	}
	model = next.(Model)
	if !submodel.updateCalled {
		t.Fatal("submodel Update was not called")
	}
	if model.width != 111 || model.height != 27 {
		t.Fatalf("model size = %dx%d, want 111x27", model.width, model.height)
	}

	if view := model.View().Content; view == "" {
		t.Fatal("view content is empty")
	}
	if !submodel.viewCalled {
		t.Fatal("submodel View was not called")
	}
}

func TestProductionTUICodeAvoidsRenderedTextHitDiscovery(t *testing.T) {
	t.Parallel()
	forbidden := []string{
		"renderedTextHit",
		"renderedTextHitOnRow",
		"renderedTextHitInRect",
		"renderedPointHitsText",
		"renderedTokenHit",
		"renderedTokenHitOnRow",
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		source := string(data)
		for _, symbol := range forbidden {
			if strings.Contains(source, symbol) {
				t.Fatalf("%s still contains production rendered-text hit helper %q", name, symbol)
			}
		}
	}
}

func TestModelGroupsWizardState(t *testing.T) {
	t.Parallel()

	modelType := reflect.TypeOf(Model{})
	if _, ok := modelType.FieldByName("launchWorkspace"); !ok {
		t.Fatal("Model missing Launch workspace state owner")
	}
	for _, field := range []string{
		"wizardRuntime",
		"wizardBackend",
		"wizardRole",
		"wizardVariantSelection",
		"wizardModelSelection",
		"wizardOffloadMode",
		"wizardOptionPage",
		"wizardOptionOverrides",
		"wizardCommandExtras",
		"wizardRemovedDefaults",
		"wizardCommandEdit",
		"wizardCtxMenu",
		"wizardCtxArgv",
		"wizardDropdown",
		"optionModal",
		"busyWizardPorts",
	} {
		if _, ok := modelType.FieldByName(field); ok {
			t.Fatalf("Model still exposes moved wizard field %q", field)
		}
	}
}

func TestModelStartsWithInstallSetupWizardAndWorkspaces(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 32

	view := ansi.Strip(model.View().Content)
	visible := ansi.Strip(view)
	for _, expected := range []string{
		"g0liteLLaMa",
		"LiteRT: idle",
		"llama.cpp: idle",
		"Persistence: Memory",
		"Viewport: 120x32",
		"G0!",
		"Dash",
		"Install",
		"Wizard",
		"Setup",
		"Runners",
		"Chat",
	} {
		if !strings.Contains(visible, expected) {
			t.Fatalf("initial TUI missing %q:\n%s", expected, view)
		}
	}
	for _, removed := range []string{
		"Runtime:",
		"Logs",
		"Settings",
		"main-litert",
		"1 Dashboard",
		"2 Launch Wizard",
	} {
		if strings.Contains(visible, removed) {
			t.Fatalf("initial TUI should not render deprecated %q:\n%s", removed, view)
		}
	}
	if strings.Contains(visible, "3 Models") {
		t.Fatalf("initial TUI should not render the deprecated Models tab:\n%s", view)
	}
}

func TestHeaderReportsSQLitePersistence(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&persistenceTestEventLog{}))
	model := NewModel(ModelOptions{CommandBus: bus})
	if header := ansi.Strip(model.headerView()); !strings.Contains(header, "Persistence: SQLite") {
		t.Fatalf("header missing SQLite persistence mode: %q", header)
	}
}

func TestHeaderReportsSQLitePersistenceError(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&persistenceTestEventLog{err: errors.New("disk unavailable")}))
	model := NewModel(ModelOptions{CommandBus: bus})
	if header := ansi.Strip(model.headerView()); !strings.Contains(header, "Persistence: SQLite (error)") {
		t.Fatalf("header missing SQLite persistence error: %q", header)
	}
}

type persistenceTestEventLog struct{ err error }

func (*persistenceTestEventLog) AppendAction(store.ActionEnvelope) error { return nil }
func (*persistenceTestEventLog) AppendEvents([]store.StoredEvent) error  { return nil }
func (*persistenceTestEventLog) Since(store.StateRevision) ([]store.StoredEvent, error) {
	return nil, nil
}
func (l *persistenceTestEventLog) Err() error { return l.err }

func TestShellTaskbarNumberShortcutsSelectApps(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	tests := []struct {
		key  string
		want string
	}{
		{"1", "Application Home"},
		{"2", "Backend Setup"},
		{"3", "Launch Wizard"},
		{"4", "Runner slots"},
		{"5", "/v1/chat/completions"},
		{"6", "Runners Overview"},
	}
	for _, tt := range tests {
		model.chatWorkspace.state.inputFocused = false
		next, cmd := model.Update(textKey(tt.key))
		if cmd != nil {
			t.Fatalf("taskbar shortcut %s returned command", tt.key)
		}
		model = next.(Model)
		if !strings.Contains(model.View().Content, tt.want) {
			t.Fatalf("shortcut %s did not render %q:\n%s", tt.key, tt.want, model.View().Content)
		}
	}
}

func TestShellTaskbarMouseSelectsApps(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	x, y := renderedCellPositionOnLineContaining(t, model.View().Content, "G0!", "Runners")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("taskbar click returned command")
	}
	model = next.(Model)
	if !strings.Contains(model.View().Content, "Runners Overview") {
		t.Fatalf("taskbar click did not open runners app:\n%s", model.View().Content)
	}
}

func TestNoticeRendersInHeaderNotSeparateRow(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24
	model.notice = strings.Repeat("notice-token ", 12)

	view := ansi.Strip(model.View().Content)
	plainLines := strings.Split(ansi.Strip(view), "\n")
	if !strings.Contains(plainLines[1], "Viewport: 120x24") || !strings.Contains(plainLines[1], "notice-token") {
		t.Fatalf("header missing compact notice:\n%s", view)
	}
	for _, line := range append(plainLines[:1], plainLines[2:]...) {
		if strings.Contains(line, "notice-token") {
			t.Fatalf("notice rendered outside header line %q:\n%s", line, view)
		}
	}
}

func TestRunnersAppOverviewShowsRunnerTableAndRouteSelectors(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-E-1", "llamacpp", "embedding", "running"),
		testRunner("LM-R-1", "llamacpp", "reranking", "created"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("runners")

	view := compactSpaces(model.View().Content)
	for _, expected := range []string{
		"Runners Overview",
		"ID Runtime Role Backend State Port Route Task",
		"LR-M-1",
		"LM-E-1",
		"LM-R-1",
		"Keys Up/Down select Enter detail l logs s Start x Stop r Restart C Edit Cmd c Close",
		"main LR-M-1 running [choose]",
		"embedding LM-E-1 running [choose]",
		"rerank LM-R-1 created [choose]",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("runners overview missing %q:\n%s", expected, view)
		}
	}
	hit, ok := actionPayloadHit(model.buttonHitRegistry(), "dashboard-route-open", "reranking")
	if !ok {
		t.Fatalf("rerank route menu hit missing in %#v", model.buttonHitRegistry())
	}
	model, cmd, ok := model.handleButtonHit(hit)
	if !ok || cmd != nil {
		t.Fatalf("rerank route menu hit handled=%v cmd=%v", ok, cmd)
	}
	hit, ok = actionPayloadHit(model.buttonHitRegistry(), "dashboard-route-runner", "reranking:LM-R-1")
	if !ok {
		t.Fatalf("rerank route runner hit missing in %#v", model.buttonHitRegistry())
	}
	next, cmd, ok := model.handleButtonHit(hit)
	if !ok {
		t.Fatalf("rerank route runner hit not handled")
	}
	if cmd == nil {
		t.Fatalf("runners overview route selection returned no command")
	}
	message := cmd()
	afterAction, _ := next.Update(message)
	model = afterAction.(Model)
	if got := strings.Join(controller.calls, ","); got != "route:reranking:LM-R-1" {
		t.Fatalf("controller calls = %q", got)
	}
}

func TestRunnersAppNoRunnersHasCompactEmptyState(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	model.setActiveTab("runners")

	view := ansi.Strip(model.View().Content)
	if !strings.Contains(view, "No runners yet.") {
		t.Fatalf("empty runners state missing message:\n%s", view)
	}
	for _, broken := range []string{"Runner tabs", "Terminal / Logs"} {
		if strings.Contains(view, broken) {
			t.Fatalf("empty runners state contains broken control %q:\n%s", broken, view)
		}
	}
}

func TestRunnersAppSelectsRunnerRowsAndShowsScrollableLogs(t *testing.T) {
	t.Parallel()

	logs := newTUILogSource(64)
	publishRunnerLogs(logs, "LR-M-1", "main-log", 16)
	publishRunnerLogs(logs, "LM-E-1", "embed-log", 16)
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-E-1", "llamacpp", "embedding", "running"),
		}),
		Logs:    logs,
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("runners")
	model.refresh()

	view := ansi.Strip(model.View().Content)
	if !lineOrder(view, "Runners Overview", "ID       Runtime", "Terminal / Logs LR-M-1") {
		t.Fatalf("runner dashboard/table/log order wrong:\n%s", view)
	}
	if !strings.Contains(view, "main-log 15") || strings.Contains(view, "embed-log 15") {
		t.Fatalf("default selected runner logs wrong:\n%s", view)
	}

	x, y := renderedCellPositionOnLineContaining(t, model.View().Content, "LM-E-1", "llamacpp")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("runner row click returned command")
	}
	model = next.(Model)
	if model.activeTabID() != "runners" || model.runnersWorkspace.selectedRunnerID != "LM-E-1" {
		t.Fatalf("runner row click selected tab=%q runner=%q", model.activeTabID(), model.runnersWorkspace.selectedRunnerID)
	}
	view = ansi.Strip(model.View().Content)
	if !strings.Contains(view, "embed-log 15") || strings.Contains(view, "main-log 15") {
		t.Fatalf("clicked runner logs wrong:\n%s", view)
	}
}

func TestRunnersAppKeyboardSelectsRowsAndDispatchesActions(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-E-1", "llamacpp", "embedding", "stopped"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("runners")

	next, cmd := model.Update(specialKey(tea.KeyDown))
	if cmd != nil {
		t.Fatalf("row down returned command")
	}
	model = next.(Model)
	if model.runnersWorkspace.selectedRunnerID != "LM-E-1" {
		t.Fatalf("selected runner = %q, want LM-E-1", model.runnersWorkspace.selectedRunnerID)
	}

	for _, tc := range []struct {
		key  string
		call string
	}{
		{key: "s", call: "start:LM-E-1"},
		{key: "x", call: "stop:LM-E-1"},
		{key: "r", call: "restart:LM-E-1"},
	} {
		next, cmd = model.Update(textKey(tc.key))
		if cmd == nil {
			t.Fatalf("runner key %s returned no command", tc.key)
		}
		afterAction, _ := next.(Model).Update(cmd())
		model = afterAction.(Model)
		if got := controller.calls[len(controller.calls)-1]; got != tc.call {
			t.Fatalf("runner key %s call = %q, want %q", tc.key, got, tc.call)
		}
	}

	next, cmd = model.Update(textKey("C"))
	model = next.(Model)
	if cmd != nil || model.runnersWorkspace.edit == nil || model.runnersWorkspace.edit.runner.ID != "LM-E-1" || model.runnersWorkspace.edit.field != "commandLine" {
		t.Fatalf("edit command key state edit=%#v cmd=%v", model.runnersWorkspace.edit, cmd)
	}
	model.runnersWorkspace.edit = nil

	next, cmd = model.Update(textKey("l"))
	model = next.(Model)
	if cmd != nil || model.notice != "runner logs focused" {
		t.Fatalf("log focus notice=%q cmd=%v", model.notice, cmd)
	}

	next, cmd = model.Update(textKey("c"))
	if cmd == nil {
		t.Fatalf("close key returned no command")
	}
	afterAction, _ := next.(Model).Update(cmd())
	model = afterAction.(Model)
	if got := controller.calls[len(controller.calls)-1]; got != "close:LM-E-1" {
		t.Fatalf("close call = %q", got)
	}
}

func TestRunnersAppLongLogLinesStayInsideViewport(t *testing.T) {
	t.Parallel()

	logs := newTUILogSource(8)
	logs.Publish("runner:LR-M-1", "stdout", strings.Repeat("long-runner-token-", 20))
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
		}),
		Logs:    logs,
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 72
	model.height = 24
	model.setActiveTab("runners")
	model.refresh()

	for _, line := range strings.Split(model.View().Content, "\n") {
		if got := ansi.StringWidth(ansi.Strip(line)); got > model.width {
			t.Fatalf("rendered line width = %d, want <= %d:\n%q\n%s", got, model.width, line, model.View().Content)
		}
	}
}

func assertRenderedLinesWithinWidth(t *testing.T, view string, width int) {
	t.Helper()
	for _, line := range strings.Split(view, "\n") {
		if got := ansi.StringWidth(ansi.Strip(line)); got > width {
			t.Fatalf("rendered line width = %d, want <= %d:\n%q\n%s", got, width, line, view)
		}
	}
}

func TestRunnersAppLogScrollPinnedAndManual(t *testing.T) {
	t.Parallel()

	logs := newTUILogSource(128)
	publishRunnerLogs(logs, "LR-M-1", "line", 9)
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
		}),
		Logs:    logs,
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	model.setActiveTab("runners")
	model.refresh()

	bottom := model.runnersWorkspace.runnerLogBox.Offset
	logs.Publish("runner:LR-M-1", "stdout", "line pinned-new")
	model.refresh()
	if model.runnersWorkspace.runnerLogBox.Offset <= bottom || !model.runnersWorkspace.runnerLogBox.Pinned {
		t.Fatalf("pinned runner log did not follow: before=%d after=%d pinned=%v", bottom, model.runnersWorkspace.runnerLogBox.Offset, model.runnersWorkspace.runnerLogBox.Pinned)
	}

	next, _ := model.Update(specialKey(tea.KeyPgUp))
	model = next.(Model)
	manualOffset := model.runnersWorkspace.runnerLogBox.Offset
	if model.runnersWorkspace.runnerLogBox.Pinned {
		t.Fatalf("manual scroll should unpin")
	}
	logs.Publish("runner:LR-M-1", "stdout", "line manual-new")
	model.refresh()
	if model.runnersWorkspace.runnerLogBox.Offset != manualOffset || model.runnersWorkspace.runnerLogBox.Pinned {
		t.Fatalf("manual runner log scroll moved: before=%d after=%d pinned=%v", manualOffset, model.runnersWorkspace.runnerLogBox.Offset, model.runnersWorkspace.runnerLogBox.Pinned)
	}
}

func TestRunnersAppMouseWheelScrollsSelectedRunnerLog(t *testing.T) {
	t.Parallel()

	logs := newTUILogSource(128)
	publishRunnerLogs(logs, "LR-M-1", "line", 20)
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
		}),
		Logs:    logs,
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	model.setActiveTab("runners")
	model.refresh()

	bottom := model.runnersWorkspace.runnerLogBox.Offset
	next, _ := model.Update(tea.MouseWheelMsg{X: model.width + 1, Y: 0, Button: tea.MouseWheelUp})
	model = next.(Model)
	if model.runnersWorkspace.runnerLogBox.Offset != bottom {
		t.Fatalf("wheel outside runner log changed offset from %d to %d", bottom, model.runnersWorkspace.runnerLogBox.Offset)
	}

	bounds := model.runnerLogBounds()
	next, _ = model.Update(tea.MouseWheelMsg{X: bounds.Col + 1, Y: bounds.Row + 1, Button: tea.MouseWheelUp})
	model = next.(Model)
	if model.runnersWorkspace.runnerLogBox.Offset >= bottom || model.runnersWorkspace.runnerLogBox.Pinned {
		t.Fatalf("wheel inside runner log did not scroll up: before=%d after=%d pinned=%v", bottom, model.runnersWorkspace.runnerLogBox.Offset, model.runnersWorkspace.runnerLogBox.Pinned)
	}
}

func TestDashboardRendersOnlyStatusWidget(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-E-1", "llamacpp", "embedding", "created"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	view := compactSpaces(model.View().Content)
	for _, expected := range []string{
		"Status",
		"Runners by runtime LiteRT 1 alive | llama.cpp 0 alive",
		"Runners by role Main 1 alive | Embedding 0 alive | Reranking 0 alive",
		"Runner slots main LR-M-1 running | embedding none | reranking none",
		"Models Main 4 | Embedding 2 | Reranking 1",
	} {
		expected = compactSpaces(expected)
		if !strings.Contains(view, expected) {
			t.Fatalf("dashboard status missing %q:\n%s", expected, view)
		}
	}
	for _, removed := range []string{
		"System health",
		"Signal board",
		"Runtime topology",
		"Backend matrix",
		"Route map",
		"Recent activity",
		"Hotkeys",
	} {
		if strings.Contains(view, removed) {
			t.Fatalf("dashboard should not render deprecated %q:\n%s", removed, view)
		}
	}
}

func TestDashboardRendersRunnerRoleSlots(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-M-2", "llamacpp", "main", "created"),
			testRunner("LM-E-1", "llamacpp", "embedding", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	view := compactSpaces(model.View().Content)
	for _, expected := range []string{
		"Runner slots",
		"main LR-M-1 running [choose]",
		"embedding   LM-E-1 running",
		"reranking   none",
	} {
		expected = compactSpaces(expected)
		if !strings.Contains(view, expected) {
			t.Fatalf("dashboard runner slots missing %q:\n%s", expected, view)
		}
	}
}

func TestDashboardRunnerRoleDropdownSelectsRoute(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "created"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	slotRow := lineNumberContaining(model.View().Content, "main LR-M-1")
	next, cmd := model.Update(leftClick(4, slotRow))
	if cmd != nil {
		t.Fatalf("slot click returned unexpected command")
	}
	model = next.(Model)
	if !strings.Contains(model.View().Content, "Main runners") || !strings.Contains(model.View().Content, "LM-M-2") {
		t.Fatalf("runner dropdown did not open:\n%s", model.View().Content)
	}

	x, y := renderedCellPositionOnLineContaining(t, model.View().Content, "2 LM-M-2", "LM-M-2")
	next, cmd = model.Update(leftClick(x, y))
	if cmd == nil {
		t.Fatalf("runner route selection returned no command")
	}
	message := cmd()
	afterAction, _ := next.(Model).Update(message)
	model = afterAction.(Model)
	if got := strings.Join(controller.calls, ","); got != "route:main:LM-M-2" {
		t.Fatalf("controller calls = %q", got)
	}
	if !strings.Contains(compactSpaces(model.View().Content), "main LM-M-2 created [choose]") {
		t.Fatalf("dashboard did not update routed slot:\n%s", model.View().Content)
	}
}

func TestDashboardRunnerRoleDropdownKeyboardSelectsRoute(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "created"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	next, cmd := model.Update(textKey("m"))
	if cmd != nil {
		t.Fatalf("dashboard route menu key returned unexpected command")
	}
	model = next.(Model)
	if !strings.Contains(model.View().Content, "Main runners") {
		t.Fatalf("main route menu did not open:\n%s", model.View().Content)
	}

	next, cmd = model.Update(textKey("2"))
	if cmd == nil {
		t.Fatalf("dashboard route numeric key returned no command")
	}
	message := cmd()
	afterAction, _ := next.(Model).Update(message)
	model = afterAction.(Model)
	if got := strings.Join(controller.calls, ","); got != "route:main:LM-M-2" {
		t.Fatalf("controller calls = %q", got)
	}
	if !strings.Contains(compactSpaces(model.View().Content), "main LM-M-2 created [choose]") {
		t.Fatalf("keyboard route selection did not update slot:\n%s", model.View().Content)
	}
}

func TestRunnerTableUsesStableIDsRuntimeRoleAndDefaultRouteState(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "created"),
		testRunner("LM-E-1", "llamacpp", "embedding", "running"),
		testRunner("LR-R-1", "litert", "reranking", "running"),
	})
	controller.routes["main"] = "LM-M-2"
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32
	model.setActiveTab("runners")

	view := compactSpaces(model.View().Content)
	for _, expected := range []string{
		"LR-M-1 litert main",
		"LM-M-2 llamacpp main",
		"LM-E-1 llamacpp embedding",
		"LR-R-1 litert reranking",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("runner table row missing %q:\n%s", expected, view)
		}
	}
}

func TestOverlayLinePreservesBaseStylingOutsidePopup(t *testing.T) {
	t.Parallel()

	userBubble := lipgloss.NewStyle().Background(lipgloss.Color("53")).Render("colored user")
	base := "popup area          " + userBubble
	got := overlayLine(base, "Menu", 0)
	if !strings.Contains(got, "[48;5;53m") {
		t.Fatalf("overlay stripped base styling outside popup: %q", got)
	}
	if !strings.Contains(ansi.Strip(got), "Menu") || !strings.Contains(ansi.Strip(got), "colored user") {
		t.Fatalf("overlay lost text: %q", got)
	}
}

func TestDashboardMouseClickOpensModelRoleDropdown(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 32

	modelRow := lineNumberContaining(model.View().Content, "Models")
	next, cmd := model.Update(leftClick(dashboardModelMainX, modelRow))
	if cmd != nil {
		t.Fatalf("dashboard model click returned unexpected command")
	}
	updated := next.(Model)
	view := updated.View().Content
	for _, expected := range []string{
		"Main models",
		"gemma4-gguf",
		"qwen35-2b-gguf",
		"gemma4-litert",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("dashboard dropdown missing %q:\n%s", expected, view)
		}
	}
}

func TestDashboardModelDropdownUsesResponsiveLayout(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 180
	model.height = 36

	modelRow := lineNumberContaining(model.View().Content, "Models")
	next, _ := model.Update(leftClick(dashboardModelMainX, modelRow))
	wide := next.(Model)
	wideView := wide.View().Content
	if !lineContainsAll(wideView, "Status", "Main models") {
		t.Fatalf("wide dashboard dropdown should share a masonry row with status:\n%s", wideView)
	}

	wide.width = 120
	narrowView := wide.View().Content
	if lineContainsAll(narrowView, "Status", "Main models") {
		t.Fatalf("narrow dashboard dropdown should stack full-width under status:\n%s", narrowView)
	}
	for _, expected := range []string{"Status", "Main models"} {
		if !strings.Contains(narrowView, expected) {
			t.Fatalf("narrow dashboard dropdown missing %q:\n%s", expected, narrowView)
		}
	}
}

func TestMouseCanSwitchTabsFromRenderedTabRow(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24

	x, tabRow := renderedCellPosition(t, model.View().Content, "Wizard")
	next, cmd := model.Update(leftClick(x, tabRow))
	if cmd != nil {
		t.Fatalf("tab mouse click returned unexpected command")
	}
	if got := next.(Model).activeTabID(); got != "wizard" {
		t.Fatalf("active tab = %q, want wizard", got)
	}
}

func TestMouseClickOnRemovedTopTabRowDoesNotSwitchTabs(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 24

	next, cmd := model.Update(leftClick(tabBoxWidth+2, viewLineCount(model.headerView())))
	if cmd != nil {
		t.Fatalf("hidden top tab click returned unexpected command")
	}
	if got := next.(Model).activeTabID(); got != "dashboard" {
		t.Fatalf("hidden top tab click switched active tab to %q", got)
	}
}

func TestDashboardShowsBackendReadinessSummary(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		BackendReadiness: testReadinessReport(),
	})
	view := strings.Join(model.signalBoardLines(), "\n")
	if !strings.Contains(view, "Readiness") || !strings.Contains(view, "2/3 ready, 1 doctor") {
		t.Fatalf("dashboard readiness summary missing:\n%s", view)
	}
}

func TestLaunchWizardShowsBackendReadinessBadges(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
		BackendReadiness:  testReadinessReport(),
	})
	model.setActiveTab("wizard")
	model.launchWorkspace.state.runtime = "llamacpp"
	model.launchWorkspace.state.backend = "cuda13"
	model.width = 150
	model.height = 36

	view := ansi.Strip(model.View().Content)
	if !strings.Contains(view, "readiness cuda13:A") {
		t.Fatalf("wizard readiness badge missing:\n%s", view)
	}
}

func TestReadinessStateMapsVersionedCUDAOnlyWhenMetadataMatches(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		BackendReadiness: backendreadiness.Report{
			Backends: []backendreadiness.Record{{
				Runtime:  "llamacpp",
				Backend:  "cuda",
				State:    backendreadiness.StateLikely,
				Metadata: map[string]string{"cudaToolkitMajor": "13"},
			}},
		},
	})

	if got := model.readinessState("llamacpp", "cuda13"); got != backendreadiness.StateLikely {
		t.Fatalf("cuda13 readiness = %q, want likely", got)
	}
	if got := model.readinessState("llamacpp", "cuda12"); got != "" {
		t.Fatalf("cuda12 readiness = %q, want empty", got)
	}
}

func TestLaunchWizardUsesResponsiveMasonryLayout(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.width = 180
	model.height = 36

	wideView := model.View().Content
	if !lineContainsAll(wideView, "Launch Wizard", "Local Models") {
		t.Fatalf("wide wizard should render choices and local models in masonry columns:\n%s", wideView)
	}

	model.width = 120
	narrowView := model.View().Content
	if lineContainsAll(narrowView, "Launch Wizard", "Local Models") {
		t.Fatalf("narrow wizard should stack choices and local models full-width:\n%s", narrowView)
	}
	for _, expected := range []string{"Launch Wizard", "Local Models"} {
		if !strings.Contains(narrowView, expected) {
			t.Fatalf("narrow wizard missing %q:\n%s", expected, narrowView)
		}
	}
}

func TestLaunchWizardRendersFourPanels(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.width = 180
	model.height = 36
	model.launchWorkspace.state.advancedOpen = true

	view := model.View().Content
	for _, title := range []string{"Launch Wizard", "Local Models", "CLI Options", "Command Preview"} {
		if !strings.Contains(view, title) {
			t.Fatalf("wizard missing panel %q:\n%s", title, view)
		}
	}
}

func TestLaunchWizardMouseUsesRenderedRows(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController(nil)
	model := NewModel(ModelOptions{
		RunnerController:  controller,
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.width = 180
	model.height = 36

	model = clickButtonAction(t, model, "wizard-runtime-open", "runtime")
	model = clickButtonAction(t, model, "wizard-dropdown-runtime", "llamacpp")
	if strings.Contains(model.View().Content, "runtime ----") {
		t.Fatalf("wizard runtime row should not render decorative dashes:\n%s", model.View().Content)
	}
	if model.launchWorkspace.state.runtime != "llamacpp" {
		t.Fatalf("wizard did not select llama.cpp from rendered runtime row:\n%s", model.View().Content)
	}

	model = clickButtonAction(t, model, "wizard-role-open", "role")
	model = clickButtonAction(t, model, "wizard-dropdown-role", "reranking")
	if strings.Contains(model.View().Content, "model role ----") {
		t.Fatalf("wizard model role row should not render decorative dashes:\n%s", model.View().Content)
	}
	if model.launchWorkspace.state.role != "reranking" {
		t.Fatalf("wizard did not select reranking from rendered role row:\n%s", model.View().Content)
	}

	startRow := lineNumberContaining(model.View().Content, "START")
	nextModel, cmd := model.Update(leftClick(wizardStartX, startRow))
	if cmd == nil {
		t.Fatalf("wizard start click from rendered row returned no command")
	}
	message := cmd()
	afterAction, _ := nextModel.(Model).Update(message)
	updated := afterAction.(Model)
	if got := updated.activeTabID(); got != "runners" {
		t.Fatalf("active tab = %q, want runners overview", got)
	}
	if updated.runnersWorkspace.selectedRunnerID != "LM-R-1" {
		t.Fatalf("selected runner = %q, want LM-R-1", updated.runnersWorkspace.selectedRunnerID)
	}
}

func TestLaunchWizardMouseUsesVisibleTerminalCellsWithNotice(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.width = 180
	model.height = 44
	model.notice = "created runner LR-E-1"
	model.launchWorkspace.state.advancedOpen = true

	model = clickButtonAction(t, model, "wizard-runtime-open", "runtime")
	model = clickButtonAction(t, model, "wizard-dropdown-runtime", "llamacpp")
	if model.launchWorkspace.state.runtime != "llamacpp" {
		t.Fatalf("visible-cell click did not select llama.cpp:\n%s", model.View().Content)
	}

	x, y := renderedCellPosition(t, model.View().Content, "ctk")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("option visible-cell click returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.optionModal == nil || model.launchWorkspace.state.optionModal.option.ID != "cache-type-k" {
		t.Fatalf("visible-cell option click opened %#v", model.launchWorkspace.state.optionModal)
	}
}

func TestLaunchWizardTopControlClickDoesNotHitStart(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController(nil)
	model := NewModel(ModelOptions{
		RunnerController:  controller,
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
		ManagedScreen:     true,
	})
	model.setActiveTab("wizard")
	model.width = 150
	model.height = 44
	model.notice = "created runner LR-M-2"

	model = clickButtonAction(t, model, "wizard-runtime-open", "runtime")
	if len(controller.calls) != 0 {
		t.Fatalf("runtime click created runner: %#v", controller.calls)
	}
	model = clickButtonAction(t, model, "wizard-dropdown-runtime", "llamacpp")
	if model.launchWorkspace.state.runtime != "llamacpp" {
		t.Fatalf("runtime click did not select llama.cpp:\n%s", model.View().Content)
	}
}

func TestLaunchWizardScrolledManagedScreenOptionClickUsesVisibleCells(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
		ManagedScreen:     true,
	})
	model.setActiveTab("wizard")
	model.width = 80
	model.height = 24
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true
	for offset := 0; offset < 40; offset++ {
		model.scrollOffset = offset
		if strings.Contains(model.View().Content, "ctk") {
			break
		}
	}

	x, y := renderedCellPosition(t, model.View().Content, "ctk")
	if hit, ok := model.buttonHitAt(x, y); !ok || hit.action != "wizard-option" || hit.payload != "cache-type-k" {
		t.Fatalf("visible option hit = %#v ok=%v at %d,%d\n%s", hit, ok, x, y, model.View().Content)
	}
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("option click returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.optionModal == nil || model.launchWorkspace.state.optionModal.option.ID != "cache-type-k" {
		t.Fatalf("scrolled visible-cell option click opened %#v", model.launchWorkspace.state.optionModal)
	}
}

func TestLaunchWizardCLIOptionPrefixHitsOpenExactEditor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		label string
		id    string
	}{
		{label: "fit", id: "fit"},
		{label: "fitt", id: "fit-target"},
		{label: "fitc", id: "fit-ctx"},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			model := NewModel(ModelOptions{
				RunnerController:  newFakeRunnerController(nil),
				Logs:              newTUILogSource(8),
				Catalog:           testCatalogWithPresentModels(t),
				LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
				BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
				ManagedScreen:     true,
			})
			model.setActiveTab("wizard")
			model.width = 180
			model.height = 40
			model.toggleWizardRuntime()
			model.launchWorkspace.state.advancedOpen = true

			row, ok := wizardOptionRow(model.View().Content, tc.label)
			if !ok {
				t.Fatalf("%s row missing:\n%s", tc.label, model.View().Content)
			}
			hit, ok := actionPayloadHit(model.buttonHitRegistry(), "wizard-option", tc.id)
			if !ok || hit.row != row {
				t.Fatalf("%s hit = %#v ok=%v want row %d", tc.label, hit, ok, row)
			}
			next, cmd := model.Update(leftClick(hit.start+1, hit.row))
			if cmd != nil {
				t.Fatalf("%s click returned unexpected command", tc.label)
			}
			model = next.(Model)
			if model.launchWorkspace.state.optionModal == nil || model.launchWorkspace.state.optionModal.option.ID != tc.id {
				t.Fatalf("%s click opened %#v", tc.label, model.launchWorkspace.state.optionModal)
			}
		})
	}
}

func TestLaunchWizardFittSaveUpdatesCommandPreview(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
		ManagedScreen:     true,
	})
	model.setActiveTab("wizard")
	model.width = 180
	model.height = 40
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	model = clickButtonAction(t, model, "wizard-option", "fit-target")
	if model.launchWorkspace.state.optionModal == nil || model.launchWorkspace.state.optionModal.option.ID != "fit-target" {
		t.Fatalf("fitt click opened %#v", model.launchWorkspace.state.optionModal)
	}
	next, _ := model.Update(textKey("2048"))
	model = next.(Model)
	model = clickButtonAction(t, model, "modal-save", "")

	if got := wizardCommandPreviewForTest(t, model); !strings.Contains(got, "-fitt 2048") {
		t.Fatalf("preview = %q, want -fitt 2048", got)
	}
}

func TestRunnerBodyMouseActionsUseSharedController(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "created"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 30
	runner, ok := model.runnerByID("LR-M-1")
	if !ok {
		t.Fatal("missing runner")
	}

	for _, tc := range []struct {
		label string
		want  string
	}{
		{label: "Start", want: "start:LR-M-1"},
		{label: "Stop", want: "stop:LR-M-1"},
		{label: "Restart", want: "restart:LR-M-1"},
		{label: "Edit Cmd", want: "edit"},
		{label: "Close", want: "close:LR-M-1"},
	} {
		view := model.runnerView(runner)
		page := model.runnerPageForView(view, runner)
		hit, ok := actionPayloadHit(page.Hits(), runnerActionForLabel(tc.label), runner.ID)
		if !ok {
			t.Fatalf("%s runner hit missing in %#v", tc.label, page.Hits())
		}
		next, cmd, handled := model.handleButtonHit(hit)
		if !handled {
			t.Fatalf("%s hit not handled", tc.label)
		}
		if tc.want == "edit" {
			updated := next
			if cmd != nil || updated.runnersWorkspace.edit == nil || updated.runnersWorkspace.edit.field != "commandLine" {
				t.Fatalf("%s body click edit state = %#v cmd=%v", tc.label, updated.runnersWorkspace.edit, cmd)
			}
			model = updated
			model.runnersWorkspace.edit = nil
			continue
		}
		if cmd == nil {
			t.Fatalf("%s body click returned no command", tc.label)
		}
		message := cmd()
		afterAction, _ := next.Update(message)
		model = afterAction.(Model)
		if got := controller.calls[len(controller.calls)-1]; got != tc.want {
			t.Fatalf("%s body call = %q, want %q", tc.label, got, tc.want)
		}
	}
}

func TestRunnerTabUsesResponsiveMasonryLayout(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 180
	model.height = 36

	runner, ok := model.runnerByID("LR-M-1")
	if !ok {
		t.Fatal("missing runner")
	}
	wideView := model.runnerView(runner)
	if !lineContainsAll(wideView, "Runner LR-M-1", "Routes / Controls") {
		t.Fatalf("wide runner view should render details and controls in masonry columns:\n%s", wideView)
	}

	model.width = 120
	narrowView := model.runnerView(runner)
	if lineContainsAll(narrowView, "Runner LR-M-1", "Routes / Controls") {
		t.Fatalf("narrow runner view should stack details and controls full-width:\n%s", narrowView)
	}
	for _, expected := range []string{"Runner LR-M-1", "Routes / Controls"} {
		if !strings.Contains(narrowView, expected) {
			t.Fatalf("narrow runner view missing %q:\n%s", expected, narrowView)
		}
	}
}

func TestBottomBarListsGlobalMenuAndCurrentTabActions(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24

	view := model.View().Content
	bottom := lastNonEmptyLine(view)
	for _, expected := range []string{
		"G0!",
		"Dash",
		"Install",
		"Wizard",
		"Setup",
		"Runners",
		"Chat",
	} {
		if !strings.Contains(bottom, expected) {
			t.Fatalf("bottom action bar missing %q in %q:\n%s", expected, bottom, view)
		}
	}
	for _, unwanted := range []string{"F1", "Tab Next", "Shift+Tab", "Ctrl+C", "Close"} {
		if strings.Contains(bottom, unwanted) {
			t.Fatalf("bottom action bar still contains %q in %q", unwanted, bottom)
		}
	}

	next, _ := model.Update(textKey("3"))
	updated := next.(Model)
	wizardBottom := lastNonEmptyLine(updated.View().Content)
	if !strings.Contains(wizardBottom, "Wizard") || strings.Contains(wizardBottom, "Tab Next") {
		t.Fatalf("wizard bottom action bar = %q:\n%s", wizardBottom, updated.View().Content)
	}
}

func TestTopAndBottomBarsTakeFullWidth(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ManagedScreen:    true,
	})
	model.width = 120
	model.height = 24

	view := model.View().Content
	lines := strings.Split(view, "\n")
	if got := ansi.StringWidth(ansi.Strip(lines[0])); got != model.width {
		t.Fatalf("top bar width = %d, want %d:\n%s", got, model.width, view)
	}
	bottom := lastRenderedLineWithContent(view)
	if got := ansi.StringWidth(ansi.Strip(bottom)); got != model.width {
		t.Fatalf("bottom bar width = %d, want %d in %q:\n%s", got, model.width, bottom, view)
	}
}

func TestTopBarAppliesBackgroundUnderStatusText(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ManagedScreen:    true,
	})
	model.width = 120
	model.height = 24

	header := strings.Split(model.View().Content, "\n")[1]
	for _, expected := range []string{
		"\x1b[30;48;5;250mLiteRT:",
		"\x1b[30;48;5;250mllama.cpp:",
		"\x1b[30;48;5;250mRunners:",
	} {
		if !strings.Contains(header, expected) {
			t.Fatalf("top bar text missing background %q in:\n%q", expected, header)
		}
	}
}

func TestFullViewBottomBarStaysOnTerminalBottom(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24

	lines := strings.Split(model.View().Content, "\n")
	if got := len(lines); got != model.height {
		t.Fatalf("view line count = %d, want %d:\n%s", got, model.height, model.View().Content)
	}
	if bottom := lines[model.height-1]; !strings.Contains(bottom, "G0!") {
		t.Fatalf("bottom row missing action bar: %q\n%s", bottom, model.View().Content)
	}
}

func TestManagedRunnerBottomBarStaysOnTerminalBottom(t *testing.T) {
	t.Parallel()

	runner := testRunner("LM-M-1", "llamacpp", "main", "running")
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ManagedScreen:    true,
	})
	model.width = 247
	model.height = 68
	model.setActiveTab("runners")
	model.selectOverviewRunner("LM-M-1")

	lines := strings.Split(model.View().Content, "\n")
	if got := len(lines); got != model.height {
		t.Fatalf("view line count = %d, want %d:\n%s", got, model.height, model.View().Content)
	}
	bottom := ansi.Strip(lines[len(lines)-1])
	if !strings.Contains(bottom, "G0!") || !strings.Contains(bottom, "Runner LM-M-1") {
		t.Fatalf("managed runner bottom row missing action bar: %q\n%s", bottom, model.View().Content)
	}
}

func TestManagedPrimaryTabsStayInsideViewport(t *testing.T) {
	t.Parallel()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	for _, tabID := range []string{"dashboard", "wizard", "setup", "runner:LR-M-1", "chat"} {
		model := NewModel(ModelOptions{
			RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
			Logs:             newTUILogSource(8),
			Catalog:          testCatalogWithPresentModels(t),
			ManagedScreen:    true,
		})
		model.width = 88
		model.height = 25
		model.setActiveTab(tabID)
		assertManagedViewWithinBounds(t, model)
	}
}

func assertManagedViewWithinBounds(t *testing.T, model Model) {
	t.Helper()
	view := model.View().Content
	lines := strings.Split(view, "\n")
	if got := len(lines); got != model.height {
		t.Fatalf("view line count = %d, want %d:\n%s", got, model.height, view)
	}
	for i, line := range lines {
		if width := ansi.StringWidth(ansi.Strip(line)); width > model.width {
			t.Fatalf("line %d width = %d, want <= %d:\n%s", i, width, model.width, view)
		}
	}
	bottom := ansi.Strip(lines[len(lines)-1])
	if !strings.Contains(bottom, "G0!") {
		t.Fatalf("bottom row missing action bar: %q\n%s", bottom, view)
	}
}

func TestViewRendersMutedBackdropAndTintedPanels(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24

	view := model.View().Content
	for _, backgroundCode := range []string{
		"\x1b[48;5;30m",
		"\x1b[48;5;250m",
	} {
		if !strings.Contains(view, backgroundCode) {
			t.Fatalf("view missing background code %q:\n%s", backgroundCode, view)
		}
	}

	warmPanel := renderPanel("Warm", []string{"card"}, "214")
	if !strings.Contains(warmPanel, "\x1b[48;5;250m") {
		t.Fatalf("warm panel missing Win98 grey background:\n%s", warmPanel)
	}
}

func TestWin98ReportedSurfacesAvoidLegacyNeonBorders(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	input := NewTextAreaField(24, 3)
	model.launchWorkspace.state.optionModal = &optionModal{
		option: wizardCLIOption{
			Long:        "--ctx-size",
			Description: "context size",
			DefaultText: "default",
		},
		input: input,
	}

	for name, rendered := range map[string]string{
		"option modal":     renderPanelSpec(model.optionModalSpec(), model.width),
		"empty transcript": model.chatMessagesBoxView(3),
		"input box":        model.chatInputBoxView(),
	} {
		for _, legacy := range []string{"38;5;205m", "38;5;45m", "38;5;214m"} {
			if strings.Contains(rendered, legacy) {
				t.Fatalf("%s uses legacy neon border %s:\n%s", name, legacy, rendered)
			}
		}
	}
}

func TestBottomBarMouseActionsDoNotRequireFKeys(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24

	next, cmd := model.Update(leftClick(2, model.height-1))
	if cmd != nil {
		t.Fatalf("menu mouse click returned unexpected command")
	}
	updated := next.(Model)
	if !strings.Contains(updated.View().Content, "Global menu") {
		t.Fatalf("menu click did not open global menu:\n%s", updated.View().Content)
	}

	x, _ := renderedCellPositionOnLineContaining(t, model.View().Content, "G0!", "Chat")
	next, cmd = model.Update(leftClick(x, model.height-1))
	if cmd != nil {
		t.Fatalf("chat tab mouse click returned unexpected command")
	}
	if got := next.(Model).activeTabID(); got != "chat" {
		t.Fatalf("chat bottom click active tab = %q, want chat", got)
	}
}

func TestBottomBarHitsComeFromButtonGroupLayout(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 72
	model.height = 24

	view := model.View().Content
	footerRow := lastLineNumberContainingText(view, "G0!")
	if footerRow < 0 {
		t.Fatalf("footer missing:\n%s", view)
	}
	segments := model.bottomActionSegments()
	hits := model.bottomActionHits(footerRow)
	if len(segments) != len(hits) {
		t.Fatalf("segments=%#v hits=%#v", segments, hits)
	}
	for index, hit := range hits {
		segment := segments[index]
		if hit.row != footerRow {
			t.Fatalf("footer hit row = %d, want %d: %#v", hit.row, footerRow, hit)
		}
		if hit.start < 1 || hit.end > model.width-1 || hit.start >= hit.end {
			t.Fatalf("footer hit outside rendered bar: %#v width=%d", hit, model.width)
		}
		if hit.action != segment.id || hit.start != segment.start || hit.end != segment.end {
			t.Fatalf("hit[%d]=%#v segment=%#v", index, hit, segment)
		}
	}
}

func TestRenderActionButtonStates(t *testing.T) {
	t.Parallel()
	palette := tuiPalettes()[0]

	enabledRaw := renderActionButton("Start", palette, actionButtonState{})
	disabledRaw := renderActionButton("Start", palette, actionButtonState{Disabled: true})
	selectedRaw := renderActionButton("Start", palette, actionButtonState{Selected: true})
	pressedRaw := renderActionButton("Start", palette, actionButtonState{Pressed: true})
	enabled := ansi.Strip(enabledRaw)

	if enabled != "[Start]" {
		t.Fatalf("enabled button = %q", enabled)
	}
	if strings.Contains(enabledRaw, "48;5;244") || strings.Contains(enabledRaw, "\x1b[107m") {
		t.Fatalf("button renderer still uses colored separator cells: %q", enabledRaw)
	}
	for name, value := range map[string]string{
		"disabled": disabledRaw,
		"selected": selectedRaw,
		"pressed":  pressedRaw,
	} {
		if value == enabledRaw {
			t.Fatalf("%s state should differ from enabled: %q", name, value)
		}
	}
	if narrow := ansi.Strip(renderActionButton("Shift+Tab Prev", palette, actionButtonState{MaxWidth: 10})); ansi.StringWidth(narrow) > 10 {
		t.Fatalf("narrow button width = %d, want <= 10: %q", ansi.StringWidth(narrow), narrow)
	}
}

func TestButtonPressedRequiresExactPayload(t *testing.T) {
	t.Parallel()
	model := Model{pressedAction: "runner-row", pressedPayload: "LR-M-1"}

	if !model.buttonPressed("runner-row", "LR-M-1") {
		t.Fatal("matching payload should be pressed")
	}
	if model.buttonPressed("runner-row", "") {
		t.Fatal("empty payload should not match non-empty pressed payload")
	}
	if model.buttonPressed("runner-row", "LM-E-1") {
		t.Fatal("different payload should not be pressed")
	}
}

func TestBottomActionBarRendersBoxedButtonsAndPressedFeedback(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 150
	model.height = 44

	bottom := ansi.Strip(strings.Split(model.View().Content, "\n")[model.height-1])
	if strings.Contains(bottom, " | ") {
		t.Fatalf("bottom action bar still uses flat separators: %q", bottom)
	}
	if !strings.Contains(bottom, "[G0!]") || !strings.Contains(bottom, "[Dash]") || !strings.Contains(bottom, "[Wizard]") {
		t.Fatalf("bottom action bar missing boxed buttons: %q", bottom)
	}

	x, _ := renderedCellPositionOnLineContaining(t, model.View().Content, "Wizard", "Wizard")
	next, cmd := model.Update(leftClick(x, model.height-1))
	if cmd != nil {
		t.Fatalf("launch mouse click returned unexpected command")
	}
	pressed := next.(Model)
	bottom = ansi.Strip(strings.Split(pressed.View().Content, "\n")[pressed.height-1])
	if !strings.Contains(bottom, "[Wizard]") {
		t.Fatalf("pressed bottom action not visible: %q", bottom)
	}

	cleared, _ := pressed.Update(leftRelease(x, model.height-1))
	bottom = ansi.Strip(strings.Split(cleared.(Model).View().Content, "\n")[pressed.height-1])
	if strings.Contains(bottom, "╚ Launch ╝") {
		t.Fatalf("pressed action did not clear on mouse release: %q", bottom)
	}
}

func TestBottomActionBarNarrowWidthKeepsHitsInsideVisibleBoxes(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 32
	model.height = 10

	bottom := ansi.Strip(strings.Split(model.View().Content, "\n")[model.height-1])
	if ansi.StringWidth(bottom) > model.width {
		t.Fatalf("bottom action bar width = %d, want <= %d: %q", ansi.StringWidth(bottom), model.width, bottom)
	}
	if strings.Contains(bottom, "Shift+Tab Prev") {
		t.Fatalf("low-priority label should hide at narrow width: %q", bottom)
	}
	for _, hit := range model.buttonHitRegistry() {
		if hit.row == model.height-1 && hit.end > model.width {
			t.Fatalf("bottom hit target exceeds visible width: %#v bottom=%q", hit, bottom)
		}
	}
}

func TestLaunchWizardRendersThemedOptionBarsAndModelHighlight(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		LlamaRuntimeRoot: testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
	})
	model.setActiveTab("wizard")
	model.width = 120
	model.height = 36

	choiceLines := model.wizardChoiceLines()
	expectedWidth := model.wizardContentWidth()
	selectorBlock := ansi.Strip(choiceLines[0])
	for _, expected := range []string{"runtime", "model role", "model id", "gemma4-litert"} {
		if !strings.Contains(selectorBlock, expected) {
			t.Fatalf("wizard selector block missing %q:\n%s", expected, selectorBlock)
		}
	}
	if strings.ContainsAny(selectorBlock, "+|") {
		t.Fatalf("wizard selectors still use ASCII boxes:\n%s", selectorBlock)
	}
	if got := lipgloss.Width(choiceLines[2]); got != expectedWidth {
		t.Fatalf("wizard start row width = %d, want %d: %q", got, expectedWidth, choiceLines[2])
	}

	modelLines := model.wizardLocalModelLines()
	if len(modelLines) == 0 {
		t.Fatalf("expected local model rows")
	}
	if got := lipgloss.Width(modelLines[0]); got != expectedWidth {
		t.Fatalf("selected model row width = %d, want %d: %q", got, expectedWidth, modelLines[0])
	}
	if !strings.HasPrefix(strings.TrimSpace(ansi.Strip(modelLines[0])), "> ") {
		t.Fatalf("selected model row should keep visible selected marker: %q", modelLines[0])
	}
}

func TestLaunchWizardHidesConfiguredNotWorkingBackends(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "gpu": {"working": true},
      "npu": {"working": false}
    },
    "llamacpp": {
      "cpu": {"working": true},
      "cuda13": {"working": false}
    }
  }
}`
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cpu-x64", "llama-win-cuda-13.3-x64"),
		BackendConfigPath: configPath,
	})
	model.setActiveTab("wizard")
	model.width = 140
	model.height = 36

	compactView := compactSpaces(model.View().Content)
	if !strings.Contains(compactView, "LiteRT backend [cpu] [gpu]") {
		t.Fatalf("wizard should keep working/default LiteRT backends:\n%s", model.View().Content)
	}
	if strings.Contains(compactView, "npu") {
		t.Fatalf("wizard should hide configured not-working LiteRT npu backend:\n%s", model.View().Content)
	}

	model.toggleWizardRuntime()
	compactView = compactSpaces(model.View().Content)
	if !strings.Contains(compactView, "llama type [cpu]") {
		t.Fatalf("wizard should keep working llama cpu backend:\n%s", model.View().Content)
	}
	if strings.Contains(compactView, "cuda13") {
		t.Fatalf("wizard should hide configured not-working llama cuda13 backend:\n%s", model.View().Content)
	}
}

func TestBackendStatusCacheUsesMtimeAndFallback(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "backends.json")
	oldTime := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	newTime := oldTime.Add(time.Hour)
	writeBackendConfigForTest(t, configPath, true)
	setPathTimes(t, configPath, oldTime)

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		BackendConfigPath: configPath,
	})
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "gpu", "npu"}) {
		t.Fatalf("initial backend options = %#v", got)
	}

	writeBackendConfigForTest(t, configPath, false)
	setPathTimes(t, configPath, oldTime)
	model.refresh()
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "gpu", "npu"}) {
		t.Fatalf("unchanged mtime backend options = %#v, want cached gpu visible", got)
	}

	setPathTimes(t, configPath, newTime)
	model.refresh()
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "npu"}) {
		t.Fatalf("changed mtime backend options = %#v, want gpu hidden", got)
	}

	if err := os.WriteFile(configPath, []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write invalid backend config: %v", err)
	}
	setPathTimes(t, configPath, newTime.Add(time.Hour))
	model.refresh()
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "npu"}) {
		t.Fatalf("load error backend options = %#v, want previous fallback", got)
	}
}

func TestBackendStatusCacheReloadsMissingFileWhenCreated(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "backends.json")
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		BackendConfigPath: configPath,
	})
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "gpu", "npu"}) {
		t.Fatalf("missing config backend options = %#v", got)
	}

	writeBackendConfigForTest(t, configPath, false)
	model.refresh()
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "npu"}) {
		t.Fatalf("created config backend options = %#v, want gpu hidden", got)
	}
}

func TestLaunchWizardClassifiesMacLlamaRuntimeAsMetal(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "llamacpp": {
      "cpu": {"working": false},
      "metal": {"working": true}
    }
  }
}`
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-macos-arm64"),
		BackendConfigPath: configPath,
	})
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	if got := model.launchWorkspace.state.backend; got != "metal" {
		t.Fatalf("wizard backend for macOS llama runtime = %q, want metal", got)
	}
	variant, ok := model.selectedLlamaRuntimeVariant()
	if !ok {
		t.Fatal("expected selected macOS llama runtime variant")
	}
	if variant.Backend != "metal" {
		t.Fatalf("macOS llama variant backend = %q, want metal", variant.Backend)
	}
	if strings.Contains(compactSpaces(model.View().Content), "llama type [cpu]") {
		t.Fatalf("disabled cpu backend should not remain visible for macOS llama runtime:\n%s", model.View().Content)
	}
	compactView := compactSpaces(model.View().Content)
	if !strings.Contains(compactView, "llama type [metal]") {
		t.Fatalf("macOS llama runtime should only expose metal in wizard:\n%s", model.View().Content)
	}
	for _, impossible := range []string{"cuda13", "cuda12", "openvino", "sycl"} {
		if strings.Contains(compactView, impossible) {
			t.Fatalf("macOS llama runtime should not expose %s in wizard:\n%s", impossible, model.View().Content)
		}
	}
}

func TestLlamaRuntimeVariantCacheUsesRootMtimeAndInvalidation(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	oldTime := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	newTime := oldTime.Add(time.Hour)
	createLlamaRuntimeFixture(t, root, "llama-win-cpu-x64")
	setPathTimes(t, root, oldTime)

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		LlamaRuntimeRoot: root,
	})
	if got := model.availableLlamaTypeOptions(); !reflect.DeepEqual(got, []string{"cpu"}) {
		t.Fatalf("initial llama options = %#v", got)
	}

	createLlamaRuntimeFixture(t, root, "llama-win-cuda-13.3-x64")
	setPathTimes(t, root, oldTime)
	model.refresh()
	if got := model.availableLlamaTypeOptions(); !reflect.DeepEqual(got, []string{"cpu"}) {
		t.Fatalf("unchanged root mtime llama options = %#v, want cached cpu only", got)
	}

	setPathTimes(t, root, newTime)
	model.refresh()
	if got := model.availableLlamaTypeOptions(); !reflect.DeepEqual(got, []string{"cpu", "cuda13"}) {
		t.Fatalf("changed root mtime llama options = %#v, want cpu and cuda13", got)
	}

	createLlamaRuntimeFixture(t, root, "llama-linux-openvino-x64")
	setPathTimes(t, root, newTime)
	model.refresh()
	if got := model.availableLlamaTypeOptions(); !reflect.DeepEqual(got, []string{"cpu", "cuda13"}) {
		t.Fatalf("unchanged root mtime after openvino = %#v, want cached cpu and cuda13", got)
	}
	model.invalidateLlamaRuntimeVariantsCache()
	model.refresh()
	if got := model.availableLlamaTypeOptions(); !reflect.DeepEqual(got, []string{"cpu", "openvino", "cuda13"}) {
		t.Fatalf("invalidated llama options = %#v, want cpu, openvino, and cuda13", got)
	}
}

func TestLlamaRuntimeVariantCacheReloadsMissingRootWhenCreated(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "llama-runtimes")
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		LlamaRuntimeRoot: root,
	})
	if got := model.availableLlamaTypeOptions(); len(got) != 0 {
		t.Fatalf("missing root llama options = %#v, want none", got)
	}

	createLlamaRuntimeFixture(t, root, "llama-win-cpu-x64")
	model.refresh()
	if got := model.availableLlamaTypeOptions(); !reflect.DeepEqual(got, []string{"cpu"}) {
		t.Fatalf("created root llama options = %#v, want cpu", got)
	}
}

func TestSetupTabRendersOnlyInstalledLlamaRuntimeBackends(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "backends.json")
	config := `{
  "version": 1,
  "runtimes": {
    "litert": {
      "cpu": {"working": true},
      "gpu": {"working": false}
    },
    "llamacpp": {
      "cpu": {"working": false},
      "metal": {"working": true},
      "openvino": {"working": true},
      "cuda13": {"working": false}
    }
  }
}`
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-macos-arm64"),
		BackendConfigPath: configPath,
	})
	model.setActiveTab("setup")
	model.width = 140
	model.height = 36

	view := model.View().Content
	compactView := compactSpaces("Backend Setup\n" + strings.Join(model.setupBackendLines(), "\n"))
	for _, expected := range []string{
		"Backend Setup",
		"LiteRT cpu enabled",
		"LiteRT gpu disabled",
		"LiteRT npu enabled",
		"llama.cpp metal enabled",
		"Click a backend row to toggle it.",
	} {
		if !strings.Contains(compactView, expected) {
			t.Fatalf("setup tab missing %q:\n%s", expected, view)
		}
	}
	for _, impossible := range []string{
		"llama.cpp cpu",
		"llama.cpp openvino",
		"llama.cpp cuda13",
		"llama.cpp cuda12",
		"llama.cpp sycl",
	} {
		if strings.Contains(compactView, impossible) {
			t.Fatalf("setup tab should not show unavailable %q:\n%s", impossible, view)
		}
	}
}

func TestSetupAndWizardKeepInstalledCudaLlamaBackends(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		LlamaRuntimeRoot: testLlamaRuntimeRoot(
			t,
			"llama-win-cuda-13.3-x64",
			"llama-linux-cuda-12-x64",
		),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.width = 140
	model.height = 36

	model.toggleWizardRuntime()
	compactView := compactSpaces(model.View().Content)
	if !strings.Contains(compactView, "llama type [cuda13] [cuda12]") {
		t.Fatalf("wizard should expose installed CUDA llama runtimes:\n%s", model.View().Content)
	}
	for _, unavailable := range []string{" metal", " openvino", " sycl"} {
		if strings.Contains(compactView, unavailable) {
			t.Fatalf("wizard should not expose unavailable llama backend %q:\n%s", unavailable, model.View().Content)
		}
	}

	model.setActiveTab("setup")
	setupView := compactSpaces(strings.Join(model.setupBackendLines(), "\n"))
	for _, expected := range []string{"llama.cpp cuda13 enabled", "llama.cpp cuda12 enabled"} {
		if !strings.Contains(setupView, expected) {
			t.Fatalf("setup should expose installed CUDA backend %q:\n%s", expected, model.View().Content)
		}
	}
	for _, unavailable := range []string{"llama.cpp metal", "llama.cpp openvino", "llama.cpp sycl"} {
		if strings.Contains(setupView, unavailable) {
			t.Fatalf("setup should not expose unavailable llama backend %q:\n%s", unavailable, model.View().Content)
		}
	}
}

func TestSetupTabRendersHardwareAndRecommendations(t *testing.T) {
	t.Parallel()

	inventory := hardware.Inventory{
		OS:           "windows",
		Architecture: "amd64",
		CPU:          hardware.CPUInfo{Model: "Intel Core Ultra 9", LogicalCores: 16},
		GPUs: []hardware.GPU{{
			ID:     "gpu-0",
			Name:   "NVIDIA RTX 5090",
			Vendor: "NVIDIA",
			Kind:   "discrete",
			CUDA:   &hardware.CUDAInfo{DriverSupportedMajor: 12, ToolkitMajor: 13},
		}},
		Accelerators: []hardware.Accelerator{{ID: "cpu", State: "available", Source: "runtime"}},
	}
	llamaRoot := testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64")
	if err := os.WriteFile(filepath.Join(llamaRoot, ".selected"), []byte("llama-win-cuda-13.3-x64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  llamaRoot,
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
		HardwareInventory: inventory,
		BackendReadiness:  backendreadiness.Evaluate(inventory, runtimeconfig.Status{}),
	})
	model.setActiveTab("setup")
	model.width = 160
	model.height = 44

	view := model.View().Content
	compactView := compactSpaces(view)
	for _, expected := range []string{
		"Hardware",
		"OS windows amd64",
		"CPU Intel Core Ultra 9 16 cores",
		"GPU NVIDIA RTX 5090 NVIDIA discrete",
		"Recommended runtimes",
		"llama.cpp cuda13 likely selected",
		"llama.cpp cuda12 likely candidate",
		"llama.cpp openvino unknown candidate",
		"CPU fallback llama.cpp cpu available candidate",
	} {
		if !strings.Contains(compactView, expected) {
			t.Fatalf("setup hardware/recommendations missing %q:\n%s", expected, view)
		}
	}
}

func TestSetupRecommendationsCoverMacMetalAndCPUOnly(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		inventory hardware.Inventory
		runtimes  []string
		want      []string
	}{
		{
			name: "mac metal",
			inventory: hardware.Inventory{
				OS:           "darwin",
				Architecture: "arm64",
				CPU:          hardware.CPUInfo{Model: "Apple M3", LogicalCores: 8},
				GPUs:         []hardware.GPU{{ID: "gpu-0", Name: "Apple M3", Vendor: "Apple", Kind: "integrated", Accelerators: []string{"metal"}}},
				Accelerators: []hardware.Accelerator{{ID: "metal", State: "available", Source: "system_profiler"}},
			},
			runtimes: []string{"llama-macos-arm64"},
			want:     []string{"llama.cpp metal likely installed", "CPU fallback llama.cpp cpu available candidate"},
		},
		{
			name: "cpu only",
			inventory: hardware.Inventory{
				OS:           "linux",
				Architecture: "amd64",
				CPU:          hardware.CPUInfo{Model: "AMD Ryzen 7", LogicalCores: 8},
				Accelerators: []hardware.Accelerator{{ID: "cpu", State: "available", Source: "runtime"}},
			},
			want: []string{"CPU fallback llama.cpp cpu available candidate"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := NewModel(ModelOptions{
				RunnerController:  newFakeRunnerController(nil),
				Logs:              newTUILogSource(8),
				Catalog:           testCatalogWithPresentModels(t),
				LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, tc.runtimes...),
				BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
				HardwareInventory: tc.inventory,
				BackendReadiness:  backendreadiness.Evaluate(tc.inventory, runtimeconfig.Status{}),
			})
			compactView := compactSpaces(strings.Join(model.setupRecommendationLines(), "\n"))
			for _, want := range tc.want {
				if !strings.Contains(compactView, want) {
					t.Fatalf("recommendations missing %q:\n%s", want, strings.Join(model.setupRecommendationLines(), "\n"))
				}
			}
		})
	}
}

func TestSetupToggleWritesConfigAndUpdatesWizardVisibilityImmediately(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "nested", "backends.json")
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cpu-x64"),
		BackendConfigPath: configPath,
	})
	model.setActiveTab("setup")
	model.width = 140
	model.height = 36

	next, cmd := model.Update(specialKey(tea.KeyDown))
	if cmd != nil {
		t.Fatalf("setup down key returned unexpected command")
	}
	model = next.(Model)
	if model.setupWorkspace.setupSelection != 1 {
		t.Fatalf("setup selection = %d, want gpu row", model.setupWorkspace.setupSelection)
	}

	next, cmd = model.Update(specialKey(tea.KeyEnter))
	if cmd != nil {
		t.Fatalf("setup enter returned unexpected command")
	}
	model = next.(Model)
	if got := backendWorkingValue(t, configPath, "litert", "gpu"); got {
		t.Fatal("setup toggle should write litert gpu working=false")
	}
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "npu"}) {
		t.Fatalf("litert backend options after disable = %#v, want cpu and npu", got)
	}
	model.setActiveTab("wizard")
	wizardChoices := compactSpaces(strings.Join(model.wizardChoiceLines(), " "))
	if strings.Contains(wizardChoices, "gpu") {
		t.Fatalf("wizard should hide disabled gpu immediately:\n%s", strings.Join(model.wizardChoiceLines(), "\n"))
	}

	model.setActiveTab("setup")
	next, cmd = model.Update(textKey(" "))
	if cmd != nil {
		t.Fatalf("setup space returned unexpected command")
	}
	model = next.(Model)
	if got := backendWorkingValue(t, configPath, "litert", "gpu"); !got {
		t.Fatal("setup toggle should write litert gpu working=true")
	}
	if got := model.litertBackendOptions(); !reflect.DeepEqual(got, []string{"cpu", "gpu", "npu"}) {
		t.Fatalf("litert backend options after enable = %#v, want cpu, gpu, and npu", got)
	}
	model.setActiveTab("wizard")
	wizardChoices = compactSpaces(strings.Join(model.wizardChoiceLines(), " "))
	if !strings.Contains(wizardChoices, "LiteRT backend [cpu] [gpu] [npu]") {
		t.Fatalf("wizard should show enabled gpu immediately:\n%s", strings.Join(model.wizardChoiceLines(), "\n"))
	}
}

func TestSetupRuntimeButtonsUseInstallerAndRefreshWizard(t *testing.T) {
	t.Parallel()

	installer := &fakeSetupRuntimeInstaller{
		candidates: []runtimeinstaller.Candidate{{
			Key:     "llama-fixture",
			Kind:    runtimeinstaller.KindLlamaCPP,
			Backend: "cpu",
			Label:   "llama fixture",
		}},
	}
	model := NewModel(ModelOptions{
		RuntimeInstaller:  installer,
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t),
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	model.setActiveTab("install")
	model.width = 140
	model.height = 36

	hit, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-runtime-install", "llama-fixture")
	if !ok {
		t.Fatalf("missing runtime install hit in %#v\n%s", model.buttonHitRegistry(), model.View().Content)
	}
	next, cmd, ok := model.handleButtonHit(hit)
	if !ok || cmd == nil {
		t.Fatalf("runtime install hit handled=%v cmd=%v", ok, cmd)
	}
	model = next
	if task, ok := model.taskByStatePath(runtimeTaskStatePath("llama-fixture")); !ok || task.Status != store.TaskRunning {
		t.Fatalf("runtime install task = %#v, ok=%v", task, ok)
	}
	dup, dupCmd, dupOK := model.handleButtonHit(hit)
	if !dupOK || dupCmd != nil {
		t.Fatalf("duplicate install handled=%v cmd=%v", dupOK, dupCmd)
	}
	if !strings.Contains(dup.notice, "already running") {
		t.Fatalf("duplicate notice = %q", dup.notice)
	}

	msg := cmd().(runtimeInstallMsg)
	nextModel, _ := model.Update(msg)
	model = nextModel.(Model)
	if got := strings.Join(installer.calls, ","); got != "install:llama-fixture" {
		t.Fatalf("installer calls = %q", got)
	}
	if task, ok := model.taskByStatePath(runtimeTaskStatePath("llama-fixture")); !ok || task.Status != store.TaskCompleted {
		t.Fatalf("completed runtime install task = %#v, ok=%v", task, ok)
	}
	installer.candidates[0].Installed = true
	model.refresh()
	if _, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-runtime-select", "llama-fixture"); !ok {
		t.Fatalf("missing runtime select hit after install:\n%s", model.View().Content)
	}
}

func TestSetupRuntimeFailureShowsAndClearsCandidateError(t *testing.T) {
	t.Parallel()

	installer := &fakeSetupRuntimeInstaller{
		candidates: []runtimeinstaller.Candidate{{
			Key:     "llama-fixture",
			Kind:    runtimeinstaller.KindLlamaCPP,
			Backend: "cpu",
			Label:   "llama fixture",
		}},
		installErrors: map[string]error{"llama-fixture": fmt.Errorf("installer failed")},
	}
	model := NewModel(ModelOptions{
		RuntimeInstaller:  installer,
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t),
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	model.setActiveTab("install")
	model.width = 140
	model.height = 36

	next, cmd, ok := model.startSetupRuntimeAction("install", "llama-fixture")
	if !ok || cmd == nil {
		t.Fatalf("runtime install action handled=%v cmd=%v", ok, cmd)
	}
	model = next
	msg := cmd().(runtimeInstallMsg)
	nextModel, _ := model.Update(msg)
	model = nextModel.(Model)
	if !strings.Contains(ansi.Strip(model.View().Content), "failed") || !strings.Contains(ansi.Strip(model.View().Content), "installer failed") {
		t.Fatalf("runtime error missing from setup view:\n%s", ansi.Strip(model.View().Content))
	}

	installer.installErrors = nil
	next, cmd, ok = model.startSetupRuntimeAction("install", "llama-fixture")
	if !ok || cmd == nil {
		t.Fatalf("retry runtime install handled=%v cmd=%v", ok, cmd)
	}
	model = next
	if _, ok := model.setupWorkspace.setupRuntimeErrors["llama-fixture"]; ok {
		t.Fatalf("retry should clear stale runtime error: %#v", model.setupWorkspace.setupRuntimeErrors)
	}
	msg = cmd().(runtimeInstallMsg)
	nextModel, _ = model.Update(msg)
	model = nextModel.(Model)
	if strings.Contains(ansi.Strip(model.View().Content), "installer failed") {
		t.Fatalf("runtime error should clear after successful retry:\n%s", ansi.Strip(model.View().Content))
	}
}

func TestSetupModelDownloadActionsUseCatalogSourceAndRedactSource(t *testing.T) {
	t.Parallel()

	modelHost := newModelContentServer(t)
	modelCatalog := catalog.NewDefault(
		t.TempDir(),
		catalog.WithBaseURL(modelHost.URL),
		catalog.WithEntrySHA256("gemma4-litert", "c7a3a8c7435ef8e4cf1ca2d261f7e09ca85de6cdb70f7c689a836680523a180c"),
	)
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           modelCatalog,
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	model.setActiveTab("install")
	model.width = 160
	model.height = 44
	model.setupWorkspace.setupSourceURL = modelHost.URL + "/s/secret-token"

	view := model.View().Content
	if strings.Contains(view, "secret-token") {
		t.Fatalf("setup view leaked source URL:\n%s", view)
	}
	hit, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-model-download", "gemma4-litert")
	if !ok {
		t.Fatalf("missing model download hit in %#v\n%s", model.buttonHitRegistry(), view)
	}
	next, cmd, ok := model.handleButtonHit(hit)
	if !ok || cmd == nil {
		t.Fatalf("model download hit handled=%v cmd=%v", ok, cmd)
	}
	model = next
	if task, ok := model.taskByStatePath(modelDownloadStatePath("gemma4-litert")); !ok || task.Status != store.TaskRunning {
		t.Fatalf("model download task = %#v, ok=%v", task, ok)
	}
	dup, dupCmd, dupOK := model.handleButtonHit(hit)
	if !dupOK || dupCmd != nil {
		t.Fatalf("duplicate model download handled=%v cmd=%v", dupOK, dupCmd)
	}
	if !strings.Contains(dup.notice, "already running") {
		t.Fatalf("duplicate model notice = %q", dup.notice)
	}

	msg := cmd().(modelDownloadMsg)
	nextModel, _ := model.Update(msg)
	model = nextModel.(Model)
	if msg.err != nil {
		t.Fatalf("download command failed: %v", msg.err)
	}
	if task, ok := model.taskByStatePath(modelDownloadStatePath("gemma4-litert")); !ok || task.Status != store.TaskCompleted {
		t.Fatalf("completed model download task = %#v, ok=%v", task, ok)
	}
	if entry, ok := findModelEntry(model.models, "gemma4-litert"); !ok || entry.State != catalog.StatePresent {
		t.Fatalf("downloaded model state = %#v, ok=%v", entry, ok)
	}
}

func TestSetupMaintenanceFactoryResetRequiresConfirmation(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {ID: "chat-1", Source: store.SourceTUI},
			},
		},
		Settings: store.EffectiveSettings(store.AppState{}),
		UI:       store.UIState{ActiveTab: "setup"},
	})
	backendConfigPath := filepath.Join(t.TempDir(), "backends.json")
	if err := os.WriteFile(backendConfigPath, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Maintenance: fakeTUIMaintenanceService{reset: func(ctx context.Context) error {
			if err := bus.Reset(ctx); err != nil {
				return err
			}
			return os.Remove(backendConfigPath)
		}},
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		CommandBus:        bus,
		BackendConfigPath: backendConfigPath,
	})
	model.setActiveTab("setup")
	model.width = 150
	model.height = 44

	hit, ok := actionHit(model.buttonHitRegistry(), "setup-factory-reset")
	if !ok {
		t.Fatalf("missing factory reset hit in %#v\n%s", model.buttonHitRegistry(), model.View().Content)
	}
	next, cmd, ok := model.handleButtonHit(hit)
	if !ok || cmd != nil {
		t.Fatalf("factory reset hit handled=%v cmd=%v", ok, cmd)
	}
	model = next
	if view := ansi.Strip(model.View().Content); !strings.Contains(view, "Confirm factory reset") || !strings.Contains(view, "database state and runtime-config/backends.json") {
		t.Fatalf("confirmation prompt missing details:\n%s", view)
	}

	nextModel, cmd := model.Update(specialKey(tea.KeyEsc))
	if cmd != nil {
		t.Fatalf("escape returned command")
	}
	model = nextModel.(Model)
	if strings.Contains(ansi.Strip(model.View().Content), "Confirm factory reset") {
		t.Fatalf("escape should close confirmation:\n%s", model.View().Content)
	}

	next, _, _ = model.handleButtonHit(hit)
	model = next
	nextModel, cmd = model.Update(specialKey(tea.KeyEnter))
	if cmd != nil {
		t.Fatal("enter before typing confirmation phrase should not return reset command")
	}
	model = nextModel.(Model)
	if !strings.Contains(model.notice, "type RESET APP STATE") {
		t.Fatalf("notice = %q", model.notice)
	}
	for _, r := range "RESET APP STATE" {
		nextModel, cmd = model.Update(tea.KeyPressMsg{Text: string(r)})
		if cmd != nil {
			t.Fatalf("typing %q returned command", r)
		}
		model = nextModel.(Model)
	}
	nextModel, cmd = model.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("enter after typing confirmation phrase should return reset command")
	}
	msg := cmd().(setupMaintenanceMsg)
	if msg.action != "factory-reset" || msg.err != nil {
		t.Fatalf("maintenance reset msg = %#v", msg)
	}
	nextModel, _ = nextModel.(Model).Update(msg)
	model = nextModel.(Model)
	if _, err := os.Stat(backendConfigPath); !os.IsNotExist(err) {
		t.Fatalf("backend config still exists or stat error: %v", err)
	}
	if state := bus.State(); state.Revision != 0 || len(state.Chat.Sessions) != 0 || state.Settings.Version != 0 {
		t.Fatalf("state after reset = %#v", state)
	}
	if !strings.Contains(model.notice, "factory reset complete") {
		t.Fatalf("notice = %q", model.notice)
	}
}

func TestSetupBatchModelDownloadClearsAllTasksOnPartialFailure(t *testing.T) {
	t.Parallel()

	modelHost := newModelContentServer(t)
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog: catalog.NewDefault(
			t.TempDir(),
			catalog.WithBaseURL(modelHost.URL),
			catalog.WithEntrySHA256("gemma4-litert", "c7a3a8c7435ef8e4cf1ca2d261f7e09ca85de6cdb70f7c689a836680523a180c"),
		),
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	requests := []catalog.DownloadRequest{
		model.modelDownloadRequest("gemma4-litert", catalog.DownloadSource{}),
		model.modelDownloadRequest("missing-fixture", catalog.DownloadSource{}),
	}

	next, cmd, ok := model.startSetupModelDownloads(requests)
	if !ok || cmd == nil {
		t.Fatalf("batch download handled=%v cmd=%v", ok, cmd)
	}
	model = next
	if task, ok := model.taskByStatePath(modelDownloadStatePath("gemma4-litert")); !ok || task.Status != store.TaskRunning {
		t.Fatalf("first batch model task = %#v, ok=%v", task, ok)
	}
	if task, ok := model.taskByStatePath(modelDownloadStatePath("missing-fixture")); !ok || task.Status != store.TaskRunning {
		t.Fatalf("second batch model task = %#v, ok=%v", task, ok)
	}
	msg := cmd().(modelDownloadMsg)
	if msg.err == nil {
		t.Fatal("batch download should fail on missing catalog entry")
	}
	if !reflect.DeepEqual(msg.ids, []string{"gemma4-litert", "missing-fixture"}) {
		t.Fatalf("batch failure ids = %#v", msg.ids)
	}
	nextModel, _ := model.Update(msg)
	model = nextModel.(Model)
	if task, ok := model.taskByStatePath(modelDownloadStatePath("gemma4-litert")); !ok || task.Status != store.TaskCompleted {
		t.Fatalf("first batch model task after failure = %#v, ok=%v", task, ok)
	}
	if task, ok := model.taskByStatePath(modelDownloadStatePath("missing-fixture")); !ok || task.Status != store.TaskFailed {
		t.Fatalf("second batch model task after failure = %#v, ok=%v", task, ok)
	}
}

func TestSetupBackendProbeActionsRefreshBackendStatus(t *testing.T) {
	t.Parallel()

	backendConfigPath := filepath.Join(t.TempDir(), "backends.json")
	prober := &fakeTUIBackendProber{path: backendConfigPath}
	model := NewModel(ModelOptions{
		BackendProber:     prober,
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		BackendConfigPath: backendConfigPath,
		HardwareInventory: hardware.Inventory{OS: "linux", Architecture: "amd64"},
		BackendReadiness:  backendreadiness.Report{Backends: []backendreadiness.Record{{Runtime: "llamacpp", Backend: "cpu", State: backendreadiness.StateAvailable}}},
	})
	model.setActiveTab("setup")
	model.width = 140
	model.height = 36

	hit, ok := actionHit(model.buttonHitRegistry(), "setup-backend-probe")
	if !ok {
		t.Fatalf("missing backend probe hit in %#v\n%s", model.buttonHitRegistry(), model.View().Content)
	}
	next, cmd, ok := model.handleButtonHit(hit)
	if !ok || cmd == nil {
		t.Fatalf("backend probe hit handled=%v cmd=%v", ok, cmd)
	}
	model = next
	if task, ok := model.taskByStatePath(backendProbeStatePath()); !ok || task.Status != store.TaskRunning {
		t.Fatalf("backend probe task = %#v, ok=%v", task, ok)
	}
	dup, dupCmd, dupOK := model.handleButtonHit(hit)
	if !dupOK || dupCmd != nil {
		t.Fatalf("duplicate backend probe handled=%v cmd=%v", dupOK, dupCmd)
	}
	if !strings.Contains(dup.notice, "already running") {
		t.Fatalf("duplicate probe notice = %q", dup.notice)
	}

	msg := cmd().(backendProbeMsg)
	if msg.err != nil {
		t.Fatalf("backend probe command failed: %v", msg.err)
	}
	nextModel, _ := model.Update(msg)
	model = nextModel.(Model)
	if task, ok := model.taskByStatePath(backendProbeStatePath()); !ok || task.Status != store.TaskCompleted {
		t.Fatalf("completed backend probe task = %#v, ok=%v", task, ok)
	}
	if result, ok := model.backendStatus.Result("llamacpp", "cpu"); !ok || !result.Working || result.Output != "probe ok" {
		t.Fatalf("backend status result = %#v, ok=%v", result, ok)
	}
	if len(prober.requests) != 1 || prober.requests[0].MarkFailed {
		t.Fatalf("probe requests = %#v", prober.requests)
	}

	nextModel, cmd = model.Update(textKey("f"))
	if cmd == nil {
		t.Fatal("setup failed-mark key should return command")
	}
	model = nextModel.(Model)
	msg = cmd().(backendProbeMsg)
	if msg.err != nil || !msg.markFailed {
		t.Fatalf("failed-mark probe message = %#v", msg)
	}
	nextModel, _ = model.Update(msg)
	model = nextModel.(Model)
	if result, ok := model.backendStatus.Result("llamacpp", "cpu"); !ok || result.Working {
		t.Fatalf("failed mark status result = %#v, ok=%v", result, ok)
	}
}

func TestFooterShowsCompactTaskSummary(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{Items: map[string]store.Task{
			"task-running": {ID: "task-running", Kind: store.TaskKindModelDownload, Status: store.TaskRunning, StatePath: "models.gemma4-litert.download"},
			"task-failed":  {ID: "task-failed", Kind: store.TaskKindBackendProbe, Status: store.TaskFailed, StatePath: "backendProbes", Error: "probe failed"},
		}},
	})
	model := NewModel(ModelOptions{
		CommandBus:       bus,
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 36

	footer := ansi.Strip(model.footerView())
	if !strings.Contains(footer, "Tasks: 1 active, 1 failed") {
		t.Fatalf("footer task summary missing: %q", footer)
	}
}

func TestRunnersTableProjectsRunnerTaskState(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "stopped"),
	})
	bus := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{Items: map[string]store.Task{
			"runner-task": {
				ID:        "runner-task",
				Kind:      store.TaskKindRunnerStart,
				Status:    store.TaskRunning,
				StatePath: "runners.LR-M-1.start",
			},
		}},
	})
	model := NewModel(ModelOptions{
		CommandBus:       bus,
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.setActiveTab("runners")
	model.width = 140
	model.height = 36

	if got := model.runnerTaskSummary(controller.runners[0]); got != "running" {
		t.Fatalf("runner task summary = %q", got)
	}
	if !strings.Contains(ansi.Strip(model.View().Content), "running") {
		t.Fatalf("runner task state missing from view:\n%s", ansi.Strip(model.View().Content))
	}
}

func TestChatActiveCompletionVisibilityStaysLocal(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.cancel = func() {}
	model.chatWorkspace.state.activeRequestID = 77

	view := ansi.Strip(model.View().Content)
	if !strings.Contains(view, "processing") || !strings.Contains(view, "Cancel") {
		t.Fatalf("chat local busy/cancel state missing:\n%s", view)
	}
}

func TestInstallKeyboardActionsAndManagedPanelPaging(t *testing.T) {
	t.Parallel()

	installer := &fakeSetupRuntimeInstaller{
		candidates: []runtimeinstaller.Candidate{{
			Key:     "runtime-a",
			Kind:    runtimeinstaller.KindLlamaCPP,
			Backend: "cpu",
			Label:   "runtime A",
		}, {
			Key:       "runtime-b",
			Kind:      runtimeinstaller.KindLlamaCPP,
			Backend:   "metal",
			Label:     "runtime B",
			Installed: true,
		}},
	}
	modelHost := newModelContentServer(t)
	model := NewModel(ModelOptions{
		RuntimeInstaller: installer,
		RunnerController: newFakeRunnerController(nil),
		Maintenance:      fakeTUIMaintenanceService{},
		Logs:             newTUILogSource(8),
		Catalog: catalog.NewDefault(
			t.TempDir(),
			catalog.WithBaseURL(modelHost.URL),
			catalog.WithEntrySHA256("gemma4-litert", "c7a3a8c7435ef8e4cf1ca2d261f7e09ca85de6cdb70f7c689a836680523a180c"),
		),
		ManagedScreen:     true,
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	model.setActiveTab("install")
	model.width = 140
	model.height = 22

	next, cmd := model.Update(textKey("i"))
	if cmd == nil {
		t.Fatal("install key should return command")
	}
	if msg := cmd().(runtimeInstallMsg); msg.action != "install" || msg.key != "runtime-a" {
		t.Fatalf("install key message = %#v", msg)
	}
	model = next.(Model)
	if task, ok := model.taskByStatePath(runtimeTaskStatePath("runtime-a")); !ok || task.Status != store.TaskRunning {
		t.Fatalf("install key runtime task = %#v, ok=%v", task, ok)
	}

	next, cmd = model.Update(textKey("s"))
	if cmd == nil {
		t.Fatal("install select key should return command")
	}
	if msg := cmd().(runtimeInstallMsg); msg.action != "select" || msg.key != "runtime-b" {
		t.Fatalf("select key message = %#v", msg)
	}
	model = next.(Model)

	next, cmd = model.Update(textKey("d"))
	if cmd == nil {
		t.Fatal("install download key should return command")
	}
	if msg := cmd().(modelDownloadMsg); len(msg.ids) == 0 || msg.ids[0] == "" {
		t.Fatalf("download key message = %#v", msg)
	}

	view := model.View().Content
	if got := viewLineCount(view); got != model.height {
		t.Fatalf("managed install view lines = %d, want %d\n%s", got, model.height, view)
	}
	if !strings.Contains(view, "G0!") {
		t.Fatalf("managed install view lost footer:\n%s", view)
	}
	if bottom := ansi.Strip(lastRenderedLineWithContent(view)); !strings.Contains(bottom, "▲") || !strings.Contains(bottom, "▼") || strings.Contains(bottom, "Box") {
		t.Fatalf("managed install view missing panel arrows in %q:\n%s", bottom, ansi.Strip(view))
	}
	segments := model.bottomActionSegments()
	for index := 0; index+2 < len(segments); index++ {
		if segments[index].id != "panel-up" || segments[index+1].id != "app:"+appInstall || segments[index+2].id != "panel-down" {
			continue
		}
		if segments[index].end != segments[index+1].start || segments[index+1].end != segments[index+2].start {
			t.Fatalf("panel arrows are not attached to Install: %#v", segments[index:index+3])
		}
		segments = nil
		break
	}
	if segments != nil {
		t.Fatalf("panel arrows do not flank Install: %#v", model.bottomActionSegments())
	}
	assertCompleteTopLevelPanels(t, view)

	next, cmd = model.Update(specialKey(tea.KeyPgDown))
	if cmd != nil {
		t.Fatalf("install page down returned command")
	}
	model = next.(Model)
	if model.scrollOffset == 0 {
		t.Fatalf("install PgDn should replace the visible panel:\n%s", view)
	}
	view = model.View().Content
	if strings.Contains(view, "Application Home") || !strings.Contains(view, "Model Folder") {
		t.Fatalf("install PgDn did not replace the first panel with the next panel:\n%s", ansi.Strip(view))
	}
	assertCompleteTopLevelPanels(t, view)

	model = clickButtonAction(t, model, "panel-up", "▲")
	if model.scrollOffset != 0 || !strings.Contains(model.View().Content, "Application Home") {
		t.Fatalf("install panel arrow did not restore the previous panel:\n%s", ansi.Strip(model.View().Content))
	}
}

func assertCompleteTopLevelPanels(t *testing.T, view string) {
	t.Helper()
	open := 0
	for _, line := range strings.Split(ansi.Strip(view), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "┌") && strings.HasSuffix(line, "┐"):
			open++
		case strings.HasPrefix(line, "└") && strings.HasSuffix(line, "┘"):
			open--
			if open < 0 {
				t.Fatalf("panel bottom rendered without its top:\n%s", ansi.Strip(view))
			}
		}
	}
	if open != 0 {
		t.Fatalf("managed view clipped a panel boundary:\n%s", ansi.Strip(view))
	}
}

func TestSetupReadinessChecklistPrioritizesTaskProjection(t *testing.T) {
	t.Parallel()

	bus := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{Items: map[string]store.Task{
			"runtime-running": {
				ID:        "runtime-running",
				Kind:      store.TaskKindRuntimeInstall,
				Status:    store.TaskRunning,
				StatePath: store.StatePath(runtimeTaskStatePath("runtime-a")),
				Progress:  store.TaskProgress{Message: "installing"},
			},
			"probe-failed": {
				ID:        "probe-failed",
				Kind:      store.TaskKindBackendProbe,
				Status:    store.TaskFailed,
				StatePath: store.StatePath(backendProbeStatePath()),
				Error:     "probe failed",
			},
		}},
	})
	model := NewModel(ModelOptions{
		CommandBus: bus,
		RuntimeInstaller: &fakeSetupRuntimeInstaller{
			candidates: []runtimeinstaller.Candidate{{
				Key:     "runtime-a",
				Kind:    runtimeinstaller.KindLlamaCPP,
				Backend: "cpu",
				Label:   "runtime A",
			}},
		},
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           catalog.NewDefault(t.TempDir()),
		ManagedScreen:     true,
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
		HardwareInventory: hardware.Inventory{OS: "darwin", Architecture: "arm64", CPU: hardware.CPUInfo{Model: "Apple M3", LogicalCores: 8}},
	})
	model.setActiveTab("setup")
	model.width = 80
	model.height = 24

	view := ansi.Strip(model.View().Content)
	for _, expected := range []string{
		"Readiness Checklist",
		"Hardware ready",
		"Backend probes failed: probe failed",
		"G0!",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("setup readiness missing %q:\n%s", expected, view)
		}
	}
	fullSetup := ansi.Strip(model.setupView())
	if lineNumberContaining(fullSetup, "Readiness Checklist") > lineNumberContaining(fullSetup, "Backend Setup") {
		t.Fatalf("readiness checklist should render before setup actions:\n%s", fullSetup)
	}
	model.setActiveTab("install")
	view = ansi.Strip(model.installView())
	for _, expected := range []string{"Install Readiness", "Runtime running: installing", "Required models missing"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("install readiness missing %q:\n%s", expected, view)
		}
	}
}

func TestSetupScrolledHitsMatchVisibleRows(t *testing.T) {
	t.Parallel()

	modelHost := newModelContentServer(t)
	model := NewModel(ModelOptions{
		RuntimeInstaller: &fakeSetupRuntimeInstaller{
			candidates: []runtimeinstaller.Candidate{{
				Key:     "runtime-a",
				Kind:    runtimeinstaller.KindLlamaCPP,
				Backend: "cpu",
				Label:   "runtime A",
			}},
		},
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog: catalog.NewDefault(
			t.TempDir(),
			catalog.WithBaseURL(modelHost.URL),
			catalog.WithEntrySHA256("gemma4-gguf", "c7a3a8c7435ef8e4cf1ca2d261f7e09ca85de6cdb70f7c689a836680523a180c"),
		),
		ManagedScreen:     true,
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	model.setActiveTab("install")
	model.width = 100
	model.height = 18

	for attempt := 0; attempt < 6 && !strings.Contains(ansi.Strip(model.View().Content), "Download"); attempt++ {
		next, cmd := model.Update(specialKey(tea.KeyPgDown))
		if cmd != nil {
			t.Fatalf("setup page down returned command")
		}
		model = next.(Model)
	}
	if model.scrollOffset == 0 {
		t.Fatal("setup should scroll before checking hit rows")
	}

	view := model.View().Content
	assertCompleteTopLevelPanels(t, view)
	viewLines := strings.Split(ansi.Strip(view), "\n")
	for _, hit := range model.buttonHitRegistry() {
		if !strings.HasPrefix(hit.action, "setup-") {
			continue
		}
		if hit.row < model.contentTopRow() {
			t.Fatalf("setup hit row %d leaked above body after scroll: %#v\n%s", hit.row, hit, strings.Join(viewLines, "\n"))
		}
		if hit.row >= len(viewLines) {
			t.Fatalf("setup hit row %d beyond visible lines %d: %#v", hit.row, len(viewLines), hit)
		}
		line := viewLines[hit.row]
		switch hit.action {
		case "setup-runtime-install":
			if !strings.Contains(line, "Install") {
				t.Fatalf("runtime install hit row %d is not on visible Install line: %q\n%s", hit.row, line, strings.Join(viewLines, "\n"))
			}
		case "setup-model-download":
			if !strings.Contains(line, "Download") {
				t.Fatalf("model download hit row %d is not on visible Download line: %q\n%s", hit.row, line, strings.Join(viewLines, "\n"))
			}
		case "setup-source-edit":
			if !strings.Contains(line, "Set Nextcloud") {
				t.Fatalf("source edit hit row %d is not on visible source line: %q\n%s", hit.row, line, strings.Join(viewLines, "\n"))
			}
		}
	}

	x, y := renderedCellPosition(t, view, "Download")
	next, cmd := model.Update(leftClick(x+len("Download")/2, y))
	if cmd == nil {
		t.Fatalf("visible Download click returned no command at %d,%d\nhits=%#v\n%s", x, y, model.buttonHitRegistry(), ansi.Strip(view))
	}
	model = next.(Model)
	msg := cmd().(modelDownloadMsg)
	if msg.err != nil || msg.id == "" {
		t.Fatalf("visible Download click message = %#v", msg)
	}
	if task, ok := model.taskByStatePath(modelDownloadStatePath(msg.id)); !ok || task.Status != store.TaskRunning {
		t.Fatalf("visible Download click model task = %#v, ok=%v", task, ok)
	}
}

func TestLaunchWizardOptionBarsDoNotUseDecorativeDashesOrTextFainting(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile("page_wizard.go")
	if err != nil {
		t.Fatalf("read page_wizard.go: %v", err)
	}
	value := string(source)
	start := strings.Index(value, "func (m Model) wizardOptionBar(")
	end := strings.Index(value, "func (m Model) wizardStartLine()")
	if start < 0 || end < 0 || end <= start {
		t.Fatalf("could not locate wizard option renderer in page_wizard.go")
	}
	renderer := value[start:end]
	if strings.Contains(renderer, `Render(label + " ----")`) {
		t.Fatalf("wizard option renderer still emits decorative dashes")
	}
	if strings.Contains(renderer, "Faint(true)") {
		t.Fatalf("wizard option renderer should dim colors, not text")
	}
}

func TestLaunchWizardChromeUsesCenteredPaletteBoxes(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 32
	model.setActiveTab("wizard")

	tabs := ansi.Strip(model.tabBar())
	if strings.Contains(tabs, "\n") {
		t.Fatalf("tab bar should stay compact and single-line:\n%s", tabs)
	}
	for _, centered := range []string{
		"1 Dashboard",
		"2 ○ Chat no main",
		"3 Runners",
		"4 Benchmark",
		"5 Wizard",
		"6 Setup",
		"7 Install",
	} {
		if !strings.Contains(tabs, centered) {
			t.Fatalf("tab bar missing centered box %q:\n%s", centered, tabs)
		}
	}

	choice := strings.Join(model.wizardChoiceLines(), "\n")
	visibleChoice := ansi.Strip(choice)
	for _, centered := range []string{
		"runtime: litert v",
		"model role: main v",
	} {
		if !strings.Contains(visibleChoice, centered) {
			t.Fatalf("wizard controls missing centered box %q:\n%s", centered, visibleChoice)
		}
	}

	palette := model.palette()
	if palette.id != "win98" {
		t.Fatalf("default palette id = %q, want win98", palette.id)
	}
	if palette.backdrop != win98Workspace || palette.footerBG != win98ButtonFace || panelBackgroundForAccent("214") != win98ButtonFace {
		t.Fatalf("Win98 palette should use teal workspace with grey chrome: %#v", palette)
	}
}

func TestLaunchWizardDefaultPathHidesAdvancedOptionEditing(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 80
	model.height = 24
	model.setActiveTab("wizard")

	view := ansi.Strip(model.View().Content)
	for _, expected := range []string{"Launch Wizard", "Advanced options", "Command Preview", "START"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("launch default missing %q:\n%s", expected, view)
		}
	}
	for _, hidden := range []string{"CLI Options", "[c] model default"} {
		if strings.Contains(view, hidden) {
			t.Fatalf("launch default should hide advanced %q:\n%s", hidden, view)
		}
	}
	for _, action := range []string{"wizard-option", "wizard-command-edit"} {
		if buttonHitsContainAction(model.buttonHitRegistry(), action) {
			t.Fatalf("launch default should hide %s hit in %#v", action, model.buttonHitRegistry())
		}
	}

	hit, ok := actionHit(model.buttonHitRegistry(), "wizard-advanced-toggle")
	if !ok {
		t.Fatalf("advanced toggle hit missing in %#v\n%s", model.buttonHitRegistry(), view)
	}
	next, cmd := model.Update(leftClick(hit.start, hit.row))
	if cmd != nil {
		t.Fatalf("advanced click returned unexpected command")
	}
	model = next.(Model)
	if !strings.Contains(ansi.Strip(model.View().Content), "CLI Options") {
		t.Fatalf("advanced click should reveal CLI options:\n%s", ansi.Strip(model.View().Content))
	}
	if !buttonHitsContainAction(model.buttonHitRegistry(), "wizard-option") ||
		!buttonHitsContainAction(model.buttonHitRegistry(), "wizard-command-edit") {
		t.Fatalf("advanced hits missing in %#v", model.buttonHitRegistry())
	}

	next, cmd = model.Update(textKey("a"))
	if cmd != nil {
		t.Fatalf("advanced keyboard toggle returned unexpected command")
	}
	if strings.Contains(ansi.Strip(next.(Model).View().Content), "CLI Options") {
		t.Fatalf("advanced keyboard toggle should close CLI options:\n%s", ansi.Strip(next.(Model).View().Content))
	}
}

func TestWin98ControlStatesRenderWithNonHueMarkers(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 32
	model.setActiveTab("wizard")

	tabs := model.tabBar()
	if !strings.Contains(tabs, "\x1b[1;30;107m") {
		t.Fatalf("active tab should render pressed Win98 control:\n%q", tabs)
	}
	if selectedToken("litert", true) != "[litert]" || selectedToken("litert", false) != "litert" {
		t.Fatalf("selectedToken should use brackets for selected state")
	}

	missing := statusBadge("missing")
	if !strings.Contains(missing, "\x1b[1;38;5;88m") || ansi.Strip(missing) != "missing" {
		t.Fatalf("disabled/error status should keep text plus Win98 error color:\n%q", missing)
	}
}

func TestLaunchWizardCLIOptionsRenderAsButtonRowsAndBottomEditor(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	lines := model.wizardCLIOptionLines()
	if len(lines) == 0 {
		t.Fatalf("wizard CLI options empty")
	}
	expectedWidth := model.wizardContentWidth()
	for index, line := range lines {
		if strings.Contains(line, "\n") {
			t.Fatalf("CLI option row %d should stay single-line: %q", index, line)
		}
		if got := lipgloss.Width(line); got != expectedWidth {
			t.Fatalf("CLI option row %d width = %d, want %d: %q", index, got, expectedWidth, line)
		}
	}
	first := ansi.Strip(lines[0])
	if strings.Contains(first, "-") {
		t.Fatalf("CLI option row should not show flag prefixes: %q", first)
	}
	if !strings.Contains(first, "c") || !strings.Contains(first, "Context size") {
		t.Fatalf("CLI option row should be button-like with description: %q", first)
	}
	if !strings.HasPrefix(first, "[c] model default  Context size") {
		t.Fatalf("CLI option row should use compact button/value columns: %q", first)
	}
	second := ansi.Strip(lines[1])
	if !strings.HasPrefix(second, "[ctk] f16            KV cache K") {
		t.Fatalf("CLI option row should keep compact button/value columns: %q", second)
	}
	if !strings.Contains(lines[0], "38;5;0;48;5;250m") || !strings.Contains(ansi.Strip(lines[0]), "[c]") {
		t.Fatalf("CLI option command should be black on Win98 raised row:\n%q", lines[0])
	}
	if !strings.Contains(lines[0], "38;5;236;48;5;250mContext size") {
		t.Fatalf("CLI option description should be dark gray on Win98 raised row:\n%q", lines[0])
	}

	x, y := renderedTextPosition(t, model.View().Content, "ctk")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("option click returned unexpected command")
	}
	model = next.(Model)
	view := model.View().Content

	if model.launchWorkspace.state.optionModal == nil {
		t.Fatalf("option editor missing:\n%s", view)
	}
	if distance := absInt(model.launchWorkspace.state.optionModal.popover.Rect.Row - (y + 1)); distance > 1 {
		t.Fatalf("option editor should pop up near clicked row, got click row %d editor row %d:\n%s", y, model.launchWorkspace.state.optionModal.popover.Rect.Row, view)
	}
	for _, expected := range []string{
		"--cache-type-k",
		"KV cache K quantization type.",
		"Input",
		"Save",
		"Reset",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("option editor missing %q:\n%s", expected, view)
		}
	}
}

func TestLaunchWizardCLIOptionWholeRowClickOpensPopup(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	view := model.View().Content
	_, y := renderedTextPosition(t, view, "KV cache K")
	next, cmd := model.Update(leftClick(model.width-8, y))
	if cmd != nil {
		t.Fatalf("row click returned unexpected command")
	}
	if next.(Model).launchWorkspace.state.optionModal == nil {
		t.Fatalf("wide row click did not open option popup:\n%s", next.(Model).View().Content)
	}
}

func TestLaunchWizardCLIOptionsPageThreePlusFitAndClickInPlace(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 72
	model.height = 44
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true
	if pages := model.wizardCLIOptionPageCount(); pages < 4 {
		t.Fatalf("test needs page 4+ options, got %d", pages)
	}

	for page := 2; page < model.wizardCLIOptionPageCount(); page++ {
		model.launchWorkspace.state.optionPage = page
		for index, line := range model.wizardCLIOptionLines() {
			if got, want := lipgloss.Width(line), model.wizardContentWidth(); got != want {
				t.Fatalf("page %d row %d width = %d, want %d: %q", page+1, index, got, want, ansi.Strip(line))
			}
		}
	}

	model.launchWorkspace.state.optionPage = 3
	hit, ok := actionPayloadHit(model.buttonHitRegistry(), "wizard-option", "spec-draft-n-max")
	if !ok {
		t.Fatalf("spec-draft-n-max hit missing in %#v\n%s", model.buttonHitRegistry(), model.View().Content)
	}
	next, cmd := model.Update(leftClick(hit.start+1, hit.row))
	if cmd != nil {
		t.Fatalf("page 4 option click returned unexpected command")
	}
	model = next.(Model)
	if model.activeTabID() != "wizard" || model.currentWizardOptionPage() != 3 {
		t.Fatalf("option click should stay on wizard page 4, tab=%q page=%d", model.activeTabID(), model.currentWizardOptionPage()+1)
	}
	if model.launchWorkspace.state.optionModal == nil || model.launchWorkspace.state.optionModal.option.ID != "spec-draft-n-max" {
		t.Fatalf("page 4 option click opened %#v", model.launchWorkspace.state.optionModal)
	}
}

// TestLaunchWizardOptionRightClickContextMenu verifies that right-clicking a
// wizard CLI option row opens a context menu with Reset Option and Inspect
// Generated Argv entries.

func TestLaunchWizardOptionRightClickContextMenu(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	view := model.View().Content
	x, y := renderedTextPosition(t, view, "KV cache K")

	// Right-click on the option row.
	next, cmd := model.Update(rightClick(x, y))
	if cmd != nil {
		t.Fatalf("right-click returned unexpected command")
	}
	model2 := next.(Model)
	if model2.launchWorkspace.state.ctxMenu == nil {
		t.Fatalf("right-click should open context menu:\n%s", model2.View().Content)
	}
	if model2.launchWorkspace.state.ctxMenu.option.ID != "cache-type-k" {
		t.Fatalf("context menu for wrong option %q", model2.launchWorkspace.state.ctxMenu.option.ID)
	}

	// Context menu should contain Reset Option and Inspect Generated Argv.
	ctxView := model2.View().Content
	if !strings.Contains(ctxView, "Reset Option") {
		t.Fatalf("context menu missing 'Reset Option':\n%s", ctxView)
	}
	if !strings.Contains(ctxView, "Inspect Generated Argv") {
		t.Fatalf("context menu missing 'Inspect Generated Argv':\n%s", ctxView)
	}

	// Clicking "Reset Option" should close the menu (option has no override
	// yet so it's a no-op).
	xReset, yReset := renderedTextPosition(t, ctxView, "Reset Option")
	next2, _ := model2.Update(leftClick(xReset, yReset))
	model3 := next2.(Model)
	if model3.launchWorkspace.state.ctxMenu != nil {
		t.Fatalf("context menu should close after clicking Reset Option:\n%s", model3.View().Content)
	}
}

// TestLaunchWizardOptionRightClickContextMenuInspectArgv verifies that
// "Inspect Generated Argv" from the context menu shows the correct CLI flag
// in the notice.

func TestLaunchWizardOptionRightClickContextMenuInspectArgv(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	// Set an override on cache-type-k.
	model.launchWorkspace.state.optionOverrides["cache-type-k"] = "q4_0"

	// Right-click the cache-type-k option.
	view := model.View().Content
	x, y := renderedTextPosition(t, view, "q4_0")
	next, _ := model.Update(rightClick(x, y))
	model = next.(Model)
	if model.launchWorkspace.state.ctxMenu == nil {
		t.Fatalf("right-click should open context menu")
	}

	// Click "Inspect Generated Argv".
	ctxView := model.View().Content
	xInsp, yInsp := renderedTextPosition(t, ctxView, "Inspect Generated Argv")
	next, _ = model.Update(leftClick(xInsp, yInsp))
	model = next.(Model)
	if model.launchWorkspace.state.ctxMenu != nil {
		t.Fatalf("context menu should close after clicking Inspect Generated Argv:\n%s", model.View().Content)
	}
	if !strings.Contains(model.notice, "-ctk q4_0") {
		t.Fatalf("notice should show '-ctk q4_0', got %q", model.notice)
	}
}

// TestLaunchWizardOptionLongValueClipped verifies that a long CLI option
// value does not corrupt the popover or nearby layout when the editor uses
// the bounded TextAreaField.

func TestLaunchWizardOptionLongValueClipped(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("wizard")
	model.launchWorkspace.state.advancedOpen = true
	// Stay on litert runtime; host is a litert-only option.

	// Set a long override value on a string option (host).
	longValue := strings.Repeat("x", 200)
	model.launchWorkspace.state.optionOverrides["host"] = longValue

	// Click the host option to open the editor.
	view := model.View().Content
	x, y := renderedTextPosition(t, view, "host")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("option click returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.optionModal == nil {
		t.Fatalf("option editor should open:\n%s", model.View().Content)
	}

	// The popover should not overflow the viewport.
	editorView := model.View().Content
	popover := model.launchWorkspace.state.optionModal.popover
	if popover.Rect.Rows > model.height {
		t.Fatalf("popover height %d exceeds viewport height %d:\n%s", popover.Rect.Rows, model.height, editorView)
	}
	if popover.Rect.Cols > model.width {
		t.Fatalf("popover width %d exceeds viewport width %d:\n%s", popover.Rect.Cols, model.width, editorView)
	}
	if popover.Rect.Bottom() > model.height {
		t.Fatalf("popover bottom %d exceeds viewport bottom %d:\n%s", popover.Rect.Bottom(), model.height, editorView)
	}

	// The TextAreaField should show the long value clipped.
	if got := model.launchWorkspace.state.optionModal.input.Value(); got != longValue {
		t.Fatalf("option input value = %q, want %q", got, longValue)
	}
	rendered := model.launchWorkspace.state.optionModal.input.View()
	lines := strings.Split(rendered, "\n")
	if len(lines) > model.launchWorkspace.state.optionModal.input.MaxVisibleHeight {
		t.Fatalf("input view clipped to %d lines, exceeds MaxVisibleHeight=%d", len(lines), model.launchWorkspace.state.optionModal.input.MaxVisibleHeight)
	}
}

func TestLaunchWizardOptionPaginationMouseStaysInWizard(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 72
	model.height = 32
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true
	model.launchWorkspace.state.optionPage = 2

	x, y := renderedTextPosition(t, model.View().Content, "Next")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("next page click returned unexpected command")
	}
	model = next.(Model)
	if model.activeTabID() != "wizard" || model.currentWizardOptionPage() != 3 {
		t.Fatalf("next click should stay in wizard pagination, tab=%q page=%d", model.activeTabID(), model.currentWizardOptionPage()+1)
	}

	x, y = renderedTextPosition(t, model.View().Content, "Prev")
	next, cmd = model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("prev page click returned unexpected command")
	}
	model = next.(Model)
	if model.activeTabID() != "wizard" || model.currentWizardOptionPage() != 2 {
		t.Fatalf("prev click should stay in wizard pagination, tab=%q page=%d", model.activeTabID(), model.currentWizardOptionPage()+1)
	}
}

func TestRuntimeStatusBadgesUseGreenForActiveAndRedForIdle(t *testing.T) {
	t.Parallel()

	if got := runtimeUseBadgeColor(1); got != win98Running {
		t.Fatalf("active runtime color = %q, want green", got)
	}
	if got := runtimeUseBadgeColor(0); got != win98Error {
		t.Fatalf("idle runtime color = %q, want red", got)
	}
}

func TestGlobalActionsOpenAsBottomLeftMenu(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 24

	next, cmd := model.Update(specialKey(tea.KeyF1))
	if cmd != nil {
		t.Fatalf("F1 returned unexpected command")
	}
	updated := next.(Model)
	for _, expected := range []string{
		"Global menu",
		"Palette themes >",
		"Ctrl+C Quit",
	} {
		if !strings.Contains(updated.View().Content, expected) {
			t.Fatalf("global menu missing %q:\n%s", expected, updated.View().Content)
		}
	}

	footerRow := lastLineNumberContainingText(updated.View().Content, "G0!")
	next, cmd = updated.Update(leftClick(2, footerRow))
	if cmd != nil {
		t.Fatalf("F1 mouse click returned unexpected command")
	}
	if strings.Contains(next.(Model).View().Content, "Global menu") {
		t.Fatalf("global menu did not close after F1 mouse click:\n%s", next.(Model).View().Content)
	}
}

func TestGlobalMenuOpensFromBottomLeftAboveActionBar(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30

	next, cmd := model.Update(leftClick(2, model.height-1))
	if cmd != nil {
		t.Fatalf("menu click returned unexpected command")
	}
	opened := next.(Model)
	if got, want := lineNumberContaining(opened.View().Content, "Global menu"), opened.globalMenuTopRow()+1; got != want {
		t.Fatalf("global menu row = %d, want %d:\n%s", got, want, opened.View().Content)
	}
}

func TestGlobalMenuKeepsFocusAndClosesOnOutsideClick(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	model.globalMenuOpen = true
	beforeActive := model.active

	next, cmd := model.Update(specialKey(tea.KeyTab))
	if cmd != nil {
		t.Fatalf("tab with global menu open returned command")
	}
	model = next.(Model)
	if model.active != beforeActive || !model.globalMenuOpen {
		t.Fatalf("global menu did not keep focus: active=%d open=%v", model.active, model.globalMenuOpen)
	}

	next, cmd = model.Update(leftClick(model.width-2, 1))
	if cmd != nil {
		t.Fatalf("outside click returned command")
	}
	model = next.(Model)
	if model.globalMenuOpen {
		t.Fatalf("outside click did not close global menu:\n%s", model.View().Content)
	}
}

func TestGlobalMenuPaletteActionOpensPaletteChoices(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30

	next, _ := model.Update(leftClick(2, model.height-1))
	opened := next.(Model)
	view := opened.View().Content
	for _, expected := range []string{
		"Global menu",
		"Palette themes >",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("global menu missing %q:\n%s", expected, view)
		}
	}
	if strings.Contains(view, "Amber") {
		t.Fatalf("palette choices should stay hidden until palette action is selected:\n%s", view)
	}

	next, cmd := opened.Update(leftClick(4, opened.globalMenuTopRow()+4))
	if cmd != nil {
		t.Fatalf("palette action click returned unexpected command")
	}
	view = next.(Model).View().Content
	for _, expected := range []string{
		"Palette choices",
		"Win98",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("global menu missing %q:\n%s", expected, view)
		}
	}
	for _, retired := range []string{"Neon", "Amber", "Ocean"} {
		if strings.Contains(view, retired) {
			t.Fatalf("retired palette %q should not be visible:\n%s", retired, view)
		}
	}
}

func TestGlobalMenuPaletteChoiceCanBeClicked(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ManagedScreen:    true,
	})
	model.width = 120
	model.height = 30

	next, _ := model.Update(leftClick(2, model.height-1))
	opened := next.(Model)
	next, cmd := opened.Update(leftClick(4, opened.globalMenuTopRow()+4))
	if cmd != nil {
		t.Fatalf("palette action click returned unexpected command")
	}
	opened = next.(Model)
	paletteX := lipgloss.Width(firstRenderedLine(opened.globalMenuMainView())) + panelGridColumnGap + 3
	win98Row := opened.globalMenuTopRow() + 2
	next, cmd = opened.Update(leftClick(paletteX, win98Row))
	if cmd != nil {
		t.Fatalf("palette click returned unexpected command")
	}
	updated := next.(Model)
	if got := updated.paletteID; got != "win98" {
		t.Fatalf("palette = %q, want win98", got)
	}
	if updated.globalMenuOpen {
		t.Fatalf("palette click should close global menu")
	}
}

func TestGlobalMenuHitsUseExplicitBounds(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	model.globalMenuOpen = true

	hits := model.globalMenuHits()
	for _, action := range []string{"global-next", "global-previous", "global-palette", "global-quit"} {
		hit, ok := actionHit(hits, action)
		if !ok {
			t.Fatalf("global menu action %q missing in %#v", action, hits)
		}
		if hit.start != 0 || hit.end <= hit.start {
			t.Fatalf("global menu hit has bad bounds: %#v", hit)
		}
	}
	paletteHit, _ := actionHit(hits, "global-palette")
	if paletteHit.row != model.globalMenuTopRow()+4 {
		t.Fatalf("palette row = %d, want %d", paletteHit.row, model.globalMenuTopRow()+4)
	}

	model.globalPaletteMenuOpen = true
	hits = model.globalMenuHits()
	paletteSelect, ok := actionHit(hits, "global-palette-select")
	if !ok {
		t.Fatalf("palette select hit missing in %#v", hits)
	}
	if paletteSelect.payload == "" || paletteSelect.start <= paletteHit.start {
		t.Fatalf("palette select hit = %#v, palette action hit = %#v", paletteSelect, paletteHit)
	}
}

func TestGlobalPaletteFallbackIgnoresClicksOutsidePopover(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 120
	model.height = 30
	model.paletteID = "custom-test"
	model.globalMenuOpen = true
	model.globalPaletteMenuOpen = true

	paletteSelect, ok := actionHit(model.globalMenuHits(), "global-palette-select")
	if !ok {
		t.Fatalf("palette select hit missing")
	}
	next, cmd, handled := model.handleGlobalMenuClick(model.width-2, paletteSelect.row)
	if !handled || cmd != nil {
		t.Fatalf("outside palette row handled=%v cmd=%v", handled, cmd)
	}
	if next.paletteID != "custom-test" {
		t.Fatalf("outside palette click changed palette to %q", next.paletteID)
	}
	if next.globalMenuOpen || next.globalPaletteMenuOpen {
		t.Fatalf("outside palette click should close menus: global=%v palette=%v", next.globalMenuOpen, next.globalPaletteMenuOpen)
	}
}

func TestRunnerBottomBarMouseActionsUseSharedController(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "created"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 30
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")

	for _, tc := range []struct {
		name string
		id   string
		want string
	}{
		{name: "start", id: "runner-start", want: "start:LR-M-1"},
		{name: "stop", id: "runner-stop", want: "stop:LR-M-1"},
		{name: "restart", id: "runner-restart", want: "restart:LR-M-1"},
	} {
		x := -1
		for _, segment := range model.bottomActionSegments() {
			if segment.id == tc.id {
				x = (segment.start + segment.end) / 2
				break
			}
		}
		if x < 0 {
			t.Fatalf("%s segment missing: %#v", tc.name, model.bottomActionSegments())
		}
		next, cmd := model.Update(leftClick(x, model.height-1))
		if cmd == nil {
			t.Fatalf("%s click returned no command", tc.name)
		}
		message := cmd()
		afterAction, _ := next.(Model).Update(message)
		model = afterAction.(Model)
		if got := controller.calls[len(controller.calls)-1]; got != tc.want {
			t.Fatalf("%s call = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRunnerBottomBarMouseUsesRenderedFooterRow(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "created"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 150
	model.height = 44
	model.notice = "created runner LR-E-1"
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")

	var segment bottomActionSegment
	for _, candidate := range model.bottomActionSegments() {
		if candidate.id == "runner-start" {
			segment = candidate
			break
		}
	}
	if segment.id == "" {
		t.Fatalf("runner-start footer segment missing in %#v", model.bottomActionSegments())
	}
	next, cmd := model.Update(leftClick(segment.start, model.height-1))
	if cmd == nil {
		t.Fatalf("footer visible-cell click returned no command")
	}
	message := cmd()
	afterAction, _ := next.(Model).Update(message)
	_ = afterAction.(Model)
	if got := controller.calls[len(controller.calls)-1]; got != "start:LR-M-1" {
		t.Fatalf("footer visible-cell call = %q", got)
	}
}

func TestSetupRuntimeInstallTaskKeyboardCancelReachesOperationContext(t *testing.T) {
	installer := &blockingSetupRuntimeInstaller{
		candidates:     []runtimeinstaller.Candidate{{Key: "runtime-a", Label: "runtime A"}},
		installStarted: make(chan context.Context, 1),
	}
	model := NewModel(ModelOptions{
		RuntimeInstaller: installer,
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 80
	model.setActiveTab("install")

	next, cmd, ok := model.startSetupRuntimeAction("install", "runtime-a")
	if !ok || cmd == nil {
		t.Fatalf("runtime install handled=%v cmd=%v", ok, cmd)
	}
	model = next
	task, ok := model.taskByStatePath(runtimeTaskStatePath("runtime-a"))
	if !ok || task.Status != store.TaskRunning {
		t.Fatalf("runtime task = %#v, ok=%v", task, ok)
	}
	if _, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-task-cancel", string(task.ID)); !ok {
		t.Fatalf("visible runtime cancel missing:\n%s", ansi.Strip(model.View().Content))
	}

	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	ctx := waitTUISetupContext(t, installer.installStarted)
	nextModel, cancelCmd := model.Update(textKey("k"))
	if cancelCmd != nil {
		t.Fatal("setup cancel key returned command")
	}
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	<-ctx.Done()

	nextModel, _ = model.Update(<-result)
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	assertNoLateSetupTerminalAction(t, model)
}

func TestSetupRuntimeDeleteTaskMouseCancelReachesOperationContext(t *testing.T) {
	installer := &blockingSetupRuntimeInstaller{
		candidates:    []runtimeinstaller.Candidate{{Key: "runtime-a", Label: "runtime A", Installed: true}},
		deleteStarted: make(chan context.Context, 1),
	}
	model := NewModel(ModelOptions{
		RuntimeInstaller: installer,
		RunnerController: newFakeRunnerController(nil),
		Maintenance:      fakeTUIMaintenanceService{},
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 80
	model.setActiveTab("install")
	model = model.openSetupConfirmation("runtime-delete", "runtime-a")
	model.setupWorkspace.setupConfirm.typed = control.RuntimeDeleteConfirmation

	next, cmd, ok := model.confirmSetupMaintenance()
	if !ok || cmd == nil {
		t.Fatalf("runtime delete handled=%v cmd=%v", ok, cmd)
	}
	model = next
	task, ok := model.taskByStatePath(runtimeTaskStatePath("runtime-a"))
	if !ok || task.Status != store.TaskRunning {
		t.Fatalf("runtime delete task = %#v, ok=%v", task, ok)
	}
	cancel, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-task-cancel", string(task.ID))
	if !ok {
		t.Fatalf("visible runtime delete cancel missing:\n%s", ansi.Strip(model.View().Content))
	}

	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	ctx := waitTUISetupContext(t, installer.deleteStarted)
	nextModel, cancelCmd := model.Update(leftClick(cancel.start, cancel.row))
	if cancelCmd != nil {
		t.Fatal("setup cancel click returned command")
	}
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	<-ctx.Done()

	nextModel, _ = model.Update(<-result)
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	assertNoLateSetupTerminalAction(t, model)
}

func TestSetupModelDownloadTaskMouseCancelReachesOperationContext(t *testing.T) {
	started := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-r.Context().Done()
		cancelled <- struct{}{}
	}))
	t.Cleanup(modelServer.Close)

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          catalog.NewDefault(t.TempDir(), catalog.WithBaseURL(modelServer.URL)),
	})
	model.width = 160
	model.height = 120
	model.setActiveTab("install")
	request := model.modelDownloadRequest("gemma4-litert", catalog.DownloadSource{})
	next, cmd, ok := model.startSetupModelDownloads([]catalog.DownloadRequest{request})
	if !ok || cmd == nil {
		t.Fatalf("model download handled=%v cmd=%v", ok, cmd)
	}
	model = next
	task, ok := model.taskByStatePath(modelDownloadStatePath("gemma4-litert"))
	if !ok || task.Status != store.TaskRunning {
		t.Fatalf("model task = %#v, ok=%v", task, ok)
	}
	cancel, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-task-cancel", string(task.ID))
	if !ok {
		t.Fatalf("visible model cancel missing:\n%s", ansi.Strip(model.View().Content))
	}

	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("model download did not start")
	}
	nextModel, cancelCmd := model.Update(leftClick(cancel.start, cancel.row))
	if cancelCmd != nil {
		t.Fatal("setup cancel click returned command")
	}
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("model download context was not cancelled")
	}

	nextModel, _ = model.Update(<-result)
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	assertNoLateSetupTerminalAction(t, model)
}

func TestSetupBackendProbeTaskKeyboardCancelReachesOperationContext(t *testing.T) {
	prober := &blockingTUIBackendProber{started: make(chan context.Context, 1)}
	model := NewModel(ModelOptions{
		BackendProber:    prober,
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 80
	model.setActiveTab("setup")

	next, cmd, ok := model.startSetupBackendProbe(false)
	if !ok || cmd == nil {
		t.Fatalf("backend probe handled=%v cmd=%v", ok, cmd)
	}
	model = next
	task, ok := model.taskByStatePath(backendProbeStatePath())
	if !ok || task.Status != store.TaskRunning {
		t.Fatalf("backend probe task = %#v, ok=%v", task, ok)
	}
	if _, ok := actionPayloadHit(model.buttonHitRegistry(), "setup-task-cancel", string(task.ID)); !ok {
		t.Fatalf("visible backend probe cancel missing:\n%s", ansi.Strip(model.View().Content))
	}

	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	ctx := waitTUISetupContext(t, prober.started)
	nextModel, cancelCmd := model.Update(textKey("k"))
	if cancelCmd != nil {
		t.Fatal("setup cancel key returned command")
	}
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	<-ctx.Done()

	nextModel, _ = model.Update(<-result)
	model = nextModel.(Model)
	assertCancelledSetupTask(t, model, task.ID)
	assertNoLateSetupTerminalAction(t, model)
}

func TestRunnerStartTaskKeyboardCancelReachesOperationContext(t *testing.T) {
	controller := newBlockingTUIRunnerController(testRunner("LR-M-1", "litert", "main", "created"))
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 40
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")

	next, cmd := model.Update(textKey("s"))
	if cmd == nil {
		t.Fatal("start key returned no command")
	}
	model = next.(Model)
	task, ok := model.runnerTask("LR-M-1")
	if !ok || task.Status != store.TaskRunning {
		t.Fatalf("start task = %#v, ok=%v", task, ok)
	}

	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	ctx := waitTUIRunnerContext(t, controller.started)
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("runner operation context has a TUI deadline")
	}

	next, cancelCmd := model.Update(textKey("k"))
	if cancelCmd != nil {
		t.Fatal("cancel key returned command")
	}
	model = next.(Model)
	if task, ok = model.runnerTask("LR-M-1"); !ok || task.Status != store.TaskCancelled {
		t.Fatalf("cancelled task = %#v, ok=%v", task, ok)
	}
	<-ctx.Done()

	next, _ = model.Update(<-result)
	model = next.(Model)
	if task, ok = model.runnerTask("LR-M-1"); !ok || task.Status != store.TaskCancelled {
		t.Fatalf("late result overwrote task = %#v, ok=%v", task, ok)
	}
	if got := runnerTaskActionCount(model, store.ActionTypeTaskCancel); got != 1 {
		t.Fatalf("task cancel actions = %d, want 1", got)
	}
	if got := runnerTaskActionCount(model, store.ActionTypeTaskComplete); got != 0 {
		t.Fatalf("late completion actions = %d, want 0", got)
	}
	if got := runnerTaskActionCount(model, store.ActionTypeTaskFail); got != 0 {
		t.Fatalf("late failure actions = %d, want 0", got)
	}
}

func TestRunnerRestartTaskMouseCancelIsVisible(t *testing.T) {
	controller := newBlockingTUIRunnerController(testRunner("LR-M-1", "litert", "main", "running"))
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 180
	model.height = 44
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")

	restart, ok := actionPayloadHit(model.buttonHitRegistry(), "runner-restart", "LR-M-1")
	if !ok {
		t.Fatalf("restart hit missing: %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(restart.start, restart.row))
	if cmd == nil {
		t.Fatal("restart click returned no command")
	}
	model = next.(Model)
	if !strings.Contains(ansi.Strip(model.View().Content), "Cancel") {
		t.Fatalf("running task missing Cancel action:\n%s", model.View().Content)
	}
	cancel, ok := actionPayloadHit(model.buttonHitRegistry(), "runner-task-cancel", "LR-M-1")
	if !ok {
		t.Fatalf("cancel hit missing: %#v", model.buttonHitRegistry())
	}

	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	ctx := waitTUIRunnerContext(t, controller.started)
	next, cancelCmd := model.Update(leftClick(cancel.start, cancel.row))
	if cancelCmd != nil {
		t.Fatal("cancel click returned command")
	}
	model = next.(Model)
	if task, ok := model.runnerTask("LR-M-1"); !ok || task.Status != store.TaskCancelled {
		t.Fatalf("mouse-cancelled task = %#v, ok=%v", task, ok)
	}
	<-ctx.Done()
	next, _ = model.Update(<-result)
	model = next.(Model)
	if task, ok := model.runnerTask("LR-M-1"); !ok || task.Status != store.TaskCancelled {
		t.Fatalf("late restart result overwrote task = %#v, ok=%v", task, ok)
	}
}

func TestWizardLaunchCreatesOneRunnerStartTask(t *testing.T) {
	controller := newFakeRunnerController(nil)
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 44
	model.setActiveTab("wizard")

	hit, ok := actionHit(model.buttonHitRegistry(), "wizard-start")
	if !ok {
		t.Fatalf("wizard start hit missing: %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(hit.start, hit.row))
	if cmd == nil {
		t.Fatal("wizard start returned no command")
	}
	model = next.(Model)
	task, ok := model.taskByStatePathPrefix("runners.")
	if !ok || task.Kind != store.TaskKindRunnerStart || task.Status != store.TaskRunning {
		t.Fatalf("wizard task = %#v, ok=%v", task, ok)
	}

	next, _ = model.Update(cmd())
	model = next.(Model)
	if task, ok = model.taskByStatePathPrefix("runners."); !ok || task.ID == "" || task.Status != store.TaskCompleted {
		t.Fatalf("completed wizard task = %#v, ok=%v", task, ok)
	}
	if got := strings.Join(controller.calls, ","); !strings.Contains(got, "create:") || !strings.Contains(got, "start:") {
		t.Fatalf("wizard calls = %q", got)
	}
}

func TestRunnerTabRendersAndEditsCommandPreview(t *testing.T) {
	t.Parallel()

	runner := testRunner("LR-M-1", "litert", "main", "created")
	runner.Command = []string{
		"litert-lm",
		"serve",
		"--host",
		"127.0.0.1",
		"--port",
		"9381",
	}
	controller := newFakeRunnerController([]control.RunnerSnapshot{runner})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 180
	model.height = 34

	view := model.runnerView(runner)
	for _, expected := range []string{
		"Command",
		"litert-lm serve --host 127.0.0.1 --port 9381",
		"Edit Cmd",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("runner view missing %q:\n%s", expected, view)
		}
	}

	var editSegment bottomActionSegment
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")
	for _, segment := range model.bottomActionSegments() {
		if segment.label == "Edit Cmd" {
			editSegment = segment
			break
		}
	}
	if editSegment.label == "" {
		t.Fatalf("runner bottom action segments missing Edit Cmd: %#v", model.bottomActionSegments())
	}

	next, cmd := model.Update(leftClick(editSegment.start, model.height-1))
	if cmd != nil {
		t.Fatalf("edit command click returned unexpected command")
	}
	editing := next.(Model)
	if editing.runnersWorkspace.edit == nil || editing.runnersWorkspace.edit.field != "commandLine" {
		t.Fatalf("edit state = %#v, want commandLine editor", editing.runnersWorkspace.edit)
	}
	currentLine := runnerCommandLine(runner.Command)
	if editing.runnersWorkspace.edit.value != currentLine {
		t.Fatalf("command editor value = %q, want current command %q", editing.runnersWorkspace.edit.value, currentLine)
	}
	if !strings.Contains(editing.runnerView(runner), "Editing Command") {
		t.Fatalf("runner command editor is not visible:\n%s", editing.runnerView(runner))
	}

	editedLine := "litert-lm serve --host 127.0.0.1 --port 9488 --verbose"
	for range currentLine {
		next, cmd = editing.Update(specialKey(tea.KeyBackspace))
		if cmd != nil {
			t.Fatalf("clearing command returned unexpected command")
		}
		editing = next.(Model)
	}
	next, cmd = editing.Update(textKey(editedLine))
	if cmd != nil {
		t.Fatalf("typing command returned unexpected command")
	}
	editing = next.(Model)
	next, cmd = editing.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatalf("saving command edit returned no command")
	}
	message := cmd()
	afterUpdate, _ := next.(Model).Update(message)
	updated := afterUpdate.(Model)

	if got := controller.calls[len(controller.calls)-1]; got != "update:LR-M-1:commandLine:"+editedLine {
		t.Fatalf("update call = %q, want commandLine edit", got)
	}
	updatedRunner, ok := updated.runnerByID("LR-M-1")
	if !ok {
		t.Fatalf("runner LR-M-1 not found after command edit")
	}
	if got := strings.Join(updatedRunner.Command, " "); got != editedLine {
		t.Fatalf("updated command = %q, want %q", got, editedLine)
	}
}

func TestWizardRunnerSpecBumpsUsedPortOverride(t *testing.T) {
	t.Parallel()

	existing := testRunner("LM-M-1", "llamacpp", "main", "running")
	existing.Port = 9483
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{existing}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t, "gemma4-litert"),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("wizard")
	model.launchWorkspace.state.runtime = "litert"
	model.launchWorkspace.state.role = "main"
	model.launchWorkspace.state.backend = "cpu"
	model.launchWorkspace.state.optionOverrides["port"] = "9483"

	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("wizard spec: %v", err)
	}
	if spec.Port == 9483 {
		t.Fatalf("wizard reused occupied port 9483: %#v", spec)
	}
	if !strings.Contains(strings.Join(spec.Command, " "), "--port "+strconv.Itoa(spec.Port)) {
		t.Fatalf("command does not use adjusted port %d: %v", spec.Port, spec.Command)
	}
}

func TestWizardRunnerSpecUsesSelectedRootedLiteRTExecutable(t *testing.T) {
	t.Parallel()

	name := "litert-lm"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(t.TempDir(), "litert-runtimes", "selected")
	executable := filepath.Join(target, "bin", name)
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t, "gemma4-litert"),
	})
	model.runtimeInstallCandidates = []runtimeinstaller.Candidate{{
		Kind:         runtimeinstaller.KindLiteRT,
		TargetFolder: target,
		Installed:    true,
		Selected:     true,
	}}
	model.launchWorkspace.state.runtime = "litert"
	model.launchWorkspace.state.role = "main"
	model.launchWorkspace.state.backend = "cpu"

	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("wizard spec: %v", err)
	}
	if spec.Executable != executable || len(spec.Command) == 0 || spec.Command[0] != executable {
		t.Fatalf("wizard executable/command = %q/%v, want rooted %q", spec.Executable, spec.Command, executable)
	}
}

func TestWizardRunnerSpecPrefersInjectedLiteRTExecutable(t *testing.T) {
	t.Parallel()

	explicit := filepath.Join(t.TempDir(), "custom", "litert-lm")
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t, "gemma4-litert"),
		LiteRTExecutable: func() string { return explicit },
	})
	model.runtimeInstallCandidates = []runtimeinstaller.Candidate{{
		Kind:         runtimeinstaller.KindLiteRT,
		TargetFolder: filepath.Join(t.TempDir(), "selected"),
		Installed:    true,
		Selected:     true,
	}}
	model.launchWorkspace.state.runtime = "litert"
	model.launchWorkspace.state.role = "main"
	model.launchWorkspace.state.backend = "cpu"

	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("wizard spec: %v", err)
	}
	if spec.Executable != explicit || len(spec.Command) == 0 || spec.Command[0] != explicit {
		t.Fatalf("wizard executable/command = %q/%v, want explicit %q", spec.Executable, spec.Command, explicit)
	}
}

func TestWizardRunnerSpecSkipsBusyExternalPort(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t, "gemma4-litert"),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("wizard")
	model.launchWorkspace.state.runtime = "litert"
	model.launchWorkspace.state.role = "main"
	model.launchWorkspace.state.backend = "cpu"
	model.isPortBusy = func(host string, port int) bool {
		return host == "127.0.0.1" && port == 9482
	}

	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("wizard spec: %v", err)
	}
	if spec.Port != 9483 {
		t.Fatalf("wizard port = %d, want 9483", spec.Port)
	}
	if !strings.Contains(strings.Join(spec.Command, " "), "--port 9483") {
		t.Fatalf("command does not use adjusted port: %v", spec.Command)
	}
}

func TestZombieRunnerPromptKillsConfirmedRunner(t *testing.T) {
	t.Parallel()
	killed := 0
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t, "gemma4-litert"),
		ZombieRunnerFinder: func(context.Context) []zombieRunner {
			return []zombieRunner{{
				PID:      123,
				Port:     9482,
				Command:  "litert-lm",
				Killable: true,
			}}
		},
		ZombieRunnerKiller: func(context.Context, zombieRunner) error {
			killed++
			return nil
		},
	})
	model.width = 100
	model.height = 24

	if !strings.Contains(model.View().Content, "Zombie runners found") {
		t.Fatalf("zombie prompt not visible:\n%s", model.View().Content)
	}

	hit, ok := renderedTextHit(model.View().Content, "Yes", "zombie-kill", "")
	if !ok {
		t.Fatalf("yes button not hittable:\n%s", model.View().Content)
	}
	next, cmd := model.Update(leftClick(hit.start, hit.row))
	if cmd != nil {
		t.Fatalf("zombie prompt returned unexpected command")
	}
	model = next.(Model)

	if killed != 1 {
		t.Fatalf("killed = %d, want 1", killed)
	}
	if model.zombiePrompt != nil {
		t.Fatalf("zombie prompt still open")
	}
	if model.launchWorkspace.state.busyPorts[9482] {
		t.Fatalf("zombie port still marked busy after successful kill")
	}
}

func TestZombieRunnerPromptSkipKeepsPortReservedForWizard(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t, "gemma4-litert"),
		ZombieRunnerFinder: func(context.Context) []zombieRunner {
			return []zombieRunner{{Port: 9482}}
		},
	})
	model.width = 100
	model.height = 24

	next, cmd := model.Update(textKey("n"))
	if cmd != nil {
		t.Fatalf("zombie prompt returned unexpected command")
	}
	model = next.(Model)
	model.setActiveTab("wizard")
	model.launchWorkspace.state.runtime = "litert"
	model.launchWorkspace.state.role = "main"
	model.launchWorkspace.state.backend = "cpu"

	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("wizard spec: %v", err)
	}
	if spec.Port != 9483 {
		t.Fatalf("wizard port = %d, want 9483", spec.Port)
	}
}

func TestRunnerTabRendersBottomTerminalWithRunnerLogs(t *testing.T) {
	t.Parallel()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	runner.Command = []string{
		"litert-lm",
		"serve",
		"--host",
		"127.0.0.1",
		"--port",
		"9381",
	}
	logs := newTUILogSource(16)
	logs.Publish("runner:LR-M-1", "stdout", "model loaded")
	logs.Publish("runner:LR-M-1", "stderr", "retrying bind")

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             logs,
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 180
	model.height = 40

	view := model.runnerView(runner)
	terminal := runnerTerminalSection(t, view)
	for _, expected := range []string{
		"Command",
		"litert-lm serve --host 127.0.0.1 --port 9381",
		"stdout model loaded",
		"stderr retrying bind",
	} {
		if !strings.Contains(terminal, expected) {
			t.Fatalf("runner terminal missing %q:\n%s", expected, view)
		}
	}
	commandIndex := strings.Index(terminal, "Command")
	logIndex := strings.Index(terminal, "stdout model loaded")
	if commandIndex < 0 || logIndex < commandIndex {
		t.Fatalf("runner terminal should render command before logs:\n%s", terminal)
	}
	terminalIndex := strings.LastIndex(view, "Terminal")
	controlsIndex := strings.LastIndex(view, "Routes / Controls")
	if terminalIndex < controlsIndex {
		t.Fatalf("runner terminal should render below route/control panels:\n%s", view)
	}
}

func TestRunnerTabFiltersTerminalLogsToActiveRunner(t *testing.T) {
	t.Parallel()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	runner.Command = []string{"litert-lm", "serve"}
	logs := newTUILogSource(16)
	logs.Publish("runner:LR-M-2", "stdout", "other runner output")
	logs.Publish("runtime", "stderr", "runtime output")

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             logs,
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.height = 36

	terminal := runnerTerminalSection(t, model.runnerView(runner))
	for _, unexpected := range []string{
		"other runner output",
		"runtime output",
	} {
		if strings.Contains(terminal, unexpected) {
			t.Fatalf("runner terminal should filter %q:\n%s", unexpected, terminal)
		}
	}
}

func TestRunnerTabTerminalEmptyStateIncludesCommand(t *testing.T) {
	t.Parallel()

	runner := testRunner("LR-M-1", "litert", "main", "created")
	runner.Command = []string{"litert-lm", "serve", "--port", "9381"}
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 34

	terminal := runnerTerminalSection(t, model.runnerView(runner))
	for _, expected := range []string{
		"Command",
		"litert-lm serve --port 9381",
		"No runner logs yet.",
	} {
		if !strings.Contains(terminal, expected) {
			t.Fatalf("empty runner terminal missing %q:\n%s", expected, terminal)
		}
	}
}

func TestRunnerCloseIsRemovedFromToolbarButStillWorks(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 30
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")

	bottom := lastNonEmptyLine(model.View().Content)
	if strings.Contains(bottom, "Close") {
		t.Fatalf("runner bottom action bar still contains close in %q:\n%s", bottom, model.View().Content)
	}
	for _, segment := range model.bottomActionSegments() {
		if segment.id == "runner-close" {
			t.Fatalf("runner close should not be a toolbar segment: %#v", model.bottomActionSegments())
		}
	}
	next, cmd, handled := model.handleButtonHit(buttonHit{action: "runner-close", payload: "LR-M-1"})
	if !handled || cmd == nil {
		t.Fatalf("runner close control handled=%v cmd=%v", handled, cmd)
	}
	message := cmd()
	afterAction, _ := next.Update(message)
	updated := afterAction.(Model)

	if got := controller.calls[len(controller.calls)-1]; got != "close:LR-M-1" {
		t.Fatalf("close call = %q, want close:LR-M-1", got)
	}
	if _, ok := updated.runnerByID("LR-M-1"); ok {
		t.Fatalf("runner LR-M-1 should be removed after close")
	}
	if got := updated.activeTabID(); got != "runners" {
		t.Fatalf("active tab = %q, want runners after closing last runner", got)
	}
}

func TestLaunchWizardClickStartCreatesAndStartsNumberedRunner(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController(nil)
	model := NewModel(ModelOptions{
		RunnerController:  controller,
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("wizard")

	model = clickButtonAction(t, model, "wizard-runtime-open", "runtime")
	model = clickButtonAction(t, model, "wizard-dropdown-runtime", "llamacpp")
	if model.launchWorkspace.state.runtime != "llamacpp" {
		t.Fatalf("wizard did not select llama.cpp by mouse:\n%s", model.View().Content)
	}

	model = clickButtonAction(t, model, "wizard-role-open", "role")
	model = clickButtonAction(t, model, "wizard-dropdown-role", "reranking")
	view := model.View().Content
	compactView := compactSpaces(view)
	for _, expected := range []string{
		"llama type [cuda13]",
		"Qwen3-Reranker-0.6B-Q4_K_M.gguf",
		"START",
	} {
		if !strings.Contains(compactView, expected) {
			t.Fatalf("wizard missing %q:\n%s", expected, view)
		}
	}

	startRow := lineNumberContaining(model.View().Content, "START")
	nextModel, cmd := model.Update(leftClick(wizardStartX, startRow))
	if cmd == nil {
		t.Fatalf("wizard start click returned no command")
	}
	message := cmd()
	afterAction, _ := nextModel.(Model).Update(message)
	updated := afterAction.(Model)

	if got := strings.Join(controller.calls, ","); got != "create:LM-R-1:llamacpp:reranking:qwen3-reranker-q4km,start:LM-R-1" {
		t.Fatalf("runner calls = %q", got)
	}
	if updated.activeTabID() != "runners" {
		t.Fatalf("active tab = %q, want runners overview", updated.activeTabID())
	}
	if updated.runnersWorkspace.selectedRunnerID != "LM-R-1" || !strings.Contains(updated.View().Content, "LM-R-1") {
		t.Fatalf("new runner missing from overview:\n%s", updated.View().Content)
	}
	created := controller.runners[len(controller.runners)-1]
	preview := wizardCommandPreviewForTest(t, model)
	if got := runnerCommandLine(created.Command); got != preview {
		t.Fatalf("created command = %q, want preview %q", got, preview)
	}
}

func TestLaunchWizardOptionModalSaveAndClearUpdateCommandPreview(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	x, y := renderedTextPosition(t, model.View().Content, "ctk")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("option click returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.optionModal == nil {
		t.Fatalf("option click did not open modal:\n%s", model.View().Content)
	}
	for _, expected := range []string{
		"-ctk",
		"--cache-type-k",
		"Default",
		"Samples:",
		"q4_0",
		"Save",
		"Reset",
		"X",
	} {
		if !strings.Contains(model.View().Content, expected) {
			t.Fatalf("modal missing %q:\n%s", expected, model.View().Content)
		}
	}

	next, _ = model.Update(textKey("q4_0"))
	model = next.(Model)
	saveHit, ok := actionHit(model.buttonHitRegistry(), "modal-save")
	if !ok {
		t.Fatalf("modal save hit missing:\n%s", model.View().Content)
	}
	next, cmd = model.Update(leftClick(saveHit.start, saveHit.row))
	if cmd != nil {
		t.Fatalf("modal save returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.optionModal != nil {
		t.Fatalf("modal should close after save")
	}
	if !strings.Contains(wizardCommandPreviewForTest(t, model), "-ctk q4_0") {
		t.Fatalf("preview did not include saved override:\n%s", model.View().Content)
	}

	x, y = renderedTextPosition(t, model.View().Content, "ctk")
	next, _ = model.Update(leftClick(x, y))
	model = next.(Model)
	clearHit, ok := actionHit(model.buttonHitRegistry(), "modal-clear")
	if !ok {
		t.Fatalf("modal clear hit missing:\n%s", model.View().Content)
	}
	next, cmd = model.Update(leftClick(clearHit.start, clearHit.row))
	if cmd != nil {
		t.Fatalf("modal clear returned unexpected command")
	}
	model = next.(Model)
	if strings.Contains(wizardCommandPreviewForTest(t, model), "-ctk q4_0") {
		t.Fatalf("preview still includes cleared override:\n%s", model.View().Content)
	}
}

func TestLaunchWizardOptionModalOverlayStaysBounded(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 150
	model.height = 44
	model.managedScreen = true
	model.setActiveTab("wizard")
	model.openOptionModalAt(model.visibleWizardCLIOptions()[0], 8, 8)

	view := model.View().Content
	strippedView := ansi.Strip(view)
	assertRenderedLinesWithinWidth(t, view, model.width)
	if !strings.Contains(strippedView, "CLI Option") || !strings.Contains(strippedView, "Save") {
		t.Fatalf("option modal missing expected content:\n%s", view)
	}
}

func TestGlobalMenuOverlayStaysBounded(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 90
	model.height = 30
	model.managedScreen = true
	model.globalMenuOpen = true

	view := model.View().Content
	strippedView := ansi.Strip(view)
	assertRenderedLinesWithinWidth(t, view, model.width)
	if !strings.Contains(strippedView, "Global menu") || !strings.Contains(strippedView, "Palette themes") {
		t.Fatalf("global menu missing expected content:\n%s", view)
	}
}

func TestLaunchWizardOptionModalOverlayStaysBoundedNarrow(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 72
	model.height = 28
	model.managedScreen = true
	model.setActiveTab("wizard")
	model.launchWorkspace.state.advancedOpen = true
	model.openOptionModalAt(model.visibleWizardCLIOptions()[0], model.height-6, 8)

	view := model.View().Content
	strippedView := ansi.Strip(view)
	assertRenderedLinesWithinWidth(t, view, model.width)
	if !strings.Contains(strippedView, "CLI Option") || !strings.Contains(strippedView, "Save") {
		t.Fatalf("narrow option modal missing expected content:\n%s", view)
	}
}

func TestLaunchWizardCommandEditorOverlayStaysBounded(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 150
	model.height = 44
	model.managedScreen = true
	model.setActiveTab("wizard")
	model.openWizardCommandEdit()

	view := model.View().Content
	strippedView := ansi.Strip(view)
	assertRenderedLinesWithinWidth(t, view, model.width)
	if !strings.Contains(strippedView, "Edit Command Preview") || !strings.Contains(strippedView, "Input") {
		t.Fatalf("command editor missing expected content:\n%s", view)
	}
}

func TestLaunchWizardOptionPopupSamplesPersistAndOutsideClickCloses(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	x, y := renderedTextPosition(t, model.View().Content, "ctk")
	next, _ := model.Update(leftClick(x, y))
	model = next.(Model)
	sampleHit, ok := actionPayloadHit(model.buttonHitRegistry(), "modal-sample", "q4_0")
	if !ok {
		t.Fatalf("modal q4_0 hit missing:\n%s", model.View().Content)
	}
	next, cmd := model.Update(leftClick(sampleHit.start, sampleHit.row))
	if cmd != nil {
		t.Fatalf("sample click returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.optionModal != nil {
		t.Fatalf("sample click should close popup after saving")
	}
	if got := model.launchWorkspace.state.optionOverrides["cache-type-k"]; got != "q4_0" {
		t.Fatalf("sample override = %q, want q4_0", got)
	}
	if !strings.Contains(wizardCommandPreviewForTest(t, model), "-ctk q4_0") {
		t.Fatalf("sample choice did not persist into preview:\n%s", model.View().Content)
	}

	x, y = renderedTextPosition(t, model.View().Content, "ctk")
	next, _ = model.Update(leftClick(x, y))
	model = next.(Model)
	next, cmd = model.Update(leftClick(model.width-2, model.height-3))
	if cmd != nil {
		t.Fatalf("outside click returned unexpected command")
	}
	if next.(Model).launchWorkspace.state.optionModal != nil {
		t.Fatalf("outside click did not close popup:\n%s", next.(Model).View().Content)
	}
}

func TestLaunchWizardOptionModalAcceptsRuneKeyInput(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	x, y := renderedTextPosition(t, model.View().Content, "ctk")
	next, _ := model.Update(leftClick(x, y))
	model = next.(Model)

	for _, r := range "z9_x" {
		next, _ = model.Update(specialKey(r))
		model = next.(Model)
	}
	if got := model.launchWorkspace.state.optionModal.input.Value(); got != "z9_x" {
		t.Fatalf("modal input = %q, want typed runes", got)
	}
	if !strings.Contains(model.View().Content, "z9_x") {
		t.Fatalf("modal view did not show typed runes:\n%s", model.View().Content)
	}
}

func TestLaunchWizardBooleanOptionSavesBareFlag(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 140
	model.height = 36
	model.setActiveTab("wizard")
	model.launchWorkspace.state.advancedOpen = true

	x, y := renderedTextPosition(t, model.View().Content, "verbose")
	next, _ := model.Update(leftClick(x, y))
	model = next.(Model)
	x, y = renderedTextPosition(t, model.View().Content, "Save")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("modal save returned unexpected command")
	}
	model = next.(Model)
	if got := wizardCommandPreviewForTest(t, model); !strings.Contains(got, "--verbose") {
		t.Fatalf("preview = %q, want bare --verbose", got)
	}
}

func TestLaunchWizardCommandPreviewEditSyncsOptions(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	preview := wizardCommandPreviewForTest(t, model)
	edited := preview + " -ctk q4_0 --threads 8"
	x, y := renderedTextPosition(t, model.View().Content, "Command Preview")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("command preview click returned unexpected command")
	}
	model = next.(Model)
	if model.launchWorkspace.state.commandEdit == nil {
		t.Fatalf("command preview click did not open editor:\n%s", model.View().Content)
	}
	for range model.launchWorkspace.state.commandEdit.input.Value() {
		next, _ = model.Update(specialKey(tea.KeyBackspace))
		model = next.(Model)
	}
	next, _ = model.Update(textKey(edited))
	model = next.(Model)
	next, cmd = model.Update(specialKey(tea.KeyEnter))
	if cmd != nil {
		t.Fatalf("command preview save returned unexpected command")
	}
	model = next.(Model)

	if got := wizardCommandPreviewForTest(t, model); !strings.Contains(got, "-ctk q4_0") || !strings.Contains(got, "--threads 8") {
		t.Fatalf("preview did not keep edited args: %q", got)
	}
	options := strings.Join(model.wizardCLIOptionLines(), "\n")
	if !strings.Contains(options, "ctk") || !strings.Contains(options, "q4_0") {
		t.Fatalf("recognized preview flag did not update option value:\n%s", options)
	}
	if !strings.Contains(options, "threads") || !strings.Contains(options, "8") {
		t.Fatalf("new preview flag did not appear in options:\n%s", options)
	}

	withoutDefault := strings.Replace(wizardCommandPreviewForTest(t, model), " --n-gpu-layers 999", "", 1)
	model.openWizardCommandEdit()
	for range model.launchWorkspace.state.commandEdit.input.Value() {
		next, _ = model.Update(specialKey(tea.KeyBackspace))
		model = next.(Model)
	}
	next, _ = model.Update(textKey(withoutDefault))
	model = next.(Model)
	next, _ = model.Update(specialKey(tea.KeyEnter))
	model = next.(Model)

	if strings.Contains(wizardCommandPreviewForTest(t, model), "--n-gpu-layers 999") {
		t.Fatalf("preview should keep removed generated default removed:\n%s", wizardCommandPreviewForTest(t, model))
	}
	options = strings.Join(model.wizardCLIOptionLines(), "\n")
	if !strings.Contains(options, "ngl") {
		t.Fatalf("default option disappeared from options after removal from preview:\n%s", options)
	}
}

func TestLaunchWizardLlamaOffloadModeUpdatesCommandPreview(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()

	preview := wizardCommandPreviewForTest(t, model)
	if !strings.Contains(preview, "--fit on") || !strings.Contains(preview, "--gpu-layers auto") {
		t.Fatalf("fit-to-memory preview = %q, want --fit on and --gpu-layers auto", preview)
	}

	model.toggleWizardOffloadMode()
	preview = wizardCommandPreviewForTest(t, model)
	if !strings.Contains(preview, "--fit off") || !strings.Contains(preview, "--gpu-layers all") {
		t.Fatalf("offload-all preview = %q, want --fit off and --gpu-layers all", preview)
	}
}

func TestWizardDeviceSelectorUsesRuntimeReportedCUDADevices(t *testing.T) {
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		LlamaRuntimeRoot: testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
	})
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.llamaRuntimeVariants[0].Devices = []llamaDevice{
		{ID: "CUDA0", Target: "CUDA0", Description: "NVIDIA RTX 4090"},
		{ID: "CUDA1", Target: "CUDA1", Description: "NVIDIA RTX 5090"},
	}

	if got := model.wizardDevices(); len(got) != 2 {
		t.Fatalf("runtime devices = %#v", got)
	}
	selector := ansi.Strip(strings.Join(model.wizardChoiceLines(), "\n"))
	if !strings.Contains(selector, "device") || !strings.Contains(selector, "NVIDIA RTX 4090") || !strings.Contains(selector, "NVIDIA RTX 5090") {
		t.Fatalf("device selector missing:\n%s", strings.Join(model.wizardChoiceLines(), "\n"))
	}
	model.setWizardGPUSelection(1)
	preview := wizardCommandPreviewForTest(t, model)
	if !strings.Contains(preview, "--device CUDA1") {
		t.Fatalf("chosen GPU missing from preview: %q", preview)
	}
	spec, _, err := model.wizardRunnerSpec()
	if err != nil || spec.Device != "CUDA1" {
		t.Fatalf("runner device = %q, err=%v", spec.Device, err)
	}

	model.launchWorkspace.state.optionOverrides["device"] = "CUDA0"
	preview = wizardCommandPreviewForTest(t, model)
	if strings.Count(preview, "--device") != 0 || !strings.Contains(preview, "-dev CUDA0") {
		t.Fatalf("manual device override was not preserved: %q", preview)
	}
}

func TestWizardOpenVINODeviceSelectionUsesTargetEnvironmentAndBackendID(t *testing.T) {
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		LlamaRuntimeRoot: testLlamaRuntimeRoot(t, "llama-win-openvino-x64"),
	})
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.llamaRuntimeVariants[0].Devices = []llamaDevice{
		{ID: "OPENVINO0", Target: "GPU.0", Description: "OpenVINO GPU.0"},
	}

	selector := ansi.Strip(strings.Join(model.wizardChoiceLines(), "\n"))
	if !strings.Contains(selector, "device") || !strings.Contains(selector, "GPU.0") {
		t.Fatalf("OpenVINO device selector missing:\n%s", selector)
	}
	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("runner spec: %v", err)
	}
	if spec.Device != "GPU.0" || !strings.Contains(strings.Join(spec.Command, " "), "--device OPENVINO0") {
		t.Fatalf("OpenVINO spec = %#v", spec)
	}
}

func TestLaunchWizardManualOffloadOptionsStayCustom(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.optionOverrides["fit"] = "off"
	model.launchWorkspace.state.optionOverrides["gpu-layers"] = "7"

	model.toggleWizardOffloadMode()
	preview := wizardCommandPreviewForTest(t, model)
	if !strings.Contains(preview, "-fit off") || !strings.Contains(preview, "-ngl 7") || strings.Contains(preview, "--gpu-layers all") {
		t.Fatalf("manual offload preview overwritten: %q", preview)
	}
	if !strings.Contains(model.View().Content, "offload custom overrides active") {
		t.Fatalf("custom offload label missing:\n%s", model.View().Content)
	}
}

func TestLaunchWizardStartUsesOptionOverrideCommandPreview(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController(nil)
	model := NewModel(ModelOptions{
		RunnerController:  controller,
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.optionOverrides["cache-type-k"] = "q4_0"

	preview := wizardCommandPreviewForTest(t, model)
	if !strings.Contains(preview, "-ctk q4_0") {
		t.Fatalf("preview = %q, want cache override", preview)
	}
	_, y := renderedTextPosition(t, model.View().Content, "START")
	next, cmd := model.Update(leftClick(wizardStartX, y))
	if cmd == nil {
		t.Fatalf("wizard start click returned no command")
	}
	message := cmd()
	next, _ = next.(Model).Update(message)
	_ = next.(Model)

	created := controller.runners[len(controller.runners)-1]
	if got := runnerCommandLine(created.Command); got != preview {
		t.Fatalf("created command = %q, want preview %q", got, preview)
	}
}

func TestLaunchWizardSelectorHitboxesOpenDropdowns(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 150
	model.height = 44
	model.setActiveTab("wizard")

	for _, tt := range []struct {
		action string
		want   string
	}{
		{"wizard-runtime-open", "runtime"},
		{"wizard-role-open", "role"},
		{"wizard-model-open", "model"},
	} {
		hit, ok := actionHit(model.buttonHitRegistry(), tt.action)
		if !ok {
			t.Fatalf("missing selector hit %q in %#v", tt.action, model.buttonHitRegistry())
		}
		next, cmd := model.Update(leftClick(hit.start+1, hit.row))
		if cmd != nil {
			t.Fatalf("%s click returned command", tt.action)
		}
		got := next.(Model)
		if got.launchWorkspace.state.dropdown != tt.want {
			t.Fatalf("%s opened dropdown %q, want %q:\n%s", tt.action, got.launchWorkspace.state.dropdown, tt.want, got.View().Content)
		}
		model.launchWorkspace.state.dropdown = ""
	}
}

func TestLaunchWizardAdjacentWhitespaceDoesNotOpenCLIOptions(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 150
	model.height = 44
	model.setActiveTab("wizard")
	wantRuntime := model.launchWorkspace.state.runtime
	wantBackend := model.launchWorkspace.state.backend
	wantRole := model.launchWorkspace.state.role
	wantModelSelection := model.launchWorkspace.state.modelSelection

	hit, ok := actionHit(model.buttonHitRegistry(), "wizard-runtime-open")
	if !ok {
		t.Fatalf("missing runtime selector hit in %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(hit.end, hit.row))
	if cmd != nil {
		t.Fatalf("whitespace click returned command")
	}
	got := next.(Model)
	if got.launchWorkspace.state.optionModal != nil || got.launchWorkspace.state.dropdown != "" {
		t.Fatalf("whitespace click opened modal/dropdown:\n%s", got.View().Content)
	}
	if got.launchWorkspace.state.runtime != wantRuntime || got.launchWorkspace.state.backend != wantBackend || got.launchWorkspace.state.role != wantRole || got.launchWorkspace.state.modelSelection != wantModelSelection {
		t.Fatalf("whitespace click changed wizard state: runtime=%q backend=%q role=%q model=%d, want runtime=%q backend=%q role=%q model=%d",
			got.launchWorkspace.state.runtime, got.launchWorkspace.state.backend, got.launchWorkspace.state.role, got.launchWorkspace.state.modelSelection,
			wantRuntime, wantBackend, wantRole, wantModelSelection)
	}
}

func TestLaunchWizardDropdownOptionHitboxUsesFullPopoverRow(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 150
	model.height = 44
	model.setActiveTab("wizard")
	model.launchWorkspace.state.role = "embedding"
	model.launchWorkspace.state.dropdown = "role"

	popover, ok := model.wizardDropdownPopover(model.View().Content)
	if !ok {
		t.Fatalf("missing role dropdown popover:\n%s", model.View().Content)
	}
	hit, ok := actionHit(model.buttonHitRegistry(), "wizard-dropdown-role")
	if !ok {
		t.Fatalf("missing role dropdown hit in %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(popover.Rect.Right()-1, hit.row))
	if cmd != nil {
		t.Fatalf("dropdown row click returned command")
	}
	got := next.(Model)
	if got.launchWorkspace.state.role != hit.payload {
		t.Fatalf("dropdown row click selected role %q, want %q", got.launchWorkspace.state.role, hit.payload)
	}
}

func TestLaunchWizardCLIOptionRowsStillOpenEditor(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 150
	model.height = 44
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	hit, ok := actionHit(model.buttonHitRegistry(), "wizard-option")
	if !ok {
		t.Fatalf("missing CLI option hit in %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(hit.start+1, hit.row))
	if cmd != nil {
		t.Fatalf("CLI option click returned command")
	}
	got := next.(Model)
	if got.launchWorkspace.state.optionModal == nil {
		t.Fatalf("CLI option click did not open editor:\n%s", got.View().Content)
	}
}

func TestWizardOptionCatalogCoversLlamaAndFiltersLiteRT(t *testing.T) {
	t.Parallel()

	llamaIDs := wizardOptionIDsFor("llamacpp", "cuda13", "reranking")
	for _, id := range []string{
		"ctx-size",
		"cache-type-k",
		"cache-type-v",
		"gpu-layers",
		"no-kv-offload",
		"device",
		"main-gpu",
		"split-mode",
		"cpu-moe",
		"spec-type",
		"model-draft",
		"gpu-layers-draft",
		"embedding",
		"pooling",
		"reranking",
		"reasoning",
		"timeout",
	} {
		if !containsString(llamaIDs, id) {
			t.Fatalf("llama option catalog missing %q in %#v", id, llamaIDs)
		}
	}
	syclIDs := wizardOptionIDsFor("llamacpp", "sycl", "main")
	for _, id := range []string{"ctx-size", "cache-type-k", "device", "main-gpu", "gpu-layers"} {
		if !containsString(syclIDs, id) {
			t.Fatalf("sycl option catalog missing %q in %#v", id, syclIDs)
		}
	}

	litertIDs := wizardOptionIDsFor("litert", "cpu", "main")
	if got := strings.Join(litertIDs, ","); got != "host,port,verbose" {
		t.Fatalf("LiteRT options = %q, want host,port,verbose", got)
	}
	for _, runOnly := range []string{"backend", "max-num-tokens", "enable-speculative-decoding"} {
		if containsString(litertIDs, runOnly) {
			t.Fatalf("LiteRT server wizard exposed run-only option %q", runOnly)
		}
	}
	cpuIDs := wizardOptionIDsFor("llamacpp", "cpu", "main")
	for _, gpuOnly := range []string{"gpu-layers", "device", "main-gpu", "split-mode", "tensor-split", "no-kv-offload"} {
		if containsString(cpuIDs, gpuOnly) {
			t.Fatalf("CPU llama options should not expose GPU-only option %q in %#v", gpuOnly, cpuIDs)
		}
	}
	syclOptions := applicableWizardOptions("llamacpp", "sycl", "main")
	for _, option := range syclOptions {
		if option.ID == "device" && !strings.Contains(option.Description, "shared memory pressure") {
			t.Fatalf("SYCL device description missing shared-memory note: %q", option.Description)
		}
		if option.ID == "gpu-layers" && !strings.Contains(option.Description, "FP16 SYCL builds") {
			t.Fatalf("SYCL gpu-layers description missing FP16 note: %q", option.Description)
		}
	}
}

func TestButtonHitRegistryCoversWizardModalAndRunnerActions(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "created"),
		}),
		Logs:              newTUILogSource(8),
		Catalog:           testCatalogWithPresentModels(t),
		LlamaRuntimeRoot:  testLlamaRuntimeRoot(t, "llama-win-cuda-13.3-x64"),
		BackendConfigPath: filepath.Join(t.TempDir(), "missing-backends.json"),
	})
	model.width = 180
	model.height = 40
	model.setActiveTab("wizard")
	model.toggleWizardRuntime()
	model.launchWorkspace.state.advancedOpen = true

	for _, action := range []string{
		"wizard-runtime-open",
		"wizard-backend",
		"wizard-role-open",
		"wizard-model-open",
		"wizard-option",
		"wizard-start",
	} {
		if !buttonHitsContainAction(model.buttonHitRegistry(), action) {
			t.Fatalf("wizard hit registry missing %q in %#v", action, model.buttonHitRegistry())
		}
	}

	option, ok := wizardOptionByID("cache-type-k")
	if !ok {
		t.Fatalf("cache-type-k option missing")
	}
	model.openOptionModal(option)
	for _, action := range []string{"modal-save", "modal-clear", "modal-close"} {
		if !buttonHitsContainAction(model.buttonHitRegistry(), action) {
			t.Fatalf("modal hit registry missing %q in %#v", action, model.buttonHitRegistry())
		}
	}

	model.launchWorkspace.state.optionModal = nil
	model.setActiveTab("runners")
	model.selectOverviewRunner("LR-M-1")
	for _, action := range []string{
		"runner-start",
		"runner-stop",
		"runner-restart",
		"runner-edit-command",
		"runner-close",
	} {
		if !buttonHitsContainAction(model.buttonHitRegistry(), action) {
			t.Fatalf("runner hit registry missing %q in %#v", action, model.buttonHitRegistry())
		}
	}
}

func TestRightClickTaskbarAppOpensContextPopover(t *testing.T) {
	t.Parallel()
	model := newChatTestModel(t)
	model.width = 140
	model.height = 40

	var hit bottomActionSegment
	for _, segment := range model.bottomActionSegments() {
		if segment.id == "app:"+appRunners {
			hit = segment
			break
		}
	}
	if hit.id == "" {
		t.Fatalf("taskbar app segment missing in %#v", model.bottomActionSegments())
	}

	next, cmd := model.updateRightClick(tea.MouseClickMsg{X: hit.start, Y: model.height - 1, Button: tea.MouseRight})
	if cmd != nil {
		t.Fatalf("right-click returned cmd=%v", cmd)
	}
	model = next.(Model)
	if model.contextMenu == nil {
		t.Fatalf("right-click taskbar app should open context popover")
	}
	if !buttonHitsContainAction(model.buttonHitRegistry(), "context-select-app") {
		t.Fatalf("context popover missing app select action in %#v", model.buttonHitRegistry())
	}
}

func TestRightClickRunnerRowOpensActionPopoverAndDispatchesExistingAction(t *testing.T) {
	t.Parallel()
	model := newChatTestModel(t)
	model.width = 140
	model.height = 40
	model.setActiveTab("runners")
	model.notice = "created runner LR-M-1"

	hitX, hitY := renderedCellPositionOnLineContaining(t, model.View().Content, "LR-M-1", "litert")
	if _, ok := model.runnerRowAt(hitX, hitY); !ok {
		t.Fatalf("runner row hit missing:\n%s", model.View().Content)
	}

	next, _ := model.updateRightClick(tea.MouseClickMsg{X: hitX, Y: hitY, Button: tea.MouseRight})
	model = next.(Model)
	if model.contextMenu == nil {
		t.Fatalf("right-click runner row should open context popover")
	}
	for _, action := range []string{"runner-start", "runner-stop", "runner-restart", "runner-edit-command", "runner-close"} {
		if !buttonHitsContainAction(model.buttonHitRegistry(), action) {
			t.Fatalf("runner context popover missing %q in %#v", action, model.buttonHitRegistry())
		}
	}

	nextModel, cmd, ok := model.handleButtonHit(buttonHit{action: "runner-edit-command", payload: "LR-M-1"})
	if !ok || cmd != nil {
		t.Fatalf("runner edit action handled=%v cmd=%v", ok, cmd)
	}
	if nextModel.contextMenu != nil {
		t.Fatalf("context popover should close after action")
	}
	if nextModel.runnersWorkspace.edit == nil || nextModel.runnersWorkspace.edit.runner.ID != "LR-M-1" {
		t.Fatalf("runner edit not opened: %#v", nextModel.runnersWorkspace.edit)
	}
}

func TestContextMenuIgnoresDuplicateLabelOutsidePopover(t *testing.T) {
	t.Parallel()
	model := newChatTestModel(t)
	model.width = 140
	model.height = 40
	model.setActiveTab("chat")
	model.createChatSession()

	runnerX, runnerY := renderedCellPositionOnLineContaining(t, model.View().Content, "G0!", "Runner")
	tabX, tabY := renderedCellPosition(t, model.View().Content, "Chat 1")
	next, _ := model.updateRightClick(tea.MouseClickMsg{X: tabX, Y: tabY, Button: tea.MouseRight})
	model = next.(Model)
	if model.contextMenu == nil {
		t.Fatalf("chat context menu missing")
	}
	sessionCount := len(model.store.State().Chat.Sessions)

	next, _ = model.updateMouse(tea.MouseClickMsg{X: runnerX, Y: runnerY, Button: tea.MouseLeft})
	model = next.(Model)
	if got := len(model.store.State().Chat.Sessions); got != sessionCount {
		t.Fatalf("outside popover click dispatched underlying toolbar action: sessions=%d want %d", got, sessionCount)
	}
	if model.contextMenu != nil {
		t.Fatalf("outside popover click should close menu")
	}
}

func TestRunnerRowsUseStableIDsAfterLaunchWizardAndNumberedByRole(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-E-1", "llamacpp", "embedding", "running"),
			testRunner("LM-M-2", "llamacpp", "main", "created"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 160
	model.setActiveTab("runners")
	view := compactSpaces(model.View().Content)
	for _, expected := range []string{
		"Runners Overview",
		"ID Runtime Role Backend State Port Route Task",
		"LR-M-1",
		"LM-E-1",
		"LM-M-2",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("runner table missing %q:\n%s", expected, view)
		}
	}
	if got := model.nextRunnerID("llamacpp", "main"); got != "LM-M-3" {
		t.Fatalf("next main runner id = %q, want role-numbered id", got)
	}
	if got := model.nextRunnerID("llamacpp", "reranking"); got != "LM-R-1" {
		t.Fatalf("next reranking runner id = %q, want role-numbered id", got)
	}
}

func lastNonEmptyLine(view string) string {
	lines := strings.Split(view, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line != "" {
			return line
		}
	}
	return ""
}

func lastRenderedLineWithContent(view string) string {
	lines := strings.Split(view, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		if strings.TrimSpace(lines[index]) != "" {
			return lines[index]
		}
	}
	return ""
}

func lineNumberContaining(view string, text string) int {
	for index, line := range strings.Split(view, "\n") {
		if strings.Contains(line, text) {
			return index
		}
	}
	return -1
}

func lineNumberContainingAfter(view string, text string, minRow int) int {
	for index, line := range strings.Split(view, "\n") {
		if index >= minRow && strings.Contains(line, text) {
			return index
		}
	}
	return -1
}

func lineContaining(view string, text string) string {
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func lineContainsAll(view string, parts ...string) bool {
	for _, line := range strings.Split(view, "\n") {
		matches := true
		for _, part := range parts {
			if !strings.Contains(line, part) {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}

func lineOrder(view string, parts ...string) bool {
	next := 0
	for _, line := range strings.Split(view, "\n") {
		if next < len(parts) && strings.Contains(line, parts[next]) {
			next++
		}
	}
	return next == len(parts)
}

func renderedTextPosition(t *testing.T, view string, text string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(view, "\n") {
		plain := ansi.Strip(line)
		if index := strings.Index(plain, text); index >= 0 {
			return ansi.StringWidth(plain[:index]), y
		}
	}
	t.Fatalf("could not find %q in:\n%s", text, view)
	return 0, 0
}

func renderedTextHit(view string, text string, action string, payload string) (buttonHit, bool) {
	for row, line := range strings.Split(view, "\n") {
		plain := ansi.Strip(line)
		start := strings.Index(plain, text)
		if start < 0 {
			continue
		}
		cellStart := ansi.StringWidth(plain[:start])
		return buttonHit{
			action:  action,
			row:     row,
			start:   cellStart,
			end:     cellStart + ansi.StringWidth(text),
			payload: payload,
		}, true
	}
	return buttonHit{}, false
}

func renderedCellPosition(t *testing.T, view string, text string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(view, "\n") {
		plain := ansi.Strip(line)
		if index := strings.Index(plain, text); index >= 0 {
			return ansi.StringWidth(plain[:index]), y
		}
	}
	t.Fatalf("could not find %q in:\n%s", text, view)
	return 0, 0
}

func renderedCellPositionOnLineContaining(t *testing.T, view string, lineNeedle string, text string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(view, "\n") {
		plain := ansi.Strip(line)
		if !strings.Contains(plain, lineNeedle) {
			continue
		}
		if index := strings.Index(plain, text); index >= 0 {
			return ansi.StringWidth(plain[:index]), y
		}
	}
	t.Fatalf("could not find %q on line containing %q in:\n%s", text, lineNeedle, view)
	return 0, 0
}

func wizardCommandPreviewForTest(t *testing.T, model Model) string {
	t.Helper()
	spec, _, err := model.wizardRunnerSpec()
	if err != nil {
		t.Fatalf("wizard spec: %v", err)
	}
	return wizardCommandPreview(spec)
}

func testReadinessReport() backendreadiness.Report {
	return backendreadiness.Report{
		Backends: []backendreadiness.Record{
			{Runtime: "llamacpp", Backend: "cpu", State: backendreadiness.StateAvailable, Reason: "test", Sources: []string{"test"}},
			{Runtime: "llamacpp", Backend: "cuda", State: backendreadiness.StateLikely, Reason: "test", Sources: []string{"test"}, Metadata: map[string]string{"cudaToolkitMajor": "13"}},
			{Runtime: "llamacpp", Backend: "vulkan", State: backendreadiness.StateMissing, Reason: "test", Sources: []string{"test"}},
		},
		DoctorMessages: []string{"test doctor"},
	}
}

func buttonHitsContainAction(hits []buttonHit, action string) bool {
	_, ok := actionHit(hits, action)
	return ok
}

func runnerActionForLabel(label string) string {
	switch label {
	case "Start":
		return "runner-start"
	case "Stop":
		return "runner-stop"
	case "Restart":
		return "runner-restart"
	case "Edit Cmd":
		return "runner-edit-command"
	case "Close":
		return "runner-close"
	default:
		return ""
	}
}

func clickButtonAction(t testing.TB, model Model, action string, payload string) Model {
	t.Helper()
	for _, hit := range model.buttonHitRegistry() {
		if hit.action == action && (payload == "" || hit.payload == payload) {
			next, cmd := model.Update(leftClick(hit.start+1, hit.row))
			if cmd != nil {
				t.Fatalf("%s click returned command", action)
			}
			return next.(Model)
		}
	}
	t.Fatalf("missing hit %s/%s in %#v", action, payload, model.buttonHitRegistry())
	return model
}

func actionHit(hits []buttonHit, action string) (buttonHit, bool) {
	for _, hit := range hits {
		if hit.action == action {
			return hit, true
		}
	}
	return buttonHit{}, false
}

func actionPayloadHit(hits []buttonHit, action string, payload string) (buttonHit, bool) {
	for _, hit := range hits {
		if hit.action == action && hit.payload == payload {
			return hit, true
		}
	}
	return buttonHit{}, false
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func runnerTerminalSection(t *testing.T, view string) string {
	t.Helper()

	index := strings.LastIndex(view, "Terminal")
	if index < 0 {
		t.Fatalf("runner terminal panel missing:\n%s", view)
	}
	return view[index:]
}

func compactSpaces(value string) string {
	return strings.Join(strings.Fields(ansi.Strip(value)), " ")
}

func backendWorkingValue(
	t *testing.T,
	path string,
	runtimeName string,
	backend string,
) bool {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read backend config: %v", err)
	}
	var decoded struct {
		Runtimes map[string]map[string]struct {
			Working bool `json:"working"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode backend config: %v", err)
	}
	runtimeResults, ok := decoded.Runtimes[runtimeName]
	if !ok {
		t.Fatalf("runtime %q missing from config %#v", runtimeName, decoded.Runtimes)
	}
	result, ok := runtimeResults[backend]
	if !ok {
		t.Fatalf("backend %q missing from config %#v", backend, runtimeResults)
	}
	return result.Working
}

func specialKey(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func specialKeyWithMod(code rune, mod tea.KeyMod) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Mod: mod}
}

func textKey(value string) tea.KeyPressMsg {
	code := tea.KeyExtended
	if runes := []rune(value); len(runes) == 1 {
		code = runes[0]
	}
	return tea.KeyPressMsg{Text: value, Code: code}
}

func leftClick(x int, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{
		X:      x,
		Y:      y,
		Button: tea.MouseLeft,
	}
}

func leftRelease(x int, y int) tea.MouseReleaseMsg {
	return tea.MouseReleaseMsg{
		X:      x,
		Y:      y,
		Button: tea.MouseLeft,
	}
}

func leftClickOnBottomAction(t *testing.T, model Model, label string) tea.MouseClickMsg {
	t.Helper()
	for _, segment := range model.bottomActionSegments() {
		if segment.label == label {
			return leftClick(segment.start, maxInt(0, model.height-1))
		}
	}
	t.Fatalf("bottom action %q missing: %#v", label, model.bottomActionSegments())
	return tea.MouseClickMsg{}
}

func rightClick(x int, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{
		X:      x,
		Y:      y,
		Button: tea.MouseRight,
	}
}

func TestWizardOptionSamplesUseSaneNumericValues(t *testing.T) {
	t.Parallel()

	cases := map[string][]string{
		"ctx-size":         {"10000", "15000", "20000", "30000", "50000"},
		"fit-target":       {"256", "512", "1024", "2048", "4096", "8192"},
		"fit-ctx":          {"5000", "10000", "15000", "20000", "30000"},
		"batch-size":       {"256", "512", "1024", "2048", "4096"},
		"ubatch-size":      {"64", "128", "256", "512"},
		"cache-ram":        {"512", "1024", "2048", "4096", "8192"},
		"reasoning-budget": {"1000", "2000", "5000", "10000", "15000", "20000", "30000"},
	}
	for id, want := range cases {
		option, ok := wizardOptionByID(id)
		if !ok {
			t.Fatalf("option %s missing", id)
		}
		if got := wizardOptionSamples(option); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s samples = %#v, want %#v", id, got, want)
		}
	}
}

func TestRunnersFooterOpensOverviewAfterRunnerTab(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LM-M-1", "llamacpp", "main", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 143
	model.height = 44
	model.setActiveTab("runner:LM-M-1")
	model.setActiveTab("chat")

	x, y := renderedCellPositionOnLineContaining(t, model.View().Content, "G0!", "Runners")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("runners footer click returned command")
	}
	model = next.(Model)
	if got := model.activeTabID(); got != "runners" {
		t.Fatalf("runners footer active tab = %q, want runners\n%s", got, model.View().Content)
	}
	if view := model.View().Content; !strings.Contains(view, "Runners Overview") || !strings.Contains(view, "LM-M-1") {
		t.Fatalf("runners footer should expose runner overview:\n%s", view)
	}
}

func testRunner(id string, runtime string, role string, state string) control.RunnerSnapshot {
	return control.RunnerSnapshot{
		ID:         id,
		Runtime:    runtime,
		Role:       role,
		Backend:    "cpu",
		ModelID:    strings.ToLower(id),
		ModelPath:  "/models/" + runtime + "/" + role + "/" + id,
		Host:       "127.0.0.1",
		Port:       9381,
		Launch:     true,
		State:      state,
		Upstream:   "http://127.0.0.1:9381",
		Executable: runtime + "-server",
	}
}

func publishRunnerLogs(logs *testLogSource, runnerID string, prefix string, count int) {
	for i := 0; i < count; i++ {
		logs.Publish("runner:"+runnerID, "stdout", fmt.Sprintf("%s %02d", prefix, i))
	}
}

func testCatalogWithPresentModels(t *testing.T, ids ...string) *catalog.Catalog {
	t.Helper()

	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	all := len(wanted) == 0

	root := t.TempDir()
	fixtureSHA256 := "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"
	modelCatalog := catalog.NewDefault(root,
		catalog.WithEntrySHA256("gemma4-gguf", fixtureSHA256),
		catalog.WithEntrySHA256("qwen35-2b-gguf", fixtureSHA256),
		catalog.WithEntrySHA256("qwen35-08b-gguf", fixtureSHA256),
		catalog.WithEntrySHA256("qwen3-embedding-q8-mungert", fixtureSHA256),
		catalog.WithEntrySHA256("qwen3-embedding-iq4-mungert", fixtureSHA256),
		catalog.WithEntrySHA256("qwen3-reranker-q4km", fixtureSHA256),
		catalog.WithEntrySHA256("gemma4-litert", fixtureSHA256),
		catalog.WithEntrySHA256("embeddinggemma-litert", fixtureSHA256),
	)
	for _, entry := range modelCatalog.Entries() {
		if !all && !wanted[entry.ID] {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
			t.Fatalf("create model fixture directory: %v", err)
		}
		if err := os.WriteFile(entry.TargetPath, []byte("x"), 0o644); err != nil {
			t.Fatalf("write model fixture: %v", err)
		}
	}
	return modelCatalog
}

func testLlamaRuntimeRoot(t *testing.T, names ...string) string {
	t.Helper()

	root := t.TempDir()
	for _, name := range names {
		createLlamaRuntimeFixture(t, root, name)
	}
	return root
}

func createLlamaRuntimeFixture(t *testing.T, root string, name string) {
	t.Helper()

	path := filepath.Join(root, name, "bin", "llama-server")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create llama runtime fixture directory: %v", err)
	}
	device := "BLAS: CPU"
	switch {
	case strings.Contains(name, "cuda"):
		device = "CUDA0: NVIDIA test GPU"
	case strings.Contains(name, "sycl"):
		device = "SYCL0: Intel test GPU"
	case strings.Contains(name, "vulkan"):
		device = "Vulkan0: Vulkan test GPU"
	case strings.Contains(name, "macos"):
		device = "MTL0: Apple test GPU"
	case strings.Contains(name, "openvino"):
		device = "OPENVINO0: OpenVINO backend"
	}
	script := fmt.Sprintf("#!/bin/sh\nprintf 'Available devices:\\n  %%s\\n' %s\n", strconv.Quote(device))
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write llama runtime fixture: %v", err)
	}
}

func writeBackendConfigForTest(t *testing.T, path string, gpuWorking bool) {
	t.Helper()

	config := fmt.Sprintf(`{
  "version": 1,
  "runtimes": {
    "litert": {
      "gpu": {"working": %t}
    }
  }
}`, gpuWorking)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create backend config directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}
}

func setPathTimes(t *testing.T, path string, value time.Time) {
	t.Helper()

	if err := os.Chtimes(path, value, value); err != nil {
		t.Fatalf("set path times for %s: %v", path, err)
	}
}

func newChatTestModel(t *testing.T) Model {
	t.Helper()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-E-1", "llamacpp", "embedding", "running"),
			testRunner("LM-R-1", "llamacpp", "reranking", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")
	return model
}

type manualClock struct {
	now time.Time
}

func newManualClock(now time.Time) *manualClock {
	return &manualClock{now: now}
}

func (c *manualClock) Now() time.Time {
	return c.now
}

func (c *manualClock) Advance(delta time.Duration) {
	c.now = c.now.Add(delta)
}

func chatSessionUpdateCount(model Model) int {
	if model.store == nil {
		return 0
	}
	count := 0
	for _, entry := range model.store.Log() {
		if entry.Action.Type == store.ActionTypeUpdateChatSession {
			count++
		}
	}
	return count
}

type fakeRunnerController struct {
	runners []control.RunnerSnapshot
	routes  map[string]string
	calls   []string
}

type blockingTUIRunnerController struct {
	*fakeRunnerController
	started chan context.Context
}

type blockingSetupRuntimeInstaller struct {
	candidates     []runtimeinstaller.Candidate
	installStarted chan context.Context
	deleteStarted  chan context.Context
}

func (f *blockingSetupRuntimeInstaller) List(context.Context) ([]runtimeinstaller.Candidate, error) {
	return append([]runtimeinstaller.Candidate{}, f.candidates...), nil
}

func (f *blockingSetupRuntimeInstaller) Install(ctx context.Context, key string) (runtimeinstaller.Candidate, error) {
	f.installStarted <- ctx
	<-ctx.Done()
	return runtimeinstaller.Candidate{Key: key}, ctx.Err()
}

func (f *blockingSetupRuntimeInstaller) Select(_ context.Context, key string) (runtimeinstaller.Candidate, error) {
	return runtimeinstaller.Candidate{Key: key}, nil
}

func (f *blockingSetupRuntimeInstaller) Delete(ctx context.Context, _ string) error {
	f.deleteStarted <- ctx
	<-ctx.Done()
	return ctx.Err()
}

type blockingTUIBackendProber struct {
	started chan context.Context
}

func (f *blockingTUIBackendProber) Run(ctx context.Context, _ backendprobe.Request) error {
	f.started <- ctx
	<-ctx.Done()
	return ctx.Err()
}

func waitTUISetupContext(t *testing.T, contexts <-chan context.Context) context.Context {
	t.Helper()
	select {
	case ctx := <-contexts:
		return ctx
	case <-time.After(time.Second):
		t.Fatal("setup operation did not start")
		return nil
	}
}

func assertCancelledSetupTask(t *testing.T, model Model, taskID store.TaskID) {
	t.Helper()
	task, ok := model.store.State().Tasks.Items[string(taskID)]
	if !ok || task.Status != store.TaskCancelled {
		t.Fatalf("cancelled setup task = %#v, ok=%v", task, ok)
	}
}

func assertNoLateSetupTerminalAction(t *testing.T, model Model) {
	t.Helper()
	if got := runnerTaskActionCount(model, store.ActionTypeTaskComplete); got != 0 {
		t.Fatalf("late completion actions = %d, want 0", got)
	}
	if got := runnerTaskActionCount(model, store.ActionTypeTaskFail); got != 0 {
		t.Fatalf("late failure actions = %d, want 0", got)
	}
}

func newBlockingTUIRunnerController(runner control.RunnerSnapshot) *blockingTUIRunnerController {
	return &blockingTUIRunnerController{
		fakeRunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		started:              make(chan context.Context, 1),
	}
}

func (c *blockingTUIRunnerController) StartRunner(ctx context.Context, id string) (control.RunnerSnapshot, error) {
	c.started <- ctx
	<-ctx.Done()
	return control.RunnerSnapshot{ID: id}, ctx.Err()
}

func (c *blockingTUIRunnerController) RestartRunner(ctx context.Context, id string) (control.RunnerSnapshot, error) {
	c.started <- ctx
	<-ctx.Done()
	return control.RunnerSnapshot{ID: id}, ctx.Err()
}

func waitTUIRunnerContext(t *testing.T, contexts <-chan context.Context) context.Context {
	t.Helper()
	select {
	case ctx := <-contexts:
		return ctx
	case <-time.After(time.Second):
		t.Fatal("runner operation did not start")
		return nil
	}
}

func runnerTaskActionCount(model Model, typ store.ActionType) int {
	count := 0
	for _, entry := range model.store.Log() {
		if entry.Action.Type == typ {
			count++
		}
	}
	return count
}

func newFakeRunnerController(runners []control.RunnerSnapshot) *fakeRunnerController {
	controller := &fakeRunnerController{
		runners: append([]control.RunnerSnapshot{}, runners...),
		routes:  map[string]string{},
	}
	for _, runner := range runners {
		if runner.State == "running" {
			controller.routes[runner.Role] = runner.ID
		}
	}
	return controller
}

func (c *fakeRunnerController) Snapshot() control.RunnerSnapshotResponse {
	runners := append([]control.RunnerSnapshot{}, c.runners...)
	routes := map[string]string{}
	for role, id := range c.routes {
		routes[role] = id
	}
	return control.RunnerSnapshotResponse{
		Runners: runners,
		Routes:  routes,
	}
}

func (c *fakeRunnerController) CreateRunner(
	_ context.Context,
	spec control.RunnerSpec,
) (control.RunnerSnapshot, error) {
	c.calls = append(c.calls, strings.Join([]string{
		"create",
		spec.ID,
		spec.Runtime,
		spec.Role,
		spec.ModelID,
	}, ":"))
	runner := control.RunnerSnapshot{
		ID:         spec.ID,
		Runtime:    spec.Runtime,
		Role:       spec.Role,
		Backend:    spec.Backend,
		Executable: spec.Executable,
		ModelPath:  spec.ModelPath,
		ModelID:    spec.ModelID,
		Host:       spec.Host,
		Port:       spec.Port,
		Launch:     spec.Launch,
		State:      "created",
		Upstream:   spec.Upstream,
		Command:    append([]string(nil), spec.Command...),
	}
	c.runners = append(c.runners, runner)
	return runner, nil
}

func (c *fakeRunnerController) UpdateRunner(
	_ context.Context,
	id string,
	patch control.RunnerPatch,
) (control.RunnerSnapshot, error) {
	for index := range c.runners {
		if c.runners[index].ID != id {
			continue
		}
		switch {
		case patch.CommandLine != nil:
			c.calls = append(c.calls, "update:"+id+":commandLine:"+*patch.CommandLine)
			c.runners[index].Command = strings.Fields(*patch.CommandLine)
		case patch.Command != nil:
			c.calls = append(c.calls, "update:"+id+":command:"+strings.Join(patch.Command, " "))
			c.runners[index].Command = append([]string(nil), patch.Command...)
		case patch.Role != "":
			c.calls = append(c.calls, "update:"+id+":role:"+patch.Role)
			c.runners[index].Role = patch.Role
			c.routes[patch.Role] = id
		default:
			c.calls = append(c.calls, "update:"+id)
		}
		if patch.Runtime != "" {
			c.runners[index].Runtime = patch.Runtime
		}
		if patch.Backend != "" {
			c.runners[index].Backend = patch.Backend
		}
		if patch.Executable != "" {
			c.runners[index].Executable = patch.Executable
		}
		if patch.ModelPath != "" {
			c.runners[index].ModelPath = patch.ModelPath
		}
		if patch.ModelID != "" {
			c.runners[index].ModelID = patch.ModelID
		}
		if patch.Host != "" {
			c.runners[index].Host = patch.Host
		}
		if patch.Port != nil {
			c.runners[index].Port = *patch.Port
		}
		if patch.Launch != nil {
			c.runners[index].Launch = *patch.Launch
		}
		if patch.Upstream != "" {
			c.runners[index].Upstream = patch.Upstream
		}
		if patch.Verbose != nil {
			c.runners[index].Verbose = *patch.Verbose
		}
		return c.runners[index], nil
	}
	c.calls = append(c.calls, "update:"+id)
	return control.RunnerSnapshot{}, nil
}

func (c *fakeRunnerController) RouteRunner(
	_ context.Context,
	role string,
	id string,
) (control.RunnerSnapshot, error) {
	c.calls = append(c.calls, "route:"+role+":"+id)
	for index := range c.runners {
		if c.runners[index].ID != id {
			continue
		}
		c.routes[role] = id
		return c.runners[index], nil
	}
	return control.RunnerSnapshot{}, nil
}

func (c *fakeRunnerController) StartRunner(
	_ context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	c.calls = append(c.calls, "start:"+id)
	for index := range c.runners {
		if c.runners[index].ID == id {
			c.runners[index].State = "running"
			c.routes[c.runners[index].Role] = id
			return c.runners[index], nil
		}
	}
	return control.RunnerSnapshot{}, nil
}

func (c *fakeRunnerController) StopRunner(
	_ context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	c.calls = append(c.calls, "stop:"+id)
	for index := range c.runners {
		if c.runners[index].ID == id {
			c.runners[index].State = "stopped"
			return c.runners[index], nil
		}
	}
	return control.RunnerSnapshot{}, nil
}

func (c *fakeRunnerController) RestartRunner(
	_ context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	c.calls = append(c.calls, "restart:"+id)
	for index := range c.runners {
		if c.runners[index].ID == id {
			c.runners[index].State = "running"
			return c.runners[index], nil
		}
	}
	return control.RunnerSnapshot{}, nil
}

func (c *fakeRunnerController) CloseRunner(
	_ context.Context,
	id string,
) (control.RunnerSnapshot, error) {
	c.calls = append(c.calls, "close:"+id)
	for index, runner := range c.runners {
		if runner.ID == id {
			c.runners = append(c.runners[:index], c.runners[index+1:]...)
			return runner, nil
		}
	}
	return control.RunnerSnapshot{}, nil
}

func (c *fakeRunnerController) lastCreatedIDNumber(role string) int {
	maxID := 0
	roleNeedle := "-" + roleLetter(role) + "-"
	for _, runner := range c.runners {
		if !strings.Contains(runner.ID, roleNeedle) {
			continue
		}
		parts := strings.Split(runner.ID, "-")
		if len(parts) == 0 {
			continue
		}
		number, err := strconv.Atoi(parts[len(parts)-1])
		if err == nil && number > maxID {
			maxID = number
		}
	}
	return maxID
}

type fakeTUIRuntimeController struct {
	status   control.RuntimeStatus
	calls    []string
	configs  []control.RuntimeControlConfig
	contexts []context.Context
}

func (c *fakeTUIRuntimeController) Start(ctx context.Context, mode control.RuntimeMode, config control.RuntimeControlConfig) error {
	c.contexts = append(c.contexts, ctx)
	c.calls = append(c.calls, "start:"+string(mode))
	c.configs = append(c.configs, config)
	c.status.State = "running"
	c.status.Mode = string(mode)
	return nil
}

func (c *fakeTUIRuntimeController) Stop(ctx context.Context) error {
	c.contexts = append(c.contexts, ctx)
	c.calls = append(c.calls, "stop")
	c.status.State = "stopped"
	return nil
}

func (c *fakeTUIRuntimeController) Restart(ctx context.Context, mode control.RuntimeMode, config control.RuntimeControlConfig) error {
	c.contexts = append(c.contexts, ctx)
	c.calls = append(c.calls, "restart:"+string(mode))
	c.configs = append(c.configs, config)
	c.status.State = "running"
	c.status.Mode = string(mode)
	return nil
}

func (c *fakeTUIRuntimeController) Status() control.RuntimeStatus {
	return c.status
}

type fakeSetupRuntimeInstaller struct {
	candidates    []runtimeinstaller.Candidate
	calls         []string
	installErrors map[string]error
	selectErrors  map[string]error
}

func (f *fakeSetupRuntimeInstaller) List(context.Context) ([]runtimeinstaller.Candidate, error) {
	return append([]runtimeinstaller.Candidate{}, f.candidates...), nil
}

func (f *fakeSetupRuntimeInstaller) Install(_ context.Context, key string) (runtimeinstaller.Candidate, error) {
	f.calls = append(f.calls, "install:"+key)
	if err := f.installErrors[key]; err != nil {
		return runtimeinstaller.Candidate{}, err
	}
	for i := range f.candidates {
		if f.candidates[i].Key == key {
			f.candidates[i].Installed = true
			return f.candidates[i], nil
		}
	}
	return runtimeinstaller.Candidate{}, fmt.Errorf("missing runtime %s", key)
}

func (f *fakeSetupRuntimeInstaller) Select(_ context.Context, key string) (runtimeinstaller.Candidate, error) {
	f.calls = append(f.calls, "select:"+key)
	if err := f.selectErrors[key]; err != nil {
		return runtimeinstaller.Candidate{}, err
	}
	for i := range f.candidates {
		if f.candidates[i].Key == key {
			f.candidates[i].Selected = true
			return f.candidates[i], nil
		}
	}
	return runtimeinstaller.Candidate{}, fmt.Errorf("missing runtime %s", key)
}

func (f *fakeSetupRuntimeInstaller) Delete(context.Context, string) error {
	return nil
}

type fakeTUIBackendProber struct {
	path     string
	requests []backendprobe.Request
}

type fakeTUIMaintenanceService struct {
	reset  func(context.Context) error
	ensure func() error
	delete func(context.Context, []string) ([]catalog.Entry, error)
}

func (service fakeTUIMaintenanceService) Reset(ctx context.Context) error {
	if service.reset == nil {
		return nil
	}
	return service.reset(ctx)
}

func (service fakeTUIMaintenanceService) EnsureNoActiveManagedRunners() error {
	if service.ensure == nil {
		return nil
	}
	return service.ensure()
}

func (service fakeTUIMaintenanceService) DeleteModels(ctx context.Context, ids []string) ([]catalog.Entry, error) {
	if service.delete == nil {
		return nil, nil
	}
	return service.delete(ctx, ids)
}

func (f *fakeTUIBackendProber) Run(_ context.Context, request backendprobe.Request) error {
	f.requests = append(f.requests, request)
	working := !request.MarkFailed
	output := "probe ok"
	if request.MarkFailed {
		output = "probe failed"
	}
	return runtimeconfig.SetBackendResult(f.path, "llamacpp", "cpu", runtimeconfig.BackendResult{
		Working: working,
		Command: "fixture-probe",
		Output:  output,
	})
}

func newModelContentServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fixture model"))
	}))
	t.Cleanup(server.Close)
	return server
}

func findModelEntry(entries []catalog.Entry, id string) (catalog.Entry, bool) {
	for _, entry := range entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return catalog.Entry{}, false
}
