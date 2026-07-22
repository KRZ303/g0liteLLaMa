package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeinstaller"
)

func TestInstallAndSetupOwnSeparateControls(t *testing.T) {
	t.Parallel()
	model := NewModel(ModelOptions{
		RuntimeInstaller: &fakeSetupRuntimeInstaller{candidates: []runtimeinstaller.Candidate{{
			Key: "runtime-a", Label: "runtime A", Installed: true,
		}}},
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ApplicationHome: platform.ApplicationHome{
			Path: "/home/user/.g0liteLLaMa", DefaultPath: "/home/user/.g0liteLLaMa", AppPath: "/app/repo", AdjacentPath: "/app/.g0liteLLaMa", ModelPath: "/models", Source: "default",
		},
	})
	model.width = 140
	model.height = 80
	model.setActiveTab("install")
	install := ansi.Strip(model.View().Content)
	for _, expected := range []string{"Application Home", "Model Folder", "Next to repo", "Runtimes", "Models", "Update"} {
		if !strings.Contains(install, expected) {
			t.Fatalf("Install missing %q:\n%s", expected, install)
		}
	}
	for _, action := range []string{"install-home", "install-app", "install-next", "install-custom", "install-model-home", "install-model-app", "install-model-next", "install-model-custom", "setup-runtime-install", "setup-source-edit"} {
		assertPageHit(t, model.installPage().Hits(), action)
	}

	model.setActiveTab("setup")
	setup := ansi.Strip(model.View().Content)
	if !strings.Contains(setup, "Backend Setup") || strings.Contains(setup, "\n│ Runtimes") || strings.Contains(setup, "\n│ Models") {
		t.Fatalf("Setup did not keep install controls separate:\n%s", setup)
	}
}

func TestInstallHomeChoicesSaveFutureDefault(t *testing.T) {
	t.Parallel()
	var saved string
	var savedModel string
	model := NewModel(ModelOptions{
		ApplicationHome: platform.ApplicationHome{
			Path: "/override", DefaultPath: "/home/user/.g0liteLLaMa", AppPath: "/app/repo", AdjacentPath: "/app/.g0liteLLaMa", ModelPath: "/models", Source: "environment",
		},
		SaveApplicationHome: func(path string) (string, error) {
			saved = filepath.Clean(path)
			return saved, nil
		},
		SaveModelPath: func(path string) (string, error) {
			savedModel = filepath.Clean(path)
			return savedModel, nil
		},
	})
	model.setActiveTab("install")

	next, _, handled := model.updateInstallKey(textKey("h"))
	if !handled || saved != filepath.Clean(model.applicationHome.DefaultPath) {
		t.Fatalf("Home choice handled=%v saved=%q", handled, saved)
	}
	model = next
	if model.setupWorkspace.setupPendingHome != saved || !strings.Contains(model.notice, "remove override") {
		t.Fatalf("pending home=%q notice=%q", model.setupWorkspace.setupPendingHome, model.notice)
	}

	model, _, handled = model.updateInstallKey(textKey("u"))
	if !handled || model.setupWorkspace.setupEdit == nil || model.setupWorkspace.setupEdit.value != model.applicationHome.Path {
		t.Fatalf("custom editor was not prefilled: %#v", model.setupWorkspace.setupEdit)
	}
	model.setupWorkspace.setupEdit.value = "custom/home"
	nextModel, _ := model.updateSetupEditKey(specialKey(tea.KeyEnter))
	model = nextModel.(Model)
	if saved != filepath.Clean("custom/home") || !strings.Contains(model.notice, "restart") {
		t.Fatalf("custom saved=%q notice=%q", saved, model.notice)
	}

	model, _, handled = model.updateInstallKey(textKey("N"))
	if !handled || savedModel != filepath.Join(model.applicationHome.AdjacentPath, "models") {
		t.Fatalf("model next-to-repo handled=%v saved=%q", handled, savedModel)
	}
	model, _, handled = model.updateInstallKey(textKey("U"))
	if !handled || model.setupWorkspace.setupEdit == nil || model.setupWorkspace.setupEdit.field != "modelPath" || model.setupWorkspace.setupEdit.value != "/models" {
		t.Fatalf("model custom editor was not prefilled: %#v", model.setupWorkspace.setupEdit)
	}
	model.setupWorkspace.setupEdit.value = "/custom/models"
	model = model.commitSetupEdit()
	if savedModel != "/custom/models" || model.setupWorkspace.setupPendingModel != savedModel {
		t.Fatalf("custom model saved=%q pending=%q", savedModel, model.setupWorkspace.setupPendingModel)
	}
}

func TestInstallCustomPathUsesPopupWithMouseControls(t *testing.T) {
	t.Parallel()
	var saved string
	model := NewModel(ModelOptions{
		ManagedScreen: true,
		ApplicationHome: platform.ApplicationHome{
			Path: "/home", DefaultPath: "/home", AppPath: "/repo", AdjacentPath: "/.g0liteLLaMa", ModelPath: "/models",
		},
		SaveModelPath: func(path string) (string, error) {
			saved = path
			return path, nil
		},
	})
	model.width = 100
	model.height = 30
	model.setActiveTab("install")
	model = model.openModelPathEdit()
	view := ansi.Strip(model.View().Content)
	if !strings.Contains(view, "Custom model folder") || !strings.Contains(view, "> /models_") {
		t.Fatalf("custom model popup missing:\n%s", view)
	}
	model.setupWorkspace.setupEdit.value = "/new/models"
	saveHit, ok := actionHit(model.buttonHitRegistry(), "setup-edit-save")
	if !ok {
		t.Fatalf("popup save hit missing: %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(saveHit.start, saveHit.row))
	if cmd != nil {
		t.Fatalf("popup save returned command")
	}
	model = next.(Model)
	if saved != "/new/models" || model.setupWorkspace.setupEdit != nil {
		t.Fatalf("popup saved=%q edit=%#v", saved, model.setupWorkspace.setupEdit)
	}
}
