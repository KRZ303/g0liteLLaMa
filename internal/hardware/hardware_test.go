package hardware

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWindowsInventoryPreservesIntelIGPUAndNVIDIADGPU(t *testing.T) {
	t.Parallel()

	c := Collector{
		GOOS:   "windows",
		GOARCH: "amd64",
		NumCPU: 16,
		Runner: fakeRunner{
			"powershell.exe\x00-NoProfile\x00-Command\x00(Get-CimInstance Win32_OperatingSystem).Caption":                                 "Microsoft Windows 11 Pro\n",
			"powershell.exe\x00-NoProfile\x00-Command\x00(Get-CimInstance Win32_Processor | Select-Object -First 1 -ExpandProperty Name)": "13th Gen Intel(R) Core(TM) i7-13700H\n",
			"powershell.exe\x00-NoProfile\x00-Command\x00Get-CimInstance Win32_VideoController | Select-Object Name,AdapterCompatibility,PNPDeviceID | ConvertTo-Json": `[
{"Name":"Intel(R) Iris(R) Xe Graphics","AdapterCompatibility":"Intel Corporation","PNPDeviceID":"PCI\\VEN_8086&DEV_A7A0"},
{"Name":"NVIDIA GeForce RTX 4070 Laptop GPU","AdapterCompatibility":"NVIDIA","PNPDeviceID":"PCI\\VEN_10DE&DEV_28E0"}
]`,
			"nvidia-smi\x00--query-gpu=index,name,driver_version,cuda_version\x00--format=csv,noheader": "0, NVIDIA GeForce RTX 4070 Laptop GPU, 552.22, 12.4\n",
		},
	}

	inv, err := c.Inventory(context.Background())
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if inv.OS != "windows" || inv.OSVersion != "Microsoft Windows 11 Pro" || inv.CPU.Model == "" {
		t.Fatalf("host fields = %#v", inv)
	}
	if len(inv.GPUs) != 2 {
		t.Fatalf("gpu count = %d, want 2: %#v", len(inv.GPUs), inv.GPUs)
	}
	assertGPU(t, inv.GPUs, "Intel(R) Iris(R) Xe Graphics", "Intel", "integrated", "")
	nvidia := assertGPU(t, inv.GPUs, "NVIDIA GeForce RTX 4070 Laptop GPU", "NVIDIA", "discrete", "cuda")
	if nvidia.CUDA == nil || nvidia.CUDA.DriverSupportedVersion != "12.4" || nvidia.CUDA.DriverSupportedMajor != 12 {
		t.Fatalf("nvidia cuda = %#v, want driver CUDA 12.4", nvidia.CUDA)
	}
}

func TestWindowsInventoryKeepsNVIDIADeviceIndexesForSelection(t *testing.T) {
	c := Collector{
		GOOS: "windows",
		Runner: fakeRunner{
			"powershell.exe\x00-NoProfile\x00-Command\x00Get-CimInstance Win32_VideoController | Select-Object Name,AdapterCompatibility,PNPDeviceID | ConvertTo-Json": `[
{"Name":"Intel Iris Xe","AdapterCompatibility":"Intel","PNPDeviceID":"PCI\\VEN_8086"},
{"Name":"NVIDIA RTX 4090","AdapterCompatibility":"NVIDIA","PNPDeviceID":"PCI\\VEN_10DE"},
{"Name":"NVIDIA RTX 5090","AdapterCompatibility":"NVIDIA","PNPDeviceID":"PCI\\VEN_10DE"}
]`,
			"nvidia-smi\x00--query-gpu=index,name,driver_version,cuda_version\x00--format=csv,noheader": "0, NVIDIA RTX 4090, 1, 13.0\n1, NVIDIA RTX 5090, 1, 13.0\n",
		},
	}

	inv, err := c.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"NVIDIA RTX 4090": 0, "NVIDIA RTX 5090": 1} {
		gpu := assertGPU(t, inv.GPUs, name, "NVIDIA", "discrete", "cuda")
		if gpu.CUDA == nil || gpu.CUDA.DeviceIndex == nil || *gpu.CUDA.DeviceIndex != want {
			t.Fatalf("%s CUDA index = %#v, want %d", name, gpu.CUDA, want)
		}
	}
}

