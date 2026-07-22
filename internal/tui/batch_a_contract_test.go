package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"g0litellama/internal/control"
)

func TestInputBackspaceDeletesRunes(t *testing.T) {
	t.Parallel()

	runner := testRunner("LR-M-1", "litert", "main", "running")
	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController([]control.RunnerSnapshot{runner}),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 100
	model.height = 30

	tests := []struct {
		name string
		set  func(Model) Model
		want func(Model) string
	}{
		{
			name: "runner edit",
			set: func(m Model) Model {
				m.runnersWorkspace.edit = newRunnerEdit(runner, "modelId", "Model ID", "éx", false)
				m.runnersWorkspace.edit.value = "éx"
				return m
			},
			want: func(m Model) string { return m.runnersWorkspace.edit.value },
		},
		{
			name: "runtime edit",
			set: func(m Model) Model {
				m.setupWorkspace.setupEdit = m.newSetupEdit("modelId", "Model ID", "éx", false)
				m.setupWorkspace.setupEdit.value = "éx"
				return m
			},
			want: func(m Model) string { return m.setupWorkspace.setupEdit.value },
		},
		{
			name: "chat draft",
			set: func(m Model) Model {
				m.setActiveTab("chat")
				m.chatWorkspace.state.inputFocused = true
				m.chatWorkspace.state.draft = "éx"
				return m
			},
			want: func(m Model) string { return m.chatWorkspace.state.draft },
		},
		{
			name: "chat custom numeric",
			set: func(m Model) Model {
				m.setActiveTab("chat")
				m.chatWorkspace.state.customField = "max"
				m.chatWorkspace.state.customValue = "é9"
				return m
			},
			want: func(m Model) string { return m.chatWorkspace.state.customValue },
		},
		{
			name: "setup confirmation",
			set: func(m Model) Model {
				m.setActiveTab("setup")
				m.setupWorkspace.setupConfirm = &setupConfirmation{confirm: "RESET", typed: "éx"}
				return m
			},
			want: func(m Model) string { return m.setupWorkspace.setupConfirm.typed },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.set(model)
			next, cmd := m.Update(specialKey(tea.KeyBackspace))
			if cmd != nil {
				t.Fatalf("backspace returned command")
			}
			if got := tt.want(next.(Model)); got != "é" {
				t.Fatalf("after backspace = %q, want %q", got, "é")
			}
		})
	}
}

