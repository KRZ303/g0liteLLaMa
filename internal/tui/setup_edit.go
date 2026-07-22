package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"g0litellama/internal/tui/shapes"
)

func (m Model) setupEditPopover() Popover {
	if m.setupWorkspace.setupEdit == nil {
		return Popover{}
	}
	width := m.width - 6
	if width <= 0 {
		width = 70
	}
	width = maxInt(30, minInt(70, width))
	body := m.setupEditBody(width)
	popover := Popover{
		Title:  "Custom " + m.setupWorkspace.setupEdit.label,
		Body:   strings.Join(body, "\n"),
		Width:  width,
		Height: len(body),
	}
	screenWidth := m.width
	if screenWidth <= 0 {
		screenWidth = 80
	}
	screenHeight := m.height
	if screenHeight <= 0 {
		screenHeight = 24
	}
	popover.Rect = shapes.Rect{
		Row:  maxInt(0, (screenHeight-popover.Height-3)/2),
		Col:  maxInt(0, (screenWidth-popover.Width-2)/2),
		Rows: popover.Height + 3,
		Cols: popover.Width + 2,
	}
	return popover
}

func (m Model) setupEditBody(width int) []string {
	edit := m.setupWorkspace.setupEdit
	if edit == nil {
		return nil
	}
	value := edit.value
	if edit.secret {
		value = strings.Repeat("•", len([]rune(value)))
	}
	buttons, _ := ButtonGroup{
		Buttons: []Button{
			{Label: "Save", Action: "setup-edit-save"},
			{Label: "Cancel", Action: "setup-edit-cancel"},
		},
		Palette: m.palette(),
		Gap:     " ",
	}.View()
	return []string{
		truncateToWidth(formatKV("Current", fallback(edit.current, "not configured")), width),
		"",
		"Path",
		truncateToWidth("> "+value+"_", width),
		"",
		buttons,
	}
}

func (m Model) applySetupEditOverlay(base string) string {
	if m.setupWorkspace.setupEdit == nil {
		return base
	}
	popover := m.setupEditPopover()
	return popover.Apply(base)
}

func (m Model) setupEditHits() []buttonHit {
	if m.setupWorkspace.setupEdit == nil {
		return nil
	}
	popover := m.setupEditPopover()
	controlsRow := popover.Rect.Row + 2 + len(m.setupEditBody(popover.Width)) - 1
	hits := m.actionButtonHits(controlsRow, popover.Rect.Col+1, " ",
		actionButtonHitSpec{label: "Save", action: "setup-edit-save"},
		actionButtonHitSpec{label: "Cancel", action: "setup-edit-cancel"},
	)
	close := popover.CloseHitTarget().Rect
	return append(hits, buttonHit{
		action: "setup-edit-cancel",
		row:    close.Row,
		start:  close.Col,
		end:    close.Right(),
	})
}

func (m Model) updateSetupEditMouse(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft || m.setupWorkspace.setupEdit == nil {
		return m, nil
	}
	for _, hit := range m.setupEditHits() {
		if msg.Y == hit.row && msg.X >= hit.start && msg.X < hit.end {
			next, cmd, _ := m.handleButtonHit(hit)
			return next, cmd
		}
	}
	popover := m.setupEditPopover()
	if !popover.Contains(shapes.Point{Row: msg.Y, Col: msg.X}) {
		m.setupWorkspace.setupEdit = nil
	}
	return m, nil
}
