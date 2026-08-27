package launch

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
	"g0litellama/internal/catalog"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

var (
	hardwareOnce   sync.Once
	cachedHardware hardware.Inventory
)

const deviceProbeTimeout = 30 * time.Second

type RuntimeVariantCache struct {
	mu       sync.Mutex
	root     string
	rootStat fileStat
	variants []RuntimeVariant
}

func (c *RuntimeVariantCache) Variants(root string) []RuntimeVariant {
	root = ResolveLlamaRuntimeRoot(root)
	stat := statPath(root)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.root == root && c.rootStat == stat {
		return CloneRuntimeVariants(c.variants)
	}
	c.root = root
	c.rootStat = stat
	c.variants = DiscoverLlamaRuntimeVariants(root)
	return CloneRuntimeVariants(c.variants)
}

func (c *RuntimeVariantCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.root, c.variants = "", nil
	c.rootStat = fileStat{}
}

type BackendStatusCache struct {
	mu     sync.Mutex
	valid  bool
	path   string
	stat   fileStat
	status runtimeconfig.Status
}

func (c *BackendStatusCache) Load(path string) runtimeconfig.Status {
	stat := statPath(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && c.path == path && c.stat == stat {
		return c.status
	}
	status, err := runtimeconfig.Load(path)
	if err != nil && c.valid && c.path == path {
		status = c.status
	}
	c.valid, c.path, c.stat, c.status = true, path, stat, status
	return status
}

func (c *BackendStatusCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.valid = false
}

func LoadBackendStatus(path string) runtimeconfig.Status {
	status, err := runtimeconfig.Load(path)
	if err != nil {
		return runtimeconfig.Status{}
	}
	return status
}

func LoadHardwareReadiness(ctx context.Context, path string) (hardware.Inventory, backendreadiness.Report) {
	hardwareOnce.Do(func() { cachedHardware, _ = hardware.NewCollector().Inventory(ctx) })
	status := LoadBackendStatus(path)
	return cachedHardware, backendreadiness.Evaluate(cachedHardware, status)
}

var (
	LiteRTBackends = []string{"cpu", "gpu", "npu"}
	LlamaBackends  = []string{"cpu", "gpu", "metal", "vulkan", "openvino", "cuda13", "cuda12", "sycl"}
)

type DeviceCommand func(map[string]string) (string, error)

func DiscoverWith(input DiscoveryInput) Discovery {
	variants := input.Variants
	if variants == nil {
		variants = DiscoverLlamaRuntimeVariants(input.LlamaRuntimeRoot)
	}
	variants = FilterRuntimeVariants(variants, input.BackendStatus)
	models := presentModels(input.Models)
	profiles := CloneProfiles(input.Profiles)
	defaults := NormalizeSelection(SelectionFromProfile(input.DefaultProfile))
	defaults = ResolveSelectionDefaults(defaults, variants, models, input.BackendStatus)

	litertExecutable := strings.TrimSpace(input.LiteRTExecutable)
	litertInstalled := litertExecutable != ""
	embeddingBridgeInstalled := false
	for _, candidate := range input.RuntimeCandidates {
		if candidate.Kind == runtimeinstaller.KindLiteRT && candidate.Installed {
			litertInstalled = true
		}
		if candidate.Kind == runtimeinstaller.KindLiteRTEmbedding && candidate.Installed {
			embeddingBridgeInstalled = true
		}
	}
	embeddingModelPresent := false
	for _, model := range input.Models {
		if model.Runtime == RuntimeLiteRT && model.Role == RoleEmbedding && model.State == catalog.StatePresent {
			embeddingModelPresent = true
			break
		}
	}
	litertRoles := []string{RoleMain}
	if embeddingBridgeInstalled && embeddingModelPresent {
		litertRoles = append(litertRoles, RoleEmbedding)
	}
	llamaInstalled := len(variants) > 0
	runtimes := []Runtime{
		{
			ID:             RuntimeLiteRT,
			Label:          "LiteRT-LM",
			Executable:     litertExecutable,
			Installed:      litertInstalled,
			Ready:          litertInstalled && hasRuntimeModel(models, RuntimeLiteRT),
			SupportedRoles: litertRoles,
			Backends:       VisibleBackends(RuntimeLiteRT, LiteRTBackends, input.BackendStatus),
		},
		{
			ID:             RuntimeLlamaCPP,
			Label:          "llama.cpp",
			Installed:      llamaInstalled,
			Ready:          llamaInstalled && hasRuntimeModel(models, RuntimeLlamaCPP),
			SupportedRoles: []string{RoleMain, RoleEmbedding, RoleReranking},
			Backends:       AvailableLlamaBackends(variants, input.BackendStatus),
		},
	}
	var problems []string
	if !litertInstalled {
		runtimes[0].Error = "Install or select a LiteRT-LM runtime."
	}
	if !hasRuntimeModel(models, RuntimeLiteRT) {
		runtimes[0].Ready = false
		problems = append(problems, "No downloaded LiteRT-LM model is available.")
	}
	for _, model := range input.Models {
		if model.Runtime == RuntimeLiteRT && model.Role == RoleEmbedding && model.UnavailableReason != "" {
			problems = append(problems, model.UnavailableReason)
		}
	}
	if !embeddingBridgeInstalled {
		for _, model := range input.Models {
			if model.Runtime == RuntimeLiteRT && model.Role == RoleEmbedding {
				problems = append(problems, runtimeinstaller.LiteRTEmbeddingArtifactUnavailable)
				break
			}
		}
	}
	if !llamaInstalled {
		runtimes[1].Error = "Install a llama.cpp runtime variant."
	}
	if !hasRuntimeModel(models, RuntimeLlamaCPP) {
		runtimes[1].Ready = false
		problems = append(problems, "No downloaded llama.cpp model is available.")
	}
	for _, variant := range variants {
		if variant.DeviceError != "" {
			problems = append(problems, variant.Name+": "+variant.DeviceError)
		}
	}

	return Discovery{
		Runtimes:         runtimes,
		Variants:         CloneRuntimeVariants(variants),
		Models:           append([]catalog.Entry(nil), models...),
		Options:          OptionCatalog(),
		Profiles:         profiles,
		DefaultSelection: defaults,
		BackendReadiness: input.BackendReadiness,
		Errors:           uniqueStrings(problems),
	}
}

func ResolveSelectionDefaults(selection Selection, variants []RuntimeVariant, models []catalog.Entry, status interface{ Visible(string, string) bool }) Selection {
	selection = NormalizeSelection(selection)
	if selection.Runtime == RuntimeLlamaCPP {
		backends := AvailableLlamaBackends(variants, status)
		if !contains(backends, selection.Backend) {
			selection.Backend = first(backends, "cpu")
		}
		variant, ok := SelectVariant(variants, selection.Backend, selection.Variant)
		if ok {
			selection.Variant = variant.Name
			if selection.Device == "" && len(variant.Devices) > 0 {
				selection.Device = firstNonEmpty(variant.Devices[0].Target, variant.Devices[0].ID)
			}
		}
	} else {
		selection.Runtime = RuntimeLiteRT
		backends := VisibleBackends(RuntimeLiteRT, LiteRTBackends, status)
		if !contains(backends, selection.Backend) {
			selection.Backend = first(backends, "cpu")
		}
		selection.Variant = ""
		selection.Device = ""
	}
	compatible := CompatibleModels(models, selection.Runtime, selection.Role)
	if !modelIDPresent(compatible, selection.ModelID) {
		selection.ModelID = ""
		if len(compatible) > 0 {
			selection.ModelID = compatible[0].ID
		}
	}
	return selection
}

func DiscoverLlamaRuntimeVariants(root string) []RuntimeVariant {
	root = ResolveLlamaRuntimeRoot(root)
	entries, err := os.ReadDir(root)
	if err != nil {
		return []RuntimeVariant{}
	}
	variants := make([]RuntimeVariant, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		executable := runtimeinstaller.FindLlamaServerExecutable(filepath.Join(root, entry.Name()))
		if executable == "" {
			continue
		}
		backend := RuntimeBackend(entry.Name())
		devices, deviceErr := DiscoverDevices(backend, entry.Name(), func(environment map[string]string) (string, error) {
			return runDeviceList(executable, environment)
		})
		variant := RuntimeVariant{Name: entry.Name(), Backend: backend, Executable: executable, Devices: devices, Ready: deviceErr == nil}
		if deviceErr != nil {
			variant.DeviceError = deviceErr.Error()
		}
		variants = append(variants, variant)
	}
	sort.Slice(variants, func(i, j int) bool { return variants[i].Name < variants[j].Name })
	return variants
}

func DiscoverDevices(backend, runtimeName string, run DeviceCommand) ([]Device, error) {
	if !UsesGPUBackend(backend) {
		return nil, nil
	}
	if backend == "openvino" {
		return discoverOpenVINODevices(run)
	}
	output, err := run(nil)
	if err != nil {
		return nil, err
	}
	prefix := devicePrefix(backend, runtimeName)
	parsed := ParseDevices(output)
	devices := make([]Device, 0, len(parsed))
	for _, device := range parsed {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(device.ID), strings.ToLower(prefix)) {
			continue
		}
		device.Target = device.ID
		device.Verified = true
		devices = append(devices, device)
	}
	if len(devices) == 0 {
		return nil, fmt.Errorf("runtime reported no %s devices", backend)
	}
	return devices, nil
}

