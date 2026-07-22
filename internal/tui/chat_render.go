package tui

import "g0litellama/internal/tui/shapes"

func (m Model) chatView() string {
	component := m.chatComponentLayout()
	return component.View()
}

func (m Model) chatComponentLayout() chatComponent {
	var component chatComponent
	bounds := shapes.Rect{
		Row:  m.contentTopRow(),
		Col:  0,
		Rows: m.chatBodyTargetHeight(),
		Cols: m.width,
	}
	component.Layout(bounds)

	status := m.chatStatusLine()
	sessions := m.chatSessionTabsView()
	input := m.chatInputBoxView()
	top := joinChatPanels(sessions, status)
	messageRows := m.chatTranscriptWindowSize(top, input)
	thinkingRows := 0
	if m.chatWorkspace.state.showThinking {
		thinkingRows = clampInt(messageRows/3, 3, 6)
		if messageRows-thinkingRows < 1 {
			thinkingRows = maxInt(1, messageRows-1)
		}
		messageRows = maxInt(1, messageRows-thinkingRows-1)
	}
	messages := m.chatMessagesBoxView(messageRows)
	thinking := ""
	if m.chatWorkspace.state.showThinking {
		thinking = m.chatThinkingBoxView(thinkingRows)
	}
	panels := []string{sessions, status, messages}
	if thinking != "" {
		panels = append(panels, thinking)
	}
	panels = append(panels, input)
	for viewLineCount(joinChatPanels(panels...)) > m.chatBodyTargetHeight() && (messageRows > 1 || thinkingRows > 1) {
		if messageRows > 1 {
			messageRows--
			messages = m.chatMessagesBoxView(messageRows)
		} else {
			thinkingRows--
			thinking = m.chatThinkingBoxView(thinkingRows)
		}
		panels = []string{sessions, status, messages}
		if thinking != "" {
			panels = append(panels, thinking)
		}
		panels = append(panels, input)
	}
	for messageRows > 1 && viewLineCount(joinChatPanels(top, messages, input)) > m.chatBodyTargetHeight() {
		messageRows--
		messages = m.chatMessagesBoxView(messageRows)
	}
	component.SetTranscriptBounds(shapes.Rect{
		Row:  bounds.Row + viewLineCount(top) + 1,
		Col:  maxInt(0, m.width-6),
		Rows: messageRows,
		Cols: 2,
	})
	if m.chatWorkspace.state.settingsOpen || m.chatWorkspace.state.settingsDropdown != "" || m.chatWorkspace.state.commandPopup || m.chatWorkspace.state.systemEditing {
		base := joinChatPanels(panels...)
		row := maxInt(0, m.chatWorkspace.state.popupRow-m.contentTopRow())
		component.SetView(overlayBlock(base, m.chatPopupView(), row, m.chatSettingsPopupColumn()))
		return component
	}
	component.SetView(joinChatPanels(panels...))
	return component
}
