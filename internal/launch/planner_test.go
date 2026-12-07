package launch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/litert"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

func TestBuildPlanCoversLiteRTAndLlamaBackends(t *testing.T) {
	t.Parallel()
	litert, err := BuildPlan(litertPlanInput())
	if err != nil {
		t.Fatal(err)
	}
	wantLiteRT := []string{"litert-lm", "serve", "--host", "127.0.0.1", "--port", "9482", "--config", litert.Spec.LiteRT.ConfigPath}
	if !reflect.DeepEqual(litert.Argv, wantLiteRT) || !reflect.DeepEqual(litert.Spec.Command, wantLiteRT) {
		t.Fatalf("LiteRT argv/spec = %#v/%#v", litert.Argv, litert.Spec.Command)
	}

	for _, test := range []struct {
		backend, device string
	}{
		{"cpu", ""}, {"metal", "MTL0"}, {"cuda13", "CUDA0"}, {"vulkan", "Vulkan0"}, {"sycl", "SYCL0"}, {"openvino", "GPU.0"},
	} {
		t.Run(test.backend, func(t *testing.T) {
			input := llamaPlanInput(test.backend, test.device)
			plan, err := BuildPlan(input)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Spec.Backend != test.backend || plan.Spec.Device != test.device || !reflect.DeepEqual(plan.Spec.Command, plan.Argv) {
				t.Fatalf("plan = %#v", plan)
			}
			if test.device != "" && !strings.Contains(strings.Join(plan.Argv, " "), "--device ") {
				t.Fatalf("device argv missing: %v", plan.Argv)
			}
			if test.backend == "openvino" && (!strings.Contains(strings.Join(plan.Argv, " "), "--device OPENVINO0") || plan.Spec.Device != "GPU.0") {
				t.Fatalf("OpenVINO target/argv = %q/%v", plan.Spec.Device, plan.Argv)
			}
		})
	}
}

func TestBuildPlanFreezesEffectiveLiteRTSettings(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	input.Selection.Backend = "gpu"
	input.Selection.OptionOverrides = map[string]string{
		"max-num-tokens":       "16384",
		"cache":                "disk",
		"cpu-thread-count":     "6",
		"speculative-decoding": "off",
		"activation-data-type": "fp16",
		"vision-backend":       "gpu",
		"audio-backend":        "cpu",
		"thinking":             "off",
		"thinking-budget":      "2048",
	}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	want := control.LiteRTSettings{
		Backend: "gpu", MaxNumTokens: 16384, Cache: "disk",
		CPUThreadCount: 6, SpeculativeDecoding: false, ActivationDataType: "fp16",
		VisionBackend: "gpu", AudioBackend: "cpu", Thinking: false, ThinkingBudget: 2048,
		UpstreamDefaults: []string{"gpuDecodeStepsPerSync"}, ConfigPath: liteRTRunnerConfigPath(input.RunnerRuntimeDir, "LR-M-1"),
	}
	if plan.Spec.LiteRT == nil || !reflect.DeepEqual(*plan.Spec.LiteRT, want) {
		t.Fatalf("LiteRT settings = %#v, want %#v", plan.Spec.LiteRT, want)
	}
	if strings.Contains(strings.Join(plan.Argv, " "), "gpu-decode-steps") {
		t.Fatalf("hidden GPU decode setting leaked into plan: %#v", plan.Argv)
	}
}

func TestBuildPlanRequiresNPUReadinessAndPreservesNPUSettings(t *testing.T) {
	t.Parallel()

	input := litertPlanInput()
	input.Selection.Backend = "npu"
	if _, err := BuildPlan(input); !errors.Is(err, ErrLiteRTNPUUnavailable) || !errors.Is(err, ErrInvalid) {
		t.Fatalf("NPU unavailable error = %v", err)
	}

	input.BackendReadiness = backendreadiness.Report{Backends: []backendreadiness.Record{{
		Runtime: RuntimeLiteRT,
		Backend: "npu",
		State:   backendreadiness.StateAvailable,
	}}}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	settings := plan.Spec.LiteRT
	if settings == nil || settings.Backend != "npu" || settings.VisionBackend != "npu" || settings.AudioBackend != "npu" {
		t.Fatalf("NPU settings = %#v", settings)
	}
	if slices.Contains(settings.UpstreamDefaults, "visionBackend") || slices.Contains(settings.UpstreamDefaults, "audioBackend") {
		t.Fatalf("NPU attachment settings left at upstream defaults: %#v", settings.UpstreamDefaults)
	}
}

