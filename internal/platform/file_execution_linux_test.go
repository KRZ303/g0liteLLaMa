package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRuntimeFolderRejectsNoexecFilesystem(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const sharedMemory = "/dev/shm"
	var fs unix.Statfs_t
	if err := unix.Statfs(sharedMemory, &fs); err != nil || fs.Flags&unix.ST_NOEXEC == 0 {
		t.Skip("no noexec mount at /dev/shm")
	}
	parent, err := os.MkdirTemp(sharedMemory, "g0litellama-noexec-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(parent) })
	next := filepath.Join(parent, "runtimes")
	service := NewHostConfigurationService(HostConfigurationOptions{})
	if _, err := service.Update(HostConfigurationUpdate{RuntimeFolder: &next}); err == nil || !strings.Contains(err.Error(), "does not permit file execution") {
		t.Fatalf("save runtime folder: got %v, want execution rejection", err)
	}
}
