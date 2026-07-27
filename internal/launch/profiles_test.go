package launch

import "testing"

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
