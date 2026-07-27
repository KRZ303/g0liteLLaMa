package tui

import tea "charm.land/bubbletea/v2"

// tuiSubmodel is the narrow composition seam for future TUI extraction.
// A future slice should move one domain at a time by handling its messages and
// rendered content here, while leaving unrelated domain state in Model.
type tuiSubmodel interface {
	Update(Model, tea.Msg) (Model, tea.Cmd, bool)
	View(Model, string) string
}

func defaultTUISubmodels() []tuiSubmodel {
	return []tuiSubmodel{chatSubmodel{}, rootSubmodel{}}
}

type rootSubmodel struct{}

func (rootSubmodel) Update(m Model, msg tea.Msg) (Model, tea.Cmd, bool) {
	size, ok := msg.(tea.WindowSizeMsg)
	if !ok {
		return m, nil, false
	}
	m.width = size.Width
	m.height = size.Height
	m.clampScrollOffset()
	return m, nil, true
}

func (rootSubmodel) View(_ Model, content string) string {
	return content
}
