//go:build windows

package launchrecovery

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

const nativeRecoveryHelper = "G0LITELLAMA_RECOVERY_HELPER"

func TestNativeRecoveryHelperProcess(t *testing.T) {
	if os.Getenv(nativeRecoveryHelper) != "1" {
		return
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", os.Getenv(nativeRecoveryHelper+"_PORT")))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fmt.Fprintln(os.Stdout, "READY")
	for {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		connection.Close()
	}
}

func TestNativeWindowsRecoveryLeavesNoProcessOrListenerAndPreservesSentinel(t *testing.T) {
	for _, name := range []string{"powershell.exe", "taskkill.exe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is unavailable", name)
		}
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(t.TempDir(), "llama-server.exe")
	copyFile(t, executable, helper)
	port := reservePort(t)
	command := exec.Command(helper, "-test.run=^TestNativeRecoveryHelperProcess$")
	command.Env = append(os.Environ(), nativeRecoveryHelper+"=1", nativeRecoveryHelper+"_PORT="+strconv.Itoa(port))
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan struct{})
	go func() {
		_ = command.Wait()
		close(waited)
	}()
	t.Cleanup(func() {
		_ = command.Process.Kill()
		select {
		case <-waited:
		case <-time.After(15 * time.Second):
			t.Errorf("native recovery helper still owns %s", helper)
		}
	})
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		if scanner.Scan() {
			ready <- scanner.Text()
			return
		}
		ready <- ""
	}()
	select {
	case line := <-ready:
		if line != "READY" {
			t.Fatalf("helper readiness = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("helper readiness timed out")
	}

	sentinel, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sentinel.Close()
	manager := New(Options{Ports: []int{port}, AllowedExecutables: []string{helper}, Grace: 500 * time.Millisecond})
	candidate := waitForNativeWindowsCandidate(t, manager, command.Process.Pid)
	result, err := manager.Recover(context.Background(), candidate.ConfirmationID)
	if err != nil || !result.Released {
		t.Fatalf("native recovery = %#v, %v", result, err)
	}
	select {
	case <-waited:
	case <-time.After(3 * time.Second):
		t.Fatal("recovered process did not exit")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("recovered listener residue: %v", err)
	}
	listener.Close()
	connection, err := net.DialTimeout("tcp", sentinel.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("sentinel was disturbed: %v", err)
	}
	connection.Close()
}

func waitForNativeWindowsCandidate(t *testing.T, manager *Manager, pid int) Candidate {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	var last []Candidate
	for {
		candidates, err := manager.Candidates(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		last = candidates
		if len(candidates) == 1 && candidates[0].Killable && candidates[0].PID == pid {
			return candidates[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("native candidate = %#v", last)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestParseWindowsNetstatPIDRequiresOneMatchingOwner(t *testing.T) {
	output := `
  TCP    127.0.0.1:9482       0.0.0.0:0       LISTENING       73
  TCP    [::1]:9483           [::]:0          LISTENING       74
`
	if got := parseWindowsNetstatPID(output, 9482); got != 73 {
		t.Fatalf("PID = %d, want 73", got)
	}
	if got := parseWindowsNetstatPID(output+"\n  TCP  0.0.0.0:9482  0.0.0.0:0  LISTENING  75", 9482); got != 0 {
		t.Fatalf("ambiguous PID = %d, want fail-closed zero", got)
	}
}

func copyFile(t *testing.T, source, target string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
}

func reservePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
