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
		{ID: "litert-main", Runtime: "litert", Role: "main", State: "running", Launch: true},
		{ID: "llama-main", Runtime: "llamacpp", Role: "main", State: "running", Launch: true},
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
		{ID: "litert-main", Runtime: "litert", Role: "main", State: "running", Launch: true},
		{ID: "llama-main", Runtime: "llamacpp", Role: "main", State: "running", Launch: true},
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
		{ID: "litert-main", Runtime: "litert", Role: "main", State: "running", Launch: true},
		{ID: "llama-main", Runtime: "llamacpp", Role: "main", State: "running", Launch: true},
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

func TestLegacyChatRequiresExplicitEligibleMainRunner(t *testing.T) {
	core := newFakeCore(t)
	core.runners = []apidata.RunnerSnapshot{
		{ID: "embed", Role: "embedding", Runtime: "llamacpp", State: "running", Launch: true},
		{ID: "blocked", Role: "main", Runtime: "llamacpp", State: "running", Launch: true, Capabilities: map[string]string{"chat": "false"}},
		{ID: "external", Role: "main", Runtime: "llamacpp", State: "running"},
		{ID: "main", Role: "main", Runtime: "llamacpp", State: "running", Launch: true},
	}
	session := core.newChatSession("Legacy", false)
	session["targetRole"] = "embedding"
	session["runnerId"] = "embed"
	session["draft"] = "keep draft"
	session["messages"] = []map[string]string{{"role": "user", "content": "keep history", "status": "final"}}
	model := sized(t, newTestModel(t, core))
	model = refreshModel(t, model)
	model.chatWorkspace.state.draft = "new local draft"
	if _, ok := model.selectedChatRunner(); ok {
		t.Fatal("legacy embedding target selected a Chat runner")
	}
	model.chatWorkspace.state.settingsDropdown = "runner"
	options := model.chatDropdownOptions()
	if len(options) != 1 || options[0].value != "runner:main" {
		t.Fatalf("Chat choices = %#v, want the eligible main runner only", options)
	}
	if !strings.Contains(model.chatStatusLine(), "legacy embedding; choose a main runner") {
		t.Fatal("legacy recovery is not visible")
	}
	session["messages"] = append(session["messages"].([]map[string]string), map[string]string{"role": "assistant", "content": "remote update", "status": "final"})
	model.applyChatDropdownOption("runner:main")
	model = settleAsync(t, model)
	if model.chatWorkspace.state.targetRole != "main" || model.chatWorkspace.state.runnerID != "main" || model.chatWorkspace.state.draft != "new local draft" || len(model.chatWorkspace.state.messages) != 1 {
		t.Fatalf("recovered session lost state: role=%q runner=%q draft=%q messages=%d", model.chatWorkspace.state.targetRole, model.chatWorkspace.state.runnerID, model.chatWorkspace.state.draft, len(model.chatWorkspace.state.messages))
	}
	body := core.lastBody("PATCH /g0litellama/v1/chat/sessions/" + model.activeChatSessionID())
	if !strings.Contains(body, `"targetRole":"main"`) || !strings.Contains(body, `"runnerId":"main"`) {
		t.Fatalf("recovery PATCH = %s", body)
	}
	if strings.Contains(body, `"messages"`) || !strings.Contains(body, `"draft":"new local draft"`) {
		t.Fatalf("recovery PATCH overwrote concurrent content: %s", body)
	}
	if got := session["messages"].([]map[string]string); len(got) != 2 || got[1]["content"] != "remote update" {
		t.Fatalf("concurrent server history was lost: %#v", got)
	}
	model = refreshModel(t, model)
	model.loadActiveChatSession()
	if model.chatWorkspace.state.draft != "new local draft" || len(model.chatWorkspace.state.messages) != 2 {
		t.Fatalf("reopened session lost draft or remote history: draft=%q messages=%d", model.chatWorkspace.state.draft, len(model.chatWorkspace.state.messages))
	}
}
