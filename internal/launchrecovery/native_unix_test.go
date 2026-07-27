//go:build !windows

package launchrecovery

import (
	"bufio"
	"context"
	"fmt"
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

func TestNativeUnixRecoveryLeavesNoProcessOrListenerAndPreservesSentinel(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		if _, ssErr := exec.LookPath("ss"); ssErr != nil {
			t.Skip("native listener ownership tools are unavailable")
		}
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(t.TempDir(), "llama-server")
	if err := os.Symlink(executable, helper); err != nil {
		t.Fatal(err)
	}
	port := reservePort(t)
	command := exec.Command(helper, "-test.run=^TestNativeRecoveryHelperProcess$")
	command.Env = append(os.Environ(), nativeRecoveryHelper+"=1", nativeRecoveryHelper+"_PORT="+strconv.Itoa(port))
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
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
		_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		select {
		case <-waited:
		case <-time.After(time.Second):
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
	case <-time.After(3 * time.Second):
		t.Fatal("helper readiness timed out")
	}

	sentinel, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sentinel.Close()
	manager := New(Options{
		Ports:              []int{port},
		AllowedExecutables: []string{helper},
		Grace:              100 * time.Millisecond,
	})
	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || !candidates[0].Killable || candidates[0].PID != command.Process.Pid {
		t.Fatalf("native candidate = %#v", candidates)
	}
	result, err := manager.Recover(context.Background(), candidates[0].ConfirmationID)
	if err != nil || !result.Released {
		t.Fatalf("native recovery = %#v, %v", result, err)
	}
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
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

func reservePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
