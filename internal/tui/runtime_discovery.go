package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

var (
	hardwareInventoryOnce sync.Once
	hardwareInventory     hardware.Inventory
)

func litertBackendOptions() []string {
	return []string{"cpu", "gpu", "npu"}
}

func (m Model) litertBackendOptions() []string {
	return m.visibleBackendOptions("litert", litertBackendOptions())
}

func llamaTypeOptions() []string {
	return []string{"cpu", "gpu", "metal", "openvino", "cuda13", "cuda12", "sycl"}
}

func (m Model) llamaTypeOptions() []string {
	return m.visibleBackendOptions("llamacpp", m.availableLlamaTypeOptions())
}

func (m Model) availableLlamaTypeOptions() []string {
	available := map[string]bool{}
	for _, variant := range m.llamaRuntimeVariants {
		backend := variant.Backend
		if backend == "" {
			backend = llamaRuntimeType(variant.Name)
		}
		available[backend] = true
	}

	options := []string{}
	for _, option := range llamaTypeOptions() {
		if available[option] {
			options = append(options, option)
		}
	}
	return options
}

func (m Model) visibleBackendOptions(runtimeName string, options []string) []string {
	visible := make([]string, 0, len(options))
	for _, option := range options {
		if m.backendStatus.Visible(runtimeName, option) {
			visible = append(visible, option)
		}
	}
	return visible
}

func (m Model) filterLlamaRuntimeVariants(variants []llamaRuntimeVariant) []llamaRuntimeVariant {
	filtered := make([]llamaRuntimeVariant, 0, len(variants))
	for _, variant := range variants {
		backend := variant.Backend
		if backend == "" {
			backend = llamaRuntimeType(variant.Name)
		}
		if m.backendStatus.Visible("llamacpp", backend) {
			filtered = append(filtered, variant)
		}
	}
	return filtered
}

func (m Model) firstAvailableLlamaType() string {
	for _, backend := range m.availableLlamaTypeOptions() {
		if m.backendStatus.Visible("llamacpp", backend) {
			return backend
		}
	}
	return firstString(m.llamaTypeOptions(), "cpu")
}

func (m Model) wizardDevices() []llamaDevice {
	if m.launchWorkspace.state.runtime != "llamacpp" || !usesWizardGPUBackend(m.launchWorkspace.state.backend) {
		return nil
	}
	variant, ok := m.selectedLlamaRuntimeVariant()
	if !ok {
		return nil
	}
	return append([]llamaDevice(nil), variant.Devices...)
}

func (m Model) wizardDeviceError() string {
	variant, ok := m.selectedLlamaRuntimeVariant()
	if !ok || !usesWizardGPUBackend(m.launchWorkspace.state.backend) {
		return ""
	}
	return variant.DeviceError
}

func llamaRuntimeType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "cuda-13") || strings.Contains(lower, "cuda13") || strings.Contains(lower, "cuda-13."):
		return "cuda13"
	case strings.Contains(lower, "cuda-12") || strings.Contains(lower, "cuda12") || strings.Contains(lower, "cuda-12."):
		return "cuda12"
	case strings.Contains(lower, "macos"):
		return "metal"
	case strings.Contains(lower, "openvino"):
		return "openvino"
	case strings.Contains(lower, "sycl"):
		return "sycl"
	case strings.Contains(lower, "vulkan"), strings.Contains(lower, "hip"), strings.Contains(lower, "radeon"), strings.Contains(lower, "opencl"):
		return "gpu"
	default:
		return "cpu"
	}
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func firstString(values []string, fallbackValue string) string {
	if len(values) == 0 {
		return fallbackValue
	}
	return values[0]
}

func loadBackendStatus(path string) runtimeconfig.Status {
	status, err := runtimeconfig.Load(path)
	if err != nil {
		return runtimeconfig.Status{}
	}
	return status
}

type backendStatusCache struct {
	valid  bool
	path   string
	stat   fileStatKey
	status runtimeconfig.Status
}

