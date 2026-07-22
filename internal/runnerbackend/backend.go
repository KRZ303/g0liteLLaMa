package runnerbackend

import (
	"strconv"
	"strings"
)

type Backend string

const (
	CPU      Backend = "cpu"
	GPU      Backend = "gpu"
	NPU      Backend = "npu"
	Metal    Backend = "metal"
	Vulkan   Backend = "vulkan"
	CUDA     Backend = "cuda"
	CUDA12   Backend = "cuda12"
	CUDA13   Backend = "cuda13"
	OpenVINO Backend = "openvino"
	SYCL     Backend = "sycl"
)

func Valid(value Backend) bool {
	switch value {
	case CPU, GPU, NPU, Metal, Vulkan, CUDA, CUDA12, CUDA13, OpenVINO, SYCL:
		return true
	default:
		return false
	}
}

func ValidDevice(backend Backend, device string) bool {
	device = strings.TrimSpace(device)
	if strings.ContainsAny(device, "\x00\r\n") {
		return false
	}
	if backend != OpenVINO || device == "" || device == "CPU" || device == "GPU" || device == "NPU" {
		return true
	}
	index := strings.TrimPrefix(device, "GPU.")
	if index == device || index == "" {
		return false
	}
	value, err := strconv.Atoi(index)
	return err == nil && value >= 0
}
