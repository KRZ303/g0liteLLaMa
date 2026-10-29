package backendreadiness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
)

func TestEvaluateAppleGPUReportsLlamaMetalLikely(t *testing.T) {
	t.Parallel()

	report := Evaluate(hardware.Inventory{
		OS: "darwin",
		GPUs: []hardware.GPU{{
			ID:     "gpu-0",
			Name:   "Apple M3",
			Vendor: "Apple",
			Kind:   "integrated",
		}},
	}, runtimeconfig.Status{})

	record := findRecord(t, report.Backends, "llamacpp", "metal")
	if record.State != "likely" {
		t.Fatalf("state = %q, want likely", record.State)
	}
	if !strings.Contains(record.Reason, "Apple GPU") {
		t.Fatalf("reason = %q, want Apple GPU detail", record.Reason)
	}
}

func TestEvaluateMacOSMetalAcceleratorReportsLlamaMetalLikely(t *testing.T) {
	t.Parallel()

	report := Evaluate(hardware.Inventory{
		OS:           "darwin",
		Accelerators: []hardware.Accelerator{{ID: "metal", State: "available", Source: "system_profiler"}},
	}, runtimeconfig.Status{})

	record := findRecord(t, report.Backends, "llamacpp", "metal")
	if record.State != "likely" {
		t.Fatalf("state = %q, want likely", record.State)
	}
}

func TestEvaluateLinuxNVIDIACUDAKeepsStableBackendWithMajorVersionMetadata(t *testing.T) {
	t.Parallel()

	report := Evaluate(hardware.Inventory{
		OS: "linux",
		GPUs: []hardware.GPU{{
			ID:           "gpu-0",
			Name:         "NVIDIA RTX 5090",
			Vendor:       "NVIDIA",
			Kind:         "discrete",
			Accelerators: []string{"cuda"},
			CUDA: &hardware.CUDAInfo{
				DriverSupportedMajor:  12,
				ToolkitMajor:          13,
				DriverSupportedSource: "nvidia-smi",
				ToolkitSource:         "nvcc",
			},
		}},
	}, runtimeconfig.Status{})

	record := findRecord(t, report.Backends, "llamacpp", "cuda")
	if record.State != "likely" {
		t.Fatalf("state = %q, want likely", record.State)
	}
	if !strings.Contains(record.Reason, "driver supports CUDA 12") || !strings.Contains(record.Reason, "toolkit CUDA 13") {
		t.Fatalf("reason = %q, want CUDA major details", record.Reason)
	}
	assertMetadata(t, record.Metadata, "cudaDriverSupportedMajor", "12")
	assertMetadata(t, record.Metadata, "cudaToolkitMajor", "13")
	assertSource(t, record.Sources, "nvidia-smi:driver-cuda-12")
	assertSource(t, record.Sources, "nvcc:toolkit-cuda-13")
}

func TestEvaluateNVIDIAPartialCUDAReportsDoctorMessages(t *testing.T) {
	t.Parallel()
	report := Evaluate(hardware.Inventory{
		OS: "linux",
		GPUs: []hardware.GPU{{
			ID:     "gpu-0",
			Name:   "NVIDIA RTX 4060",
			Vendor: "NVIDIA",
			Kind:   "discrete",
			CUDA:   &hardware.CUDAInfo{DriverSupportedMajor: 12, DriverSupportedSource: "nvidia-smi"},
		}},
	}, runtimeconfig.Status{})

	record := findRecord(t, report.Backends, "llamacpp", "cuda")
	if record.State != "likely" {
		t.Fatalf("state = %q, want likely", record.State)
	}
	assertMetadata(t, record.Metadata, "cudaDriverSupportedMajor", "12")
	if len(record.DoctorMessages) == 0 || !strings.Contains(record.DoctorMessages[0], "CUDA toolkit") {
		t.Fatalf("doctor messages = %#v, want missing toolkit guidance", record.DoctorMessages)
	}
}

func TestEvaluateNVIDIAGPUWithoutCUDAToolsUsesStableBackend(t *testing.T) {
	t.Parallel()
	report := Evaluate(hardware.Inventory{
		OS: "windows",
		GPUs: []hardware.GPU{{
			ID:     "gpu-1",
			Name:   "NVIDIA RTX 4060",
			Vendor: "NVIDIA",
			Kind:   "discrete",
		}},
	}, runtimeconfig.Status{})

	record := findRecord(t, report.Backends, "llamacpp", "cuda")
	if record.State != "unknown" {
		t.Fatalf("state = %q, want unknown", record.State)
	}
	if len(record.DoctorMessages) == 0 || !strings.Contains(record.DoctorMessages[0], "nvidia-smi") {
		t.Fatalf("doctor messages = %#v, want nvidia-smi guidance", record.DoctorMessages)
	}
}

