package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"g0litellama/tui/shapes"
)

type commandPaletteState struct {
	Open     bool
	Query    string
	Selected int
}

type commandPaletteCommand struct {
	ID      string
	Label   string
	Detail  string
	Payload string
}

func (m Model) openCommandPalette() Model {
	m.commandPalette = commandPaletteState{Open: true}
	return m.clampCommandPaletteSelection()
}

func (m Model) closeCommandPalette() Model {
	m.commandPalette = commandPaletteState{}
	return m
}

func (m Model) updateCommandPaletteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+k" {
		return m.closeCommandPalette(), nil
	}
	switch msg.Key().Code {
	case tea.KeyEsc:
		return m.closeCommandPalette(), nil
	case tea.KeyUp:
		m.commandPalette.Selected--
		return m.clampCommandPaletteSelection(), nil
	case tea.KeyDown:
		m.commandPalette.Selected++
		return m.clampCommandPaletteSelection(), nil
	case tea.KeyBackspace:
		if m.commandPalette.Query != "" {
			m.commandPalette.Query = dropLastRune(m.commandPalette.Query)
		}
		m.commandPalette.Selected = 0
		return m.clampCommandPaletteSelection(), nil
	case tea.KeyEnter:
		command, ok := m.selectedCommandPaletteCommand()
		if !ok {
			return m.closeCommandPalette(), nil
		}
		return m.executeCommandPaletteCommand(command)
	default:
		value := keyValue(msg)
		if value == "" || strings.HasPrefix(msg.String(), "ctrl+") {
			return m, nil
		}
		m.commandPalette.Query += value
		m.commandPalette.Selected = 0
		return m.clampCommandPaletteSelection(), nil
	}
}

// updateCommandPaletteMouse routes clicks to the palette rows. A click outside
// the popover dismisses it, matching the keyboard Esc path.
func (m Model) updateCommandPaletteMouse(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok && hit.action == "palette-command" {
		index, err := strconv.Atoi(hit.payload)
		commands := m.filteredCommandPaletteCommands()
		if err != nil || index < 0 || index >= len(commands) {
			return m, nil
		}
		m.commandPalette.Selected = index
		return m.executeCommandPaletteCommand(commands[index])
	}
	popover := m.commandPalettePopover()
	if popover.Contains(shapes.Point{Row: msg.Y, Col: msg.X}) {
		return m, nil
	}
	return m.closeCommandPalette(), nil
}

func (m Model) commandPaletteCommands() []commandPaletteCommand {
	commands := []commandPaletteCommand{
		{ID: "workspace:install", Label: "Open Install", Detail: "switch workspace", Payload: string(WorkspaceInstall)},
		{ID: "workspace:setup", Label: "Open Setup", Detail: "switch workspace", Payload: string(WorkspaceSetup)},
		{ID: "workspace:wizard", Label: "Open Wizard", Detail: "switch workspace", Payload: string(WorkspaceLaunch)},
		{ID: "workspace:dashboard", Label: "Open Dashboard", Detail: "switch workspace", Payload: string(WorkspaceDashboard)},
		{ID: "workspace:chat", Label: "Open Chat", Detail: "switch workspace", Payload: string(WorkspaceChat)},
		{ID: "workspace:runners", Label: "Open Runners", Detail: "switch workspace", Payload: string(WorkspaceRunners)},
		{ID: "workspace:benchmark", Label: "Open Benchmark", Detail: "switch workspace", Payload: string(WorkspaceBenchmark)},
	}
	if runnerID, ok := m.commandPaletteRunnerID(); ok {
		commands = append(commands,
			commandPaletteCommand{ID: "runner:start", Label: "Start selected runner", Detail: runnerID, Payload: runnerID},
			commandPaletteCommand{ID: "runner:stop", Label: "Stop selected runner", Detail: runnerID, Payload: runnerID},
			commandPaletteCommand{ID: "runner:restart", Label: "Restart selected runner", Detail: runnerID, Payload: runnerID},
		)
	}
	commands = append(commands, commandPaletteCommand{ID: "create-runner", Label: "Create runner", Detail: "open Wizard"})
	if len(m.missingRequiredModelDownloadRequests(m.setupSource())) > 0 {
		commands = append(commands, commandPaletteCommand{ID: "download-required", Label: "Download required models", Detail: "use Install source"})
	}
	commands = append(commands, commandPaletteCommand{ID: "run-backend-probes", Label: "Run backend probes", Detail: "Setup readiness"})
	commands = append(commands,
		commandPaletteCommand{ID: "new-chat", Label: "New chat", Detail: "create session"},
		commandPaletteCommand{ID: "quit", Label: "Quit", Detail: "exit TUI"},
	)
	return commands
}

func (m Model) commandPaletteRunnerID() (string, bool) {
	runner, ok := m.selectedOverviewRunner()
	if !ok || runner.ID == "" {
		return "", false
	}
	return runner.ID, true
}

