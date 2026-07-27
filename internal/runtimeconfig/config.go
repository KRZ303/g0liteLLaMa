package runtimeconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const defaultConfigRelativePath = "runtime-config/backends.json"

var backendConfigMu sync.Mutex

type BackendResult struct {
	Working bool   `json:"working"`
	Command string `json:"command,omitempty"`
	Model   string `json:"model,omitempty"`
	Tested  string `json:"testedAt,omitempty"`
	Output  string `json:"output,omitempty"`
}

type BackendCombo struct {
	Runtime string
	Backend string
	Result  BackendResult
}

type fileConfig struct {
	Version   int                                 `json:"version"`
	Revision  uint64                              `json:"revision,omitempty"`
	Runtimes  map[string]map[string]BackendResult `json:"runtimes"`
	Overrides map[string]map[string]bool          `json:"overrides,omitempty"`
}

type Status struct {
	configured bool
	revision   uint64
	runtimes   map[string]map[string]BackendResult
	overrides  map[string]map[string]bool
}

var ErrRevisionConflict = errors.New("backend config revision conflict")

func DefaultPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(defaultConfigRelativePath))
}

func Load(path string) (Status, error) {
	if strings.TrimSpace(path) == "" {
		return Status{
			runtimes: map[string]map[string]BackendResult{},
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Status{
				runtimes: map[string]map[string]BackendResult{},
			}, nil
		}
		return Status{}, err
	}

	var decoded fileConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		return Status{}, err
	}

	runtimes := make(map[string]map[string]BackendResult, len(decoded.Runtimes))
	for runtimeName, backendResults := range decoded.Runtimes {
		normalizedRuntime := normalize(runtimeName)
		if normalizedRuntime == "" {
			continue
		}
		runtimes[normalizedRuntime] = make(map[string]BackendResult, len(backendResults))
		for backend, result := range backendResults {
			normalizedBackend := normalize(backend)
			if normalizedBackend == "" {
				continue
			}
			runtimes[normalizedRuntime][normalizedBackend] = result
		}
	}

	return Status{
		configured: true,
		revision:   decoded.Revision,
		runtimes:   runtimes,
		overrides:  normalizedOverrides(decoded.Overrides),
	}, nil
}

// SetBackendOverride atomically applies one operator override. expectedRevision
// is a compare-and-swap token; clear removes only the override, never probe evidence.
func SetBackendOverride(path, runtimeName, backend string, enabled *bool, expectedRevision uint64) (uint64, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return 0, fmt.Errorf("backend config path is empty")
	}
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	if !KnownBackend(runtimeName, backend) {
		return 0, fmt.Errorf("unknown runtime/backend %s/%s", runtimeName, backend)
	}
	backendConfigMu.Lock()
	defer backendConfigMu.Unlock()
	config, err := readFileConfig(path)
	if err != nil {
		return 0, err
	}
	if config.Revision != expectedRevision {
		return config.Revision, fmt.Errorf("%w: expected %d, current %d", ErrRevisionConflict, expectedRevision, config.Revision)
	}
	config.Version = 1
	config.Runtimes = normalizedRuntimeResults(config.Runtimes)
	config.Overrides = normalizedOverrides(config.Overrides)
	if enabled == nil {
		if values := config.Overrides[runtimeName]; values != nil {
			delete(values, backend)
			if len(values) == 0 {
				delete(config.Overrides, runtimeName)
			}
		}
	} else {
		if config.Overrides == nil {
			config.Overrides = map[string]map[string]bool{}
		}
		if config.Overrides[runtimeName] == nil {
			config.Overrides[runtimeName] = map[string]bool{}
		}
		config.Overrides[runtimeName][backend] = *enabled
	}
	config.Revision++
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return config.Revision - 1, fmt.Errorf("encode backend config: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return config.Revision - 1, fmt.Errorf("create backend config directory: %w", err)
	}
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return config.Revision - 1, fmt.Errorf("write backend config: %w", err)
	}
	return config.Revision, nil
}

// SetBackendWorking stores the enabled state for one runtime backend.
func SetBackendWorking(
	path string,
	runtimeName string,
	backend string,
	working bool,
) error {
	return UpdateBackendResult(path, runtimeName, backend, func(result BackendResult) BackendResult {
		result.Working = working
		return result
	})
}

// SetBackendResult stores the full probe result for one runtime backend.
func SetBackendResult(
	path string,
	runtimeName string,
	backend string,
	result BackendResult,
) error {
	return UpdateBackendResult(path, runtimeName, backend, func(BackendResult) BackendResult {
		return result
	})
}

// UpdateBackendResult updates one runtime backend result while preserving the rest of the file.
func UpdateBackendResult(
	path string,
	runtimeName string,
	backend string,
	update func(BackendResult) BackendResult,
) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("backend config path is empty")
	}
	if update == nil {
		return fmt.Errorf("backend result update is nil")
	}

	normalizedRuntime := normalize(runtimeName)
	if normalizedRuntime == "" {
		return fmt.Errorf("runtime name is empty")
	}
	normalizedBackend := normalize(backend)
	if normalizedBackend == "" {
		return fmt.Errorf("backend name is empty")
	}

	backendConfigMu.Lock()
	defer backendConfigMu.Unlock()

	config, err := readFileConfig(path)
	if err != nil {
		return err
	}
	if config.Version == 0 {
		config.Version = 1
	}
	config.Runtimes = normalizedRuntimeResults(config.Runtimes)
	if config.Runtimes == nil {
		config.Runtimes = map[string]map[string]BackendResult{}
	}
	if config.Runtimes[normalizedRuntime] == nil {
		config.Runtimes[normalizedRuntime] = map[string]BackendResult{}
	}

	config.Runtimes[normalizedRuntime][normalizedBackend] = update(config.Runtimes[normalizedRuntime][normalizedBackend])

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backend config: %w", err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create backend config directory: %w", err)
	}
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return fmt.Errorf("write backend config: %w", err)
	}
	return nil
}