func TestLinuxInventorySplitsCUDADriverAndToolkitVersions(t *testing.T) {
	t.Parallel()

	c := Collector{
		GOOS:   "linux",
		GOARCH: "amd64",
		NumCPU: 20,
		Runner: fakeRunner{
			"lspci\x00-mm": `00:02.0 "VGA compatible controller" "Intel Corporation" "Raptor Lake-P [Iris Xe Graphics]"
01:00.0 "3D controller" "NVIDIA Corporation" "AD107M [GeForce RTX 4060 Max-Q / Mobile]"`,
			"nvidia-smi\x00--query-gpu=index,name,driver_version,cuda_version\x00--format=csv,noheader": "0, NVIDIA GeForce RTX 4060 Laptop GPU, 550.54.14, 12.4\n",
			"nvcc\x00--version": `Cuda compilation tools, release 13.0, V13.0.48`,
		},
		Reader: fakeReader{
			"/etc/os-release": []byte("PRETTY_NAME=\"Ubuntu 24.04.2 LTS\"\n"),
			"/proc/cpuinfo":   []byte("model name\t: AMD Ryzen 9 7940HS\n"),
		},
	}

	inv, err := c.Inventory(context.Background())
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if len(inv.GPUs) != 2 {
		t.Fatalf("gpu count = %d, want Intel + NVIDIA: %#v", len(inv.GPUs), inv.GPUs)
	}
	nvidia := assertGPU(t, inv.GPUs, "NVIDIA GeForce RTX 4060 Laptop GPU", "NVIDIA", "discrete", "cuda")
	if nvidia.CUDA == nil {
		t.Fatalf("nvidia cuda is nil")
	}
	if nvidia.CUDA.DriverSupportedVersion != "12.4" || nvidia.CUDA.DriverSupportedMajor != 12 {
		t.Fatalf("driver cuda = %#v, want 12.4 major 12", nvidia.CUDA)
	}
	if nvidia.CUDA.ToolkitVersion != "13.0" || nvidia.CUDA.ToolkitMajor != 13 {
		t.Fatalf("toolkit cuda = %#v, want 13.0 major 13", nvidia.CUDA)
	}
	if nvidia.CUDA.DriverSupportedSource != "nvidia-smi" || nvidia.CUDA.ToolkitSource != "nvcc" {
		t.Fatalf("cuda sources = %#v, want nvidia-smi/nvcc", nvidia.CUDA)
	}
}

func TestLinuxInventoryReadsCUDAToolkitVersionFileWhenNVCCMissing(t *testing.T) {
	t.Parallel()

	c := Collector{
		GOOS:   "linux",
		GOARCH: "amd64",
		NumCPU: 8,
		Runner: fakeRunner{
			"lspci\x00-mm": `01:00.0 "3D controller" "NVIDIA Corporation" "AD107M [GeForce RTX 4060 Max-Q / Mobile]"`,
			"nvidia-smi\x00--query-gpu=index,name,driver_version,cuda_version\x00--format=csv,noheader": "0, NVIDIA GeForce RTX 4060 Laptop GPU, 570.00, 12.9\n",
		},
		Reader: fakeReader{
			"/usr/local/cuda/version.json": []byte(`{"cuda":{"version":"13.0.1"}}`),
		},
	}

	inv, err := c.Inventory(context.Background())
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	gpu := assertGPU(t, inv.GPUs, "NVIDIA GeForce RTX 4060 Laptop GPU", "NVIDIA", "discrete", "cuda")
	if gpu.CUDA == nil || gpu.CUDA.ToolkitVersion != "13.0.1" ||
		gpu.CUDA.ToolkitMajor != 13 || gpu.CUDA.ToolkitSource != "/usr/local/cuda/version.json" {
		t.Fatalf("cuda = %#v, want toolkit CUDA 13 from version file", gpu.CUDA)
	}
}

