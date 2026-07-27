//go:build darwin || linux

package main

import (
	"os/exec"
	"syscall"
)

func configureSidecarProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// signalSidecarProcessTree asks the child group to exit. The core installs
// signal.NotifyContext for SIGTERM, so this is what drives its graceful
// teardown; killSidecarProcessTree is the escalation when it is ignored.
func signalSidecarProcessTree(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}

func killSidecarProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
