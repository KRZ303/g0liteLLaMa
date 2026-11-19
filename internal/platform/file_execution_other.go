//go:build !darwin && !linux && !windows

package platform

func checkFileExecution(string) error {
	return nil
}
