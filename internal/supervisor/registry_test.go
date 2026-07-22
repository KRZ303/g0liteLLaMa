package supervisor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	} {
		if _, err := s.CreateRunner(spec); err != nil {
			t.Fatalf("create %q: %v", spec.ID, err)
		}
	}
	if _, err := s.RouteRunner(RoleMain, "external-main"); err != nil {
		t.Fatalf("route external main: %v", err)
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
	for _, id := range []string{"main", "embedding", "reranking"} {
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
