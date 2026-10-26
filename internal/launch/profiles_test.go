package launch

import (
	"strings"
	"testing"
)

func TestProfilesAreScopedByRuntimeBackendDeviceAndRole(t *testing.T) {
	t.Parallel()
	profiles := []Profile{}
	for _, profile := range []Profile{
		{Runtime: RuntimeLlamaCPP, Backend: "openvino", Device: "GPU.0", Role: RoleMain, ModelID: "main"},
		{Runtime: RuntimeLlamaCPP, Backend: "openvino", Device: "GPU.0", Role: RoleEmbedding, ModelID: "embedding"},
		{Runtime: RuntimeLlamaCPP, Backend: "openvino", Device: "GPU.1", Role: RoleMain, ModelID: "other-device"},
	} {
		profiles = UpsertProfile(profiles, profile)
	}
	if len(profiles) != 3 {
		t.Fatalf("profiles = %#v", profiles)
	}
	profile, ok := FindProfile(profiles, ProfileKey{Runtime: RuntimeLlamaCPP, Backend: "openvino", Device: "GPU.0", Role: RoleEmbedding})
	if !ok || profile.ModelID != "embedding" {
		t.Fatalf("embedding profile = %#v, ok=%v", profile, ok)
	}
	profiles = RemoveProfile(profiles, ProfileKey{Runtime: RuntimeLlamaCPP, Backend: "openvino", Device: "GPU.0", Role: RoleMain})
	if len(profiles) != 2 {
		t.Fatalf("profiles after scoped reset = %#v", profiles)
	}
	if _, ok := FindProfile(profiles, ProfileKey{Runtime: RuntimeLlamaCPP, Backend: "openvino", Device: "GPU.0", Role: RoleEmbedding}); !ok {
		t.Fatal("scoped reset removed sibling role")
	}
}

func TestStoredLiteRTProfilesMigrateRetiredGPUDecodeOverride(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	profile := ProfileFromSelection(input.Selection)
	profile.Backend = "gpu"
	profile.OptionOverrides = map[string]string{"gpu-decode-steps-per-sync": "7", "cpu-thread-count": "6"}
	profile.RemovedDefaults = []string{"gpu-decode-steps-per-sync"}
	service := NewService(Config{Profiles: func() []Profile { return []Profile{profile} }})
	loaded := service.Profiles()
	if len(loaded) != 1 {
		t.Fatalf("loaded profiles = %#v", loaded)
	}
	if _, exists := loaded[0].OptionOverrides["gpu-decode-steps-per-sync"]; exists {
		t.Fatalf("retired option survived load: %#v", loaded)
	}
	if loaded[0].OptionOverrides["cpu-thread-count"] != "6" || loaded[0].ModelID != profile.ModelID || len(loaded[0].RemovedDefaults) != 0 {
		t.Fatalf("supported profile settings changed: %#v", loaded)
	}
	input.Selection = SelectionFromProfile(loaded[0])
	if _, err := BuildPlan(input); err != nil {
		t.Fatalf("loaded profile cannot launch: %v", err)
	}
	found, ok := FindProfile([]Profile{profile}, KeyForProfile(profile))
	if !ok || found.OptionOverrides["gpu-decode-steps-per-sync"] != "" {
		t.Fatalf("profile lookup retained retired option: %#v", found)
	}
	discovery := DiscoverWith(DiscoveryInput{Profiles: []Profile{profile}, DefaultProfile: profile, Models: input.Models, LiteRTExecutable: input.LiteRTExecutable})
	if discovery.DefaultSelection.OptionOverrides["gpu-decode-steps-per-sync"] != "" {
		t.Fatalf("default selection retained retired option: %#v", discovery.DefaultSelection)
	}
	if profile.OptionOverrides["gpu-decode-steps-per-sync"] != "7" || len(profile.RemovedDefaults) != 1 {
		t.Fatal("stored input was mutated")
	}
	input.Selection = SelectionFromProfile(profile)
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("new explicit retired override accepted: %v", err)
	}
}