func TestBuildPlanValidatesLiteRTMemoryCacheBackend(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		backend string
		cache   string
		wantErr string
	}{
		{"CPU memory cache", "cpu", "memory", ""},
		{"GPU memory cache", "gpu", "memory", "LiteRT cache=memory requires the CPU backend; use cache=disk, cache=no, or upstream-default with the gpu backend"},
		{"NPU memory cache", "npu", "memory", "LiteRT cache=memory requires the CPU backend; use cache=disk, cache=no, or upstream-default with the npu backend"},
		{"CPU upstream default", "cpu", "", ""},
		{"GPU upstream default", "gpu", "", ""},
		{"NPU upstream default", "npu", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := litertPlanInput()
			input.Selection.Backend = test.backend
			if test.backend == "npu" {
				input.BackendReadiness = backendreadiness.Report{Backends: []backendreadiness.Record{{
					Runtime: RuntimeLiteRT, Backend: "npu", State: backendreadiness.StateAvailable,
				}}}
			}
			if test.cache != "" {
				input.Selection.OptionOverrides = map[string]string{"cache": test.cache}
			}
			_, err := BuildPlan(input)
			if test.wantErr == "" && err != nil {
				t.Fatalf("BuildPlan() error = %v", err)
			}
			if test.wantErr != "" && (err == nil || err.Error() != test.wantErr) {
				t.Fatalf("BuildPlan() error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestBuildPlanRejectsUnsupportedGPUDecodeSetting(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	input.Selection.Backend = "gpu"
	input.Selection.OptionOverrides = map[string]string{"gpu-decode-steps-per-sync": "7"}
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("unsupported GPU decode option error = %v", err)
	}
	input.Selection.OptionOverrides = nil
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Spec.LiteRT.GPUDecodeStepsPerSync != 0 || !slices.Contains(plan.Spec.LiteRT.UpstreamDefaults, "gpuDecodeStepsPerSync") {
		t.Fatalf("upstream GPU decode default = %#v", plan.Spec.LiteRT)
	}
}

func TestBuildPlanRoleCompatibilityAndDefaults(t *testing.T) {
	t.Parallel()
	input := llamaPlanInput("cpu", "")
	input.Selection.Role = RoleReranking
	input.Selection.ModelID = "rerank"
	input.Models = append(input.Models, catalog.Entry{ID: "rerank", Runtime: RuntimeLlamaCPP, Role: RoleReranking, State: catalog.StatePresent, TargetPath: "/models/rerank.gguf"})
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	command := strings.Join(plan.Argv, " ")
	for _, required := range []string{"--embedding", "--pooling rank", "--reranking"} {
		if !strings.Contains(command, required) {
			t.Fatalf("rerank command %q missing %q", command, required)
		}
	}

	input.Selection.Role = RoleEmbedding
	input.Selection.ModelID = "missing"
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "no downloaded") {
		t.Fatalf("missing model err = %v", err)
	}
}

func TestBuildPlanDecisionUsesDedicatedRoleDefaults(t *testing.T) {
	t.Parallel()
	input := llamaPlanInput("cpu", "")
	input.Selection.Role = RoleDecision
	input.Selection.ModelID = "julia-1-gguf"
	input.Selection.Port = 0
	input.Models = append(input.Models, catalog.Entry{
		ID: "julia-1-gguf", Runtime: RuntimeLlamaCPP, Role: RoleDecision,
		State: catalog.StatePresent, TargetPath: "/models/Julia-1-Q8_0.gguf",
	})
	input.BusyPorts = map[int]bool{9486: true}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Spec.ID != "LM-D-1" || plan.Spec.Role != RoleDecision || plan.Spec.Port != 9487 || plan.RequestedPort != 9486 {
		t.Fatalf("decision plan = %#v", plan)
	}
	command := strings.Join(plan.Argv, " ")
	if !strings.Contains(command, "--alias julia-1-gguf") || strings.Contains(command, "--embedding") || strings.Contains(command, "--reranking") {
		t.Fatalf("decision command = %q", command)
	}
	input.Selection.Runtime = RuntimeLiteRT
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "does not support decision") {
		t.Fatalf("LiteRT decision error = %v", err)
	}
}

func TestBuildPlanCreatesNativeLiteRTEmbeddingServer(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	input.Selection.Role = RoleEmbedding
	input.Selection.ModelID = "embeddinggemma2-litert"
	input.Selection.Backend = "gpu"
	input.Selection.OptionOverrides = map[string]string{"cpu-thread-count": "4"}
	input.Models = []catalog.Entry{{ID: "embeddinggemma2-litert", Runtime: RuntimeLiteRT, Role: RoleEmbedding, State: catalog.StatePresent, TargetPath: "/models/embeddinggemma-2-740m.litertlm", InputModalities: []string{"text", "image", "audio"}}}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"litert-lm", "serve", "--host", "127.0.0.1", "--port", "9483", "--config", plan.Spec.LiteRT.ConfigPath}
	if !reflect.DeepEqual(plan.Argv, want) || plan.Spec.Executable != input.LiteRTExecutable {
		t.Fatalf("native embedding command = %#v", plan)
	}
	settings := plan.Spec.LiteRT
	if settings == nil || settings.Backend != "gpu" || settings.CPUThreadCount != 4 || settings.VisionBackend != "gpu" || settings.AudioBackend != "gpu" {
		t.Fatalf("native embedding settings = %#v", settings)
	}
}

