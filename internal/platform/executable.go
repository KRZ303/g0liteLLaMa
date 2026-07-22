package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func ResolveExecutablePath(candidate string) (string, error) {
	if strings.ContainsRune(candidate, os.PathSeparator) || filepath.IsAbs(candidate) {
		if stat, err := os.Stat(candidate); err == nil && !stat.IsDir() && ExecutableModeOK(stat.Mode()) {
			return filepath.Abs(candidate)
		}
		return "", os.ErrNotExist
	}

	path, err := exec.LookPath(candidate)
	if err != nil {
		return "", err
	}
	if implicitCurrentDirectoryExecutable(path) {
		return "", os.ErrNotExist
	}
	return path, nil
}

func ExecutableModeOK(mode os.FileMode) bool {
	return ExecutableModeOKFor(runtime.GOOS, mode)
}

func ExecutableModeOKFor(goos string, mode os.FileMode) bool {
	if goos == "windows" {
		return true
	}
	return mode&0o111 != 0
}

func implicitCurrentDirectoryExecutable(path string) bool {
	if !filepath.IsAbs(path) {
		return true
	}

	cwd, pathDir, err := currentAndExecutableDirs(path)
	if err != nil {
		return false
	}
	return pathDir == cwd
}

func currentAndExecutableDirs(path string) (string, string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	cwd = filepath.Clean(cwd)
	pathDir := filepath.Clean(filepath.Dir(abs))
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = filepath.Clean(resolved)
	}
	if resolved, err := filepath.EvalSymlinks(pathDir); err == nil {
		pathDir = filepath.Clean(resolved)
	}
	return cwd, pathDir, nil
}
