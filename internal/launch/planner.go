package launch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

var (
	ErrPlanNotFound         = errors.New("launch plan not found")
	ErrPlanExpired          = errors.New("launch plan expired")
	ErrPlanStale            = errors.New("launch plan is stale; request a new plan")
	ErrPlanInUse            = errors.New("launch plan is already being consumed")
	ErrInvalid              = errors.New("invalid launch selection")
	ErrLiteRTNPUUnavailable = validationError{err: errors.New("LiteRT NPU is unavailable")}
)

type validationError struct{ err error }

func (e validationError) Error() string { return e.err.Error() }
func (e validationError) Unwrap() error { return ErrInvalid }

func invalid(err error) error {
	if err == nil || errors.Is(err, ErrInvalid) {
		return err
	}
	return validationError{err: err}
}

type storedPlan struct {
	plan      Plan
	input     PlanInput
	consuming bool
}

type Service struct {
	config Config
	now    func() time.Time
	ttl    time.Duration

	mu    sync.Mutex
	plans map[string]*storedPlan

	discoveryMu sync.Mutex
	variants    []RuntimeVariant
	variantRoot string
	variantStat fileStat
	hardware    hardware.Inventory
	hardwareSet bool
}

type fileStat struct {
	exists  bool
	modTime time.Time
	mode    os.FileMode
}

func NewService(config Config) *Service {
	now := config.Now
	if now == nil {
		now = time.Now
	}
	ttl := config.PlanTTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if config.PortBusy == nil {
		config.PortBusy = PortIsBusy
	}
	return &Service{
		config: config, now: now, ttl: ttl,
		plans: map[string]*storedPlan{},
	}
}

func (s *Service) Discover(ctx context.Context) (Discovery, error) {
	candidates, err := s.runtimeCandidates(ctx)
	if err != nil {
		return Discovery{}, fmt.Errorf("list installed runtimes: %w", err)
	}
	status, err := runtimeconfig.Load(ResolveBackendConfigPath(s.config.BackendConfigPath))
	if err != nil {
		return Discovery{}, fmt.Errorf("load backend readiness: %w", err)
	}
	inv, err := s.hardwareInventory(ctx)
	if err != nil {
		return Discovery{}, fmt.Errorf("collect hardware inventory: %w", err)
	}
	profiles := []Profile(nil)
	if s.config.Profiles != nil {
		profiles = s.config.Profiles()
	}
	defaultProfile := Profile{}
	if s.config.DefaultProfile != nil {
		defaultProfile = s.config.DefaultProfile()
	} else if len(profiles) > 0 {
		defaultProfile = profiles[len(profiles)-1]
	}
	variants := s.cachedVariants()
	if variants == nil {
		variants = []RuntimeVariant{}
	}
	return DiscoverWith(DiscoveryInput{
		RuntimeCandidates: candidates,
		LiteRTExecutable:  s.liteRTExecutable(),
		LlamaRuntimeRoot:  s.config.LlamaRuntimeRoot,
		Variants:          variants,
		BackendStatus:     status,
		BackendReadiness:  backendreadiness.Evaluate(inv, status),
		Models:            s.models(),
		Profiles:          profiles,
		DefaultProfile:    defaultProfile,
	}), nil
}

func (s *Service) Plan(ctx context.Context, selection Selection) (Plan, error) {
	input, err := s.currentPlanInput(ctx, selection)
	if err != nil {
		return Plan{}, err
	}
	input.PortBusy = s.config.PortBusy
	plan, err := s.PlanWith(input)
	if err != nil {
		return Plan{}, err
	}
	if plan.ID != "" {
		if err := validateArtifacts(plan); err != nil {
			s.discard(plan.ID)
			return Plan{}, invalid(err)
		}
	}
	return plan, nil
}