func TestBuildPlanLiteRTEmbeddingMediaBackends(t *testing.T) {
	t.Parallel()
	full := []string{"text", "image", "audio"}
	for _, tt := range []struct {
		name, backend string
		modalities    []string
		overrides     map[string]string
		vision, audio string
	}{
		{"GPU defaults", "gpu", full, nil, "gpu", "gpu"},
		{"GPU with CPU vision", "gpu", full, map[string]string{"vision-on-cpu": "true"}, "cpu", "gpu"},
		{"GPU with CPU audio", "gpu", full, map[string]string{"audio-on-cpu": "true"}, "gpu", "cpu"},
		{"GPU with both on CPU", "gpu", full, map[string]string{"vision-on-cpu": "true", "audio-on-cpu": "on"}, "cpu", "cpu"},
		{"GPU with explicit off", "gpu", full, map[string]string{"vision-on-cpu": "off", "audio-on-cpu": "false"}, "gpu", "gpu"},
		{"GPU text and image", "gpu", []string{"text", "image"}, nil, "gpu", "cpu"},
		{"GPU text only", "gpu", []string{"text"}, nil, "cpu", "cpu"},
		{"CPU defaults", "cpu", full, nil, "cpu", "cpu"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := litertPlanInput()
			input.Selection.Role = RoleEmbedding
			input.Selection.Backend = tt.backend
			input.Selection.OptionOverrides = tt.overrides
			input.Selection.ModelID = "embeddinggemma2-litert"
			input.Models = []catalog.Entry{{
				ID: input.Selection.ModelID, Runtime: RuntimeLiteRT, Role: RoleEmbedding, State: catalog.StatePresent,
				TargetPath: "/models/embeddinggemma-2-740m.litertlm", InputModalities: tt.modalities,
			}}
			input.Selection = SelectionFromProfile(ProfileFromSelection(input.Selection))
			plan, err := BuildPlan(input)
			if err != nil {
				t.Fatal(err)
			}
			settings := plan.Spec.LiteRT
			if settings == nil || settings.Backend != tt.backend || settings.VisionBackend != tt.vision || settings.AudioBackend != tt.audio {
				t.Fatalf("embedding settings = %#v, want %s text, %s vision, %s audio", settings, tt.backend, tt.vision, tt.audio)
			}
			if slices.Contains(settings.UpstreamDefaults, "visionBackend") || slices.Contains(settings.UpstreamDefaults, "audioBackend") {
				t.Fatalf("expected explicit media backends, got %#v", settings.UpstreamDefaults)
			}
		})
	}
}

func TestBuildPlanCreatesCoreLiteRTEmbeddingServer(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	input.LiteRTExecutable = filepath.Join("/runtime", "generation", "bin", "litert-lm")
	input.Selection.Role = RoleEmbedding
	input.Selection.ModelID = "embedding"
	input.Selection.OptionOverrides = map[string]string{"cpu-thread-count": "6"}
	input.Models = []catalog.Entry{{
		ID: "embedding", Runtime: RuntimeLiteRT, Role: RoleEmbedding, State: catalog.StatePresent,
		TargetPath: "/models/embedding.tflite",
	}}
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "no tokenizer") {
		t.Fatalf("missing tokenizer err = %v", err)
	}
	input.Models[0].Companions = []catalog.Companion{{Filename: "sentencepiece.model", TargetPath: "/models/sentencepiece.model"}}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	python := runtimeinstaller.ManagedLiteRTPython(input.LiteRTExecutable, runtime.GOOS)
	want := litert.EmbeddingServerCommand(python, litert.EmbeddingServerScriptPath("/runtime/runners", plan.Spec.ID),
		"127.0.0.1", 9483, "/models/embedding.tflite", "/models/sentencepiece.model", "embedding", "cpu", 6)
	if !reflect.DeepEqual(plan.Argv, want) || !reflect.DeepEqual(plan.Spec.Command, want) || plan.Spec.Executable != python || plan.Spec.LiteRT != nil {
		t.Fatalf("embedding plan = %#v", plan)
	}
	for _, id := range []string{"cache", "thinking", "verbose"} {
		input.Selection.OptionOverrides = map[string]string{id: "on"}
		if _, err := BuildPlan(input); err == nil {
			t.Fatalf("LiteRT-LM serve option %q accepted for embedding", id)
		}
	}
	input.Selection.OptionOverrides = nil
	input.Selection.Backend = "npu"
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "cpu or gpu") {
		t.Fatalf("npu embedding err = %v", err)
	}
}

