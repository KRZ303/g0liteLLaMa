package launch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

func TestDiscoverLlamaRuntimeVariantsAllowsSlowDeviceProbe(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "llama-macos-arm64")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(dir, "llama-server")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nsleep 6\nprintf 'Available devices:\\n  MTL0: Apple GPU\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	variants := DiscoverLlamaRuntimeVariants(root)
	if len(variants) != 1 || !variants[0].Ready || len(variants[0].Devices) != 1 || variants[0].Devices[0].ID != "MTL0" {
		t.Fatalf("variants = %#v", variants)
	}
}

func TestDiscoverDevicesCoversLlamaBackends(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, backend, runtimeName, output, want string
	}{
		{"cpu", "cpu", "llama-cpu", "", ""},
		{"metal", "metal", "llama-macos-arm64", "Available devices:\n MTL0: Apple GPU\n BLAS: CPU\n", "MTL0"},
		{"cuda", "cuda13", "llama-win-cuda-13.3", "Available devices:\n CUDA0: NVIDIA GPU\n BLAS: CPU\n", "CUDA0"},
		{"vulkan", "vulkan", "llama-win-vulkan", "Available devices:\n Vulkan0: Intel GPU\n BLAS: CPU\n", "Vulkan0"},
		{"sycl", "sycl", "llama-win-sycl", "Available devices:\n SYCL0: Intel GPU\n BLAS: CPU\n", "SYCL0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			devices, err := DiscoverDevices(test.backend, test.runtimeName, func(map[string]string) (string, error) { return test.output, nil })
			if err != nil {
				t.Fatal(err)
			}
			if test.want == "" {
				if len(devices) != 0 {
					t.Fatalf("CPU devices = %#v", devices)
				}
				return
			}
			if len(devices) != 1 || devices[0].ID != test.want || !devices[0].Verified {
				t.Fatalf("devices = %#v, want verified %s", devices, test.want)
			}
		})
	}
}

func TestDiscoverDevicesRejectsMalformedOutput(t *testing.T) {
	t.Parallel()
	devices, err := DiscoverDevices("cuda13", "llama-cuda13", func(map[string]string) (string, error) {
		return "Available devices:\n malformed line\n BLAS: CPU\n", nil
	})
	if err == nil || len(devices) != 0 {
		t.Fatalf("devices = %#v, err=%v, want malformed rejection", devices, err)
	}
}

