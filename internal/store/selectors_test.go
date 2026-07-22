package store

import "testing"

func TestSelectorsReturnStoreSlices(t *testing.T) {
	state := AppState{
		UI: UIState{ActiveTab: "chat"},
		Chat: ChatState{
			ActiveSessionID: "session-1",
		},
	}

	if got := SelectActiveTab(state); got != "chat" {
		t.Fatalf("SelectActiveTab = %q, want chat", got)
	}
	if got := SelectUI(state).ActiveTab; got != "chat" {
		t.Fatalf("SelectUI active tab = %q, want chat", got)
	}
	if got := SelectChat(state).ActiveSessionID; got != "session-1" {
		t.Fatalf("SelectChat active session = %q, want session-1", got)
	}
}
