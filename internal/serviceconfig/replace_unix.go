//go:build darwin || linux

package serviceconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func writeFile(path string, original, replacement []byte, mode os.FileMode) error {
	return replaceFile(path, original, replacement, mode, exchangeFiles)
}

func replaceFile(path string, original, replacement []byte, mode os.FileMode, exchange func(string, string) error) error {
	if mode.Perm()&0222 == 0 {
		return errors.New("service file is read-only")
	}
	// Renaming a directory entry would otherwise bypass write access to the file.
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOENT) {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("open service file for editing: %w", err)
	}
	current := os.NewFile(uintptr(fd), path)
	defer current.Close()
	info, access, err := fileAccess(current)
	if err != nil {
		return err
	}
	if info.Mode() != mode {
		return ErrConflict
	}

	directory, err := os.MkdirTemp(filepath.Dir(path), ".g0litellama-recovery-*")
	if err != nil {
		return fmt.Errorf("create service file recovery directory: %w", err)
	}
	recovery := filepath.Join(directory, filepath.Base(path))
	keepRecovery := false
	defer func() {
		if !keepRecovery {
			_ = os.Remove(recovery)
			_ = os.Remove(directory)
		}
	}()
	if err := checkRecoveryDirectory(directory); err != nil {
		return err
	}
	staged, err := os.OpenFile(recovery, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create replacement service file: %w", err)
	}
	defer staged.Close()
	if err := stageReplacement(staged, replacement, mode, access); err != nil {
		return err
	}
	submitted, err := staged.Stat()
	if err != nil {
		return err
	}
	submittedAtPath := func() bool {
		latest, err := os.Lstat(path)
		return err == nil && os.SameFile(submitted, latest)
	}

	check := func(checkPath string) error {
		latest, err := os.Lstat(checkPath)
		if errors.Is(err, os.ErrNotExist) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if !os.SameFile(info, latest) {
			return ErrConflict
		}
		data, err := io.ReadAll(io.NewSectionReader(current, 0, maxFileBytes+1))
		if err != nil {
			return err
		}
		latest, latestAccess, err := fileAccess(current)
		if err != nil {
			return err
		}
		if !bytes.Equal(original, data) || latest.Mode() != mode || latest.ModTime() != info.ModTime() || !access.equal(latestAccess) {
			return ErrConflict
		}
		return nil
	}
	if err := check(path); err != nil {
		return err
	}
	if err := exchange(path, recovery); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrConflict
		}
		return fmt.Errorf("atomically exchange the service file: %w", err)
	}
	// shortcut: exchange has no compare-and-swap predicate; retain both versions
	// after a failed publication until editors can share a locking protocol.
	recoverVersions := func(err error) error {
		keepRecovery = true
		draft, draftErr := saveRecoveryDraft(directory, replacement)
		if draftErr != nil {
			return fmt.Errorf("%w: %v. The displaced version is at %q. Could not save a separate copy of the submitted version: %v. Inspect the service file before retrying or restarting", ErrConflict, err, recovery, draftErr)
		}
		return fmt.Errorf("%w: %v. The submitted version is at %q. The displaced version is at %q. Review both versions and the service file before retrying or restarting", ErrConflict, err, draft, recovery)
	}
	if err := check(recovery); err != nil {
		return recoverVersions(fmt.Errorf("could not verify the displaced file: %w", err))
	}
	if !submittedAtPath() {
		return recoverVersions(errors.New("the service path changed after the exchange"))
	}
	err = publishReplacement(staged, mode, access)
	if err == nil && submittedAtPath() {
		return nil
	}
	if err == nil {
		err = errors.New("the service path changed during publication")
	}
	if sealErr := sealReplacement(staged); sealErr != nil {
		err = errors.Join(err, fmt.Errorf("could not seal the submitted file: %w", sealErr))
	}
	return recoverVersions(err)
}

func saveRecoveryDraft(directory string, replacement []byte) (string, error) {
	file, err := os.CreateTemp(directory, "submitted-*.json")
	if err != nil {
		return "", err
	}
	_, err = file.Write(replacement)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func checkRecoveryDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	info, err := directory.Stat()
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("service file recovery directory is not private")
	}
	return checkPlatformAccess(directory, info.Sys().(*syscall.Stat_t))
}

