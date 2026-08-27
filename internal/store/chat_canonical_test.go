package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestChatMigrationIsIdempotentAndPreservesOtherDomains(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC)
	state := AppState{
		Revision:       7,
		RunnerRegistry: RunnerRegistry{Version: RunnerRegistryVersion, Runners: []RunnerDefinition{{ID: "runner"}}},
		Settings:       EffectiveSettings(AppState{}),
		Tasks:          TaskState{Items: map[string]Task{"task": {ID: "task"}}},
		Chat: ChatState{ActiveSessionID: "missing", Sessions: map[string]ChatSession{
			"api": {ID: "", Source: SourceOpenAI, Thinking: true, ReasoningEffort: "none", Messages: []ChatMessage{{Role: "user", Content: "api"}}, CreatedAt: now.Add(time.Minute)},
			"tui": {ID: "tui", Source: SourceTUI, Thinking: true, Messages: []ChatMessage{{Role: "user", Content: "tui"}}, CreatedAt: now},
		}},
	}
	migrated := MigrateChatState(state)
	if migrated.Chat.Version != ChatStateVersion || len(migrated.Chat.Sessions) != 2 || migrated.Chat.ActiveSessionID != "tui" {
		t.Fatalf("migrated chat = %#v", migrated.Chat)
	}
	if migrated.Chat.Sessions["api"].ID != "api" || migrated.Chat.Sessions["api"].Revision != 1 {
		t.Fatalf("API session was not preserved: %#v", migrated.Chat.Sessions["api"])
	}
	if migrated.Chat.Sessions["api"].Thinking || !migrated.Chat.Sessions["tui"].Thinking {
		t.Fatalf("reasoning migration was not canonical: %#v", migrated.Chat.Sessions)
	}
	if !reflect.DeepEqual(migrated.RunnerRegistry, state.RunnerRegistry) || !reflect.DeepEqual(migrated.Tasks, state.Tasks) || migrated.Settings.Version != state.Settings.Version || migrated.Settings.ChatDefaults != state.Settings.ChatDefaults {
		t.Fatalf("migration changed another domain: %#v", migrated)
	}
	if again := MigrateChatState(migrated); !reflect.DeepEqual(again, migrated) {
		t.Fatalf("migration is not idempotent:\nfirst=%#v\nsecond=%#v", migrated, again)
	}
}

