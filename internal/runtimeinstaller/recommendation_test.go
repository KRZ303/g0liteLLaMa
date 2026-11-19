package runtimeinstaller

import (
	"slices"
	"testing"

	"g0litellama/internal/hardware"
)

func TestRecommendCandidates(t *testing.T) {
	t.Parallel()

	cuda := func(driver, toolkit int) hardware.GPU {
		return hardware.GPU{
			Vendor: "NVIDIA",
			CUDA:   &hardware.CUDAInfo{DriverSupportedMajor: driver, ToolkitMajor: toolkit},
		}
	}
	vulkan := hardware.Accelerator{ID: "vulkan", State: "available"}
	for _, test := range []struct {
		name        string
		inventory   hardware.Inventory
		unavailable string
		want        string
	}{
		{
			name:      "macOS Metal",
			inventory: hardware.Inventory{OS: "darwin", GPUs: []hardware.GPU{{Vendor: "Apple"}}},
			want:      "metal",
		},
		{
			name:      "CUDA 13 driver",
			inventory: hardware.Inventory{OS: "linux", GPUs: []hardware.GPU{cuda(13, 12)}},
			want:      "cuda13",
		},
		{
			name:      "CUDA 12 driver with CUDA 13 toolkit",
			inventory: hardware.Inventory{OS: "linux", GPUs: []hardware.GPU{cuda(12, 13)}},
			want:      "cuda12",
		},
		{
			name:      "older CUDA driver",
			inventory: hardware.Inventory{OS: "linux", GPUs: []hardware.GPU{cuda(11, 13)}},
			want:      "cpu",
		},
		{
			name:      "CUDA toolkit without driver evidence",
			inventory: hardware.Inventory{OS: "linux", GPUs: []hardware.GPU{cuda(0, 13)}},
			want:      "cpu",
		},
		{
			name: "vendor GPU before Vulkan",
			inventory: hardware.Inventory{
				OS: "linux", GPUs: []hardware.GPU{{Vendor: "AMD"}}, Accelerators: []hardware.Accelerator{vulkan},
			},
			want: "gpu",
		},
		{
			name: "unavailable vendor GPU falls back to Vulkan",
			inventory: hardware.Inventory{
				OS: "linux", GPUs: []hardware.GPU{{Vendor: "AMD"}}, Accelerators: []hardware.Accelerator{vulkan},
			},
			unavailable: "gpu",
			want:        "vulkan",
		},
		{
			name:      "Vulkan only",
			inventory: hardware.Inventory{OS: "linux", Accelerators: []hardware.Accelerator{vulkan}},
			want:      "vulkan",
		},
		{
			name:      "SYCL only",
			inventory: hardware.Inventory{OS: "linux", Accelerators: []hardware.Accelerator{{ID: "sycl", State: "available"}}},
			want:      "cpu",
		},
		{
			name:      "OpenVINO only",
			inventory: hardware.Inventory{OS: "linux", Accelerators: []hardware.Accelerator{{ID: "openvino", State: "available"}}},
			want:      "cpu",
		},
		{
			name:      "no GPU",
			inventory: hardware.Inventory{OS: "linux"},
			want:      "cpu",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidates := []Candidate{{Key: "litert", Kind: KindLiteRT}, {Key: "litert-second", Kind: KindLiteRT}}
			for _, backend := range []string{"cpu", "vulkan", "openvino", "sycl", "gpu", "cuda12", "cuda13", "metal"} {
				candidate := Candidate{Key: backend, Backend: backend, Kind: KindLlamaCPP}
				if backend == test.unavailable {
					candidate.UnavailableReason = "unavailable on this host"
				}
				candidates = append(candidates, candidate)
			}
			var recommended []string
			for _, candidate := range RecommendCandidates(candidates, test.inventory) {
				if candidate.Recommended {
					recommended = append(recommended, candidate.Key)
				}
			}
			if want := []string{"litert", test.want}; !slices.Equal(recommended, want) {
				t.Fatalf("recommended = %v, want %v", recommended, want)
			}
		})
	}
}