func (m *Model) loadCachedBackendStatus() runtimeconfig.Status {
	stat := statFileKey(m.backendConfigPath)
	if m.backendStatusCache.valid && m.backendStatusCache.path == m.backendConfigPath && m.backendStatusCache.stat == stat {
		return m.backendStatusCache.status
	}

	status, err := runtimeconfig.Load(m.backendConfigPath)
	if err != nil {
		if m.backendStatusCache.valid && m.backendStatusCache.path == m.backendConfigPath {
			status = m.backendStatusCache.status
		} else {
			status = runtimeconfig.Status{}
		}
	}
	m.backendStatusCache = backendStatusCache{
		valid:  true,
		path:   m.backendConfigPath,
		stat:   stat,
		status: status,
	}
	return status
}

func (m *Model) invalidateBackendStatusCache() {
	m.backendStatusCache = backendStatusCache{}
}

func loadHardwareReadiness(ctx context.Context, path string) (hardware.Inventory, backendreadiness.Report) {
	hardwareInventoryOnce.Do(func() {
		hardwareInventory, _ = hardware.NewCollector().Inventory(ctx)
	})
	return hardwareInventory, backendreadiness.Evaluate(hardwareInventory, loadBackendStatus(path))
}

func resolveBackendConfigPath(path string) string {
	if strings.TrimSpace(path) != "" {
		return path
	}
	if envPath := os.Getenv("RUNTIME_BACKEND_CONFIG"); strings.TrimSpace(envPath) != "" {
		return envPath
	}
	if repoRoot := findRepoRoot(); repoRoot != "" {
		return runtimeconfig.DefaultPath(repoRoot)
	}
	return filepath.FromSlash("runtime-config/backends.json")
}

func discoverLlamaRuntimeVariants(root string) []llamaRuntimeVariant {
	root = resolveLlamaRuntimeRoot(root)
	entries, err := os.ReadDir(root)
	if err != nil {
		return []llamaRuntimeVariant{}
	}

	variants := make([]llamaRuntimeVariant, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		executable := runtimeinstaller.FindLlamaServerExecutable(dir)
		if executable == "" {
			continue
		}
		backend := llamaRuntimeType(entry.Name())
		devices, deviceErr := discoverLlamaDevices(backend, entry.Name(), func(environment map[string]string) (string, error) {
			return runLlamaDeviceList(executable, environment)
		})
		deviceError := ""
		if deviceErr != nil {
			deviceError = deviceErr.Error()
		}
		variants = append(variants, llamaRuntimeVariant{
			Name:        entry.Name(),
			Backend:     backend,
			Executable:  executable,
			Devices:     devices,
			DeviceError: deviceError,
		})
	}
	sort.Slice(variants, func(left int, right int) bool {
		return variants[left].Name < variants[right].Name
	})
	return variants
}

type llamaRuntimeVariantCache struct {
	valid    bool
	root     string
	rootStat fileStatKey
	variants []llamaRuntimeVariant
}

func (m *Model) discoverCachedLlamaRuntimeVariants() []llamaRuntimeVariant {
	root := resolveLlamaRuntimeRoot(m.llamaRuntimeRoot)
	stat := statFileKey(root)
	if m.llamaRuntimeCache.valid && m.llamaRuntimeCache.root == root && m.llamaRuntimeCache.rootStat == stat {
		return cloneLlamaRuntimeVariants(m.llamaRuntimeCache.variants)
	}

	variants := discoverLlamaRuntimeVariants(root)
	m.llamaRuntimeCache = llamaRuntimeVariantCache{
		valid:    true,
		root:     root,
		rootStat: stat,
		variants: cloneLlamaRuntimeVariants(variants),
	}
	return variants
}

func (m *Model) invalidateLlamaRuntimeVariantsCache() {
	m.llamaRuntimeCache = llamaRuntimeVariantCache{}
}