func TestChatMigrationFixtureMatrixPreservesEveryLegacySessionAndMessage(t *testing.T) {
	t.Parallel()
	fixtures := []struct {
		name       string
		chat       ChatState
		wantActive string
		want       map[string][]string
		check      func(*testing.T, ChatState)
	}{
		{
			name:       "TUI-only",
			chat:       ChatState{ActiveSessionID: "tui", Sessions: map[string]ChatSession{"tui": {ID: "tui", Source: SourceTUI, Messages: []ChatMessage{{Role: "user", Content: "tui history"}}}}},
			wantActive: "tui",
			want:       map[string][]string{"tui": {"tui history"}},
		},
		{
			name:       "API-only",
			chat:       ChatState{ActiveSessionID: "api", Sessions: map[string]ChatSession{"api": {ID: "api", Source: SourceOpenAI, Messages: []ChatMessage{{Role: "user", Content: "api history"}}}}},
			wantActive: "api",
			want:       map[string][]string{"api": {"api history"}},
		},
		{
			name: "overlapping TUI and API histories",
			chat: ChatState{Sessions: map[string]ChatSession{
				"tui": {ID: "tui", Source: SourceTUI, Messages: []ChatMessage{{Role: "user", Content: "shared prompt"}, {Role: "assistant", Content: "tui answer"}}},
				"api": {ID: "api", Source: SourceOpenAI, Messages: []ChatMessage{{Role: "user", Content: "shared prompt"}, {Role: "assistant", Content: "api answer"}}},
			}},
			wantActive: "api",
			want: map[string][]string{
				"tui": {"shared prompt", "tui answer"},
				"api": {"shared prompt", "api answer"},
			},
		},
		{
			name: "empty",
			chat: ChatState{ActiveSessionID: "missing"},
			want: map[string][]string{},
		},
		{
			name:       "corrupt identity and active pointer",
			chat:       ChatState{ActiveSessionID: "wrong", Sessions: map[string]ChatSession{"stable": {ID: "wrong", Messages: []ChatMessage{{Role: "user", Content: "must survive"}}}}},
			wantActive: "stable",
			want:       map[string][]string{"stable": {"must survive"}},
			check: func(t *testing.T, chat ChatState) {
				if chat.Sessions["stable"].ID != "stable" {
					t.Fatalf("corrupt ID was not repaired: %#v", chat.Sessions["stable"])
				}
			},
		},
		{
			name:       "interrupted partial",
			chat:       ChatState{ActiveSessionID: "stream", Sessions: map[string]ChatSession{"stream": {ID: "stream", Busy: true, Status: "responding", AssistantIndex: 1, Messages: []ChatMessage{{Role: "user", Content: "prompt"}, {Role: "assistant", Content: "partial answer", Status: ChatMessageStatusPartial}}}}},
			wantActive: "stream",
			want:       map[string][]string{"stream": {"prompt", "partial answer"}},
			check: func(t *testing.T, chat ChatState) {
				session := chat.Sessions["stream"]
				if session.Busy || session.AssistantIndex != -1 || session.Status != ChatMessageStatusInterrupted || session.Messages[1].Status != ChatMessageStatusInterrupted {
					t.Fatalf("interrupted session = %#v", session)
				}
			},
		},
		{
			name:       "already-migrated",
			chat:       ChatState{Version: ChatStateVersion, ActiveSessionID: "done", Sessions: map[string]ChatSession{"done": {ID: "done", Revision: 4, Source: SourceAPI, TargetRole: "main", Stream: false, Status: "idle", AssistantIndex: -1, Messages: []ChatMessage{{Role: "assistant", Content: "complete", Status: ChatMessageStatusFinal}}}}},
			wantActive: "done",
			want:       map[string][]string{"done": {"complete"}},
		},
	}

	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			migrated := MigrateChatState(AppState{Chat: fixture.chat})
			if migrated.Chat.Version != ChatStateVersion || migrated.Chat.ActiveSessionID != fixture.wantActive || len(migrated.Chat.Sessions) != len(fixture.want) {
				t.Fatalf("migrated chat = %#v", migrated.Chat)
			}
			for id, wantMessages := range fixture.want {
				session, ok := migrated.Chat.Sessions[id]
				if !ok {
					t.Fatalf("session %q was lost", id)
				}
				gotMessages := make([]string, len(session.Messages))
				for index := range session.Messages {
					gotMessages[index] = session.Messages[index].Content
				}
				if !reflect.DeepEqual(gotMessages, wantMessages) {
					t.Fatalf("session %q messages = %#v, want %#v", id, gotMessages, wantMessages)
				}
			}
			if fixture.check != nil {
				fixture.check(t, migrated.Chat)
			}
			if again := MigrateChatState(migrated); !reflect.DeepEqual(again, migrated) {
				t.Fatalf("migration is not idempotent:\nfirst=%#v\nsecond=%#v", migrated.Chat, again.Chat)
			}
		})
	}
}

func TestChatMigrationInterruptsOnlyCurrentOrPartialAssistant(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		session ChatSession
		want    []string
	}{
		{name: "busy without current keeps final", session: ChatSession{ID: "s", Busy: true, Status: "responding", AssistantIndex: -1, Messages: []ChatMessage{{Role: "assistant", Content: "done", Status: ChatMessageStatusFinal}}, Revision: 1}, want: []string{ChatMessageStatusFinal}},
		{name: "indexed current becomes interrupted", session: ChatSession{ID: "s", Busy: true, Status: "responding", AssistantIndex: 0, Messages: []ChatMessage{{Role: "assistant", Content: "partial", Status: ChatMessageStatusFinal}}, Revision: 1}, want: []string{ChatMessageStatusInterrupted}},
		{name: "earlier partial does not corrupt later final", session: ChatSession{ID: "s", Busy: true, Status: "responding", AssistantIndex: -1, Messages: []ChatMessage{{Role: "assistant", Content: "partial", Status: ChatMessageStatusPartial}, {Role: "assistant", Content: "done", Status: ChatMessageStatusFinal}}, Revision: 1}, want: []string{ChatMessageStatusInterrupted, ChatMessageStatusFinal}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := MigrateChatState(AppState{Chat: ChatState{Version: ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]ChatSession{"s": test.session}}})
			session := state.Chat.Sessions["s"]
			if session.Busy || session.AssistantIndex != -1 {
				t.Fatalf("in-flight state survived: %#v", session)
			}
			for index, want := range test.want {
				if got := session.Messages[index].Status; got != want {
					t.Fatalf("message %d status = %q, want %q", index, got, want)
				}
			}
		})
	}
}

