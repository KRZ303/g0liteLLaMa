package apidata

import (
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// ── Launch wizard presentation metadata ─────────────────────────────────────
// Pure helpers copied from the server's launch package: option catalog labels
// and samples, profile-key matching, display-command formatting/parsing, and
// backend naming. Planning, argv building, port selection, and discovery stay
// server-owned; these functions never touch the filesystem, network, or
// processes.

var fixedFlags = map[string]bool{
	"serve": true, "-m": true, "--model": true, "--alias": true,
	"--host": true, "--port": true, "-dev": true, "--device": true,
	"--embedding": true, "--pooling": true, "--reranking": true,
	"--list-devices": true,
}

func OptionCatalog() []Option {
	kvEnums := []string{"f32", "f16", "bf16", "q8_0", "q4_0", "q4_1", "iq4_nl", "q5_0", "q5_1"}
	gpu := []string{"gpu", "metal", "vulkan", "cuda", "cuda13", "cuda12", "openvino", "sycl"}
	options := []Option{
		{ID: "host", Runtime: RuntimeLiteRT, Long: "--host", Kind: "string", DefaultText: "127.0.0.1", Description: "Fixed loopback bind host.", Fixed: true},
		{ID: "port", Runtime: RuntimeLiteRT, Long: "--port", Kind: "int", DefaultText: "auto", Description: "Use the validated launch port selection.", Fixed: true},
		{ID: "verbose", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Long: "--verbose", Kind: "bool", DefaultText: "off", Description: "Enable verbose LiteRT-LM server logging."},
		{ID: "max-num-tokens", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "int", DefaultText: "upstream default", Description: "LiteRT-LM context and maximum token count."},
		{ID: "cache", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "enum", DefaultText: "upstream default", Enums: []string{"disk", "memory", "no"}, Description: "LiteRT-LM compiled artifact cache mode."},
		{ID: "cpu-thread-count", Runtime: RuntimeLiteRT, Roles: []string{RoleMain, RoleEmbedding}, Kind: "int", DefaultText: "upstream default", Description: "CPU worker thread count."},
		{ID: "speculative-decoding", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "bool", DefaultText: "upstream default", Description: "LiteRT-LM speculative decoding mode."},
		{ID: "activation-data-type", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "enum", DefaultText: "upstream default", Enums: []string{"fp32", "fp16", "int16", "int8"}, Description: "LiteRT-LM activation data type."},
		{ID: "vision-backend", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "enum", DefaultText: "upstream default", Enums: []string{"cpu", "gpu", "npu"}, Description: "Vision encoder backend."},
		{ID: "audio-backend", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "enum", DefaultText: "upstream default", Enums: []string{"cpu", "gpu", "npu"}, Description: "Audio encoder backend."},
		{ID: "thinking", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "bool", DefaultText: "upstream default", Description: "Default thinking mode."},
		{ID: "thinking-budget", Runtime: RuntimeLiteRT, Roles: []string{RoleMain}, Kind: "int", DefaultText: "upstream default", Description: "Default thinking token budget."},
		{ID: "ctx-size", Runtime: RuntimeLlamaCPP, Short: "-c", Long: "--ctx-size", Kind: "int", DefaultText: "model default", Description: "Context size. Lower values reduce KV cache memory."},
		{ID: "cache-type-k", Runtime: RuntimeLlamaCPP, Short: "-ctk", Long: "--cache-type-k", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "KV cache K quantization type."},
		{ID: "cache-type-v", Runtime: RuntimeLlamaCPP, Short: "-ctv", Long: "--cache-type-v", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "KV cache V quantization type."},
		{ID: "flash-attn", Runtime: RuntimeLlamaCPP, Short: "-fa", Long: "--flash-attn", Kind: "enum", DefaultText: "auto", Enums: []string{"on", "off", "auto"}, Description: "Flash Attention mode."},
		{ID: "gpu-layers", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-ngl", Long: "--gpu-layers", Kind: "string", DefaultText: "auto", Description: "Layers to offload. Use integer, auto, or all."},
		{ID: "fit", Runtime: RuntimeLlamaCPP, Short: "-fit", Long: "--fit", Kind: "enum", DefaultText: "on", Enums: []string{"on", "off"}, Description: "Memory fitting mode."},
		{ID: "fit-target", Runtime: RuntimeLlamaCPP, Short: "-fitt", Long: "--fit-target", Kind: "int", DefaultText: "1024", Description: "Per-device MiB margin for memory fitting."},
		{ID: "fit-ctx", Runtime: RuntimeLlamaCPP, Short: "-fitc", Long: "--fit-ctx", Kind: "int", DefaultText: "4096", Description: "Minimum context size fit may use."},
		{ID: "batch-size", Runtime: RuntimeLlamaCPP, Short: "-b", Long: "--batch-size", Kind: "int", DefaultText: "2048", Description: "Logical batch size."},
		{ID: "ubatch-size", Runtime: RuntimeLlamaCPP, Short: "-ub", Long: "--ubatch-size", Kind: "int", DefaultText: "512", Description: "Physical batch size."},
		{ID: "parallel", Runtime: RuntimeLlamaCPP, Short: "-np", Long: "--parallel", Kind: "int", DefaultText: "-1", Description: "Server slots."},
		{ID: "kv-offload", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-kvo", Long: "--kv-offload", Kind: "bool", DefaultText: "on", Description: "KV cache offload."},
		{ID: "no-kv-offload", Runtime: RuntimeLlamaCPP, Backends: gpu, Long: "--no-kv-offload", Kind: "bool", DefaultText: "off", Description: "Keep KV cache off device when GPU memory is tight."},
		{ID: "no-mmap", Runtime: RuntimeLlamaCPP, Long: "--no-mmap", Kind: "bool", DefaultText: "off", Description: "Disable memory-mapped model loading."},
		{ID: "mlock", Runtime: RuntimeLlamaCPP, Long: "--mlock", Kind: "bool", DefaultText: "off", Description: "Keep model in RAM instead of swap or compression."},
		{ID: "cache-ram", Runtime: RuntimeLlamaCPP, Short: "-cram", Long: "--cache-ram", Kind: "int", DefaultText: "8192", Description: "Prompt cache RAM MiB."},
		{ID: "cache-prompt", Runtime: RuntimeLlamaCPP, Long: "--cache-prompt", Kind: "bool", DefaultText: "on", Description: "Prompt caching."},
		{ID: "cache-reuse", Runtime: RuntimeLlamaCPP, Long: "--cache-reuse", Kind: "int", DefaultText: "0", Description: "KV shifting reuse chunk size."},
		{ID: "device", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-dev", Long: "--device", Kind: "string", DefaultText: "selected device", Description: "Use the validated device selection.", Fixed: true},
		{ID: "list-devices", Runtime: RuntimeLlamaCPP, Backends: gpu, Long: "--list-devices", Kind: "bool", DefaultText: "off", Description: "Discovery-only command; unavailable in launch plans.", Fixed: true},
		{ID: "main-gpu", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-mg", Long: "--main-gpu", Kind: "int", DefaultText: "0", Description: "Primary GPU index."},
		{ID: "split-mode", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-sm", Long: "--split-mode", Kind: "enum", DefaultText: "layer", Enums: []string{"none", "layer", "row", "tensor"}, Description: "Multi-GPU split mode."},
		{ID: "tensor-split", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-ts", Long: "--tensor-split", Kind: "string", DefaultText: "none", Description: "Comma-separated split proportions."},
		{ID: "no-host", Runtime: RuntimeLlamaCPP, Backends: gpu, Long: "--no-host", Kind: "bool", DefaultText: "off", Description: "Bypass host buffer."},
		{ID: "op-offload", Runtime: RuntimeLlamaCPP, Backends: gpu, Long: "--op-offload", Kind: "bool", DefaultText: "on", Description: "Host operation offload."},
		{ID: "no-op-offload", Runtime: RuntimeLlamaCPP, Backends: gpu, Long: "--no-op-offload", Kind: "bool", DefaultText: "off", Description: "Disable host operation offload."},
		{ID: "cpu-moe", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-cmoe", Long: "--cpu-moe", Kind: "bool", DefaultText: "off", Description: "Keep all MoE weights on CPU."},
		{ID: "n-cpu-moe", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-ncmoe", Long: "--n-cpu-moe", Kind: "int", DefaultText: "0", Description: "Keep first N MoE layers on CPU."},
		{ID: "spec-type", Runtime: RuntimeLlamaCPP, Long: "--spec-type", Kind: "enum", DefaultText: "none", Enums: []string{"none", "draft-simple", "draft-mtp", "ngram-cache", "ngram-simple", "ngram-map-k", "ngram-map-k4v", "ngram-mod"}, Description: "Speculative decoding type."},
		{ID: "spec-default", Runtime: RuntimeLlamaCPP, Long: "--spec-default", Kind: "bool", DefaultText: "off", Description: "Use default speculative decoding config."},
		{ID: "spec-draft-n-max", Runtime: RuntimeLlamaCPP, Long: "--spec-draft-n-max", Kind: "int", DefaultText: "3", Description: "Max draft tokens."},
		{ID: "spec-draft-n-min", Runtime: RuntimeLlamaCPP, Long: "--spec-draft-n-min", Kind: "int", DefaultText: "0", Description: "Minimum draft tokens."},
		{ID: "model-draft", Runtime: RuntimeLlamaCPP, Short: "-md", Long: "--model-draft", Kind: "string", DefaultText: "none", Description: "Local draft model path."},
		{ID: "spec-draft-hf", Runtime: RuntimeLlamaCPP, Long: "--spec-draft-hf", Kind: "string", DefaultText: "none", Description: "Hugging Face draft model repo."},
		{ID: "gpu-layers-draft", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-ngld", Long: "--gpu-layers-draft", Kind: "string", DefaultText: "auto", Description: "Draft model GPU layers."},
		{ID: "device-draft", Runtime: RuntimeLlamaCPP, Backends: gpu, Short: "-devd", Long: "--device-draft", Kind: "string", DefaultText: "all", Description: "Draft model offload devices."},
		{ID: "cache-type-k-draft", Runtime: RuntimeLlamaCPP, Short: "-ctkd", Long: "--cache-type-k-draft", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "Draft K cache type."},
		{ID: "cache-type-v-draft", Runtime: RuntimeLlamaCPP, Short: "-ctvd", Long: "--cache-type-v-draft", Kind: "enum", DefaultText: "f16", Enums: kvEnums, Description: "Draft V cache type."},
		{ID: "spec-ngram-mod-n-match", Runtime: RuntimeLlamaCPP, Long: "--spec-ngram-mod-n-match", Kind: "int", DefaultText: "24", Description: "ngram-mod lookup length."},
		{ID: "spec-ngram-mod-n-min", Runtime: RuntimeLlamaCPP, Long: "--spec-ngram-mod-n-min", Kind: "int", DefaultText: "48", Description: "ngram-mod minimum tokens."},
		{ID: "spec-ngram-mod-n-max", Runtime: RuntimeLlamaCPP, Long: "--spec-ngram-mod-n-max", Kind: "int", DefaultText: "64", Description: "ngram-mod maximum tokens."},
		{ID: "embedding", Runtime: RuntimeLlamaCPP, Roles: []string{RoleEmbedding, RoleReranking}, Long: "--embedding", Kind: "bool", DefaultText: "role default", Description: "Role-owned embedding mode.", Fixed: true},
		{ID: "pooling", Runtime: RuntimeLlamaCPP, Roles: []string{RoleEmbedding, RoleReranking}, Long: "--pooling", Kind: "enum", DefaultText: "role default", Enums: []string{"none", "mean", "cls", "last", "rank"}, Description: "Role-owned embedding pooling mode.", Fixed: true},
		{ID: "reranking", Runtime: RuntimeLlamaCPP, Roles: []string{RoleReranking}, Long: "--reranking", Kind: "bool", DefaultText: "role default", Description: "Role-owned reranking endpoint.", Fixed: true},
		{ID: "embd-normalize", Runtime: RuntimeLlamaCPP, Long: "--embd-normalize", Kind: "int", DefaultText: "2", Description: "Embedding normalization mode."},
		{ID: "reasoning", Runtime: RuntimeLlamaCPP, Short: "-rea", Long: "--reasoning", Kind: "enum", DefaultText: "auto", Enums: []string{"on", "off", "auto"}, Description: "Reasoning mode."},
		{ID: "reasoning-budget", Runtime: RuntimeLlamaCPP, Long: "--reasoning-budget", Kind: "int", DefaultText: "-1", Description: "Thinking token budget."},
		{ID: "timeout", Runtime: RuntimeLlamaCPP, Short: "-to", Long: "--timeout", Kind: "int", DefaultText: "3600", Description: "Server read/write timeout seconds."},
	}
	return cloneOptions(options)
}

func ApplicableOptions(runtimeName, backend, role string) []Option {
	return ApplicableOptionsFrom(OptionCatalog(), runtimeName, backend, role)
}

func ApplicableOptionsFrom(options []Option, runtimeName, backend, role string) []Option {
	var out []Option
	for _, option := range options {
		if option.Runtime != runtimeName || len(option.Backends) > 0 && !contains(option.Backends, backend) || len(option.Roles) > 0 && !contains(option.Roles, role) {
			continue
		}
		if runtimeName == RuntimeLlamaCPP && backend == "sycl" {
			option.Description += " SYCL depends on Intel GPU drivers and oneAPI runtime; shared memory pressure matters, and upstream generally recommends FP16 SYCL builds."
		}
		out = append(out, option)
	}
	return out
}

func EditableOptions(runtimeName, backend, role string) []Option {
	return EditableOptionsFrom(OptionCatalog(), runtimeName, backend, role)
}

func EditableOptionsFrom(options []Option, runtimeName, backend, role string) []Option {
	var out []Option
	for _, option := range ApplicableOptionsFrom(options, runtimeName, backend, role) {
		if !option.Fixed {
			out = append(out, option)
		}
	}
	return out
}

func OptionByID(id string) (Option, bool) {
	for _, option := range OptionCatalog() {
		if option.ID == id {
			return option, true
		}
	}
	return Option{}, false
}

func OptionForFlag(options []Option, flag string) (Option, bool) {
	for _, option := range options {
		if flag == option.Short || flag == option.Long {
			return option, true
		}
	}
	return Option{}, false
}

func OptionLabel(option Option) string {
	if option.Short != "" {
		return option.Short
	}
	return option.Long
}

func CustomOption(flag string) Option {
	id := strings.TrimLeft(strings.TrimSpace(flag), "-")
	if id == "" {
		return Option{}
	}
	option := Option{ID: id, Kind: "string", DefaultText: "legacy custom argument", Description: "Legacy argument outside the validated option catalog."}
	if strings.HasPrefix(flag, "--") {
		option.Long = flag
	} else {
		option.Short = flag
	}
	return option
}

func OptionSamples(option Option) []string {
	if len(option.Enums) > 0 {
		return append([]string(nil), option.Enums...)
	}
	if values, ok := map[string][]string{
		"ctx-size": {"10000", "15000", "20000", "30000", "50000"}, "fit-target": {"256", "512", "1024", "2048", "4096", "8192"},
		"fit-ctx": {"5000", "10000", "15000", "20000", "30000"}, "batch-size": {"256", "512", "1024", "2048", "4096"},
		"ubatch-size": {"64", "128", "256", "512"}, "cache-ram": {"512", "1024", "2048", "4096", "8192"},
		"reasoning-budget": {"1000", "2000", "5000", "10000", "15000", "20000", "30000"},
	}[option.ID]; ok {
		return append([]string(nil), values...)
	}
	if option.Kind == "bool" {
		return []string{"on", "off"}
	}
	if option.Kind == "int" && option.DefaultText != "" && option.DefaultText != "model default" && option.DefaultText != "role default" {
		return []string{option.DefaultText}
	}
	return nil
}

func ValidateOptions(selection Selection) error {
	applicable := ApplicableOptions(selection.Runtime, selection.Backend, selection.Role)
	byID := make(map[string]Option, len(applicable))
	for _, option := range applicable {
		byID[option.ID] = option
	}
	for id, value := range selection.OptionOverrides {
		option, ok := byID[id]
		if !ok {
			return fmt.Errorf("advanced option %q is not valid for %s/%s/%s", id, selection.Runtime, selection.Backend, selection.Role)
		}
		if fixedFlags[option.Short] || fixedFlags[option.Long] {
			return fmt.Errorf("advanced option %q is fixed by the launch plan", id)
		}
		if err := validateOptionValue(option, value); err != nil {
			return err
		}
	}
	for _, id := range selection.RemovedDefaults {
		option, ok := byID[id]
		if !ok {
			if catalogOption, exists := OptionByID(id); exists && catalogOption.Fixed {
				return fmt.Errorf("default option %q is fixed by the launch plan", id)
			}
			return fmt.Errorf("default option %q is not valid for %s/%s/%s", id, selection.Runtime, selection.Backend, selection.Role)
		}
		if option.Fixed {
			return fmt.Errorf("default option %q is fixed by the launch plan", id)
		}
	}
	for index := 0; index < len(selection.CustomArgs); index++ {
		flag, inlineValue, hasInlineValue := splitOptionArgument(selection.CustomArgs[index])
		if fixedFlags[flag] {
			return fmt.Errorf("advanced argument %q is fixed by the launch plan", flag)
		}
		option, ok := OptionForFlag(applicable, flag)
		if !ok {
			return fmt.Errorf("advanced argument %q is not in the runtime option catalog", flag)
		}
		if option.Kind != "bool" && !hasInlineValue {
			if index+1 >= len(selection.CustomArgs) {
				return fmt.Errorf("advanced argument %q requires a value", flag)
			}
			index++
			inlineValue = selection.CustomArgs[index]
		}
		if option.Kind != "bool" || hasInlineValue {
			if err := validateOptionValue(option, inlineValue); err != nil {
				return err
			}
		}
	}
	return nil
}

func ParseCommandArgs(args []string, selection Selection) (Selection, error) {
	selection = NormalizeSelection(selection)
	selection.OptionOverrides = map[string]string{}
	selection.CustomArgs = nil
	applicable := ApplicableOptions(selection.Runtime, selection.Backend, selection.Role)
	for index := 0; index < len(args); index++ {
		arg, inlineValue, hasInlineValue := splitOptionArgument(args[index])
		if index == 0 && !strings.HasPrefix(arg, "-") || arg == "serve" {
			continue
		}
		if fixedFlags[arg] {
			if hasInlineValue {
				return selection, fmt.Errorf("advanced argument %q is fixed by the launch plan", arg)
			}
			if fixedFlagHasValue(arg) && index+1 < len(args) {
				index++
			}
			continue
		}
		option, ok := OptionForFlag(applicable, arg)
		if !ok {
			return selection, fmt.Errorf("advanced argument %q is not in the runtime option catalog", arg)
		}
		value := inlineValue
		if option.Kind != "bool" && !hasInlineValue {
			if index+1 >= len(args) {
				return selection, fmt.Errorf("advanced argument %q requires a value", arg)
			}
			index++
			value = args[index]
		}
		if option.Kind != "bool" || hasInlineValue {
			if err := validateOptionValue(option, value); err != nil {
				return selection, err
			}
		}
		selection.OptionOverrides[option.ID] = value
	}
	selection.RemovedDefaults = RemovedDefaults(args, selection.Backend, selection.Role, selection.Device != "")
	if err := ValidateOptions(selection); err != nil {
		return selection, err
	}
	return selection, nil
}

func RemovedDefaults(args []string, backend, role string, hasDevice bool) []string {
	var removed []string
	if UsesGPUBackend(backend) && !contains(args, "--n-gpu-layers") && !contains(args, "--gpu-layers") && !contains(args, "-ngl") {
		removed = append(removed, "gpu-layers")
	}
	if hasDevice && !contains(args, "--device") && !contains(args, "-dev") {
		removed = append(removed, "device")
	}
	if role == RoleEmbedding && !contains(args, "--embedding") {
		removed = append(removed, "embedding")
	}
	if role == RoleReranking {
		for _, pair := range []struct{ id, flag string }{{"embedding", "--embedding"}, {"pooling", "--pooling"}, {"reranking", "--reranking"}} {
			if !contains(args, pair.flag) {
				removed = append(removed, pair.id)
			}
		}
	}
	return removed
}

func appendOptionOverrides(args []string, selection Selection) []string {
	for _, option := range ApplicableOptions(selection.Runtime, selection.Backend, selection.Role) {
		value, ok := selection.OptionOverrides[option.ID]
		if !ok || fixedFlags[option.Short] || fixedFlags[option.Long] {
			continue
		}
		flag := OptionLabel(option)
		args = removeFlag(args, option.Short, option.Long, option.Kind != "bool")
		if option.Kind == "bool" {
			if boolEnabled(value) {
				args = append(args, flag)
			}
			continue
		}
		args = append(args, flag, strings.TrimSpace(value))
	}
	return args
}

func validateOptionValue(option Option, value string) error {
	value = strings.TrimSpace(value)
	switch option.Kind {
	case "bool":
		if value != "" && !contains([]string{"on", "off", "true", "false", "1", "0"}, strings.ToLower(value)) {
			return fmt.Errorf("advanced option %q requires a boolean value", option.ID)
		}
	case "int":
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("advanced option %q requires an integer value", option.ID)
		}
	case "enum":
		if !contains(option.Enums, value) {
			return fmt.Errorf("advanced option %q must be one of %s", option.ID, strings.Join(option.Enums, ", "))
		}
	case "string":
		if value == "" {
			return fmt.Errorf("advanced option %q requires a value", option.ID)
		}
	default:
		return fmt.Errorf("advanced option %q has unsupported kind %q", option.ID, option.Kind)
	}
	return nil
}

func fixedFlagHasValue(flag string) bool {
	switch flag {
	case "-m", "--model", "--alias", "--host", "--port", "-dev", "--device", "--pooling":
		return true
	default:
		return false
	}
}

func splitOptionArgument(arg string) (flag string, value string, hasValue bool) {
	if strings.HasPrefix(arg, "--") {
		if flag, value, ok := strings.Cut(arg, "="); ok {
			return flag, value, true
		}
	}
	return arg, "", false
}

func boolEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off", "false", "0":
		return false
	default:
		return true
	}
}

func removeFlag(args []string, shortFlag, longFlag string, hasValue bool) []string {
	out := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		if args[index] == shortFlag || args[index] == longFlag {
			if hasValue && index+1 < len(args) {
				index++
			}
			continue
		}
		out = append(out, args[index])
	}
	return out
}

func cloneOptions(options []Option) []Option {
	out := make([]Option, len(options))
	for i, option := range options {
		out[i] = option
		out[i].Backends = append([]string(nil), option.Backends...)
		out[i].Roles = append([]string(nil), option.Roles...)
		out[i].Enums = append([]string(nil), option.Enums...)
	}
	return out
}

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
			return NormalizeProfile(profiles[index]), true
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
		out[index] = NormalizeProfile(profile)
	}
	return out
}

func ValidRole(role string) bool {
	return role == RoleMain || role == RoleEmbedding || role == RoleReranking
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

func RuntimeBackend(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "cuda-13") || strings.Contains(lower, "cuda13") || strings.Contains(lower, "cuda-13."):
		return "cuda13"
	case strings.Contains(lower, "cuda-12") || strings.Contains(lower, "cuda12") || strings.Contains(lower, "cuda-12."):
		return "cuda12"
	case strings.Contains(lower, "macos"):
		return "metal"
	case strings.Contains(lower, "openvino"):
		return "openvino"
	case strings.Contains(lower, "sycl"):
		return "sycl"
	case strings.Contains(lower, "vulkan"):
		return "vulkan"
	case strings.Contains(lower, "hip"), strings.Contains(lower, "radeon"), strings.Contains(lower, "opencl"):
		return "gpu"
	default:
		return "cpu"
	}
}

func RuntimeBackendFamily(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "cuda"):
		return "cuda"
	case strings.Contains(lower, "vulkan"):
		return "vulkan"
	case strings.Contains(lower, "openvino"):
		return "openvino"
	case strings.Contains(lower, "sycl"):
		return "sycl"
	case strings.Contains(lower, "hip"), strings.Contains(lower, "radeon"), strings.Contains(lower, "opencl"):
		return "gpu"
	case strings.Contains(lower, "macos"):
		return "metal"
	default:
		return "cpu"
	}
}

func BackendReadinessState(report BackendReadinessReport, runtimeName, backend string, variants []RuntimeVariant) string {
	if runtimeName == RuntimeLlamaCPP {
		for _, variant := range variants {
			if variant.Backend == backend && len(variant.Devices) > 0 {
				return BackendStateAvailable
			}
		}
	}
	for _, record := range report.Backends {
		if record.Runtime == runtimeName && record.Backend == backend {
			return record.State
		}
	}
	if runtimeName == RuntimeLlamaCPP && strings.HasPrefix(backend, "cuda") {
		for _, record := range report.Backends {
			if record.Runtime == runtimeName && record.Backend == "cuda" && cudaReadinessMatches(record, backend) {
				return record.State
			}
		}
	}
	return ""
}

func cudaReadinessMatches(record BackendReadinessRecord, backend string) bool {
	major := strings.TrimPrefix(backend, "cuda")
	if major == "" || major == backend {
		return false
	}
	return record.Metadata["cudaToolkitMajor"] == major || record.Metadata["cudaDriverSupportedMajor"] == major
}

func UsesGPUBackend(backend string) bool {
	switch backend {
	case "gpu", "metal", "vulkan", "cuda", "cuda13", "cuda12", "openvino", "sycl":
		return true
	default:
		return false
	}
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func contains(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func DisplayCommand(args []string) string {
	return DisplayCommandFor(runtime.GOOS, args)
}

func DisplayCommandFor(goos string, args []string) string {
	if len(args) == 0 {
		return ""
	}
	quoted := make([]string, len(args))
	for index, arg := range args {
		if goos == "windows" {
			quoted[index] = quoteWindows(arg)
		} else {
			quoted[index] = quotePOSIX(arg)
		}
	}
	display := strings.Join(quoted, " ")
	if goos == "windows" {
		return "& " + display
	}
	return display
}

func ParseDisplayCommand(line string) ([]string, error) {
	return ParseDisplayCommandFor(runtime.GOOS, line)
}

func ParseDisplayCommandFor(goos, line string) ([]string, error) {
	var args []string
	var value strings.Builder
	inSingle, hasToken := false, false
	flush := func() {
		if hasToken {
			args = append(args, value.String())
			value.Reset()
			hasToken = false
		}
	}
	for index := 0; index < len(line); index++ {
		char := line[index]
		if inSingle {
			if char != '\'' {
				value.WriteByte(char)
				continue
			}
			if goos == "windows" && index+1 < len(line) && line[index+1] == '\'' {
				value.WriteByte('\'')
				index++
				continue
			}
			inSingle = false
			continue
		}
		switch {
		case char == '\'':
			inSingle, hasToken = true, true
		case goos != "windows" && char == '\\':
			if index+1 >= len(line) {
				return nil, errors.New("trailing command escape")
			}
			index++
			value.WriteByte(line[index])
			hasToken = true
		case char == ' ' || char == '\t' || char == '\n' || char == '\r':
			flush()
		default:
			value.WriteByte(char)
			hasToken = true
		}
	}
	if inSingle {
		return nil, errors.New("unterminated command quote")
	}
	flush()
	if goos == "windows" && len(args) > 0 && args[0] == "&" {
		args = args[1:]
	}
	return args, nil
}

func quotePOSIX(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\n\r'\"\\$`!&|;<>*?()[]{}") {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
}

func quoteWindows(arg string) string {
	// Display commands target PowerShell; single-quoted strings preserve quotes
	// and trailing backslashes, and embedded apostrophes are doubled.
	return "'" + strings.ReplaceAll(arg, "'", "''") + "'"
}

func DefaultPort(role string) int {
	switch role {
	case RoleEmbedding:
		return 9483
	case RoleReranking:
		return 9484
	default:
		return 9482
	}
}

// CompatibleModels filters catalog entries to present models matching the
// runtime and role.
func CompatibleModels(entries []CatalogEntry, runtimeName, role string) []CatalogEntry {
	var out []CatalogEntry
	for _, entry := range entries {
		if entry.State == StatePresent && entry.Runtime == runtimeName && entry.Role == role {
			out = append(out, entry)
		}
	}
	return out
}

// ApplicationHome describes the effective application home paths shown on the
// Setup page. Values come from the host-configuration route.
type ApplicationHome struct {
	Path         string
	Source       string
	ConfigPath   string
	DefaultPath  string
	AppPath      string
	AdjacentPath string
	ModelPath    string
	ModelSource  string
}
