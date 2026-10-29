package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A modal (zombie prompt or maintenance confirmation) owns the mouse surface:
// the footer behind it must not stay clickable.
func TestModalOwnsMouseHitRegistry(t *testing.T) {
	model := sized(t, NewModel(ModelOptions{}))
	footerRow := model.height - 1

	if _, ok := model.buttonHitAt(1, footerRow); !ok {
		t.Fatal("footer is not clickable on the modal-free model")
	}

	model.setupWorkspace.setupConfirm = &setupConfirmation{
		action: "factory-reset",
		title:  "Reset",
		body:   []string{"Reset all state?"},
	}
	if hit, ok := model.buttonHitAt(1, footerRow); ok {
		t.Fatalf("footer hit %q survived behind the confirmation", hit.action)
	}

	model.setupWorkspace.setupConfirm = nil
	model.zombiePrompt = []zombieRunner{{ConfirmationID: "c-1", Port: 9482, PID: 4242, Killable: true}}
	if hit, ok := model.buttonHitAt(1, footerRow); ok {
		t.Fatalf("footer hit %q survived behind the zombie prompt", hit.action)
	}
	found := false
	for _, hit := range model.buttonHitRegistry() {
		if hit.action == "zombie-kill" {
			found = true
		}
	}
	if !found {
		t.Fatal("zombie prompt registered no kill hit")
	}

	next, _ := model.Update(tea.MouseClickMsg{X: 1, Y: footerRow, Button: tea.MouseLeft})
	if next.(Model).globalMenuOpen {
		t.Fatal("footer click opened the global menu behind the zombie prompt")
	}
}
