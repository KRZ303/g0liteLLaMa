package launchrecovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/platform"
)

type commandRunner func(context.Context, string, ...string) ([]byte, error)
type nativeWindowsInspector func(context.Context, Evidence) (Evidence, error)
type nativeWindowsProcessChecker func(context.Context, Evidence) (bool, error)

type commandStrategy struct {
	goos                 string
	run                  commandRunner
	busy                 func(int) bool
	nativeWindowsInspect nativeWindowsInspector
	nativeWindowsExists  nativeWindowsProcessChecker
}

func NewPlatformStrategy() Strategy {
	return commandStrategy{
		goos: runtime.GOOS, run: runCommand, busy: loopbackPortBusy,
		nativeWindowsInspect: platformWindowsInspector(),
		nativeWindowsExists:  platformWindowsProcessChecker(),
	}
}

func (s commandStrategy) Inspect(ctx context.Context, port int) (Evidence, error) {
	evidence := Evidence{Port: port, Busy: s.busy(port)}
	if !evidence.Busy {
		return evidence, nil
	}
	if s.goos == "windows" {
		if s.nativeWindowsInspect != nil {
			return s.nativeWindowsInspect(ctx, evidence)
		}
		return s.inspectWindows(ctx, evidence), nil
	}
	return s.inspectUnix(ctx, evidence), nil
}

func (s commandStrategy) Terminate(ctx context.Context, evidence Evidence, force bool) error {
	if evidence.PID <= 0 || evidence.ProcessGroup != evidence.PID {
		return ErrProcessNotEligible
	}
	var (
		output []byte
		err    error
	)
	if s.goos == "windows" {
		args := []string{"/PID", strconv.Itoa(evidence.PID), "/T"}
		if force {
			args = append(args, "/F")
		}
		output, err = s.run(ctx, "taskkill.exe", args...)
	} else {
		signal := "-TERM"
		if force {
			signal = "-KILL"
		}
		output, err = s.run(ctx, "kill", signal, "--", "-"+strconv.Itoa(evidence.ProcessGroup))
	}
	if err != nil && permissionFailure(string(output)+" "+err.Error()) {
		return ErrPermissionDenied
	}
	if err != nil && s.goos == "windows" && !force && forceRequiredFailure(string(output)) {
		return nil
	}
	return err
}

func (s commandStrategy) ProcessExists(ctx context.Context, evidence Evidence) (bool, error) {
	if evidence.PID <= 0 {
		return false, ErrProcessNotEligible
	}
	if s.goos == "windows" {
		if s.nativeWindowsExists != nil {
			return s.nativeWindowsExists(ctx, evidence)
		}
		script := "$p=Get-CimInstance Win32_Process -Filter 'ProcessId=" + strconv.Itoa(evidence.PID) + "' -ErrorAction Stop; " +
			"if ($null -eq $p) { 'false' } else { 'true' }"
		output, err := s.run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
		if err != nil {
			return false, err
		}
		return strings.EqualFold(strings.TrimSpace(string(output)), "true"), nil
	}
	output, err := s.run(ctx, "ps", "-p", strconv.Itoa(evidence.PID), "-o", "stat=")
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && strings.TrimSpace(string(output)) == "" {
			return false, nil
		}
		return false, err
	}
	state := strings.TrimSpace(string(output))
	return state != "" && !strings.HasPrefix(state, "Z"), nil
}

func (s commandStrategy) inspectUnix(ctx context.Context, evidence Evidence) Evidence {
	output, err := s.run(ctx, "lsof", "-nP", "-iTCP:"+strconv.Itoa(evidence.Port), "-sTCP:LISTEN", "-Fp")
	if err == nil {
		evidence.PID = parseLsofPID(string(output))
	}
	if evidence.PID <= 0 && s.goos == "linux" {
		output, err = s.run(ctx, "ss", "-H", "-ltnp", "sport = :"+strconv.Itoa(evidence.Port))
		if err == nil {
			evidence.PID, evidence.Command = parseSSProcess(string(output))
		}
	}
	if evidence.PID <= 0 {
		return evidence
	}
	output, err = s.run(ctx, "ps", "-p", strconv.Itoa(evidence.PID), "-o", "pgid=", "-o", "command=")
	if err != nil {
		return evidence
	}
	group, command := parsePSIdentity(string(output))
	evidence.ProcessGroup = group
	if command != "" {
		evidence.Command = command
	}
	return evidence
}

