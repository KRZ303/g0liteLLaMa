//go:build darwin || linux

package serviceconfig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestServiceSavePreservesDisplacedEditorChanges(t *testing.T) {
	for _, method := range []string{"rename", "open descriptor", "chmod", "rename after exchange"} {
		t.Run(method, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			mode := os.FileMode(0644)
			if err := os.WriteFile(path, []byte("old"), mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			editor, err := os.OpenFile(path, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer editor.Close()
			var recovery string
			err = replaceFile(path, []byte("old"), []byte("new"), mode, func(_, target string) error {
				recovery = target
				assertFileMode(t, recovery, 0)
				assertFileMode(t, filepath.Dir(recovery), 0700)
				switch method {
				case "rename":
					edit := path + ".editor"
					if err := os.WriteFile(edit, []byte("editor"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(edit, path); err != nil {
						t.Fatal(err)
					}
				case "open descriptor":
					if _, err := editor.WriteAt([]byte("editor"), 0); err != nil {
						t.Fatal(err)
					}
				case "chmod":
					if err := editor.Chmod(0600); err != nil {
						t.Fatal(err)
					}
				}
				if err := exchangeFiles(path, target); err != nil {
					return err
				}
				assertFileMode(t, path, 0)
				if method == "rename after exchange" {
					edit := path + ".editor"
					if err := os.WriteFile(edit, []byte("editor"), 0600); err != nil {
						t.Fatal(err)
					}
					return os.Rename(edit, path)
				}
				return nil
			})
			if !errors.Is(err, ErrConflict) || recovery == "" || !strings.Contains(err.Error(), recovery) {
				t.Fatalf("expected a conflict with a recovery path, got %v", err)
			}
			drafts, matchErr := filepath.Glob(filepath.Join(filepath.Dir(recovery), "submitted-*.json"))
			if matchErr != nil || len(drafts) != 1 || !strings.Contains(err.Error(), drafts[0]) {
				t.Fatalf("expected the conflict to name a saved draft, got %v and %v", err, drafts)
			}
			assertFileMode(t, drafts[0], 0600)
			assertFileContents(t, drafts[0], "new")
			if method == "rename after exchange" {
				if !strings.Contains(err.Error(), "service path changed after the exchange") {
					t.Fatalf("expected a conflict after external replacement, got %v", err)
				}
				assertFileMode(t, path, 0600)
				assertFileContents(t, path, "editor")
				assertFileContents(t, recovery, "old")
				return
			}
			assertFileMode(t, path, 0)
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			assertFileContents(t, path, "new")
			if method == "chmod" {
				assertFileContents(t, recovery, "old")
				assertFileMode(t, recovery, 0600)
			} else {
				assertFileContents(t, recovery, "editor")
			}
		})
	}
}

func assertFileMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != mode {
		t.Fatalf("%s mode = %v, %v, want %o", path, info, err, mode)
	}
}

func TestServiceSaveRequiresSafeAtomicExchange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(path, []byte("old"), []byte("new"), 0600, func(string, string) error {
		return unix.EOPNOTSUPP
	}); !errors.Is(err, unix.EOPNOTSUPP) {
		t.Fatalf("unsupported exchange = %v", err)
	}
	assertFileContents(t, path, "old")
	remaining, err := os.ReadDir(dir)
	if err != nil || len(remaining) != 1 {
		t.Fatalf("unsupported exchange left a staged file: %v, %v", remaining, err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Link(path, alias); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, []byte("old"), []byte("new"), 0600); err == nil {
		t.Fatal("save replaced a file with multiple hard links")
	}
	assertFileContents(t, path, "old")
	assertFileContents(t, alias, "old")
}

func TestServiceSaveNeedsWriteAccessToTheExistingFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires an unprivileged file owner")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	original := []byte("old")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	// The service owns the file with read-only owner permissions. A group
	// write bit still exists, and the service can write to the parent directory.
	if err := os.Chmod(path, 0464); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, original, []byte("new"), 0464); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("write bypassed effective config permissions: %v", err)
	}
	assertFileContents(t, path, "old")
}

func assertFileContents(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != expected {
		t.Fatalf("%s = %q, %v, want %q", path, data, err, expected)
	}
}
