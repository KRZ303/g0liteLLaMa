package hardware

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/platform"
)

const defaultInventoryTimeout = 15 * time.Second

type Inventory struct {
	OS           string        `json:"os"`
	OSVersion    string        `json:"osVersion,omitempty"`
	Architecture string        `json:"architecture"`
	CPU          CPUInfo       `json:"cpu"`
	GPUs         []GPU         `json:"gpus"`
	Accelerators []Accelerator `json:"accelerators"`
}

type CPUInfo struct {
	Model        string `json:"model,omitempty"`
	LogicalCores int    `json:"logicalCores"`
}

type GPU struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Vendor       string    `json:"vendor"`
	Kind         string    `json:"kind"`
	Accelerators []string  `json:"accelerators"`
	CUDA         *CUDAInfo `json:"cuda,omitempty"`
}

func (g GPU) MarshalJSON() ([]byte, error) {
	type alias GPU
	if g.Accelerators == nil {
		g.Accelerators = []string{}
	}
	return json.Marshal(alias(g))
}

type CUDAInfo struct {
	DeviceIndex            *int   `json:"-"`
	DriverSupportedVersion string `json:"driverSupportedVersion,omitempty"`
	ToolkitVersion         string `json:"toolkitVersion,omitempty"`
	DriverSupportedMajor   int    `json:"driverSupportedMajor,omitempty"`
	ToolkitMajor           int    `json:"toolkitMajor,omitempty"`
	DriverSupportedSource  string `json:"driverSupportedSource,omitempty"`
	ToolkitSource          string `json:"toolkitSource,omitempty"`
}

type Accelerator struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Source string `json:"source,omitempty"`
}

type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type FileReader interface {
	ReadFile(string) ([]byte, error)
}

type Collector struct {
	GOOS   string
	GOARCH string
	NumCPU int
	Runner Runner
	Reader FileReader
}

func NewCollector() Collector {
	return Collector{}
}

func (c Collector) Inventory(ctx context.Context) (Inventory, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultInventoryTimeout)
		defer cancel()
	}
	c = c.withDefaults()
	inv := Inventory{
		OS:           c.GOOS,
		Architecture: c.GOARCH,
		CPU:          CPUInfo{LogicalCores: c.NumCPU},
	}
	addAccelerator(&inv, "cpu", "available", "runtime")

	switch c.GOOS {
	case "darwin":
		c.collectDarwin(ctx, &inv)
	case "windows":
		c.collectWindows(ctx, &inv)
	case "linux":
		c.collectLinux(ctx, &inv)
	}
	c.collectCUDA(ctx, &inv)
	c.collectVulkan(ctx, &inv)
	c.collectROCm(ctx, &inv)
	return inv, ctx.Err()
}

func (c Collector) withDefaults() Collector {
	if c.GOOS == "" {
		c.GOOS = runtime.GOOS
	}
	if c.GOARCH == "" {
		c.GOARCH = runtime.GOARCH
	}
	if c.NumCPU == 0 {
		c.NumCPU = runtime.NumCPU()
	}
	if c.Runner == nil {
		c.Runner = commandRunner{}
	}
	if c.Reader == nil {
		c.Reader = fileReader{}
	}
	return c
}

func (c Collector) collectDarwin(ctx context.Context, inv *Inventory) {
	inv.OSVersion = c.runText(ctx, "sw_vers", "-productVersion")
	inv.CPU.Model = c.runText(ctx, "sysctl", "-n", "machdep.cpu.brand_string")
	for _, gpu := range parseDarwinGPUs(c.runText(ctx, "system_profiler", "SPDisplaysDataType")) {
		inv.GPUs = append(inv.GPUs, gpu)
		if hasString(gpu.Accelerators, "metal") {
			addAccelerator(inv, "metal", "available", "system_profiler")
		}
	}
}

func (c Collector) collectWindows(ctx context.Context, inv *Inventory) {
	inv.OSVersion = c.runText(ctx, "powershell.exe", "-NoProfile", "-Command", "(Get-CimInstance Win32_OperatingSystem).Caption")
	inv.CPU.Model = c.runText(ctx, "powershell.exe", "-NoProfile", "-Command", "(Get-CimInstance Win32_Processor | Select-Object -First 1 -ExpandProperty Name)")
	out := c.runText(ctx, "powershell.exe", "-NoProfile", "-Command", "Get-CimInstance Win32_VideoController | Select-Object Name,AdapterCompatibility,PNPDeviceID | ConvertTo-Json")
	inv.GPUs = append(inv.GPUs, parseWindowsGPUs(out)...)
}

