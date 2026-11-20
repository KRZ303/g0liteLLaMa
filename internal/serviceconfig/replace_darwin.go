package serviceconfig

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func exchangeFiles(path, recovery string) error {
	return unix.RenamexNp(path, recovery, unix.RENAME_SWAP)
}

func checkPlatformAccess(file *os.File, stat *syscall.Stat_t) error {
	if stat.Flags != 0 {
		return errors.New("cannot safely preserve macOS service file flags; edit the file externally")
	}
	// The ACL is protected and does not appear in listxattr.
	query := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_RETURNED_ATTRS | unix.ATTR_CMN_EXTENDED_SECURITY}
	var response [32]byte
	_, _, err := syscall.Syscall6(unix.SYS_FGETATTRLIST, file.Fd(), uintptr(unsafe.Pointer(&query)), uintptr(unsafe.Pointer(&response)), uintptr(len(response)), 0, 0)
	if err != 0 {
		return fmt.Errorf("check macOS service file ACL: %w", err)
	}
	// The length word precedes the returned common attribute bitmap.
	if binary.NativeEndian.Uint32(response[4:8])&unix.ATTR_CMN_EXTENDED_SECURITY != 0 {
		return errors.New("cannot safely preserve a macOS service file ACL; edit the file externally")
	}
	return nil
}
