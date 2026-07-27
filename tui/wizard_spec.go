package tui

import (
	"fmt"
	"g0litellama/tui/apidata"
	"strconv"
	"strings"
)

func (m *Model) toggleWizardRuntime() {
	m.saveCurrentWizardProfile()
	if m.launchWorkspace.state.runtime == "litert" {
		m.launchWorkspace.state.runtime = "llamacpp"
		m.launchWorkspace.state.backend = m.firstAvailableLlamaType()
	} else {
		m.launchWorkspace.state.runtime = "litert"
		m.launchWorkspace.state.backend = "cpu"
	}
	m.launchWorkspace.state.variantSelection = 0
	m.launchWorkspace.state.modelSelection = 0
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.selectWizardProfile()
}

func (m *Model) cycleWizardVariant() {
	m.saveCurrentWizardProfile()
	if m.launchWorkspace.state.runtime == "llamacpp" {
		options := m.llamaTypeOptions()
		if len(options) == 0 {
			return
		}
		current := 0
		for index, option := range options {
			if option == m.launchWorkspace.state.backend {
				current = index
				break
			}
		}
		m.launchWorkspace.state.backend = options[(current+1)%len(options)]
		m.launchWorkspace.state.optionPage = 0
		m.normalizeWizardSelection()
		m.selectWizardProfile()
		return
	}

	options := m.litertBackendOptions()
	if len(options) == 0 {
		return
	}
	current := 0
	for index, option := range options {
		if option == m.launchWorkspace.state.backend {
			current = index
			break
		}
	}
	m.launchWorkspace.state.backend = options[(current+1)%len(options)]
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.selectWizardProfile()
}

func (m *Model) toggleWizardOffloadMode() {
	if !m.wizardOffloadApplies() {
		return
	}
	if m.launchWorkspace.state.offloadMode == "offload-all" {
		m.setWizardOffloadMode("fit-to-memory")
		return
	}
	m.setWizardOffloadMode("offload-all")
}

func (m *Model) setWizardOffloadMode(mode string) {
	if mode != "offload-all" {
		mode = "fit-to-memory"
	}
	m.launchWorkspace.state.offloadMode = mode
	m.dispatchWizardState()
}

func (m *Model) setWizardGPUSelection(index int) {
	options := m.wizardDevices()
	if len(options) == 0 {
		m.launchWorkspace.state.gpuSelection = 0
		return
	}
	m.saveCurrentWizardProfile()
	m.launchWorkspace.state.gpuSelection = clampInt(index, 0, len(options)-1)
	device := m.wizardProfileDevice()
	if profile, ok := m.wizardProfileFor(m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, device); ok {
		m.applyWizardProfile(profile)
		m.dispatchWizardProfile(profile, false)
	} else {
		m.resetWizardProfileState()
		m.saveCurrentWizardProfile()
	}
}

func (m Model) wizardOffloadApplies() bool {
	return m.launchWorkspace.state.runtime == "llamacpp" && usesWizardGPUBackend(m.launchWorkspace.state.backend)
}

func (m *Model) dispatchWizardState() {
	profile := m.wizardProfile()
	m.upsertLocalWizardProfile(profile)
	m.dispatchWizardProfile(profile, false)
}

func (m *Model) dispatchWizardProfile(profile apidata.WizardState, reset bool) {
	var err error
	if reset {
		err = m.apiClientResetProfile(apidata.KeyForProfile(storeProfileToLaunch(profile)))
	} else {
		err = m.apiClientSaveProfile(storeProfileToLaunch(profile))
	}
	if err != nil {
		m.notice = "save wizard state failed: " + err.Error()
	}
}

func (m *Model) setWizardRole(role string) {
	m.saveCurrentWizardProfile()
	m.launchWorkspace.state.role = role
	m.launchWorkspace.state.modelSelection = 0
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.selectWizardProfile()
}

func (m *Model) cycleWizardModel(delta int) {
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		m.launchWorkspace.state.modelSelection = 0
		return
	}
	m.launchWorkspace.state.modelSelection = (m.launchWorkspace.state.modelSelection + delta) % len(candidates)
	if m.launchWorkspace.state.modelSelection < 0 {
		m.launchWorkspace.state.modelSelection += len(candidates)
	}
	m.saveCurrentWizardProfile()
}

