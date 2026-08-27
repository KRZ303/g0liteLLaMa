package tui

import (
	"strings"

	"g0litellama/tui/apidata"
)

type wizardCLIOption = apidata.Option

type wizardCommandExtra struct {
	Option wizardCLIOption
}

func optionLabel(option wizardCLIOption) string { return apidata.OptionLabel(option) }

func wizardOptionDisplayName(option wizardCLIOption) string {
	return fallback(strings.TrimLeft(optionLabel(option), "-"), option.ID)
}

func wizardOptionButtonText(option wizardCLIOption) string {
	return wizardOptionButtonTextFromLabel(wizardOptionDisplayName(option))
}

func wizardOptionButtonTextFromLabel(label string) string { return strings.TrimLeft(label, "-") }

func (m Model) currentWizardOptionPage() int {
	return clampInt(m.launchWorkspace.state.optionPage, 0, maxInt(0, m.wizardCLIOptionPageCount()-1))
}

func (m Model) wizardCLIOptionPageCount() int {
	total := len(m.allWizardCLIOptions())
	if total == 0 {
		return 1
	}
	return (total + wizardCLIOptionPageSize - 1) / wizardCLIOptionPageSize
}

func (m Model) visibleWizardCLIOptions() []wizardCLIOption {
	options := m.allWizardCLIOptions()
	if len(options) <= wizardCLIOptionPageSize {
		return options
	}
	start := m.currentWizardOptionPage() * wizardCLIOptionPageSize
	return options[start:minInt(start+wizardCLIOptionPageSize, len(options))]
}

func (m *Model) pageWizardOptions(delta int) {
	pageCount := m.wizardCLIOptionPageCount()
	if pageCount <= 1 {
		m.launchWorkspace.state.optionPage = 0
		return
	}
	m.launchWorkspace.state.optionPage = clampInt(m.currentWizardOptionPage()+delta, 0, pageCount-1)
}

func (m Model) allWizardCLIOptions() []wizardCLIOption {
	extras := make([]wizardCLIOption, 0, len(m.launchWorkspace.state.commandExtras))
	for _, extra := range m.launchWorkspace.state.commandExtras {
		extras = append(extras, extra.Option)
	}
	options := applicableWizardOptions(m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, m.launchWorkspace.state.role)
	if m.launchDiscoveryLoaded {
		options = apidata.EditableOptionsFrom(m.launchDiscovery.Options, m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, m.launchWorkspace.state.role)
	}
	return append(extras, options...)
}

func (m Model) wizardOptionByID(id string) (wizardCLIOption, bool) {
	for _, option := range m.allWizardCLIOptions() {
		if option.ID == id {
			return option, true
		}
	}
	return wizardCLIOption{}, false
}

func (m Model) currentWizardCommandArgs() []string {
	plan, err := m.wizardRunnerPlan()
	if err != nil {
		return nil
	}
	return append([]string(nil), plan.Argv...)
}

func (m *Model) applyWizardCommandLine(line string) {
	args, err := apidata.ParseDisplayCommand(line)
	if err != nil {
		m.notice = err.Error()
		return
	}
	selection, err := apidata.ParseCommandArgs(args, m.wizardSelection())
	if err != nil {
		m.notice = err.Error()
		return
	}
	m.launchWorkspace.state.optionOverrides = copyStringMap(selection.OptionOverrides)
	m.launchWorkspace.state.commandExtras = nil
	m.launchWorkspace.state.removedDefaults = map[string]bool{}
	for _, id := range selection.RemovedDefaults {
		m.launchWorkspace.state.removedDefaults[id] = true
	}
	m.launchWorkspace.state.optionPage = 0
}

func wizardCustomOption(flag string) wizardCLIOption { return apidata.CustomOption(flag) }

func copyStringMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func usesWizardGPUBackend(backend string) bool { return apidata.UsesGPUBackend(backend) }

func selectedToken(label string, selected bool) string {
	if selected {
		return "[" + label + "]"
	}
	return label
}

type wizardOption struct {
	label    string
	selected bool
}

func wizardOptionCatalog() []wizardCLIOption { return apidata.OptionCatalog() }

func wizardOptionIDsFor(runtimeName, backend, role string) []string {
	options := apidata.EditableOptions(runtimeName, backend, role)
	ids := make([]string, len(options))
	for index, option := range options {
		ids[index] = option.ID
	}
	return ids
}

func wizardOptionByID(id string) (wizardCLIOption, bool) { return apidata.OptionByID(id) }

func wizardOptionSamples(option wizardCLIOption) []string {
	return apidata.OptionSamples(option)
}

func applicableWizardOptions(runtimeName, backend, role string) []wizardCLIOption {
	return apidata.EditableOptions(runtimeName, backend, role)
}
