package runnerbackend

import "testing"

func TestValidAcceptsEveryExportedBackend(t *testing.T) {
	for _, backend := range []Backend{CPU, GPU, NPU, Metal, Vulkan, CUDA, CUDA12, CUDA13, OpenVINO, SYCL} {
		if !Valid(backend) {
			t.Fatalf("Valid(%q) = false", backend)
		}
	}
}

func TestValidDeviceRestrictsOpenVINOTargets(t *testing.T) {
	t.Parallel()

	for _, device := range []string{"CPU", "GPU", "GPU.0", "GPU.12", "NPU"} {
		if !ValidDevice(OpenVINO, device) {
			t.Fatalf("OpenVINO device %q rejected", device)
		}
	}
	for _, device := range []string{"OPENVINO0", "GPU.x", "GPU.-1", "GPU=0", "GPU\n0"} {
		if ValidDevice(OpenVINO, device) {
			t.Fatalf("OpenVINO device %q accepted", device)
		}
	}
}

func TestValidRejectsRepresentativeInvalidBackends(t *testing.T) {
	for _, backend := range []Backend{"", "cuda11", "open-vino", "CPU", "metal "} {
		if Valid(backend) {
			t.Fatalf("Valid(%q) = true", backend)
		}
	}
}
