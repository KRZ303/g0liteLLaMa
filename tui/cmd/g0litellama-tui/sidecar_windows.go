//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

func configureSidecarProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP
}

// signalSidecarProcessTree terminates the whole tree. Windows has no SIGTERM,
// and a CREATE_NEW_PROCESS_GROUP child cannot be reached by killing the parent
// handle alone, so the managed runtime grandchild only dies via taskkill /T.
// That makes the "graceful" phase inherently forceful here: the core gets no
// chance to run closeManagedRunners, but taskkill reaps the runtime directly.
func signalSidecarProcessTree(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return exec.Command("taskkill", taskkillTreeArgs(cmd.Process.Pid)...).Run()
}

// killSidecarProcessTree is the fallback for a machine without taskkill; it can
// only reach the direct child.
func killSidecarProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := exec.Command("taskkill", taskkillTreeArgs(cmd.Process.Pid)...).Run(); err == nil {
		return
	}
	_ = cmd.Process.Kill()
}