func discoverOpenVINODevices(run DeviceCommand) ([]Device, error) {
	var devices []Device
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
		for _, device := range ParseDevices(output) {
			if strings.HasPrefix(strings.ToUpper(device.ID), "OPENVINO") {
				devices = append(devices, Device{ID: device.ID, Target: target, Description: "OpenVINO " + target, Verified: true})
				return true
			}
		}
		return false
	}
	indexed := false
	for index := 0; index < 8; index++ {
		if !probe(fmt.Sprintf("GPU.%d", index)) {
			break
		}
		indexed = true
	}
	if !indexed {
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

func ParseDevices(output string) []Device {
	var devices []Device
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
		devices = append(devices, Device{ID: id, Description: strings.TrimSpace(description)})
	}
	return devices
}

func RuntimeBackend(name string) string {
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
	case strings.Contains(lower, "vulkan"):
		return "vulkan"
	case strings.Contains(lower, "hip"), strings.Contains(lower, "radeon"), strings.Contains(lower, "opencl"):
		return "gpu"
	default:
		return "cpu"
	}
}

func RuntimeBackendFamily(name string) string {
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
	case strings.Contains(lower, "hip"), strings.Contains(lower, "radeon"), strings.Contains(lower, "opencl"):
		return "gpu"
	case strings.Contains(lower, "macos"):
		return "metal"
	default:
		return "cpu"
	}
}

