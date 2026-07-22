package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func TestSelectedChatRunnerDefaultsIndependentOfActiveMainRoute(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "running"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	runner, ok := model.selectedChatRunner()
	if !ok {
		t.Fatalf("selected chat runner missing")
	}
	if runner.ID != "LR-M-1" {
		t.Fatalf("selected chat runner = %q, want stable first runner LR-M-1", runner.ID)
	}
}

func TestBuildChatCompletionRequestOwnsPayloadShape(t *testing.T) {
	t.Parallel()

	temperature := 0.7
	topP := 0.9
	maxTokens := 1024
	got := buildChatCompletionRequest(
		"model-a",
		" system ",
		[]chatMessage{
			{role: "user", content: " hi "},
			{role: "error", content: "ignore"},
			{role: "assistant", content: " hello "},
		},
		"fallback prompt",
		true,
		false,
		true,
		chatGenerationSettings{Temperature: &temperature, TopP: &topP, MaxTokens: &maxTokens},
	)

	if got.Model != "model-a" || !got.Stream || got.Thinking {
		t.Fatalf("request header fields = model %q stream %v thinking %v", got.Model, got.Stream, got.Thinking)
	}
	if got.Temperature == nil || *got.Temperature != temperature || got.TopP == nil || *got.TopP != topP || got.MaxTokens == nil || *got.MaxTokens != maxTokens {
		t.Fatalf("generation settings = temp %#v top_p %#v max %#v", got.Temperature, got.TopP, got.MaxTokens)
	}
	if got.ChatTemplateKwargs == nil || got.ChatTemplateKwargs.EnableThinking {
		t.Fatalf("chat_template_kwargs = %#v, want enable_thinking false", got.ChatTemplateKwargs)
	}
	wantMessages := []chatAPIItem{
		{Role: "system", Content: "system"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
	}
	if !reflect.DeepEqual(got.Messages, wantMessages) {
		t.Fatalf("messages = %#v, want %#v", got.Messages, wantMessages)
	}
}

func TestLlamaCppChatTemplateThinkingControlIncludesGemma(t *testing.T) {
	t.Parallel()

	for _, modelID := range []string{"Qwen3.5-0.8B", "gemma-4-E2B-it"} {
		runner := control.RunnerSnapshot{Runtime: "llamacpp", ModelID: modelID}
		if !llamaCppChatTemplateThinkingControl(runner) {
			t.Fatalf("llama.cpp model %q did not enable per-request thinking control", modelID)
		}
	}
	if llamaCppChatTemplateThinkingControl(control.RunnerSnapshot{Runtime: "litert", ModelID: "gemma-4-E2B-it"}) {
		t.Fatal("LiteRT runner enabled llama.cpp chat-template control")
	}
}

func TestCreateChatSessionSurfacesDispatchFailure(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("snapshot failed")
	initial := store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {
					ID:             "chat-1",
					Label:          "Chat 1",
					Source:         store.SourceTUI,
					Status:         "idle",
					ScrollPinned:   true,
					AssistantIndex: -1,
				},
			},
		},
	}
	bus := store.NewCommandBus(initial, store.WithSnapshotStore(failingModelSnapshotStore{err: wantErr}), store.WithSnapshotInterval(1))
	model := NewModel(ModelOptions{CommandBus: bus})
	model.notice = ""

	model.createChatSession()

	if got := strings.TrimSpace(model.notice); !strings.Contains(got, "chat session") || !strings.Contains(got, wantErr.Error()) {
		t.Fatalf("notice = %q, want chat session dispatch failure with %q", got, wantErr)
	}
	if got := model.activeChatSessionID(); got != "chat-1" {
		t.Fatalf("active session = %q, want chat-1 after rejected dispatch", got)
	}
	if got := len(model.store.State().Chat.Sessions); got != 1 {
		t.Fatalf("session count = %d, want 1 after rejected dispatch", got)
	}
}

func TestChatsAppOwnsSessionTabs(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	for _, label := range []string{"Research", "Draft"} {
		_, err := model.store.Dispatch(model.ctx, store.ActionEnvelope{
			Type:    store.ActionTypeNewChatSession,
			Source:  store.SourceTUI,
			Payload: store.MustPayload(store.NewChatSessionPayload{Label: label}),
		})
		if err != nil {
			t.Fatalf("new chat session: %v", err)
		}
	}
	model.setActiveTab("dashboard")
	if strings.Contains(model.View().Content, "Research") || strings.Contains(model.View().Content, "Draft") {
		t.Fatalf("chat session tabs leaked into dashboard:\n%s", model.View().Content)
	}
	model.setActiveTab("chat")
	view := model.View().Content
	for _, expected := range []string{"Research", "Draft"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("chat app missing session tab %q:\n%s", expected, view)
		}
	}
}

func TestChatTabRendersClickableStreamingLayout(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	view := model.View().Content
	for _, expected := range []string{
		"/v1/chat/completions",
		"lr-m-1",
		"idle",
		"0 tok/s",
		"Settings",
		"+",
		"Ready. Input your prompt",
		">",
	} {
		if !strings.Contains(view, expected) {
			t.Fatalf("chat view missing %q:\n%s", expected, view)
		}
	}
	for _, removed := range []string{
		"Chat console",
		"Selected runner",
		"Transcript",
		"Scroll 0/0",
		"Prompt settings",
		"System prompt input",
		"@ toggles",
		"Close with ?",
		"+ New",
		"x Close",
		"Thinking: off",
		"Target: main",
		"System: empty",
		"Temperature: default",
		"Top P: default",
		"Max Tokens: default",
		"Stream: on",
	} {
		if strings.Contains(view, removed) {
			t.Fatalf("chat view should not contain %q:\n%s", removed, view)
		}
	}
	sessionLine := lineContaining(ansi.Strip(view), "Sessions:")
	if !strings.Contains(sessionLine, "+") || strings.Contains(sessionLine, "Close") {
		t.Fatalf("session row should contain tabs plus + only: %q\n%s", sessionLine, view)
	}
	model = clickButtonAction(t, model, "chat-settings", "")
	settingsView := model.View().Content
	for _, expected := range []string{"Thinking: off", "Stream: on", "Close"} {
		if !strings.Contains(settingsView, expected) {
			t.Fatalf("settings popup missing %q:\n%s", expected, settingsView)
		}
	}
}

func TestChatInputTreatsPrintableControlsAsText(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	for _, value := range []string{"?", "!", "@", "[", "]", "\\"} {
		next, cmd := model.Update(textKey(value))
		if cmd != nil {
			t.Fatalf("%q returned command", value)
		}
		model = next.(Model)
	}
	if model.chatWorkspace.state.draft != "?!@[]\\" {
		t.Fatalf("chat draft = %q, want punctuation text", model.chatWorkspace.state.draft)
	}
	if model.chatWorkspace.state.thinking || model.chatWorkspace.state.targetRole != "main" || model.chatWorkspace.state.systemEditing || model.chatWorkspace.state.settingsOpen {
		t.Fatalf("printable controls changed chat state: %#v", model)
	}
}

func TestChatInputTreatsDigitsAsComposerText(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	for _, value := range []string{"1", "2", "3", "a"} {
		next, cmd := model.Update(textKey(value))
		if cmd != nil {
			t.Fatalf("%q returned command", value)
		}
		model = next.(Model)
	}
	if model.chatWorkspace.state.draft != "123a" {
		t.Fatalf("chat draft = %q, want digits and printable input", model.chatWorkspace.state.draft)
	}
	if model.activeTabID() != "chat" {
		t.Fatalf("digit input changed tab to %q", model.activeTabID())
	}
}

func TestGlobalShortcutWorksWhenChatComposerNotFocused(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.inputFocused = false
	next, cmd := model.Update(textKey("1"))
	if cmd != nil {
		t.Fatalf("global shortcut returned command")
	}
	model = next.(Model)
	if model.activeTabID() != "install" {
		t.Fatalf("global shortcut active tab = %q, want install", model.activeTabID())
	}
}

func TestChatSessionTabCloseTargetClosesWithoutSelecting(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.createChatSession()
	sessions := sortedChatSessions(model.store.State().Chat.Sessions)
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions))
	}
	activeBefore := model.activeChatSessionID()
	target := sessions[0]
	if target.ID == activeBefore {
		target = sessions[1]
	}
	hit, ok := actionHit(model.buttonHitRegistry(), "chat-session-close")
	if !ok {
		t.Fatalf("chat session close hit missing in %#v\n%s", model.buttonHitRegistry(), model.View().Content)
	}
	if hit.payload != target.ID && hit.payload != activeBefore {
		t.Fatalf("close hit payload %q not one of current sessions", hit.payload)
	}
	next, cmd := model.Update(leftClick(hit.start, hit.row))
	if cmd != nil {
		t.Fatalf("close click returned command")
	}
	model = next.(Model)
	if _, ok := model.store.State().Chat.Sessions[hit.payload]; ok {
		t.Fatalf("closed session %q still present", hit.payload)
	}
	if hit.payload != activeBefore && model.activeChatSessionID() != activeBefore {
		t.Fatalf("closing inactive tab selected %q, want active %q", model.activeChatSessionID(), activeBefore)
	}
}

func TestChatClosingOnlySessionCreatesBlankNeighbor(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	only := model.activeChatSessionID()
	model.closeChatSession(only)
	state := model.store.State().Chat
	if len(state.Sessions) != 1 {
		t.Fatalf("sessions after close = %d, want blank replacement", len(state.Sessions))
	}
	if state.ActiveSessionID == "" || state.ActiveSessionID == only {
		t.Fatalf("active after close = %q, closed = %q", state.ActiveSessionID, only)
	}
	session := state.Sessions[state.ActiveSessionID]
	if session.Draft != "" || len(session.Messages) != 0 || session.Status != "idle" {
		t.Fatalf("replacement session not blank: %#v", session)
	}
}

func TestChatTabsHideProxyObservedSessions(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	_, _ = model.store.Dispatch(model.ctx, store.ActionEnvelope{
		ID:            "api-action-1",
		Type:          store.ActionTypeProxyRequestStart,
		Source:        store.SourceOpenAI,
		CorrelationID: "api-chat-1",
		Time:          time.Now(),
		Payload: store.MustPayload(store.ProxyRequestStartPayload{
			Method: "POST",
			Path:   "/v1/chat/completions",
			Role:   "main",
		}),
	})

	if got := len(model.store.State().Chat.Sessions); got != 2 {
		t.Fatalf("store sessions = %d, want local plus observed API session", got)
	}
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != 1 {
		t.Fatalf("local sessions = %d, want one TUI session", got)
	}
	view := ansi.Strip(model.View().Content)
	if strings.Contains(view, "Chat 2") || strings.Contains(view, "api-chat-1") {
		t.Fatalf("proxy session rendered as local tab:\n%s", view)
	}
}

