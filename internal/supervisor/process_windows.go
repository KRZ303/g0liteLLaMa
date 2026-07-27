//go:build windows

package supervisor

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var managedJobs sync.Map

func configureManagedProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
}

func attachManagedProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	managedJobs.Store(cmd, job)
	return nil
}

// releaseManagedProcess runs after the child has been reaped. Closing the job
// handle is bookkeeping, not a signal, so it stays safe post-reap.
func releaseManagedProcess(cmd *exec.Cmd) {
	if job, ok := managedJobs.LoadAndDelete(cmd); ok {
		_ = windows.CloseHandle(job.(windows.Handle))
	}
}

func interruptManagedProcess(cmd *exec.Cmd) {
	killManagedProcess(cmd)
}

func killManagedProcess(cmd *exec.Cmd) {
	if job, ok := managedJobs.Load(cmd); ok {
		_ = windows.TerminateJobObject(job.(windows.Handle), 1)
		return
	}
	// Fallback for environments where job-object setup was unavailable.
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