func TestBuildPlanValidatesAdvancedOptionsAndFixedArguments(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		overrides map[string]string
		custom    []string
	}{
		{"invalid int", map[string]string{"ctx-size": "large"}, nil},
		{"invalid enum", map[string]string{"cache-type-k": "q0"}, nil},
		{"wrong backend", map[string]string{"gpu-layers": "all"}, nil},
		{"fixed host", map[string]string{"host": "0.0.0.0"}, nil},
		{"fixed port equals", nil, []string{"--port=9999"}},
		{"fixed model equals", nil, []string{"--model=/tmp/other.gguf"}},
		{"unknown flag", nil, []string{"--threads", "8"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := llamaPlanInput("cpu", "")
			input.Selection.OptionOverrides = test.overrides
			input.Selection.CustomArgs = test.custom
			if _, err := BuildPlan(input); err == nil {
				t.Fatal("expected invalid advanced option rejection")
			}
		})
	}
	for _, id := range []string{"device", "embedding", "pooling", "reranking"} {
		t.Run("removed "+id, func(t *testing.T) {
			input := llamaPlanInput("cuda13", "CUDA0")
			input.Selection.RemovedDefaults = []string{id}
			if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "fixed by the launch plan") {
				t.Fatalf("removed fixed default err = %v", err)
			}
		})
	}
	input := llamaPlanInput("cuda13", "CUDA0")
	input.Selection.RemovedDefaults = []string{"gpu-layers"}
	if _, err := BuildPlan(input); err != nil {
		t.Fatalf("legitimate removable default rejected: %v", err)
	}
	input.Selection.RemovedDefaults = []string{"fit"}
	if _, err := BuildPlan(input); err != nil {
		t.Fatalf("editable fit default rejected: %v", err)
	}
	input.Selection.RemovedDefaults = []string{"made-up"}
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("unknown removed default err = %v", err)
	}
}

func TestBuildPlanRejectsUnsupportedUnavailableAndStaleRuntimeSelections(t *testing.T) {
	t.Parallel()
	litert := litertPlanInput()
	litert.Selection.Backend = "quantum"
	if _, err := BuildPlan(litert); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unsupported LiteRT backend err = %v", err)
	}

	path := filepath.Join(t.TempDir(), "backends.json")
	if err := runtimeconfig.SetBackendWorking(path, RuntimeLiteRT, "cpu", false); err != nil {
		t.Fatal(err)
	}
	status, err := runtimeconfig.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	litert = litertPlanInput()
	litert.BackendStatus = status
	if _, err := BuildPlan(litert); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("disabled LiteRT backend err = %v", err)
	}

	llama := llamaPlanInput("cpu", "")
	llama.Variants = append(llama.Variants, RuntimeVariant{Name: "other-cpu", Backend: "cpu", Executable: "/runtime/other-server", Ready: true})
	llama.Selection.Variant = "removed-cpu"
	if _, err := BuildPlan(llama); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("stale exact variant err = %v", err)
	}
}

func TestAdvancedArgumentsAcceptNegativeIntegers(t *testing.T) {
	t.Parallel()
	selection := llamaPlanInput("cpu", "").Selection
	parsed, err := ParseCommandArgs([]string{"llama-server", "-np", "-1", "--reasoning-budget=-1"}, selection)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.OptionOverrides["parallel"] != "-1" || parsed.OptionOverrides["reasoning-budget"] != "-1" {
		t.Fatalf("negative overrides = %#v", parsed.OptionOverrides)
	}
	selection.CustomArgs = []string{"-np", "-1"}
	if err := ValidateOptions(selection); err != nil {
		t.Fatalf("negative custom integer rejected: %v", err)
	}
	if _, err := ParseCommandArgs([]string{"llama-server", "--ctx-size", "--host"}, selection); err == nil {
		t.Fatal("expected flag-shaped invalid integer rejection")
	}
}

