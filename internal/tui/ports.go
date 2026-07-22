package tui

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type portBusyFunc func(host string, port int) bool
type zombieRunnerFinder func(context.Context) []zombieRunner
type zombieRunnerKiller func(context.Context, zombieRunner) error

type zombieRunner struct {
	PID      int
	Port     int
	Command  string
	Killable bool
}

func defaultPortBusy(host string, port int) bool {
	if port <= 0 {
		return false
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = listener.Close()
	return false
}

func defaultZombieRunnerFinder(ctx context.Context) []zombieRunner {
	ports := []int{
		defaultPortForRole("main"),
		defaultPortForRole("embedding"),
		defaultPortForRole("reranking"),
	}
	var zombies []zombieRunner
	for _, port := range ports {
		if !defaultPortBusy("127.0.0.1", port) {
			continue
		}
		zombie := findPortProcess(ctx, port)
		zombie.Port = port
		zombie.Killable = zombie.PID > 0 && isKnownRunnerCommand(zombie.Command)
		zombies = append(zombies, zombie)
	}
	return zombies
}

func killZombieRunner(_ context.Context, zombie zombieRunner) error {
	if zombie.PID <= 0 {
		return fmt.Errorf("missing pid for port %d", zombie.Port)
	}
	process, err := os.FindProcess(zombie.PID)
	if err != nil {
		return err
	}
	return process.Kill()
}

func findPortProcess(ctx context.Context, port int) zombieRunner {
	if runtime.GOOS == "windows" {
		return findPortProcessWindows(ctx, port)
	}
	if zombie, ok := findPortProcessLsof(ctx, port); ok {
		return zombie
	}
	if runtime.GOOS == "linux" {
		if zombie, ok := findPortProcessSS(ctx, port); ok {
			return zombie
		}
	}
	return zombieRunner{Port: port}
}

func findPortProcessLsof(ctx context.Context, port int) (zombieRunner, bool) {
	output, err := runShortCommand(ctx, "lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fp", "-Fc")
	if err != nil {
		return zombieRunner{}, false
	}
	zombie := zombieRunner{Port: port}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "p") {
			zombie.PID, _ = strconv.Atoi(strings.TrimPrefix(line, "p"))
		}
		if strings.HasPrefix(line, "c") {
			zombie.Command = strings.TrimPrefix(line, "c")
		}
		if zombie.PID > 0 && zombie.Command != "" {
			return zombie, true
		}
	}
	return zombie, zombie.PID > 0
}

func findPortProcessSS(ctx context.Context, port int) (zombieRunner, bool) {
	output, err := runShortCommand(ctx, "ss", "-ltnp")
	if err != nil {
		return zombieRunner{}, false
	}
	needle := ":" + strconv.Itoa(port)
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, needle) || !strings.Contains(line, "pid=") {
			continue
		}
		zombie := zombieRunner{Port: port}
		if start := strings.Index(line, "pid="); start >= 0 {
			start += len("pid=")
			end := start
			for end < len(line) && line[end] >= '0' && line[end] <= '9' {
				end++
			}
			zombie.PID, _ = strconv.Atoi(line[start:end])
		}
		if first := strings.Index(line, `("`); first >= 0 {
			first += 2
			if end := strings.Index(line[first:], `"`); end >= 0 {
				zombie.Command = line[first : first+end]
			}
		}
		return zombie, zombie.PID > 0
	}
	return zombieRunner{}, false
}

func findPortProcessWindows(ctx context.Context, port int) zombieRunner {
	script := fmt.Sprintf("$c=Get-NetTCPConnection -LocalPort %d -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1; if ($c) { $p=Get-Process -Id $c.OwningProcess -ErrorAction SilentlyContinue; if ($p) { \"$($c.OwningProcess)`t$($p.ProcessName)\" } else { \"$($c.OwningProcess)`t\" } }", port)
	output, err := runShortCommand(ctx, "powershell", "-NoProfile", "-Command", script)
	if err != nil {
		return zombieRunner{Port: port}
	}
	fields := strings.SplitN(strings.TrimSpace(string(output)), "\t", 2)
	zombie := zombieRunner{Port: port}
	if len(fields) > 0 {
		zombie.PID, _ = strconv.Atoi(strings.TrimSpace(fields[0]))
	}
	if len(fields) > 1 {
		zombie.Command = strings.TrimSpace(fields[1])
	}
	return zombie
}

func runShortCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return exec.CommandContext(commandCtx, name, args...).Output()
}

func isKnownRunnerCommand(command string) bool {
	command = strings.ToLower(strings.TrimSpace(command))
	return strings.Contains(command, "litert-lm") || strings.Contains(command, "llama-server")
}
