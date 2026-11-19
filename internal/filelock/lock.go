// Package filelock owns process locks that release when their files close.
package filelock

import (
	"errors"
	"fmt"
	"os"
)

// Acquire locks path exclusively. Close the returned file to release the lock.
// Keep the lock file in place so other processes lock the same file.
func Acquire(path string, wait bool) (*os.File, error) {
	file, err := openLockFile(path)
	if err != nil {
		return nil, fmt.Errorf("open lock file %q: %w", path, err)
	}
	if err := lockFile(file, wait); err != nil {
		return nil, errors.Join(fmt.Errorf("acquire lock file %q: %w", path, err), file.Close())
	}
	return file, nil
}
