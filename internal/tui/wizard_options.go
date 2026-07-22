package tui

import "strings"

func optionLabel(option wizardCLIOption) string {
	if option.Short != "" {
		return option.Short
	}
	return option.Long
}

func wizardOptionDisplayName(option wizardCLIOption) string {
	return strings.TrimLeft(optionLabel(option), "-")
}

func wizardOptionButtonText(option wizardCLIOption) string {
	return wizardOptionButtonTextFromLabel(wizardOptionDisplayName(option))
}

func wizardOptionButtonTextFromLabel(label string) string {
	return strings.TrimLeft(label, "-")
}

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
	end := minInt(start+wizardCLIOptionPageSize, len(options))
	return options[start:end]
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
	return append(extras, applicableWizardOptions(m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, m.launchWorkspace.state.role)...)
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
	spec, _, err := m.wizardRunnerSpec()
	if err != nil {
		return nil
	}
	return spec.Command
}

func (m *Model) applyWizardCommandLine(line string) {
	args := strings.Fields(line)
	overrides := map[string]string{}
	extras := []wizardCommandExtra{}
	extraSeen := map[string]bool{}
	options := applicableWizardOptions(m.launchWorkspace.state.runtime, m.launchWorkspace.state.backend, m.launchWorkspace.state.role)

	for index := 0; index < len(args); index++ {
		arg := args[index]
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		if arg == "--n-gpu-layers" {
			if index+1 < len(args) {
				if args[index+1] != "999" {
					overrides["gpu-layers"] = args[index+1]
				}
				index++
			}
			continue
		}
		if option, ok := wizardOptionForFlag(options, arg); ok {
			if option.Kind == "bool" {
				overrides[option.ID] = ""
				continue
			}
			if index+1 < len(args) {
				overrides[option.ID] = args[index+1]
				index++
			}
			continue
		}
		if wizardFixedCommandFlagHasValue(arg) {
			index++
			continue
		}
		if wizardFixedCommandFlag(arg) {
			continue
		}
		option := wizardCustomOption(arg)
		if option.ID == "" || extraSeen[option.ID] {
			continue
		}
		extraSeen[option.ID] = true
		if index+1 < len(args) && !strings.HasPrefix(args[index+1], "-") {
			overrides[option.ID] = args[index+1]
			index++
		} else {
			overrides[option.ID] = ""
		}
		extras = append(extras, wizardCommandExtra{Option: option})
	}

	m.launchWorkspace.state.optionOverrides = overrides
	m.launchWorkspace.state.commandExtras = extras
	m.launchWorkspace.state.removedDefaults = m.removedWizardDefaults(args)
	m.launchWorkspace.state.optionPage = 0
}

func wizardOptionForFlag(options []wizardCLIOption, flag string) (wizardCLIOption, bool) {
	for _, option := range options {
		if flag == option.Short || flag == option.Long {
			return option, true
		}
	}
	return wizardCLIOption{}, false
}

func wizardFixedCommandFlagHasValue(flag string) bool {
	switch flag {
	case "-m", "--model", "--alias", "--host", "--port":
		return true
	default:
		return false
	}
}

func wizardFixedCommandFlag(flag string) bool {
	return flag == "serve"
}

func wizardCustomOption(flag string) wizardCLIOption {
	id := strings.TrimLeft(flag, "-")
	if id == "" {
		return wizardCLIOption{}
	}
	option := wizardCLIOption{
		ID:          id,
		Kind:        "string",
		DefaultText: "from command preview",
		Description: "Added from command preview.",
	}
	if strings.HasPrefix(flag, "--") {
		option.Long = flag
	} else {
		option.Short = flag
	}
	return option
}

func (m Model) removedWizardDefaults(args []string) map[string]bool {
	removed := map[string]bool{}
	if usesWizardGPUBackend(m.launchWorkspace.state.backend) && !containsString(args, "--n-gpu-layers") {
		removed["gpu-layers"] = true
	}
	if len(m.wizardDevices()) > 0 && !containsString(args, "--device") && !containsString(args, "-dev") {
		removed["device"] = true
	}
	if m.launchWorkspace.state.role == "embedding" && !containsString(args, "--embedding") {
		removed["embedding"] = true
	}
	if m.launchWorkspace.state.role == "reranking" {
		if !containsString(args, "--embedding") {
			removed["embedding"] = true
		}
		if !containsString(args, "--pooling") {
			removed["pooling"] = true
		}
		if !containsString(args, "--reranking") {
			removed["reranking"] = true
		}
	}
	return removed
}