func (m *Model) setWizardVariantFromMouse(x int) {
	m.saveCurrentWizardProfile()
	if m.launchWorkspace.state.runtime == "llamacpp" {
		options := m.llamaTypeOptions()
		if len(options) == 0 {
			return
		}
		index := clampInt((x-17)/8, 0, len(options)-1)
		m.launchWorkspace.state.backend = options[index]
		m.launchWorkspace.state.optionPage = 0
		m.normalizeWizardSelection()
		m.selectWizardProfile()
		return
	}
	options := m.litertBackendOptions()
	if len(options) == 0 {
		return
	}
	index := clampInt((x-22)/6, 0, len(options)-1)
	m.launchWorkspace.state.backend = options[index]
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.selectWizardProfile()
}

func (m *Model) setWizardModelSelection(index int) {
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		m.launchWorkspace.state.modelSelection = 0
		return
	}
	m.launchWorkspace.state.modelSelection = clampInt(index, 0, len(candidates)-1)
	m.saveCurrentWizardProfile()
}

func (m *Model) normalizeWizardSelection() {
	if m.launchWorkspace.state.runtime != "litert" && m.launchWorkspace.state.runtime != "llamacpp" {
		m.launchWorkspace.state.runtime = "litert"
	}
	if m.launchWorkspace.state.runtime == apidata.RuntimeLiteRT || !isWizardRole(m.launchWorkspace.state.role) {
		m.launchWorkspace.state.role = "main"
	}
	if m.launchWorkspace.state.runtime == "litert" && !containsString(m.litertBackendOptions(), m.launchWorkspace.state.backend) {
		m.launchWorkspace.state.backend = firstString(m.litertBackendOptions(), "cpu")
	}
	if m.launchWorkspace.state.runtime == "llamacpp" && !containsString(m.llamaTypeOptions(), m.launchWorkspace.state.backend) {
		m.launchWorkspace.state.backend = m.firstAvailableLlamaType()
	}
	if options := m.wizardDevices(); len(options) == 0 {
		m.launchWorkspace.state.gpuSelection = 0
	} else {
		m.launchWorkspace.state.gpuSelection = clampInt(m.launchWorkspace.state.gpuSelection, 0, len(options)-1)
	}
	if len(m.llamaRuntimeVariants) == 0 {
		m.launchWorkspace.state.variantSelection = 0
	} else {
		m.launchWorkspace.state.variantSelection = clampInt(m.launchWorkspace.state.variantSelection, 0, len(m.llamaRuntimeVariants)-1)
	}
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		m.launchWorkspace.state.modelSelection = 0
		return
	}
	m.launchWorkspace.state.modelSelection = clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
}

func isWizardRole(role string) bool {
	return apidata.ValidRole(role)
}

func (m Model) wizardVariantLabel() string {
	if m.launchWorkspace.state.runtime == "llamacpp" {
		if variant, ok := m.selectedLlamaRuntimeVariant(); ok {
			return variant.Name
		}
		return "no installed llama runtimes"
	}
	return m.launchWorkspace.state.backend
}

func (m Model) selectedLlamaRuntimeVariant() (llamaRuntimeVariant, bool) {
	if len(m.llamaRuntimeVariants) == 0 {
		return llamaRuntimeVariant{}, false
	}
	for _, variant := range m.llamaRuntimeVariants {
		backend := variant.Backend
		if backend == "" {
			backend = llamaRuntimeType(variant.Name)
		}
		if backend == m.launchWorkspace.state.backend {
			return variant, true
		}
	}
	index := clampInt(m.launchWorkspace.state.variantSelection, 0, len(m.llamaRuntimeVariants)-1)
	return m.llamaRuntimeVariants[index], true
}

func (m Model) wizardCandidateModels() []apidata.CatalogEntry {
	models := m.models
	if m.launchDiscoveryLoaded {
		models = m.launchModels
	}
	return apidata.CompatibleModels(models, m.launchWorkspace.state.runtime, m.launchWorkspace.state.role)
}

func (m Model) wizardSelectedEntry() (apidata.CatalogEntry, error) {
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		return apidata.CatalogEntry{}, fmt.Errorf(
			"no downloaded %s/%s models are available",
			m.launchWorkspace.state.runtime,
			m.launchWorkspace.state.role,
		)
	}
	index := clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
	return candidates[index], nil
}

func (m Model) wizardRunnerSpec() (apidata.RunnerSpec, apidata.CatalogEntry, error) {
	plan, err := m.wizardRunnerPlan()
	if err != nil {
		return apidata.RunnerSpec{}, apidata.CatalogEntry{}, err
	}
	return plan.Spec, plan.Model, nil
}

