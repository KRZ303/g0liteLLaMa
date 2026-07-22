package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"g0litellama/internal/tui/shapes"
)

// Component is the minimal boundary for migrated TUI regions.
type Component interface {
	Layout(shapes.Rect)
	Bounds() shapes.Rect
	Hit(row, col int) string
	Update(tea.Msg) tea.Cmd
	View() string
}

// HitTarget registers a clickable region with an action identifier.
// The action string is passed to the handler so Model can dispatch behavior
// without parsing rendered text.
type HitTarget struct {
	Rect   shapes.Rect
	Action string // e.g. "scrollbar-up", "popover-close", "sample-value"
}

// HitRegistry is a set of registered clickable regions.
// Zero value is ready to use.
type HitRegistry struct {
	targets []HitTarget
}

type Frame struct {
	Content string
	Width   int
	Height  int
	Hits    []buttonHit
}

func (r *HitRegistry) Add(rect shapes.Rect, action string) {
	r.targets = append(r.targets, HitTarget{Rect: rect, Action: action})
}

func (r *HitRegistry) Reset() {
	r.targets = r.targets[:0]
}

// Hit returns the action string for the first target that contains p,
// or empty string if no target matches.
func (r *HitRegistry) Hit(row, col int) string {
	p := shapes.Point{Row: row, Col: col}
	for _, t := range r.targets {
		if t.Rect.Contains(p) {
			return t.Action
		}
	}
	return ""
}

// Button renders one clickable shell control and owns its hit rectangle.
type Button struct {
	Label       string
	Action      string
	Payload     string
	State       actionButtonState
	Plain       bool
	JoinedLeft  bool
	JoinedRight bool
}

func (b Button) View(palette tuiPalette) string {
	label := strings.TrimSpace(b.Label)
	left, right := "[", "]"
	if b.JoinedLeft {
		left = ""
	}
	if b.JoinedRight {
		right = " "
	}
	if b.State.MaxWidth > 0 {
		innerWidth := b.State.MaxWidth - lipgloss.Width(left) - lipgloss.Width(right)
		if innerWidth <= 0 {
			return ""
		}
		label = truncateToWidth(label, innerWidth)
	}
	if label == "" {
		return ""
	}
	if b.Plain {
		return lipgloss.NewStyle().
			Faint(true).
			Foreground(lipgloss.Color(palette.footerFG)).
			Background(lipgloss.Color(palette.footerBG)).
			Render(label)
	}

	body := lipgloss.NewStyle().
		Foreground(lipgloss.Color(win98WindowText)).
		Background(lipgloss.Color(win98ButtonFace))
	switch {
	case b.State.Disabled:
		body = body.
			Faint(true).
			Foreground(lipgloss.Color(win98MutedText))
	case b.State.Pressed || b.State.Selected:
		body = body.Bold(true)
	case b.State.Focused:
		body = body.Bold(true)
	}
	return body.Render(left + label + right)
}

func (b Button) Width(palette tuiPalette) int {
	return lipgloss.Width(b.View(palette))
}

type ButtonPlacement struct {
	Button Button
	Row    int
	Start  int
	End    int
}

func (p ButtonPlacement) Hit() buttonHit {
	return buttonHit{
		action:  p.Button.Action,
		row:     p.Row,
		start:   p.Start,
		end:     p.End,
		payload: p.Button.Payload,
	}
}

// ButtonGroup lays out shell buttons and returns matching hit rectangles.
type ButtonGroup struct {
	Buttons  []Button
	Palette  tuiPalette
	Row      int
	Col      int
	MaxWidth int
	Gap      string
}

func (g ButtonGroup) View() (string, []ButtonPlacement) {
	gap := g.Gap
	if gap == "" {
		gap = " "
	}
	renderedGap := lipgloss.NewStyle().Background(lipgloss.Color(win98ButtonFace)).Render(gap)
	gapWidth := lipgloss.Width(gap)
	var line strings.Builder
	pos := g.Col
	placements := make([]ButtonPlacement, 0, len(g.Buttons))
	for _, button := range g.Buttons {
		rendered := button.View(g.Palette)
		width := lipgloss.Width(rendered)
		if width <= 0 {
			continue
		}
		joined := len(placements) > 0 && (button.JoinedLeft || placements[len(placements)-1].Button.JoinedRight)
		extra := width
		if line.Len() > 0 && !joined {
			extra += gapWidth
		}
		if g.MaxWidth > 0 && pos-g.Col+extra > g.MaxWidth {
			break
		}
		if line.Len() > 0 && !joined {
			line.WriteString(renderedGap)
			pos += gapWidth
		}
		start := pos
		line.WriteString(rendered)
		pos += width
		placements = append(placements, ButtonPlacement{
			Button: button,
			Row:    g.Row,
			Start:  start,
			End:    pos,
		})
	}
	return line.String(), placements
}

type chatComponent struct {
	bounds           shapes.Rect
	transcriptBounds shapes.Rect
	hits             HitRegistry
	view             string
}

func (c *chatComponent) Layout(bounds shapes.Rect) {
	c.bounds = bounds
	c.transcriptBounds = shapes.Rect{}
	c.hits.Reset()
}

func (c *chatComponent) Bounds() shapes.Rect {
	return c.bounds
}

func (c *chatComponent) SetTranscriptBounds(bounds shapes.Rect) {
	c.transcriptBounds = bounds
	c.hits.Add(bounds, "chat-scrollbar")
}

func (c *chatComponent) TranscriptBounds() shapes.Rect {
	return c.transcriptBounds
}

func (c *chatComponent) Hit(row, col int) string {
	if action := c.hits.Hit(row, col); action != "" {
		return action
	}
	if c.bounds.Contains(shapes.Point{Row: row, Col: col}) {
		return "chat"
	}
	return ""
}

func (c *chatComponent) Update(tea.Msg) tea.Cmd {
	return nil
}

func (c *chatComponent) SetView(view string) {
	c.view = view
}

func (c *chatComponent) View() string {
	return c.view
}
