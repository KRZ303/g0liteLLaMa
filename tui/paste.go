package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

func (m Model) updatePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	content := strings.ReplaceAll(msg.Content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	if m.launchWorkspace.state.optionModal != nil {
		input, cmd := m.launchWorkspace.state.optionModal.input.Update(tea.PasteMsg{Content: content})
		m.launchWorkspace.state.optionModal.input = input
		m.refreshOptionModalBody()
		return m, cmd
	}
	if m.launchWorkspace.state.commandEdit != nil {
		input, cmd := m.launchWorkspace.state.commandEdit.input.Update(tea.PasteMsg{Content: content})
		m.launchWorkspace.state.commandEdit.input = input
		return m, cmd
	}
	if m.setupWorkspace.setupEdit != nil {
		m.setupWorkspace.setupEdit.value += pasteFieldValue(content, m.setupWorkspace.setupEdit.numeric)
		return m, nil
	}
	if m.runnersWorkspace.edit != nil {
		m.runnersWorkspace.edit.value += pasteFieldValue(content, m.runnersWorkspace.edit.numeric)
		return m, nil
	}
	if m.setupWorkspace.setupConfirm != nil {
		m.setupWorkspace.setupConfirm.typed += singleLinePaste(content)
		return m, nil
	}
	if m.commandPalette.Open {
		m.commandPalette.Query += singleLinePaste(content)
		return m.clampCommandPaletteSelection(), nil
	}
	if m.activeTabID() != "chat" || !m.chatWorkspace.state.inputFocused {
		return m, nil
	}
	if m.chatWorkspace.state.customField != "" {
		for _, r := range content {
			value := string(r)
			if isChatNumericInput(value) {
				m.chatWorkspace.state.customValue += value
			}
		}
		return m, nil
	}
	if m.chatWorkspace.state.systemEditing {
		field, cmd := m.chatWorkspace.state.systemField.Update(tea.PasteMsg{Content: content})
		m.chatWorkspace.state.systemField = field
		return m, cmd
	}
	if m.chatWorkspace.state.settingsDropdown == "" {
		m.chatWorkspace.state.draft += content
		m.chatWorkspace.state.commandPopup = strings.HasPrefix(m.chatWorkspace.state.draft, "/")
	}
	return m, nil
}

func pasteFieldValue(content string, numeric bool) string {
	if !numeric {
		return singleLinePaste(content)
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, content)
}

func singleLinePaste(content string) string {
	return strings.ReplaceAll(content, "\n", " ")
}