func TestDiscoverOpenVINOVerifiesTargetsAndRejectsFallback(t *testing.T) {
	t.Parallel()
	devices, err := DiscoverDevices("openvino", "llama-openvino", func(environment map[string]string) (string, error) {
		switch target := environment["GGML_OPENVINO_DEVICE"]; target {
		case "GPU.0", "CPU":
			return "Available devices:\n OPENVINO0: OpenVINO backend\n", nil
		case "GPU.1", "NPU":
			return "device " + target + " is not available, fallback to CPU\nAvailable devices:\n OPENVINO0: OpenVINO backend\n", nil
		default:
			return "", errors.New("unexpected target")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Device{
		{ID: "OPENVINO0", Target: "GPU.0", Description: "OpenVINO GPU.0", Verified: true},
		{ID: "OPENVINO0", Target: "CPU", Description: "OpenVINO CPU", Verified: true},
	}
	if !reflect.DeepEqual(devices, want) {
		t.Fatalf("devices = %#v, want %#v", devices, want)
	}
}

func TestDiscoverWithReportsMissingRuntimeAndModels(t *testing.T) {
	t.Parallel()
	discovery := DiscoverWith(DiscoveryInput{Variants: []RuntimeVariant{}, BackendStatus: runtimeconfig.Status{}})
	if len(discovery.Runtimes) != 2 || discovery.Runtimes[0].Ready || discovery.Runtimes[1].Ready {
		t.Fatalf("runtimes = %#v", discovery.Runtimes)
	}
	if discovery.Runtimes[0].Error == "" || discovery.Runtimes[1].Error == "" || len(discovery.Errors) != 2 {
		t.Fatalf("errors = runtimes:%#v discovery:%#v", discovery.Runtimes, discovery.Errors)
	}
}

func TestDiscoverWithReturnsOnlyCompatiblePresentModelsAndServerDefaults(t *testing.T) {
	t.Parallel()
	variants := []RuntimeVariant{{Name: "llama-cuda13", Backend: "cuda13", Executable: "/runtime/llama-server", Ready: true, Devices: []Device{{ID: "CUDA0", Target: "CUDA0", Verified: true}}}}
	models := []catalog.Entry{
		{ID: "main", Runtime: RuntimeLlamaCPP, Role: RoleMain, State: catalog.StatePresent},
		{ID: "missing", Runtime: RuntimeLlamaCPP, Role: RoleMain, State: catalog.StateMissing},
	}
	discovery := DiscoverWith(DiscoveryInput{
		Variants: variants, Models: models,
		DefaultProfile: Profile{Runtime: RuntimeLlamaCPP, Backend: "cuda13", Role: RoleMain},
	})
	if got := discovery.DefaultSelection; got.Variant != "llama-cuda13" || got.Device != "CUDA0" || got.ModelID != "main" {
		t.Fatalf("default selection = %#v", got)
	}
	if len(discovery.Models) != 1 || discovery.Models[0].ID != "main" {
		t.Fatalf("models = %#v", discovery.Models)
	}
	if len(discovery.Options) == 0 || !optionFixed(discovery.Options, "device") {
		t.Fatalf("options missing fixed device metadata: %#v", discovery.Options)
	}
}

func TestDiscoverWithGatesLiteRTEmbeddingRoleOnModelAvailability(t *testing.T) {
	t.Parallel()
	missing := DiscoverWith(DiscoveryInput{
		Models: []catalog.Entry{
			{ID: "main", Runtime: RuntimeLiteRT, Role: RoleMain, State: catalog.StatePresent},
			{ID: "embeddinggemma2-270m-litert", Runtime: RuntimeLiteRT, Role: RoleEmbedding, State: catalog.StateMissing},
		},
		LiteRTExecutable: "litert-lm",
	})
	if !reflect.DeepEqual(missing.Runtimes[0].SupportedRoles, []string{RoleMain}) {
		t.Fatalf("missing embedding model roles = %#v", missing.Runtimes[0].SupportedRoles)
	}

	available := DiscoverWith(DiscoveryInput{
		Models: []catalog.Entry{
			{ID: "main", Runtime: RuntimeLiteRT, Role: RoleMain, State: catalog.StatePresent},
			{ID: "embedding", Runtime: RuntimeLiteRT, Role: RoleEmbedding, State: catalog.StatePresent},
		},
		LiteRTExecutable: "litert-lm",
	})
	if !reflect.DeepEqual(available.Runtimes[0].SupportedRoles, []string{RoleMain, RoleEmbedding}) {
		t.Fatalf("supported roles = %#v", available.Runtimes[0].SupportedRoles)
	}
}

func optionFixed(options []Option, id string) bool {
	for _, option := range options {
		if option.ID == id {
			return option.Fixed
		}
	}
	return false
}

func TestRuntimeBackendMatchesEveryPinnedLlamaFolder(t *testing.T) {
	for _, platform := range [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"windows", "amd64"}, {"windows", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}} {
		installer := runtimeinstaller.New(runtimeinstaller.Config{Root: t.TempDir(), GOOS: platform[0], GOARCH: platform[1], LookupPath: func(string) (string, error) { return "", exec.ErrNotFound }})
		candidates, err := installer.List(context.Background())
		if err != nil {
			t.Fatalf("list %s/%s: %v", platform[0], platform[1], err)
		}
		for _, candidate := range candidates {
			if candidate.Kind != runtimeinstaller.KindLlamaCPP {
				continue
			}
			if got := RuntimeBackend(filepath.Base(candidate.TargetFolder)); got != candidate.Backend {
				t.Fatalf("%s folder %q infers backend %q, want %q", candidate.Key, filepath.Base(candidate.TargetFolder), got, candidate.Backend)
			}
		}
	}
}