func TestEvaluateWindowsIntelAndNVIDIADistinguishesCPUAndCUDA(t *testing.T) {
	t.Parallel()

	report := Evaluate(hardware.Inventory{
		OS: "windows",
		GPUs: []hardware.GPU{
			{ID: "gpu-0", Name: "Intel Iris Xe", Vendor: "Intel", Kind: "integrated"},
			{ID: "gpu-1", Name: "NVIDIA RTX 4060", Vendor: "NVIDIA", Kind: "discrete"},
		},
	}, runtimeconfig.Status{})

	cpu := findRecord(t, report.Backends, "llamacpp", "cpu")
	cuda := findRecord(t, report.Backends, "llamacpp", "cuda")
	if cpu.State != "available" {
		t.Fatalf("cpu state = %q, want available", cpu.State)
	}
	if cuda.State != "unknown" {
		t.Fatalf("cuda state = %q, want unknown", cuda.State)
	}
	if strings.Contains(cuda.Reason, "Intel") {
		t.Fatalf("cuda reason = %q, should not mention Intel iGPU", cuda.Reason)
	}
}

func TestEvaluateWindowsIntelRequiresOpenVINORuntimeDeviceEvidence(t *testing.T) {
	t.Parallel()

	report := Evaluate(hardware.Inventory{
		OS:  "windows",
		CPU: hardware.CPUInfo{Model: "Intel Core Ultra 9", LogicalCores: 16},
		GPUs: []hardware.GPU{{
			ID:     "gpu-0",
			Name:   "Intel Arc",
			Vendor: "Intel",
			Kind:   "integrated",
		}},
	}, runtimeconfig.Status{})

	record := findRecord(t, report.Backends, "llamacpp", "openvino")
	if record.State != "unknown" {
		t.Fatalf("state = %q, want unknown", record.State)
	}
	if !strings.Contains(record.Reason, "runtime") {
		t.Fatalf("reason = %q, want runtime evidence requirement", record.Reason)
	}
}

func TestEvaluateMissingHardwareToolsKeepsCPUAndDoctorMessages(t *testing.T) {
	t.Parallel()

	report := Evaluate(hardware.Inventory{OS: "linux"}, runtimeconfig.Status{})

	cpu := findRecord(t, report.Backends, "llamacpp", "cpu")
	cuda := findRecord(t, report.Backends, "llamacpp", "cuda")
	metal := findRecord(t, report.Backends, "llamacpp", "metal")
	if cpu.State != "available" {
		t.Fatalf("cpu state = %q, want available", cpu.State)
	}
	if cuda.State != "unknown" {
		t.Fatalf("cuda state = %q, want unknown", cuda.State)
	}
	if metal.State != "unsupported" {
		t.Fatalf("metal state = %q, want unsupported", metal.State)
	}
	if len(cuda.DoctorMessages) == 0 || !strings.Contains(cuda.DoctorMessages[0], "nvidia-smi") {
		t.Fatalf("cuda doctor messages = %#v, want nvidia-smi guidance", cuda.DoctorMessages)
	}
}

func TestEvaluateRuntimeProbeCanMarkLikelyBackendMissing(t *testing.T) {
	t.Parallel()

	status := loadStatus(t, `{
		"version": 1,
		"runtimes": {
			"llamacpp": {
				"cuda13": {"working": false, "output": "llama-server: CUDA backend unavailable"}
			}
		}
	}`)
	report := Evaluate(hardware.Inventory{
		OS: "linux",
		GPUs: []hardware.GPU{{
			ID:     "gpu-0",
			Name:   "NVIDIA RTX 5090",
			Vendor: "NVIDIA",
			CUDA:   &hardware.CUDAInfo{DriverSupportedMajor: 12, ToolkitMajor: 13},
		}},
	}, status)

	record := findRecord(t, report.Backends, "llamacpp", "cuda")
	if record.State != "missing" {
		t.Fatalf("state = %q, want missing", record.State)
	}
	if !strings.Contains(record.Reason, "probe marked backend unavailable") {
		t.Fatalf("reason = %q, want probe override", record.Reason)
	}
	assertSource(t, record.Sources, "runtime-config:llamacpp/cuda13")
}

func TestEvaluateWorkingLlamaProbeMarksBackendAvailable(t *testing.T) {
	t.Parallel()

	status := loadStatus(t, `{
		"version": 1,
		"runtimes": {
			"llamacpp": {
				"metal": {"working": true, "command": "llama-server --probe", "output": "loaded Metal backend"}
			}
		}
	}`)
	report := Evaluate(hardware.Inventory{OS: "darwin"}, status)

	record := findRecord(t, report.Backends, "llamacpp", "metal")
	if record.State != StateAvailable || record.ProbeState != StateAvailable {
		t.Fatalf("llama probe state = %#v, want available", record)
	}
}

