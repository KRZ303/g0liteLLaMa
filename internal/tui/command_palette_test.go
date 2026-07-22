package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
)

func TestCommandPaletteOpensFromPrimaryWorkspacesAndEscCloses(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 36

	for _, tabID := range []string{"dashboard", "chat", "runners", "benchmark", "wizard", "setup"} {
		model.setActiveTab(tabID)
		next, cmd := model.Update(specialKeyWithMod('k', tea.ModCtrl))
		if cmd != nil {
			t.Fatalf("ctrl+k from %s returned command", tabID)
		}
		model = next.(Model)
		if got := model.activeTabID(); got != tabID {
			t.Fatalf("ctrl+k changed active tab from %s to %s", tabID, got)
		}
		if view := ansi.Strip(model.View().Content); !strings.Contains(view, "Command Palette") || !strings.Contains(view, "Open Chat") {
			t.Fatalf("palette missing from %s:\n%s", tabID, view)
		}
		next, cmd = model.Update(specialKey(tea.KeyEsc))
		if cmd != nil {
			t.Fatalf("esc from palette returned command")
		}
		model = next.(Model)
		if strings.Contains(ansi.Strip(model.View().Content), "Command Palette") {
			t.Fatalf("esc did not close palette:\n%s", ansi.Strip(model.View().Content))
		}
	}
}

func TestCommandPaletteFiltersSelectsAndDispatchesRunnerAction(t *testing.T) {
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
	model.selectOverviewRunner("LM-E-1")

	next, _ := model.Update(specialKeyWithMod('k', tea.ModCtrl))
	model = next.(Model)
	next, _ = model.Update(textKey("stop"))
	model = next.(Model)
	view := ansi.Strip(model.View().Content)
	if !strings.Contains(view, "Filter: stop") || !strings.Contains(view, "> Stop selected runner") || strings.Contains(view, "Start selected runner") {
		t.Fatalf("filtered palette wrong:\n%s", view)
	}

	next, cmd := model.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("stop command returned nil command")
	}
	model = next.(Model)
	afterAction, _ := model.Update(cmd())
	model = afterAction.(Model)
	if got := controller.calls[len(controller.calls)-1]; got != "stop:LM-E-1" {
		t.Fatalf("runner command call = %q", got)
	}
}

func TestCommandPaletteArrowSelectionExecutesWorkspaceSwitch(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 36

	next, _ := model.Update(specialKeyWithMod('k', tea.ModCtrl))
	model = next.(Model)
	for range 4 {
		next, _ = model.Update(specialKey(tea.KeyDown))
		model = next.(Model)
	}
	if view := ansi.Strip(model.View().Content); !strings.Contains(view, "> Open Chat") {
		t.Fatalf("down did not select Open Chat:\n%s", view)
	}
	next, cmd := model.Update(specialKey(tea.KeyEnter))
	if cmd != nil {
		t.Fatalf("workspace command returned command")
	}
	model = next.(Model)
	if got := model.activeTabID(); got != "chat" {
		t.Fatalf("workspace command active tab = %q, want chat", got)
	}
}

func TestCommandPaletteDispatchesSetupAndChatCommands(t *testing.T) {
	t.Parallel()

	backendConfig := filepath.Join(t.TempDir(), "backends.json")
	model := NewModel(ModelOptions{
		RunnerController:  newFakeRunnerController(nil),
		BackendProber:     &fakeTUIBackendProber{path: backendConfig},
		Logs:              newTUILogSource(8),
		Catalog:           catalog.NewDefault(t.TempDir()),
		BackendConfigPath: backendConfig,
		BackendReadiness:  testReadinessReport(),
		HardwareInventory: defaultHardwareInventory(),
	})
	model.width = 140
	model.height = 36

	next, _ := model.Update(specialKeyWithMod('k', tea.ModCtrl))
	model = next.(Model)
	next, _ = model.Update(textKey("download required"))
	model = next.(Model)
	next, cmd := model.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("download required command returned nil command")
	}
	model = next.(Model)
	if strings.Contains(ansi.Strip(model.View().Content), "Command Palette") {
		t.Fatalf("palette stayed open after command:\n%s", ansi.Strip(model.View().Content))
	}
	if task, ok := model.taskByStatePath(modelDownloadStatePath("gemma4-litert")); !ok || task.Status == "" {
		t.Fatalf("download command did not create model task: %#v ok=%v", task, ok)
	}

	next, _ = model.Update(specialKeyWithMod('k', tea.ModCtrl))
	model = next.(Model)
	next, _ = model.Update(textKey("backend"))
	model = next.(Model)
	next, cmd = model.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("backend probe command returned nil command")
	}
	model = next.(Model)
	if task, ok := model.taskByStatePath(backendProbeStatePath()); !ok || task.Status == "" {
		t.Fatalf("probe command did not create backend task: %#v ok=%v", task, ok)
	}

	firstID := model.activeChatSessionID()
	next, _ = model.Update(specialKeyWithMod('k', tea.ModCtrl))
	model = next.(Model)
	next, _ = model.Update(textKey("new chat"))
	model = next.(Model)
	next, cmd = model.Update(specialKey(tea.KeyEnter))
	if cmd != nil {
		t.Fatalf("new chat command returned command")
	}
	model = next.(Model)
	if got := model.activeTabID(); got != "chat" {
		t.Fatalf("new chat did not switch to chat: %s", got)
	}
	if secondID := model.activeChatSessionID(); secondID == "" || secondID == firstID {
		t.Fatalf("new chat session id = %q first=%q", secondID, firstID)
	}
}

func TestCommandPaletteHidesUnavailableCommands(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 36

	next, _ := model.Update(specialKeyWithMod('k', tea.ModCtrl))
	model = next.(Model)
	view := ansi.Strip(model.View().Content)
	for _, hidden := range []string{"Start selected runner", "Stop selected runner", "Restart selected runner", "Download required models", "Run backend probes"} {
		if strings.Contains(view, hidden) {
			t.Fatalf("unavailable command %q should be hidden:\n%s", hidden, view)
		}
	}
	if !strings.Contains(view, "Create runner") || !strings.Contains(view, "New chat") || !strings.Contains(view, "Quit") {
		t.Fatalf("base commands missing:\n%s", view)
	}
}
