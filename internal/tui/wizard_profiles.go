package tui

import (
	"sort"
	"strings"

	"g0litellama/internal/store"
)

func (m Model) wizardProfile() store.WizardState {
	profile := store.WizardState{
		Runtime:         m.launchWorkspace.state.runtime,
		Backend:         m.launchWorkspace.state.backend,
		Role:            m.launchWorkspace.state.role,
		Device:          m.wizardProfileDevice(),
		ModelID:         m.wizardSelectedModelLabel(),
		OffloadMode:     m.launchWorkspace.state.offloadMode,
		OptionOverrides: copyStringMap(m.launchWorkspace.state.optionOverrides),
	}
	if variant, ok := m.selectedLlamaRuntimeVariant(); ok && profile.Runtime == "llamacpp" {
		profile.Variant = variant.Name
	}
	for _, extra := range m.launchWorkspace.state.commandExtras {
		flag := optionLabel(extra.Option)
		if flag == "" {
			continue
		}
		profile.CustomArgs = append(profile.CustomArgs, flag)
		if value := profile.OptionOverrides[extra.Option.ID]; value != "" {
			profile.CustomArgs = append(profile.CustomArgs, value)
		}
	}
	for id, removed := range m.launchWorkspace.state.removedDefaults {
		if removed {
			profile.RemovedDefaults = append(profile.RemovedDefaults, id)
		}
	}
	sort.Strings(profile.RemovedDefaults)
	return profile
}

func (m Model) wizardProfileDevice() string {
	devices := m.wizardDevices()
	if len(devices) == 0 {
		return ""
	}
	device := devices[clampInt(m.launchWorkspace.state.gpuSelection, 0, len(devices)-1)]
	return fallback(device.Target, device.ID)
}

func (m *Model) applyWizardProfile(profile store.WizardState) {
	if profile.Runtime != "" {
		m.launchWorkspace.state.runtime = profile.Runtime
	}
	if profile.Backend != "" {
		m.launchWorkspace.state.backend = profile.Backend
	}
	if isWizardRole(profile.Role) {
		m.launchWorkspace.state.role = profile.Role
	}
	if profile.OffloadMode == "offload-all" {
		m.launchWorkspace.state.offloadMode = profile.OffloadMode
	} else {
		m.launchWorkspace.state.offloadMode = "fit-to-memory"
	}
	m.launchWorkspace.state.optionOverrides = copyStringMap(profile.OptionOverrides)
	m.launchWorkspace.state.commandExtras = wizardCommandExtras(profile.CustomArgs)
	m.launchWorkspace.state.removedDefaults = map[string]bool{}
	for _, id := range profile.RemovedDefaults {
		m.launchWorkspace.state.removedDefaults[id] = true
	}
	m.normalizeWizardSelection()
	if profile.Variant != "" {
		for index, variant := range m.llamaRuntimeVariants {
			if strings.EqualFold(variant.Name, profile.Variant) {
				m.launchWorkspace.state.variantSelection = index
				break
			}
		}
	}
	if profile.Device != "" {
		for index, device := range m.wizardDevices() {
			if strings.EqualFold(fallback(device.Target, device.ID), profile.Device) || strings.EqualFold(device.ID, profile.Device) {
				m.launchWorkspace.state.gpuSelection = index
				break
			}
		}
	}
	if profile.ModelID != "" {
		for index, entry := range m.wizardCandidateModels() {
			if entry.ID == profile.ModelID {
				m.launchWorkspace.state.modelSelection = index
				break
			}
		}
	}
	m.normalizeWizardSelection()
}

func wizardCommandExtras(args []string) []wizardCommandExtra {
	extras := []wizardCommandExtra{}
	seen := map[string]bool{}
	for index := 0; index < len(args); index++ {
		if !strings.HasPrefix(args[index], "-") {
			continue
		}
		option := wizardCustomOption(args[index])
		if option.ID == "" || seen[option.ID] {
			continue
		}
		seen[option.ID] = true
		extras = append(extras, wizardCommandExtra{Option: option})
		if index+1 < len(args) && !strings.HasPrefix(args[index+1], "-") {
			index++
		}
	}
	return extras
}

func (m Model) wizardProfileFor(runtimeName, backend, device string) (store.WizardState, bool) {
	for index := len(m.wizardProfiles) - 1; index >= 0; index-- {
		profile := m.wizardProfiles[index]
		if strings.EqualFold(profile.Runtime, runtimeName) && strings.EqualFold(profile.Backend, backend) &&
			(device == "" || strings.EqualFold(profile.Device, device)) {
			return profile, true
		}
	}
	return store.WizardState{}, false
}

func (m *Model) selectWizardProfile() {
	if profile, ok := m.wizardProfileFor(m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, ""); ok {
		m.applyWizardProfile(profile)
		m.dispatchWizardProfile(profile, false)
		return
	}
	m.resetWizardProfileState()
	m.saveCurrentWizardProfile()
}

func (m *Model) changeWizardRuntime(runtimeName string) {
	m.saveCurrentWizardProfile()
	if runtimeName == "llamacpp" {
		m.launchWorkspace.state.runtime = "llamacpp"
		m.launchWorkspace.state.backend = m.firstAvailableLlamaType()
	} else {
		m.launchWorkspace.state.runtime = "litert"
		m.launchWorkspace.state.backend = "cpu"
	}
	m.launchWorkspace.state.modelSelection = 0
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.selectWizardProfile()
}

func (m *Model) changeWizardBackend(backend string) {
	m.saveCurrentWizardProfile()
	m.launchWorkspace.state.backend = backend
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.selectWizardProfile()
}

func (m *Model) resetWizardProfile() {
	identity := m.wizardProfile()
	m.resetWizardProfileState()
	profile := m.wizardProfile()
	profile.Runtime = identity.Runtime
	profile.Backend = identity.Backend
	profile.Device = identity.Device
	profile.Variant = identity.Variant
	m.applyWizardProfile(profile)
	m.removeLocalWizardProfile(identity)
	m.dispatchWizardProfile(profile, true)
	m.notice = "reset profile for " + profile.Runtime + "/" + profile.Backend + "/" + fallback(profile.Device, "default")
}

func (m *Model) resetWizardProfileState() {
	m.launchWorkspace.state.role = "main"
	m.launchWorkspace.state.modelSelection = 0
	m.launchWorkspace.state.offloadMode = "fit-to-memory"
	m.launchWorkspace.state.optionOverrides = map[string]string{}
	m.launchWorkspace.state.commandExtras = nil
	m.launchWorkspace.state.removedDefaults = map[string]bool{}
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
}

func (m *Model) saveCurrentWizardProfile() {
	profile := m.wizardProfile()
	m.upsertLocalWizardProfile(profile)
	m.dispatchWizardProfile(profile, false)
}

func (m *Model) upsertLocalWizardProfile(profile store.WizardState) {
	m.removeLocalWizardProfile(profile)
	m.wizardProfiles = append(m.wizardProfiles, profile)
}

func (m *Model) removeLocalWizardProfile(profile store.WizardState) {
	out := m.wizardProfiles[:0]
	for _, candidate := range m.wizardProfiles {
		if strings.EqualFold(candidate.Runtime, profile.Runtime) && strings.EqualFold(candidate.Backend, profile.Backend) && strings.EqualFold(candidate.Device, profile.Device) {
			continue
		}
		out = append(out, candidate)
	}
	m.wizardProfiles = out
}
