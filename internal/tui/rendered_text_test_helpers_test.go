package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func lineNumberContainingText(view string, text string) int {
	for row, line := range strings.Split(view, "\n") {
		if strings.Contains(ansi.Strip(line), text) {
			return row
		}
	}
	return -1
}

func lastLineNumberContainingText(view string, text string) int {
	lines := strings.Split(view, "\n")
	for row := len(lines) - 1; row >= 0; row-- {
		if strings.Contains(ansi.Strip(lines[row]), text) {
			return row
		}
	}
	return -1
}

func wizardOptionRow(view string, label string) (int, bool) {
	lines := strings.Split(view, "\n")
	start := lineNumberContainingText(view, "CLI Options")
	if start < 0 {
		start = 0
	}
	for row := start; row < len(lines); row++ {
		for _, field := range strings.Fields(ansi.Strip(lines[row])) {
			if strings.Trim(field, "[]") == label {
				return row, true
			}
		}
	}
	return 0, false
}
