package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/server"
)

type fileRunnerCapture struct {
	Args         []string
	NodeLimit    string
	HasNodeLimit bool
}

func TestFileRunnerLaunchKeepsArgumentsEnvironmentAndSelection(t *testing.T) {
	executable, _ := writeLlamaHelper(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model with spaces.gguf")
	if err := os.WriteFile(model, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GGML_VK_MAX_NODES_PER_SUBMIT", "parent")
	t.Setenv("BACKEND_PASSWORD", "")
	const password = "weak"
	logs := server.NewLogBroadcaster(16)
	var tee lockedBuffer
	s := New(Config{DisableDefaultLiteRT: true, ServiceMode: true, Logs: logs, StdoutTee: &tee, StderrTee: &tee})
	t.Cleanup(s.Close)
	port := freeLocalPort(t)
	siblingPort := freeLocalPort(t)
	for siblingPort == port {
		siblingPort = freeLocalPort(t)
	}
	pinned := RunnerDefinition{
		ID: "pinned", Runtime: RuntimeLlamaCPP, Role: RoleEmbedding, Backend: BackendVulkan, Device: "Vulkan0", ModelID: "qwen",
		SourcePath: filepath.Join(dir, "service.json"), Autostart: true,
		Executable: executable, ModelPath: model, Host: "127.0.0.1", Port: port, Launch: true,
		Args: []string{"--embedding", "--pooling", "last", "--label", "  two words  ", "--empty", ""},
		Env:  map[string]string{"GGML_VK_MAX_NODES_PER_SUBMIT": "4", "SUPERVISOR_LLAMA_CAPTURE": filepath.Join(dir, "pinned.json"), "BACKEND_PASSWORD": password},
	}
	sibling := pinned
	sibling.ID, sibling.Port, sibling.Autostart = "sibling", siblingPort, false
	sibling.Args = append(slices.Clone(sibling.Args), "-dev=Vulkan0")
	sibling.Env = map[string]string{"SUPERVISOR_LLAMA_CAPTURE": filepath.Join(dir, "sibling.json")}
	if issues := s.RestoreRegistry(RunnerRegistry{
		Version: RunnerRegistryVersion, Runners: []RunnerDefinition{pinned, sibling},
		Routes: map[Role]string{RoleEmbedding: pinned.ID}, ServiceRoutesInitialized: true,
	}); len(issues) != 0 {
		t.Fatalf("restore: %+v", issues)
	}
	pinned.Env["GGML_VK_MAX_NODES_PER_SUBMIT"] = "changed after restore"
	for _, runner := range []RunnerDefinition{pinned, sibling} {
		t.Cleanup(func() { _ = s.StopRunner(t.Context(), runner.ID) })
		if err := s.StartRunner(t.Context(), runner.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Snapshot().Routes[RoleEmbedding]; got != pinned.ID {
		t.Fatalf("serving selection changed after sibling launch: %q", got)
	}
	if err := s.ReplaceFileRunner(pinned, func() error {
		t.Fatal("save callback ran while target was active")
		return nil
	}); !errors.Is(err, ErrRunnerRegistryBusy) {
		t.Fatalf("active file edit = %v", err)
	}
	if err := s.StopRunner(t.Context(), sibling.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RouteRunner(RoleEmbedding, sibling.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot(); got.Routes[RoleEmbedding] != "" || got.SelectedRoutes[RoleEmbedding] != sibling.ID {
		t.Fatalf("stopped pin should be unavailable: serving %v, selected %v", got.Routes, got.SelectedRoutes)
	}
	if err := s.RestartRunner(t.Context(), pinned.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Routes[RoleEmbedding]; got != "" {
		t.Fatalf("restarting a healthy sibling cannot replace the stopped pin: %q", got)
	}
	for _, runner := range []RunnerDefinition{pinned, sibling} {
		data, err := os.ReadFile(runner.Env["SUPERVISOR_LLAMA_CAPTURE"])
		if err != nil {
			t.Fatal(err)
		}
		var got fileRunnerCapture
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		wantArgs := []string{"-m", model, "--alias", "qwen", "--host", "127.0.0.1", "--port", strconv.Itoa(runner.Port)}
		wantLimit := "parent"
		if runner.ID == pinned.ID {
			wantLimit = "4"
			wantArgs = append(wantArgs, "--device", "Vulkan0")
		}
		wantArgs = append(wantArgs, runner.Args...)
		if !slices.Equal(got.Args, wantArgs) || !got.HasNodeLimit || got.NodeLimit != wantLimit {
			t.Fatalf("%s child = %+v, want argv %q and node limit %q", runner.ID, got, wantArgs, wantLimit)
		}
	}
	if got := os.Getenv("GGML_VK_MAX_NODES_PER_SUBMIT"); got != "parent" {
		t.Fatalf("parent environment changed: %q", got)
	}
	running, _ := s.Runner(pinned.ID)
	if running.Version != "llama-helper-version [redacted]" {
		t.Fatal("published version did not retain the safe version with its credential redacted")
	}
	wantLog := map[string]bool{"fixture stdout [redacted]": false, "fixture stderr [redacted]": false}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, entry := range logs.Snapshot() {
			if strings.Contains(entry.Line, password) {
				t.Fatal("credential in managed runner logs")
			}
			if _, ok := wantLog[entry.Line]; ok {
				wantLog[entry.Line] = true
			}
		}
		if wantLog["fixture stdout [redacted]"] && wantLog["fixture stderr [redacted]"] {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	for line, got := range wantLog {
		if !got || !strings.Contains(tee.String(), line) {
			t.Fatalf("missing safe output in Activity or terminal tee: %q", line)
		}
	}
	if strings.Contains(tee.String(), password) {
		t.Fatal("credential in terminal tee")
	}
}

func TestFileRunnerRejectsConflictingDeviceAndLegacyStart(t *testing.T) {
	t.Parallel()
	s := New(Config{ServiceMode: true})
	t.Cleanup(s.Close)
	runner := RunnerDefinition{
		ID: "explicit-device", Runtime: RuntimeLlamaCPP, Role: RoleEmbedding, Backend: BackendSYCL,
		Device: "SYCL0", Args: []string{"--device", "SYCL1"}, SourcePath: "/file.json", Launch: true, Port: 9487,
	}
	if err := s.ValidateFileRunner(runner); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("conflicting device = %v", err)
	}
	if err := s.StartDefaultLiteRT(t.Context(), RuntimeModeRelease, LiteRTPatch{}); err == nil {
		t.Fatal("service mode accepted legacy runtime start")
	}
	if err := s.RestartDefaultLiteRT(t.Context(), RuntimeModeRelease, LiteRTPatch{}); err == nil {
		t.Fatal("service mode accepted legacy runtime restart")
	}
	if runners := s.Snapshot().Runners; len(runners) != 0 {
		t.Fatalf("legacy control created a default runner: %+v", runners)
	}
}

func TestFileRunnerSaveKeepsPreviousDefinitionOnFailure(t *testing.T) {
	s := New(Config{DisableDefaultLiteRT: true})
	t.Cleanup(s.Close)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	model := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(model, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := RunnerDefinition{
		ID: DefaultMainRunnerID, Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU,
		SourcePath: filepath.Join(dir, "service.json"), Autostart: true, RestartPolicy: RestartOnFailure,
		Executable: executable, ModelPath: model, ModelID: "old", Host: "127.0.0.1", Port: 9999, Launch: true,
	}
	if issues := s.RestoreRegistry(RunnerRegistry{
		Version: RunnerRegistryVersion, Runners: []RunnerDefinition{runner}, Routes: map[Role]string{RoleMain: runner.ID},
	}); len(issues) != 0 {
		t.Fatalf("restore: %+v", issues)
	}
	if err := s.UpdateRunner(runner.ID, RunnerPatch{ModelID: "bypass"}); !errors.Is(err, ErrFileRunnerLocked) {
		t.Fatalf("ordinary update = %v", err)
	}
	if _, err := s.CloseRunner(t.Context(), runner.ID); !errors.Is(err, ErrFileRunnerLocked) {
		t.Fatalf("ordinary close = %v", err)
	}
	if err := s.StartDefaultLiteRT(t.Context(), RuntimeModeRelease, LiteRTPatch{}); !errors.Is(err, ErrFileRunnerLocked) {
		t.Fatalf("legacy start = %v", err)
	}
	if err := s.RestartDefaultLiteRT(t.Context(), RuntimeModeRelease, LiteRTPatch{}); !errors.Is(err, ErrFileRunnerLocked) {
		t.Fatalf("legacy restart = %v", err)
	}
	if err := s.ResetRunnerRegistry(func() error {
		t.Fatal("factory reset called with file-sourced runner")
		return nil
	}); !errors.Is(err, ErrRunnerRegistryBusy) {
		t.Fatalf("factory reset = %v", err)
	}
	runner.ModelID = "new"
	runner.Projector = filepath.Join(dir, "missing-projector.gguf")
	saveError := errors.New("write failed")
	if err := s.ReplaceFileRunner(runner, func() error { return saveError }); !errors.Is(err, saveError) {
		t.Fatalf("failed edit = %v", err)
	}
	got, _ := s.Runner(runner.ID)
	if got.ModelID != "old" || got.Projector != "" {
		t.Fatalf("failed save changed live definition: %+v", got)
	}
	if err := s.ReplaceFileRunner(runner, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Runner(runner.ID)
	if got.ModelID != "new" || got.State != StateUnavailable || !strings.Contains(got.LastError, runner.Projector) ||
		got.SourcePath != runner.SourcePath || !got.Autostart || got.RestartPolicy != RestartOnFailure {
		t.Fatalf("saved unavailable runner lost configuration: %+v", got)
	}
	if err := s.StartRunner(t.Context(), runner.ID); err == nil || !strings.Contains(err.Error(), runner.Projector) {
		t.Fatalf("start with unavailable projector = %v", err)
	}
	if got := s.Snapshot(); got.Routes[RoleMain] != "" || got.SelectedRoutes[RoleMain] != runner.ID {
		t.Fatalf("failed runner pin was changed: serving %v, selected %v", got.Routes, got.SelectedRoutes)
	}
}

func TestRunnerRegistryResetIsIdleOnlyAndDurableFirst(t *testing.T) {
	t.Parallel()

	s := New(Config{DefaultLiteRT: LiteRTConfig{Launch: true}})
	t.Cleanup(s.Close)
	runner := s.runners[DefaultMainRunnerID]
	runner.snapshot.FirstHealthyAt = time.Now().UTC()
	runner.snapshot.State = StateStarting
	if err := s.ResetRunnerRegistry(func() error {
		t.Error("reset ran while a managed runner was starting")
		return nil
	}); !errors.Is(err, ErrRunnerRegistryBusy) {
		t.Fatalf("active runner reset error = %v", err)
	}
	runner.snapshot.State = StateStopped
	resetErr := errors.New("could not reset durable state")
	if err := s.ResetRunnerRegistry(func() error { return resetErr }); !errors.Is(err, resetErr) {
		t.Fatalf("failed durable reset error = %v", err)
	}
	if snapshot, ok := s.Runner(DefaultMainRunnerID); !ok || snapshot.FirstHealthyAt.IsZero() {
		t.Fatalf("runner and first health were lost after failed reset: %+v, %v", snapshot, ok)
	}
	if err := s.ResetRunnerRegistry(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Runner(DefaultMainRunnerID); ok {
		t.Fatal("managed boot runner survived factory reset")
	}
}

func TestRunnerRegistryRestoreRecreatesDesiredRunnersAndExplicitRoutes(t *testing.T) {
	t.Parallel()

	modelPath := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	s := New(Config{DisableDefaultLiteRT: true})
	for _, spec := range []RunnerSpec{
		{ID: "main", Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendOpenVINO, Device: "GPU.0", Executable: executable, ModelPath: modelPath, Host: "127.0.0.1", Port: 9701, Launch: true},
		{ID: "embedding", Runtime: RuntimeLlamaCPP, Role: RoleEmbedding, Backend: BackendCPU, Executable: executable, ModelPath: modelPath, Host: "127.0.0.1", Port: 9702, Launch: true},
		{ID: "reranking", Runtime: RuntimeLlamaCPP, Role: RoleReranking, Backend: BackendCPU, Executable: executable, ModelPath: modelPath, Host: "127.0.0.1", Port: 9703, Launch: true},
		{ID: "external-main", Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU, Host: "127.0.0.1", Port: 9704, Launch: false, Upstream: "http://127.0.0.1:9704"},
		{ID: "LM-D-1", Runtime: RuntimeLlamaCPP, Role: RoleDecision, Backend: BackendCPU, Executable: executable, ModelPath: modelPath, Host: "127.0.0.1", Port: 9486, Launch: true},
	} {
		if _, err := s.CreateRunner(spec); err != nil {
			t.Fatalf("create %q: %v", spec.ID, err)
		}
	}
	if _, err := s.RouteRunner(RoleMain, "external-main"); err != nil {
		t.Fatalf("route external main: %v", err)
	}
	if _, err := s.RouteRunner(RoleDecision, "LM-D-1"); err != nil {
		t.Fatalf("select decision runner: %v", err)
	}

	registry := s.RunnerRegistry()
	raw, err := json.Marshal(registry)
	if err != nil {
		t.Fatalf("marshal registry: %v", err)
	}
	for _, forbidden := range []string{"pid", "state", "lastError", "logSequence", "detail", "capabilities"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("registry leaked live field %q: %s", forbidden, raw)
		}
	}

	if issues := s.RestoreRegistry(registry); len(issues) != 0 {
		t.Fatalf("restore issues: %#v", issues)
	}
	for _, id := range []string{"main", "embedding", "reranking", "LM-D-1"} {
		runner, ok := s.Runner(id)
		if !ok {
			t.Fatalf("restored runner %q missing", id)
		}
		if runner.State != StateCreated || runner.PID != 0 || runner.LastError != "" {
			t.Fatalf("restored managed runner %q = %#v", id, runner)
		}
	}
	if main, _ := s.Runner("main"); main.Device != "GPU.0" {
		t.Fatalf("restored device = %q", main.Device)
	}
	external, ok := s.Runner("external-main")
	if !ok || external.State != StateExternal {
		t.Fatalf("restored external = %#v, present=%t", external, ok)
	}
	if got := s.Snapshot().Routes; len(got) != 1 || got[RoleMain] != "external-main" {
		t.Fatalf("restored routes = %#v", got)
	}
	if got := s.Snapshot().SelectedRoutes[RoleDecision]; got != "LM-D-1" {
		t.Fatalf("restored decision pin = %q", got)
	}
}

func TestRunnerRegistryRestoresManagedExplicitSelectionWithoutProxyRoute(t *testing.T) {
	t.Parallel()

	modelPath := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	source := New(Config{DisableDefaultLiteRT: true})
	if _, err := source.CreateRunner(RunnerSpec{
		ID: "managed-main", Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU,
		Executable: executable, ModelPath: modelPath, Host: "127.0.0.1", Port: 9711, Launch: true,
	}); err != nil {
		t.Fatalf("create managed runner: %v", err)
	}
	if _, err := source.RouteRunner(RoleMain, "managed-main"); err != nil {
		t.Fatalf("select managed runner: %v", err)
	}

	restored := New(Config{DisableDefaultLiteRT: true})
	if issues := restored.RestoreRegistry(source.RunnerRegistry()); len(issues) != 0 {
		t.Fatalf("restore issues: %#v", issues)
	}
	if got := restored.Snapshot().Routes; len(got) != 0 {
		t.Fatalf("created managed runner must not restore active route: %#v", got)
	}
	if got := restored.RunnerRegistry().Routes[RoleMain]; got != "managed-main" {
		t.Fatalf("restored selection = %q, want managed-main", got)
	}

	restored.mu.Lock()
	managed := restored.runners["managed-main"]
	managed.snapshot.State = StateRunning
	restored.applyRouteForRecordLocked(managed)
	if got := restored.routes[RoleMain]; got != "managed-main" {
		restored.mu.Unlock()
		t.Fatalf("selected runner route after start = %q, want managed-main", got)
	}
	restored.mu.Unlock()

	if _, err := restored.CreateRunner(RunnerSpec{
		ID: "external-main", Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU,
		Host: "127.0.0.1", Port: 9712, Launch: false, Upstream: "http://127.0.0.1:9712",
	}); err != nil {
		t.Fatalf("create external replacement: %v", err)
	}
	if _, err := restored.RouteRunner(RoleMain, "external-main"); err != nil {
		t.Fatalf("select external replacement: %v", err)
	}
	restored.mu.Lock()
	restored.applyRouteForRecordLocked(managed)
	if got := restored.routes[RoleMain]; got != "external-main" {
		restored.mu.Unlock()
		t.Fatalf("managed start stole explicit replacement route = %q", got)
	}
	restored.mu.Unlock()
}

func TestRunnerRegistryRestoreRetainsInvalidAndMissingArtifactsAsUnavailable(t *testing.T) {
	t.Parallel()

	s := New(Config{DisableDefaultLiteRT: true})
	issues := s.RestoreRegistry(RunnerRegistry{
		Version: RunnerRegistryVersion,
		Runners: []RunnerDefinition{
			{ID: "invalid", Runtime: RuntimeLlamaCPP, Role: "unknown", Backend: BackendCPU, Host: "127.0.0.1", Port: 9711, Launch: true},
			{ID: "missing", Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU, Executable: filepath.Join(t.TempDir(), "missing-runner"), ModelPath: filepath.Join(t.TempDir(), "missing-model.gguf"), Host: "127.0.0.1", Port: 9712, Launch: true},
		},
	})
	if len(issues) != 2 {
		t.Fatalf("restore issues = %#v, want 2", issues)
	}
	for _, id := range []string{"invalid", "missing"} {
		runner, ok := s.Runner(id)
		if !ok || runner.State != StateUnavailable || runner.LastError == "" {
			t.Fatalf("unavailable runner %q = %#v, present=%t", id, runner, ok)
		}
	}
	if got := s.Snapshot().Routes; len(got) != 0 {
		t.Fatalf("unavailable runners must not restore routes: %#v", got)
	}
}

func TestRunnerRegistryDropsClosedDefinitionWithoutRemovingReplacementRoute(t *testing.T) {
	t.Parallel()

	s := New(Config{DisableDefaultLiteRT: true})
	for _, id := range []string{"first", "second"} {
		if _, err := s.CreateRunner(RunnerSpec{
			ID: id, Runtime: RuntimeLlamaCPP, Role: RoleMain, Backend: BackendCPU,
			Host: "127.0.0.1", Port: 9721, Launch: false, Upstream: "http://127.0.0.1:9721",
		}); err != nil {
			t.Fatalf("create %q: %v", id, err)
		}
	}
	if _, err := s.RouteRunner(RoleMain, "first"); err != nil {
		t.Fatalf("route first: %v", err)
	}
	if _, err := s.CloseRunner(context.Background(), "second"); err != nil {
		t.Fatalf("close second: %v", err)
	}
	registry := s.RunnerRegistry()
	if len(registry.Runners) != 1 || registry.Runners[0].ID != "first" {
		t.Fatalf("registry runners = %#v", registry.Runners)
	}
	if registry.Routes[RoleMain] != "first" {
		t.Fatalf("registry routes = %#v", registry.Routes)
	}
}
