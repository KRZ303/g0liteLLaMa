//go:build !windows

package supervisor

import (
	"os"
	"os/exec"
	"syscall"
)

func configureManagedProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func attachManagedProcess(_ *exec.Cmd) error {
	return nil
}

// releaseManagedProcess runs after the child has been reaped. It must never
// signal the process group: once the leader is reaped its pid is free for reuse,
// so kill(-pid) could land on an unrelated recycled group. Group termination is
// owned by the stop path, which signals while the leader is still alive.
func releaseManagedProcess(_ *exec.Cmd) {}

func interruptManagedProcess(cmd *exec.Cmd) {
	if !signalProcessGroup(cmd, syscall.SIGINT) && cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(os.Interrupt)
	}
}

func killManagedProcess(cmd *exec.Cmd) {
	if !killProcessGroup(cmd) && cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func killProcessGroup(cmd *exec.Cmd) bool {
	return signalProcessGroup(cmd, syscall.SIGKILL)
}

func signalProcessGroup(cmd *exec.Cmd, signal syscall.Signal) bool {
	if cmd == nil || cmd.Process == nil {
		return false
	}
	return syscall.Kill(-cmd.Process.Pid, signal) == nil
}
