package tui

import (
	"reflect"
	"strings"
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

func TestGPUDecodeStepsAreVisibleOnlyForLiteRTGPU(t *testing.T) {
	for _, test := range []struct {
		runtime, backend, role string
		want                   bool
	}{
		{"litert", "gpu", "main", true},
		{"litert", "cpu", "main", false},
		{"litert", "npu", "main", false},
		{"llamacpp", "gpu", "main", false},
		{"litert", "gpu", "embedding", false},
	} {
		got := false
		for _, id := range wizardOptionIDsFor(test.runtime, test.backend, test.role) {
			got = got || id == "gpu-decode-steps-per-sync"
		}
		if got != test.want {
			t.Fatalf("gpu decode visibility for %s/%s/%s = %t, want %t", test.runtime, test.backend, test.role, got, test.want)
		}
	}
}

func TestGPUDecodeStepsRejectInvalidModalDraftsWithoutSaving(t *testing.T) {
	option, ok := wizardOptionByID("gpu-decode-steps-per-sync")
	if !ok {
		t.Fatal("missing GPU decode option")
	}
	for _, test := range []struct {
		value, message string
	}{
		{"0", "must be at least 1"},
		{"-1", "must be at least 1"},
		{"1.5", "must be an integer"},
		{"999999999999999999999999999999", "exceed the supported integer range"},
	} {
		model := sized(t, newTestModel(t, newFakeCore(t)))
		model.launchWorkspace.state.backend = "gpu"
		model.openOptionModal(option)
		model.saveOptionModalValue(test.value)
		if model.launchWorkspace.state.optionModal == nil {
			t.Fatalf("invalid value %q closed the modal", test.value)
		}
		if !strings.Contains(model.launchWorkspace.state.optionModal.error, test.message) {
			t.Fatalf("invalid value %q error = %q", test.value, model.launchWorkspace.state.optionModal.error)
		}
		if _, present := model.launchWorkspace.state.optionOverrides[option.ID]; present {
			t.Fatalf("invalid value %q mutated the profile", test.value)
		}
	}
}

func TestGPUDecodeStepsRejectNonGPULiteRTProfileWithoutSaving(t *testing.T) {
	option, ok := wizardOptionByID("gpu-decode-steps-per-sync")
	if !ok {
		t.Fatal("missing GPU decode option")
	}
	model := sized(t, newTestModel(t, newFakeCore(t)))
	model.launchWorkspace.state.backend = "cpu"
	model.openOptionModal(option)
	model.saveOptionModalValue("7")
	if model.launchWorkspace.state.optionModal == nil || !strings.Contains(model.launchWorkspace.state.optionModal.error, "LiteRT GPU main profile") {
		t.Fatalf("wrong backend error = %#v", model.launchWorkspace.state.optionModal)
	}
	if _, present := model.launchWorkspace.state.optionOverrides[option.ID]; present {
		t.Fatal("wrong backend mutated the profile")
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