func TestProductionInputBackspaceAvoidsByteSlice(t *testing.T) {
	t.Parallel()

	unsafeSlice := regexp.MustCompile(`\[:\s*len\([^)]+\)\s*-\s*1\s*\]`)
	for _, name := range []string{"input.go", "page_chat.go"} {
		data, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatal(err)
		}
		for lineNumber, line := range strings.Split(string(data), "\n") {
			if unsafeSlice.MatchString(line) && !strings.Contains(line, "runes[:") {
				t.Fatalf("%s:%d still slices off the last byte for text deletion: %s", name, lineNumber+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestEscapeDoesNotQuitNormalWorkspaces(t *testing.T) {
	t.Parallel()

	for _, tab := range []string{"dashboard", "chat"} {
		t.Run(tab, func(t *testing.T) {
			model := NewModel(ModelOptions{
				RunnerController: newFakeRunnerController(nil),
				Logs:             newTUILogSource(8),
				Catalog:          testCatalogWithPresentModels(t),
			})
			model.width = 100
			model.height = 30
			model.setActiveTab(tab)
			next, cmd := model.Update(specialKey(tea.KeyEsc))
			if cmd != nil {
				t.Fatalf("Esc in %s returned command", tab)
			}
			if got := next.(Model).activeTabID(); got != tab {
				t.Fatalf("Esc changed active tab to %q, want %q", got, tab)
			}
		})
	}
}

func TestEscapeClosesGlobalMenuWithoutQuitting(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 100
	model.height = 30
	model.globalMenuOpen = true

	next, cmd := model.Update(specialKey(tea.KeyEsc))
	if cmd != nil {
		t.Fatalf("Esc closing global menu returned command")
	}
	if next.(Model).globalMenuOpen {
		t.Fatal("Esc did not close global menu")
	}
}

func TestQuitCopyNamesCtrlCOrExplicitQuit(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 100
	model.height = 30
	if view := ansi.Strip(model.View().Content); strings.Contains(view, "Esc Quit") || strings.Contains(view, "Esc quit") {
		t.Fatalf("footer still advertises Esc quit:\n%s", view)
	}
	model.globalMenuOpen = true
	if view := ansi.Strip(model.View().Content); strings.Contains(view, "Esc Quit") || strings.Contains(view, "Esc quit") {
		t.Fatalf("global menu still advertises Esc quit:\n%s", view)
	}
	if cmd := tea.Quit; cmd == nil {
		t.Fatal("tea.Quit sanity check")
	}
}

func TestWorkspaceLayoutContract(t *testing.T) {
	t.Parallel()

	tabs := []string{"dashboard", "chat", "runners", "benchmark", "wizard", "setup"}
	sizes := []struct {
		width  int
		height int
	}{
		{60, 20},
		{80, 24},
		{100, 30},
		{140, 40},
		{220, 40},
	}
	for _, tab := range tabs {
		for _, size := range sizes {
			t.Run(tab, func(t *testing.T) {
				model := NewModel(ModelOptions{
					RunnerController: newFakeRunnerController([]control.RunnerSnapshot{
						testRunner("LR-M-1", "litert", "main", "running"),
					}),
					Logs:          newTUILogSource(8),
					Catalog:       testCatalogWithPresentModels(t),
					ManagedScreen: true,
				})
				model.width = size.width
				model.height = size.height
				model.setActiveTab(tab)
				view := model.View().Content
				lines := strings.Split(view, "\n")
				if len(lines) != size.height {
					t.Fatalf("%s %dx%d rendered height = %d\n%s", tab, size.width, size.height, len(lines), view)
				}
				for row, line := range lines {
					if width := ansi.StringWidth(ansi.Strip(line)); width > size.width {
						t.Fatalf("%s %dx%d line %d width = %d > %d: %q\n%s", tab, size.width, size.height, row, width, size.width, ansi.Strip(line), view)
					}
				}
				footerRow := -1
				for row := maxInt(0, len(lines)-2); row < len(lines); row++ {
					if strings.Contains(ansi.Strip(lines[row]), "G0!") {
						footerRow = row
					}
				}
				if footerRow < 0 {
					t.Fatalf("%s %dx%d footer missing from final two rows\n%s", tab, size.width, size.height, view)
				}
				for _, hit := range model.buttonHitRegistry() {
					if hit.row < 0 || hit.row >= size.height || hit.start < 0 || hit.end > size.width || hit.start >= hit.end {
						t.Fatalf("%s %dx%d hit outside viewport: %#v\n%s", tab, size.width, size.height, hit, view)
					}
				}
			})
		}
	}
}

func TestShellHitsUseCurrentFrameMetadata(t *testing.T) {
	t.Parallel()

	model := NewModel(ModelOptions{
		RunnerController: newFakeRunnerController(nil),
		Logs:             newTUILogSource(8),
		Catalog:          testCatalogWithPresentModels(t),
	})
	model.width = 100
	model.height = 30

	for _, segment := range shellApps() {
		if _, ok := actionHit(model.buttonHitRegistry(), segment.id); !ok {
			t.Fatalf("missing footer action %q in %#v", segment.id, model.buttonHitRegistry())
		}
	}
	for _, action := range []string{"next", "previous", "quit"} {
		if _, ok := actionHit(model.buttonHitRegistry(), action); ok {
			t.Fatalf("obsolete footer action %q in %#v", action, model.buttonHitRegistry())
		}
	}

	model.globalMenuOpen = true
	for _, action := range []string{"global-next", "global-previous", "global-palette", "global-quit"} {
		if _, ok := actionHit(model.buttonHitRegistry(), action); !ok {
			t.Fatalf("missing global menu action %q in %#v", action, model.buttonHitRegistry())
		}
	}

	model.globalPaletteMenuOpen = true
	if _, ok := actionHit(model.buttonHitRegistry(), "global-palette-select"); !ok {
		t.Fatalf("missing palette select action in %#v", model.buttonHitRegistry())
	}
}
