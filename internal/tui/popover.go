package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"g0litellama/internal/tui/shapes"
	"github.com/charmbracelet/x/ansi"
)

// Popover renders a bounded overlay panel anchored to a source rect.
// Zero value is not ready to use; call Layout first.
type Popover struct {
	Title  string
	Body   string // rendered body (caller builds this)
	Width  int    // desired width
	Height int    // number of body lines

	// computed by Layout
	Rect shapes.Rect // final position and size inside the viewport
}

// Layout computes the popover position anchored below the anchor rect,
// clamped inside the viewport. Call after setting Title, Body lines, Width.
func (p *Popover) Layout(anchor shapes.Rect, viewport shapes.Rect) {
	p.Width = clampInt(p.Width, 20, viewport.Cols-4)

	// Rendered height = top border (1) + title bar (1) + body + bottom border (1)
	r := shapes.Rect{
		Row:  anchor.Bottom(),
		Col:  anchor.Col,
		Rows: p.Height + 3,
		Cols: p.Width + 2,
	}

	// If it would extend below viewport, place above anchor instead.
	if r.Bottom() > viewport.Bottom() && anchor.Row-r.Rows >= viewport.Row {
		r.Row = anchor.Row - r.Rows
	}

	// Clamp inside viewport.
	r = r.Clamp(viewport)

	p.Rect = r
}

// Contains reports whether p is inside the popover's bounding rect.
func (p *Popover) Contains(point shapes.Point) bool {
	return p.Rect.Contains(point)
}

// CloseHitTarget returns a hit target for the close button at the top-right
// of the popover. The action string is "popover-close".
func (p *Popover) CloseHitTarget() HitTarget {
	return HitTarget{
		Rect: shapes.Rect{
			Row:  p.Rect.Row + 1,
			Col:  p.Rect.Right() - 4,
			Rows: 1,
			Cols: 3,
		},
		Action: "popover-close",
	}
}

// Apply overlays the rendered popover onto the base view string.
func (p *Popover) Apply(base string) string {
	if p.Rect.Rows <= 0 || p.Rect.Cols <= 0 {
		return base
	}
	block := p.Render()
	return overlayBlock(base, block, p.Rect.Row, p.Rect.Col)
}

// Render returns the styled popover block (border + title + body).
func (p *Popover) Render() string {
	title := p.Title
	if title == "" {
		title = "Popup"
	}
	innerW := p.Width
	titleText := " " + truncateToWidth(title, maxInt(0, innerW-6))
	titleText += strings.Repeat(" ", maxInt(1, innerW-lipgloss.Width(titleText)-3)) + "[X]"
	titleText = truncateToWidth(titleText, innerW)
	titleBar := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color(win98ActiveTitleText)).
		Background(lipgloss.Color(win98ActiveTitle)).
		Width(innerW).
		Render(titleText)

	lightBorder := lipgloss.NewStyle().
		Foreground(lipgloss.Color(win98ButtonLight)).
		Background(lipgloss.Color(win98ButtonFace))
	darkBorder := lipgloss.NewStyle().
		Foreground(lipgloss.Color(win98ButtonDark)).
		Background(lipgloss.Color(win98ButtonFace))
	topBorder := lightBorder.Render("┌"+strings.Repeat("─", innerW)) + darkBorder.Render("┐")
	botBorder := lightBorder.Render("└") + darkBorder.Render(strings.Repeat("─", innerW)+"┘")
	frameLine := func(content string) string {
		return lightBorder.Render("│") + content + darkBorder.Render("│")
	}

	bodyLines := strings.Split(p.Body, "\n")
	padded := make([]string, 0, p.Height)
	for _, line := range bodyLines {
		content := lipgloss.NewStyle().
			Foreground(lipgloss.Color(win98WindowText)).
			Background(lipgloss.Color(win98ButtonFace)).
			Width(innerW).
			Render(truncateToWidth(line, innerW))
		padded = append(padded, frameLine(content))
	}
	for len(padded) < p.Height {
		content := lipgloss.NewStyle().
			Background(lipgloss.Color(win98ButtonFace)).
			Width(innerW).
			Render("")
		padded = append(padded, frameLine(content))
	}

	all := append([]string{topBorder, frameLine(titleBar)}, padded...)
	all = append(all, botBorder)
	return strings.Join(all, "\n")
}

// overlayBlock overlays block string onto base at given (row, col).
// This replaces the old top-level overlayBlock function (now a Popover helper).
func overlayBlock(base string, block string, row int, column int) string {
	lines := strings.Split(base, "\n")
	blockLines := strings.Split(block, "\n")
	if len(blockLines) == 0 {
		return base
	}
	for index, blockLine := range blockLines {
		targetRow := row + index
		if targetRow >= 0 && targetRow < len(lines) {
			lines[targetRow] = overlayLine(lines[targetRow], blockLine, column)
		}
	}
	return strings.Join(lines, "\n")
}

// overlayLine is the line-level overlay used by overlayBlock.
func overlayLine(base string, block string, column int) string {
	if column < 0 {
		column = 0
	}
	baseWidth := ansi.StringWidth(base)
	prefix := ansi.Cut(base, 0, minInt(column, baseWidth))
	for ansi.StringWidth(prefix) < column {
		prefix += " "
	}
	blockWidth := lipgloss.Width(block)
	suffix := ""
	suffixStart := column + blockWidth
	if suffixStart < baseWidth {
		suffix = ansi.Cut(base, suffixStart, baseWidth)
	}
	return prefix + block + suffix
}
