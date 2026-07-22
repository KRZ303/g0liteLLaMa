package tui

import (
	"fmt"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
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

func (m *Model) dispatchWizardProfile(profile store.WizardState, reset bool) {
	if m.store == nil {
		return
	}
	m.dispatchStoreAction(store.ActionEnvelope{
		Type:   store.ActionTypeWizard,
		Source: store.SourceTUI,
		Payload: store.MustPayload(store.WizardStatePayload{
			Profile:      profile,
			ResetProfile: reset,
		}),
	}, "save wizard state failed")
}

func (m *Model) setWizardRole(role string) {
	m.launchWorkspace.state.role = role
	m.launchWorkspace.state.modelSelection = 0
	m.launchWorkspace.state.optionPage = 0
	m.normalizeWizardSelection()
	m.dispatchWizardState()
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
	if !isWizardRole(m.launchWorkspace.state.role) {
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
	return role == "main" || role == "embedding" || role == "reranking"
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

func (m Model) wizardCandidateModels() []catalog.Entry {
	entries := make([]catalog.Entry, 0, len(m.models))
	for _, entry := range m.models {
		if entry.State != catalog.StatePresent {
			continue
		}
		if entry.Runtime != m.launchWorkspace.state.runtime || entry.Role != m.launchWorkspace.state.role {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func (m Model) wizardSelectedEntry() (catalog.Entry, error) {
	candidates := m.wizardCandidateModels()
	if len(candidates) == 0 {
		return catalog.Entry{}, fmt.Errorf(
			"no downloaded %s/%s models are available",
			m.launchWorkspace.state.runtime,
			m.launchWorkspace.state.role,
		)
	}
	index := clampInt(m.launchWorkspace.state.modelSelection, 0, len(candidates)-1)
	return candidates[index], nil
}

func (m Model) wizardRunnerSpec() (control.RunnerSpec, catalog.Entry, error) {
	entry, err := m.wizardSelectedEntry()
	if err != nil {
		return control.RunnerSpec{}, catalog.Entry{}, err
	}

	backend := m.launchWorkspace.state.backend
	executable := ""
	if entry.Runtime == "litert" {
		if m.liteRTExecutable != nil {
			executable = m.liteRTExecutable()
		} else {
			executable = runtimeinstaller.SelectedLiteRTExecutable(m.runtimeInstallCandidates)
		}
	} else if entry.Runtime == "llamacpp" {
		variant, ok := m.selectedLlamaRuntimeVariant()
		if !ok {
			return control.RunnerSpec{}, catalog.Entry{}, fmt.Errorf(
				"no installed llama runtime variants under llama-runtimes",
			)
		}
		backend = variant.Backend
		executable = variant.Executable
	}

	spec := catalogRunnerSpec(entry, runnerPreset{
		id:      m.nextRunnerID(entry.Runtime, entry.Role),
		role:    entry.Role,
		backend: backend,
		exe:     executable,
		modelID: entry.ID,
		port:    m.nextWizardPort(entry.Role),
	})
	m.applyWizardOptionSpecOverrides(&spec)
	m.deconflictWizardPort(&spec)
	spec.Device = m.wizardSelectedDeviceTarget()
	spec.Command = m.wizardCommandArgv(spec)
	return spec, entry, nil
}

func (m Model) applyWizardOptionSpecOverrides(spec *control.RunnerSpec) {
	if value, ok := m.launchWorkspace.state.optionOverrides["host"]; ok && strings.TrimSpace(value) != "" {
		spec.Host = strings.TrimSpace(value)
	}
	if value, ok := m.launchWorkspace.state.optionOverrides["port"]; ok && strings.TrimSpace(value) != "" {
		if port, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && port > 0 {
			spec.Port = port
		}
	}
	if _, ok := m.launchWorkspace.state.optionOverrides["verbose"]; ok {
		spec.Verbose = true
	}
	spec.Upstream = fmt.Sprintf("http://%s:%d", fallback(spec.Host, "127.0.0.1"), spec.Port)
}

func (m Model) deconflictWizardPort(spec *control.RunnerSpec) {
	spec.Port = m.nextAvailableWizardPort(fallback(spec.Host, "127.0.0.1"), spec.Port)
	spec.Upstream = fmt.Sprintf("http://%s:%d", fallback(spec.Host, "127.0.0.1"), spec.Port)
}

func (m Model) nextAvailableWizardPort(host string, port int) int {
	if port <= 0 {
		port = defaultPortForRole(m.launchWorkspace.state.role)
	}
	used := map[int]bool{}
	for _, runner := range m.snapshot.Runners {
		if runner.Port > 0 {
			used[runner.Port] = true
		}
	}
	for attempts := 0; attempts < 100; attempts++ {
		busy := used[port] || m.launchWorkspace.state.busyPorts[port]
		if !busy && m.isPortBusy != nil && m.isPortBusy(host, port) {
			busy = true
			if m.launchWorkspace.state.busyPorts != nil {
				m.launchWorkspace.state.busyPorts[port] = true
			}
		}
		if !busy {
			return port
		}
		port++
	}
	return port
}

func (m Model) wizardCommandArgv(spec control.RunnerSpec) []string {
	var args []string
	switch spec.Runtime {
	case "litert":
		args = []string{
			fallback(spec.Executable, "litert-lm"),
			"serve",
			"--host",
			fallback(spec.Host, "127.0.0.1"),
			"--port",
			strconv.Itoa(spec.Port),
		}
	case "llamacpp":
		args = []string{
			fallback(spec.Executable, "llama-server"),
			"-m",
			spec.ModelPath,
			"--alias",
			fallback(spec.ModelID, spec.ID),
			"--host",
			fallback(spec.Host, "127.0.0.1"),
			"--port",
			strconv.Itoa(spec.Port),
		}
		switch spec.Role {
		case "embedding":
			if !m.hasWizardOverride("embedding") && !m.hasWizardRemovedDefault("embedding") {
				args = append(args, "--embedding")
			}
			if !m.hasWizardOverride("pooling") && !m.hasWizardRemovedDefault("pooling") {
				args = append(args, "--pooling", "last")
			}
		case "reranking":
			if !m.hasWizardOverride("embedding") && !m.hasWizardRemovedDefault("embedding") {
				args = append(args, "--embedding")
			}
			if !m.hasWizardOverride("pooling") && !m.hasWizardRemovedDefault("pooling") {
				args = append(args, "--pooling", "rank")
			}
			if !m.hasWizardOverride("reranking") && !m.hasWizardRemovedDefault("reranking") {
				args = append(args, "--reranking")
			}
		}
	default:
		return nil
	}
	args = m.appendWizardOffloadModeArgs(args, spec)
	args = m.appendWizardGPUSelectionArgs(args, spec)
	overrides := m.launchWorkspace.state.optionOverrides
	if _, ok := overrides["port"]; ok {
		overrides = copyStringMap(overrides)
		overrides["port"] = strconv.Itoa(spec.Port)
	}
	args = appendWizardOptionOverrides(args, spec.Runtime, spec.Backend, spec.Role, overrides)
	return m.appendWizardCommandExtras(args)
}

func (m Model) appendWizardGPUSelectionArgs(args []string, spec control.RunnerSpec) []string {
	if spec.Runtime != "llamacpp" || m.hasWizardOverride("device") || m.hasWizardRemovedDefault("device") {
		return args
	}
	devices := m.wizardDevices()
	if len(devices) == 0 {
		return args
	}
	index := clampInt(m.launchWorkspace.state.gpuSelection, 0, len(devices)-1)
	return append(args, "--device", devices[index].ID)
}

func (m Model) wizardSelectedDeviceTarget() string {
	if m.hasWizardOverride("device") || m.hasWizardRemovedDefault("device") {
		return ""
	}
	devices := m.wizardDevices()
	if len(devices) == 0 {
		return ""
	}
	return devices[clampInt(m.launchWorkspace.state.gpuSelection, 0, len(devices)-1)].Target
}

func (m Model) hasWizardOverride(id string) bool {
	_, ok := m.launchWorkspace.state.optionOverrides[id]
	return ok
}

func (m Model) hasWizardRemovedDefault(id string) bool {
	return m.launchWorkspace.state.removedDefaults != nil && m.launchWorkspace.state.removedDefaults[id]
}

func (m Model) appendWizardOffloadModeArgs(args []string, spec control.RunnerSpec) []string {
	mode := m.wizardEffectiveOffloadMode()
	if spec.Runtime != "llamacpp" || !usesWizardGPUBackend(spec.Backend) || mode == "" || mode == "custom" {
		return args
	}
	if mode == "offload-all" {
		return append(args, "--fit", "off", "--gpu-layers", "all")
	}
	return append(args, "--fit", "on", "--gpu-layers", "auto")
}

func (m Model) appendWizardCommandExtras(args []string) []string {
	for _, extra := range m.launchWorkspace.state.commandExtras {
		value, ok := m.launchWorkspace.state.optionOverrides[extra.Option.ID]
		if !ok {
			continue
		}
		flag := optionLabel(extra.Option)
		if strings.TrimSpace(value) == "" {
			args = append(args, flag)
		} else {
			args = append(args, flag, strings.TrimSpace(value))
		}
	}
	return args
}

func (m Model) nextRunnerID(runtimeName string, role string) string {
	prefix := "LR"
	if runtimeName == "llamacpp" {
		prefix = "LM"
	}
	roleCode := roleLetter(role)
	next := 1
	for _, runner := range m.snapshot.Runners {
		parts := strings.Split(runner.ID, "-")
		if len(parts) != 3 || parts[1] != roleCode {
			continue
		}
		value, err := strconv.Atoi(parts[2])
		if err == nil && value >= next {
			next = value + 1
		}
	}
	return fmt.Sprintf("%s-%s-%d", prefix, roleCode, next)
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

func (m Model) runnerDisplayLabel(runner control.RunnerSnapshot) string {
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

func (m Model) nextWizardPort(role string) int {
	port := defaultPortForRole(role)
	used := map[int]bool{}
	for _, runner := range m.snapshot.Runners {
		if runner.Port > 0 {
			used[runner.Port] = true
		}
	}
	for used[port] {
		port++
	}
	return port
}

func defaultPortForRole(role string) int {
	switch role {
	case "embedding":
		return 9483
	case "reranking":
		return 9484
	default:
		return 9482
	}
}

func shellQuoteArg(arg string) string {
	if !strings.ContainsAny(arg, " \t\n\r'\"\\") {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
}

func wizardCommandPreview(spec control.RunnerSpec) string {
	return runnerCommandLine(spec.Command)
}
