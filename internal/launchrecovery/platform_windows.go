//go:build windows

package launchrecovery

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

func platformWindowsInspector() nativeWindowsInspector {
	return func(ctx context.Context, evidence Evidence) (Evidence, error) {
		output, err := runCommand(ctx, "netstat.exe", "-ano", "-p", "tcp")
		if err != nil {
			return evidence, nil
		}
		pid := parseWindowsNetstatPID(string(output), evidence.Port)
		if pid <= 0 {
			return evidence, nil
		}
		executable, err := windowsExecutablePath(pid)
		if err != nil {
			return evidence, nil
		}
		evidence.PID = pid
		evidence.ProcessGroup = pid
		evidence.Command = executable
		return evidence, nil
	}
}

func platformWindowsProcessChecker() nativeWindowsProcessChecker {
	return func(ctx context.Context, evidence Evidence) (bool, error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(evidence.PID))
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		defer windows.CloseHandle(handle)
		switch result, err := windows.WaitForSingleObject(handle, 0); {
		case err != nil:
			return false, err
		case result == uint32(windows.WAIT_TIMEOUT):
			return true, nil
		default:
			return false, nil
		}
	}
}

func parseWindowsNetstatPID(output string, port int) int {
	found := 0
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 5 || !strings.EqualFold(fields[0], "TCP") {
			continue
		}
		_, localPort, err := net.SplitHostPort(fields[1])
		if err != nil {
			continue
		}
		_, remotePort, err := net.SplitHostPort(fields[2])
		if err != nil || remotePort != "0" {
			continue
		}
		currentPort, err := strconv.Atoi(localPort)
		if err != nil || currentPort != port {
			continue
		}
		pid, err := strconv.Atoi(fields[4])
		if err != nil || pid <= 0 || found != 0 && found != pid {
			return 0
		}
		found = pid
	}
	return found
}

func windowsExecutablePath(pid int) (string, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)
	buffer := make([]uint16, windows.MAX_PATH)
	for {
		size := uint32(len(buffer))
		err = windows.QueryFullProcessImageName(handle, 0, &buffer[0], &size)
		if err == nil {
			return windows.UTF16ToString(buffer[:size]), nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || len(buffer) >= 32768 {
			return "", err
		}
		buffer = make([]uint16, len(buffer)*2)
	}
}
