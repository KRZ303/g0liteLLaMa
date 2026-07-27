//go:build !windows

package launchrecovery

func platformWindowsInspector() nativeWindowsInspector {
	return nil
}

func platformWindowsProcessChecker() nativeWindowsProcessChecker {
	return nil
}
