package store

func SelectUI(state AppState) UIState {
	return state.UI
}

func SelectActiveTab(state AppState) string {
	return SelectUI(state).ActiveTab
}

func SelectChat(state AppState) ChatState {
	return state.Chat
}