func TestChatSessionCountStableAcrossRenderAndRequestLifecycle(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	want := len(localChatSessions(model.store.State().Chat.Sessions))
	for i := 0; i < 3; i++ {
		_ = model.View().Content
		next, cmd := model.Update(tea.WindowSizeMsg{Width: 140, Height: 34})
		if cmd != nil {
			t.Fatalf("window update returned command")
		}
		model = next.(Model)
		if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
			t.Fatalf("sessions after render/update %d = %d, want %d", i, got, want)
		}
	}
	model.setActiveTab("dashboard")
	model.setActiveTab("chat")
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
		t.Fatalf("sessions after app tab switch = %d, want %d", got, want)
	}

	model.chatWorkspace.state.draft = "hello"
	next, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned no command")
	}
	model = next
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
		t.Fatalf("sessions after send = %d, want %d", got, want)
	}

	nextModel, _ := model.Update(chatCompletionMsg{requestID: model.chatWorkspace.state.activeRequestID, sessionID: model.activeChatSessionID(), prompt: "hello", err: errors.New("boom")})
	model = nextModel.(Model)
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
		t.Fatalf("sessions after error = %d, want %d", got, want)
	}

	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "responding"
	model.chatWorkspace.state.assistantIndex = -1
	model.chatWorkspace.state.activeRequestID = 99
	next, _ = model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 99, sessionID: model.activeChatSessionID(), content: "partial"})
	model = next
	next, _ = model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 99, sessionID: model.activeChatSessionID(), done: true})
	model = next
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
		t.Fatalf("sessions after stream = %d, want %d", got, want)
	}

	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.activeRequestID = 100
	model.chatWorkspace.state.cancel = func() {}
	next, cmd = model.runChatCommand("/stop")
	if cmd != nil {
		t.Fatalf("stop returned command")
	}
	model = next
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
		t.Fatalf("sessions after cancel = %d, want %d", got, want)
	}

	model.applyChatDropdownOption("target:embedding")
	model.applyChatDropdownOption("runner:LM-E-1")
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != want {
		t.Fatalf("sessions after runner selection = %d, want %d", got, want)
	}
}

func TestChatExplicitNewAndCloseLastCreateOneSession(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	_, _ = model.store.Dispatch(model.ctx, store.ActionEnvelope{
		ID:            "api-action-1",
		Type:          store.ActionTypeProxyRequestStart,
		Source:        store.SourceOpenAI,
		CorrelationID: "api-chat-1",
		Time:          time.Now(),
		Payload: store.MustPayload(store.ProxyRequestStartPayload{
			Method: "POST",
			Path:   "/v1/chat/completions",
			Role:   "main",
		}),
	})
	initial := len(localChatSessions(model.store.State().Chat.Sessions))
	model.createChatSession()
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != initial+1 {
		t.Fatalf("sessions after explicit create = %d, want %d", got, initial+1)
	}
	if !strings.Contains(ansi.Strip(model.View().Content), "Chat 2") || strings.Contains(ansi.Strip(model.View().Content), "Chat 3") {
		t.Fatalf("visible tab labels should ignore hidden API sessions:\n%s", model.View().Content)
	}
	firstLocal := localChatSessions(model.store.State().Chat.Sessions)[0].ID
	model.closeChatSession(firstLocal)
	if active := model.activeChatSessionID(); active == "api-chat-1" || active == firstLocal {
		t.Fatalf("active after closing local session = %q, want remaining local session", active)
	}

	next, cmd := model.runChatCommand("/new")
	if cmd != nil {
		t.Fatalf("new command returned command")
	}
	model = next
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != initial+1 {
		t.Fatalf("sessions after /new = %d, want %d", got, initial+1)
	}

	for _, session := range localChatSessions(model.store.State().Chat.Sessions) {
		model.closeChatSession(session.ID)
	}
	if got := len(localChatSessions(model.store.State().Chat.Sessions)); got != 1 {
		t.Fatalf("sessions after closing all = %d, want one fallback", got)
	}
	if got := len(model.store.State().Chat.Sessions); got != 2 {
		t.Fatalf("store sessions after close-last fallback = %d, want API plus local fallback", got)
	}
}

func TestChatComposerSendAndAbortButtons(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	idleView := model.View().Content
	if !strings.Contains(ansi.Strip(idleView), ">") {
		t.Fatalf("idle composer missing > send control:\n%s", idleView)
	}
	model.chatWorkspace.state.draft = "hello - what is llama cpp"
	inputBox := ansi.Strip(model.chatInputBoxView())
	inputLine := ""
	for _, line := range strings.Split(inputBox, "\n") {
		if strings.Contains(line, model.chatWorkspace.state.draft) {
			inputLine = line
			break
		}
	}
	if !strings.Contains(inputLine, ">") {
		t.Fatalf("send control should stay on composer input row, got line %q in:\n%s", inputLine, inputBox)
	}
	model.chatWorkspace.state.draft = ""
	sendHit, ok := actionHit(model.buttonHitRegistry(), "chat-send")
	if !ok {
		t.Fatalf("send hit missing in %#v\n%s", model.buttonHitRegistry(), idleView)
	}
	next, cmd := model.Update(leftClick(sendHit.start, sendHit.row))
	if cmd != nil {
		t.Fatalf("empty send returned command")
	}
	model = next.(Model)
	if model.chatWorkspace.state.busy || len(model.chatWorkspace.state.messages) != 0 {
		t.Fatalf("empty send mutated chat: busy=%v messages=%#v", model.chatWorkspace.state.busy, model.chatWorkspace.state.messages)
	}

	model.chatWorkspace.state.busy = true
	cancelled := false
	model.chatWorkspace.state.cancel = func() { cancelled = true }
	model.chatWorkspace.state.assistantIndex = 0
	model.chatWorkspace.state.messages = []chatMessage{{role: "assistant", content: "partial"}}
	runningView := model.View().Content
	if !strings.Contains(ansi.Strip(runningView), "Cancel") {
		t.Fatalf("running composer missing Cancel abort control:\n%s", runningView)
	}
	abortHit, ok := actionHit(model.buttonHitRegistry(), "chat-abort")
	if !ok {
		t.Fatalf("abort hit missing in %#v\n%s", model.buttonHitRegistry(), runningView)
	}
	next, cmd = model.Update(leftClick(abortHit.start, abortHit.row))
	if cmd != nil {
		t.Fatalf("abort click returned command")
	}
	model = next.(Model)
	if !cancelled || model.chatWorkspace.state.busy || model.chatWorkspace.state.cancel != nil {
		t.Fatalf("abort state cancelled=%v busy=%v cancel=%v", cancelled, model.chatWorkspace.state.busy, model.chatWorkspace.state.cancel)
	}
	if got := model.chatWorkspace.state.messages[0].content; got != "partial" {
		t.Fatalf("partial assistant text = %q, want kept", got)
	}
}

func TestChatComposerButtonHitsIgnoreTranscriptTokens(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.messages = []chatMessage{{role: "assistant", content: "transcript [ > ] and [ X ]"}}

	idleView := model.View().Content
	sendRow := lastLineNumberContainingText(idleView, ">")
	if sendRow < 0 {
		t.Fatalf("idle send control row missing:\n%s", idleView)
	}
	sendHit, ok := actionHit(model.buttonHitRegistry(), "chat-send")
	if !ok {
		t.Fatalf("send hit missing:\n%s", idleView)
	}
	if sendHit.row != sendRow {
		t.Fatalf("send hit row = %d, want control row %d\n%s", sendHit.row, sendRow, idleView)
	}
	if abortHit, ok := actionHit(model.buttonHitRegistry(), "chat-abort"); ok {
		t.Fatalf("idle abort hit row = %d, want no abort hit\n%s", abortHit.row, idleView)
	}

	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.cancel = func() {}
	model.chatWorkspace.state.assistantIndex = 0
	runningView := model.View().Content
	abortRow := lastLineNumberContainingText(runningView, "Cancel")
	if abortRow < 0 {
		t.Fatalf("running abort control row missing:\n%s", runningView)
	}
	abortHit, ok := actionHit(model.buttonHitRegistry(), "chat-abort")
	if !ok {
		t.Fatalf("abort hit missing:\n%s", runningView)
	}
	if abortHit.row != abortRow {
		t.Fatalf("abort hit row = %d, want control row %d\n%s", abortHit.row, abortRow, runningView)
	}
}

func TestChatThinkingPanelStaysBounded(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 72
	model.height = 24
	model.chatWorkspace.state.showThinking = true
	model.chatWorkspace.state.thinkingText = strings.Repeat("VISIBLE_THINKING_TOKEN ", 40)
	view := model.View().Content
	if !strings.Contains(ansi.Strip(view), "Thinking stream") {
		t.Fatalf("thinking panel missing:\n%s", view)
	}
	for i, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(ansi.Strip(line)) > model.width {
			t.Fatalf("line %d width exceeds viewport: %d > %d\n%s", i, ansi.StringWidth(ansi.Strip(line)), model.width, view)
		}
	}
}

func TestChatSlashCommandPopupAndShiftEnter(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	next, cmd := model.Update(textKey("/"))
	if cmd != nil {
		t.Fatalf("slash returned command")
	}
	model = next.(Model)
	if !model.chatWorkspace.state.commandPopup || !strings.Contains(model.View().Content, "/clear") {
		t.Fatalf("slash command popup did not open:\n%s", model.View().Content)
	}

	next, cmd = model.Update(specialKeyWithMod(tea.KeyEnter, tea.ModShift))
	if cmd != nil {
		t.Fatalf("shift-enter returned command")
	}
	model = next.(Model)
	if model.chatWorkspace.state.draft != "/\n" {
		t.Fatalf("shift-enter draft = %q, want slash plus newline", model.chatWorkspace.state.draft)
	}

	model = newChatTestModel(t)
	next, _ = model.Update(textKey("http://x/"))
	model = next.(Model)
	if model.chatWorkspace.state.commandPopup {
		t.Fatalf("slash inside text opened command popup:\n%s", model.View().Content)
	}
	if model.chatWorkspace.state.draft != "http://x/" {
		t.Fatalf("draft = %q, want slash as text", model.chatWorkspace.state.draft)
	}
}

func TestChatPromptSettingsAndSendAreClickable(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.height = 40
	view := model.View().Content
	settingsHit, ok := renderedTextHit(view, "Settings", "chat-settings", "")
	if !ok {
		t.Fatalf("settings hit missing:\n%s", view)
	}
	next, cmd := model.Update(leftClick(settingsHit.start, settingsHit.row))
	if cmd != nil {
		t.Fatalf("settings click returned command")
	}
	model = next.(Model)
	view = model.View().Content
	thinkingX, thinkingRow := renderedTextPosition(t, view, "Thinking: off")
	if hit, ok := model.buttonHitAt(thinkingX+len("Thinking:")/2, thinkingRow); !ok || hit.action != "chat-setting" || hit.payload != "thinking" {
		t.Fatalf("thinking setting registry hit = %#v, %v\n%s", hit, ok, view)
	}
	next, cmd = model.Update(leftClick(thinkingX+len("Thinking:")/2, thinkingRow))
	if cmd != nil {
		t.Fatalf("thinking click returned command")
	}
	model = next.(Model)
	if !model.chatWorkspace.state.settingsOpen || model.chatWorkspace.state.settingsDropdown != "thinking" || !strings.Contains(model.View().Content, "on") {
		t.Fatalf("thinking dropdown did not open:\n%s", model.View().Content)
	}
	if _, ok := actionPayloadHit(model.buttonHitRegistry(), "chat-dropdown-option", "thinking:on"); !ok {
		t.Fatalf("thinking on dropdown hit missing:\n%s", model.View().Content)
	}
	onHit, ok := actionPayloadHit(model.buttonHitRegistry(), "chat-dropdown-option", "thinking:on")
	if !ok {
		t.Fatalf("thinking on option row missing:\n%s", model.View().Content)
	}
	strippedView := ansi.Strip(model.View().Content)
	if renderedRow := lastLineNumberContainingText(strippedView, "on"); onHit.row != renderedRow {
		t.Fatalf("thinking on hit row = %d, rendered row = %d", onHit.row, renderedRow)
	} else {
		line := strings.Split(strippedView, "\n")[renderedRow]
		byteIndex := strings.LastIndex(line, "on")
		renderedX := ansi.StringWidth(line[:byteIndex]) + 1
		if renderedX < onHit.start || renderedX >= onHit.end {
			t.Fatalf("thinking on hit columns = [%d,%d), rendered column = %d in %q", onHit.start, onHit.end, renderedX, line)
		}
	}
	next, cmd = model.Update(leftClick(onHit.start, onHit.row))
	if cmd != nil {
		t.Fatalf("thinking on click returned command")
	}
	model = next.(Model)
	if !model.chatWorkspace.state.thinking || model.chatWorkspace.state.settingsDropdown != "" {
		t.Fatalf("thinking option click failed: thinking=%v dropdown=%q\n%s", model.chatWorkspace.state.thinking, model.chatWorkspace.state.settingsDropdown, model.View().Content)
	}

	model = newChatTestModel(t)
	model.chatWorkspace.state.draft = "hello"
	sendHit, ok := renderedTextHit(model.View().Content, ">", "chat-send", "")
	if !ok {
		t.Fatalf("send hit missing:\n%s", model.View().Content)
	}
	next, cmd = model.Update(leftClick(sendHit.start, sendHit.row))
	model = next.(Model)
	if cmd == nil {
		t.Fatalf("send click returned no command")
	}
	if !model.chatWorkspace.state.busy || model.chatWorkspace.state.draft != "" || model.chatWorkspace.state.messages[len(model.chatWorkspace.state.messages)-1].content != "hello" {
		t.Fatalf("send click did not submit prompt: busy=%v draft=%q messages=%#v", model.chatWorkspace.state.busy, model.chatWorkspace.state.draft, model.chatWorkspace.state.messages)
	}
}

