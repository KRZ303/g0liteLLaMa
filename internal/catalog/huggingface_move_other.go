//go:build !darwin && !linux && !windows

package catalog

import "os"

func moveModelFile(root *os.Root, staged, target string) error {
	return root.Link(staged, target)
}
