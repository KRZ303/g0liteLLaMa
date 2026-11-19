package platform

import "golang.org/x/sys/unix"

func checkFileExecution(path string) error {
	var fs unix.Statfs_t
	if err := unix.Statfs(path, &fs); err != nil {
		return err
	}
	if fs.Flags&unix.MNT_NOEXEC != 0 {
		return unix.EACCES
	}
	return unix.Access(path, unix.X_OK)
}
