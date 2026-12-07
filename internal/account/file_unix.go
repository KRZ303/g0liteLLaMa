//go:build darwin || linux

package account

import (
	"os"

	"golang.org/x/sys/unix"
)

func openPrivate(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := verifyPrivate(fd); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

func verifyPrivateFile(file *os.File) error {
	return verifyPrivate(int(file.Fd()))
}

func verifyPrivate(fd int) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Mode&0o077 != 0 || stat.Uid != uint32(os.Geteuid()) {
		return errNotPrivate
	}
	return nil
}

func createPrivateTemp(dir string) (*os.File, error) {
	return os.CreateTemp(dir, ".account-*")
}