func TestChatSettingsOutsideClickClosesWithoutActivatingPage(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.height = 40
	model = clickButtonAction(t, model, "chat-settings", "")
	if !model.chatWorkspace.state.settingsOpen {
		t.Fatal("settings did not open")
	}

	next, cmd := model.Update(leftClick(0, model.chatInputHitRow()))
	if cmd != nil {
		t.Fatal("outside click activated underlying chat control")
	}
	model = next.(Model)
	if model.chatWorkspace.state.settingsOpen || model.chatWorkspace.state.settingsDropdown != "" {
		t.Fatalf("outside click left settings open: open=%v dropdown=%q", model.chatWorkspace.state.settingsOpen, model.chatWorkspace.state.settingsDropdown)
	}
}

func TestChatErrorRestoresDraft(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.draft = "keep this prompt"
	next, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned no command")
	}
	model = next
	if model.chatWorkspace.state.draft != "" {
		t.Fatalf("draft should clear while waiting, got %q", model.chatWorkspace.state.draft)
	}

	nextModel, _ := model.Update(chatCompletionMsg{prompt: "keep this prompt", err: errors.New("boom")})
	model = nextModel.(Model)
	if model.chatWorkspace.state.status != "error" || model.chatWorkspace.state.draft != "keep this prompt" {
		t.Fatalf("error state = %s draft = %q", model.chatWorkspace.state.status, model.chatWorkspace.state.draft)
	}
}

func TestChatPromptPopupAnchorsNearSettingAndKeepsFocus(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	view := model.View().Content
	settingsHit, ok := renderedTextHit(view, "Settings", "chat-settings", "")
	if !ok {
		t.Fatalf("settings hit missing:\n%s", view)
	}
	next, cmd := model.Update(leftClick(settingsHit.start, settingsHit.row))
	if cmd != nil {
		t.Fatalf("settings click returned command")
	}
	model = next.(Model)
	view = model.View().Content
	maxHit, ok := renderedTextHit(view, "Max Tokens:", "chat-setting", "max-tokens")
	if !ok {
		t.Fatalf("max setting hit missing:\n%s", view)
	}
	next, cmd = model.Update(leftClick(maxHit.start, maxHit.row))
	if cmd != nil {
		t.Fatalf("max click returned command")
	}
	model = next.(Model)
	view = model.View().Content
	menuRow := lineNumberContaining(view, "4096")
	if menuRow < 0 {
		t.Fatalf("menu should remain visible:\n%s", view)
	}
	if !strings.Contains(view, "Ready.") {
		t.Fatalf("popup should keep composer visible:\n%s", view)
	}
	customHit, ok := renderedTextHit(view, "custom...", "chat-dropdown-option", "max:custom")
	if !ok {
		t.Fatalf("custom option hit missing:\n%s", view)
	}
	next, _ = model.Update(leftClick(customHit.start, customHit.row))
	model = next.(Model)

	next, _ = model.Update(textKey("777"))
	model = next.(Model)
	if model.chatWorkspace.state.draft != "" || model.chatWorkspace.state.customValue != "777" {
		t.Fatalf("custom typing leaked: draft=%q custom=%q", model.chatWorkspace.state.draft, model.chatWorkspace.state.customValue)
	}

	next, _ = model.Update(leftClick(0, model.height-2))
	model = next.(Model)
	if model.chatWorkspace.state.settingsDropdown != "" || model.chatWorkspace.state.customField != "" {
		t.Fatalf("outside click did not close popup:\n%s", model.View().Content)
	}
}

func TestChatMessageAndInputBoxesUseMessengerAlignment(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.messages = []chatMessage{
		{role: "assistant", content: "left answer"},
		{role: "user", content: "right question"},
	}
	view := compactSpaces(model.View().Content)
	for _, expected := range []string{"Ready. Input your prompt", ">"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("boxed chat/input missing %q:\n%s", expected, view)
		}
	}
	assistantLine := lineContaining(view, "left answer")
	userLine := lineContaining(view, "right question")
	if strings.Index(userLine, "right question") <= strings.Index(assistantLine, "left answer") {
		t.Fatalf("user message should be right of assistant:\nassistant=%q\nuser=%q", assistantLine, userLine)
	}
}

func TestChatMessageBackgroundAndAlignment(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.messages = []chatMessage{
		{role: "assistant", content: "plain assistant"},
		{role: "user", content: "colored user"},
	}
	lines := model.chatMessageLines()
	assistantLine := lineContaining(strings.Join(lines, "\n"), "plain assistant")
	userLine := lineContaining(strings.Join(lines, "\n"), "colored user")
	if !strings.Contains(assistantLine, "[48;5;") {
		t.Fatalf("assistant message should have a box background: %q", assistantLine)
	}
	if !strings.Contains(userLine, "[48;5;") {
		t.Fatalf("user message should have a colored background: %q", userLine)
	}
}

func TestChatRunnerSelectionPersistsAcrossRouteChanges(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "running"),
	})
	controller.routes["main"] = "LR-M-1"
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")

	runner, ok := model.selectedChatRunner()
	if !ok || runner.ID != "LR-M-1" {
		t.Fatalf("initial chat runner = %#v, %v", runner, ok)
	}
	controller.routes["main"] = "LM-M-2"
	model.refresh()
	runner, ok = model.selectedChatRunner()
	if !ok || runner.ID != "LR-M-1" {
		t.Fatalf("chat runner changed after external route update: %#v, %v", runner, ok)
	}
}

func TestChatRunnerInitialSelectionIgnoresRouteChurn(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "running"),
	})
	controller.routes["main"] = "LM-M-2"
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")

	runner, ok := model.selectedChatRunner()
	if !ok || runner.ID != "LR-M-1" {
		t.Fatalf("chat should default to first stable runner, got %#v ok=%v", runner, ok)
	}
}

func TestChatBottomBarClearAndNewActions(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.draft = "draft"
	model.chatWorkspace.state.messages = []chatMessage{{role: "user", content: "old"}}
	view := model.View().Content
	for _, label := range []string{"Clear", "New", "Runner"} {
		if !strings.Contains(view, label) {
			t.Fatalf("chat bottom bar missing %q:\n%s", label, view)
		}
	}

	next, cmd, ok := model.handleButtonHit(buttonHit{action: "chat-clear"})
	if !ok || cmd != nil {
		t.Fatalf("clear action returned ok=%v cmd=%v", ok, cmd)
	}
	model = next
	if len(model.chatWorkspace.state.messages) != 0 || model.chatWorkspace.state.draft != "draft" {
		t.Fatalf("clear should keep draft and clear messages: draft=%q messages=%#v", model.chatWorkspace.state.draft, model.chatWorkspace.state.messages)
	}

	next, cmd, ok = model.handleButtonHit(buttonHit{action: "chat-new"})
	if !ok || cmd != nil {
		t.Fatalf("new action returned ok=%v cmd=%v", ok, cmd)
	}
	model = next
	if len(model.chatWorkspace.state.messages) != 0 || model.chatWorkspace.state.draft != "" {
		t.Fatalf("new should clear draft and messages: draft=%q messages=%#v", model.chatWorkspace.state.draft, model.chatWorkspace.state.messages)
	}
}

func TestChatBottomBarRunnerActionSelectsConcreteRunner(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-M-2", "llamacpp", "main", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")

	var runnerAction bottomActionSegment
	for _, segment := range model.bottomActionSegments() {
		if segment.id == "chat-runner" {
			runnerAction = segment
			break
		}
	}
	if runnerAction.id == "" {
		t.Fatalf("chat runner action missing: %#v", model.bottomActionSegments())
	}
	next, cmd, ok := model.handleBottomBarAction(runnerAction.start, model.height-1)
	if !ok || cmd != nil {
		t.Fatalf("runner bottom action returned ok=%v cmd=%v", ok, cmd)
	}
	model = next
	if model.chatWorkspace.state.settingsDropdown != "runner" || !strings.Contains(model.View().Content, "LM-M-2") {
		t.Fatalf("runner picker did not open:\n%s", model.View().Content)
	}
	model.applyChatDropdownOption("runner:LM-M-2")
	runner, ok := model.selectedChatRunner()
	if !ok || runner.ID != "LM-M-2" {
		t.Fatalf("selected runner = %#v ok=%v, want LM-M-2", runner, ok)
	}
}

func TestChatSubmitUsesSelectedConcreteRunnerEndpointAndModel(t *testing.T) {
	t.Parallel()

	var gotModel string
	var gotSelected bool
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSelected = true
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		gotModel = body.Model
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer chatServer.Close()
	roleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("selected runner submit used role endpoint %s", r.URL.Path)
	}))
	defer roleServer.Close()

	runners := []control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "running"),
	}
	runners[0].ModelID = "first-model"
	runners[0].Upstream = roleServer.URL
	runners[1].ModelID = "second-model"
	runners[1].Upstream = chatServer.URL
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(runners),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ChatEndpoint:     roleServer.URL + "/v1/chat/completions",
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")
	model.chatWorkspace.state.stream = false
	model.chatWorkspace.state.runnerID = "LM-M-2"
	model.chatWorkspace.state.draft = "hello"

	next, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned no command")
	}
	if msg := cmd(); msg == nil {
		t.Fatalf("submit command returned nil")
	}
	if !gotSelected {
		t.Fatalf("selected runner endpoint was not called")
	}
	if gotModel != "second-model" {
		t.Fatalf("request model = %q, want second-model", gotModel)
	}
	_ = next
}

func TestChatCompletionThinkingPayloadSendsExplicitBool(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		stream   bool
		thinking bool
		want     bool
	}{
		{name: "post off", stream: false, thinking: false, want: false},
		{name: "post on", stream: false, thinking: true, want: true},
		{name: "stream off", stream: true, thinking: false, want: false},
		{name: "stream on", stream: true, thinking: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requests := make(chan map[string]any, 1)
			chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				requests <- body
				if tc.stream {
					w.Header().Set("content-type", "text/event-stream")
					_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
					return
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			}))
			defer chatServer.Close()

			if tc.stream {
				chunks := make(chan chatStreamChunkMsg, 4)
				streamChatCompletion(context.Background(), "s1", 1, chatServer.URL, "model-a", "", nil, "hello", tc.thinking, false, chatGenerationSettings{}, chunks)
				for range chunks {
				}
			} else if _, err := postChatCompletion(context.Background(), chatServer.URL, "model-a", "", nil, "hello", tc.thinking, false, chatGenerationSettings{}); err != nil {
				t.Fatalf("post chat completion: %v", err)
			}

			body := <-requests
			got, ok := body["thinking"]
			if !ok || got != tc.want {
				t.Fatalf("thinking field = %v ok=%v, want %v present", got, ok, tc.want)
			}
		})
	}
}