func TestMacOSInventoryReportsAppleMetalGPU(t *testing.T) {
	t.Parallel()

	c := Collector{
		GOOS:   "darwin",
		GOARCH: "arm64",
		NumCPU: 12,
		Runner: fakeRunner{
			"sw_vers\x00-productVersion":               "15.5\n",
			"sysctl\x00-n\x00machdep.cpu.brand_string": "Apple M4 Pro\n",
			"system_profiler\x00SPDisplaysDataType":    "Graphics/Displays:\n\n    Apple M4 Pro:\n\n      Chipset Model: Apple M4 Pro\n      Type: GPU\n      Bus: Built-In\n      Metal Support: Metal 3\n",
		},
	}

	inv, err := c.Inventory(context.Background())
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	gpu := assertGPU(t, inv.GPUs, "Apple M4 Pro", "Apple", "integrated", "metal")
	if len(gpu.Accelerators) != 1 || gpu.Accelerators[0] != "metal" {
		t.Fatalf("accelerators = %#v, want metal", gpu.Accelerators)
	}
}

func TestMissingPlatformToolsReturnPartialInventory(t *testing.T) {
	t.Parallel()

	c := Collector{
		GOOS:   "linux",
		GOARCH: "arm64",
		NumCPU: 4,
		Runner: fakeRunner{},
		Reader: fakeReader{},
	}

	inv, err := c.Inventory(context.Background())
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if inv.OS != "linux" || inv.Architecture != "arm64" || inv.CPU.LogicalCores != 4 {
		t.Fatalf("partial host fields = %#v", inv)
	}
	if len(inv.Accelerators) == 0 || inv.Accelerators[0].ID != "cpu" || inv.Accelerators[0].State != "available" {
		t.Fatalf("accelerators = %#v, want available cpu fallback", inv.Accelerators)
	}
}

func TestInventoryBoundsPlatformCommandsByDefault(t *testing.T) {
	t.Parallel()

	var deadline time.Time
	c := Collector{
		GOOS:   "other",
		GOARCH: "amd64",
		NumCPU: 1,
		Runner: runnerFunc(func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
			deadline, _ = ctx.Deadline()
			return nil, exec.ErrNotFound
		}),
		Reader: fakeReader{},
	}

	if _, err := c.Inventory(context.Background()); err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if deadline.IsZero() || time.Until(deadline) > defaultInventoryTimeout {
		t.Fatalf("command deadline = %v, want within %s", deadline, defaultInventoryTimeout)
	}
}

func TestGPUJSONIncludesEmptyAccelerators(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(GPU{ID: "gpu-0", Name: "Basic Display", Vendor: "unknown", Kind: "unknown"})
	if err != nil {
		t.Fatalf("marshal gpu: %v", err)
	}
	if !strings.Contains(string(raw), `"accelerators":[]`) {
		t.Fatalf("gpu json = %s, want empty accelerators array", string(raw))
	}
}

type fakeRunner map[string]string

func (r fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	key := name + "\x00" + strings.Join(args, "\x00")
	out, ok := r[key]
	if !ok {
		return nil, exec.ErrNotFound
	}
	return []byte(out), nil
}

type runnerFunc func(context.Context, string, ...string) ([]byte, error)

func (f runnerFunc) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f(ctx, name, args...)
}

type fakeReader map[string][]byte

func (r fakeReader) ReadFile(path string) ([]byte, error) {
	out, ok := r[path]
	if !ok {
		return nil, errors.New("missing fixture")
	}
	return out, nil
}

func assertGPU(t *testing.T, gpus []GPU, name string, vendor string, kind string, accelerator string) GPU {
	t.Helper()
	for _, gpu := range gpus {
		if gpu.Name != name {
			continue
		}
		if gpu.Vendor != vendor || gpu.Kind != kind {
			t.Fatalf("%s = %#v, want vendor %q kind %q", name, gpu, vendor, kind)
		}
		if accelerator != "" && !hasString(gpu.Accelerators, accelerator) {
			t.Fatalf("%s accelerators = %#v, want %q", name, gpu.Accelerators, accelerator)
		}
		return gpu
	}
	t.Fatalf("gpu %q not found in %#v", name, gpus)
	return GPU{}
}
