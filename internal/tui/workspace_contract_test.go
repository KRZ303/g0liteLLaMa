package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func TestWorkspaceStateOwnersPreserveStateAcrossTransitions(t *testing.T) {
	t.Parallel()

	model := workspaceContractModel(t, "")
	model.chatWorkspace.state.draft = "keep chat"
	model.launchWorkspace.state.runtime = "llamacpp"
	model.setupWorkspace.setupSelection = 1
	model.setupWorkspace.setupSourceURL = "https://nextcloud.example/s/share"
	model.runnersWorkspace.selectedRunnerID = "LM-E-1"
	model.runnersWorkspace.runnerLogBox.Offset = 2
	model.dashboardWorkspace.dashboardModelDropdown = "main"
	model.benchmarkWorkspace.role = "embedding"

	for _, tab := range []string{"chat", "wizard", "setup", "runners", "benchmark", "dashboard"} {
		model.setActiveTab(tab)
	}

	if model.chatWorkspace.state.draft != "keep chat" || model.launchWorkspace.state.runtime != "llamacpp" {
		t.Fatalf("chat or launch state was lost: chat=%q runtime=%q", model.chatWorkspace.state.draft, model.launchWorkspace.state.runtime)
	}
	if model.setupWorkspace.setupSelection != 1 || model.setupWorkspace.setupSourceURL == "" {
		t.Fatalf("setup state was lost: selection=%d source=%q", model.setupWorkspace.setupSelection, model.setupWorkspace.setupSourceURL)
	}
	if model.runnersWorkspace.selectedRunnerID != "LM-E-1" || model.runnersWorkspace.runnerLogBox.Offset != 2 {
		t.Fatalf("runners state was lost: runner=%q offset=%d", model.runnersWorkspace.selectedRunnerID, model.runnersWorkspace.runnerLogBox.Offset)
	}
	if model.dashboardWorkspace.dashboardModelDropdown != "main" {
		t.Fatalf("dashboard state was lost: dropdown=%q", model.dashboardWorkspace.dashboardModelDropdown)
	}
	if model.benchmarkWorkspace.role != "embedding" {
		t.Fatalf("benchmark role was lost: %q", model.benchmarkWorkspace.role)
	}

	fields := reflect.TypeOf(Model{})
	for _, forbidden := range []string{
		"chat", "wizard", "setupRuntimeTasks", "setupModelTasks", "setupProbeTasks",
		"dashboardRunnerDropdown", "selectedRunnerID", "runnerLogBox",
	} {
		for index := 0; index < fields.NumField(); index++ {
			if fields.Field(index).Name == forbidden {
				t.Fatalf("Model directly owns %q; workspace state must be grouped", forbidden)
			}
		}
	}
	for _, owner := range []string{
		"chatWorkspace", "launchWorkspace", "setupWorkspace", "runnersWorkspace", "dashboardWorkspace", "benchmarkWorkspace",
	} {
		if _, ok := fields.FieldByName(owner); !ok {
			t.Fatalf("Model is missing %q", owner)
		}
	}
}

func TestSevenWorkspaceNumberShortcuts(t *testing.T) {
	t.Parallel()

	model := workspaceContractModel(t, "")
	tests := []struct {
		key  string
		tab  string
		want string
	}{
		{"1", "install", "Application Home"},
		{"2", "setup", "Backend Setup"},
		{"3", "wizard", "Launch Wizard"},
		{"4", "dashboard", "Runner slots"},
		{"5", "chat", "/v1/chat/completions"},
		{"6", "runners", "Runners Overview"},
		{"7", "benchmark", syntheticBenchmarkName},
	}
	for _, tt := range tests {
		model.chatWorkspace.state.inputFocused = false
		next, cmd := model.Update(textKey(tt.key))
		if cmd != nil {
			t.Fatalf("shortcut %s returned command", tt.key)
		}
		model = next.(Model)
		if got := model.activeTabID(); got != tt.tab {
			t.Fatalf("shortcut %s active tab = %q, want %q", tt.key, got, tt.tab)
		}
		if !strings.Contains(model.View().Content, tt.want) {
			t.Fatalf("shortcut %s did not render %q:\n%s", tt.key, tt.want, model.View().Content)
		}
	}
}

