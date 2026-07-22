package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/store"
)

func TestWizardOptionPagingClampsAtEndpoints(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.launchWorkspace.state.runtime = "llamacpp"
	model.launchWorkspace.state.backend = "cpu"
	if model.wizardCLIOptionPageCount() < 2 {
		t.Fatal("test needs multiple CLI option pages")
	}

	model.pageWizardOptions(-1)
	if got := model.currentWizardOptionPage(); got != 0 {
		t.Fatalf("previous from first page = %d, want 0", got)
	}
	model.launchWorkspace.state.optionPage = model.wizardCLIOptionPageCount() - 1
	model.pageWizardOptions(1)
	if got, want := model.currentWizardOptionPage(), model.wizardCLIOptionPageCount()-1; got != want {
		t.Fatalf("next from last page = %d, want %d", got, want)
	}
	model.launchWorkspace.state.advancedOpen = true
	model.launchWorkspace.state.optionPage = 0
	model.width = 180
	model.height = 48
	model.setActiveTab("wizard")
	lines := ansi.Strip(strings.Join(model.wizardCLIOptionLines(), "\n"))
	if !strings.Contains(lines, "Previous page") || !strings.Contains(lines, "Next page") {
		t.Fatalf("paging controls missing: %s", lines)
	}
	firstActions := map[string]bool{}
	for _, hit := range model.wizardCLIOptionHits() {
		firstActions[hit.action] = true
	}
	if firstActions["wizard-options-prev"] || !firstActions["wizard-options-next"] {
		t.Fatalf("first-page hit actions = %#v", firstActions)
	}
	model.launchWorkspace.state.optionPage = model.wizardCLIOptionPageCount() - 1
	lastActions := map[string]bool{}
	for _, hit := range model.wizardCLIOptionHits() {
		lastActions[hit.action] = true
	}
	if !lastActions["wizard-options-prev"] || lastActions["wizard-options-next"] {
		t.Fatalf("last-page hit actions = %#v", lastActions)
	}
}

func TestWizardProfilesRestoreAndResetPerDevice(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.launchWorkspace.state.runtime = "llamacpp"
	model.launchWorkspace.state.backend = "openvino"
	model.llamaRuntimeVariants = []llamaRuntimeVariant{{
		Name:    "llama-openvino",
		Backend: "openvino",
		Devices: []llamaDevice{{ID: "GPU.0", Target: "GPU.0"}, {ID: "GPU.1", Target: "GPU.1"}},
	}}
	model.models = []catalog.Entry{
		{ID: "main-model", Runtime: "llamacpp", Role: "main", State: catalog.StatePresent},
		{ID: "embed-model", Runtime: "llamacpp", Role: "embedding", State: catalog.StatePresent},
	}
	first := store.WizardState{Runtime: "llamacpp", Backend: "openvino", Device: "GPU.0", Role: "main", ModelID: "main-model", OffloadMode: "offload-all", OptionOverrides: map[string]string{"threads": "4"}}
	second := store.WizardState{Runtime: "llamacpp", Backend: "openvino", Device: "GPU.1", Role: "embedding", ModelID: "embed-model", OptionOverrides: map[string]string{"threads": "8"}}
	model.wizardProfiles = []store.WizardState{first, second}
	model.applyWizardProfile(first)

	model.setWizardGPUSelection(1)
	if model.launchWorkspace.state.role != "embedding" || model.launchWorkspace.state.optionOverrides["threads"] != "8" {
		t.Fatalf("second device profile not restored: %#v", model.wizardProfile())
	}
	model.resetWizardProfile()
	if model.launchWorkspace.state.role != "main" || len(model.launchWorkspace.state.optionOverrides) != 0 {
		t.Fatalf("reset profile retained settings: %#v", model.wizardProfile())
	}
	if _, ok := model.wizardProfileFor("llamacpp", "openvino", "GPU.0"); !ok {
		t.Fatal("reset removed sibling device profile")
	}
}

func TestPasteRoutesToFocusedEditors(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.runnersWorkspace.edit = &runnerEdit{numeric: true}
	next, _ := model.Update(tea.PasteMsg{Content: "12x\n3"})
	model = next.(Model)
	if got := model.runnersWorkspace.edit.value; got != "123" {
		t.Fatalf("numeric runner paste = %q, want 123", got)
	}

	model.runnersWorkspace.edit = nil
	model.setupWorkspace.setupEdit = &setupEdit{}
	next, _ = model.Update(tea.PasteMsg{Content: "llama\n--flag"})
	model = next.(Model)
	if got := model.setupWorkspace.setupEdit.value; got != "llama --flag" {
		t.Fatalf("single-line paste = %q", got)
	}

	model.setupWorkspace.setupEdit = nil
	commandField := NewTextAreaField(80, 4)
	commandField.Focus()
	model.launchWorkspace.state.commandEdit = &wizardCommandEdit{input: commandField}
	next, _ = model.Update(tea.PasteMsg{Content: "llama-server\n--verbose"})
	model = next.(Model)
	if got := model.launchWorkspace.state.commandEdit.input.Value(); got != "llama-server\n--verbose" {
		t.Fatalf("command editor paste = %q", got)
	}

	model.launchWorkspace.state.commandEdit = nil
	model.setActiveTab("chat")
	model.chatWorkspace.state.inputFocused = true
	next, _ = model.Update(tea.PasteMsg{Content: "first\nsecond"})
	model = next.(Model)
	if got := model.chatWorkspace.state.draft; got != "first\nsecond" {
		t.Fatalf("multiline chat paste = %q", got)
	}

	model.chatWorkspace.state.inputFocused = false
	next, _ = model.Update(tea.PasteMsg{Content: "ignored"})
	if got := next.(Model).chatWorkspace.state.draft; got != "first\nsecond" {
		t.Fatalf("unfocused paste changed draft: %q", got)
	}
}

func TestSetupBackendRowsShowDetectedDevices(t *testing.T) {
	inventory := hardware.Inventory{
		CPU:          hardware.CPUInfo{Model: "Intel Core Ultra"},
		GPUs:         []hardware.GPU{{ID: "GPU.0", Name: "Arc 140V"}},
		Accelerators: []hardware.Accelerator{{ID: "NPU.0", State: backendreadiness.StateAvailable, Source: "neural"}},
	}
	model := NewModel(ModelOptions{
		HardwareInventory: inventory,
		BackendReadiness:  backendreadiness.Evaluate(inventory, runtimeconfig.Status{}),
	})
	model.llamaRuntimeVariants = []llamaRuntimeVariant{{
		Name: "llama-openvino", Backend: "openvino",
		Devices: []llamaDevice{{ID: "GPU.0", Description: "Intel Arc"}, {ID: "GPU.0", Description: "Intel Arc"}},
	}}
	lines := strings.Join(model.setupBackendLines(), "\n")
	for _, expected := range []string{"Intel Core Ultra", "GPU.0 Arc 140V", "NPU.0", "Intel Arc"} {
		if !strings.Contains(lines, expected) {
			t.Fatalf("device %q missing from setup rows:\n%s", expected, lines)
		}
	}
}
