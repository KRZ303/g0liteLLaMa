package launch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/runtimeconfig"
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
	wantLiteRT := []string{"litert-lm", "serve", "--host", "127.0.0.1", "--port", "9482"}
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

	litert := litertPlanInput()
	litert.Selection.Role = RoleEmbedding
	if _, err := BuildPlan(litert); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("LiteRT embedding err = %v", err)
	}
	input.Selection.Role = RoleEmbedding
	input.Selection.ModelID = "missing"
	if _, err := BuildPlan(input); err == nil || !strings.Contains(err.Error(), "no downloaded") {
		t.Fatalf("missing model err = %v", err)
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
