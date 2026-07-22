//go:build !windows

package supervisor

import "syscall"

func processExists(pid int) bool {
	return syscall.Kill(pid, 0) != syscall.ESRCH
}

func killProcess(pid int) {
	_ = syscall.Kill(pid, syscall.SIGKILL)
}