func TestSaveProfileValidatesCurrentDiscoveryBeforePersistence(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	variantRoot := filepath.Join(root, "llama-cpu")
	if err := os.MkdirAll(filepath.Join(variantRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	executableName := "llama-server"
	if runtime.GOOS == "windows" {
		executableName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(variantRoot, "bin", executableName), []byte("runner"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := catalog.Entry{ID: "main", Runtime: RuntimeLlamaCPP, Role: RoleMain, State: catalog.StatePresent, TargetPath: filepath.Join(root, "main.gguf")}
	saved := 0
	service := NewService(Config{
		Models:            func() []catalog.Entry { return []catalog.Entry{entry} },
		LlamaRuntimeRoot:  root,
		BackendConfigPath: filepath.Join(root, "missing-backends.json"),
		SaveProfile: func(Profile) error {
			saved++
			return nil
		},
	})
	valid := Profile{Runtime: RuntimeLlamaCPP, Backend: "cpu", Role: RoleMain, Variant: "llama-cpu", ModelID: "main"}
	if err := service.SaveProfile(valid); err != nil {
		t.Fatalf("valid profile: %v", err)
	}
	for _, test := range []struct {
		name    string
		profile Profile
	}{
		{"runtime", Profile{Runtime: "other", Backend: "cpu", Role: RoleMain}},
		{"backend", Profile{Runtime: RuntimeLlamaCPP, Backend: "quantum", Role: RoleMain, Variant: "llama-cpu"}},
		{"role", Profile{Runtime: RuntimeLiteRT, Backend: "cpu", Role: RoleEmbedding}},
		{"model", Profile{Runtime: RuntimeLlamaCPP, Backend: "cpu", Role: RoleMain, Variant: "llama-cpu", ModelID: "missing"}},
		{"variant", Profile{Runtime: RuntimeLlamaCPP, Backend: "cpu", Role: RoleMain, Variant: "gone", ModelID: "main"}},
		{"device", Profile{Runtime: RuntimeLlamaCPP, Backend: "cpu", Role: RoleMain, Variant: "llama-cpu", ModelID: "main", Device: "CUDA0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := service.SaveProfile(test.profile); err == nil {
				t.Fatal("expected invalid profile rejection")
			}
		})
	}
	if saved != 1 {
		t.Fatalf("persist calls = %d, want only valid profile", saved)
	}
}

func TestCanonicalProfileUsesConcreteVerifiedDeviceTarget(t *testing.T) {
	t.Parallel()
	selection := Selection{
		Runtime: RuntimeLlamaCPP, Backend: "metal", Role: RoleMain, Variant: "macos-arm64",
		Device: "", OffloadMode: OffloadFit, OptionOverrides: map[string]string{},
	}
	profile := canonicalProfile(PlanInput{Variants: []RuntimeVariant{{
		Name: "macos-arm64", Backend: "metal",
		Devices: []Device{{ID: "MTL0", Target: "Metal", Verified: true}},
	}}}, selection)
	if profile.Device != "Metal" {
		t.Fatalf("canonical device = %q, want Metal", profile.Device)
	}
}

func TestBuildPlanBusyPortPolicy(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	input.PortBusy = func(_ string, port int) bool { return port == 9482 }
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Spec.Port != 9483 || plan.RequestedPort != 9482 || plan.BlockedPort != 9482 || len(plan.Warnings) != 1 {
		t.Fatalf("auto busy plan = %#v", plan)
	}

	input.Selection.PortAuto = false
	input.Selection.Port = 9482
	plan, err = BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ID != "" || plan.BlockedPort != 9482 || len(plan.Blockers) != 1 {
		t.Fatalf("fixed busy plan = %#v", plan)
	}
}

func TestPlanIDsAreFreshSingleUseAndExpire(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	service := NewService(Config{Now: func() time.Time { return now }, PlanTTL: time.Minute})
	input := litertPlanInput()
	first, err := service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || len(first.ID) < 40 || len(second.ID) < 40 {
		t.Fatalf("opaque IDs = %q / %q", first.ID, second.ID)
	}
	if _, err := service.ConsumeWith(first.ID, input); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ConsumeWith(first.ID, input); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("duplicate consume err = %v", err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := service.ConsumeWith(second.ID, input); !errors.Is(err, ErrPlanExpired) {
		t.Fatalf("expired consume err = %v", err)
	}
}

func TestConsumeRejectsStaleEnvironment(t *testing.T) {
	t.Parallel()
	for _, mutate := range []struct {
		name string
		fn   func(*PlanInput)
	}{
		{"model", func(input *PlanInput) { input.Models[0].State = catalog.StateMissing }},
		{"executable", func(input *PlanInput) { input.LiteRTExecutable = "other-litert-lm" }},
		{"runner identity", func(input *PlanInput) {
			input.ExistingRunners = append(input.ExistingRunners, control.RunnerSnapshot{ID: "LR-M-1", Port: 9999})
		}},
		{"port", func(input *PlanInput) { input.PortBusy = func(_ string, port int) bool { return port == 9482 } }},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			service := NewService(Config{})
			input := litertPlanInput()
			plan, err := service.PlanWith(input)
			if err != nil {
				t.Fatal(err)
			}
			mutate.fn(&input)
			if _, err := service.ConsumeWith(plan.ID, input); !errors.Is(err, ErrPlanStale) {
				t.Fatalf("stale consume err = %v", err)
			}
		})
	}
}

func TestConcurrentConsumeReturnsPlanOnce(t *testing.T) {
	t.Parallel()
	service := NewService(Config{})
	input := litertPlanInput()
	plan, err := service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.ConsumeWith(plan.ID, input)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful consumes = %d, want 1", successes)
	}
}

func TestDisplayCommandRoundTripsPOSIXAndPowerShell(t *testing.T) {
	t.Parallel()
	args := []string{"runner", "space here", `say "hello"`, "it's", `C:\\Program Files\\runner\\`, ""}
	for _, goos := range []string{"darwin", "linux", "windows"} {
		display := DisplayCommandFor(goos, args)
		if goos == "windows" && !strings.HasPrefix(display, "& 'runner' ") {
			t.Fatalf("PowerShell command missing call operator: %q", display)
		}
		parsed, err := ParseDisplayCommandFor(goos, display)
		if err != nil {
			t.Fatalf("%s parse %q: %v", goos, display, err)
		}
		if !reflect.DeepEqual(parsed, args) {
			t.Fatalf("%s round trip = %#v from %q, want %#v", goos, parsed, display, args)
		}
	}
}

func TestTaskBackedExecutionUsesExactPreviewedArgv(t *testing.T) {
	t.Parallel()
	input := litertPlanInput()
	service := NewService(Config{})
	issued, err := service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := service.ConsumeWith(issued.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	runners := &capturingRunnerController{}
	operations := control.NewOperations(control.OperationsOptions{
		Context: context.Background(), CommandBus: store.NewCommandBus(store.AppState{}), RunnerController: runners,
	})
	defer operations.Close()
	op, err := operations.CreateAndStartRunner(context.Background(), control.OperationRequest{ID: "launch", Source: store.SourceTUI}, plan.Spec)
	if err != nil {
		t.Fatal(err)
	}
	op.Start()
	if result := <-op.Done; result.Err != nil {
		t.Fatal(result.Err)
	}
	if !reflect.DeepEqual(runners.created.Command, plan.Argv) {
		t.Fatalf("executed argv = %#v, preview = %#v", runners.created.Command, plan.Argv)
	}
}

func TestPreviewArgvMatchesSupervisorNormalizedCommand(t *testing.T) {
	t.Parallel()
	input := llamaPlanInput("cpu", "")
	input.Selection.CustomArgs = []string{"--ctx-size", " 4096 "}
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Argv[len(plan.Argv)-1]; got != "4096" {
		t.Fatalf("preview custom value = %q", got)
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	t.Cleanup(runtimeSupervisor.Close)
	controller := supervisoradapter.NewRunnerController(runtimeSupervisor)
	created, err := controller.CreateRunner(context.Background(), plan.Spec)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(created.Command, plan.Argv) {
		t.Fatalf("supervisor command = %#v, preview = %#v", created.Command, plan.Argv)
	}
}

func TestServiceConsumeRevalidatesArtifacts(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	executable := filepath.Join(root, "litert-lm")
	modelPath := filepath.Join(root, "model.litertlm")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelPath, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := catalog.Entry{ID: "model", Runtime: RuntimeLiteRT, Role: RoleMain, State: catalog.StatePresent, TargetPath: modelPath}
	service := NewService(Config{
		Models:            func() []catalog.Entry { return []catalog.Entry{entry} },
		LiteRTExecutable:  func() string { return executable },
		Runners:           func() control.RunnerSnapshotResponse { return control.RunnerSnapshotResponse{} },
		BackendConfigPath: filepath.Join(root, "missing-backends.json"),
		PortBusy:          func(string, int) bool { return false },
	})
	plan, err := service.Plan(context.Background(), Selection{Runtime: RuntimeLiteRT, Backend: "cpu", Role: RoleMain, ModelID: "model", PortAuto: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(modelPath); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Consume(context.Background(), plan.ID); !errors.Is(err, ErrPlanStale) {
		t.Fatalf("missing model consume err = %v", err)
	}
}

func litertPlanInput() PlanInput {
	return PlanInput{
		Selection:        Selection{Runtime: RuntimeLiteRT, Backend: "cpu", Role: RoleMain, ModelID: "litert", OffloadMode: OffloadFit, PortAuto: true},
		Models:           []catalog.Entry{{ID: "litert", Runtime: RuntimeLiteRT, Role: RoleMain, State: catalog.StatePresent, TargetPath: "/models/model.litertlm"}},
		LiteRTExecutable: "litert-lm",
		RunnerRuntimeDir: "/runtime/runners",
		BusyPorts:        map[int]bool{},
	}
}

func llamaPlanInput(backend, device string) PlanInput {
	deviceID := device
	deviceTarget := device
	if backend == "openvino" {
		deviceID, deviceTarget = "OPENVINO0", "GPU.0"
	}
	variant := RuntimeVariant{Name: "llama-" + backend, Backend: backend, Executable: "/runtime/llama-server", Ready: true}
	if device != "" {
		variant.Devices = []Device{{ID: deviceID, Target: deviceTarget, Verified: true}}
	}
	return PlanInput{
		Selection: Selection{Runtime: RuntimeLlamaCPP, Backend: backend, Role: RoleMain, Variant: variant.Name, ModelID: "main", Device: deviceTarget, OffloadMode: OffloadFit, PortAuto: true},
		Models:    []catalog.Entry{{ID: "main", Runtime: RuntimeLlamaCPP, Role: RoleMain, State: catalog.StatePresent, TargetPath: "/models/main.gguf"}},
		Variants:  []RuntimeVariant{variant}, BusyPorts: map[int]bool{},
	}
}

type capturingRunnerController struct {
	created control.RunnerSpec
}

func (c *capturingRunnerController) Snapshot() control.RunnerSnapshotResponse {
	return control.RunnerSnapshotResponse{}
}
func (c *capturingRunnerController) CreateRunner(_ context.Context, spec control.RunnerSpec) (control.RunnerSnapshot, error) {
	c.created = spec
	return control.RunnerSnapshot{ID: spec.ID}, nil
}
func (c *capturingRunnerController) StartRunner(_ context.Context, id string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{ID: id}, nil
}
func (c *capturingRunnerController) UpdateRunner(context.Context, string, control.RunnerPatch) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, nil
}
func (c *capturingRunnerController) RouteRunner(context.Context, string, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, nil
}
func (c *capturingRunnerController) StopRunner(context.Context, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, nil
}
func (c *capturingRunnerController) RestartRunner(context.Context, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, nil
}
func (c *capturingRunnerController) CloseRunner(context.Context, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, nil
}

func embeddingGemma2GGUFPlanInput() PlanInput {
	input := llamaPlanInput("cpu", "")
	input.Selection.Role, input.Selection.ModelID = RoleEmbedding, "embeddinggemma2-gguf"
	input.Models = []catalog.Entry{{ID: "embeddinggemma2-gguf", Runtime: RuntimeLlamaCPP, Role: RoleEmbedding, State: catalog.StatePresent, TargetPath: "/models/embeddinggemma-2-Q8_0.gguf", InputModalities: []string{"text", "image", "audio", "video"}, Companions: []catalog.Companion{{Filename: "mmproj-embeddinggemma-2-Q8_0.gguf", TargetPath: "/models/mmproj-embeddinggemma-2-Q8_0.gguf"}}}}
	return input
}

func TestBuildPlanOwnsEmbeddingGemma2GGUFProjectorAndPooling(t *testing.T) {
	input := embeddingGemma2GGUFPlanInput()
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	command := strings.Join(plan.Argv, " ")
	for _, want := range []string{"--embedding --pooling mean", "--mmproj /models/mmproj-embeddinggemma-2-Q8_0.gguf", "--video-fps 1", "--n-gpu-layers 0", "--no-mmproj-offload"} {
		if !strings.Contains(command, want) {
			t.Fatalf("command missing %q: %s", want, command)
		}
	}
	if !reflect.DeepEqual(plan.Argv, plan.Spec.Command) {
		t.Fatalf("frozen command differs: %#v", plan)
	}
	parsed, err := ParseCommandArgs(plan.Argv, input.Selection)
	if err != nil || len(parsed.CustomArgs) != 0 {
		t.Fatalf("parse planner flags: %#v, %v", parsed, err)
	}
	for _, custom := range [][]string{{"--mmproj", "/models/other.gguf"}, {"--mmproj=/models/other.gguf"}, {"--video-fps", "2"}, {"--video-fps=2"}, {"--no-mmproj-offload"}, {"--n-gpu-layers", "99"}} {
		input.Selection.CustomArgs = custom
		if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "fixed by the launch plan") {
			t.Fatalf("custom override accepted: %v: %v", custom, err)
		}
	}
	input.Selection.CustomArgs = nil
	input.Selection.ModelID, input.Models[0].ID = "qwen3-embedding", "qwen3-embedding"
	input.Models[0].Companions = nil
	legacy, err := BuildPlan(input)
	if err != nil || !strings.Contains(strings.Join(legacy.Argv, " "), "--pooling last") || slices.Contains(legacy.Argv, "--mmproj") || slices.Contains(legacy.Argv, "--video-fps") {
		t.Fatalf("legacy embedding changed: %#v, %v", legacy, err)
	}
}

func TestBuildPlanUsesQwen3VLProjectorsAndPooling(t *testing.T) {
	models := catalog.NewDefault(t.TempDir()).Entries()
	for _, tt := range []struct {
		id, role, pooling string
	}{
		{id: "qwen3-vl-embedding-2b-gguf", role: RoleEmbedding, pooling: "--pooling last"},
		{id: "qwen3-vl-reranker-2b-gguf", role: RoleReranking, pooling: "--pooling rank --reranking"},
	} {
		t.Run(tt.id, func(t *testing.T) {
			input := llamaPlanInput("cpu", "")
			input.Selection.Role, input.Selection.ModelID = tt.role, tt.id
			for _, entry := range models {
				if entry.ID == tt.id {
					entry.State = catalog.StatePresent
					input.Models = []catalog.Entry{entry}
					break
				}
			}
			plan, err := BuildPlan(input)
			if err != nil {
				t.Fatal(err)
			}
			command := strings.Join(plan.Argv, " ")
			for _, want := range []string{
				tt.pooling,
				"--mmproj " + input.Models[0].Companions[0].TargetPath,
				"--n-gpu-layers 0 --no-mmproj-offload",
			} {
				if !strings.Contains(command, want) {
					t.Fatalf("command missing %q: %s", want, command)
				}
			}
			if slices.Contains(plan.Argv, "--video-fps") != (tt.role == RoleEmbedding) {
				t.Fatalf("video arguments for %s: %v", tt.role, plan.Argv)
			}
			input.Models[0].Companions = nil
			if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "projector") {
				t.Fatalf("missing projector accepted: %v", err)
			}
		})
	}
}

func TestBuildPlanRejectsInvalidEmbeddingGemma2Projector(t *testing.T) {
	for _, companion := range []catalog.Companion{{}, {Filename: "other.gguf", TargetPath: "/models/mmproj-embeddinggemma-2-Q8_0.gguf"}, {Filename: "mmproj-embeddinggemma-2-Q8_0.gguf", TargetPath: "/outside/mmproj-embeddinggemma-2-Q8_0.gguf"}} {
		input := embeddingGemma2GGUFPlanInput()
		input.Models[0].Companions = []catalog.Companion{companion}
		if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "projector") {
			t.Fatalf("projector accepted: %#v: %v", companion, err)
		}
	}
	input := embeddingGemma2GGUFPlanInput()
	input.Models[0].Companions = nil
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "projector") {
		t.Fatalf("missing projector accepted: %v", err)
	}
}

