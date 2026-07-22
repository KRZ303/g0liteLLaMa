package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"g0litellama/internal/control"
)

func TestDashboardPageOwnsRouteHits(t *testing.T) {
	t.Parallel()

	model := pageComponentModel(t)
	model.setActiveTab("dashboard")
	model.dashboardWorkspace.dashboardRunnerDropdown = "main"
	page := model.dashboardPageForView(model.viewContent())

	assertPageHit(t, page.Hits(), "dashboard-route-runner")
}

func TestSetupPageOwnsBackendHitsAndInput(t *testing.T) {
	t.Parallel()

	model := pageComponentModel(t)
	model.setActiveTab("setup")
	page := model.setupPageForView(model.viewContent())

	assertPageHit(t, page.Hits(), "setup-backend")
	if cmd := page.Update(specialKey(tea.KeyDown)); cmd != nil {
		t.Fatalf("setup page key update returned command")
	}
	if cmd := page.Update(tea.MouseClickMsg{X: 1, Y: page.Hits()[0].row, Button: tea.MouseLeft}); cmd != nil {
		t.Fatalf("setup page mouse update returned command")
	}
}

func TestRunnersPageOwnsRowsRoutesActionsAndLogHits(t *testing.T) {
	t.Parallel()

	model := pageComponentModel(t)
	model.setActiveTab("runners")
	model.dashboardWorkspace.dashboardRunnerDropdown = "main"
	page := model.runnersPageForView(model.viewContent())

	for _, action := range []string{"runner-row", "dashboard-route-runner", "runner-start", "runner-stop", "runner-restart", "runner-edit-command", "runner-close", "runner-log"} {
		assertPageHit(t, page.Hits(), action)
	}
	if cmd := page.Update(specialKey(tea.KeyRight)); cmd != nil {
		t.Fatalf("runners page key update returned command")
	}
	if cmd := page.Update(tea.MouseWheelMsg{X: 1, Y: page.Hits()[0].row, Button: tea.MouseWheelUp}); cmd != nil {
		t.Fatalf("runners page wheel update returned command")
	}
}

func TestRunnerPageOwnsActionAndEditorHits(t *testing.T) {
	t.Parallel()

	model := pageComponentModel(t)
	runner, ok := model.runnerByID("LR-M-1")
	if !ok {
		t.Fatal("missing runner")
	}
	model.runnersWorkspace.edit = newCommandLineRunnerEdit(runner)
	page := model.runnerPageForView(model.runnerView(runner), runner)

	for _, action := range []string{"runner-start", "runner-stop", "runner-restart", "runner-edit-command", "runner-close", "runner-edit-save", "runner-edit-cancel"} {
		assertPageHit(t, page.Hits(), action)
	}
	if cmd := page.Update(textKey("C")); cmd != nil {
		t.Fatalf("runner page key update returned command")
	}
	editHit, ok := actionHit(page.Hits(), "runner-edit-command")
	if !ok {
		t.Fatal("missing runner edit hit")
	}
	if cmd := page.Update(tea.MouseClickMsg{X: editHit.start, Y: editHit.row, Button: tea.MouseLeft}); cmd != nil {
		t.Fatalf("runner page mouse update returned command")
	}
}

func pageComponentModel(t *testing.T) Model {
	t.Helper()

	logs := newTUILogSource(128)
	publishRunnerLogs(logs, "LR-M-1", "line", 12)
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LC-E-1", "llamacpp", "embedding", "stopped"),
		}),
		Logs:    logs,
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 60
	model.refresh()
	return model
}

func assertPageHit(t *testing.T, hits []buttonHit, action string) {
	t.Helper()

	for _, hit := range hits {
		if hit.action == action {
			return
		}
	}
	t.Fatalf("missing hit %s in %#v", action, hits)
}