func TestChatStreamLongSSELine(t *testing.T) {
	t.Parallel()

	const longLineBytes = 70 * 1024
	payload := fmt.Sprintf(`data: {"choices":[{"delta":{"content":"%s"}}]}`+"\n\n", strings.Repeat("x", longLineBytes))

	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		_, _ = fmt.Fprint(w, payload)
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer chatServer.Close()

	var gotContent string
	var gotDone bool
	chunks := make(chan chatStreamChunkMsg, 8)
	streamChatCompletion(context.Background(), "s1", 1, chatServer.URL, "model-a", "", nil, "hello", false, false, chatGenerationSettings{}, chunks)
	for msg := range chunks {
		if msg.err != nil {
			t.Fatalf("streamChatCompletion error = %v", msg.err)
		}
		if msg.done {
			gotDone = true
		}
		gotContent += msg.content
	}
	if !gotDone {
		t.Fatal("stream did not emit [DONE]")
	}
	wantContent := strings.Repeat("x", longLineBytes)
	if gotContent != wantContent {
		t.Fatalf("got %d content bytes, want %d", len(gotContent), len(wantContent))
	}
}

func TestPostChatCompletionRejectsOversizedResponseBody(t *testing.T) {
	t.Parallel()

	body := strings.Repeat("x", 2<<20)
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, body)
	}))
	defer chatServer.Close()

	_, err := postChatCompletion(context.Background(), chatServer.URL, "model-a", "", nil, "hello", false, false, chatGenerationSettings{})
	if err == nil {
		t.Fatal("postChatCompletion error = nil, want oversized body error")
	}
	if !strings.Contains(err.Error(), "too large") {
		t.Fatalf("postChatCompletion error = %q, want too large", err.Error())
	}
	if strings.Contains(err.Error(), body[:1024]) {
		t.Fatal("postChatCompletion error included oversized response body")
	}
}

func TestStreamChatCompletionRejectsOversizedErrorBody(t *testing.T) {
	t.Parallel()

	body := strings.Repeat("x", 2<<20)
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, body, http.StatusInternalServerError)
	}))
	defer chatServer.Close()

	chunks := make(chan chatStreamChunkMsg, 4)
	streamChatCompletion(context.Background(), "s1", 1, chatServer.URL, "model-a", "", nil, "hello", false, false, chatGenerationSettings{}, chunks)
	var gotErr error
	for msg := range chunks {
		if msg.err != nil {
			gotErr = msg.err
		}
	}
	if gotErr == nil {
		t.Fatal("streamChatCompletion error = nil, want oversized body error")
	}
	if !strings.Contains(gotErr.Error(), "too large") {
		t.Fatalf("streamChatCompletion error = %q, want too large", gotErr.Error())
	}
	if strings.Contains(gotErr.Error(), body[:1024]) {
		t.Fatal("streamChatCompletion error included oversized response body")
	}
}

func TestChatSubmitGenerationSettingsPayload(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		stream bool
	}{
		{name: "post", stream: false},
		{name: "stream", stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			requests := make(chan map[string]any, 1)
			chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				requests <- body
				if tc.stream {
					w.Header().Set("content-type", "text/event-stream")
					_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
					return
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			}))
			defer chatServer.Close()

			runner := testRunner("LR-M-1", "litert", "main", "running")
			runner.Upstream = chatServer.URL
			model := NewModel(ModelOptions{
				RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
				Logs:             newTUILogSource(8),
				Catalog:          testCatalogWithPresentModels(t),
				ChatEndpoint:     chatServer.URL + "/v1/chat/completions",
			})
			model.width = 140
			model.height = 34
			model.setActiveTab("chat")
			model.chatWorkspace.state.stream = tc.stream
			model.chatWorkspace.state.temperature = "0.7"
			model.chatWorkspace.state.topP = "0.9"
			model.chatWorkspace.state.maxTokens = "1024"
			model.chatWorkspace.state.draft = "hello"

			_, cmd := model.submitChatPrompt()
			if cmd == nil {
				t.Fatalf("submit returned nil command")
			}
			_ = cmd()
			body := <-requests
			if got := body["temperature"]; got != float64(0.7) {
				t.Fatalf("temperature field = %#v, want 0.7", got)
			}
			if got := body["top_p"]; got != float64(0.9) {
				t.Fatalf("top_p field = %#v, want 0.9", got)
			}
			if got := body["max_tokens"]; got != float64(1024) {
				t.Fatalf("max_tokens field = %#v, want 1024", got)
			}
		})
	}
}

func TestChatSubmitDefaultAndInvalidGenerationSettingsOmitted(t *testing.T) {
	t.Parallel()

	requests := make(chan map[string]any, 1)
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		requests <- body
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer chatServer.Close()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	runner.Upstream = chatServer.URL
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ChatEndpoint:     chatServer.URL + "/v1/chat/completions",
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")
	model.chatWorkspace.state.stream = false
	model.chatWorkspace.state.temperature = "default"
	model.chatWorkspace.state.topP = "NaN"
	model.chatWorkspace.state.maxTokens = ""
	model.chatWorkspace.state.draft = "hello"

	_, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned nil command")
	}
	_ = cmd()
	var body map[string]any
	select {
	case body = <-requests:
	case <-time.After(time.Second):
		t.Fatal("chat request was not sent")
	}
	for _, field := range []string{"temperature", "top_p", "max_tokens"} {
		if got, ok := body[field]; ok {
			t.Fatalf("%s field = %#v, want omitted", field, got)
		}
	}
}

func TestChatSubmitGemmaLlamaThinkingOffSendsTemplateKwargs(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		stream bool
	}{
		{name: "post", stream: false},
		{name: "stream", stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			requests := make(chan map[string]any, 1)
			chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				requests <- body
				if tc.stream {
					w.Header().Set("content-type", "text/event-stream")
					_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
					return
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			}))
			defer chatServer.Close()

			runner := testRunner("LM-M-1", "llamacpp", "main", "running")
			runner.ModelID = "gemma-4-E2B-it"
			runner.Upstream = chatServer.URL
			model := NewModel(ModelOptions{
				RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
				Logs:             newTUILogSource(8),
				Catalog:          testCatalogWithPresentModels(t),
				ChatEndpoint:     chatServer.URL + "/v1/chat/completions",
			})
			model.width = 140
			model.height = 34
			model.setActiveTab("chat")
			model.chatWorkspace.state.stream = tc.stream
			model.chatWorkspace.state.thinking = false
			model.chatWorkspace.state.draft = "hello"

			_, cmd := model.submitChatPrompt()
			if cmd == nil {
				t.Fatalf("submit returned nil command")
			}
			_ = cmd()
			body := <-requests
			kwargs, ok := body["chat_template_kwargs"].(map[string]any)
			if !ok {
				t.Fatalf("chat_template_kwargs = %#v, want object", body["chat_template_kwargs"])
			}
			if got := kwargs["enable_thinking"]; got != false {
				t.Fatalf("enable_thinking = %#v, want false", got)
			}
		})
	}
}

func TestChatSubmitIncludesSessionHistory(t *testing.T) {
	t.Parallel()

	requests := make(chan map[string]any, 1)
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		requests <- body
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer chatServer.Close()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	runner.Upstream = chatServer.URL
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ChatEndpoint:     chatServer.URL + "/v1/chat/completions",
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")
	model.chatWorkspace.state.stream = false
	model.chatWorkspace.state.messages = []chatMessage{
		{role: "user", content: "first item is apples"},
		{role: "assistant", content: "I will remember apples."},
	}
	model.chatWorkspace.state.draft = "what was the first item?"

	_, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned nil command")
	}
	_ = cmd()
	body := <-requests
	messages, ok := body["messages"].([]any)
	if !ok {
		t.Fatalf("messages = %#v, want array", body["messages"])
	}
	want := []struct {
		role    string
		content string
	}{
		{"user", "first item is apples"},
		{"assistant", "I will remember apples."},
		{"user", "what was the first item?"},
	}
	if len(messages) != len(want) {
		t.Fatalf("messages len = %d, want %d: %#v", len(messages), len(want), messages)
	}
	for i, expected := range want {
		message, ok := messages[i].(map[string]any)
		if !ok {
			t.Fatalf("message %d = %#v, want object", i, messages[i])
		}
		if message["role"] != expected.role || message["content"] != expected.content {
			t.Fatalf("message %d = %#v, want role=%q content=%q", i, message, expected.role, expected.content)
		}
	}
}

func TestChatSubmitUsesCurrentThinkingSetting(t *testing.T) {
	t.Parallel()

	requests := make(chan map[string]any, 1)
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		requests <- body
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer chatServer.Close()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	runner.Upstream = chatServer.URL
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ChatEndpoint:     chatServer.URL + "/v1/chat/completions",
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")
	model.chatWorkspace.state.stream = false
	model.chatWorkspace.state.thinking = true
	model.chatWorkspace.state.draft = "hello"

	_, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned nil command")
	}
	_ = cmd()

	body := <-requests
	if got := body["thinking"]; got != true {
		t.Fatalf("thinking field = %v, want true", got)
	}
}

func TestChatSubmitFallsBackToRoleEndpointWithoutConcreteRunner(t *testing.T) {
	t.Parallel()

	var gotRole bool
	roleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRole = true
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer roleServer.Close()
	runnerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("fallback chat submit used concrete runner endpoint %s", r.URL.Path)
	}))
	defer runnerServer.Close()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	runner.Upstream = runnerServer.URL
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
		ChatEndpoint:     roleServer.URL + "/v1/chat/completions",
	})
	model.width = 140
	model.height = 34
	model.setActiveTab("chat")
	model.chatWorkspace.state.stream = false
	model.chatWorkspace.state.draft = "hello"

	_, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("submit returned no command")
	}
	if msg := cmd(); msg == nil {
		t.Fatalf("submit command returned nil")
	}
	if !gotRole {
		t.Fatalf("role endpoint was not called")
	}
}

func TestRunnerCreateKeepsExistingChatSession(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	firstID := model.activeChatSessionID()
	model.chatWorkspace.state.draft = "keep"

	spec := control.RunnerSpec{
		ID:        "LR-M-2",
		Runtime:   "litert",
		Role:      "main",
		Backend:   "cpu",
		ModelID:   "gemma4",
		ModelPath: "/tmp/model.litertlm",
		Host:      "127.0.0.1",
		Port:      9999,
		Launch:    false,
	}
	msg := runnerCreateMsg{runner: control.RunnerSnapshot{
		ID:      spec.ID,
		Runtime: spec.Runtime,
		Role:    spec.Role,
		Backend: spec.Backend,
		ModelID: spec.ModelID,
		State:   "external",
	}}

	next, _ := model.Update(msg)
	model = next.(Model)
	state := model.store.State()
	if len(state.Chat.Sessions) != 1 {
		t.Fatalf("runner create made extra chat sessions: %#v", state.Chat.Sessions)
	}
	if got := state.Chat.ActiveSessionID; got != firstID {
		t.Fatalf("active chat session = %q, want %q", got, firstID)
	}
	if model.chatWorkspace.state.draft != "keep" {
		t.Fatalf("chat draft changed on runner create: %q", model.chatWorkspace.state.draft)
	}
}

