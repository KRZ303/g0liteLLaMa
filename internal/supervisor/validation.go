package supervisor

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runnerbackend"
)

const maxTCPPort = 65535

func (s *Supervisor) validateManagedEndpointStart(id string) error {
	s.mu.RLock()
	record := s.runners[id]
	if record == nil {
		s.mu.RUnlock()
		return fmt.Errorf("runner %q not found", id)
	}
	if !record.launch {
		s.mu.RUnlock()
		return nil
	}
	host := record.snapshot.Host
	port := record.snapshot.Port
	endpoint := endpointLabel(host, port)
	if existingID, ok := s.managedEndpointOwnerLocked(id, host, port); ok {
		s.mu.RUnlock()
		return managedEndpointConflictError(endpoint, existingID)
	}
	s.mu.RUnlock()

	conn, err := net.DialTimeout("tcp", endpoint, 100*time.Millisecond)
	if err != nil {
		return nil
	}
	_ = conn.Close()
	return fmt.Errorf("runner endpoint %s is already in use", endpoint)
}

func (s *Supervisor) managedEndpointOwnerLocked(id string, host string, port int) (string, bool) {
	for existingID, record := range s.runners {
		if existingID == id || !record.launch {
			continue
		}
		if record.snapshot.Host == host && record.snapshot.Port == port {
			return existingID, true
		}
	}
	return "", false
}

func managedEndpointConflictError(endpoint string, existingID string) error {
	return fmt.Errorf("runner endpoint %s conflicts with runner %q", endpoint, existingID)
}

func endpointLabel(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func normalizeRunnerSpec(spec RunnerSpec, fallbackID string) (RunnerSpec, error) {
	spec.ID = strings.TrimSpace(fallbackID)
	if spec.ID == "" {
		return RunnerSpec{}, errors.New("runner id is required")
	}
	if spec.Runtime == "" {
		spec.Runtime = RuntimeLiteRT
	}
	if !isRuntime(spec.Runtime) {
		return RunnerSpec{}, fmt.Errorf("unsupported runtime %q", spec.Runtime)
	}
	if spec.Role == "" {
		spec.Role = RoleMain
	}
	if !isRole(spec.Role) {
		return RunnerSpec{}, fmt.Errorf("unsupported runner role %q", spec.Role)
	}
	if spec.Backend == "" {
		spec.Backend = BackendCPU
	}
	if !isBackend(spec.Backend) {
		return RunnerSpec{}, fmt.Errorf("unsupported runner backend %q", spec.Backend)
	}
	spec.Device = strings.TrimSpace(spec.Device)
	if !runnerbackend.ValidDevice(runnerbackend.Backend(spec.Backend), spec.Device) {
		return RunnerSpec{}, fmt.Errorf("unsupported %s device %q", spec.Backend, spec.Device)
	}
	if spec.RestartPolicy == "" {
		spec.RestartPolicy = RestartNever
	}
	if !isRestartPolicy(spec.RestartPolicy) {
		return RunnerSpec{}, fmt.Errorf("unsupported restart policy %q", spec.RestartPolicy)
	}
	if spec.RestartPolicy == RestartOnFailure && !spec.Launch {
		return RunnerSpec{}, errors.New("restart policy on-failure requires a managed runner")
	}
	if spec.Host == "" {
		spec.Host = litert.DefaultRuntimeHost
	}
	if !isValidPort(spec.Port) {
		return RunnerSpec{}, errors.New("runner port must be between 1 and 65535")
	}
	command, err := normalizedCommandOverride(spec.Command, spec.CommandLine)
	if err != nil {
		return RunnerSpec{}, err
	}
	spec.Command = command
	spec.CommandLine = ""
	if !spec.Launch {
		upstream := configuredUpstream(false, spec.Upstream, spec.Host, spec.Port)
		if _, err := proxy.ValidateTarget(upstream); err != nil {
			return RunnerSpec{}, fmt.Errorf("invalid runner upstream: %w", err)
		}
		spec.Upstream = upstream
	}
	return spec, nil
}

func initialState(launch bool) State {
	if !launch {
		return StateExternal
	}
	return StateCreated
}

func initialDetail(launch bool) string {
	if !launch {
		return "g0liteLLaMa is proxying an externally managed runner."
	}
	return "Runner has not been started yet."
}

func configuredUpstream(launch bool, upstream string, host string, port int) string {
	if !launch && strings.TrimSpace(upstream) != "" {
		return strings.TrimSpace(upstream)
	}
	return (&url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}).String()
}

func isRouteable(state State) bool {
	return state == StateRunning || state == StateExternal
}

func isRestartPolicy(value RestartPolicy) bool {
	return value == RestartNever || value == RestartOnFailure
}

func isBackend(value Backend) bool {
	return runnerbackend.Valid(value)
}

func isValidPort(port int) bool {
	return port >= 1 && port <= maxTCPPort
}

func isRuntime(value Runtime) bool {
	return value == RuntimeLiteRT || value == RuntimeLlamaCPP
}

func isRole(value Role) bool {
	return value == RoleMain || value == RoleEmbedding || value == RoleReranking
}

func initialRuntimeMode(verbose bool) RuntimeMode {
	if verbose {
		return RuntimeModeDebug
	}
	return RuntimeModeRelease
}

func isRuntimeMode(mode RuntimeMode) bool {
	return mode == RuntimeModeRelease || mode == RuntimeModeDebug
}