func (c Collector) collectLinux(ctx context.Context, inv *Inventory) {
	if out, err := c.Reader.ReadFile("/etc/os-release"); err == nil {
		inv.OSVersion = parseOSRelease(out)
	}
	if out, err := c.Reader.ReadFile("/proc/cpuinfo"); err == nil {
		inv.CPU.Model = parseLinuxCPUModel(out)
	}
	inv.GPUs = append(inv.GPUs, parseLSPCI(c.runText(ctx, "lspci", "-mm"))...)
}

func (c Collector) collectCUDA(ctx context.Context, inv *Inventory) {
	out := c.runText(ctx, "nvidia-smi", "--query-gpu=index,name,driver_version,cuda_version", "--format=csv,noheader")
	if out == "" {
		out = c.runText(ctx, "nvidia-smi")
	}
	cudas := parseNVIDIASMI(out)
	for _, gpu := range cudas {
		mergeGPU(inv, gpu)
	}
	toolkit := c.detectCUDAToolkit(ctx)
	if toolkit.ToolkitVersion != "" {
		for i := range inv.GPUs {
			if inv.GPUs[i].CUDA == nil {
				continue
			}
			inv.GPUs[i].CUDA.ToolkitVersion = toolkit.ToolkitVersion
			inv.GPUs[i].CUDA.ToolkitMajor = toolkit.ToolkitMajor
			inv.GPUs[i].CUDA.ToolkitSource = toolkit.ToolkitSource
		}
	}
	for _, gpu := range inv.GPUs {
		if gpu.CUDA != nil {
			addAccelerator(inv, "cuda", "available", "nvidia-smi")
			return
		}
	}
}

func (c Collector) detectCUDAToolkit(ctx context.Context) CUDAInfo {
	if toolkit := parseNVCC(c.runText(ctx, "nvcc", "--version")); toolkit.ToolkitVersion != "" {
		return toolkit
	}
	for _, path := range cudaVersionFiles() {
		if out, err := c.Reader.ReadFile(path); err == nil {
			if toolkit := parseCUDAVersionFile(path, out); toolkit.ToolkitVersion != "" {
				return toolkit
			}
		}
	}
	return CUDAInfo{}
}

func (c Collector) collectVulkan(ctx context.Context, inv *Inventory) {
	if c.runText(ctx, "vulkaninfo", "--summary") == "" {
		return
	}
	addAccelerator(inv, "vulkan", "available", "vulkaninfo")
	for i := range inv.GPUs {
		if inv.GPUs[i].Kind != "virtual/software" {
			addString(&inv.GPUs[i].Accelerators, "vulkan")
		}
	}
}

func (c Collector) collectROCm(ctx context.Context, inv *Inventory) {
	if c.runText(ctx, "rocminfo") == "" {
		return
	}
	addAccelerator(inv, "rocm", "available", "rocminfo")
	for i := range inv.GPUs {
		if inv.GPUs[i].Vendor == "AMD" {
			addString(&inv.GPUs[i].Accelerators, "rocm")
		}
	}
}

func (c Collector) runText(ctx context.Context, name string, args ...string) string {
	out, err := c.Runner.Run(ctx, name, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type commandRunner struct{}

func (commandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return platform.CombinedOutput(ctx, platform.CommandContext(ctx, name, args...))
}

type fileReader struct{}

func (fileReader) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func parseWindowsGPUs(out string) []GPU {
	if strings.TrimSpace(out) == "" {
		return nil
	}
	var rows []struct {
		Name                 string
		AdapterCompatibility string
		PNPDeviceID          string
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		var row struct {
			Name                 string
			AdapterCompatibility string
			PNPDeviceID          string
		}
		if err := json.Unmarshal([]byte(out), &row); err != nil {
			return nil
		}
		rows = []struct {
			Name                 string
			AdapterCompatibility string
			PNPDeviceID          string
		}{row}
	}
	gpus := make([]GPU, 0, len(rows))
	for i, row := range rows {
		vendor := detectVendor(row.AdapterCompatibility + " " + row.Name)
		gpus = append(gpus, GPU{
			ID:     "gpu-" + strconv.Itoa(i),
			Name:   strings.TrimSpace(row.Name),
			Vendor: vendor,
			Kind:   detectKind(vendor, row.Name+" "+row.PNPDeviceID),
		})
	}
	return gpus
}

func parseDarwinGPUs(out string) []GPU {
	var gpus []GPU
	var current *GPU
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Chipset Model:"):
			name := strings.TrimSpace(strings.TrimPrefix(line, "Chipset Model:"))
			gpus = append(gpus, GPU{
				ID:     "gpu-" + strconv.Itoa(len(gpus)),
				Name:   name,
				Vendor: detectVendor(name),
				Kind:   detectKind(detectVendor(name), name),
			})
			current = &gpus[len(gpus)-1]
		case current != nil && strings.HasPrefix(line, "Bus:") && strings.Contains(strings.ToLower(line), "built-in"):
			current.Kind = "integrated"
		case current != nil && strings.HasPrefix(line, "Metal") && !strings.Contains(strings.ToLower(line), "unsupported"):
			addString(&current.Accelerators, "metal")
		}
	}
	return gpus
}