func FilterRuntimeVariants(variants []RuntimeVariant, status interface{ Visible(string, string) bool }) []RuntimeVariant {
	out := make([]RuntimeVariant, 0, len(variants))
	for _, variant := range variants {
		backend := firstNonEmpty(variant.Backend, RuntimeBackend(variant.Name))
		if status == nil || status.Visible(RuntimeLlamaCPP, backend) {
			variant.Backend = backend
			out = append(out, variant)
		}
	}
	return out
}

func AvailableLlamaBackends(variants []RuntimeVariant, status interface{ Visible(string, string) bool }) []string {
	available := map[string]bool{}
	for _, variant := range variants {
		available[firstNonEmpty(variant.Backend, RuntimeBackend(variant.Name))] = true
	}
	var out []string
	for _, backend := range LlamaBackends {
		if available[backend] && (status == nil || status.Visible(RuntimeLlamaCPP, backend)) {
			out = append(out, backend)
		}
	}
	return out
}

func VisibleBackends(runtimeName string, options []string, status interface{ Visible(string, string) bool }) []string {
	var out []string
	for _, option := range options {
		if status == nil || status.Visible(runtimeName, option) {
			out = append(out, option)
		}
	}
	return out
}

func SelectVariant(variants []RuntimeVariant, backend, name string) (RuntimeVariant, bool) {
	for _, variant := range variants {
		if name != "" && strings.EqualFold(variant.Name, name) && firstNonEmpty(variant.Backend, RuntimeBackend(variant.Name)) == backend {
			return cloneRuntimeVariant(variant), true
		}
	}
	for _, variant := range variants {
		if firstNonEmpty(variant.Backend, RuntimeBackend(variant.Name)) == backend {
			return cloneRuntimeVariant(variant), true
		}
	}
	return RuntimeVariant{}, false
}

func SelectExactVariant(variants []RuntimeVariant, backend, name string) (RuntimeVariant, bool) {
	for _, variant := range variants {
		if strings.EqualFold(variant.Name, name) && firstNonEmpty(variant.Backend, RuntimeBackend(variant.Name)) == backend {
			return cloneRuntimeVariant(variant), true
		}
	}
	return RuntimeVariant{}, false
}