func cloneLlamaRuntimeVariants(variants []llamaRuntimeVariant) []llamaRuntimeVariant {
	if len(variants) == 0 {
		return nil
	}
	out := make([]llamaRuntimeVariant, len(variants))
	for index, variant := range variants {
		out[index] = variant
		out[index].Devices = append([]llamaDevice(nil), variant.Devices...)
	}
	return out
}

type fileStatKey struct {
	exists  bool
	modTime time.Time
	mode    os.FileMode
}

func statFileKey(path string) fileStatKey {
	info, err := os.Stat(path)
	if err != nil {
		return fileStatKey{exists: !errors.Is(err, os.ErrNotExist)}
	}
	return fileStatKey{
		exists:  true,
		modTime: info.ModTime(),
		mode:    info.Mode(),
	}
}

func resolveLlamaRuntimeRoot(root string) string {
	if strings.TrimSpace(root) != "" {
		return root
	}
	if envRoot := os.Getenv("LLAMA_RUNTIME_ROOT"); strings.TrimSpace(envRoot) != "" {
		return envRoot
	}
	if repoRoot := findRepoRoot(); repoRoot != "" {
		return filepath.Join(repoRoot, "llama-runtimes")
	}
	return "llama-runtimes"
}

func findRepoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if stat, err := os.Stat(filepath.Join(dir, "llama-runtimes")); err == nil && stat.IsDir() {
			return dir
		}
		if stat, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !stat.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

type llamaDeviceCommand func(map[string]string) (string, error)

func discoverLlamaDevices(backend string, runtimeName string, run llamaDeviceCommand) ([]llamaDevice, error) {
	if !usesWizardGPUBackend(backend) {
		return nil, nil
	}
	if backend == "openvino" {
		return discoverOpenVINODevices(run)
	}
	output, err := run(nil)
	if err != nil {
		return nil, err
	}
	prefix := llamaDevicePrefix(backend, runtimeName)
	devices := parseLlamaDevices(output)
	filtered := devices[:0]
	for _, device := range devices {
		if prefix == "" || strings.HasPrefix(strings.ToLower(device.ID), strings.ToLower(prefix)) {
			device.Target = device.ID
			filtered = append(filtered, device)
		}
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("runtime reported no %s devices", backend)
	}
	return filtered, nil
}

func discoverOpenVINODevices(run llamaDeviceCommand) ([]llamaDevice, error) {
	var devices []llamaDevice
	var firstErr error
	probe := func(target string) bool {
		output, err := run(map[string]string{"GGML_OPENVINO_DEVICE": target})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return false
		}
		lower := strings.ToLower(output)
		if strings.Contains(lower, "is not available") && strings.Contains(lower, "fallback to cpu") {
			return false
		}
		for _, device := range parseLlamaDevices(output) {
			if strings.HasPrefix(strings.ToUpper(device.ID), "OPENVINO") {
				devices = append(devices, llamaDevice{ID: device.ID, Target: target, Description: "OpenVINO " + target})
				return true
			}
		}
		return false
	}

	indexedGPU := false
	for index := 0; index < 8; index++ {
		target := fmt.Sprintf("GPU.%d", index)
		if !probe(target) {
			break
		}
		indexedGPU = true
	}
	if !indexedGPU {
		probe("GPU")
	}
	probe("NPU")
	probe("CPU")
	if len(devices) > 0 {
		return devices, nil
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, errors.New("runtime reported no OpenVINO devices")
}

func parseLlamaDevices(output string) []llamaDevice {
	var devices []llamaDevice
	inList := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "Available devices:" {
			inList = true
			continue
		}
		if !inList || line == "" {
			continue
		}
		id, description, ok := strings.Cut(line, ":")
		id = strings.TrimSpace(id)
		if !ok || id == "" || strings.ContainsAny(id, " \t") {
			continue
		}
		devices = append(devices, llamaDevice{ID: id, Description: strings.TrimSpace(description)})
	}
	return devices
}