func TestChatLayoutFillsAvailableBodyToFooter(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	view := ansi.Strip(model.View().Content)
	lines := strings.Split(view, "\n")
	footerRow := lineNumberContaining(view, "G0!")
	if footerRow <= 0 || footerRow >= len(lines) {
		t.Fatalf("footer row missing:\n%s", view)
	}
	// Footer should be on the last non-empty line (bottom of terminal)
	lastNonEmpty := len(lines) - 1
	for lastNonEmpty >= 0 && strings.TrimSpace(lines[lastNonEmpty]) == "" {
		lastNonEmpty--
	}
	if lastNonEmpty != footerRow {
		t.Fatalf("footer should be on last non-empty row %d, got %d:\n%s", lastNonEmpty, footerRow, view)
	}
	// Input box bottom border should appear somewhere above the footer.
	inputRow := lineNumberContaining(view, "└")
	if inputRow <= 0 || inputRow >= footerRow {
		t.Fatalf("chat input box should be above footer, got input row %d, footer row %d:\n%s", inputRow, footerRow, view)
	}
}

func TestChatTranscriptScrollIsInternal(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.scrollOffset = 7
	for index := 0; index < 40; index++ {
		model.chatWorkspace.state.messages = append(model.chatWorkspace.state.messages, chatMessage{
			role:    "assistant",
			content: "message " + strconv.Itoa(index),
		})
	}
	beforeTerminalScroll := model.scrollOffset
	next, _ := model.Update(specialKey(tea.KeyPgUp))
	model = next.(Model)
	if model.scrollOffset != beforeTerminalScroll {
		t.Fatalf("terminal scroll changed from %d to %d", beforeTerminalScroll, model.scrollOffset)
	}
	if model.chatWorkspace.state.scrollBox.Offset == 0 {
		t.Fatalf("chat transcript scroll did not move")
	}
}

func TestChatWheelRoutesThroughComponentBounds(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	for index := 0; index < 16; index++ {
		model.chatWorkspace.state.messages = append(model.chatWorkspace.state.messages, chatMessage{
			role:    "assistant",
			content: "message " + strconv.Itoa(index),
		})
	}
	model.chatWorkspace.state.scrollBox.SetLines(model.chatMessageLines())
	model.chatWorkspace.state.scrollBox.ScrollToBottom()

	bottom := model.chatWorkspace.state.scrollBox.Offset
	next, _ := model.Update(tea.MouseWheelMsg{X: 1, Y: 0, Button: tea.MouseWheelUp})
	model = next.(Model)
	if model.chatWorkspace.state.scrollBox.Offset != bottom {
		t.Fatalf("wheel outside chat component changed offset from %d to %d", bottom, model.chatWorkspace.state.scrollBox.Offset)
	}

	component := model.chatComponentLayout()
	next, _ = model.Update(tea.MouseWheelMsg{
		X:      component.Bounds().Col + 1,
		Y:      component.Bounds().Row + 1,
		Button: tea.MouseWheelUp,
	})
	model = next.(Model)
	if model.chatWorkspace.state.scrollBox.Offset == bottom {
		t.Fatalf("wheel inside chat component did not scroll")
	}
}

func TestChatStreamingChunksUpdateAssistantMessage(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.messages = append(model.chatWorkspace.state.messages, chatMessage{role: "user", content: "hello"})
	chunks := make(chan chatStreamChunkMsg)

	next, cmd := model.Update(chatStreamChunkMsg{content: "hel", chunks: chunks})
	if cmd == nil {
		t.Fatalf("stream chunk should keep waiting for the next chunk")
	}
	model = next.(Model)
	if model.chatWorkspace.state.status != "responding" || len(model.chatWorkspace.state.messages) != 2 || model.chatWorkspace.state.messages[1].content != "hel" {
		t.Fatalf("first stream chunk failed: status=%s messages=%#v", model.chatWorkspace.state.status, model.chatWorkspace.state.messages)
	}

	next, _ = model.Update(chatStreamChunkMsg{content: "lo"})
	model = next.(Model)
	if model.chatWorkspace.state.messages[1].content != "hello" {
		t.Fatalf("second stream chunk content = %q", model.chatWorkspace.state.messages[1].content)
	}

	next, _ = model.Update(chatStreamChunkMsg{done: true})
	model = next.(Model)
	if model.chatWorkspace.state.busy || model.chatWorkspace.state.status != "idle" {
		t.Fatalf("stream done left busy=%v status=%s", model.chatWorkspace.state.busy, model.chatWorkspace.state.status)
	}
}

func TestChatStreamingChunksThrottleVisibleAndStoreFlushes(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(100, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.streamStarted = clock.Now().Add(-time.Second)
	model.chatWorkspace.state.activeRequestID = 7
	sessionID := model.activeChatSessionID()
	chunks := make(chan chatStreamChunkMsg)

	startUpdates := chatSessionUpdateCount(model)
	for i := 0; i < 12; i++ {
		next, cmd := model.Update(chatStreamChunkMsg{
			requestID: 7,
			sessionID: sessionID,
			content:   "x ",
			chunks:    chunks,
		})
		if cmd == nil {
			t.Fatalf("stream chunk %d should keep waiting", i)
		}
		model = next.(Model)
	}

	if got := model.chatWorkspace.state.messages[model.chatWorkspace.state.assistantIndex].content; got == strings.Repeat("x ", 12) {
		t.Fatalf("all chunks became visible before flush: %q", got)
	}
	if writes := chatSessionUpdateCount(model) - startUpdates; writes >= 12 {
		t.Fatalf("stream writes were not throttled: got %d writes for 12 chunks", writes)
	}

	clock.Advance(chatStreamUIFlushInterval)
	next, cmd := model.Update(chatStreamFlushMsg{sessionID: sessionID, requestID: 7})
	if cmd == nil {
		t.Fatalf("flush should schedule trailing persistence")
	}
	model = next.(Model)
	if got := model.chatWorkspace.state.messages[model.chatWorkspace.state.assistantIndex].content; got != strings.Repeat("x ", 12) {
		t.Fatalf("flushed content = %q", got)
	}

	next, _ = model.Update(chatStreamChunkMsg{requestID: 7, sessionID: sessionID, done: true})
	model = next.(Model)
	if model.chatWorkspace.state.busy || model.chatWorkspace.state.activeRequestID != 0 {
		t.Fatalf("done did not finalize stream: busy=%v request=%d", model.chatWorkspace.state.busy, model.chatWorkspace.state.activeRequestID)
	}
	if got := model.store.State().Chat.Sessions[sessionID].Messages[len(model.store.State().Chat.Sessions[sessionID].Messages)-1].Content; got != strings.Repeat("x ", 12) {
		t.Fatalf("final stored content = %q", got)
	}
}

func TestChatStreamingVisibleFlushSchedulesTrailingPersistence(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(150, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.streamStarted = clock.Now().Add(-time.Second)
	model.chatWorkspace.state.activeRequestID = 8
	sessionID := model.activeChatSessionID()
	chunks := make(chan chatStreamChunkMsg)

	next, _ := model.Update(chatStreamChunkMsg{requestID: 8, sessionID: sessionID, content: "a ", chunks: chunks})
	model = next.(Model)
	next, _ = model.Update(chatStreamChunkMsg{requestID: 8, sessionID: sessionID, content: "b ", chunks: chunks})
	model = next.(Model)
	if got := model.store.State().Chat.Sessions[sessionID].Messages[len(model.store.State().Chat.Sessions[sessionID].Messages)-1].Content; got != "a " {
		t.Fatalf("stored content before UI flush = %q", got)
	}

	clock.Advance(chatStreamUIFlushInterval)
	next, cmd := model.Update(chatStreamFlushMsg{sessionID: sessionID, requestID: 8})
	if cmd == nil {
		t.Fatalf("UI flush should schedule persistence timer")
	}
	model = next.(Model)
	if got := model.chatWorkspace.state.messages[model.chatWorkspace.state.assistantIndex].content; got != "a b " {
		t.Fatalf("visible content after UI flush = %q", got)
	}
	if got := model.store.State().Chat.Sessions[sessionID].Messages[len(model.store.State().Chat.Sessions[sessionID].Messages)-1].Content; got != "a " {
		t.Fatalf("stored content before persistence timer = %q", got)
	}

	clock.Advance(chatStreamPersistenceFlushInterval - chatStreamUIFlushInterval)
	next, cmd = model.Update(chatStreamFlushMsg{sessionID: sessionID, requestID: 8})
	if cmd != nil {
		t.Fatalf("persistence flush returned unexpected command")
	}
	model = next.(Model)
	if got := model.store.State().Chat.Sessions[sessionID].Messages[len(model.store.State().Chat.Sessions[sessionID].Messages)-1].Content; got != "a b " {
		t.Fatalf("stored content after persistence timer = %q", got)
	}
}

func TestBackgroundChatStreamPersistenceIsThrottledAndFinalFlushes(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(200, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	activeID := model.activeChatSessionID()
	model.createChatSession()
	backgroundID := model.activeChatSessionID()
	model.selectChatSession(activeID)

	session := model.store.State().Chat.Sessions[backgroundID]
	session.Busy = true
	session.Status = "processing"
	session.AssistantIndex = -1
	model.saveStoredChatSession(session)
	chunks := make(chan chatStreamChunkMsg)

	startUpdates := chatSessionUpdateCount(model)
	for i := 0; i < 10; i++ {
		next, cmd := model.applyChatStreamChunk(chatStreamChunkMsg{
			requestID: 44,
			sessionID: backgroundID,
			content:   "b ",
			chunks:    chunks,
		})
		if cmd == nil {
			t.Fatalf("background chunk %d should keep waiting", i)
		}
		model = next
	}
	if writes := chatSessionUpdateCount(model) - startUpdates; writes >= 10 {
		t.Fatalf("background stream writes were not throttled: got %d writes for 10 chunks", writes)
	}
	if got := len(model.store.State().Chat.Sessions[backgroundID].Messages); got != 0 {
		t.Fatalf("background chunks should stay buffered before flush, stored messages=%d", got)
	}

	next, _ := model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 44, sessionID: backgroundID, done: true})
	model = next
	stored := model.store.State().Chat.Sessions[backgroundID]
	if stored.Busy || stored.Status != "idle" || stored.AssistantIndex != -1 {
		t.Fatalf("background done state = busy %v status %q assistant %d", stored.Busy, stored.Status, stored.AssistantIndex)
	}
	if len(stored.Messages) != 1 || stored.Messages[0].Content != strings.Repeat("b ", 10) {
		t.Fatalf("background final messages = %#v", stored.Messages)
	}
}

func TestChatStreamingErrorFlushesPendingContentAndThinking(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(225, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "responding"
	model.chatWorkspace.state.streamStarted = clock.Now().Add(-time.Second)
	model.chatWorkspace.state.activeRequestID = 46
	sessionID := model.activeChatSessionID()
	chunks := make(chan chatStreamChunkMsg)

	next, _ := model.Update(chatStreamChunkMsg{requestID: 46, sessionID: sessionID, content: "a ", chunks: chunks})
	model = next.(Model)
	next, _ = model.Update(chatStreamChunkMsg{requestID: 46, sessionID: sessionID, content: "b ", thinking: "thought ", chunks: chunks})
	model = next.(Model)
	next, _ = model.Update(chatStreamChunkMsg{requestID: 46, sessionID: sessionID, err: errors.New("boom")})
	model = next.(Model)

	if model.chatWorkspace.state.busy || model.chatWorkspace.state.status != "error" || model.chatWorkspace.state.activeRequestID != 0 {
		t.Fatalf("active error state = busy %v status %q request %d", model.chatWorkspace.state.busy, model.chatWorkspace.state.status, model.chatWorkspace.state.activeRequestID)
	}
	stored := model.store.State().Chat.Sessions[sessionID]
	if stored.ThinkingText != "thought " {
		t.Fatalf("stored thinking after error = %q", stored.ThinkingText)
	}
	if len(stored.Messages) != 1 || !strings.Contains(stored.Messages[0].Content, "a b ") || !strings.Contains(stored.Messages[0].Content, "[error: boom]") {
		t.Fatalf("stored messages after error = %#v", stored.Messages)
	}
}

func TestBackgroundChatStreamingErrorFlushesPendingContentAndThinking(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(250, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	activeID := model.activeChatSessionID()
	model.createChatSession()
	backgroundID := model.activeChatSessionID()
	model.selectChatSession(activeID)

	session := model.store.State().Chat.Sessions[backgroundID]
	session.Busy = true
	session.Status = "processing"
	session.AssistantIndex = -1
	model.saveStoredChatSession(session)
	chunks := make(chan chatStreamChunkMsg)

	next, _ := model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 47, sessionID: backgroundID, content: "b ", chunks: chunks})
	model = next
	next, _ = model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 47, sessionID: backgroundID, thinking: "hidden ", chunks: chunks})
	model = next
	next, _ = model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 47, sessionID: backgroundID, err: errors.New("boom")})
	model = next

	stored := model.store.State().Chat.Sessions[backgroundID]
	if stored.Busy || stored.Status != "error" || stored.AssistantIndex != -1 {
		t.Fatalf("background error state = busy %v status %q assistant %d", stored.Busy, stored.Status, stored.AssistantIndex)
	}
	if stored.ThinkingText != "hidden " {
		t.Fatalf("background thinking after error = %q", stored.ThinkingText)
	}
	if len(stored.Messages) != 1 || !strings.Contains(stored.Messages[0].Content, "b ") || !strings.Contains(stored.Messages[0].Content, "[error: boom]") {
		t.Fatalf("background messages after error = %#v", stored.Messages)
	}
}

