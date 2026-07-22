package tui

import "charm.land/lipgloss/v2"

var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color(win98ActiveTitle))
	subtitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color(win98WindowText))
	tabStyle = lipgloss.NewStyle().
			Padding(0, 1).
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(win98ButtonFace))
	activeTabStyle = lipgloss.NewStyle().
			Bold(true).
			Padding(0, 1).
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(win98ButtonLight))
	noticeStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(win98ButtonLight)).
			Padding(0, 1)
	mutedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98MutedText))
)

var panelBorder = lipgloss.NormalBorder()
