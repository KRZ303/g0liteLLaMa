package runtimeinstaller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListPreservesIncompatibleSelectedLiteRTAndListsOtherRuntimes(t *testing.T) {
	for name, receipt := range map[string]string{
		"previous package version":     `{"schemaVersion":1,"candidate":"litert-macos-arm64","version":"0.18.1"}`,
		"malformed completion receipt": `{`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			target := writeLiteRTGenerationSelectionFixture(t, root, "litert-macos-arm64")
			completion := filepath.Join(target, liteRTCompleteMarker)
			if err := os.WriteFile(completion, []byte(receipt), 0600); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(target, "bin", "litert-lm")
			if err := os.MkdirAll(filepath.Dir(binary), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(binary, []byte("old runtime"), 0755); err != nil {
				t.Fatal(err)
			}
			llamaTarget := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
			if err := os.MkdirAll(llamaTarget, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(llamaTarget, "llama-server"), []byte("fixture"), 0755); err != nil {
				t.Fatal(err)
			}
			selector := filepath.Join(root, "litert-runtimes", ".selected")
			before := readFile(t, selector)
			installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64", InspectCommand: func(context.Context, string, []string, []string) (string, error) {
				t.Fatal("listing inspected an incompatible selected runtime")
				return "", nil
			}})
			candidates, err := installer.List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			litert := findCandidate(t, candidates, "litert-macos-arm64")
			if litert.Installed || litert.Selected || litert.UpdateState != "update-needed" || !strings.Contains(litert.Diagnostic, "generation completion receipt is invalid") {
				t.Fatalf("incompatible candidate = %#v", litert)
			}
			if llama := findCandidate(t, candidates, "macos-arm64"); !llama.Installed {
				t.Fatalf("other runtime unavailable: %#v", llama)
			}
			if _, err := installer.SelectedLiteRT(context.Background()); err == nil || !strings.Contains(err.Error(), "generation completion receipt is invalid") {
				t.Fatalf("selected execution accepted incompatible generation: %v", err)
			}
			if _, err := installer.Select(context.Background(), "litert-macos-arm64"); err == nil {
				t.Fatal("incompatible runtime was selectable")
			}
			if readFile(t, selector) != before || readFile(t, completion) != receipt || readFile(t, binary) != "old runtime" {
				t.Fatal("listing or rejection changed the selected runtime")
			}
			canceled, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := installer.List(canceled); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled list = %v", err)
			}
		})
	}
}

func TestListPreservesGenerationReceiptReadErrors(t *testing.T) {
	root := t.TempDir()
	target := writeLiteRTGenerationSelectionFixture(t, root, "litert-macos-arm64")
	completion := filepath.Join(target, liteRTCompleteMarker)
	if err := os.Remove(completion); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(completion, 0700); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64"})
	if _, err := installer.List(context.Background()); err == nil {
		t.Fatal("listing swallowed a receipt filesystem error")
	}
}
