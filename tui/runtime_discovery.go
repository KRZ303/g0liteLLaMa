package tui

import "g0litellama/tui/apidata"

func litertBackendOptions() []string {
	return append([]string(nil), apidata.LiteRTBackends...)
}

func (m Model) litertBackendOptions() []string {
	if m.launchDiscoveryLoaded {
		return m.launchDiscoveryBackends(apidata.RuntimeLiteRT)
	}
	return litertBackendOptions()
}

func llamaTypeOptions() []string {
	return append([]string(nil), apidata.LlamaBackends...)
}

func (m Model) llamaTypeOptions() []string {
	if m.launchDiscoveryLoaded {
		return m.launchDiscoveryBackends(apidata.RuntimeLlamaCPP)
	}
	return llamaTypeOptions()
}

func (m Model) availableLlamaTypeOptions() []string {
	return m.llamaTypeOptions()
}

func (m Model) launchDiscoveryBackends(runtimeName string) []string {
	for _, discovered := range m.launchDiscovery.Runtimes {
		if discovered.ID == runtimeName {
			return append([]string(nil), discovered.Backends...)
		}
	}
	return nil
}

func (m Model) firstAvailableLlamaType() string {
	return firstString(m.llamaTypeOptions(), "cpu")
}

func (m Model) wizardDevices() []llamaDevice {
	if m.launchWorkspace.state.runtime != apidata.RuntimeLlamaCPP || !apidata.UsesGPUBackend(m.launchWorkspace.state.backend) {
		return nil
	}
	variant, ok := m.selectedLlamaRuntimeVariant()
	if !ok {
		return nil
	}
	return append([]llamaDevice(nil), variant.Devices...)
}

func (m Model) wizardDeviceError() string {
	variant, ok := m.selectedLlamaRuntimeVariant()
	if !ok || !apidata.UsesGPUBackend(m.launchWorkspace.state.backend) {
		return ""
	}
	return variant.DeviceError
}

func llamaRuntimeType(name string) string { return apidata.RuntimeBackend(name) }

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func firstString(values []string, fallbackValue string) string {
	if len(values) == 0 {
		return fallbackValue
	}
	return values[0]
}

func cloneLlamaRuntimeVariants(variants []llamaRuntimeVariant) []llamaRuntimeVariant {
	return fromLaunchVariants(toLaunchVariants(variants))
}

func backendForLlamaRuntime(name string) string { return apidata.RuntimeBackendFamily(name) }

func (m Model) wizardEffectiveOffloadMode() string {
	if !m.wizardOffloadApplies() {
		return ""
	}
	if m.hasWizardOverride("fit") || m.hasWizardOverride("gpu-layers") || m.hasWizardRemovedDefault("fit") || m.hasWizardRemovedDefault("gpu-layers") {
		return "custom"
	}
	if m.launchWorkspace.state.offloadMode == apidata.OffloadAll {
		return apidata.OffloadAll
	}
	return apidata.OffloadFit
}

func (m Model) wizardBackendOptionLabel(runtimeName, backend string) string {
	state := m.readinessState(runtimeName, backend)
	if state == "" {
		return backend
	}
	return backend + " " + readinessStateLetter(state)
}

func (m Model) readinessState(runtimeName, backend string) string {
	return apidata.BackendReadinessState(m.backendReadiness, runtimeName, backend, toLaunchVariants(m.llamaRuntimeVariants))
}

func readinessStateLetter(state string) string {
	switch state {
	case apidata.BackendStateAvailable:
		return "A"
	case apidata.BackendStateLikely:
		return "L"
	case apidata.BackendStateMissing:
		return "M"
	case apidata.BackendStateUnsupported:
		return "U"
	default:
		return "?"
	}
}

func toLaunchVariants(variants []llamaRuntimeVariant) []apidata.RuntimeVariant {
	out := make([]apidata.RuntimeVariant, len(variants))
	for i, variant := range variants {
		out[i] = apidata.RuntimeVariant{
			Name: variant.Name, Backend: variant.Backend, Executable: variant.Executable,
			Devices: toLaunchDevices(variant.Devices), Ready: variant.DeviceError == "", DeviceError: variant.DeviceError,
		}
	}
	return out
}

func fromLaunchVariants(variants []apidata.RuntimeVariant) []llamaRuntimeVariant {
	out := make([]llamaRuntimeVariant, len(variants))
	for i, variant := range variants {
		out[i] = llamaRuntimeVariant{
			Name: variant.Name, Backend: variant.Backend, Executable: variant.Executable,
			Devices: fromLaunchDevices(variant.Devices), DeviceError: variant.DeviceError,
		}
	}
	return out
}

func toLaunchDevices(devices []llamaDevice) []apidata.Device {
	out := make([]apidata.Device, len(devices))
	for i, device := range devices {
		out[i] = apidata.Device{ID: device.ID, Target: device.Target, Description: device.Description, Verified: true}
	}
	return out
}

func fromLaunchDevices(devices []apidata.Device) []llamaDevice {
	out := make([]llamaDevice, len(devices))
	for i, device := range devices {
		out[i] = llamaDevice{ID: device.ID, Target: device.Target, Description: device.Description}
	}
	return out
}
