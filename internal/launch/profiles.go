package launch

import (
	"fmt"
	"sort"
	"strings"
)

func NormalizeSelection(selection Selection) Selection {
	selection.Runtime = strings.ToLower(strings.TrimSpace(selection.Runtime))
	if selection.Runtime == "" {
		selection.Runtime = RuntimeLiteRT
	}
	selection.Backend = strings.ToLower(strings.TrimSpace(selection.Backend))
	if selection.Backend == "" {
		selection.Backend = "cpu"
	}
	selection.Role = strings.ToLower(strings.TrimSpace(selection.Role))
	if selection.Role == "" {
		selection.Role = RoleMain
	}
	selection.Variant = strings.TrimSpace(selection.Variant)
	selection.ModelID = strings.TrimSpace(selection.ModelID)
	selection.Device = strings.TrimSpace(selection.Device)
	if selection.OffloadMode != OffloadAll {
		selection.OffloadMode = OffloadFit
	}
	selection.OptionOverrides = cloneStringMap(selection.OptionOverrides)
	selection.CustomArgs = normalizeCustomArgs(selection.CustomArgs)
	selection.RemovedDefaults = normalizedRemovedDefaults(selection.RemovedDefaults)
	if selection.Port == 0 {
		selection.PortAuto = true
	}
	return selection
}

func normalizeCustomArgs(args []string) []string {
	out := make([]string, len(args))
	for index, arg := range args {
		out[index] = strings.TrimSpace(arg)
	}
	return out
}

func NormalizeProfile(profile Profile) Profile {
	selection := NormalizeSelection(SelectionFromProfile(profile))
	return ProfileFromSelection(selection)
}

// normalizeStoredProfile migrates retired options only when loading saved state.
func normalizeStoredProfile(profile Profile) Profile {
	profile = NormalizeProfile(profile)
	if profile.Runtime == RuntimeLiteRT {
		delete(profile.OptionOverrides, "gpu-decode-steps-per-sync")
		kept := profile.RemovedDefaults[:0]
		for _, id := range profile.RemovedDefaults {
			if id != "gpu-decode-steps-per-sync" {
				kept = append(kept, id)
			}
		}
		profile.RemovedDefaults = kept
	}
	return profile
}

func SelectionFromProfile(profile Profile) Selection {
	return Selection{
		Runtime: profile.Runtime, Backend: profile.Backend, Role: profile.Role,
		Variant: profile.Variant, ModelID: profile.ModelID, Device: profile.Device,
		OffloadMode: profile.OffloadMode, OptionOverrides: cloneStringMap(profile.OptionOverrides),
		CustomArgs: append([]string(nil), profile.CustomArgs...), RemovedDefaults: append([]string(nil), profile.RemovedDefaults...),
		PortAuto: true,
	}
}

func ProfileFromSelection(selection Selection) Profile {
	selection = NormalizeSelection(selection)
	return Profile{
		Runtime: selection.Runtime, Backend: selection.Backend, Role: selection.Role,
		Variant: selection.Variant, ModelID: selection.ModelID, Device: selection.Device,
		OffloadMode: selection.OffloadMode, OptionOverrides: cloneStringMap(selection.OptionOverrides),
		CustomArgs: append([]string(nil), selection.CustomArgs...), RemovedDefaults: append([]string(nil), selection.RemovedDefaults...),
	}
}

func KeyForProfile(profile Profile) ProfileKey {
	profile = NormalizeProfile(profile)
	return ProfileKey{Runtime: profile.Runtime, Backend: profile.Backend, Device: profile.Device, Role: profile.Role}
}

func NormalizeProfileKey(key ProfileKey) (ProfileKey, error) {
	key.Runtime = strings.ToLower(strings.TrimSpace(key.Runtime))
	key.Backend = strings.ToLower(strings.TrimSpace(key.Backend))
	key.Device = strings.TrimSpace(key.Device)
	key.Role = strings.ToLower(strings.TrimSpace(key.Role))
	if key.Runtime != RuntimeLiteRT && key.Runtime != RuntimeLlamaCPP {
		return ProfileKey{}, fmt.Errorf("unsupported runtime %q", key.Runtime)
	}
	if key.Backend == "" {
		return ProfileKey{}, fmt.Errorf("backend is required")
	}
	if !ValidRole(key.Role) {
		return ProfileKey{}, fmt.Errorf("unsupported role %q", key.Role)
	}
	return key, nil
}

func SameProfileKey(left, right ProfileKey) bool {
	return strings.EqualFold(strings.TrimSpace(left.Runtime), strings.TrimSpace(right.Runtime)) &&
		strings.EqualFold(strings.TrimSpace(left.Backend), strings.TrimSpace(right.Backend)) &&
		strings.EqualFold(strings.TrimSpace(left.Device), strings.TrimSpace(right.Device)) &&
		strings.EqualFold(strings.TrimSpace(left.Role), strings.TrimSpace(right.Role))
}

func FindProfile(profiles []Profile, key ProfileKey) (Profile, bool) {
	for index := len(profiles) - 1; index >= 0; index-- {
		if SameProfileKey(KeyForProfile(profiles[index]), key) {
			return normalizeStoredProfile(profiles[index]), true
		}
	}
	return Profile{}, false
}

func UpsertProfile(profiles []Profile, profile Profile) []Profile {
	profile = NormalizeProfile(profile)
	out := RemoveProfile(profiles, KeyForProfile(profile))
	return append(out, profile)
}

func RemoveProfile(profiles []Profile, key ProfileKey) []Profile {
	out := make([]Profile, 0, len(profiles))
	for _, candidate := range profiles {
		if !SameProfileKey(KeyForProfile(candidate), key) {
			out = append(out, NormalizeProfile(candidate))
		}
	}
	return out
}

func CloneProfiles(profiles []Profile) []Profile {
	out := make([]Profile, len(profiles))
	for index, profile := range profiles {
		out[index] = normalizeStoredProfile(profile)
	}
	return out
}

func ValidRole(role string) bool {
	return role == RoleMain || role == RoleEmbedding || role == RoleReranking || role == RoleDecision
}

func normalizedRemovedDefaults(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}

func cloneStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}