func (s *Service) PlanWith(input PlanInput) (Plan, error) {
	input = clonePlanInput(input)
	plan, err := BuildPlan(input)
	if err != nil {
		return Plan{}, invalid(err)
	}
	if len(plan.Blockers) > 0 {
		return plan, nil
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	id, err := randomPlanID()
	if err != nil {
		return Plan{}, err
	}
	plan.ID = id
	plan.ExpiresAt = now.Add(s.ttl)
	s.plans[id] = &storedPlan{plan: clonePlan(plan), input: input}
	return clonePlan(plan), nil
}

// Consume returns the exact cached plan after fresh environment revalidation.
// The renderer submits only the opaque ID; it cannot alter the executable plan.
func (s *Service) Consume(ctx context.Context, id string) (Plan, error) {
	stored, err := s.beginConsume(id)
	if err != nil {
		return Plan{}, err
	}
	input, err := s.currentPlanInput(ctx, stored.input.Selection)
	if err != nil {
		s.finishConsume(id, false)
		return Plan{}, err
	}
	input.PortBusy = s.config.PortBusy
	return s.consumeValidated(id, stored, input, true)
}

// ConsumeWith consumes a plan against an explicit launch input.
func (s *Service) ConsumeWith(id string, current PlanInput) (Plan, error) {
	stored, err := s.beginConsume(id)
	if err != nil {
		return Plan{}, err
	}
	return s.consumeValidated(id, stored, clonePlanInput(current), false)
}

func (s *Service) consumeValidated(id string, stored storedPlan, current PlanInput, strictArtifacts bool) (Plan, error) {
	fresh, err := BuildPlan(current)
	if err != nil || len(fresh.Blockers) > 0 || !sameExecutablePlan(stored.plan, fresh) {
		s.finishConsume(id, false)
		return Plan{}, ErrPlanStale
	}
	if strictArtifacts {
		if err := validateArtifacts(fresh); err != nil {
			s.finishConsume(id, false)
			return Plan{}, fmt.Errorf("%w: %v", ErrPlanStale, err)
		}
	}
	s.finishConsume(id, true)
	return clonePlan(stored.plan), nil
}

func (s *Service) Profiles() []Profile {
	if s.config.Profiles == nil {
		return nil
	}
	return CloneProfiles(s.config.Profiles())
}

func (s *Service) SaveProfile(profile Profile) error {
	return s.SaveProfileContext(context.Background(), profile)
}

func (s *Service) SaveProfileContext(ctx context.Context, profile Profile) error {
	_, err := s.SaveProfileCanonicalContext(ctx, profile)
	return err
}

func (s *Service) SaveProfileCanonicalContext(ctx context.Context, profile Profile) (Profile, error) {
	if s.config.SaveProfile == nil {
		return Profile{}, errors.New("launch profile storage is not configured")
	}
	profile = NormalizeProfile(profile)
	if _, err := NormalizeProfileKey(KeyForProfile(profile)); err != nil {
		return Profile{}, invalid(err)
	}
	selection := SelectionFromProfile(profile)
	input, err := s.currentPlanInput(ctx, selection)
	if err != nil {
		return Profile{}, err
	}
	if err := validateProfile(input, selection); err != nil {
		return Profile{}, invalid(err)
	}
	profile = canonicalProfile(input, selection)
	if err := s.config.SaveProfile(profile); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

func (s *Service) ResetProfile(key ProfileKey) error {
	return s.ResetProfileContext(context.Background(), key)
}

func (s *Service) ResetProfileContext(ctx context.Context, key ProfileKey) error {
	if s.config.ResetProfile == nil {
		return errors.New("launch profile storage is not configured")
	}
	normalized, err := NormalizeProfileKey(key)
	if err != nil {
		return invalid(err)
	}
	selection := NormalizeSelection(Selection{Runtime: normalized.Runtime, Backend: normalized.Backend, Device: normalized.Device, Role: normalized.Role})
	input, err := s.currentPlanInput(ctx, selection)
	if err != nil {
		return err
	}
	if err := validateRuntimeSelection(input, selection); err != nil {
		return invalid(err)
	}
	if selection.Runtime == RuntimeLlamaCPP && UsesGPUBackend(selection.Backend) && selection.Device == "" {
		return invalid(errors.New("device is required for a GPU profile key"))
	}
	return s.config.ResetProfile(normalized)
}

func canonicalProfile(input PlanInput, selection Selection) Profile {
	selection = NormalizeSelection(selection)
	if selection.Runtime != RuntimeLlamaCPP || !UsesGPUBackend(selection.Backend) {
		return ProfileFromSelection(selection)
	}
	variant, ok := SelectExactVariant(input.Variants, selection.Backend, selection.Variant)
	if !ok {
		return ProfileFromSelection(selection)
	}
	device, ok := selectDevice(variant.Devices, selection.Device)
	if ok {
		selection.Device = firstNonEmpty(device.Target, device.ID)
	}
	return ProfileFromSelection(selection)
}

func BuildPlan(input PlanInput) (Plan, error) {
	selection := NormalizeSelection(input.Selection)
	if err := validateRuntimeSelection(input, selection); err != nil {
		return Plan{}, err
	}
	if err := ValidateOptions(selection); err != nil {
		return Plan{}, err
	}
	entry, err := selectModel(input.Models, selection)
	if err != nil {
		return Plan{}, err
	}
	executable := strings.TrimSpace(input.LiteRTExecutable)
	backend := selection.Backend
	deviceID := ""
	deviceTarget := ""
	if selection.Runtime == RuntimeLlamaCPP {
		var variant RuntimeVariant
		var ok bool
		if selection.Variant != "" {
			variant, ok = SelectExactVariant(input.Variants, selection.Backend, selection.Variant)
		} else {
			variant, ok = SelectVariant(input.Variants, selection.Backend, "")
		}
		if !ok {
			if selection.Variant != "" {
				return Plan{}, fmt.Errorf("llama.cpp runtime variant %q is not installed for backend %q", selection.Variant, selection.Backend)
			}
			return Plan{}, fmt.Errorf("no installed llama.cpp runtime variant supports backend %q", selection.Backend)
		}
		executable = strings.TrimSpace(variant.Executable)
		backend = firstNonEmpty(variant.Backend, RuntimeBackend(variant.Name))
		if UsesGPUBackend(backend) {
			device, ok := selectDevice(variant.Devices, selection.Device)
			if !ok {
				if variant.DeviceError != "" {
					return Plan{}, errors.New(variant.DeviceError)
				}
				return Plan{}, fmt.Errorf("no verified %s device is available", backend)
			}
			deviceID = device.ID
			deviceTarget = firstNonEmpty(device.Target, device.ID)
		}
	}
	if executable == "" {
		return Plan{}, fmt.Errorf("no installed %s executable is available", selection.Runtime)
	}

	requestedPort := selection.Port
	if requestedPort == 0 {
		requestedPort = DefaultPort(selection.Role)
	}
	auto := selection.PortAuto || selection.Port == 0
	port, blockedPort, portErr := SelectPort("127.0.0.1", requestedPort, auto, input.ExistingRunners, input.BusyPorts, input.PortBusy)
	if portErr != nil {
		return Plan{RequestedPort: requestedPort, BlockedPort: blockedPort, Blockers: []string{portErr.Error()}}, nil
	}
	id := NextRunnerID(selection.Runtime, selection.Role, input.ExistingRunners)
	spec := control.RunnerSpec{
		ID: id, Runtime: selection.Runtime, Role: selection.Role, Backend: backend,
		Device: deviceTarget, Executable: executable, ModelPath: entry.TargetPath,
		ModelID: entry.ID, Host: "127.0.0.1", Port: port, Launch: true,
		Upstream: "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
	}
	if selection.Runtime == RuntimeLiteRT && (selection.Role == RoleMain || litert.IsNativeEmbeddingModel(entry.TargetPath)) {
		settings, err := buildLiteRTSettings(selection, liteRTRunnerConfigPath(input.RunnerRuntimeDir, id))
		if err != nil {
			return Plan{}, err
		}
		if selection.Role == RoleEmbedding {
			settings.VisionBackend, settings.AudioBackend = "cpu", "cpu"
			if selection.Backend == "gpu" {
				visionOverride, audioOverride := selection.OptionOverrides["vision-on-cpu"], selection.OptionOverrides["audio-on-cpu"]
				if slices.Contains(entry.InputModalities, "image") && (visionOverride == "" || !boolEnabled(visionOverride)) {
					settings.VisionBackend = "gpu"
				}
				if slices.Contains(entry.InputModalities, "audio") && (audioOverride == "" || !boolEnabled(audioOverride)) {
					settings.AudioBackend = "gpu"
				}
			}
			settings.UpstreamDefaults = removeString(removeString(settings.UpstreamDefaults, "visionBackend"), "audioBackend")
		}
		spec.LiteRT = &settings
	}
	if value, ok := selection.OptionOverrides["verbose"]; ok {
		spec.Verbose = boolEnabled(value)
	}
	argv := BuildArgv(spec, selection, deviceID)
	if selection.Runtime == RuntimeLlamaCPP && entry.ID == "embeddinggemma2-gguf" {
		const projector = "mmproj-embeddinggemma-2-Q8_0.gguf"
		if len(entry.Companions) != 1 || entry.Companions[0].Filename != projector || entry.Companions[0].TargetPath != filepath.Join(filepath.Dir(entry.TargetPath), projector) {
			return Plan{}, fmt.Errorf("EmbeddingGemma 2 model %q has no valid projector", entry.ID)
		}
		argv = append(argv, "--mmproj", entry.Companions[0].TargetPath, "--video-fps", "1")
		if selection.Backend == "cpu" {
			argv = append(argv, "--n-gpu-layers", "0", "--no-mmproj-offload")
		}
	}

	if selection.Runtime == RuntimeLiteRT && selection.Role == RoleEmbedding && !litert.IsNativeEmbeddingModel(entry.TargetPath) {
		if len(entry.Companions) != 1 {
			return Plan{}, fmt.Errorf("LiteRT embedding model %q has no tokenizer", entry.ID)
		}
		threads, _ := strconv.Atoi(selection.OptionOverrides["cpu-thread-count"])
		spec.Executable = runtimeinstaller.ManagedLiteRTPython(executable, runtime.GOOS)
		argv = litert.EmbeddingServerCommand(spec.Executable, litert.EmbeddingServerScriptPath(input.RunnerRuntimeDir, id),
			spec.Host, spec.Port, spec.ModelPath, entry.Companions[0].TargetPath, spec.ModelID, spec.Backend, threads)
	}
	spec.Command = append([]string(nil), argv...)
	plan := Plan{
		Spec: spec, Argv: append([]string(nil), argv...), DisplayCommand: DisplayCommand(argv),
		Upstream: spec.Upstream, RequestedPort: requestedPort, BlockedPort: blockedPort,
		Model: entry,
	}
	if blockedPort != 0 {
		plan.Warnings = []string{fmt.Sprintf("port %d is busy; selected %d", blockedPort, port)}
	}
	return plan, nil
}

func BuildArgv(spec control.RunnerSpec, selection Selection, deviceID string) []string {
	selection = NormalizeSelection(selection)
	var args []string
	if spec.Runtime == RuntimeLiteRT {
		args = []string{spec.Executable, "serve", "--host", spec.Host, "--port", strconv.Itoa(spec.Port)}
		if spec.LiteRT != nil && spec.LiteRT.ConfigPath != "" {
			args = append(args, "--config", spec.LiteRT.ConfigPath)
		}
		if spec.Verbose {
			args = append(args, "--verbose")
		}
		return append(args, selection.CustomArgs...)
	} else {
		args = []string{spec.Executable, "-m", spec.ModelPath, "--alias", firstNonEmpty(spec.ModelID, spec.ID), "--host", spec.Host, "--port", strconv.Itoa(spec.Port)}
		removed := removedSet(selection.RemovedDefaults)
		switch spec.Role {
		case RoleEmbedding:
			if !removed["embedding"] {
				args = append(args, "--embedding")
			}
			if !removed["pooling"] {
				pooling := "last"
				if spec.ModelID == "embeddinggemma2-gguf" {
					pooling = "mean"
				}
				args = append(args, "--pooling", pooling)
			}
		case RoleReranking:
			if !removed["embedding"] {
				args = append(args, "--embedding")
			}
			if !removed["pooling"] {
				args = append(args, "--pooling", "rank")
			}
			if !removed["reranking"] {
				args = append(args, "--reranking")
			}
		}
		if UsesGPUBackend(spec.Backend) && !hasOverride(selection, "fit") && !hasOverride(selection, "gpu-layers") && !removed["fit"] && !removed["gpu-layers"] {
			if selection.OffloadMode == OffloadAll {
				args = append(args, "--fit", "off", "--gpu-layers", "all")
			} else {
				args = append(args, "--fit", "on", "--gpu-layers", "auto")
			}
		}
		if deviceID != "" && !removed["device"] {
			args = append(args, "--device", deviceID)
		}
	}
	args = appendOptionOverrides(args, selection)
	return append(args, selection.CustomArgs...)
}

func buildLiteRTSettings(selection Selection, configPath string) (control.LiteRTSettings, error) {
	settings := control.LiteRTSettings{Backend: selection.Backend, ConfigPath: configPath}
	defaults := []string{"maxNumTokens", "cache", "cpuThreadCount", "gpuDecodeStepsPerSync", "speculativeDecoding", "activationDataType", "visionBackend", "audioBackend", "thinking", "thinkingBudget"}
	for id, value := range selection.OptionOverrides {
		value = strings.TrimSpace(value)
		removeDefault := ""
		switch id {
		case "max-num-tokens":
			settings.MaxNumTokens, _ = strconv.Atoi(value)
			if settings.MaxNumTokens < 1 {
				return control.LiteRTSettings{}, errors.New("advanced option \"max-num-tokens\" must be at least 1")
			}
			removeDefault = "maxNumTokens"
		case "cache":
			settings.Cache = value
			removeDefault = "cache"
		case "cpu-thread-count":
			settings.CPUThreadCount, _ = strconv.Atoi(value)
			if settings.CPUThreadCount < 1 {
				return control.LiteRTSettings{}, errors.New("advanced option \"cpu-thread-count\" must be at least 1")
			}
			removeDefault = "cpuThreadCount"
		case "speculative-decoding":
			settings.SpeculativeDecoding = boolEnabled(value)
			removeDefault = "speculativeDecoding"
		case "activation-data-type":
			settings.ActivationDataType = value
			removeDefault = "activationDataType"
		case "vision-backend":
			settings.VisionBackend = value
			removeDefault = "visionBackend"
		case "audio-backend":
			settings.AudioBackend = value
			removeDefault = "audioBackend"
		case "thinking":
			settings.Thinking = boolEnabled(value)
			removeDefault = "thinking"
		case "thinking-budget":
			settings.ThinkingBudget, _ = strconv.Atoi(value)
			if settings.ThinkingBudget < -1 {
				return control.LiteRTSettings{}, errors.New("advanced option \"thinking-budget\" must be at least -1")
			}
			removeDefault = "thinkingBudget"
		}
		if removeDefault != "" {
			defaults = removeString(defaults, removeDefault)
		}
	}
	if selection.Backend == "npu" {
		if slices.Contains(defaults, "visionBackend") {
			settings.VisionBackend = "npu"
			defaults = removeString(defaults, "visionBackend")
		}
		if slices.Contains(defaults, "audioBackend") {
			settings.AudioBackend = "npu"
			defaults = removeString(defaults, "audioBackend")
		}
	}
	settings.UpstreamDefaults = defaults
	if err := litert.ValidateCacheBackend(settings.Cache, settings.Backend); err != nil {
		return control.LiteRTSettings{}, err
	}
	return settings, nil
}

func liteRTRunnerConfigPath(root, id string) string {
	if strings.TrimSpace(root) == "" {
		root = filepath.Join(os.TempDir(), "g0litellama", "runners")
	}
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(root, hex.EncodeToString(sum[:16]), "config.json")
}

func removeString(values []string, value string) []string {
	for index, item := range values {
		if item == value {
			return append(values[:index], values[index+1:]...)
		}
	}
	return values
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

func (s *Service) currentPlanInput(ctx context.Context, selection Selection) (PlanInput, error) {
	candidates, err := s.runtimeCandidates(ctx)
	if err != nil {
		return PlanInput{}, fmt.Errorf("list installed runtimes: %w", err)
	}
	runners := control.RunnerSnapshotResponse{}
	if s.config.Runners != nil {
		runners = s.config.Runners()
	}
	status, err := runtimeconfig.Load(ResolveBackendConfigPath(s.config.BackendConfigPath))
	if err != nil {
		return PlanInput{}, fmt.Errorf("load backend readiness: %w", err)
	}
	inv, err := s.hardwareInventory(ctx)
	if err != nil {
		return PlanInput{}, fmt.Errorf("detect hardware readiness: %w", err)
	}
	variants := FilterRuntimeVariants(s.cachedVariants(), status)
	return PlanInput{
		Selection: selection, Models: s.models(), Variants: variants, BackendStatus: status,
		BackendReadiness:  backendreadiness.Evaluate(inv, status),
		RuntimeCandidates: candidates, LiteRTExecutable: s.liteRTExecutable(),
		ExistingRunners: append([]control.RunnerSnapshot(nil), runners.Runners...), PortBusy: s.config.PortBusy,
		RunnerRuntimeDir: s.config.RunnerRuntimeDir,
	}, nil
}

func (s *Service) cachedVariants() []RuntimeVariant {
	root := ResolveLlamaRuntimeRoot(s.config.LlamaRuntimeRoot)
	stat := statPath(root)
	s.discoveryMu.Lock()
	defer s.discoveryMu.Unlock()
	if s.variantRoot == root && s.variantStat == stat {
		return CloneRuntimeVariants(s.variants)
	}
	s.variantRoot = root
	s.variantStat = stat
	s.variants = discoverLlamaRuntimeVariants(root, s.config.LlamaCacheDir)
	return CloneRuntimeVariants(s.variants)
}

func (s *Service) hardwareInventory(ctx context.Context) (hardware.Inventory, error) {
	s.discoveryMu.Lock()
	defer s.discoveryMu.Unlock()
	if s.hardwareSet {
		return s.hardware, nil
	}
	collector := s.config.HardwareInventory
	if collector == nil {
		defaultCollector := hardware.NewCollector()
		collector = defaultCollector.Inventory
	}
	inv, err := collector(ctx)
	if err != nil {
		return hardware.Inventory{}, err
	}
	s.hardware = inv
	s.hardwareSet = true
	return inv, nil
}

func (s *Service) runtimeCandidates(ctx context.Context) ([]runtimeinstaller.Candidate, error) {
	if s.config.RuntimeCandidates == nil {
		return nil, nil
	}
	return s.config.RuntimeCandidates(ctx)
}

func (s *Service) liteRTExecutable() string {
	if s.config.LiteRTExecutable != nil {
		return strings.TrimSpace(s.config.LiteRTExecutable())
	}
	return ""
}

func (s *Service) models() []catalog.Entry {
	if s.config.Models == nil {
		return nil
	}
	return append([]catalog.Entry(nil), s.config.Models()...)
}

func (s *Service) beginConsume(id string) (storedPlan, error) {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	stored := s.plans[id]
	if stored == nil {
		s.expireLocked(now)
		return storedPlan{}, ErrPlanNotFound
	}
	if !stored.plan.ExpiresAt.After(now) {
		s.deleteLocked(id)
		return storedPlan{}, ErrPlanExpired
	}
	if stored.consuming {
		return storedPlan{}, ErrPlanInUse
	}
	stored.consuming = true
	copy := *stored
	copy.plan = clonePlan(stored.plan)
	copy.input = clonePlanInput(stored.input)
	return copy, nil
}

func (s *Service) finishConsume(id string, success bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := s.plans[id]
	if stored == nil {
		return
	}
	// A failed fresh validation is stale and cannot become valid again safely.
	if success || stored.consuming {
		s.deleteLocked(id)
	}
}

func (s *Service) discard(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteLocked(id)
}

func (s *Service) deleteLocked(id string) {
	delete(s.plans, id)
}

func (s *Service) expireLocked(now time.Time) {
	for id, stored := range s.plans {
		if !stored.plan.ExpiresAt.After(now) {
			s.deleteLocked(id)
		}
	}
}

func validateSelection(selection Selection) error {
	if selection.Runtime != RuntimeLiteRT && selection.Runtime != RuntimeLlamaCPP {
		return fmt.Errorf("unsupported runtime %q", selection.Runtime)
	}
	if !ValidRole(selection.Role) {
		return fmt.Errorf("unsupported role %q", selection.Role)
	}
	if selection.Runtime == RuntimeLiteRT && selection.Role == RoleReranking {
		return fmt.Errorf("LiteRT-LM does not support %s runners", selection.Role)
	}
	if selection.Backend == "" {
		return errors.New("backend is required")
	}
	return nil
}

func validateRuntimeSelection(input PlanInput, selection Selection) error {
	if err := validateSelection(selection); err != nil {
		return err
	}
	var allowed []string
	if selection.Runtime == RuntimeLiteRT {
		allowed = LiteRTBackends
	} else {
		allowed = LlamaBackends
	}
	if !contains(allowed, selection.Backend) {
		return fmt.Errorf("unsupported %s backend %q", selection.Runtime, selection.Backend)
	}
	if selection.Runtime == RuntimeLiteRT && selection.Role == RoleEmbedding && selection.Backend == "npu" {
		return errors.New("LiteRT embedding supports cpu or gpu")
	}
	if selection.Runtime == RuntimeLiteRT && selection.Backend == "npu" &&
		BackendReadinessState(input.BackendReadiness, RuntimeLiteRT, "npu", input.Variants) != backendreadiness.StateAvailable {
		return fmt.Errorf("%w: authoritative Windows NPU evidence is required", ErrLiteRTNPUUnavailable)
	}
	if !input.BackendStatus.Visible(selection.Runtime, selection.Backend) {
		return fmt.Errorf("%s backend %q is unavailable", selection.Runtime, selection.Backend)
	}
	return nil
}

func validateProfile(input PlanInput, selection Selection) error {
	if err := validateRuntimeSelection(input, selection); err != nil {
		return err
	}
	if err := ValidateOptions(selection); err != nil {
		return err
	}
	if selection.Runtime == RuntimeLiteRT && selection.Role == RoleEmbedding {
		if _, err := selectModel(input.Models, selection); err != nil {
			return err
		}
	}
	if selection.ModelID != "" {
		if _, err := selectModel(input.Models, selection); err != nil {
			return err
		}
	}
	if selection.Runtime == RuntimeLiteRT {
		if selection.Variant != "" {
			return errors.New("LiteRT-LM profiles cannot select a llama.cpp runtime variant")
		}
		if selection.Device != "" {
			return errors.New("LiteRT-LM profiles cannot select a llama.cpp device")
		}
		return nil
	}
	if selection.Variant == "" {
		return errors.New("llama.cpp runtime variant is required")
	}
	variant, ok := SelectExactVariant(input.Variants, selection.Backend, selection.Variant)
	if !ok {
		return fmt.Errorf("llama.cpp runtime variant %q is not installed for backend %q", selection.Variant, selection.Backend)
	}
	if selection.Device != "" {
		if _, ok := selectDevice(variant.Devices, selection.Device); !ok {
			return fmt.Errorf("device %q is not verified for runtime variant %q", selection.Device, selection.Variant)
		}
	} else if UsesGPUBackend(selection.Backend) {
		if _, ok := selectDevice(variant.Devices, ""); !ok {
			return fmt.Errorf("no verified %s device is available", selection.Backend)
		}
	}
	return nil
}

func selectModel(entries []catalog.Entry, selection Selection) (catalog.Entry, error) {
	compatible := CompatibleModels(entries, selection.Runtime, selection.Role)
	if len(compatible) == 0 {
		return catalog.Entry{}, fmt.Errorf("no downloaded %s/%s models are available", selection.Runtime, selection.Role)
	}
	if selection.ModelID == "" {
		return compatible[0], nil
	}
	for _, entry := range compatible {
		if entry.ID == selection.ModelID {
			return entry, nil
		}
	}
	return catalog.Entry{}, fmt.Errorf("model %q is not compatible with %s/%s", selection.ModelID, selection.Runtime, selection.Role)
}

func selectDevice(devices []Device, requested string) (Device, bool) {
	if requested == "" && len(devices) > 0 {
		if devices[0].Verified {
			return devices[0], true
		}
	}
	for _, device := range devices {
		if !device.Verified {
			continue
		}
		if strings.EqualFold(requested, device.ID) || strings.EqualFold(requested, device.Target) {
			return device, true
		}
	}
	return Device{}, false
}

func sameExecutablePlan(left, right Plan) bool {
	return reflect.DeepEqual(left.Spec, right.Spec) && reflect.DeepEqual(left.Argv, right.Argv) && left.DisplayCommand == right.DisplayCommand && left.Upstream == right.Upstream
}

func validateArtifacts(plan Plan) error {
	if _, err := platform.ResolveExecutablePath(plan.Spec.Executable); err != nil {
		return fmt.Errorf("runner executable %q is unavailable: %w", plan.Spec.Executable, err)
	}
	if info, err := os.Stat(plan.Spec.ModelPath); err != nil || info.IsDir() {
		if err == nil {
			err = errors.New("path is a directory")
		}
		return fmt.Errorf("model %q is unavailable: %w", plan.Spec.ModelPath, err)
	}
	for _, companion := range plan.Model.Companions {
		if info, err := os.Stat(companion.TargetPath); err != nil || info.IsDir() {
			return fmt.Errorf("model file %q is unavailable", companion.TargetPath)
		}
	}
	return nil
}

func randomPlanID() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("create launch plan identity: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func clonePlan(plan Plan) Plan {
	plan.Spec.Command = append([]string(nil), plan.Spec.Command...)
	if plan.Spec.LiteRT != nil {
		settings := *plan.Spec.LiteRT
		settings.UpstreamDefaults = append([]string(nil), settings.UpstreamDefaults...)
		plan.Spec.LiteRT = &settings
	}
	plan.Argv = append([]string(nil), plan.Argv...)
	plan.Warnings = append([]string(nil), plan.Warnings...)
	plan.Blockers = append([]string(nil), plan.Blockers...)
	plan.Model.InputModalities = append([]string(nil), plan.Model.InputModalities...)
	plan.Model.Companions = append([]catalog.Companion(nil), plan.Model.Companions...)
	return plan
}

func clonePlanInput(input PlanInput) PlanInput {
	input.Selection = NormalizeSelection(input.Selection)
	input.Models = append([]catalog.Entry(nil), input.Models...)
	for i := range input.Models {
		input.Models[i].InputModalities = append([]string(nil), input.Models[i].InputModalities...)
		input.Models[i].Companions = append([]catalog.Companion(nil), input.Models[i].Companions...)
	}
	input.Variants = CloneRuntimeVariants(input.Variants)
	input.RuntimeCandidates = append([]runtimeinstaller.Candidate(nil), input.RuntimeCandidates...)
	input.ExistingRunners = append([]control.RunnerSnapshot(nil), input.ExistingRunners...)
	busy := make(map[int]bool, len(input.BusyPorts))
	for port, value := range input.BusyPorts {
		busy[port] = value
	}
	input.BusyPorts = busy
	return input
}

func removedSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

func hasOverride(selection Selection, id string) bool {
	_, ok := selection.OptionOverrides[id]
	return ok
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

func statPath(path string) fileStat {
	info, err := os.Stat(path)
	if err != nil {
		return fileStat{exists: !errors.Is(err, os.ErrNotExist)}
	}
	return fileStat{exists: true, modTime: info.ModTime(), mode: info.Mode()}
}