func (s commandStrategy) inspectWindows(ctx context.Context, evidence Evidence) Evidence {
	port := strconv.Itoa(evidence.Port)
	script := "$c=Get-NetTCPConnection -LocalPort " + port + " -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1; " +
		"if ($null -ne $c) { $p=Get-CimInstance Win32_Process -Filter ('ProcessId=' + $c.OwningProcess) -ErrorAction SilentlyContinue; " +
		"[pscustomobject]@{pid=[int]$c.OwningProcess;command=[string]$p.CommandLine;name=[string]$p.Name} | ConvertTo-Json -Compress }"
	output, err := s.run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return evidence
	}
	var process struct {
		PID     int    `json:"pid"`
		Command string `json:"command"`
		Name    string `json:"name"`
	}
	if json.Unmarshal(output, &process) != nil {
		return evidence
	}
	evidence.PID = process.PID
	evidence.ProcessGroup = process.PID // taskkill /T targets this exact root tree.
	evidence.Command = strings.TrimSpace(process.Command)
	if evidence.Command == "" {
		evidence.Command = process.Name
	}
	return evidence
}

func parseLsofPID(output string) int {
	pid := 0
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "p") {
			current, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "p")))
			if current <= 0 {
				continue
			}
			if pid != 0 && current != pid {
				return 0
			}
			pid = current
		}
	}
	return pid
}

func parseSSProcess(output string) (int, string) {
	marker := "pid="
	start := strings.Index(output, marker)
	if start < 0 {
		return 0, ""
	}
	start += len(marker)
	end := start
	for end < len(output) && output[end] >= '0' && output[end] <= '9' {
		end++
	}
	pid, _ := strconv.Atoi(output[start:end])
	for remainder := output[end:]; ; {
		next := strings.Index(remainder, marker)
		if next < 0 {
			break
		}
		next += len(marker)
		last := next
		for last < len(remainder) && remainder[last] >= '0' && remainder[last] <= '9' {
			last++
		}
		other, _ := strconv.Atoi(remainder[next:last])
		if other > 0 && other != pid {
			return 0, ""
		}
		remainder = remainder[last:]
	}
	command := ""
	if nameStart := strings.LastIndex(output[:start], `(("`); nameStart >= 0 {
		nameStart += 3
		if nameEnd := strings.Index(output[nameStart:], `"`); nameEnd >= 0 {
			command = output[nameStart : nameStart+nameEnd]
		}
	}
	return pid, command
}

func parsePSIdentity(output string) (int, string) {
	fields := strings.Fields(strings.TrimSpace(output))
	if len(fields) < 2 {
		return 0, ""
	}
	group, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, ""
	}
	trimmed := strings.TrimSpace(output)
	space := strings.IndexAny(trimmed, " \t")
	if space < 0 {
		return 0, ""
	}
	return group, strings.TrimSpace(trimmed[space:])
}

func permissionFailure(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "permission denied") ||
		strings.Contains(message, "operation not permitted") ||
		strings.Contains(message, "access is denied")
}

func forceRequiredFailure(message string) bool {
	return strings.Contains(strings.ToLower(message), "can only be terminated forcefully")
}

func loopbackPortBusy(port int) bool {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = listener.Close()
	return false
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := platform.CombinedOutput(commandCtx, platform.CommandContext(commandCtx, name, args...))
	if err != nil {
		return output, fmt.Errorf("%s: %w", name, err)
	}
	return output, nil
}
