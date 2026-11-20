//go:build !darwin && !linux

package serviceconfig

import (
	"errors"
	"os"
)

func writeFile(_ string, _, _ []byte, _ os.FileMode) error {
	return errors.New("atomic service file editing is unavailable on this platform; edit the file externally")
}
