package supervisor

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"path/filepath"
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
	if spec.Port != 0 && !isValidPort(spec.Port) || spec.Port == 0 && (spec.Launch || strings.TrimSpace(spec.Upstream) == "") {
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

func (s *Supervisor) normalizeRunnerSpec(spec RunnerSpec, fallbackID string) (RunnerSpec, error) {
	normalized, err := normalizeRunnerSpec(spec, fallbackID)
	if err != nil {
		return RunnerSpec{}, err
	}
	normalized.LiteRT = cloneLiteRTSettings(normalized.LiteRT)
	normalized = s.withLiteRTDefaults(normalized)
	if normalized.Launch && normalized.Runtime == RuntimeLiteRT {
		if err := litert.ValidateModelID(normalized.ModelID); err != nil {
			return RunnerSpec{}, err
		}
	}
	if normalized.Launch && normalized.Runtime == RuntimeLiteRT && normalized.Role == RoleMain {
		expected := liteRTRunnerConfigPath(s.runnerRuntimeDir, normalized.ID)
		if normalized.LiteRT.ConfigPath != "" && filepath.Clean(normalized.LiteRT.ConfigPath) != expected {
			return RunnerSpec{}, errors.New("LiteRT configPath is supervisor-owned")
		}
		normalized.LiteRT.ConfigPath = expected
		normalized.Command, err = withLiteRTConfigArgument(normalized.Command, expected)
		if err != nil {
			return RunnerSpec{}, err
		}
	} else {
		normalized.LiteRT = nil
	}
	if err := validateManagedRunnerCombination(normalized, s.platformOS, s.platformArch); err != nil {
		return RunnerSpec{}, err
	}
	return normalized, nil
}

func liteRTRunnerConfigPath(root, id string) string {
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(root, hex.EncodeToString(sum[:16]), "config.json")
}

func withLiteRTConfigArgument(command []string, expected string) ([]string, error) {
	for index, argument := range command {
		if argument == "--config" {
			if index+1 >= len(command) || filepath.Clean(command[index+1]) != expected {
				return nil, errors.New("LiteRT --config path is supervisor-owned")
			}
			return command, nil
		}
		if value, ok := strings.CutPrefix(argument, "--config="); ok {
			if filepath.Clean(value) != expected {
				return nil, errors.New("LiteRT --config path is supervisor-owned")
			}
			return command, nil
		}
	}
	if len(command) == 0 {
		return command, nil
	}
	return append(command, "--config", expected), nil
}

func withoutLiteRTConfigArguments(command []string) []string {
	normalized := make([]string, 0, len(command))
	for index := 0; index < len(command); index++ {
		if command[index] == "--config" {
			if index+1 < len(command) {
				index++
			}
			continue
		}
		if strings.HasPrefix(command[index], "--config=") {
			continue
		}
		normalized = append(normalized, command[index])
	}
	return normalized
}

func validateManagedRunnerCombination(spec RunnerSpec, goos, goarch string) error {
	if !spec.Launch || spec.Runtime != RuntimeLiteRT {
		return nil
	}
	if !liteRTPlatformSupported(goos, goarch) {
		return fmt.Errorf("managed LiteRT-LM 0.15 is not available on %s/%s", goos, goarch)
	}
	switch spec.Role {
	case RoleMain:
	case RoleEmbedding:
		if len(spec.Command) == 0 {
			return errors.New("managed LiteRT embedding requires an explicit bridge command; litert-lm serve has no embeddings endpoint")
		}
		if err := validateLiteRTEmbeddingBridgeCommand(spec, goos); err != nil {
			return err
		}
	case RoleReranking:
		return errors.New("managed LiteRT reranking must use the selected main runner adapter; do not start a dedicated LiteRT reranker")
	}
	if spec.Backend != BackendCPU && spec.Backend != BackendGPU && spec.Backend != BackendNPU {
		return fmt.Errorf("LiteRT-LM 0.15 backend %q is unsupported; use cpu, gpu, or npu", spec.Backend)
	}
	if spec.Role == RoleMain {
		if err := validateLiteRTSettings(spec); err != nil {
			return err
		}
	}
	if spec.Backend == BackendNPU && (goos != "windows" || goarch != "amd64") {
		return fmt.Errorf("managed LiteRT NPU is unavailable on %s/%s; Windows/amd64 Intel OpenVINO NPU is required", goos, goarch)
	}
	return nil
}

func validateLiteRTEmbeddingBridgeCommand(spec RunnerSpec, goos string) error {
	suffix := ""
	if goos == "windows" {
		suffix = ".exe"
	}
	bridgeName := "g0litellama-litert-embedding" + suffix
	engineName := "litert-embedding-engine" + suffix
	if portableBase(spec.Executable) != bridgeName || len(spec.Command) != 13 {
		return fmt.Errorf("managed LiteRT embedding requires the fixed bridge command: executable %q, argument count %d", spec.Executable, len(spec.Command))
	}
	wantEngine := path.Join(portableDir(spec.Executable), engineName)
	want := []string{
		spec.Executable,
		"-host", spec.Host,
		"-port", strconv.Itoa(spec.Port),
		"-engine", wantEngine,
		"-model", spec.ModelPath,
		"-model-id", spec.ModelID,
		"-backend", string(spec.Backend),
	}
	for index := range want {
		got, expected := spec.Command[index], want[index]
		if index == 0 || index == 6 || index == 8 {
			got, expected = portableClean(got), portableClean(expected)
		}
		if got != expected {
			return fmt.Errorf("managed LiteRT embedding requires the fixed bridge command: argument %d is %q, want %q", index, spec.Command[index], want[index])
		}
	}
	return nil
}

func portableClean(value string) string {
	return path.Clean(strings.ReplaceAll(value, "\\", "/"))
}

func portableBase(value string) string {
	return path.Base(portableClean(value))
}

func portableDir(value string) string {
	return path.Dir(portableClean(value))
}

func liteRTPlatformSupported(goos, goarch string) bool {
	return goos == "darwin" && goarch == "arm64" ||
		goos == "linux" && (goarch == "amd64" || goarch == "arm64") ||
		goos == "windows" && goarch == "amd64"
}

func validateLiteRTSettings(spec RunnerSpec) error {
	settings := spec.LiteRT
	if settings == nil {
		return errors.New("managed LiteRT main runner settings are required")
	}
	if settings.Backend != string(spec.Backend) {
		return fmt.Errorf("LiteRT settings backend %q does not match runner backend %q", settings.Backend, spec.Backend)
	}
	defaults := make(map[string]bool, len(settings.UpstreamDefaults))
	if settings.UpstreamDefaults == nil {
		settings.UpstreamDefaults = []string{}
	}
	for _, field := range settings.UpstreamDefaults {
		if !oneOf(field, "maxNumTokens", "cache", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget") {
			return fmt.Errorf("unknown LiteRT upstream-default setting %q", field)
		}
		defaults[field] = true
	}
	if !defaults["maxNumTokens"] && settings.MaxNumTokens < 1 {
		return errors.New("LiteRT maxNumTokens must be at least 1 or use upstream-default")
	}
	if !defaults["cache"] {
		if settings.Cache != "memory" && settings.Cache != "no" && settings.Cache != "disk" {
			return fmt.Errorf("LiteRT cache mode %q is unsupported", settings.Cache)
		}
		if err := litert.ValidateCacheBackend(settings.Cache, string(spec.Backend)); err != nil {
			return err
		}
		if settings.Cache == "disk" {
			if !filepath.IsAbs(settings.CachePath) {
				return errors.New("LiteRT-LM 0.15 disk cache requires an absolute cachePath")
			}
			if filepath.Clean(settings.CachePath) != settings.CachePath {
				return errors.New("LiteRT-LM 0.15 disk cache requires a clean cachePath without traversal")
			}
		}
	}
	if settings.Cache != "disk" && settings.CachePath != "" {
		return errors.New("LiteRT upstream-default, memory, and no-cache modes cannot set cachePath")
	}
	if !defaults["cpuThreadCount"] && settings.CPUThreadCount < 1 {
		return errors.New("LiteRT cpuThreadCount must be at least 1 or use upstream-default")
	}
	if !defaults["gpuDecodeStepsPerSync"] {
		if spec.Backend != BackendGPU {
			return errors.New("LiteRT gpuDecodeStepsPerSync is valid only for the GPU backend")
		}
		if settings.GPUDecodeStepsPerSync < 1 {
			return errors.New("LiteRT gpuDecodeStepsPerSync must be at least 1 or use upstream-default")
		}
	}
	if !defaults["activationDataType"] && !oneOf(settings.ActivationDataType, "fp32", "fp16", "int16", "int8") {
		return fmt.Errorf("LiteRT activationDataType %q is unsupported", settings.ActivationDataType)
	}
	if !defaults["visionBackend"] && !oneOf(settings.VisionBackend, "cpu", "gpu", "npu") {
		return fmt.Errorf("LiteRT visionBackend %q is unsupported", settings.VisionBackend)
	}
	if !defaults["audioBackend"] && !oneOf(settings.AudioBackend, "cpu", "gpu", "npu") {
		return fmt.Errorf("LiteRT audioBackend %q is unsupported", settings.AudioBackend)
	}
	if !defaults["thinkingBudget"] && settings.ThinkingBudget < -1 {
		return errors.New("LiteRT thinkingBudget must be at least -1 or use upstream-default")
	}
	return nil
}

func oneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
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