func parseLSPCI(out string) []GPU {
	var gpus []GPU
	reader := csv.NewReader(strings.NewReader(out))
	reader.Comma = ' '
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	for {
		fields, err := reader.Read()
		if err != nil {
			break
		}
		if len(fields) < 4 || !isGPUClass(fields[1]) {
			continue
		}
		vendor := detectVendor(fields[2] + " " + fields[3])
		gpus = append(gpus, GPU{
			ID:     "gpu-" + strconv.Itoa(len(gpus)),
			Name:   strings.TrimSpace(fields[3]),
			Vendor: vendor,
			Kind:   detectKind(vendor, fields[3]),
		})
	}
	return gpus
}

func parseNVIDIASMI(out string) []GPU {
	if strings.TrimSpace(out) == "" {
		return nil
	}
	if strings.Contains(out, "CUDA Version:") {
		version := firstMatch(out, `CUDA Version:\s*([0-9]+(?:\.[0-9]+)?)`)
		if version == "" {
			return nil
		}
		return []GPU{nvidiaGPU("gpu-0", "NVIDIA GPU", version)}
	}
	reader := csv.NewReader(strings.NewReader(out))
	reader.FieldsPerRecord = -1
	var gpus []GPU
	for {
		fields, err := reader.Read()
		if err != nil {
			break
		}
		if len(fields) < 4 {
			continue
		}
		id := "gpu-" + strings.TrimSpace(fields[0])
		gpus = append(gpus, nvidiaGPU(id, strings.TrimSpace(fields[1]), strings.TrimSpace(fields[3])))
	}
	return gpus
}

func nvidiaGPU(id, name, cudaVersion string) GPU {
	var deviceIndex *int
	if value, ok := strings.CutPrefix(id, "gpu-"); ok {
		if parsed, err := strconv.Atoi(value); err == nil && parsed >= 0 {
			deviceIndex = &parsed
		}
	}
	return GPU{
		ID:           id,
		Name:         name,
		Vendor:       "NVIDIA",
		Kind:         "discrete",
		Accelerators: []string{"cuda"},
		CUDA: &CUDAInfo{
			DeviceIndex:            deviceIndex,
			DriverSupportedVersion: cudaVersion,
			DriverSupportedMajor:   versionMajor(cudaVersion),
			DriverSupportedSource:  "nvidia-smi",
		},
	}
}

func parseNVCC(out string) CUDAInfo {
	version := firstMatch(out, `release\s+([0-9]+(?:\.[0-9]+)?)`)
	if version == "" {
		return CUDAInfo{}
	}
	return CUDAInfo{
		ToolkitVersion: version,
		ToolkitMajor:   versionMajor(version),
		ToolkitSource:  "nvcc",
	}
}

func cudaVersionFiles() []string {
	var paths []string
	for _, env := range []string{"CUDA_PATH", "CUDA_HOME"} {
		if root := strings.TrimSpace(os.Getenv(env)); root != "" {
			paths = append(paths,
				filepath.Join(root, "version.json"),
				filepath.Join(root, "version.txt"),
			)
		}
	}
	return append(paths,
		"/usr/local/cuda/version.json",
		"/usr/local/cuda/version.txt",
		`C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\version.json`,
		`C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\version.txt`,
	)
}