func (m Model) wizardSelectedDeviceTarget() string {
	if m.hasWizardRemovedDefault("device") {
		return ""
	}
	devices := m.wizardDevices()
	if len(devices) == 0 {
		return ""
	}
	return devices[clampInt(m.launchWorkspace.state.gpuSelection, 0, len(devices)-1)].Target
}

func (m Model) wizardSelectedDeviceID() string {
	devices := m.wizardDevices()
	if len(devices) == 0 || m.hasWizardRemovedDefault("device") {
		return ""
	}
	return devices[clampInt(m.launchWorkspace.state.gpuSelection, 0, len(devices)-1)].ID
}

func (m Model) hasWizardOverride(id string) bool {
	_, ok := m.launchWorkspace.state.optionOverrides[id]
	return ok
}

func (m Model) hasWizardRemovedDefault(id string) bool {
	return m.launchWorkspace.state.removedDefaults != nil && m.launchWorkspace.state.removedDefaults[id]
}

func roleLetter(role string) string {
	switch role {
	case "embedding":
		return "E"
	case "reranking":
		return "R"
	default:
		return "M"
	}
}

func (m Model) runnerDisplayLabel(runner apidata.RunnerSnapshot) string {
	role := runnerRoleShort(runner.Role)
	if m.snapshot.Routes[runner.Role] == runner.ID {
		role = strings.ToUpper(role)
	}
	parts := strings.Split(runner.ID, "-")
	number := "1"
	if len(parts) == 3 && parts[2] != "" {
		number = parts[2]
	}
	return strings.TrimSpace(runnerRuntimeShort(runner.Runtime) + " " + role + " " + number)
}

func runnerRuntimeShort(runtimeName string) string {
	if runtimeName == "litert" {
		return "liteRT"
	}
	return "llama"
}

func runnerRoleShort(role string) string {
	switch role {
	case "embedding":
		return "emb."
	case "reranking":
		return "rrank"
	default:
		return "main"
	}
}

func defaultPortForRole(role string) int { return apidata.DefaultPort(role) }

func wizardCommandPreview(spec apidata.RunnerSpec) string {
	return apidata.DisplayCommand(spec.Command)
}

func (m Model) wizardSelection() apidata.Selection {
	selection := apidata.Selection{
		Runtime: m.launchWorkspace.state.runtime, Backend: m.launchWorkspace.state.backend,
		Role: m.launchWorkspace.state.role, Device: m.wizardProfileDevice(),
		OffloadMode:     m.launchWorkspace.state.offloadMode,
		OptionOverrides: copyStringMap(m.launchWorkspace.state.optionOverrides),
		PortAuto:        true,
	}
	if entry, err := m.wizardSelectedEntry(); err == nil {
		selection.ModelID = entry.ID
	}
	if variant, ok := m.selectedLlamaRuntimeVariant(); ok && selection.Runtime == apidata.RuntimeLlamaCPP {
		selection.Variant = variant.Name
	}
	if value, ok := selection.OptionOverrides["port"]; ok {
		selection.Port, _ = strconv.Atoi(strings.TrimSpace(value))
		delete(selection.OptionOverrides, "port")
	}
	for _, extra := range m.launchWorkspace.state.commandExtras {
		flag := optionLabel(extra.Option)
		if flag == "" {
			continue
		}
		selection.CustomArgs = append(selection.CustomArgs, flag)
		if value := selection.OptionOverrides[extra.Option.ID]; value != "" {
			selection.CustomArgs = append(selection.CustomArgs, value)
		}
		delete(selection.OptionOverrides, extra.Option.ID)
	}
	for id, removed := range m.launchWorkspace.state.removedDefaults {
		if removed {
			selection.RemovedDefaults = append(selection.RemovedDefaults, id)
		}
	}
	return apidata.NormalizeSelection(selection)
}

func (m Model) wizardRunnerPlan() (apidata.Plan, error) {
	selection := m.wizardSelection()
	if plan, ok := m.launchPlanCache.get(selection); ok {
		return plan, nil
	}
	plan, err := m.apiClientPlan(selection)
	if err != nil {
		return apidata.Plan{}, err
	}
	if len(plan.Blockers) > 0 {
		return apidata.Plan{}, fmt.Errorf("%s", strings.Join(plan.Blockers, "; "))
	}
	m.launchPlanCache.put(selection, plan)
	return plan, nil
}

func (m Model) invalidateWizardPlan() {
	m.launchPlanCache.invalidate()
}

func sameWizardPlanRunnerEnvironment(left, right []apidata.RunnerSnapshot) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].ID != right[index].ID || left[index].Port != right[index].Port {
			return false
		}
	}
	return true
}