func TestServiceFreezesEmbeddingGemma2ProjectorAndRejectsChanges(t *testing.T) {
	input := embeddingGemma2GGUFPlanInput()
	service := NewService(Config{})
	plan, err := service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	plan.Model.Companions[0].TargetPath = "/changed/projector.gguf"
	plan.Model.InputModalities[0] = "changed"
	consumed, err := service.ConsumeWith(plan.ID, input)
	if err != nil || consumed.Model.Companions[0].TargetPath != "/models/mmproj-embeddinggemma-2-Q8_0.gguf" || consumed.Model.InputModalities[0] != "text" {
		t.Fatalf("frozen metadata = %#v, %v", consumed, err)
	}
	plan, err = service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Models[0].Companions[0].TargetPath = "/changed/projector.gguf"
	if _, err := service.ConsumeWith(plan.ID, input); !errors.Is(err, ErrPlanStale) {
		t.Fatalf("changed projector consume = %v", err)
	}
}

func TestConsumeRejectsRemovedEmbeddingGemma2Projector(t *testing.T) {
	input := embeddingGemma2GGUFPlanInput()
	root := t.TempDir()
	input.Models[0].TargetPath = filepath.Join(root, "embeddinggemma-2-Q8_0.gguf")
	input.Models[0].Companions[0].TargetPath = filepath.Join(root, "mmproj-embeddinggemma-2-Q8_0.gguf")
	input.Variants[0].Executable = filepath.Join(root, "llama-server")
	for _, path := range []string{input.Variants[0].Executable, input.Models[0].TargetPath, input.Models[0].Companions[0].TargetPath} {
		if err := os.WriteFile(path, []byte("fixture"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	service := NewService(Config{})
	plan, err := service.PlanWith(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateArtifacts(plan); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(input.Models[0].Companions[0].TargetPath); err != nil {
		t.Fatal(err)
	}
	stored, err := service.beginConsume(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.consumeValidated(plan.ID, stored, input, true); !errors.Is(err, ErrPlanStale) {
		t.Fatalf("removed projector consume = %v", err)
	}
}

func TestEmbeddingGemma2MetalPlanKeepsProjectorOffloadDefault(t *testing.T) {
	input := llamaPlanInput("metal", "MTL0")
	input.Selection.Role, input.Selection.ModelID = RoleEmbedding, "embeddinggemma2-gguf"
	input.Models = embeddingGemma2GGUFPlanInput().Models
	plan, err := BuildPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(plan.Argv, "--no-mmproj-offload") || slices.Contains(plan.Argv, "--n-gpu-layers") {
		t.Fatalf("Metal offload changed: %v", plan.Argv)
	}
	for _, want := range []string{"--mmproj", "--video-fps"} {
		if !slices.Contains(plan.Argv, want) {
			t.Fatalf("Metal plan missing %s: %v", want, plan.Argv)
		}
	}
}