func (s Status) Configured() bool {
	return s.configured
}

func (s Status) Visible(runtimeName string, backend string) bool {
	if override, ok := s.Override(runtimeName, backend); ok {
		return override
	}
	if !s.configured {
		return true
	}
	backends := s.runtimes[normalize(runtimeName)]
	if backends == nil {
		return true
	}
	result, ok := backends[normalize(backend)]
	if !ok {
		return true
	}
	return result.Working
}

func (s Status) Revision() uint64 { return s.revision }

func (s Status) Override(runtimeName, backend string) (bool, bool) {
	backends := s.overrides[normalize(runtimeName)]
	if backends == nil {
		return false, false
	}
	value, ok := backends[canonicalBackend(backend)]
	return value, ok
}

func KnownBackend(runtimeName, backend string) bool {
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	switch runtimeName {
	case "litert":
		return backend == "cpu" || backend == "gpu" || backend == "npu"
	case "llamacpp":
		return backend == "cpu" || backend == "gpu" || backend == "metal" || backend == "cuda" || backend == "openvino" || backend == "vulkan" || backend == "sycl"
	default:
		return false
	}
}

// CanonicalBackend returns the stable key used by overrides and readiness.
func CanonicalBackend(value string) string { return canonicalBackend(value) }

func (s Status) Result(runtimeName string, backend string) (BackendResult, bool) {
	backends := s.runtimes[normalize(runtimeName)]
	if backends == nil {
		return BackendResult{}, false
	}
	result, ok := backends[normalize(backend)]
	return result, ok
}

func (s Status) BackendKeys(runtimeName string) []string {
	backends := s.runtimes[normalize(runtimeName)]
	if backends == nil {
		return nil
	}
	keys := make([]string, 0, len(backends))
	for backend := range backends {
		keys = append(keys, backend)
	}
	sort.Strings(keys)
	return keys
}

func (s Status) WorkingBackends() []BackendCombo {
	if !s.configured {
		return nil
	}

	var combos []BackendCombo
	for runtimeName, backendResults := range s.runtimes {
		for backend, result := range backendResults {
			if !result.Working {
				continue
			}
			combos = append(combos, BackendCombo{
				Runtime: runtimeName,
				Backend: backend,
				Result:  result,
			})
		}
	}
	sort.Slice(combos, func(left int, right int) bool {
		if combos[left].Runtime == combos[right].Runtime {
			return combos[left].Backend < combos[right].Backend
		}
		return combos[left].Runtime < combos[right].Runtime
	})
	return combos
}

func normalize(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func canonicalBackend(value string) string {
	value = normalize(value)
	if value == "rocm" || value == "hip" || value == "opencl" {
		return "gpu"
	}
	if strings.HasPrefix(value, "cuda") && len(value) > len("cuda") {
		for _, digit := range value[len("cuda"):] {
			if digit < '0' || digit > '9' {
				return value
			}
		}
		return "cuda"
	}
	return value
}

func readFileConfig(path string) (fileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fileConfig{
				Version:  1,
				Runtimes: map[string]map[string]BackendResult{},
			}, nil
		}
		return fileConfig{}, fmt.Errorf("read backend config: %w", err)
	}

	var decoded fileConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fileConfig{}, fmt.Errorf("decode backend config: %w", err)
	}
	return decoded, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return nil
}

func normalizedRuntimeResults(
	runtimes map[string]map[string]BackendResult,
) map[string]map[string]BackendResult {
	if runtimes == nil {
		return nil
	}

	normalized := make(map[string]map[string]BackendResult, len(runtimes))
	for runtimeName, backendResults := range runtimes {
		normalizedRuntime := normalize(runtimeName)
		if normalizedRuntime == "" {
			continue
		}
		if normalized[normalizedRuntime] == nil {
			normalized[normalizedRuntime] = map[string]BackendResult{}
		}
		for backend, result := range backendResults {
			normalizedBackend := normalize(backend)
			if normalizedBackend == "" {
				continue
			}
			normalized[normalizedRuntime][normalizedBackend] = result
		}
	}
	return normalized
}

func normalizedOverrides(overrides map[string]map[string]bool) map[string]map[string]bool {
	if overrides == nil {
		return nil
	}
	normalized := make(map[string]map[string]bool, len(overrides))
	for runtimeName, backends := range overrides {
		runtimeName = normalize(runtimeName)
		if runtimeName == "" {
			continue
		}
		for backend, value := range backends {
			backend = canonicalBackend(backend)
			if backend == "" {
				continue
			}
			if normalized[runtimeName] == nil {
				normalized[runtimeName] = map[string]bool{}
			}
			normalized[runtimeName][backend] = value
		}
	}
	return normalized
}
