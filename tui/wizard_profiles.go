package tui

import (
	"strings"

	"g0litellama/tui/apidata"
)

func (m Model) wizardProfile() apidata.WizardState {
	return launchProfileToStore(apidata.ProfileFromSelection(m.wizardSelection()))
}

func (m Model) wizardProfileDevice() string {
	devices := m.wizardDevices()
	if len(devices) == 0 {
		return ""
	}
	device := devices[clampInt(m.launchWorkspace.state.gpuSelection, 0, len(devices)-1)]
	return fallback(device.Target, device.ID)
}

func (m *Model) applyWizardProfile(stored apidata.WizardState) {
	profile := apidata.NormalizeProfile(storeProfileToLaunch(stored))
	m.launchWorkspace.state.runtime = profile.Runtime
	m.launchWorkspace.state.backend = profile.Backend
	m.launchWorkspace.state.role = profile.Role
	m.launchWorkspace.state.offloadMode = profile.OffloadMode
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
	var extras []wizardCommandExtra
	seen := map[string]bool{}
	for index := 0; index < len(args); index++ {
		if !strings.HasPrefix(args[index], "-") {
			continue
		}
		option := apidata.CustomOption(args[index])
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

func (m Model) wizardProfileFor(runtimeName, backend, device string) (apidata.WizardState, bool) {
	profile, ok := apidata.FindProfile(storeProfilesToLaunch(m.wizardProfiles), apidata.ProfileKey{
		Runtime: runtimeName, Backend: backend, Device: device, Role: m.launchWorkspace.state.role,
	})
	return launchProfileToStore(profile), ok
}

func (m *Model) selectWizardProfile() {
	device := m.wizardProfileDevice()
	if profile, ok := m.wizardProfileFor(m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, device); ok {
		m.applyWizardProfile(profile)
		m.dispatchWizardProfile(profile, false)
		return
	}
	m.resetWizardProfileState()
	m.saveCurrentWizardProfile()
}

func (m *Model) changeWizardRuntime(runtimeName string) {
	m.saveCurrentWizardProfile()
	if runtimeName == apidata.RuntimeLlamaCPP {
		m.launchWorkspace.state.runtime = apidata.RuntimeLlamaCPP
		m.launchWorkspace.state.backend = m.firstAvailableLlamaType()
	} else {
		m.launchWorkspace.state.runtime = apidata.RuntimeLiteRT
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
	identity := apidata.KeyForProfile(storeProfileToLaunch(m.wizardProfile()))
	m.resetWizardProfileState()
	profile := m.wizardProfile()
	profile.Runtime, profile.Backend, profile.Device, profile.Role = identity.Runtime, identity.Backend, identity.Device, identity.Role
	m.applyWizardProfile(profile)
	m.removeLocalWizardProfile(launchProfileToStore(apidata.Profile{Runtime: identity.Runtime, Backend: identity.Backend, Device: identity.Device, Role: identity.Role}))
	m.dispatchWizardProfile(profile, true)
	m.notice = "reset profile for " + profile.Runtime + "/" + profile.Backend + "/" + fallback(profile.Device, "default") + "/" + profile.Role
}

func (m *Model) resetWizardProfileState() {
	m.launchWorkspace.state.modelSelection = 0
	m.launchWorkspace.state.offloadMode = apidata.OffloadFit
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

func (m *Model) upsertLocalWizardProfile(profile apidata.WizardState) {
	m.wizardProfiles = launchProfilesToStore(apidata.UpsertProfile(storeProfilesToLaunch(m.wizardProfiles), storeProfileToLaunch(profile)))
}

func (m *Model) removeLocalWizardProfile(profile apidata.WizardState) {
	m.wizardProfiles = launchProfilesToStore(apidata.RemoveProfile(storeProfilesToLaunch(m.wizardProfiles), apidata.KeyForProfile(storeProfileToLaunch(profile))))
}

func storeProfileToLaunch(profile apidata.WizardState) apidata.Profile {
	return apidata.Profile{
		Runtime: profile.Runtime, Backend: profile.Backend, Role: profile.Role, Device: profile.Device,
		Variant: profile.Variant, ModelID: profile.ModelID, OffloadMode: profile.OffloadMode,
		OptionOverrides: copyStringMap(profile.OptionOverrides), CustomArgs: append([]string(nil), profile.CustomArgs...),
		RemovedDefaults: append([]string(nil), profile.RemovedDefaults...),
	}
}

func launchProfileToStore(profile apidata.Profile) apidata.WizardState {
	return apidata.WizardState{
		Runtime: profile.Runtime, Backend: profile.Backend, Role: profile.Role, Device: profile.Device,
		Variant: profile.Variant, ModelID: profile.ModelID, OffloadMode: profile.OffloadMode,
		OptionOverrides: copyStringMap(profile.OptionOverrides), CustomArgs: append([]string(nil), profile.CustomArgs...),
		RemovedDefaults: append([]string(nil), profile.RemovedDefaults...),
	}
}

func storeProfilesToLaunch(profiles []apidata.WizardState) []apidata.Profile {
	out := make([]apidata.Profile, len(profiles))
	for index, profile := range profiles {
		out[index] = storeProfileToLaunch(profile)
	}
	return out
}

func launchProfilesToStore(profiles []apidata.Profile) []apidata.WizardState {
	out := make([]apidata.WizardState, len(profiles))
	for index, profile := range profiles {
		out[index] = launchProfileToStore(profile)
	}
	return out
}
