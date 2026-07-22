//go:build windows

package supervisor

func processExists(_ int) bool {
	return false
}

func killProcess(_ int) {}
