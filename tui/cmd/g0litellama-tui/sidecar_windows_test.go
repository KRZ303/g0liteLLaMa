//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"testing"
)

// TestConfigureSidecarProcessSetsProcessGroup unit-tests the Windows kill
// strategy: the child is created in a new process group so it can be killed
// independently of the parent console.
func TestConfigureSidecarProcessSetsProcessGroup(t *testing.T) {
	t.Parallel()

	cmd := exec.Command("cmd", "/c", "exit")
	configureSidecarProcess(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("configureSidecarProcess did not set SysProcAttr")
	}
	if cmd.SysProcAttr.CreationFlags&syscall.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Fatalf("CREATE_NEW_PROCESS_GROUP not set: %x", cmd.SysProcAttr.CreationFlags)
	}
}

func TestKillSidecarProcessTreeNilSafe(t *testing.T) {
	t.Parallel()
	killSidecarProcessTree(nil)
	killSidecarProcessTree(&exec.Cmd{})
}