func parseCUDAVersionFile(source string, out []byte) CUDAInfo {
	text := string(out)
	version := firstMatch(text, `"version"\s*:\s*"([0-9]+(?:\.[0-9]+){0,2})"`)
	if version == "" {
		version = firstMatch(text, `CUDA\s+Version\s+([0-9]+(?:\.[0-9]+){0,2})`)
	}
	if version == "" {
		return CUDAInfo{}
	}
	return CUDAInfo{
		ToolkitVersion: version,
		ToolkitMajor:   versionMajor(version),
		ToolkitSource:  source,
	}
}

func parseOSRelease(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && key == "PRETTY_NAME" {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}

func parseLinuxCPUModel(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(key) == "model name" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func mergeGPU(inv *Inventory, gpu GPU) {
	if gpu.CUDA != nil {
		if index := matchingNVIDIAGPU(inv.GPUs, gpu); index >= 0 {
			mergeGPUAt(&inv.GPUs[index], gpu)
			return
		}
		inv.GPUs = append(inv.GPUs, gpu)
		return
	}
	for i := range inv.GPUs {
		if sameGPUID(inv.GPUs[i], gpu) {
			mergeGPUAt(&inv.GPUs[i], gpu)
			return
		}
	}
	inv.GPUs = append(inv.GPUs, gpu)
}

func matchingNVIDIAGPU(gpus []GPU, next GPU) int {
	for index, existing := range gpus {
		if existing.Vendor == "NVIDIA" && existing.CUDA != nil && sameCUDADevice(existing.CUDA, next.CUDA) {
			return index
		}
	}
	for index, existing := range gpus {
		if existing.Vendor == "NVIDIA" && existing.CUDA == nil && strings.EqualFold(existing.Name, next.Name) {
			return index
		}
	}
	for index, existing := range gpus {
		if existing.Vendor == "NVIDIA" && existing.CUDA == nil {
			return index
		}
	}
	return -1
}

func sameCUDADevice(left *CUDAInfo, right *CUDAInfo) bool {
	return left != nil && right != nil && left.DeviceIndex != nil && right.DeviceIndex != nil && *left.DeviceIndex == *right.DeviceIndex
}

func mergeGPUAt(existing *GPU, next GPU) {
	if next.Name != "" {
		existing.Name = next.Name
	}
	existing.Vendor = next.Vendor
	existing.Kind = next.Kind
	existing.CUDA = next.CUDA
	addString(&existing.Accelerators, "cuda")
}

func sameGPUID(existing GPU, next GPU) bool {
	return existing.ID == next.ID && existing.Vendor == next.Vendor
}

func detectVendor(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "nvidia"):
		return "NVIDIA"
	case strings.Contains(lower, "intel"):
		return "Intel"
	case strings.Contains(lower, "amd"), strings.Contains(lower, "advanced micro devices"), strings.Contains(lower, "radeon"):
		return "AMD"
	case strings.Contains(lower, "apple"):
		return "Apple"
	case strings.Contains(lower, "qualcomm"), strings.Contains(lower, "adreno"):
		return "Qualcomm"
	case strings.Contains(lower, "microsoft basic"), strings.Contains(lower, "software"):
		return "Microsoft Basic/Software"
	default:
		return "unknown"
	}
}

func detectKind(vendor, text string) string {
	lower := strings.ToLower(text)
	switch {
	case vendor == "Microsoft Basic/Software" || strings.Contains(lower, "virtual") || strings.Contains(lower, "software"):
		return "virtual/software"
	case vendor == "Intel", vendor == "Apple", vendor == "Qualcomm":
		return "integrated"
	case strings.Contains(lower, "integrated"), strings.Contains(lower, "built-in"):
		return "integrated"
	case vendor == "NVIDIA", vendor == "AMD":
		return "discrete"
	default:
		return "unknown"
	}
}

func isGPUClass(class string) bool {
	lower := strings.ToLower(class)
	return strings.Contains(lower, "vga") || strings.Contains(lower, "3d") || strings.Contains(lower, "display")
}

func firstMatch(text, pattern string) string {
	matches := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if len(matches) < 2 {
		return ""
	}
	return matches[1]
}

func versionMajor(version string) int {
	major, _, _ := strings.Cut(version, ".")
	n, _ := strconv.Atoi(major)
	return n
}

func addAccelerator(inv *Inventory, id, state, source string) {
	for _, existing := range inv.Accelerators {
		if existing.ID == id {
			return
		}
	}
	inv.Accelerators = append(inv.Accelerators, Accelerator{ID: id, State: state, Source: source})
}

func addString(values *[]string, value string) {
	if !hasString(*values, value) {
		*values = append(*values, value)
	}
}

func hasString(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}