type accessMetadata struct {
	uid, gid uint32
	attrs    map[string]string
}

func (a accessMetadata) equal(b accessMetadata) bool {
	return a.uid == b.uid && a.gid == b.gid && maps.Equal(a.attrs, b.attrs)
}

func fileAccess(file *os.File) (os.FileInfo, accessMetadata, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, accessMetadata{}, err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || stat.Nlink != 1 {
		return nil, accessMetadata{}, errors.New("saving requires a regular service file with one hard link")
	}
	if err := checkPlatformAccess(file, stat); err != nil {
		return nil, accessMetadata{}, err
	}
	fd := int(file.Fd())
	names, err := readXattr(func(buf []byte) (int, error) { return unix.Flistxattr(fd, buf) })
	if err != nil {
		return nil, accessMetadata{}, fmt.Errorf("read service file attributes: %w", err)
	}
	attrs := make(map[string]string)
	for name := range strings.SplitSeq(string(names), "\x00") {
		if name == "" {
			continue
		}
		value, err := readXattr(func(buf []byte) (int, error) { return unix.Fgetxattr(fd, name, buf) })
		if err != nil {
			return nil, accessMetadata{}, fmt.Errorf("read service file attribute %q: %w", name, err)
		}
		attrs[name] = string(value)
	}
	return info, accessMetadata{uid: stat.Uid, gid: stat.Gid, attrs: attrs}, nil
}

func readXattr(read func([]byte) (int, error)) ([]byte, error) {
	size, err := read(nil)
	if err != nil || size == 0 {
		return nil, err
	}
	if size > maxFileBytes {
		return nil, errors.New("service file attribute exceeds the size limit")
	}
	data := make([]byte, size)
	size, err = read(data)
	if err != nil {
		return nil, err
	}
	return data[:size], nil
}

func stageReplacement(file *os.File, replacement []byte, mode os.FileMode, access accessMetadata) error {
	_, initial, err := fileAccess(file)
	if err != nil {
		return err
	}
	if _, err := file.Write(replacement); err != nil {
		return err
	}
	if initial.uid != access.uid || initial.gid != access.gid {
		if err := file.Chown(int(access.uid), int(access.gid)); err != nil {
			return fmt.Errorf("preserve service file owner and group: %w", err)
		}
	}
	fd := int(file.Fd())
	for name := range initial.attrs {
		if _, ok := access.attrs[name]; !ok {
			if err := unix.Fremovexattr(fd, name); err != nil {
				return fmt.Errorf("remove inherited service file attribute %q: %w", name, err)
			}
		}
	}
	for name, value := range access.attrs {
		if previous, ok := initial.attrs[name]; ok && previous == value {
			continue
		}
		if err := unix.Fsetxattr(fd, name, []byte(value), 0); err != nil {
			return fmt.Errorf("preserve service file attribute %q: %w", name, err)
		}
	}
	if err := file.Chmod(mode); err != nil {
		return fmt.Errorf("preserve service file mode: %w", err)
	}
	if err := verifyReplacementAccess(file, mode, access); err != nil {
		return err
	}
	// Exchange the replacement with access disabled until the displaced file is verified.
	if err := sealReplacement(file); err != nil {
		return fmt.Errorf("seal replacement service file: %w", err)
	}
	return file.Sync()
}

func sealReplacement(file *os.File) error {
	if err := file.Chmod(0); err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0 {
		return errors.New("could not disable access to the submitted file")
	}
	return nil
}

func publishReplacement(file *os.File, mode os.FileMode, access accessMetadata) error {
	if err := file.Chmod(mode); err != nil {
		return fmt.Errorf("restore service file mode: %w", err)
	}
	if err := verifyReplacementAccess(file, mode, access); err != nil {
		return err
	}
	return file.Sync()
}

func verifyReplacementAccess(file *os.File, mode os.FileMode, access accessMetadata) error {
	info, actual, err := fileAccess(file)
	if err != nil {
		return err
	}
	if info.Mode() != mode || !access.equal(actual) {
		return errors.New("could not preserve service file access metadata")
	}
	return nil
}
