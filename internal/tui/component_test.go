package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"g0litellama/internal/tui/shapes"
	"github.com/charmbracelet/x/ansi"
)

func TestHitRegistryAddAndHit(t *testing.T) {
	var r HitRegistry
	r.Add(shapes.Rect{Row: 0, Col: 0, Rows: 5, Cols: 10}, "zone-a")
	r.Add(shapes.Rect{Row: 5, Col: 0, Rows: 5, Cols: 10}, "zone-b")

	if got := r.Hit(2, 3); got != "zone-a" {
		t.Fatalf("Hit(2,3)=%q, want zone-a", got)
	}
	if got := r.Hit(7, 3); got != "zone-b" {
		t.Fatalf("Hit(7,3)=%q, want zone-b", got)
	}
	if got := r.Hit(20, 20); got != "" {
		t.Fatalf("Hit(20,20)=%q, want empty", got)
	}
}

func TestHitRegistryReset(t *testing.T) {
	var r HitRegistry
	r.Add(shapes.Rect{Row: 0, Col: 0, Rows: 5, Cols: 10}, "zone")
	r.Reset()
	if got := r.Hit(2, 3); got != "" {
		t.Fatalf("after reset Hit=%q, want empty", got)
	}
}

func TestButtonStatesShareRenderer(t *testing.T) {
	palette := tuiPalettes()[0]
	enabled := Button{Label: "Start"}.View(palette)
	states := map[string]string{
		"disabled": Button{Label: "Start", State: actionButtonState{Disabled: true}}.View(palette),
		"selected": Button{Label: "Start", State: actionButtonState{Selected: true}}.View(palette),
		"pressed":  Button{Label: "Start", State: actionButtonState{Pressed: true}}.View(palette),
		"focused":  Button{Label: "Start", State: actionButtonState{Focused: true}}.View(palette),
	}
	if got := ansi.Strip(enabled); got != "[Start]" {
		t.Fatalf("enabled button = %q", got)
	}
	if strings.Contains(enabled, "48;5;244") || strings.Contains(enabled, "\x1b[107m") {
		t.Fatalf("button renderer still uses colored separator cells: %q", enabled)
	}
	for name, value := range states {
		if value == enabled {
			t.Fatalf("%s state should differ from enabled: %q", name, value)
		}
	}
}

func TestJoinedButtonsRenderOneBorder(t *testing.T) {
	line, _ := ButtonGroup{
		Buttons: []Button{
			{Label: "▲", JoinedRight: true},
			{Label: "Install", JoinedLeft: true, JoinedRight: true},
			{Label: "▼", JoinedLeft: true},
		},
		Palette: tuiPalettes()[0],
	}.View()
	if got := ansi.Strip(line); got != "[▲ Install ▼]" {
		t.Fatalf("joined button = %q", got)
	}
}

func TestButtonGroupHitRectsMatchRenderedCells(t *testing.T) {
	palette := tuiPalettes()[0]
	group := ButtonGroup{
		Buttons: []Button{
			{Label: "G0!", Action: "menu"},
			{Label: "Tab Next", Action: "next"},
			{Label: "Runner LR-M-1", Plain: true},
		},
		Palette:  palette,
		Row:      20,
		Col:      1,
		MaxWidth: 80,
	}
	line, placements := group.View()
	if len(placements) != 3 {
		t.Fatalf("placements = %#v, want 3 for line %q", placements, line)
	}
	if got := ansi.Strip(line); !strings.Contains(got, "G0!") || !strings.Contains(got, "Tab Next") {
		t.Fatalf("line missing actions: %q", got)
	}
	menu := placements[0]
	if menu.Row != 20 || menu.Start != 1 {
		t.Fatalf("menu placement = %#v, want row 20 start 1", menu)
	}
	if want := menu.Start + lipgloss.Width(menu.Button.View(palette)); menu.End != want {
		t.Fatalf("menu end = %d, want %d", menu.End, want)
	}
	if hit := placements[1].Hit(); hit.action != "next" || hit.row != 20 || hit.start != placements[1].Start || hit.end != placements[1].End {
		t.Fatalf("next hit = %#v placement=%#v", hit, placements[1])
	}
}

func TestButtonGroupClipsWithoutOverlap(t *testing.T) {
	palette := tuiPalettes()[0]
	group := ButtonGroup{
		Buttons: []Button{
			{Label: "G0!", Action: "menu"},
			{Label: "Shift+Tab Prev", Action: "previous"},
			{Label: "X", Action: "quit"},
		},
		Palette:  palette,
		Row:      7,
		Col:      1,
		MaxWidth: Button{Label: "G0!"}.Width(palette),
	}
	line, placements := group.View()
	if len(placements) != 1 {
		t.Fatalf("placements = %#v, want only first clipped button for %q", placements, line)
	}
	if placements[0].Button.Action != "menu" {
		t.Fatalf("kept action = %q, want menu", placements[0].Button.Action)
	}
	if lipgloss.Width(line) > group.MaxWidth {
		t.Fatalf("line width = %d, max = %d, line=%q", lipgloss.Width(line), group.MaxWidth, line)
	}
}

func TestChatComponentLayoutRecomputesHitBounds(t *testing.T) {
	var component chatComponent
	var _ Component = &component

	component.Layout(shapes.Rect{Row: 4, Col: 0, Rows: 20, Cols: 120})
	component.SetTranscriptBounds(shapes.Rect{Row: 10, Col: 114, Rows: 8, Cols: 2})
	if got := component.Bounds(); got.Row != 4 || got.Rows != 20 || got.Cols != 120 {
		t.Fatalf("bounds = %#v, want row 4 rows 20 cols 120", got)
	}
	if got := component.Hit(12, 115); got != "chat-scrollbar" {
		t.Fatalf("scrollbar hit = %q, want chat-scrollbar", got)
	}

	component.Layout(shapes.Rect{Row: 2, Col: 0, Rows: 9, Cols: 80})
	component.SetTranscriptBounds(shapes.Rect{Row: 6, Col: 74, Rows: 3, Cols: 2})
	if got := component.Hit(12, 115); got != "" {
		t.Fatalf("old scrollbar bounds still hit %q", got)
	}
	if got := component.Hit(7, 75); got != "chat-scrollbar" {
		t.Fatalf("new scrollbar hit = %q, want chat-scrollbar", got)
	}
	if cmd := component.Update(tea.MouseWheelMsg{}); cmd != nil {
		t.Fatalf("default component update returned command")
	}
}
