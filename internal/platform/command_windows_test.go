package platform

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestCommandContextDoesNotCreateConsoleWindow(t *testing.T) {
	cmd := CommandContext(t.Context(), "cmd.exe", "/c", "exit")
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags != windows.CREATE_NO_WINDOW || cmd.SysProcAttr.HideWindow {
		t.Fatalf("command process attributes = %+v, want CREATE_NO_WINDOW", cmd.SysProcAttr)
	}
}
