package apiclient_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestApiclientDoesNotImportInternal enforces the package boundary from the
// spec: pkg/apiclient production (non-_test) code must import only stdlib and
// public packages, never g0litellama/internal/... A future external TUI module
// imports this package, so an internal dependency would make it unbuildable.
//
// Test files (_test.go) are exempt: contract tests legitimately drive the real
// internal/server over httptest.
func TestApiclientDoesNotImportInternal(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read apiclient package: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(".", name)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports in %s: %v", name, err)
		}
		for _, importSpec := range file.Imports {
			imported := strings.Trim(importSpec.Path.Value, `"`)
			if imported == "g0litellama/internal" || strings.HasPrefix(imported, "g0litellama/internal/") {
				t.Errorf("%s imports forbidden internal package %q", name, imported)
			}
		}
	}
}