func TestEvaluateWorkingProbeWithoutCommandStaysMissing(t *testing.T) {
	t.Parallel()

	status := loadStatus(t, `{
		"version": 1,
		"runtimes": {
			"llamacpp": {
				"metal": {"working": true, "output": "loaded Metal backend"}
			}
		}
	}`)
	report := Evaluate(hardware.Inventory{OS: "darwin"}, status)

	record := findRecord(t, report.Backends, "llamacpp", "metal")
	if record.State == StateAvailable || record.ProbeState == StateAvailable {
		t.Fatalf("commitless llama probe promoted backend: %#v", record)
	}
}

func TestEvaluateRuntimeProbeMatchesLegacyCUDAVersionWithoutMetadata(t *testing.T) {
	t.Parallel()

	status := loadStatus(t, `{
		"version": 1,
		"runtimes": {
			"llamacpp": {
				"cuda14": {"working": false, "output": "future CUDA backend unavailable"}
			}
		}
	}`)
	report := Evaluate(hardware.Inventory{
		OS: "linux",
		GPUs: []hardware.GPU{{
			ID:     "gpu-0",
			Name:   "NVIDIA RTX",
			Vendor: "NVIDIA",
		}},
	}, status)

	record := findRecord(t, report.Backends, "llamacpp", "cuda")
	if record.State != "missing" {
		t.Fatalf("state = %q, want missing", record.State)
	}
	assertSource(t, record.Sources, "runtime-config:llamacpp/cuda14")
}

func TestManualEnablePreservesFailedProbeAndNeverFabricatesGreen(t *testing.T) {
	t.Parallel()
	status := loadStatus(t, `{
  "version": 1,
  "revision": 7,
  "runtimes": {"llamacpp":{"cuda13":{"working":false,"testedAt":"2026-07-23T10:00:00Z","output":"driver missing"}}},
  "overrides": {"llamacpp":{"cuda":true}}
}`)
	report := Evaluate(hardware.Inventory{OS: "linux", GPUs: []hardware.GPU{{Name: "NVIDIA", Vendor: "NVIDIA"}}}, status)
	record := findRecord(t, report.Backends, "llamacpp", "cuda")
	if record.DetectedState == "available" || record.ProbeState != "missing" || record.Override != "enabled" || record.EffectiveState != "degraded" {
		t.Fatalf("separated truth = %#v", record)
	}
	if report.Revision != 7 {
		t.Fatalf("revision=%d", report.Revision)
	}
}

func TestEvaluateIncludesEveryStableSupportedBackendFamily(t *testing.T) {
	t.Parallel()
	report := Evaluate(hardware.Inventory{OS: "linux", CPU: hardware.CPUInfo{LogicalCores: 8}}, runtimeconfig.Status{})
	for _, key := range []string{"litert/cpu", "litert/gpu", "litert/npu", "llamacpp/cpu", "llamacpp/gpu", "llamacpp/metal", "llamacpp/cuda", "llamacpp/openvino", "llamacpp/vulkan", "llamacpp/sycl"} {
		parts := strings.Split(key, "/")
		record := findRecord(t, report.Backends, parts[0], parts[1])
		if record.Key != key || record.DetectedState == "" || record.ProbeState == "" || record.Override == "" || record.EffectiveState == "" || record.Devices == nil {
			t.Fatalf("incomplete %s record: %#v", key, record)
		}
	}
}

func findRecord(t *testing.T, records []Record, runtime string, backend string) Record {
	t.Helper()
	for _, record := range records {
		if record.Runtime == runtime && record.Backend == backend {
			return record
		}
	}
	t.Fatalf("missing readiness record %s/%s in %#v", runtime, backend, records)
	return Record{}
}

func assertSource(t *testing.T, sources []string, want string) {
	t.Helper()
	for _, source := range sources {
		if source == want {
			return
		}
	}
	t.Fatalf("sources = %#v, want %q", sources, want)
}

func assertMetadata(t *testing.T, metadata map[string]string, key string, want string) {
	t.Helper()
	if metadata[key] != want {
		t.Fatalf("metadata[%q] = %q, want %q in %#v", key, metadata[key], want, metadata)
	}
}

func loadStatus(t *testing.T, contents string) runtimeconfig.Status {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backends.json")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write status: %v", err)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatalf("load status: %v", err)
	}
	return status
}
