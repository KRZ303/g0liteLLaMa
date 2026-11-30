package launch

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"g0litellama/internal/control"
)

func DefaultPort(role string) int {
	switch role {
	case RoleEmbedding:
		return 9483
	case RoleReranking:
		return 9484
	case RoleDecision:
		return 9486
	default:
		return 9482
	}
}

func PortIsBusy(host string, port int) bool {
	if port <= 0 || port > 65535 {
		return true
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

func SelectPort(host string, requested int, auto bool, existing []control.RunnerSnapshot, markedBusy map[int]bool, busy func(string, int) bool) (selected, blocked int, err error) {
	if requested <= 0 {
		return 0, 0, fmt.Errorf("launch port must be between 1 and 65535")
	}
	if requested > 65535 {
		return 0, 0, fmt.Errorf("launch port must be between 1 and 65535")
	}
	used := make(map[int]bool, len(existing)+len(markedBusy))
	for _, runner := range existing {
		if runner.Port > 0 {
			used[runner.Port] = true
		}
	}
	for port, value := range markedBusy {
		if value {
			used[port] = true
		}
	}
	isBusy := func(port int) bool {
		return used[port] || busy != nil && busy(host, port)
	}
	if !isBusy(requested) {
		return requested, 0, nil
	}
	if !auto {
		return 0, requested, fmt.Errorf("port %d is busy", requested)
	}
	for port := requested + 1; port <= 65535 && port < requested+100; port++ {
		if !isBusy(port) {
			return port, requested, nil
		}
	}
	return 0, requested, fmt.Errorf("no available port near %d", requested)
}

func NextRunnerID(runtimeName, role string, existing []control.RunnerSnapshot) string {
	prefix := "LR"
	if runtimeName == RuntimeLlamaCPP {
		prefix = "LM"
	}
	roleCode := "M"
	if role == RoleEmbedding {
		roleCode = "E"
	} else if role == RoleReranking {
		roleCode = "R"
	} else if role == RoleDecision {
		roleCode = "D"
	}
	next := 1
	for _, runner := range existing {
		parts := strings.Split(runner.ID, "-")
		if len(parts) != 3 || parts[0] != prefix || parts[1] != roleCode {
			continue
		}
		value, err := strconv.Atoi(parts[2])
		if err == nil && value >= next {
			next = value + 1
		}
	}
	return fmt.Sprintf("%s-%s-%d", prefix, roleCode, next)
}
