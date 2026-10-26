package tui

import (
	"reflect"
	"testing"

	"g0litellama/internal/launch"
)

func TestLiteRTFallbackOptionsMirrorDiscoveryCatalog(t *testing.T) {
	want := launch.ApplicableOptions(launch.RuntimeLiteRT, "gpu", launch.RoleMain)
	got := wizardOptionCatalog()
	gotLiteRT := make([]wizardCLIOption, 0, len(want))
	for _, option := range got {
		if option.Runtime == "litert" {
			gotLiteRT = append(gotLiteRT, option)
		}
	}
	if len(gotLiteRT) != len(want) {
		t.Fatalf("LiteRT fallback option count = %d, discovery count = %d", len(gotLiteRT), len(want))
	}
	for index := range want {
		left, right := gotLiteRT[index], want[index]
		if left.ID != right.ID || left.Runtime != right.Runtime || left.Short != right.Short || left.Long != right.Long ||
			left.Kind != right.Kind || left.DefaultText != right.DefaultText || left.Description != right.Description ||
			left.Fixed != right.Fixed || !reflect.DeepEqual(left.Backends, right.Backends) ||
			!reflect.DeepEqual(left.Roles, right.Roles) || !reflect.DeepEqual(left.Enums, right.Enums) {
			t.Fatalf("LiteRT fallback option %d = %#v, discovery = %#v", index, left, right)
		}
	}
}

func TestUnsupportedGPUDecodeStepsAreAbsentFromWizard(t *testing.T) {
	if _, ok := wizardOptionByID("gpu-decode-steps-per-sync"); ok {
		t.Fatal("unsupported GPU decode option remains in the fallback catalog")
	}
	for _, backend := range []string{"cpu", "gpu", "npu"} {
		for _, id := range wizardOptionIDsFor("litert", backend, "main") {
			if id == "gpu-decode-steps-per-sync" {
				t.Fatalf("unsupported GPU decode option remains visible for %s", backend)
			}
		}
	}
}

func TestCPUThreadsSaveThroughOptionModal(t *testing.T) {
	option, ok := wizardOptionByID("cpu-thread-count")
	if !ok {
		t.Fatal("missing CPU thread option")
	}
	model := sized(t, newTestModel(t, newFakeCore(t)))
	model.openOptionModal(option)
	model.saveOptionModalValue("4")
	if model.launchWorkspace.state.optionModal != nil {
		t.Fatal("saving the CPU thread option did not close its modal")
	}
	if got := model.launchWorkspace.state.optionOverrides[option.ID]; got != "4" {
		t.Fatalf("CPU thread override = %q, want 4", got)
	}
}

func TestLiteRTBooleanOffRemainsAnExplicitProfileOverride(t *testing.T) {
	model := sized(t, newTestModel(t, newFakeCore(t)))
	model.launchWorkspace.state.runtime = "litert"
	model.launchWorkspace.state.backend = "cpu"
	model.launchWorkspace.state.role = "main"
	for _, id := range []string{"thinking", "speculative-decoding"} {
		option, ok := wizardOptionByID(id)
		if !ok {
			t.Fatalf("missing option %q", id)
		}
		model.openOptionModal(option)
		model.saveOptionModalValue("off")
	}
	selection := model.wizardSelection()
	for _, id := range []string{"thinking", "speculative-decoding"} {
		if value, ok := selection.OptionOverrides[id]; !ok || value != "off" {
			t.Fatalf("%s override = %q, present %t", id, value, ok)
		}
	}
	profile := model.wizardProfile()
	if profile.OptionOverrides["thinking"] != "off" || profile.OptionOverrides["speculative-decoding"] != "off" {
		t.Fatalf("profile overrides = %#v", profile.OptionOverrides)
	}
}