func TestBackgroundChatStreamPersistenceFlushUsesRemainingInterval(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(300, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	var scheduled []time.Duration
	model.streamFlushScheduler = func(delay time.Duration, sessionID string, requestID uint64) tea.Cmd {
		scheduled = append(scheduled, delay)
		return func() tea.Msg {
			return chatStreamFlushMsg{sessionID: sessionID, requestID: requestID}
		}
	}
	activeID := model.activeChatSessionID()
	model.createChatSession()
	backgroundID := model.activeChatSessionID()
	model.selectChatSession(activeID)
	session := model.store.State().Chat.Sessions[backgroundID]
	session.Busy = true
	session.Status = "processing"
	session.AssistantIndex = -1
	model.saveStoredChatSession(session)
	chunks := make(chan chatStreamChunkMsg)

	next, cmd := model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 45, sessionID: backgroundID, content: "a ", chunks: chunks})
	if cmd == nil {
		t.Fatalf("background chunk should schedule stream wait")
	}
	model = next
	if len(scheduled) != 1 || scheduled[0] != chatStreamPersistenceFlushInterval {
		t.Fatalf("first persistence delay = %#v, want %s", scheduled, chatStreamPersistenceFlushInterval)
	}

	clock.Advance(chatStreamPersistenceFlushInterval)
	nextModel, _ := model.Update(chatStreamFlushMsg{sessionID: backgroundID, requestID: 45})
	model = nextModel.(Model)
	scheduled = nil
	clock.Advance(100 * time.Millisecond)

	next, cmd = model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 45, sessionID: backgroundID, content: "b ", chunks: chunks})
	if cmd == nil {
		t.Fatalf("second background chunk should schedule stream wait")
	}
	model = next
	wantDelay := chatStreamPersistenceFlushInterval - 100*time.Millisecond
	if len(scheduled) != 1 || scheduled[0] != wantDelay {
		t.Fatalf("second persistence delay = %#v, want %s", scheduled, wantDelay)
	}
}

func TestChatStopCommandFlushesPendingStreamContent(t *testing.T) {
	t.Parallel()

	clock := newManualClock(time.Unix(400, 0))
	model := newChatTestModel(t)
	model.now = clock.Now
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "responding"
	model.chatWorkspace.state.streamStarted = clock.Now().Add(-time.Second)
	model.chatWorkspace.state.activeRequestID = 55
	model.chatWorkspace.state.cancel = func() {}
	sessionID := model.activeChatSessionID()
	chunks := make(chan chatStreamChunkMsg)

	next, _ := model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 55, sessionID: sessionID, content: "a ", chunks: chunks})
	model = next
	next, _ = model.applyChatStreamChunk(chatStreamChunkMsg{requestID: 55, sessionID: sessionID, content: "b ", chunks: chunks})
	model = next

	next, cmd := model.runChatCommand("/stop")
	if cmd != nil {
		t.Fatalf("stop returned command")
	}
	model = next
	if got := model.chatWorkspace.state.messages[model.chatWorkspace.state.assistantIndex].content; got != "a b " {
		t.Fatalf("visible content after stop = %q", got)
	}
	stored := model.store.State().Chat.Sessions[sessionID]
	if got := stored.Messages[stored.AssistantIndex].Content; got != "a b " {
		t.Fatalf("stored content after stop = %q", got)
	}
}

func TestChatSessionSwitchKeepsRequestControlsIsolated(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.draft = "first"
	next, cmd := model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("first submit returned no command")
	}
	model = next
	firstID := model.activeChatSessionID()
	firstRequestID := model.chatWorkspace.state.activeRequestID
	firstCanceled := false
	model.chatWorkspace.state.requestControls[firstID] = chatRequestControl{requestID: firstRequestID, cancel: func() { firstCanceled = true }}
	model.chatWorkspace.state.cancel = model.chatWorkspace.state.requestControls[firstID].cancel

	model.createChatSession()
	secondID := model.activeChatSessionID()
	if model.chatWorkspace.state.activeRequestID != 0 || model.chatWorkspace.state.cancel != nil {
		t.Fatalf("new idle session inherited request control: request=%d cancel=%v", model.chatWorkspace.state.activeRequestID, model.chatWorkspace.state.cancel)
	}
	model.chatWorkspace.state.draft = "second"
	next, cmd = model.submitChatPrompt()
	if cmd == nil {
		t.Fatalf("second submit returned no command")
	}
	model = next
	secondRequestID := model.chatWorkspace.state.activeRequestID
	secondCanceled := false
	model.chatWorkspace.state.requestControls[secondID] = chatRequestControl{requestID: secondRequestID, cancel: func() { secondCanceled = true }}
	model.chatWorkspace.state.cancel = model.chatWorkspace.state.requestControls[secondID].cancel

	next, cmd = model.runChatCommand("/stop")
	if cmd != nil {
		t.Fatalf("stop returned command")
	}
	model = next
	if !secondCanceled || firstCanceled {
		t.Fatalf("wrong cancel handle fired: first=%v second=%v", firstCanceled, secondCanceled)
	}
	if _, ok := model.chatWorkspace.state.requestControls[secondID]; ok {
		t.Fatalf("second request control still present after stop")
	}

	model.selectChatSession(firstID)
	if model.chatWorkspace.state.activeRequestID != firstRequestID || model.chatWorkspace.state.cancel == nil {
		t.Fatalf("first request control not restored: request=%d cancel=%v", model.chatWorkspace.state.activeRequestID, model.chatWorkspace.state.cancel)
	}
	next, _ = model.applyChatStreamChunk(chatStreamChunkMsg{sessionID: firstID, requestID: firstRequestID, done: true})
	model = next
	if model.chatWorkspace.state.activeRequestID != 0 {
		t.Fatalf("first request control not cleared after done: %d", model.chatWorkspace.state.activeRequestID)
	}
	if _, ok := model.chatWorkspace.state.requestControls[firstID]; ok {
		t.Fatalf("first request control still present after done")
	}
}

func TestChatCanceledStreamChunksAreIgnored(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "responding"
	model.chatWorkspace.state.messages = []chatMessage{
		{role: "user", content: "hello"},
		{role: "assistant", content: "partial"},
	}
	model.chatWorkspace.state.assistantIndex = 1
	model.chatWorkspace.state.activeRequestID = 7
	cancelled := false
	model.chatWorkspace.state.cancel = func() { cancelled = true }

	next, cmd := model.runChatCommand("/stop")
	if cmd != nil {
		t.Fatalf("stop returned command")
	}
	if !cancelled || next.chatWorkspace.state.busy || next.chatWorkspace.state.status != "idle" {
		t.Fatalf("stop state cancelled=%v busy=%v status=%s", cancelled, next.chatWorkspace.state.busy, next.chatWorkspace.state.status)
	}

	next, cmd = next.applyChatStreamChunk(chatStreamChunkMsg{
		requestID: 7,
		content:   " stale",
	})
	if cmd != nil {
		t.Fatalf("stale canceled chunk returned command")
	}
	if got := next.chatWorkspace.state.messages[1].content; got != "partial" {
		t.Fatalf("stale canceled chunk appended %q", got)
	}
}

func TestChatShowThinkingToggleRendersPane(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	if strings.Contains(model.View().Content, "Thinking stream") {
		t.Fatalf("thinking pane rendered while hidden:\n%s", model.View().Content)
	}

	next, cmd := model.Update(leftClickOnBottomAction(t, model, "Show Thinking"))
	if cmd != nil {
		t.Fatalf("show thinking click returned command")
	}
	model = next.(Model)
	view := model.View().Content
	if !model.chatWorkspace.state.showThinking || !strings.Contains(view, "Thinking stream") || !strings.Contains(view, "No thinking yet.") {
		t.Fatalf("thinking pane did not open:\n%s", view)
	}
}

func TestChatThinkingPersistsPerSession(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.showThinking = true
	model.chatWorkspace.state.thinkingText = "first thought"
	model.saveActiveChatSession()
	model.createChatSession()
	model.chatWorkspace.state.showThinking = true
	model.chatWorkspace.state.thinkingText = "second thought"
	model.saveActiveChatSession()

	model.selectRelativeChatSession(-1)
	if !model.chatWorkspace.state.showThinking || model.chatWorkspace.state.thinkingText != "first thought" {
		t.Fatalf("first session thinking = show %v text %q", model.chatWorkspace.state.showThinking, model.chatWorkspace.state.thinkingText)
	}
	model.selectRelativeChatSession(1)
	if !model.chatWorkspace.state.showThinking || model.chatWorkspace.state.thinkingText != "second thought" {
		t.Fatalf("second session thinking = show %v text %q", model.chatWorkspace.state.showThinking, model.chatWorkspace.state.thinkingText)
	}
}

func TestChatThinkingPersistsAfterModelReload(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	bus := model.store
	model.chatWorkspace.state.showThinking = true
	model.chatWorkspace.state.thinkingText = "stored thought"
	model.saveActiveChatSession()

	reloaded := NewModel(ModelOptions{CommandBus: bus})
	reloaded.width = 120
	reloaded.height = 32
	reloaded.setActiveTab("chat")
	if !reloaded.chatWorkspace.state.showThinking || reloaded.chatWorkspace.state.thinkingText != "stored thought" {
		t.Fatalf("reloaded thinking = show %v text %q", reloaded.chatWorkspace.state.showThinking, reloaded.chatWorkspace.state.thinkingText)
	}
	if !strings.Contains(reloaded.View().Content, "stored thought") {
		t.Fatalf("reloaded view missing thinking text:\n%s", reloaded.View().Content)
	}
}

type failingModelSnapshotStore struct {
	err error
}

func (s failingModelSnapshotStore) LoadLatest() (store.AppState, store.StateRevision, error) {
	return store.AppState{}, 0, nil
}

func (s failingModelSnapshotStore) Save(store.AppState) error {
	return s.err
}