func (m Model) filteredCommandPaletteCommands() []commandPaletteCommand {
	commands := m.commandPaletteCommands()
	query := strings.ToLower(strings.TrimSpace(m.commandPalette.Query))
	if query == "" {
		return commands
	}
	filtered := make([]commandPaletteCommand, 0, len(commands))
	for _, command := range commands {
		haystack := strings.ToLower(command.Label + " " + command.Detail + " " + command.ID)
		if strings.Contains(haystack, query) {
			filtered = append(filtered, command)
		}
	}
	return filtered
}

func (m Model) selectedCommandPaletteCommand() (commandPaletteCommand, bool) {
	commands := m.filteredCommandPaletteCommands()
	if len(commands) == 0 {
		return commandPaletteCommand{}, false
	}
	index := clampInt(m.commandPalette.Selected, 0, len(commands)-1)
	return commands[index], true
}

func (m Model) clampCommandPaletteSelection() Model {
	count := len(m.filteredCommandPaletteCommands())
	if count == 0 {
		m.commandPalette.Selected = 0
		return m
	}
	m.commandPalette.Selected = clampInt(m.commandPalette.Selected, 0, count-1)
	return m
}

func (m Model) commandPaletteView() string {
	if !m.commandPalette.Open {
		return ""
	}
	popover := m.commandPalettePopover()
	return popover.Render()
}

func (m Model) applyCommandPaletteOverlay(base string) string {
	if !m.commandPalette.Open {
		return base
	}
	popover := m.commandPalettePopover()
	return popover.Apply(base)
}

func (m Model) commandPalettePopover() Popover {
	commands := m.filteredCommandPaletteCommands()
	lines := []string{"Filter: " + m.commandPalette.Query}
	if len(commands) == 0 {
		lines = append(lines, "No commands.")
	} else {
		selected := clampInt(m.commandPalette.Selected, 0, len(commands)-1)
		for index, command := range commands {
			marker := " "
			if index == selected {
				marker = ">"
			}
			line := fmt.Sprintf("%s %s", marker, command.Label)
			if command.Detail != "" {
				line += " - " + command.Detail
			}
			lines = append(lines, line)
		}
	}
	width := 72
	if m.width > 0 {
		width = minInt(width, maxInt(32, m.width-4))
	}
	bodyStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(win98WindowText)).
		Background(lipgloss.Color(win98ButtonFace)).
		Width(width).
		MaxWidth(width)
	bodyLines := make([]string, 0, len(lines))
	for _, line := range lines {
		bodyLines = append(bodyLines, bodyStyle.Render(line))
	}
	popover := Popover{
		Title:  "Command Palette",
		Body:   strings.Join(bodyLines, "\n"),
		Width:  width,
		Height: len(lines),
	}
	viewport := shapes.Rect{Rows: maxInt(m.height, len(lines)+6), Cols: maxInt(m.width, width+4)}
	col := maxInt(0, (viewport.Cols-width-2)/2)
	anchor := shapes.Rect{Row: 1, Col: col, Rows: 1, Cols: width + 2}
	popover.Layout(anchor, viewport)
	return popover
}

// commandPaletteHits registers one click target per visible command row.
func (m Model) commandPaletteHits() []buttonHit {
	if !m.commandPalette.Open {
		return nil
	}
	popover := m.commandPalettePopover()
	commands := m.filteredCommandPaletteCommands()
	hits := make([]buttonHit, 0, len(commands))
	for index := range commands {
		hits = append(hits, buttonHit{
			action:  "palette-command",
			row:     popover.Rect.Row + 3 + index,
			start:   popover.Rect.Col + 1,
			end:     popover.Rect.Right() - 1,
			payload: strconv.Itoa(index),
		})
	}
	return hits
}

func (m Model) executeCommandPaletteCommand(command commandPaletteCommand) (Model, tea.Cmd) {
	m = m.closeCommandPalette()
	switch command.ID {
	case "workspace:install", "workspace:dashboard", "workspace:chat", "workspace:runners", "workspace:wizard", "workspace:setup", "workspace:benchmark":
		m.setActiveTab(command.Payload)
		return m, nil
	case "runner:start":
		next, cmd, _ := m.handleBottomBarOrRunnerHit(buttonHit{action: "runner-start", payload: command.Payload})
		return next, cmd
	case "runner:stop":
		next, cmd, _ := m.handleBottomBarOrRunnerHit(buttonHit{action: "runner-stop", payload: command.Payload})
		return next, cmd
	case "runner:restart":
		next, cmd, _ := m.handleBottomBarOrRunnerHit(buttonHit{action: "runner-restart", payload: command.Payload})
		return next, cmd
	case "create-runner":
		m.setActiveTab(string(WorkspaceLaunch))
		return m, nil
	case "download-required":
		m.setActiveTab(string(WorkspaceInstall))
		next, cmd, _ := m.startSetupModelDownloads(m.missingRequiredModelDownloadRequests(m.setupSource()))
		return next, cmd
	case "run-backend-probes":
		m.setActiveTab(string(WorkspaceSetup))
		next, cmd, _ := m.startSetupBackendProbe(false)
		return next, cmd
	case "new-chat":
		m.setActiveTab(string(WorkspaceChat))
		return m.runChatCommand("/new")
	case "quit":
		return m, tea.Quit
	default:
		return m, nil
	}
}
