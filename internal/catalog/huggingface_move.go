//go:build darwin || linux || windows

package catalog

import (
	"os"
	"path/filepath"
)

// Scope both parent handles to the configured model folder before moving.
func moveModelFile(root *os.Root, staged, target string) error {
	sourceDir, err := root.Open(filepath.Dir(staged))
	if err != nil {
		return err
	}
	defer sourceDir.Close()
	targetDir, err := root.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer targetDir.Close()
	return moveHubFileAt(sourceDir.Fd(), filepath.Base(staged), targetDir.Fd(), filepath.Base(target))
}