func TestChatThinkingToggleRestoresOnDispatchFailure(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("snapshot failed")
	bus := store.NewCommandBus(store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {
					ID:             "chat-1",
					Source:         store.SourceTUI,
					Status:         "idle",
					ScrollPinned:   true,
					AssistantIndex: -1,
				},
			},
		},
	}, store.WithSnapshotStore(failingModelSnapshotStore{err: wantErr}), store.WithSnapshotInterval(1))
	model := NewModel(ModelOptions{CommandBus: bus})
	model.chatWorkspace.state.showThinking = false
	model.notice = ""

	model.toggleChatThinkingPane()

	if model.chatWorkspace.state.showThinking {
		t.Fatal("chatShowThinking changed after rejected dispatch")
	}
	if got := model.notice; !strings.Contains(got, wantErr.Error()) {
		t.Fatalf("notice = %q, want %q", got, wantErr)
	}
}

func TestChatSettingRestoresOnDispatchFailure(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("snapshot failed")
	bus := store.NewCommandBus(store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {
					ID:             "chat-1",
					Source:         store.SourceTUI,
					Status:         "idle",
					ScrollPinned:   true,
					AssistantIndex: -1,
				},
			},
		},
	}, store.WithSnapshotStore(failingModelSnapshotStore{err: wantErr}), store.WithSnapshotInterval(1))
	model := NewModel(ModelOptions{CommandBus: bus})
	model.chatWorkspace.state.stream = false
	model.chatWorkspace.state.settingsDropdown = "stream"
	model.notice = ""

	model.applyChatDropdownOption("stream:on")

	if model.chatWorkspace.state.stream {
		t.Fatal("chatStream changed after rejected dispatch")
	}
	if model.chatWorkspace.state.settingsDropdown != "stream" {
		t.Fatalf("chatSettingsDropdown = %q, want stream after rejected dispatch", model.chatWorkspace.state.settingsDropdown)
	}
	if got := model.notice; !strings.Contains(got, wantErr.Error()) {
		t.Fatalf("notice = %q, want %q", got, wantErr)
	}
}

func TestChatCompletionRestoresOnDispatchFailure(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("snapshot failed")
	bus := store.NewCommandBus(store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {
					ID:             "chat-1",
					Source:         store.SourceTUI,
					Messages:       []store.ChatMessage{{Role: "user", Content: "hello"}},
					Status:         "processing",
					Busy:           true,
					ScrollPinned:   true,
					AssistantIndex: -1,
				},
			},
		},
	}, store.WithSnapshotStore(failingModelSnapshotStore{err: wantErr}), store.WithSnapshotInterval(1))
	model := NewModel(ModelOptions{CommandBus: bus})
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.messages = []chatMessage{{role: "user", content: "hello"}}
	model.chatWorkspace.state.activeRequestID = 7
	model.notice = ""

	next, _ := model.Update(chatCompletionMsg{
		sessionID: "chat-1",
		requestID: 7,
		response:  "answer",
	})
	model = next.(Model)

	if got := len(model.chatWorkspace.state.messages); got != 1 {
		t.Fatalf("chatMessages length = %d, want 1 after rejected dispatch", got)
	}
	if !model.chatWorkspace.state.busy || model.chatWorkspace.state.status != "processing" {
		t.Fatalf("chat state = busy %v status %q, want committed processing state", model.chatWorkspace.state.busy, model.chatWorkspace.state.status)
	}
	if got := model.notice; !strings.Contains(got, wantErr.Error()) {
		t.Fatalf("notice = %q, want %q", got, wantErr)
	}
}

