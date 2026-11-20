package serviceconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceSaveRejectsMacOSACLWithoutChangingOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/bin/chmod", "+a", "everyone allow read", path).CombinedOutput(); err != nil {
		t.Fatalf("set a test ACL: %v: %s", err, output)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, []byte("old"), []byte("new"), 0600); err == nil || !strings.Contains(err.Error(), "macOS service file ACL") {
		t.Fatalf("expected a diagnostic for the macOS ACL, got %v", err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("rejected save replaced the original: %v", err)
	}
	assertFileContents(t, path, "old")
}

func TestServiceSaveRejectsInheritedMacOSACLOnRecoveryDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/bin/chmod", "+a", "everyone allow list,search,directory_inherit", dir).CombinedOutput(); err != nil {
		t.Fatalf("set an inheritable test ACL: %v: %s", err, output)
	}
	if err := writeFile(path, []byte("old"), []byte("new"), 0600); err == nil || !strings.Contains(err.Error(), "macOS service file ACL") {
		t.Fatalf("expected a diagnostic for the inherited macOS ACL, got %v", err)
	}
	assertFileContents(t, path, "old")
	remaining, err := os.ReadDir(dir)
	if err != nil || len(remaining) != 1 {
		t.Fatalf("ACL rejection left a recovery entry: %v, %v", remaining, err)
	}
}
