package tui

import (
	"strings"
	"testing"

	"g0litellama/internal/control"
)

func TestWizardEmbeddingCommandUsesOpenAICompatiblePooling(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{})
	command := strings.Join(model.wizardCommandArgv(control.RunnerSpec{
		Runtime: "llamacpp", Role: "embedding", ModelPath: "/models/embed.gguf", ModelID: "embed",
		Host: "127.0.0.1", Port: 9483,
	}), " ")
	if !strings.Contains(command, "--embedding --pooling last") {
		t.Fatalf("embedding command = %q, want --embedding --pooling last", command)
	}
}

func TestWizardPageOwnsPrimaryHits(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.setActiveTab("wizard")
	model.width = 140
	model.height = 36

	page := model.wizardPageForView(model.viewContent())
	if !wizardPageContainsText(page.View(), "Launch Wizard") {
		t.Fatalf("wizard page missing title:\n%s", page.View())
	}
	for _, action := range []string{
		"wizard-runtime-open",
		"wizard-role-open",
		"wizard-model-open",
		"wizard-backend",
		"wizard-advanced-toggle",
		"wizard-start",
	} {
		if _, ok := wizardPageActionHit(page.Hits(), action); !ok {
			t.Fatalf("missing %s in %#v\n%s", action, page.Hits(), page.View())
		}
	}
	for _, action := range []string{"wizard-option", "wizard-command-edit"} {
		if _, ok := wizardPageActionHit(page.Hits(), action); ok {
			t.Fatalf("default wizard page should hide %s in %#v\n%s", action, page.Hits(), page.View())
		}
	}

	model.launchWorkspace.state.advancedOpen = true
	page = model.wizardPageForView(model.viewContent())
	for _, action := range []string{"wizard-option", "wizard-command-edit"} {
		if _, ok := wizardPageActionHit(page.Hits(), action); !ok {
			t.Fatalf("advanced wizard page missing %s in %#v\n%s", action, page.Hits(), page.View())
		}
	}
}

func TestWizardPageOwnsDropdownModalCommandAndContextHits(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.setActiveTab("wizard")
	model.width = 140
	model.height = 36
	model.launchWorkspace.state.advancedOpen = true

	model.launchWorkspace.state.dropdown = "runtime"
	page := model.wizardPageForView(model.viewContent())
	if _, ok := wizardPageActionHit(page.Hits(), "wizard-dropdown-runtime"); !ok {
		t.Fatalf("missing dropdown hit in %#v\n%s", page.Hits(), page.View())
	}

	option := model.visibleWizardCLIOptions()[0]
	model.launchWorkspace.state.dropdown = ""
	model.openOptionModalAt(option, 8, 8)
	page = model.wizardPageForView(model.viewContent())
	for _, action := range []string{"modal-save", "modal-clear", "modal-close"} {
		if _, ok := wizardPageActionHit(page.Hits(), action); !ok {
			t.Fatalf("missing %s in %#v\n%s", action, page.Hits(), page.View())
		}
	}

	model.launchWorkspace.state.optionModal = nil
	model.openWizardCommandEdit()
	page = model.wizardPageForView(model.viewContent())
	for _, action := range []string{"wizard-command-save", "wizard-command-close"} {
		if _, ok := wizardPageActionHit(page.Hits(), action); !ok {
			t.Fatalf("missing %s in %#v\n%s", action, page.Hits(), page.View())
		}
	}

	model.launchWorkspace.state.commandEdit = nil
	x, y := renderedTextPosition(t, model.View().Content, option.Description)
	next, cmd := model.Update(rightClick(x, y))
	if cmd != nil {
		t.Fatalf("right-click returned command")
	}
	model = next.(Model)
	page = model.wizardPageForView(model.viewContent())
	for _, action := range []string{"ctx-reset-option", "ctx-inspect-argv", "ctx-close"} {
		if _, ok := wizardPageActionHit(page.Hits(), action); !ok {
			t.Fatalf("missing %s in %#v\n%s", action, page.Hits(), page.View())
		}
	}
}