func TestChatRunnerSelectionPersistsAfterModelReload(t *testing.T) {
	t.Parallel()

	controller := newFakeRunnerController([]control.RunnerSnapshot{
		testRunner("LR-M-1", "litert", "main", "running"),
		testRunner("LM-M-2", "llamacpp", "main", "running"),
	})
	model := NewModel(ModelOptions{
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	bus := model.store
	model.chatWorkspace.state.runnerID = "LM-M-2"
	model.saveActiveChatSession()

	reloaded := NewModel(ModelOptions{
		CommandBus:       bus,
		RunnerController: controller,
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	runner, ok := reloaded.selectedChatRunner()
	if !ok || runner.ID != "LM-M-2" {
		t.Fatalf("reloaded runner = %#v ok=%v, want LM-M-2", runner, ok)
	}
}

func TestChatStreamingThinkingDoesNotCorruptAssistantContent(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.showThinking = true
	model.chatWorkspace.state.messages = append(model.chatWorkspace.state.messages, chatMessage{role: "user", content: "hello"})

	next, _ := model.Update(chatStreamChunkMsg{thinking: "hidden chain ", content: "visible"})
	model = next.(Model)
	if model.chatWorkspace.state.thinkingText != "hidden chain " {
		t.Fatalf("thinking text = %q", model.chatWorkspace.state.thinkingText)
	}
	if len(model.chatWorkspace.state.messages) != 2 || model.chatWorkspace.state.messages[1].content != "visible" {
		t.Fatalf("assistant content corrupted: %#v", model.chatWorkspace.state.messages)
	}
	if !strings.Contains(model.View().Content, "hidden chain") {
		t.Fatalf("thinking pane missing streamed text:\n%s", model.View().Content)
	}
}

func TestChatLongThinkingKeepsComposerAndFooterVisible(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.height = 22
	model.chatWorkspace.state.showThinking = true
	model.chatWorkspace.state.thinkingText = strings.Repeat("thinking-token ", 160)
	view := model.View().Content
	if !strings.Contains(view, "Ready. Input your prompt") || !strings.Contains(view, ">") {
		t.Fatalf("composer missing with thinking pane:\n%s", view)
	}
	last := lastNonEmptyLine(ansi.Strip(view))
	if !strings.Contains(last, "G0!") || !strings.Contains(last, "Hide Thinking") {
		t.Fatalf("footer not pinned with thinking pane: %q\n%s", last, view)
	}
	if viewLineCount(view) > model.height {
		t.Fatalf("chat view height = %d, want <= %d\n%s", viewLineCount(view), model.height, view)
	}
}

func TestChatSessionsPreserveDraftScrollAndStreamOrigin(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.draft = "first draft"
	model.chatWorkspace.state.messages = []chatMessage{{role: "user", content: "first"}}
	model.chatWorkspace.state.runnerID = "LM-R-1"
	model.chatWorkspace.state.scrollBox.SetLines(model.chatMessageLines())
	model.chatWorkspace.state.scrollBox.ScrollDown(1)
	firstID := model.activeChatSessionID()

	next, cmd := model.runChatCommand("/new")
	if cmd != nil {
		t.Fatalf("new session returned command")
	}
	model = next
	secondID := model.activeChatSessionID()
	if firstID == "" || secondID == "" || firstID == secondID {
		t.Fatalf("session IDs first=%q second=%q", firstID, secondID)
	}
	if model.chatWorkspace.state.draft != "" || len(model.chatWorkspace.state.messages) != 0 {
		t.Fatalf("new session reused draft/messages: draft=%q messages=%#v", model.chatWorkspace.state.draft, model.chatWorkspace.state.messages)
	}
	if model.chatWorkspace.state.runnerID == "LM-R-1" {
		t.Fatalf("new session reused selected runner %q", model.chatWorkspace.state.runnerID)
	}

	model.chatWorkspace.state.draft = "second draft"
	model.chatWorkspace.state.runnerID = "LR-M-1"
	model.chatWorkspace.state.scrollBox.ScrollDown(3)
	model.selectChatSession(firstID)
	if model.chatWorkspace.state.draft != "first draft" || len(model.chatWorkspace.state.messages) != 1 {
		t.Fatalf("first session not restored: draft=%q messages=%#v", model.chatWorkspace.state.draft, model.chatWorkspace.state.messages)
	}
	if model.chatWorkspace.state.runnerID != "LM-R-1" {
		t.Fatalf("first session runner = %q, want LM-R-1", model.chatWorkspace.state.runnerID)
	}

	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "responding"
	model.chatWorkspace.state.assistantIndex = 1
	model.chatWorkspace.state.messages = append(model.chatWorkspace.state.messages, chatMessage{role: "assistant"})
	model.saveActiveChatSession()
	model.selectChatSession(secondID)

	nextModel, _ := model.Update(chatStreamChunkMsg{sessionID: firstID, content: "origin"})
	model = nextModel.(Model)
	if model.activeChatSessionID() != secondID {
		t.Fatalf("stream chunk stole focus")
	}
	active := model.store.State().Chat.Sessions[secondID]
	if active.Draft != "second draft" {
		t.Fatalf("active draft = %q, want second draft", active.Draft)
	}
	origin := model.store.State().Chat.Sessions[firstID]
	if got := origin.Messages[len(origin.Messages)-1].Content; got != "origin" {
		t.Fatalf("origin assistant content = %q, want origin", got)
	}
}

func TestChatSessionKeyboardAndMouseControls(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	firstID := model.activeChatSessionID()
	next, cmd := model.Update(specialKeyWithMod('n', tea.ModCtrl))
	if cmd != nil {
		t.Fatalf("ctrl+n returned command")
	}
	model = next.(Model)
	secondID := model.activeChatSessionID()
	if secondID == firstID {
		t.Fatalf("ctrl+n did not create a new session")
	}

	next, _ = model.Update(specialKeyWithMod(tea.KeyLeft, tea.ModCtrl))
	model = next.(Model)
	if got := model.activeChatSessionID(); got != firstID {
		t.Fatalf("ctrl+left active = %q, want %q", got, firstID)
	}

	var hit buttonHit
	for _, candidate := range model.buttonHitRegistry() {
		if candidate.action == "chat-session" && candidate.payload == secondID {
			hit = candidate
			break
		}
	}
	if hit.action == "" {
		t.Fatalf("chat 2 hit missing:\n%s", model.View().Content)
	}
	next, _ = model.Update(leftClick((hit.start+hit.end)/2, hit.row))
	model = next.(Model)
	if got := model.activeChatSessionID(); got != secondID {
		t.Fatalf("mouse selected = %q, want %q", got, secondID)
	}

	next, _ = model.Update(specialKeyWithMod('w', tea.ModCtrl))
	model = next.(Model)
	if got := model.activeChatSessionID(); got != firstID {
		t.Fatalf("ctrl+w active = %q, want %q", got, firstID)
	}
}

func TestChatStopCommandCancelsActiveStream(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	cancelled := false
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "responding"
	model.chatWorkspace.state.cancel = func() { cancelled = true }

	next, cmd := model.runChatCommand("/stop")
	if cmd != nil {
		t.Fatalf("stop returned command")
	}
	if !cancelled {
		t.Fatalf("stop did not call active cancel")
	}
	if next.chatWorkspace.state.busy || next.chatWorkspace.state.status != "idle" || next.chatWorkspace.state.cancel != nil {
		t.Fatalf("stop state = busy %v status %s cancel %v", next.chatWorkspace.state.busy, next.chatWorkspace.state.status, next.chatWorkspace.state.cancel)
	}
}

func TestChatViewKeepsComposerAndFooterPinnedUnderGrowth(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.width = 100
	model.height = 22
	for i := 0; i < 80; i++ {
		model.chatWorkspace.state.messages = append(model.chatWorkspace.state.messages, chatMessage{
			role:    "assistant",
			content: strings.Repeat("streamed response chunk ", 3) + strconv.Itoa(i),
		})
	}
	model.chatWorkspace.state.draft = strings.Join([]string{
		"first line",
		"second line",
		"third line",
		"fourth line",
		"fifth line",
		"sixth line",
	}, "\n")

	view := model.View().Content
	lines := strings.Split(view, "\n")
	if got := len(lines); got != model.height {
		t.Fatalf("view line count = %d, want %d:\n%s", got, model.height, view)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != model.width {
			t.Fatalf("line %d width = %d, want %d: %q\n%s", i, got, model.width, line, view)
		}
	}
	if !strings.Contains(ansi.Strip(view), ">") {
		t.Fatalf("chat composer send control is not visible:\n%s", view)
	}
	strippedLines := strings.Split(ansi.Strip(view), "\n")
	sendRow := -1
	for i, line := range strippedLines {
		if strings.Contains(line, ">") {
			sendRow = i
			break
		}
	}
	composerBottomRow := len(strippedLines) - 2
	if sendRow < 0 || composerBottomRow <= sendRow || !strings.Contains(strippedLines[composerBottomRow], "└") {
		t.Fatalf("chat composer bottom border is not visible after Send:\n%s", view)
	}
	if composerBottomRow-sendRow < 2 {
		t.Fatalf("chat composer should keep at least two input rows, send row=%d composer bottom row=%d:\n%s", sendRow, composerBottomRow, view)
	}
	messageRows := 0
	for _, line := range strippedLines {
		if strings.Contains(line, "streamed response chunk") {
			messageRows++
		}
	}
	if messageRows < 2 {
		t.Fatalf("chat transcript collapsed to %d visible message rows:\n%s", messageRows, view)
	}
	bottom := ansi.Strip(lines[len(lines)-1])
	if !strings.Contains(bottom, "G0!") || !strings.Contains(bottom, "Clear") || !strings.Contains(bottom, "New") {
		t.Fatalf("bottom row missing chat action bar: %q\n%s", bottom, view)
	}
}

func TestChatErrorNoticeDoesNotPushFooterOffscreen(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.width = 140
	model.height = 40
	model.chatWorkspace.state.messages = []chatMessage{{role: "user", content: "hello chat"}}
	model.chatWorkspace.state.draft = "hello chat"
	model.chatWorkspace.state.status = "error"
	model.notice = `chat prompt failed: send chat request: Post "http://127.0.0.1:9379/v1/chat/completions": dial tcp 127.0.0.1:9379: connect: connection refused`

	next, _ := model.Update(specialKey(tea.KeyPgUp))
	model = next.(Model)
	view := model.View().Content
	lines := strings.Split(view, "\n")
	if got := len(lines); got != model.height {
		t.Fatalf("view line count = %d, want %d:\n%s", got, model.height, view)
	}
	bottom := ansi.Strip(lines[len(lines)-1])
	if !strings.Contains(bottom, "Clear") || !strings.Contains(bottom, "New") {
		t.Fatalf("chat footer missing after long notice and PageUp: %q\n%s", bottom, view)
	}
}

func TestChatTranscriptBoxDoesNotAddPhantomRows(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.chatWorkspace.state.messages = []chatMessage{{role: "assistant", content: "hello"}}

	view := model.chatMessagesBoxView(2)
	if got := viewLineCount(view); got != 4 {
		t.Fatalf("transcript box lines = %d, want 4:\n%s", got, view)
	}
}

func TestChatPathologicalContentStaysInsideViewport(t *testing.T) {
	t.Parallel()

	longToken := strings.Repeat("token", 80)
	model := newChatTestModel(t)
	model.managedScreen = true
	model.width = 82
	model.height = 24
	model.chatWorkspace.state.draft = "line one\nline two\nline three"
	model.chatWorkspace.state.systemField = NewTextAreaField(40, 4)
	model.chatWorkspace.state.systemField.SetValue(strings.Repeat("system prompt ", 18))
	model.chatWorkspace.state.customField = "temp"
	model.chatWorkspace.state.customValue = strings.Repeat("9", 80)
	model.chatWorkspace.state.messages = []chatMessage{
		{role: "assistant", content: longToken},
		{role: "assistant", content: strings.Repeat("markdown **paragraph** with styled-looking text ", 12)},
		{role: "user", content: strings.Repeat("user-token", 50)},
		{role: "error", content: strings.Repeat("error-token", 45)},
	}

	assertManagedViewWithinBounds(t, model)
	if !strings.Contains(ansi.Strip(model.View().Content), ">") {
		t.Fatalf("chat composer hidden by pathological content:\n%s", model.View().Content)
	}
}

func TestChatStreamingPathologicalContentStaysBounded(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.managedScreen = true
	model.width = 90
	model.height = 26
	model.chatWorkspace.state.busy = true
	model.chatWorkspace.state.status = "processing"
	model.chatWorkspace.state.streamStarted = time.Now().Add(-time.Second)
	model.chatWorkspace.state.messages = []chatMessage{{role: "user", content: "prompt"}}
	model.chatWorkspace.state.scrollBox.Pinned = true

	next, _ := model.Update(chatStreamChunkMsg{content: strings.Repeat("stream", 90)})
	model = next.(Model)
	assertManagedViewWithinBounds(t, model)
	if !model.chatWorkspace.state.scrollBox.Pinned {
		t.Fatalf("pinned stream lost pin")
	}

	model.chatWorkspace.state.scrollBox.Pinned = false
	model.chatWorkspace.state.scrollBox.Offset = 0
	next, _ = model.Update(chatStreamChunkMsg{content: strings.Repeat(" away", 90)})
	model = next.(Model)
	assertManagedViewWithinBounds(t, model)
	if model.chatWorkspace.state.scrollBox.Pinned {
		t.Fatalf("manual scroll-away stream re-pinned")
	}
}

func TestRightClickChatSessionTabOpensChangeRunnerPopover(t *testing.T) {
	t.Parallel()
	model := newChatTestModel(t)
	model.width = 140
	model.height = 40
	model.setActiveTab("chat")

	hit, ok := renderedTextHit(model.View().Content, "Chat 1", "", "")
	if !ok {
		t.Fatalf("chat session tab hit missing:\n%s", model.View().Content)
	}

	next, _ := model.updateRightClick(tea.MouseClickMsg{X: hit.start, Y: hit.row, Button: tea.MouseRight})
	model = next.(Model)
	if model.contextMenu == nil {
		t.Fatalf("right-click chat tab should open context popover")
	}
	for _, action := range []string{"chat-session", "chat-rename", "chat-new", "chat-close", "chat-runner"} {
		if !buttonHitsContainAction(model.buttonHitRegistry(), action) {
			t.Fatalf("chat context popover missing %q in %#v", action, model.buttonHitRegistry())
		}
	}

	nextModel, _, ok := model.handleButtonHit(buttonHit{action: "chat-runner"})
	if !ok {
		t.Fatalf("chat-runner context action not handled")
	}
	if nextModel.contextMenu != nil {
		t.Fatalf("context popover should close after chat-runner")
	}
	if nextModel.chatWorkspace.state.settingsDropdown != "runner" {
		t.Fatalf("chat-runner did not open runner dropdown: %q", nextModel.chatWorkspace.state.settingsDropdown)
	}
}

func TestChatContextCloseUsesRightClickedSession(t *testing.T) {
	t.Parallel()
	model := newChatTestModel(t)
	model.width = 140
	model.height = 40
	model.setActiveTab("chat")
	model.createChatSession()

	sessions := sortedChatSessions(model.store.State().Chat.Sessions)
	if len(sessions) < 2 {
		t.Fatalf("expected two sessions, got %#v", sessions)
	}
	active := model.activeChatSessionID()
	target := sessions[0]
	if target.ID == active {
		target = sessions[1]
	}

	x, y := renderedCellPosition(t, model.View().Content, model.chatSessionTabLabel(target, 0))
	next, _ := model.updateRightClick(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	model = next.(Model)
	closeHit, ok := actionHit(model.buttonHitRegistry(), "chat-close")
	if !ok {
		t.Fatalf("chat close action missing in %#v", model.buttonHitRegistry())
	}

	next, _ = model.updateMouse(tea.MouseClickMsg{X: closeHit.start, Y: closeHit.row, Button: tea.MouseLeft})
	model = next.(Model)
	state := model.store.State().Chat
	if _, ok := state.Sessions[target.ID]; ok {
		t.Fatalf("right-clicked session %q still exists", target.ID)
	}
	if _, ok := state.Sessions[active]; !ok {
		t.Fatalf("active session %q was closed instead", active)
	}
}

func TestChatComposerInputRendersAtLeastTwoLines(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	input := strings.TrimRight(ansi.Strip(model.chatInputBoxView()), "\n")
	if got := len(strings.Split(input, "\n")); got < 4 {
		t.Fatalf("chat input box lines = %d, want at least 4 including borders:\n%s", got, input)
	}
}

func TestChatCloseIsRemovedFromToolbarButStillWorks(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	firstID := model.activeChatSessionID()
	next, cmd := model.runChatCommand("/new")
	if cmd != nil {
		t.Fatalf("new chat returned command")
	}
	model = next
	secondID := model.activeChatSessionID()
	if secondID == "" || secondID == firstID {
		t.Fatalf("new chat id = %q first = %q", secondID, firstID)
	}

	for _, segment := range model.bottomActionSegments() {
		if segment.id == "chat-close" || segment.label == "Close" {
			t.Fatalf("chat close should not be a toolbar segment: %#v", model.bottomActionSegments())
		}
	}
	nextModel, cmd, ok := model.handleButtonHit(buttonHit{action: "chat-close"})
	if !ok || cmd != nil {
		t.Fatalf("chat close control returned ok=%v cmd=%v", ok, cmd)
	}
	if active := nextModel.activeChatSessionID(); active == secondID {
		t.Fatalf("chat close control left active session at %q", active)
	}
}

func TestChatStatusModelClickOpensRunnerDropdown(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	x, y := renderedTextPosition(t, model.View().Content, "lr-m-1")
	next, cmd := model.Update(leftClick(x, y))
	if cmd != nil {
		t.Fatalf("model click returned command")
	}
	model = next.(Model)
	if model.chatWorkspace.state.settingsDropdown != "runner" {
		t.Fatalf("model click dropdown = %q, want runner", model.chatWorkspace.state.settingsDropdown)
	}
}

func TestChatSessionCloseClickUsesRenderedButton(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 143
	model.height = 44
	model.createChatSession()
	closeHit, ok := actionHit(model.buttonHitRegistry(), "chat-session-close")
	if !ok {
		t.Fatalf("chat session close hit missing: %#v", model.buttonHitRegistry())
	}
	next, cmd := model.Update(leftClick(closeHit.start, closeHit.row))
	if cmd != nil {
		t.Fatalf("session close click returned command")
	}
	model = next.(Model)
	if _, ok := model.store.State().Chat.Sessions[closeHit.payload]; ok {
		t.Fatalf("session close left chat %q open\n%s", closeHit.payload, model.View().Content)
	}
}

func TestChatRunnerFooterPopupStaysAboveComposer(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
			testRunner("LR-M-1", "litert", "main", "running"),
			testRunner("LM-M-2", "llamacpp", "main", "running"),
		}),
		Logs:    newTUILogSource(8),
		Catalog: testCatalogWithPresentModels(t),
	})
	model.width = 143
	model.height = 44
	model.setActiveTab("chat")

	next, cmd := model.Update(leftClickOnBottomAction(t, model, "Runner"))
	if cmd != nil {
		t.Fatalf("runner footer click returned command")
	}
	model = next.(Model)
	view := ansi.Strip(model.View().Content)
	popupRow := lineNumberContainingText(view, "llama MAIN 2 LM-M-2")
	inputRow := lastLineNumberContainingText(view, "Ready.")
	if popupRow < 0 || inputRow < 0 || popupRow >= inputRow {
		t.Fatalf("runner popup should stay above composer, popup=%d input=%d:\n%s", popupRow, inputRow, view)
	}
}

func TestChatInputPaddingKeepsPanelBackground(t *testing.T) {
	t.Parallel()

	model := newChatTestModel(t)
	model.width = 143
	raw := model.chatInputBoxView()
	line := lineContaining(raw, "Ready. Input your prompt")
	if strings.Contains(line, "\x1b[m          ") {
		t.Fatalf("input row contains unstyled padding gap:\n%q", line)
	}
}
