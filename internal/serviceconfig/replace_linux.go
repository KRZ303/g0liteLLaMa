package serviceconfig

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func exchangeFiles(path, recovery string) error {
	return unix.Renameat2(unix.AT_FDCWD, path, unix.AT_FDCWD, recovery, unix.RENAME_EXCHANGE)
}

func checkPlatformAccess(_ *os.File, _ *syscall.Stat_t) error {
	return nil
}