func TestSevenWorkspaceCycleOrder(t *testing.T) {
	t.Parallel()

	model := workspaceContractModel(t, "")
	want := []string{"chat", "runners", "benchmark", "install", "setup", "wizard", "dashboard"}
	for _, tab := range want {
		model.chatWorkspace.state.inputFocused = false
		next, cmd := model.Update(specialKey(tea.KeyTab))
		if cmd != nil {
			t.Fatalf("tab returned command")
		}
		model = next.(Model)
		if got := model.activeTabID(); got != tab {
			t.Fatalf("cycled tab = %q, want %q", got, tab)
		}
	}
}

func TestLegacyStoredRunnerTabMigratesToRunnersWorkspace(t *testing.T) {
	t.Parallel()

	model := workspaceContractModel(t, "runner:LM-E-1")
	if got := model.activeTabID(); got != "runners" {
		t.Fatalf("legacy runner tab migrated to %q, want runners", got)
	}
	if model.runnersWorkspace.selectedRunnerID != "LM-E-1" {
		t.Fatalf("selected runner = %q, want LM-E-1", model.runnersWorkspace.selectedRunnerID)
	}
	if got := store.SelectActiveTab(model.store.State()); got != "runners" {
		t.Fatalf("stored tab = %q, want runners", got)
	}
}

func TestLegacyStaleStoredTabsFallBackToDashboard(t *testing.T) {
	t.Parallel()

	for _, legacy := range []string{"models", "settings", "unknown"} {
		model := workspaceContractModel(t, legacy)
		if got := model.activeTabID(); got != "dashboard" {
			t.Fatalf("legacy tab %q migrated to %q, want dashboard", legacy, got)
		}
		if strings.TrimSpace(model.View().Content) == "" {
			t.Fatalf("legacy tab %q rendered blank view", legacy)
		}
	}
}

func TestRunnerMessagesReturnToRunnersWorkspaceSelection(t *testing.T) {
	t.Parallel()

	runner := testRunner("LM-E-1", "llamacpp", "embedding", "running")
	model := workspaceContractModelWithRunners(t, "", []control.RunnerSnapshot{runner})
	model.setActiveTab("wizard")

	next, _ := model.Update(runnerCreateMsg{runner: runner})
	model = next.(Model)
	if got := model.activeTabID(); got != "runners" {
		t.Fatalf("runner create active tab = %q, want runners", got)
	}
	if model.runnersWorkspace.selectedRunnerID != runner.ID {
		t.Fatalf("runner create selection = %q, want %q", model.runnersWorkspace.selectedRunnerID, runner.ID)
	}
	assertSevenWorkspaceTabsOnly(t, model)

	model.setActiveTab("wizard")
	next, _ = model.Update(runnerUpdateMsg{runner: runner})
	model = next.(Model)
	if got := model.activeTabID(); got != "runners" {
		t.Fatalf("runner update active tab = %q, want runners", got)
	}
	if model.runnersWorkspace.selectedRunnerID != runner.ID {
		t.Fatalf("runner update selection = %q, want %q", model.runnersWorkspace.selectedRunnerID, runner.ID)
	}
	assertSevenWorkspaceTabsOnly(t, model)
}

func assertSevenWorkspaceTabsOnly(t *testing.T, model Model) {
	t.Helper()
	gotTabs := model.tabs()
	want := []string{"dashboard", "chat", "runners", "benchmark", "wizard", "setup", "install"}
	if len(gotTabs) != len(want) {
		t.Fatalf("tabs length = %d, want %d: %#v", len(gotTabs), len(want), gotTabs)
	}
	for index, tab := range gotTabs {
		if tab.id != want[index] {
			t.Fatalf("tab[%d] = %q, want %q in %#v", index, tab.id, want[index], gotTabs)
		}
	}
}

func workspaceContractModel(t *testing.T, activeTab string) Model {
	t.Helper()
	return workspaceContractModelWithRunners(t, activeTab, []control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-E-1", "llamacpp", "embedding", "running"),
	})
}

func workspaceContractModelWithRunners(t *testing.T, activeTab string, runners []control.RunnerSnapshot) Model {
	t.Helper()
	state := store.AppState{Settings: store.EffectiveSettings(store.AppState{})}
	if activeTab != "" {
		state.UI.ActiveTab = activeTab
		state.Settings.UI.ActiveTab = activeTab
	}
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(runners),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		CommandBus:       store.NewCommandBus(state),
	})
	model.width = 140
	model.height = 34
	return model
}
