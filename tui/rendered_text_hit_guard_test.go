package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProductionRenderedTextHitDiscoveryIsGone(t *testing.T) {
	forbidden := []string{
		"lineNumberContainingText(",
		"lastLineNumberContainingText(",
		"renderedPlainRow(",
		"renderedButtonGroupRow(",
		"plainLineButtonHit(",
		"compatRenderedTextButtonHit(",
	}
	var offenders []string
	err := filepath.WalkDir(".", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		source := string(data)
		for _, symbol := range forbidden {
			if strings.Contains(source, symbol) {
				offenders = append(offenders, path+" uses "+symbol)
			}
		}
		if strings.Contains(source, "func (m Model) buttonHitRegistry() []buttonHit") && strings.Contains(source, "m.viewContent()") {
			offenders = append(offenders, path+" buttonHitRegistry uses m.viewContent()")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk production TUI files: %v", err)
	}
	if len(offenders) > 0 {
		t.Fatalf("production rendered-text hit discovery remains: %v", offenders)
	}
}
