package tui

import (
	"strings"
	"testing"

	"g0litellama/tui/apidata"
)

func TestChatSettingsMatchSelectedRunnerRuntime(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.width = 120
	model.snapshot.Runners = []apidata.RunnerSnapshot{
		{ID: "litert-main", Runtime: "litert", Role: "main", State: "running"},
		{ID: "llama-main", Runtime: "llamacpp", Role: "main", State: "running"},
	}
	model.chatWorkspace.state.runnerID = "litert-main"
	model.chatWorkspace.state.reasoningEffort = "medium"

	litert := strings.Join(model.chatSettingsLines(), "\n")
	for _, label := range []string{"Reasoning Effort: medium", "Top K: default", "Seed: default", "Max Tokens: default"} {
		if !strings.Contains(litert, label) {
			t.Fatalf("LiteRT settings omitted %q:\n%s", label, litert)
		}
	}
	if strings.Contains(litert, "Thinking: ") {
		t.Fatalf("LiteRT settings exposed contradictory Thinking toggle:\n%s", litert)
	}

	model.chatWorkspace.state.settingsDropdown = "reasoning"
	options := model.chatDropdownOptions()
	want := []string{"default", "none", "minimal", "low", "medium", "high", "xhigh"}
	if len(options) != len(want) {
		t.Fatalf("reasoning options = %#v", options)
	}
	for index, label := range want {
		if options[index].label != label {
			t.Fatalf("reasoning option %d = %q, want %q", index, options[index].label, label)
		}
	}

	model.chatWorkspace.state.runnerID = "llama-main"
	llama := strings.Join(model.chatSettingsLines(), "\n")
	if !strings.Contains(llama, "Thinking: off") || strings.Contains(llama, "Reasoning Effort:") {
		t.Fatalf("llama.cpp settings changed runtime controls:\n%s", llama)
	}
}

func TestChatSettingsSlashCommandOpensRuntimeControl(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.snapshot.Runners = []apidata.RunnerSnapshot{
		{ID: "litert-main", Runtime: "litert", Role: "main", State: "running"},
		{ID: "llama-main", Runtime: "llamacpp", Role: "main", State: "running"},
	}

	for _, test := range []struct {
		runnerID string
		want     string
	}{
		{runnerID: "litert-main", want: "reasoning"},
		{runnerID: "llama-main", want: "thinking"},
	} {
		t.Run(test.runnerID, func(t *testing.T) {
			model.chatWorkspace.state.runnerID = test.runnerID
			model.chatWorkspace.state.settingsOpen = false
			model.chatWorkspace.state.settingsDropdown = ""

			next, _ := model.runChatCommand("/settings")
			if !next.chatWorkspace.state.settingsOpen || next.chatWorkspace.state.settingsDropdown != test.want {
				t.Fatalf("/settings opened = (%t, %q), want (true, %q)", next.chatWorkspace.state.settingsOpen, next.chatWorkspace.state.settingsDropdown, test.want)
			}
		})
	}
}

func TestChatSettingsRestoreAndClearPersistedLiteRTValues(t *testing.T) {
	topK, seed := 32, 0
	model := NewModel(ModelOptions{})
	model.applyChatSessionToWorkspace(chatSessionSnapshot{
		ID: "chat-1", TargetRole: "main", TopK: &topK, Seed: &seed,
		Thinking: true, ReasoningEffort: "low", ScrollPinned: true, AssistantIndex: -1,
	})
	if model.chatWorkspace.state.topK != "32" || model.chatWorkspace.state.seed != "0" || model.chatWorkspace.state.reasoningEffort != "low" {
		t.Fatalf("restored settings = topK %q seed %q effort %q", model.chatWorkspace.state.topK, model.chatWorkspace.state.seed, model.chatWorkspace.state.reasoningEffort)
	}

	model.chatWorkspace.state.topK = "default"
	model.chatWorkspace.state.seed = "default"
	model.chatWorkspace.state.reasoningEffort = ""
	patch := model.buildPatchBody()
	if patch["topK"] != nil || patch["seed"] != nil || patch["reasoningEffort"] != "" {
		t.Fatalf("default clear patch = %#v", patch)
	}
}

func TestChatRunnerSwitchClearsLiteRTReasoningWithoutRestoringIt(t *testing.T) {
	core := newFakeCore(t)
	core.runners = []apidata.RunnerSnapshot{
		{ID: "litert-main", Runtime: "litert", Role: "main", State: "running"},
		{ID: "llama-main", Runtime: "llamacpp", Role: "main", State: "running"},
	}
	session := core.newChatSession("Chat 1", true)
	session["runnerId"] = "litert-main"
	session["reasoningEffort"] = "high"
	model := sized(t, newTestModel(t, core))
	model = refreshModel(t, model)
	model.chatWorkspace.state.targetRole = "main"

	model.applyChatDropdownOption("runner:llama-main")
	if model.chatWorkspace.state.runnerID != "llama-main" || model.chatWorkspace.state.reasoningEffort != "" {
		t.Fatalf("llama.cpp selection = runner %q effort %q", model.chatWorkspace.state.runnerID, model.chatWorkspace.state.reasoningEffort)
	}

	model.applyChatDropdownOption("runner:litert-main")
	if model.chatWorkspace.state.runnerID != "litert-main" || model.chatWorkspace.state.reasoningEffort != "" {
		t.Fatalf("LiteRT reselection = runner %q effort %q", model.chatWorkspace.state.runnerID, model.chatWorkspace.state.reasoningEffort)
	}
}
