package appboot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// ReadinessProtocolVersion is the readiness protocol version emitted on the
// readiness writer when a parent process supervises this core. The desktop
// companion and the TUI sidecar parent share this one contract.
const ReadinessProtocolVersion = 1

const desktopProtocolVersion = ReadinessProtocolVersion

type desktopReadiness struct {
	ProtocolVersion int    `json:"protocolVersion"`
	PID             int    `json:"pid"`
	BaseURL         string `json:"baseURL"`
	Capability      string `json:"capability"`
}

// ValidateDesktopDevOrigin rejects anything that is not one exact HTTP loopback
// origin.
func ValidateDesktopDevOrigin(origin string) error {
	if origin == "" {
		return nil
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" ||
		parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("invalid -desktop-dev-origin %q: use one exact HTTP loopback origin without a path", origin)
	}
	host := parsed.Hostname()
	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("invalid -desktop-dev-origin %q: host must be loopback", origin)
		}
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid -desktop-dev-origin %q: explicit port is required", origin)
	}
	return nil
}

func validateDesktopDevOriginHost(origin string, baseURL string) error {
	if err := ValidateDesktopDevOrigin(origin); err != nil || origin == "" {
		return err
	}
	dev, _ := url.Parse(origin)
	service, err := url.Parse(baseURL)
	if err != nil {
		return fmt.Errorf("parse desktop service URL %q: %w", baseURL, err)
	}
	if !strings.EqualFold(dev.Hostname(), service.Hostname()) {
		return fmt.Errorf("invalid -desktop-dev-origin %q: host must match desktop service host %q", origin, service.Hostname())
	}
	return nil
}

func desktopBaseURL(listener net.Listener) string {
	return "http://" + listener.Addr().String()
}

// writeReadinessRecord emits the one bounded readiness JSON line every
// supervised boot shape shares.
func writeReadinessRecord(w io.Writer, listener net.Listener, capability string) error {
	if w == nil {
		return errors.New("readiness writer is not configured")
	}
	return json.NewEncoder(w).Encode(desktopReadiness{
		ProtocolVersion: desktopProtocolVersion,
		PID:             os.Getpid(),
		BaseURL:         desktopBaseURL(listener),
		Capability:      capability,
	})
}

func readinessFailureLabel(mode Mode) string {
	if mode == ModeDesktopService {
		return "write desktop readiness"
	}
	return "write readiness"
}

func waitForDesktopQuit(r io.Reader) error {
	if r == nil {
		return nil
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 256), 4<<10)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "quit" {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read desktop control input: %w", err)
	}
	return nil
}

func waitForDesktopShutdown(ctx context.Context, serverDone <-chan error, input io.ReadCloser, cancel context.CancelFunc) error {
	if input == nil {
		cancel()
		return nil
	}
	controlDone := make(chan error, 1)
	go func() {
		controlDone <- waitForDesktopQuit(input)
		close(controlDone)
	}()

	var runErr error
	var controlErr error
	controlFinished := false
	select {
	case <-ctx.Done():
	case runErr = <-serverDone:
	case controlErr = <-controlDone:
		controlFinished = true
	}
	cancel()
	closeErr := input.Close()
	if !controlFinished {
		controlErr = <-controlDone
	}
	if errors.Is(controlErr, os.ErrClosed) || errors.Is(controlErr, io.ErrClosedPipe) {
		controlErr = nil
	}
	if errors.Is(closeErr, os.ErrClosed) || errors.Is(closeErr, io.ErrClosedPipe) {
		closeErr = nil
	}
	return errors.Join(runErr, controlErr, closeErr)
}

func desktopCompanionName(goos string) string {
	if goos == "windows" {
		return "g0litellama-desktop.exe"
	}
	return "g0litellama-desktop"
}

func findDesktopCompanion(executablePath string) (string, error) {
	return findDesktopCompanionForOS(executablePath, runtime.GOOS, exec.LookPath)
}

func findDesktopCompanionForOS(executablePath string, goos string, lookPath func(string) (string, error)) (string, error) {
	executablePath, err := filepath.Abs(executablePath)
	if err != nil {
		return "", fmt.Errorf("resolve g0litellama executable: %w", err)
	}
	executablePath, err = filepath.EvalSymlinks(executablePath)
	if err != nil {
		return "", fmt.Errorf("resolve g0litellama executable symlinks: %w", err)
	}
	name := desktopCompanionName(goos)
	dir := filepath.Dir(executablePath)
	candidates := []string{
		filepath.Join(dir, name),
		filepath.Join(dir, "desktop", name),
		filepath.Clean(filepath.Join(dir, "..", "MacOS", name)),
	}
	for _, candidate := range candidates {
		if desktopCompanionFile(candidate, executablePath, goos) {
			return candidate, nil
		}
	}
	if path, err := lookPath(name); err == nil && desktopCompanionFile(path, executablePath, goos) {
		return path, nil
	}
	return "", fmt.Errorf("desktop companion %q was not found beside %q, in its application bundle, release desktop directory, or PATH", name, executablePath)
}

func desktopCompanionFile(path string, executablePath string, goos string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	current, err := os.Stat(executablePath)
	if err == nil && os.SameFile(info, current) {
		return false
	}
	return goos == "windows" || info.Mode().Perm()&0o111 != 0
}

// LaunchDesktopCompanion starts the installed desktop companion beside this
// executable and returns without waiting for it.
func LaunchDesktopCompanion() error {
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	return launchDesktopCompanion(executablePath)
}

func launchDesktopCompanion(executablePath string) error {
	return launchDesktopCompanionWith(executablePath, findDesktopCompanion, startDesktopCompanion)
}

func launchDesktopCompanionWith(executablePath string, find func(string) (string, error), start func(*exec.Cmd) error) error {
	companion, err := find(executablePath)
	if err != nil {
		return err
	}
	command := exec.Command(companion)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return start(command)
}

func startDesktopCompanion(command *exec.Cmd) error {
	if err := command.Start(); err != nil {
		companion := command.Path
		return fmt.Errorf("start desktop companion %q: %w", companion, err)
	}
	if err := command.Process.Release(); err != nil {
		return fmt.Errorf("release desktop companion %q: %w", command.Path, err)
	}
	return nil
}
