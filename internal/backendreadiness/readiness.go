package backendreadiness

import (
	"fmt"
	"runtime"
	"sort"
	"strings"

	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
)

const (
	StateAvailable   = "available"
	StateLikely      = "likely"
	StateMissing     = "missing"
	StateUnsupported = "unsupported"
	StateUnknown     = "unknown"
	StateDegraded    = "degraded"
	StateBlocked     = "blocked"
)

type Report struct {
	Backends       []Record `json:"backends"`
	DoctorMessages []string `json:"doctorMessages,omitempty"`
	Revision       uint64   `json:"revision"`
}

type Record struct {
	Key            string            `json:"key"`
	Runtime        string            `json:"runtime"`
	Backend        string            `json:"backend"`
	State          string            `json:"state"`
	DetectedState  string            `json:"detectedState"`
	DetectedDetail string            `json:"detectedDetail"`
	ProbeState     string            `json:"probeState"`
	ProbeDetail    string            `json:"probeDetail,omitempty"`
	ProbeMetadata  map[string]string `json:"probeMetadata,omitempty"`
	Override       string            `json:"operatorOverride"`
	EffectiveState string            `json:"effectiveState"`
	Devices        []string          `json:"devices"`
	LastEvidenceAt string            `json:"lastEvidenceAt,omitempty"`
	Reason         string            `json:"reason"`
	Sources        []string          `json:"sources"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	DoctorMessages []string          `json:"doctorMessages,omitempty"`
}

func Evaluate(inv hardware.Inventory, probes runtimeconfig.Status) Report {
	if inv.OS == "" {
		inv.OS = runtime.GOOS
	}

	records := []Record{
		{Runtime: "llamacpp", Backend: "cpu", State: StateAvailable, Reason: "CPU backend works without GPU acceleration.", Sources: []string{"hardware.cpu"}},
		{Runtime: "litert", Backend: "cpu", State: StateUnknown, Reason: "LiteRT CPU readiness requires a live model inference probe.", Sources: []string{"hardware.cpu"}},
		metalRecord(inv),
		cudaRecord(inv),
		openvinoRecord(inv),
		vulkanRecord(inv),
		rocmRecord(inv),
		syclRecord(inv),
		litertGPURecord(inv),
		litertNPURecord(inv),
	}

	var doctor []string
	for i := range records {
		records[i].Key = records[i].Runtime + "/" + records[i].Backend
		records[i].DetectedState = records[i].State
		records[i].DetectedDetail = records[i].Reason
		records[i].ProbeState = StateUnknown
		records[i].Override = "default"
		records[i].Devices = recordDevices(inv, records[i])
		applyProbe(&records[i], probes)
		applyOverride(&records[i], probes)
		records[i].EffectiveState = records[i].State
		doctor = appendDoctor(doctor, records[i].DoctorMessages...)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].Runtime == records[j].Runtime {
			return records[i].Backend < records[j].Backend
		}
		return records[i].Runtime < records[j].Runtime
	})
	return Report{Backends: records, DoctorMessages: uniqueStrings(doctor), Revision: probes.Revision()}
}

func metalRecord(inv hardware.Inventory) Record {
	if inv.OS == "darwin" && (gpuVendor(inv, "apple") || hasAccelerator(inv, "metal")) {
		return Record{
			Runtime: "llamacpp", Backend: "metal", State: StateLikely,
			Reason:  "Apple GPU detected; llama.cpp metal is likely available.",
			Sources: []string{"hardware.gpus:apple"},
		}
	}
	return Record{
		Runtime: "llamacpp", Backend: "metal", State: StateUnsupported,
		Reason:  "Metal is supported on macOS Apple GPU hosts.",
		Sources: []string{"hardware.os"},
	}
}

func cudaRecord(inv hardware.Inventory) Record {
	gpu, ok := firstCUDAGPU(inv)
	if !ok {
		return Record{
			Runtime:        "llamacpp",
			Backend:        "cuda",
			State:          StateUnknown,
			Reason:         "NVIDIA CUDA hardware or tools were not reported.",
			Sources:        []string{"hardware.gpus"},
			DoctorMessages: []string{"CUDA readiness unknown: check nvidia-smi and CUDA toolkit reporting."},
		}
	}
	backend := "cuda"
	state := StateLikely
	var reason []string
	var sources []string
	var doctor []string
	var metadata map[string]string
	if gpu.CUDA != nil && gpu.CUDA.DriverSupportedMajor > 0 {
		metadata = putMetadata(metadata, "cudaDriverSupportedMajor", fmt.Sprintf("%d", gpu.CUDA.DriverSupportedMajor))
		reason = append(reason, fmt.Sprintf("driver supports CUDA %d", gpu.CUDA.DriverSupportedMajor))
		source := strings.TrimSpace(gpu.CUDA.DriverSupportedSource)
		if source == "" {
			source = "hardware"
		}
		sources = append(sources, fmt.Sprintf("%s:driver-cuda-%d", source, gpu.CUDA.DriverSupportedMajor))
	} else {
		state = StateUnknown
		doctor = append(doctor, "CUDA driver readiness unknown: check nvidia-smi reporting.")
	}
	if gpu.CUDA != nil && gpu.CUDA.ToolkitMajor > 0 {
		metadata = putMetadata(metadata, "cudaToolkitMajor", fmt.Sprintf("%d", gpu.CUDA.ToolkitMajor))
		reason = append(reason, fmt.Sprintf("toolkit CUDA %d", gpu.CUDA.ToolkitMajor))
		source := strings.TrimSpace(gpu.CUDA.ToolkitSource)
		if source == "" {
			source = "hardware"
		}
		sources = append(sources, fmt.Sprintf("%s:toolkit-cuda-%d", source, gpu.CUDA.ToolkitMajor))
	} else {
		doctor = append(doctor, "CUDA toolkit readiness unknown: check nvcc or CUDA toolkit reporting.")
	}
	if len(reason) == 0 {
		reason = append(reason, "NVIDIA CUDA GPU reported")
		sources = append(sources, "hardware.gpus:nvidia")
	}
	return Record{
		Runtime:        "llamacpp",
		Backend:        backend,
		State:          state,
		Reason:         strings.Join(reason, "; ") + ".",
		Sources:        sources,
		Metadata:       metadata,
		DoctorMessages: doctor,
	}
}

func openvinoRecord(inv hardware.Inventory) Record {
	if hasAccelerator(inv, "openvino") {
		return Record{Runtime: "llamacpp", Backend: "openvino", State: StateLikely, Reason: "OpenVINO accelerator reported.", Sources: []string{"hardware.accelerators:openvino"}}
	}
	if inv.OS == "windows" && (gpuVendor(inv, "intel") || strings.Contains(strings.ToLower(inv.CPU.Model), "intel")) {
		return Record{
			Runtime: "llamacpp", Backend: "openvino", State: StateUnknown,
			Reason:         "Windows Intel hardware detected; an installed OpenVINO runtime must report a usable device.",
			Sources:        []string{"hardware.intel"},
			DoctorMessages: []string{"OpenVINO readiness unknown: run installed runtime device detection."},
		}
	}
	return Record{
		Runtime: "llamacpp", Backend: "openvino", State: StateUnknown,
		Reason:  "OpenVINO support was not reported.",
		Sources: []string{"hardware.accelerators"},
	}
}

func vulkanRecord(inv hardware.Inventory) Record {
	if hasAccelerator(inv, "vulkan") {
		return Record{Runtime: "llamacpp", Backend: "vulkan", State: StateLikely, Reason: "Vulkan accelerator reported.", Sources: []string{"hardware.accelerators:vulkan"}}
	}
	return Record{
		Runtime: "llamacpp", Backend: "vulkan", State: StateUnknown,
		Reason:         "Vulkan support was not reported.",
		Sources:        []string{"hardware.accelerators"},
		DoctorMessages: []string{"Vulkan readiness unknown: no Vulkan reporting found in hardware inventory."},
	}
}

func rocmRecord(inv hardware.Inventory) Record {
	if hasAccelerator(inv, "rocm") || hasAccelerator(inv, "hip") || gpuVendor(inv, "amd") {
		return Record{Runtime: "llamacpp", Backend: "gpu", State: StateLikely, Reason: "AMD GPU or ROCm/HIP accelerator reported.", Sources: []string{"hardware.gpus:amd", "hardware.accelerators:rocm"}}
	}
	return Record{
		Runtime: "llamacpp", Backend: "gpu", State: StateUnknown,
		Reason:         "ROCm/HIP support was not reported.",
		Sources:        []string{"hardware.accelerators"},
		DoctorMessages: []string{"ROCm readiness unknown: no ROCm/HIP tooling reported in hardware inventory."},
	}
}

func litertGPURecord(inv hardware.Inventory) Record {
	if len(inv.GPUs) > 0 {
		return Record{Runtime: "litert", Backend: "gpu", State: StateUnknown, Reason: "GPU hardware is present, but LiteRT GPU readiness requires a live model inference probe.", Sources: []string{"hardware.gpus"}}
	}
	return Record{
		Runtime: "litert", Backend: "gpu", State: StateUnknown,
		Reason:         "No GPU hardware reported.",
		Sources:        []string{"hardware.gpus"},
		DoctorMessages: []string{"LiteRT GPU readiness unknown: no GPU hardware reported."},
	}
}

func litertNPURecord(inv hardware.Inventory) Record {
	if hasAccelerator(inv, "npu") || hasAccelerator(inv, "neural") {
		return Record{Runtime: "litert", Backend: "npu", State: StateUnknown, Reason: "A neural accelerator is present, but LiteRT NPU readiness requires a live model inference probe.", Sources: []string{"hardware.accelerators"}}
	}
	return Record{Runtime: "litert", Backend: "npu", State: StateUnknown, Reason: "No neural accelerator was reported.", Sources: []string{"hardware.accelerators"}}
}

func syclRecord(inv hardware.Inventory) Record {
	if hasAccelerator(inv, "sycl") || gpuVendor(inv, "intel") {
		return Record{Runtime: "llamacpp", Backend: "sycl", State: StateLikely, Reason: "Intel GPU or SYCL accelerator reported.", Sources: []string{"hardware.gpus:intel"}}
	}
	return Record{Runtime: "llamacpp", Backend: "sycl", State: StateUnknown, Reason: "SYCL support was not reported.", Sources: []string{"hardware.accelerators"}}
}

func applyProbe(record *Record, probes runtimeconfig.Status) {
	if !probes.Configured() {
		return
	}
	result, backend, ok := probeResult(probes, *record)
	if !ok {
		return
	}
	authoritative, proven := probes.AuthoritativeResult(record.Runtime, backend)
	if proven {
		result = authoritative
	}
	record.ProbeMetadata = map[string]string{}
	if result.Command != "" {
		record.ProbeMetadata["command"] = result.Command
	}
	if result.Model != "" {
		record.ProbeMetadata["model"] = result.Model
	}
	record.ProbeDetail = strings.TrimSpace(result.Output)
	record.LastEvidenceAt = result.Tested
	record.Sources = append(record.Sources, "runtime-config:"+record.Runtime+"/"+backend)
	if proven || (record.Runtime != "litert" && result.Working && strings.TrimSpace(result.Command) != "") {
		record.ProbeState = StateAvailable
		record.State = StateAvailable
		record.Reason = "Runtime probe marked backend available."
		return
	}
	record.ProbeState = StateMissing
	record.State = StateMissing
	record.Reason = "Runtime probe marked backend unavailable."
	if strings.TrimSpace(result.Output) != "" {
		record.DoctorMessages = append(record.DoctorMessages, strings.TrimSpace(result.Output))
	}
}

func applyOverride(record *Record, status runtimeconfig.Status) {
	enabled, ok := status.Override(record.Runtime, record.Backend)
	if !ok {
		return
	}
	if !enabled {
		record.Override = "disabled"
		record.State = StateBlocked
		record.Reason = "Operator disabled this backend; detected hardware and probe evidence are preserved."
		return
	}
	record.Override = "enabled"
	if record.State == StateMissing || record.State == StateUnsupported || record.State == StateUnknown {
		record.State = StateDegraded
		record.Reason = "Operator enabled this backend without working probe proof; inspect detected and probe evidence before launch."
	}
}

func recordDevices(inv hardware.Inventory, record Record) []string {
	if record.Backend == "cpu" {
		label := strings.TrimSpace(inv.CPU.Model)
		if label == "" && inv.CPU.LogicalCores > 0 {
			label = fmt.Sprintf("CPU (%d cores)", inv.CPU.LogicalCores)
		}
		if label == "" {
			return []string{}
		}
		return []string{label}
	}
	var devices []string
	for _, gpu := range inv.GPUs {
		identity := strings.ToLower(gpu.Vendor + " " + gpu.Name + " " + strings.Join(gpu.Accelerators, " "))
		if record.Backend == "gpu" || strings.Contains(identity, record.Backend) || record.Backend == "cuda" && gpu.CUDA != nil {
			label := strings.TrimSpace(strings.TrimSpace(gpu.ID) + " " + strings.TrimSpace(gpu.Name))
			if label != "" {
				devices = append(devices, label)
			}
		}
	}
	for _, accelerator := range inv.Accelerators {
		if strings.Contains(strings.ToLower(accelerator.ID), record.Backend) || record.Backend == "npu" && strings.Contains(strings.ToLower(accelerator.ID), "neural") {
			devices = append(devices, accelerator.ID)
		}
	}
	return uniqueStrings(devices)
}

func probeResult(probes runtimeconfig.Status, record Record) (runtimeconfig.BackendResult, string, bool) {
	if result, ok := probes.Result(record.Runtime, record.Backend); ok {
		return result, record.Backend, true
	}
	if record.Runtime != "llamacpp" || record.Backend != "cuda" {
		if record.Runtime == "llamacpp" && record.Backend == "gpu" {
			for _, backend := range []string{"gpu", "rocm", "hip", "opencl"} {
				if result, ok := probes.Result(record.Runtime, backend); ok {
					return result, backend, true
				}
			}
		}
		return runtimeconfig.BackendResult{}, "", false
	}
	for _, backend := range cudaProbeBackends(record.Metadata, probes.BackendKeys(record.Runtime)) {
		if result, ok := probes.Result(record.Runtime, backend); ok {
			return result, backend, true
		}
	}
	return runtimeconfig.BackendResult{}, "", false
}

func cudaProbeBackends(metadata map[string]string, configured []string) []string {
	var backends []string
	for _, key := range []string{"cudaToolkitMajor", "cudaDriverSupportedMajor"} {
		if major := strings.TrimSpace(metadata[key]); major != "" {
			backends = appendUnique(backends, "cuda"+major)
		}
	}
	for _, backend := range configured {
		if isVersionedCUDABackend(backend) {
			backends = appendUnique(backends, backend)
		}
	}
	return backends
}

func isVersionedCUDABackend(backend string) bool {
	suffix := strings.TrimPrefix(backend, "cuda")
	if suffix == "" || suffix == backend {
		return false
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func putMetadata(metadata map[string]string, key string, value string) map[string]string {
	if metadata == nil {
		metadata = map[string]string{}
	}
	metadata[key] = value
	return metadata
}

func firstCUDAGPU(inv hardware.Inventory) (hardware.GPU, bool) {
	for _, gpu := range inv.GPUs {
		if gpu.CUDA != nil || strings.Contains(strings.ToLower(gpu.Vendor), "nvidia") || strings.Contains(strings.ToLower(gpu.Name), "nvidia") {
			return gpu, true
		}
	}
	return hardware.GPU{}, false
}

func hasAccelerator(inv hardware.Inventory, id string) bool {
	id = strings.ToLower(id)
	for _, accelerator := range inv.Accelerators {
		if strings.Contains(strings.ToLower(accelerator.ID), id) && accelerator.State != StateMissing {
			return true
		}
	}
	for _, gpu := range inv.GPUs {
		for _, accelerator := range gpu.Accelerators {
			if strings.Contains(strings.ToLower(accelerator), id) {
				return true
			}
		}
	}
	return false
}

func gpuVendor(inv hardware.Inventory, vendor string) bool {
	vendor = strings.ToLower(vendor)
	for _, gpu := range inv.GPUs {
		if strings.Contains(strings.ToLower(gpu.Vendor), vendor) || strings.Contains(strings.ToLower(gpu.Name), vendor) {
			return true
		}
	}
	return false
}

func appendDoctor(base []string, messages ...string) []string {
	for _, message := range messages {
		message = strings.TrimSpace(message)
		if message != "" {
			base = append(base, message)
		}
	}
	return base
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func appendUnique(values []string, more ...string) []string {
	seen := map[string]bool{}
	for _, value := range values {
		seen[value] = true
	}
	for _, value := range more {
		if !seen[value] {
			values = append(values, value)
			seen[value] = true
		}
	}
	return values
}