func CompatibleModels(entries []catalog.Entry, runtimeName, role string) []catalog.Entry {
	var out []catalog.Entry
	for _, entry := range entries {
		if entry.State == catalog.StatePresent && entry.Runtime == runtimeName && entry.Role == role {
			out = append(out, entry)
		}
	}
	return out
}

func CloneRuntimeVariants(variants []RuntimeVariant) []RuntimeVariant {
	if variants == nil {
		return nil
	}
	out := make([]RuntimeVariant, len(variants))
	for i, variant := range variants {
		out[i] = cloneRuntimeVariant(variant)
	}
	return out
}

func cloneRuntimeVariant(variant RuntimeVariant) RuntimeVariant {
	variant.Devices = append([]Device(nil), variant.Devices...)
	return variant
}

func ResolveLlamaRuntimeRoot(root string) string {
	if strings.TrimSpace(root) != "" {
		return root
	}
	if envRoot := strings.TrimSpace(os.Getenv("LLAMA_RUNTIME_ROOT")); envRoot != "" {
		return envRoot
	}
	if repoRoot := FindRepoRoot(); repoRoot != "" {
		return filepath.Join(repoRoot, "llama-runtimes")
	}
	return "llama-runtimes"
}

func ResolveBackendConfigPath(path string) string {
	if strings.TrimSpace(path) != "" {
		return path
	}
	if envPath := strings.TrimSpace(os.Getenv("RUNTIME_BACKEND_CONFIG")); envPath != "" {
		return envPath
	}
	if repoRoot := FindRepoRoot(); repoRoot != "" {
		return filepath.Join(repoRoot, "runtime-config", "backends.json")
	}
	return filepath.FromSlash("runtime-config/backends.json")
}

func FindRepoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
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

func runDeviceList(executable string, environment map[string]string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), deviceProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "--list-devices")
	if len(environment) > 0 {
		cmd.Env = os.Environ()
		for key, value := range environment {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return string(output), fmt.Errorf("%s --list-devices: %w", filepath.Base(executable), ctx.Err())
		}
		return string(output), fmt.Errorf("%s --list-devices: %w", filepath.Base(executable), err)
	}
	return string(output), nil
}

func devicePrefix(backend, runtimeName string) string {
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

func BackendReadinessState(report backendreadiness.Report, runtimeName, backend string, variants []RuntimeVariant) string {
	if runtimeName == RuntimeLlamaCPP {
		for _, variant := range variants {
			if variant.Backend == backend && len(variant.Devices) > 0 {
				return backendreadiness.StateAvailable
			}
		}
	}
	for _, record := range report.Backends {
		if record.Runtime == runtimeName && record.Backend == backend {
			return record.State
		}
	}
	if runtimeName == RuntimeLlamaCPP && strings.HasPrefix(backend, "cuda") {
		for _, record := range report.Backends {
			if record.Runtime == runtimeName && record.Backend == "cuda" && cudaReadinessMatches(record, backend) {
				return record.State
			}
		}
	}
	return ""
}

func cudaReadinessMatches(record backendreadiness.Record, backend string) bool {
	major := strings.TrimPrefix(backend, "cuda")
	if major == "" || major == backend {
		return false
	}
	return record.Metadata["cudaToolkitMajor"] == major || record.Metadata["cudaDriverSupportedMajor"] == major
}

func UsesGPUBackend(backend string) bool {
	switch backend {
	case "gpu", "metal", "vulkan", "cuda", "cuda13", "cuda12", "openvino", "sycl":
		return true
	default:
		return false
	}
}

func presentModels(entries []catalog.Entry) []catalog.Entry {
	out := make([]catalog.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.State == catalog.StatePresent {
			out = append(out, entry)
		}
	}
	return out
}

func hasRuntimeModel(entries []catalog.Entry, runtimeName string) bool {
	for _, entry := range entries {
		if entry.Runtime == runtimeName {
			return true
		}
	}
	return false
}

func modelIDPresent(entries []catalog.Entry, id string) bool {
	for _, entry := range entries {
		if entry.ID == id {
			return true
		}
	}
	return false
}

func first(values []string, fallback string) string {
	if len(values) == 0 {
		return fallback
	}
	return values[0]
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func contains(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
