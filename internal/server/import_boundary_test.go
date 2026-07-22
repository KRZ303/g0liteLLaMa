package server

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServerDoesNotImportTUIPackages(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read server package: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(".", entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports in %s: %v", entry.Name(), err)
		}
		for _, importSpec := range file.Imports {
			path := strings.Trim(importSpec.Path.Value, `"`)
			if path == "g0litellama/internal/tui" || strings.HasPrefix(path, "g0litellama/internal/tui/") {
				t.Fatalf("%s imports internal TUI package %q", entry.Name(), path)
			}
		}
	}
}
