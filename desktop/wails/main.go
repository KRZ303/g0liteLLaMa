//go:build darwin || windows

// Command g0litellama-desktop is the Go desktop shell for g0liteLLaMa.
//
// The shell boots the core in-process through pkg/desktopboot and points the
// webview at the core's loopback origin. It links Wails and cgo platform
// libraries, so it lives in its own module and never participates in the root
// module's tests.
package main

import (
	"log"
	"os"
)

func main() {
	s := newShell()
	runErr := s.build().Run()

	if code := s.exitCode.Load(); code != 0 {
		os.Exit(int(code))
	}
	if runErr != nil {
		log.Printf("g0liteLLaMa desktop shell stopped: %v", runErr)
		os.Exit(1)
	}
}