func TestChatCASAndNarrowUpdatePreventCrossClientDataLoss(t *testing.T) {
	t.Parallel()
	temperature := 0.4
	topK, seed := 16, 9
	bus := NewCommandBus(AppState{Chat: ChatState{Version: ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]ChatSession{
		"s": {ID: "s", Revision: 1, Label: "chat", TargetRole: "main", Stream: true, Temperature: &temperature, TopK: &topK, Seed: &seed, ReasoningEffort: "low", SystemPrompt: "keep", Messages: []ChatMessage{{Role: "user", Content: "keep", Status: ChatMessageStatusFinal}}, AssistantIndex: -1},
	}}})

	state, err := bus.Dispatch(context.Background(), ActionEnvelope{Type: ActionTypeUpdateChatSession, Source: SourceAPI, Payload: json.RawMessage(`{"id":"s","expectedRevision":1,"draft":"web draft"}`)})
	if err != nil {
		t.Fatal(err)
	}
	updated := state.Chat.Sessions["s"]
	if updated.Revision != 2 || updated.Draft != "web draft" || updated.SystemPrompt != "keep" || len(updated.Messages) != 1 || updated.Temperature == nil || updated.TopK == nil || updated.Seed == nil || updated.ReasoningEffort != "low" {
		t.Fatalf("narrow update erased state: %#v", updated)
	}

	stale := uint64(1)
	_, err = bus.Dispatch(context.Background(), ActionEnvelope{Type: ActionTypeUpdateChatSession, Source: SourceTUI, Payload: MustPayload(UpdateChatSessionPayload{ID: "s", ExpectedRevision: &stale, Messages: nil})})
	if !errors.Is(err, ErrChatRevisionConflict) {
		t.Fatalf("stale error = %v", err)
	}
	if got := bus.State().Chat.Sessions["s"]; len(got.Messages) != 1 || got.Draft != "web draft" {
		t.Fatalf("stale write changed state: %#v", got)
	}

	state, err = bus.Dispatch(context.Background(), ActionEnvelope{Type: ActionTypeUpdateChatSession, Source: SourceAPI, Payload: json.RawMessage(`{"id":"s","expectedRevision":2,"temperature":null,"topK":null,"seed":null,"reasoningEffort":"xhigh"}`)})
	if err != nil {
		t.Fatal(err)
	}
	cleared := state.Chat.Sessions["s"]
	if cleared.Temperature != nil || cleared.TopK != nil || cleared.Seed != nil || cleared.ReasoningEffort != "xhigh" || len(cleared.Messages) != 1 || cleared.SystemPrompt != "keep" {
		t.Fatalf("null clear erased unrelated state: %#v", cleared)
	}
}

func TestChatReasoningEffortCanonicalizesThinking(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		initialThinking bool
		payload         string
		wantEffort      string
		wantThinking    bool
	}{
		{name: "none disables thinking", initialThinking: true, payload: `{"id":"s","expectedRevision":1,"reasoningEffort":" NONE "}`, wantEffort: "none"},
		{name: "non-none enables thinking", payload: `{"id":"s","expectedRevision":1,"reasoningEffort":"medium"}`, wantEffort: "medium", wantThinking: true},
		{name: "empty preserves compatibility thinking", payload: `{"id":"s","expectedRevision":1,"thinking":true,"reasoningEffort":""}`, wantThinking: true},
		{name: "effort wins contradictory full update", initialThinking: false, payload: `{"id":"s","expectedRevision":1,"thinking":false,"reasoningEffort":"high"}`, wantEffort: "high", wantThinking: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			bus := NewCommandBus(AppState{Chat: ChatState{Version: ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]ChatSession{
				"s": {ID: "s", Revision: 1, TargetRole: "main", Thinking: test.initialThinking, AssistantIndex: -1},
			}}})
			state, err := bus.Dispatch(context.Background(), ActionEnvelope{Type: ActionTypeUpdateChatSession, Source: SourceAPI, Payload: json.RawMessage(test.payload)})
			if err != nil {
				t.Fatal(err)
			}
			session := state.Chat.Sessions["s"]
			if session.ReasoningEffort != test.wantEffort || session.Thinking != test.wantThinking {
				t.Fatalf("effort = %q, thinking = %t; want %q, %t", session.ReasoningEffort, session.Thinking, test.wantEffort, test.wantThinking)
			}
		})
	}
}
