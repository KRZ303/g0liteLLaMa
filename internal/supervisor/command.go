package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
)

func findLiteRTExecutable(configured string) (string, error) {
	if strings.TrimSpace(configured) != "" {
		path, err := platform.ResolveExecutablePath(configured)
		if err != nil {
			return "", fmt.Errorf("litert-lm executable was not found; pass -runtime-exe or configure a valid runtime binary: %w", err)
		}
		return path, nil
	}
	return litert.FindExecutable()
}

func findExecutable(configured string, defaultName string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		path, err := platform.ResolveExecutablePath(configured)
		if err != nil {
			return "", fmt.Errorf("%s executable was not found; configure a valid runner executable %q or put %q on PATH: %w", defaultName, configured, defaultName, err)
		}
		return path, nil
	}
	path, err := platform.ResolveExecutablePath(defaultName)
	if err != nil {
		return "", fmt.Errorf("%s executable was not found; configure a valid runner executable or put %q on PATH: %w", defaultName, defaultName, err)
	}
	return path, nil
}

func runnerCommandPreview(record *runnerRecord) []string {
	if len(record.commandOverride) > 0 {
		return append([]string(nil), record.commandOverride...)
	}

	switch record.snapshot.Runtime {
	case RuntimeLiteRT:
		return buildDefaultRunnerCommand(record, runnerExecutable(record, litert.DefaultExecutableName))
	case RuntimeLlamaCPP:
		return buildDefaultRunnerCommand(record, runnerExecutable(record, DefaultLlamaExecutableName))
	default:
		return nil
	}
}

func runnerExecutable(record *runnerRecord, defaultName string) string {
	if strings.TrimSpace(record.executable) != "" {
		return strings.TrimSpace(record.executable)
	}
	if strings.TrimSpace(record.snapshot.Executable) != "" {
		return strings.TrimSpace(record.snapshot.Executable)
	}
	return defaultName
}

func buildDefaultRunnerCommand(record *runnerRecord, exe string) []string {
	snapshot := record.snapshot
	switch snapshot.Runtime {
	case RuntimeLiteRT:
		serveVerbose := record.mode == RuntimeModeDebug || record.verbose
		return buildLiteRTServeCommand(exe, snapshot, serveVerbose)
	case RuntimeLlamaCPP:
		cmd := buildLlamaServerCommand(context.Background(), exe, snapshot)
		return append([]string(nil), cmd.Args...)
	default:
		return nil
	}
}

func (s *Supervisor) commandContext(ctx context.Context, command []string, snapshot RunnerSnapshot) (*exec.Cmd, error) {
	if len(command) == 0 {
		return nil, errors.New("runner command is empty")
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	if snapshot.Backend == BackendOpenVINO && snapshot.Device != "" {
		cmd.Env = setEnv(os.Environ(), "GGML_OPENVINO_DEVICE", snapshot.Device)
	}
	switch snapshot.Runtime {
	case RuntimeLiteRT:
		platform.SetCommandEnv(cmd, platform.LiteRTCacheEnv, string(s.liteRTCacheDir))
	case RuntimeLlamaCPP:
		platform.SetCommandEnv(cmd, platform.LlamaCacheEnv, s.llamaCacheDir)
	}
	configureManagedProcess(cmd)
	return cmd, nil
}

// setEnv replaces every existing value for key so the child observes exactly
// one value regardless of the platform's duplicate-variable lookup rules.
func setEnv(env []string, key, value string) []string {
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		name, _, ok := strings.Cut(entry, "=")
		if ok && (name == key || (runtime.GOOS == "windows" && strings.EqualFold(name, key))) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, key+"="+value)
}

func buildLiteRTServeCommand(exe string, snapshot RunnerSnapshot, verbose bool) []string {
	args := litert.BuildServeCommandContext(context.Background(), exe, snapshot.Host, snapshot.Port, verbose).Args
	if snapshot.LiteRT == nil || snapshot.LiteRT.ConfigPath == "" {
		return append([]string(nil), args...)
	}
	return append(append([]string(nil), args...), "--config", snapshot.LiteRT.ConfigPath)
}

func normalizedCommandOverride(command []string, commandLine string) ([]string, error) {
	if strings.TrimSpace(commandLine) != "" {
		parsed, err := splitCommandLine(commandLine)
		if err != nil {
			return nil, err
		}
		return normalizedCommandArgs(parsed), nil
	}
	return normalizedCommandArgs(command), nil
}

func normalizedCommandArgs(command []string) []string {
	normalized := make([]string, 0, len(command))
	for _, arg := range command {
		arg = strings.TrimSpace(arg)
		if arg == "" {
			continue
		}
		normalized = append(normalized, arg)
	}
	return normalized
}

func splitCommandLine(line string) ([]string, error) {
	var args []string
	var builder strings.Builder
	var inSingle bool
	var inDouble bool
	var hasToken bool

	flush := func() {
		if !hasToken {
			return
		}
		args = append(args, builder.String())
		builder.Reset()
		hasToken = false
	}

	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		char := runes[i]
		switch {
		case char == '\\' && !inSingle:
			if i+1 < len(runes) && commandLineEscapes(runes[i+1], inDouble) {
				i++
				builder.WriteRune(runes[i])
			} else {
				builder.WriteRune(char)
			}
			hasToken = true
		case char == '\'' && !inDouble:
			inSingle = !inSingle
			hasToken = true
		case char == '"' && !inSingle:
			inDouble = !inDouble
			hasToken = true
		case (char == ' ' || char == '\t' || char == '\n' || char == '\r') && !inSingle && !inDouble:
			flush()
		default:
			builder.WriteRune(char)
			hasToken = true
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("runner command has unclosed quote")
	}
	flush()
	return args, nil
}

func commandLineEscapes(char rune, inDouble bool) bool {
	return char == '\\' || char == '"' || (!inDouble && (char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == '\''))
}

func buildLlamaServerCommand(ctx context.Context, exe string, snapshot RunnerSnapshot) *exec.Cmd {
	modelID := snapshot.ModelID
	if modelID == "" {
		modelID = snapshot.ID
	}

	args := []string{
		"-m",
		snapshot.ModelPath,
		"--alias",
		modelID,
		"--host",
		snapshot.Host,
		"--port",
		strconv.Itoa(snapshot.Port),
	}
	if usesGPUBackend(snapshot.Backend) {
		args = append(args, "--n-gpu-layers", "999")
	}
	if snapshot.Device != "" {
		device := snapshot.Device
		if snapshot.Backend == BackendOpenVINO {
			device = "OPENVINO0"
		}
		args = append(args, "--device", device)
	}
	switch snapshot.Role {
	case RoleEmbedding:
		args = append(args, "--embedding", "--pooling", "last")
	case RoleReranking:
		args = append(args, "--embedding", "--pooling", "rank", "--reranking")
	}

	return exec.CommandContext(ctx, exe, args...)
}

func usesGPUBackend(backend Backend) bool {
	switch backend {
	case BackendGPU, BackendMetal, BackendVulkan, BackendCUDA, BackendCUDA12, BackendCUDA13, BackendOpenVINO, BackendSYCL, BackendNPU:
		return true
	default:
		return false
	}
}

func detectExecutableVersion(exe, cacheDir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	cmd := platform.SetCommandEnv(exec.CommandContext(ctx, exe, "--version"), platform.LlamaCacheEnv, cacheDir)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "unknown"
	}
	version := strings.TrimSpace(string(output))
	if version == "" {
		return "unknown"
	}
	return version
}
