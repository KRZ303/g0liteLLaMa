package tui

import (
	"errors"
	"reflect"
	"testing"
)

func TestDiscoverLlamaDevicesUsesRuntimeReportedCUDADevices(t *testing.T) {
	t.Parallel()

	devices, err := discoverLlamaDevices("cuda13", "llama-win-cuda-13.3-x64", func(environment map[string]string) (string, error) {
		if len(environment) != 0 {
			t.Fatalf("unexpected environment: %#v", environment)
		}
		return "Available devices:\n  CUDA0: NVIDIA RTX 4090 (24564 MiB)\n  CUDA1: NVIDIA RTX 5090 (32607 MiB)\n  BLAS: CPU (0 MiB)\n", nil
	})
	if err != nil {
		t.Fatalf("discover CUDA devices: %v", err)
	}
	want := []llamaDevice{
		{ID: "CUDA0", Target: "CUDA0", Description: "NVIDIA RTX 4090 (24564 MiB)"},
		{ID: "CUDA1", Target: "CUDA1", Description: "NVIDIA RTX 5090 (32607 MiB)"},
	}
	if !reflect.DeepEqual(devices, want) {
		t.Fatalf("devices = %#v, want %#v", devices, want)
	}
}

func TestDiscoverLlamaDevicesFiltersSYCLAndVulkanRuntimeIDs(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		backend string
		name    string
		output  string
		wantID  string
	}{
		{backend: "sycl", name: "llama-win-sycl-x64", output: "Available devices:\n  SYCL0: Intel Arc\n  BLAS: CPU\n", wantID: "SYCL0"},
		{backend: "gpu", name: "llama-win-vulkan-x64", output: "Available devices:\n  Vulkan0: Intel Arc\n  BLAS: CPU\n", wantID: "Vulkan0"},
	} {
		t.Run(test.backend, func(t *testing.T) {
			devices, err := discoverLlamaDevices(test.backend, test.name, func(map[string]string) (string, error) {
				return test.output, nil
			})
			if err != nil || len(devices) != 1 || devices[0].ID != test.wantID {
				t.Fatalf("devices = %#v, err=%v, want %s", devices, err, test.wantID)
			}
		})
	}
}

func TestDiscoverLlamaDevicesProbesOpenVINOTargetsWithoutAcceptingCPUFallback(t *testing.T) {
	t.Parallel()

	devices, err := discoverLlamaDevices("openvino", "llama-win-openvino-x64", func(environment map[string]string) (string, error) {
		target := environment["GGML_OPENVINO_DEVICE"]
		switch target {
		case "GPU.0", "CPU":
			return "OpenVINO: using device " + target + "\nAvailable devices:\n  OPENVINO0: OpenVINO backend\n  BLAS: CPU\n", nil
		case "GPU.1", "NPU":
			return "GGML OpenVINO Backend: device " + target + " is not available, fallback to CPU\nAvailable devices:\n  OPENVINO0: OpenVINO backend\n", nil
		default:
			return "", errors.New("unexpected target " + target)
		}
	})
	if err != nil {
		t.Fatalf("discover OpenVINO devices: %v", err)
	}
	want := []llamaDevice{
		{ID: "OPENVINO0", Target: "GPU.0", Description: "OpenVINO GPU.0"},
		{ID: "OPENVINO0", Target: "CPU", Description: "OpenVINO CPU"},
	}
	if !reflect.DeepEqual(devices, want) {
		t.Fatalf("devices = %#v, want %#v", devices, want)
	}
}
