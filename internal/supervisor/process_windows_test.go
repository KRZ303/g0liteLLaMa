package supervisor

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestManagedWindowsCommandKeepsProcessGroupWithoutConsole(t *testing.T) {
	s := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(s.Close)
	cmd, err := s.commandContext(t.Context(), []string{"cmd.exe", "/c", "exit"}, RunnerSnapshot{})
	if err != nil {
		t.Fatal(err)
	}
	want := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&want != want || cmd.SysProcAttr.HideWindow {
		t.Fatalf("managed command process attributes = %+v, want flags %#x", cmd.SysProcAttr, want)
	}
	if cmd.WaitDelay != 2*time.Second {
		t.Fatalf("managed command wait delay = %v, want 2 seconds", cmd.WaitDelay)
	}
}
