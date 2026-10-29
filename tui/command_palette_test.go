package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The palette is an overlay modal: it must own the mouse surface while open,
// including acting on the row that was clicked.
func TestCommandPaletteMouseSelectsCommand(t *testing.T) {
	model := sized(t, NewModel(ModelOptions{}))
	model = model.openCommandPalette()

	hits := model.commandPaletteHits()
	if len(hits) != len(model.filteredCommandPaletteCommands()) {
		t.Fatalf("palette hits = %d, commands = %d", len(hits), len(model.filteredCommandPaletteCommands()))
	}
	for _, hit := range model.buttonHitRegistry() {
		if hit.action == "menu" || strings.HasPrefix(hit.action, "app:") {
			t.Fatalf("footer hit %q remained registered behind the palette", hit.action)
		}
	}

	row := lineNumberContainingText(model.View().Content, "Open Chat")
	if row < 0 {
		t.Fatal("rendered palette does not show Open Chat")
	}
	popover := model.commandPalettePopover()
	next, _ := model.Update(tea.MouseClickMsg{X: popover.Rect.Col + 4, Y: row, Button: tea.MouseLeft})
	clicked := next.(Model)

	if clicked.commandPalette.Open {
		t.Fatal("palette stayed open after a command click")
	}
	if got := clicked.activeTabID(); got != "chat" {
		t.Fatalf("clicked Open Chat opened %q, want chat", got)
	}
}

// A click outside the popover dismisses the palette, like Esc.
func TestCommandPaletteOutsideClickDismisses(t *testing.T) {
	model := sized(t, NewModel(ModelOptions{}))
	model = model.openCommandPalette()

	next, _ := model.Update(tea.MouseClickMsg{X: 0, Y: model.height - 1, Button: tea.MouseLeft})
	clicked := next.(Model)

	if clicked.commandPalette.Open {
		t.Fatal("outside click did not dismiss the palette")
	}
	if got := clicked.activeTabID(); got != "dashboard" {
		t.Fatalf("outside click activated %q, want dashboard", got)
	}
}