func appendWizardOptionOverrides(
	args []string,
	runtimeName string,
	backend string,
	role string,
	overrides map[string]string,
) []string {
	if len(overrides) == 0 {
		return args
	}
	for _, option := range applicableWizardOptions(runtimeName, backend, role) {
		value, ok := overrides[option.ID]
		if !ok {
			continue
		}
		flag := optionLabel(option)
		args = removeFlag(args, flag, option.Long, option.Kind != "bool")
		if option.Kind == "bool" && strings.TrimSpace(value) == "" {
			args = append(args, flag)
			continue
		}
		args = append(args, flag, strings.TrimSpace(value))
	}
	return args
}

func copyStringMap(values map[string]string) map[string]string {
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func removeFlag(args []string, shortFlag string, longFlag string, hasValue bool) []string {
	out := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == shortFlag || arg == longFlag {
			if hasValue && index+1 < len(args) {
				index++
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func usesWizardGPUBackend(backend string) bool {
	switch backend {
	case "gpu", "metal", "vulkan", "cuda", "cuda13", "cuda12", "openvino", "sycl":
		return true
	default:
		return false
	}
}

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

type wizardCLIOption struct {
	ID          string
	Runtime     string
	Backends    []string
	Roles       []string
	Short       string
	Long        string
	Kind        string
	DefaultText string
	Enums       []string
	Description string
}

type wizardCommandExtra struct {
	Option wizardCLIOption
}

func wizardOptionCatalog() []wizardCLIOption {
	// Catalog is static by design; source list lives in docs/superpowers/specs/2026-06-20-g0liteLLaMa-tui-cli-options-design.md.
	kvEnums := []string{"f32", "f16", "bf16", "q8_0", "q4_0", "q4_1", "iq4_nl", "q5_0", "q5_1"}
	gpuBackends := []string{"gpu", "metal", "vulkan", "cuda", "cuda13", "cuda12", "openvino", "sycl"}
	return []wizardCLIOption{
		{ID: "host", Runtime: "litert", Long: "--host", Kind: "string", DefaultText: "0.0.0.0", Description: "Server bind host for litert-lm serve."},
		{ID: "port", Runtime: "litert", Long: "--port", Kind: "int", DefaultText: "9379", Description: "Server bind port for litert-lm serve."},
		{ID: "verbose", Runtime: "litert", Long: "--verbose", Kind: "bool", DefaultText: "off", Description: "Enable verbose LiteRT-LM server logging."},
		{ID: "ctx-size", Runtime: "llamacpp", Short: "-c", Long: "--ctx-size", Kind: "int", DefaultText: "model default", Description: "Context size. Lower values reduce KV cache memory."},
		{ID: "cache-type-k", Runtime: "llamacpp", Short: "-ctk", Long: "--cache-type-k", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "KV cache K quantization type."},
		{ID: "cache-type-v", Runtime: "llamacpp", Short: "-ctv", Long: "--cache-type-v", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "KV cache V quantization type."},
		{ID: "flash-attn", Runtime: "llamacpp", Short: "-fa", Long: "--flash-attn", Kind: "enum", DefaultText: "auto", Enums: []string{"on", "off", "auto"}, Description: "Flash Attention mode."},
		{ID: "gpu-layers", Runtime: "llamacpp", Backends: gpuBackends, Short: "-ngl", Long: "--gpu-layers", Kind: "string", DefaultText: "auto", Description: "Layers to offload. Use integer, auto, or all."},
		{ID: "fit", Runtime: "llamacpp", Short: "-fit", Long: "--fit", Kind: "enum", DefaultText: "on", Enums: []string{"on", "off"}, Description: "Memory fitting mode."},
		{ID: "fit-target", Runtime: "llamacpp", Short: "-fitt", Long: "--fit-target", Kind: "int", DefaultText: "1024", Description: "Per-device MiB margin for memory fitting."},
		{ID: "fit-ctx", Runtime: "llamacpp", Short: "-fitc", Long: "--fit-ctx", Kind: "int", DefaultText: "4096", Description: "Minimum context size fit may use."},
		{ID: "batch-size", Runtime: "llamacpp", Short: "-b", Long: "--batch-size", Kind: "int", DefaultText: "2048", Description: "Logical batch size."},
		{ID: "ubatch-size", Runtime: "llamacpp", Short: "-ub", Long: "--ubatch-size", Kind: "int", DefaultText: "512", Description: "Physical batch size."},
		{ID: "parallel", Runtime: "llamacpp", Short: "-np", Long: "--parallel", Kind: "int", DefaultText: "-1", Description: "Server slots."},
		{ID: "kv-offload", Runtime: "llamacpp", Backends: gpuBackends, Short: "-kvo", Long: "--kv-offload", Kind: "bool", DefaultText: "on", Description: "KV cache offload."},
		{ID: "no-kv-offload", Runtime: "llamacpp", Backends: gpuBackends, Long: "--no-kv-offload", Kind: "bool", DefaultText: "off", Description: "Keep KV cache off device when GPU memory is tight."},
		{ID: "no-mmap", Runtime: "llamacpp", Long: "--no-mmap", Kind: "bool", DefaultText: "off", Description: "Disable memory-mapped model loading."},
		{ID: "mlock", Runtime: "llamacpp", Long: "--mlock", Kind: "bool", DefaultText: "off", Description: "Keep model in RAM instead of swap or compression."},
		{ID: "cache-ram", Runtime: "llamacpp", Short: "-cram", Long: "--cache-ram", Kind: "int", DefaultText: "8192", Description: "Prompt cache RAM MiB."},
		{ID: "cache-prompt", Runtime: "llamacpp", Long: "--cache-prompt", Kind: "bool", DefaultText: "on", Description: "Prompt caching."},
		{ID: "cache-reuse", Runtime: "llamacpp", Long: "--cache-reuse", Kind: "int", DefaultText: "0", Description: "KV shifting reuse chunk size."},
		{ID: "device", Runtime: "llamacpp", Backends: gpuBackends, Short: "-dev", Long: "--device", Kind: "string", DefaultText: "all", Description: "Restrict offload devices."},
		{ID: "list-devices", Runtime: "llamacpp", Backends: gpuBackends, Long: "--list-devices", Kind: "bool", DefaultText: "off", Description: "Print visible devices and exit."},
		{ID: "main-gpu", Runtime: "llamacpp", Backends: gpuBackends, Short: "-mg", Long: "--main-gpu", Kind: "int", DefaultText: "0", Description: "Primary GPU index."},
		{ID: "split-mode", Runtime: "llamacpp", Backends: gpuBackends, Short: "-sm", Long: "--split-mode", Kind: "enum", DefaultText: "layer", Enums: []string{"none", "layer", "row", "tensor"}, Description: "Multi-GPU split mode."},
		{ID: "tensor-split", Runtime: "llamacpp", Backends: gpuBackends, Short: "-ts", Long: "--tensor-split", Kind: "string", DefaultText: "none", Description: "Comma-separated split proportions."},
		{ID: "no-host", Runtime: "llamacpp", Backends: gpuBackends, Long: "--no-host", Kind: "bool", DefaultText: "off", Description: "Bypass host buffer."},
		{ID: "op-offload", Runtime: "llamacpp", Backends: gpuBackends, Long: "--op-offload", Kind: "bool", DefaultText: "on", Description: "Host operation offload."},
		{ID: "no-op-offload", Runtime: "llamacpp", Backends: gpuBackends, Long: "--no-op-offload", Kind: "bool", DefaultText: "off", Description: "Disable host operation offload."},
		{ID: "cpu-moe", Runtime: "llamacpp", Backends: gpuBackends, Short: "-cmoe", Long: "--cpu-moe", Kind: "bool", DefaultText: "off", Description: "Keep all MoE weights on CPU."},
		{ID: "n-cpu-moe", Runtime: "llamacpp", Backends: gpuBackends, Short: "-ncmoe", Long: "--n-cpu-moe", Kind: "int", DefaultText: "0", Description: "Keep first N MoE layers on CPU."},
		{ID: "spec-type", Runtime: "llamacpp", Long: "--spec-type", Kind: "enum", DefaultText: "none", Enums: []string{"none", "draft-simple", "draft-mtp", "ngram-cache", "ngram-simple", "ngram-map-k", "ngram-map-k4v", "ngram-mod"}, Description: "Speculative decoding type."},
		{ID: "spec-default", Runtime: "llamacpp", Long: "--spec-default", Kind: "bool", DefaultText: "off", Description: "Use default speculative decoding config."},
		{ID: "spec-draft-n-max", Runtime: "llamacpp", Long: "--spec-draft-n-max", Kind: "int", DefaultText: "3", Description: "Max draft tokens."},
		{ID: "spec-draft-n-min", Runtime: "llamacpp", Long: "--spec-draft-n-min", Kind: "int", DefaultText: "0", Description: "Minimum draft tokens."},
		{ID: "model-draft", Runtime: "llamacpp", Short: "-md", Long: "--model-draft", Kind: "string", DefaultText: "none", Description: "Local draft model path."},
		{ID: "spec-draft-hf", Runtime: "llamacpp", Long: "--spec-draft-hf", Kind: "string", DefaultText: "none", Description: "Hugging Face draft model repo."},
		{ID: "gpu-layers-draft", Runtime: "llamacpp", Backends: gpuBackends, Short: "-ngld", Long: "--gpu-layers-draft", Kind: "string", DefaultText: "auto", Description: "Draft model GPU layers."},
		{ID: "device-draft", Runtime: "llamacpp", Backends: gpuBackends, Short: "-devd", Long: "--device-draft", Kind: "string", DefaultText: "all", Description: "Draft model offload devices."},
		{ID: "cache-type-k-draft", Runtime: "llamacpp", Short: "-ctkd", Long: "--cache-type-k-draft", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "Draft K cache type."},
		{ID: "cache-type-v-draft", Runtime: "llamacpp", Short: "-ctvd", Long: "--cache-type-v-draft", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "Draft V cache type."},
		{ID: "spec-ngram-mod-n-match", Runtime: "llamacpp", Long: "--spec-ngram-mod-n-match", Kind: "int", DefaultText: "24", Description: "ngram-mod lookup length."},
		{ID: "spec-ngram-mod-n-min", Runtime: "llamacpp", Long: "--spec-ngram-mod-n-min", Kind: "int", DefaultText: "48", Description: "ngram-mod minimum tokens."},
		{ID: "spec-ngram-mod-n-max", Runtime: "llamacpp", Long: "--spec-ngram-mod-n-max", Kind: "int", DefaultText: "64", Description: "ngram-mod maximum tokens."},
		{ID: "embedding", Runtime: "llamacpp", Roles: []string{"embedding", "reranking"}, Long: "--embedding", Kind: "bool", DefaultText: "role default", Description: "Enable embedding mode."},
		{ID: "pooling", Runtime: "llamacpp", Roles: []string{"embedding", "reranking"}, Long: "--pooling", Kind: "enum", DefaultText: "role default", Enums: []string{"none", "mean", "cls", "last", "rank"}, Description: "Embedding pooling mode."},
		{ID: "reranking", Runtime: "llamacpp", Roles: []string{"reranking"}, Long: "--reranking", Kind: "bool", DefaultText: "role default", Description: "Enable reranking endpoint."},
		{ID: "embd-normalize", Runtime: "llamacpp", Long: "--embd-normalize", Kind: "int", DefaultText: "2", Description: "Embedding normalization mode."},
		{ID: "reasoning", Runtime: "llamacpp", Short: "-rea", Long: "--reasoning", Kind: "enum", DefaultText: "auto", Enums: []string{"on", "off", "auto"}, Description: "Reasoning mode."},
		{ID: "reasoning-budget", Runtime: "llamacpp", Long: "--reasoning-budget", Kind: "int", DefaultText: "-1", Description: "Thinking token budget."},
		{ID: "timeout", Runtime: "llamacpp", Short: "-to", Long: "--timeout", Kind: "int", DefaultText: "3600", Description: "Server read/write timeout seconds."},
	}
}

func wizardOptionIDsFor(runtimeName string, backend string, role string) []string {
	options := applicableWizardOptions(runtimeName, backend, role)
	ids := make([]string, 0, len(options))
	for _, option := range options {
		ids = append(ids, option.ID)
	}
	return ids
}

func wizardOptionByID(id string) (wizardCLIOption, bool) {
	for _, option := range wizardOptionCatalog() {
		if option.ID == id {
			return option, true
		}
	}
	return wizardCLIOption{}, false
}

func wizardOptionSamples(option wizardCLIOption) []string {
	if len(option.Enums) > 0 {
		return option.Enums
	}
	if samples, ok := map[string][]string{
		"ctx-size":         {"10000", "15000", "20000", "30000", "50000"},
		"fit-target":       {"256", "512", "1024", "2048", "4096", "8192"},
		"fit-ctx":          {"5000", "10000", "15000", "20000", "30000"},
		"batch-size":       {"256", "512", "1024", "2048", "4096"},
		"ubatch-size":      {"64", "128", "256", "512"},
		"cache-ram":        {"512", "1024", "2048", "4096", "8192"},
		"reasoning-budget": {"1000", "2000", "5000", "10000", "15000", "20000", "30000"},
	}[option.ID]; ok {
		return samples
	}
	switch option.Kind {
	case "bool":
		return []string{"on", "off"}
	case "int":
		if strings.TrimSpace(option.DefaultText) != "" && option.DefaultText != "model default" && option.DefaultText != "role default" {
			return []string{option.DefaultText}
		}
	}
	return nil
}

func applicableWizardOptions(runtimeName string, backend string, role string) []wizardCLIOption {
	var options []wizardCLIOption
	for _, option := range wizardOptionCatalog() {
		if option.Runtime != runtimeName {
			continue
		}
		if len(option.Backends) > 0 && !containsString(option.Backends, backend) {
			continue
		}
		if len(option.Roles) > 0 && !containsString(option.Roles, role) {
			continue
		}
		if runtimeName == "llamacpp" && backend == "sycl" {
			option.Description = strings.TrimSpace(option.Description) + " SYCL depends on Intel GPU drivers and oneAPI runtime; shared memory pressure matters, and upstream generally recommends FP16 SYCL builds."
		}
		options = append(options, option)
	}
	return options
}