func llamaDevicePrefix(backend string, runtimeName string) string {
	switch backend {
	case "cuda", "cuda12", "cuda13":
		return "CUDA"
	case "sycl":
		return "SYCL"
	case "metal":
		return "MTL"
	case "vulkan":
		return "Vulkan"
	}
	lower := strings.ToLower(runtimeName)
	switch {
	case strings.Contains(lower, "vulkan"):
		return "Vulkan"
	case strings.Contains(lower, "hip"), strings.Contains(lower, "radeon"):
		return "ROCm"
	case strings.Contains(lower, "opencl"):
		return "OpenCL"
	default:
		return ""
	}
}

func runLlamaDeviceList(executable string, environment map[string]string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "--list-devices")
	if len(environment) > 0 {
		cmd.Env = os.Environ()
		for key, value := range environment {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	output, err := cmd.CombinedOutput()
	text := string(output)
	if err != nil {
		if ctx.Err() != nil {
			return text, fmt.Errorf("%s --list-devices: %w", filepath.Base(executable), ctx.Err())
		}
		return text, fmt.Errorf("%s --list-devices: %w", filepath.Base(executable), err)
	}
	return text, nil
}

func backendForLlamaRuntime(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "cuda"):
		return "cuda"
	case strings.Contains(lower, "vulkan"):
		return "vulkan"
	case strings.Contains(lower, "openvino"):
		return "openvino"
	case strings.Contains(lower, "sycl"):
		return "sycl"
	case strings.Contains(lower, "hip") || strings.Contains(lower, "radeon"):
		return "gpu"
	case strings.Contains(lower, "opencl"):
		return "gpu"
	case strings.Contains(lower, "macos"):
		return "metal"
	default:
		return "cpu"
	}
}

func (m Model) wizardEffectiveOffloadMode() string {
	if !m.wizardOffloadApplies() {
		return ""
	}
	if m.hasWizardOverride("fit") || m.hasWizardOverride("gpu-layers") || m.hasWizardRemovedDefault("fit") || m.hasWizardRemovedDefault("gpu-layers") {
		return "custom"
	}
	if m.launchWorkspace.state.offloadMode == "offload-all" {
		return "offload-all"
	}
	return "fit-to-memory"
}

func (m Model) wizardBackendOptionLabel(runtimeName string, backend string) string {
	state := m.readinessState(runtimeName, backend)
	if state == "" {
		return backend
	}
	return backend + " " + readinessStateLetter(state)
}

func (m Model) readinessState(runtimeName string, backend string) string {
	if runtimeName == "llamacpp" {
		for _, variant := range m.llamaRuntimeVariants {
			if variant.Backend == backend && len(variant.Devices) > 0 {
				return backendreadiness.StateAvailable
			}
		}
	}
	for _, record := range m.backendReadiness.Backends {
		if record.Runtime == runtimeName && record.Backend == backend {
			return record.State
		}
	}
	if runtimeName == "llamacpp" && strings.HasPrefix(backend, "cuda") {
		for _, record := range m.backendReadiness.Backends {
			if record.Runtime == runtimeName && record.Backend == "cuda" && cudaReadinessMatchesBackend(record, backend) {
				return record.State
			}
		}
	}
	return ""
}

func cudaReadinessMatchesBackend(record backendreadiness.Record, backend string) bool {
	major := strings.TrimPrefix(backend, "cuda")
	if major == "" || major == backend {
		return false
	}
	for _, key := range []string{"cudaToolkitMajor", "cudaDriverSupportedMajor"} {
		if strings.TrimSpace(record.Metadata[key]) == major {
			return true
		}
	}
	return false
}

func readinessStateLetter(state string) string {
	switch state {
	case backendreadiness.StateAvailable:
		return "A"
	case backendreadiness.StateLikely:
		return "L"
	case backendreadiness.StateMissing:
		return "M"
	case backendreadiness.StateUnsupported:
		return "U"
	default:
		return "?"
	}
}
