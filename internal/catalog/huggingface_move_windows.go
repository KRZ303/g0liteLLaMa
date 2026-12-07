package catalog

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func moveHubFileAt(fromDir uintptr, from string, toDir uintptr, to string) error {
	objectName, err := windows.NewNTUnicodeString(from)
	if err != nil {
		return err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(fromDir),
		ObjectName:    objectName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var source windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&source, windows.SYNCHRONIZE|windows.DELETE, &attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_NON_DIRECTORY_FILE, 0, 0)
	if err != nil {
		return hubWindowsError(err)
	}
	defer windows.CloseHandle(source)

	// Use the original rename class with ReplaceIfExists set to zero.
	// This class works on FAT and network drives without POSIX extensions.
	var info struct {
		ReplaceIfExists uint32
		RootDirectory   windows.Handle
		FileNameLength  uint32
		FileName        [256]uint16
	}
	name, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	if len(name) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	info.RootDirectory = windows.Handle(toDir)
	info.FileNameLength = uint32((len(name) - 1) * 2)
	copy(info.FileName[:], name)
	return hubWindowsError(windows.NtSetInformationFile(source, &status, (*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)), windows.FileRenameInformation))
}

func hubWindowsError(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
