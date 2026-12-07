package catalog

import "golang.org/x/sys/unix"

func moveHubFileAt(fromDir uintptr, from string, toDir uintptr, to string) error {
	return unix.Renameat2(int(fromDir), from, int(toDir), to, unix.RENAME_NOREPLACE)
}
