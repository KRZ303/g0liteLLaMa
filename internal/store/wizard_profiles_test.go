package store

import "testing"

func TestWizardProfilesAreSeparatedByDeviceAndResetIndependently(t *testing.T) {
	state := AppState{}
	for _, profile := range []WizardState{
		{Runtime: "llamacpp", Backend: "openvino", Device: "GPU.0", Role: "main", ModelID: "model-a", OptionOverrides: map[string]string{"threads": "4"}},
		{Runtime: "llamacpp", Backend: "openvino", Device: "GPU.1", Role: "main", ModelID: "model-b", OptionOverrides: map[string]string{"threads": "8"}},
	} {
		state = RootReduce(state, ActionEnvelope{Type: ActionTypeWizard, Payload: MustPayload(WizardStatePayload{Profile: profile})})
	}
	if got := len(state.Settings.WizardProfiles); got != 2 {
		t.Fatalf("profiles = %d, want 2", got)
	}
	state = RootReduce(state, ActionEnvelope{Type: ActionTypeWizard, Payload: MustPayload(WizardStatePayload{
		Profile:      WizardState{Runtime: "llamacpp", Backend: "openvino", Device: "GPU.0", Role: "main"},
		ResetProfile: true,
	})})
	if got := len(state.Settings.WizardProfiles); got != 1 || state.Settings.WizardProfiles[0].Device != "GPU.1" {
		t.Fatalf("profiles after reset = %#v", state.Settings.WizardProfiles)
	}
}

func TestWizardProfilesAreSeparatedByRole(t *testing.T) {
	state := AppState{}
	for _, role := range []string{"main", "embedding", "reranking"} {
		state = RootReduce(state, ActionEnvelope{Type: ActionTypeWizard, Payload: MustPayload(WizardStatePayload{
			Profile: WizardState{Runtime: "llamacpp", Backend: "cpu", Role: role, OptionOverrides: map[string]string{"role": role}},
		})})
	}
	if got := len(state.Settings.WizardProfiles); got != 3 {
		t.Fatalf("profiles = %#v, want one per role", state.Settings.WizardProfiles)
	}
}

func TestEffectiveSettingsMigratesVersionOneWizardDefaults(t *testing.T) {
	state := AppState{Settings: SettingsState{
		Version:        1,
		WizardDefaults: WizardState{Runtime: "llamacpp", Backend: "openvino", Role: "embedding", OptionOverrides: map[string]string{"ctx-size": "4096"}},
	}}
	settings := EffectiveSettings(state)
	if settings.Version != SettingsVersion || len(settings.WizardProfiles) != 1 {
		t.Fatalf("migrated settings = %#v", settings)
	}
	if got := settings.WizardProfiles[0].OptionOverrides["ctx-size"]; got != "4096" {
		t.Fatalf("migrated ctx-size = %q", got)
	}
}
