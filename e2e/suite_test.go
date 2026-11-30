package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

func fixtureSHA256(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func runtimeBackendRevisionTestRepo(t *testing.T) (string, string) {
	t.Helper()
	repoRoot := t.TempDir()
	runRuntimeBackendRevisionGit(t, repoRoot, "init", "--quiet")
	writeRuntimeBackendRevisionFile(t, repoRoot, ".gitignore", "ignored/\n")
	writeRuntimeBackendRevisionFile(t, repoRoot, "tracked.txt", "baseline\n")
	runRuntimeBackendRevisionGit(t, repoRoot, "add", ".gitignore", "tracked.txt")
	runRuntimeBackendRevisionGit(
		t,
		repoRoot,
		"-c", "user.name=g0liteLLaMa E2E",
		"-c", "user.email=e2e@example.invalid",
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", "baseline",
	)
	head := strings.TrimSpace(runRuntimeBackendRevisionGit(t, repoRoot, "rev-parse", "HEAD"))
	return repoRoot, head
}

func runRuntimeBackendRevisionGit(t *testing.T, repoRoot string, arguments ...string) string {
	t.Helper()
	commandArguments := append([]string{"-C", repoRoot}, arguments...)
	output, err := exec.Command("git", commandArguments...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(arguments, " "), err, output)
	}
	return string(output)
}

func writeRuntimeBackendRevisionFile(t *testing.T, repoRoot, path, content string) {
	t.Helper()
	absolutePath := filepath.Join(repoRoot, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(absolutePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(absolutePath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeBackendRepositoryRevisionReturnsCleanHEAD(t *testing.T) {
	t.Parallel()
	repoRoot, head := runtimeBackendRevisionTestRepo(t)
	if got := runtimeBackendRepositoryRevision(repoRoot); got != head {
		t.Fatalf("clean repository revision = %q, want HEAD %q", got, head)
	}
}

func TestRuntimeBackendRepositoryRevisionChangesWithTrackedDiff(t *testing.T) {
	t.Parallel()
	repoRoot, head := runtimeBackendRevisionTestRepo(t)
	writeRuntimeBackendRevisionFile(t, repoRoot, "tracked.txt", "first change\n")
	first := runtimeBackendRepositoryRevision(repoRoot)
	if !strings.HasPrefix(first, head+"+dirty.") || len(first) != len(head)+len("+dirty.")+sha256.Size*2 {
		t.Fatalf("tracked dirty repository revision = %q", first)
	}
	writeRuntimeBackendRevisionFile(t, repoRoot, "tracked.txt", "second change\n")
	if second := runtimeBackendRepositoryRevision(repoRoot); second == first {
		t.Fatalf("tracked content change retained repository revision %q", first)
	}
}

func TestRuntimeBackendRepositoryRevisionChangesWithUntrackedContentAndPath(t *testing.T) {
	t.Parallel()
	repoRoot, _ := runtimeBackendRevisionTestRepo(t)
	writeRuntimeBackendRevisionFile(t, repoRoot, "candidate-a.txt", "first\n")
	first := runtimeBackendRepositoryRevision(repoRoot)
	writeRuntimeBackendRevisionFile(t, repoRoot, "candidate-a.txt", "second\n")
	second := runtimeBackendRepositoryRevision(repoRoot)
	if second == first {
		t.Fatalf("untracked content change retained repository revision %q", first)
	}
	if err := os.Rename(filepath.Join(repoRoot, "candidate-a.txt"), filepath.Join(repoRoot, "candidate-b.txt")); err != nil {
		t.Fatal(err)
	}
	if third := runtimeBackendRepositoryRevision(repoRoot); third == second {
		t.Fatalf("untracked path change retained repository revision %q", second)
	}
}

func TestRuntimeBackendRepositoryRevisionIsStableForDirtyTree(t *testing.T) {
	t.Parallel()
	repoRoot, _ := runtimeBackendRevisionTestRepo(t)
	writeRuntimeBackendRevisionFile(t, repoRoot, "tracked.txt", "changed\n")
	writeRuntimeBackendRevisionFile(t, repoRoot, "z-last.txt", "z\n")
	writeRuntimeBackendRevisionFile(t, repoRoot, "a-first.txt", "a\n")
	want := runtimeBackendRepositoryRevision(repoRoot)
	for range 5 {
		if got := runtimeBackendRepositoryRevision(repoRoot); got != want {
			t.Fatalf("repeated dirty repository revision = %q, want %q", got, want)
		}
	}
}

func TestRuntimeBackendRepositoryRevisionExcludesIgnoredFiles(t *testing.T) {
	t.Parallel()
	repoRoot, head := runtimeBackendRevisionTestRepo(t)
	writeRuntimeBackendRevisionFile(t, repoRoot, "ignored/cache.bin", "first\n")
	if got := runtimeBackendRepositoryRevision(repoRoot); got != head {
		t.Fatalf("ignored file changed clean repository revision to %q", got)
	}
	writeRuntimeBackendRevisionFile(t, repoRoot, "ignored/cache.bin", "second\n")
	if got := runtimeBackendRepositoryRevision(repoRoot); got != head {
		t.Fatalf("ignored content changed clean repository revision to %q", got)
	}
}

func setRuntimeBackendFixture(t *testing.T, configPath, runtimeName, backend, model, executable string, working bool) {
	t.Helper()
	if !working {
		if err := runtimeconfig.SetBackendWorking(configPath, runtimeName, backend, false); err != nil {
			t.Fatalf("set diagnostic backend %s/%s: %v", runtimeName, backend, err)
		}
		return
	}
	if runtimeName != "litert" {
		if err := runtimeconfig.SetBackendResult(configPath, runtimeName, backend, runtimeconfig.BackendResult{
			Working: true, Command: executable + " probe --backend=" + backend,
			Model: model, RuntimeExecutable: executable, Tested: time.Now().UTC().Format(time.RFC3339),
			Output: "backend probe passed",
		}); err != nil {
			t.Fatalf("set diagnostic backend %s/%s: %v", runtimeName, backend, err)
		}
		return
	}
	if err := runtimeconfig.SetAuthoritativeBackendResult(configPath, runtimeName, backend, runtimeconfig.BackendResult{
		Working: true, Command: executable + " run fixture --backend=" + backend,
		Model: model, ModelID: filepath.Base(model), ModelSHA256: fixtureSHA256(t, model),
		RuntimeExecutable: executable, RuntimeSHA256: fixtureSHA256(t, executable),
		Protocol: "litert-run-v1", Tested: time.Now().UTC().Format(time.RFC3339), Output: "generated token",
		Modalities: []string{"text"}, ManagedRuntime: fixtureManagedIdentity(t, executable),
	}); err != nil {
		t.Fatalf("seal backend %s/%s: %v", runtimeName, backend, err)
	}
}

func writeLiteRTEvidenceFixture(t *testing.T, root string) (string, string) {
	t.Helper()
	model := filepath.Join(root, "models", "litert", "main", "fixture.litertlm")
	generation := filepath.ToSlash(filepath.Join(".generations", "litert-test", "generation-test"))
	target := filepath.Join(root, "litert-runtimes", filepath.FromSlash(generation))
	executable := filepath.Join(target, "bin", "litert-lm")
	for path, contents := range map[string]string{
		model: "model", executable: "#!/bin/sh\n",
		filepath.Join(target, ".complete.json"):                                                                    "generation receipt",
		filepath.Join(target, ".g0litellama-litert-compat.json"):                                                   "compatibility receipt",
		filepath.Join(target, "tool", "litert-lm", "lib", "python3.13", "site-packages", "litert_lm", "engine.py"): "upstream engine",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	selection := `{"schemaVersion":1,"candidate":"litert-test","generation":"` + generation + `"}`
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte(selection), 0o600); err != nil {
		t.Fatal(err)
	}
	return model, executable
}

func fixtureManagedIdentity(t *testing.T, executable string) *runtimeconfig.ManagedRuntimeIdentity {
	t.Helper()
	target := filepath.Dir(filepath.Dir(executable))
	candidate := filepath.Base(filepath.Dir(target))
	runtimeRoot := filepath.Dir(filepath.Dir(filepath.Dir(target)))
	generation, err := filepath.Rel(runtimeRoot, target)
	if err != nil {
		t.Fatal(err)
	}
	engines, err := filepath.Glob(filepath.Join(target, "tool", "litert-lm", "lib", "python*", "site-packages", "litert_lm", "engine.py"))
	if err != nil || len(engines) != 1 {
		t.Fatalf("managed engine fixture = %#v, %v", engines, err)
	}
	identity := func(path string) runtimeconfig.FileIdentity {
		return runtimeconfig.FileIdentity{Path: path, SHA256: fixtureSHA256(t, path)}
	}
	return &runtimeconfig.ManagedRuntimeIdentity{
		Candidate: candidate, Generation: filepath.ToSlash(generation),
		GenerationReceipt: identity(filepath.Join(target, ".complete.json")), PatchedEngine: identity(engines[0]),
		CompatibilityReceipt: identity(filepath.Join(target, ".g0litellama-litert-compat.json")),
		RuntimeVersion:       "0.20.0", APIVersion: "0.20.0", BuilderVersion: "0.20.0",
	}
}

func TestPlanRuntimeBackendCombosPrefersAcceleratorsOverCPU(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "runtime-config", "backends.json")
	model, executable := writeLiteRTEvidenceFixture(t, repoRoot)
	setRuntimeBackendFixture(t, configPath, "litert", "cpu", model, executable, true)
	setRuntimeBackendFixture(t, configPath, "litert", "gpu", model, executable, true)
	setRuntimeBackendFixture(t, configPath, "llamacpp", "cpu", "models/llamacpp/main/model.gguf", "/fixtures/llama-server", true)
	setRuntimeBackendFixture(t, configPath, "llamacpp", "metal", "models/llamacpp/main/model.gguf", "/fixtures/llama-server", true)

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{RepoRoot: repoRoot, BackendConfigPath: configPath})
	if err != nil {
		t.Fatal(err)
	}
	for _, combo := range plan.Combos {
		if combo.ConfigBackend == "cpu" {
			t.Fatalf("plan includes CPU despite working accelerator: %#v", plan.Combos)
		}
	}
	want := []string{"litert/gpu/main", "llamacpp/metal/embedding", "llamacpp/metal/main", "llamacpp/metal/reranking"}
	if len(plan.Combos) != len(want) {
		t.Fatalf("combo count = %d, want %d: %#v", len(plan.Combos), len(want), plan.Combos)
	}
	for index, combo := range plan.Combos {
		if combo.Name() != want[index] {
			t.Fatalf("combo %d = %q, want %q", index, combo.Name(), want[index])
		}
	}
}

func TestPlanRuntimeBackendCombosReportsMissingConfigSkip(t *testing.T) {
	t.Parallel()

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          t.TempDir(),
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}
	if plan.ReadyCount() != 0 {
		t.Fatalf("ready combo count = %d, want 0", plan.ReadyCount())
	}
	if !strings.Contains(plan.SkipReason(), "backend config not found") {
		t.Fatalf("skip reason = %q, want missing backend config detail", plan.SkipReason())
	}
}

func TestPlanRuntimeBackendCombosDoesNotOverrideSelectedManagedLiteRTFromEnvironment(t *testing.T) {
	repoRoot := t.TempDir()
	installer := newLiteRTFixtureInstaller(t, repoRoot)
	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatal(err)
	}
	selected, err := installer.SelectedLiteRT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	evidenceExecutable := selected.Executable
	model := filepath.Join(repoRoot, "models", "litert", "main", "fixture.litertlm")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(repoRoot, "runtime-config", "backends.json")
	if err := runtimeconfig.SetAuthoritativeBackendResult(configPath, "litert", "cpu", runtimeconfig.BackendResult{
		Working: true, Command: "probe", Model: model, ModelID: "fixture",
		ModelSHA256: fixtureSHA256(t, model), RuntimeExecutable: evidenceExecutable,
		RuntimeSHA256: fixtureSHA256(t, evidenceExecutable), Protocol: "litert-run-v1",
		Tested: time.Now().UTC().Format(time.RFC3339), Output: "generated token",
		Modalities: []string{"text"}, ManagedRuntime: fixtureManagedIdentity(t, evidenceExecutable),
	}); err != nil {
		t.Fatal(err)
	}

	managedRoot := filepath.Join(repoRoot, "litert-runtimes")
	rogue := filepath.Join(managedRoot, "rogue", "bin", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(rogue), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rogue, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LITERT_RUNTIME", "rogue")
	t.Setenv("LITERT_LM_BIN", rogue)

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot: repoRoot, BackendConfigPath: configPath, LiteRTRuntimeRoot: managedRoot, liteRTInstaller: installer,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ReadyCount() != 1 || len(plan.Combos) != 1 || plan.Combos[0].Executable != evidenceExecutable {
		t.Fatalf("environment overrode the selected managed runtime: %#v", plan)
	}
}

func TestPlanRuntimeBackendCombosUsesConfiguredLiteRTExecutableWithoutLocalSelection(t *testing.T) {
	runtimeRoot := t.TempDir()
	model, executable := writeLiteRTEvidenceFixture(t, runtimeRoot)
	configPath := filepath.Join(runtimeRoot, "runtime-config", "backends.json")
	setRuntimeBackendFixture(t, configPath, "litert", "cpu", model, executable, true)

	repoRoot := t.TempDir()
	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot: repoRoot, BackendConfigPath: configPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ReadyCount() != 1 || len(plan.Combos) != 1 {
		t.Fatalf("configured runtime plan = %#v, want one ready combo", plan)
	}
	if plan.Combos[0].Executable != executable {
		t.Fatalf("configured executable = %q, want %q", plan.Combos[0].Executable, executable)
	}
}

func TestPlanRuntimeBackendCombosUsesSelectedImmutableLiteRTGeneration(t *testing.T) {
	repoRoot := t.TempDir()
	installer := newLiteRTFixtureInstaller(t, repoRoot)
	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatal(err)
	}
	selected, err := installer.SelectedLiteRT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	generation := filepath.Dir(filepath.Dir(selected.Executable))
	if _, err := os.Stat(filepath.Join(generation, ".complete.json")); err != nil {
		t.Fatalf("immutable generation completion receipt: %v", err)
	}
	selectionData, err := os.ReadFile(filepath.Join(repoRoot, "litert-runtimes", ".selected"))
	if err != nil || !json.Valid(selectionData) {
		t.Fatalf("managed selection JSON = %q, %v", selectionData, err)
	}

	model := filepath.Join(repoRoot, "models", "litert", "main", "fixture.litertlm")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(repoRoot, "runtime-config", "backends.json")
	setRuntimeBackendFixture(t, configPath, "litert", "cpu", model, selected.Executable, true)

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot: repoRoot, BackendConfigPath: configPath, liteRTInstaller: installer,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ReadyCount() != 1 || plan.Combos[0].Executable != selected.Executable {
		t.Fatalf("selected generation plan = %#v", plan)
	}
}

func newLiteRTFixtureInstaller(t *testing.T, root string) *runtimeinstaller.Installer {
	t.Helper()
	source := []byte("before engine creation\n")
	sourcePaths := []string{
		"python/litert_lm/engine.py",
		"python/litert_lm_cli/config_schema.json",
		"python/litert_lm_cli/config.py",
		"python/litert_lm_cli/commands/serve/util.py",
		"python/litert_lm/embedding_engine.py",
		"python/litert_lm_cli/commands/serve/openai_embeddings.py",
	}
	installedModulePaths := []string{
		"litert_lm/engine.py",
		"litert_lm_cli/config_schema.json",
		"litert_lm_cli/config.py",
		"litert_lm_cli/commands/serve/util.py",
		"litert_lm/embedding_engine.py",
		"litert_lm_cli/commands/serve/openai_embeddings.py",
	}
	modules := make([]map[string]any, len(sourcePaths))
	for index := range sourcePaths {
		modules[index] = map[string]any{
			"sourcePath":          sourcePaths[index],
			"installedModulePath": installedModulePaths[index],
			"sha256":              fmt.Sprintf("%x", sha256.Sum256(source)),
		}
	}
	contract, err := json.Marshal(map[string]any{
		"schemaVersion": 3, "packageVersion": "0.20.0",
		"upstreamCommit": "95df4c2a932b4917ace66fcfef6c154e8d2a6699",
		"modules":        modules,
	})
	if err != nil {
		t.Fatal(err)
	}
	return runtimeinstaller.New(runtimeinstaller.Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			var target, binDir string
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_DIR=") {
					target = filepath.Dir(strings.TrimPrefix(item, "UV_TOOL_DIR="))
				}
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir = strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
				}
			}
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				return err
			}
			for _, module := range installedModulePaths {
				path := filepath.Join(target, "tool", "litert-lm", "lib", "python3.13", "site-packages", filepath.FromSlash(module))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(path, source, 0o644); err != nil {
					return err
				}
			}
			return nil
		},
		InspectCommand: func(_ context.Context, _ string, args []string, _ []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "litert-lm, version 0.20.0\n", nil
			}
			return "litert-lm-api=0.20.0\nlitert-lm-builder=0.20.0\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
		},
	})
}

func TestPlanRuntimeBackendCombosEnumeratesWorkingCombosWithSkipReasons(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "native", "runtime-config", "backends.json")
	model, executable := writeLiteRTEvidenceFixture(t, repoRoot)
	setRuntimeBackendFixture(t, configPath, "litert", "cpu", model, executable, true)
	setRuntimeBackendFixture(t, configPath, "litert", "gpu", "", "", false)
	setRuntimeBackendFixture(t, configPath, "llamacpp", "cuda13", "models/llamacpp/main/model.gguf", "/fixtures/llama-server", true)

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          repoRoot,
		BackendConfigPath: configPath,
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}

	if len(plan.Combos) != 4 {
		t.Fatalf("plan combos = %#v, want four working combos", plan.Combos)
	}
	if got := plan.Combos[0].Name(); got != "litert/cpu/main" {
		t.Fatalf("first combo name = %q", got)
	}
	if plan.Combos[0].SkipReason != "" || plan.Combos[0].Executable != executable {
		t.Fatalf("litert configured executable was not ready: %#v", plan.Combos[0])
	}
	if got := plan.Combos[1].Name(); got != "llamacpp/cuda13/embedding" {
		t.Fatalf("second combo name = %q", got)
	}
	if plan.Combos[1].SkipReason == "" {
		t.Fatal("llama embedding combo should report a missing prerequisite")
	}
	if got := plan.Combos[2].Name(); got != "llamacpp/cuda13/main" {
		t.Fatalf("third combo name = %q", got)
	}
	if got := plan.Combos[3].Name(); got != "llamacpp/cuda13/reranking" {
		t.Fatalf("fourth combo name = %q", got)
	}
	if plan.ReadyCount() != 1 {
		t.Fatalf("ready combo count = %d, want 1", plan.ReadyCount())
	}
}

func TestPlanRuntimeBackendCombosMarksReadyComboWhenPrerequisitesExist(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "native", "runtime-config", "backends.json")
	modelPath := filepath.Join(repoRoot, "models", "litert", "main", "gemma-4-E2B-it.litertlm")
	if err := os.MkdirAll(filepath.Dir(modelPath), 0o755); err != nil {
		t.Fatalf("create model directory: %v", err)
	}
	if err := os.WriteFile(modelPath, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write model: %v", err)
	}
	modelCatalog := catalog.NewDefault(
		filepath.Join(repoRoot, "models"),
		catalog.WithEntrySHA256("gemma4-litert", "1eec943f3fbf69947176e7c711415ad88a08184169f72cd31dca0ab071e14939"),
	)
	executable := filepath.Join(t.TempDir(), "litert-lm")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
	_, evidenceExecutable := writeLiteRTEvidenceFixture(t, repoRoot)
	setRuntimeBackendFixture(t, configPath, "litert", "cpu", modelPath, evidenceExecutable, true)

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:           repoRoot,
		RepositoryRevision: "test-revision",
		BackendConfigPath:  configPath,
		ModelCatalog:       modelCatalog,
		LiteRTExecutable:   executable,
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}
	if plan.ReadyCount() != 1 {
		t.Fatalf("ready combo count = %d, want 1", plan.ReadyCount())
	}
	if plan.Combos[0].SkipReason != "" {
		t.Fatalf("ready combo skip reason = %q, want empty", plan.Combos[0].SkipReason)
	}
	if plan.Combos[0].Executable != evidenceExecutable {
		t.Fatalf("combo executable = %q, want configured %q", plan.Combos[0].Executable, evidenceExecutable)
	}
	if plan.Combos[0].RepositoryRevision != "test-revision" {
		t.Fatalf("combo repository revision = %q", plan.Combos[0].RepositoryRevision)
	}
}

func TestPlanRuntimeBackendCombosFallsBackWhenConfigOmitsExecutable(t *testing.T) {
	repoRoot := t.TempDir()
	configPath := filepath.Join(repoRoot, "runtime-config", "backends.json")
	model := filepath.Join(repoRoot, "models", "llamacpp", "main", "model.gguf")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runtimeconfig.SetBackendResult(configPath, "llamacpp", "metal", runtimeconfig.BackendResult{
		Working: true, Model: model, Tested: time.Now().UTC().Format(time.RFC3339), Output: "version probe passed",
	}); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "llama-server")
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	if err := os.WriteFile(executable, []byte("executable"), 0o755); err != nil {
		t.Fatal(err)
	}

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot: repoRoot, BackendConfigPath: configPath, LlamaExecutable: executable,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Combos) != 3 {
		t.Fatalf("fallback plan = %#v, want three llama roles", plan)
	}
	for _, combo := range plan.Combos {
		if combo.Executable != executable {
			t.Fatalf("%s executable = %q, want fallback %q", combo.Name(), combo.Executable, executable)
		}
	}
}

func TestConfiguredRuntimeExecutableValidatesRuntimePathAndVersion(t *testing.T) {
	root := t.TempDir()
	litertName := "litert-lm"
	llamaName := "llama-server"
	if runtime.GOOS == "windows" {
		litertName += ".exe"
		llamaName += ".exe"
	}
	litertExecutable := filepath.Join(root, "valid", litertName)
	llamaExecutable := filepath.Join(root, "valid", llamaName)
	if err := os.MkdirAll(filepath.Dir(litertExecutable), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{litertExecutable, llamaExecutable} {
		if err := os.WriteFile(path, []byte("executable"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	validIdentity := runtimeconfig.ManagedRuntimeIdentity{
		RuntimeVersion: "0.20.0", APIVersion: "0.20.0", BuilderVersion: "0.20.0",
	}
	validResult := func(path string) runtimeconfig.BackendResult {
		identity := validIdentity
		return runtimeconfig.BackendResult{RuntimeExecutable: path, ManagedRuntime: &identity}
	}
	if executable, reason, configured := configuredRuntimeExecutable("litert", validResult(litertExecutable)); !configured || reason != "" || executable != litertExecutable {
		t.Fatalf("valid configured executable = %q, %q, %t", executable, reason, configured)
	}

	t.Run("missing path", func(t *testing.T) {
		result := validResult(filepath.Join(root, "missing", litertName))
		if _, reason, configured := configuredRuntimeExecutable("litert", result); !configured || !strings.Contains(reason, "unavailable") {
			t.Fatalf("missing path validation = %q, %t", reason, configured)
		}
		if executable, reason := runtimeExecutableForCombo("litert", result, litertExecutable); executable != "" || reason == "" {
			t.Fatalf("invalid configured path used fallback: executable=%q reason=%q", executable, reason)
		}
	})
	t.Run("directory", func(t *testing.T) {
		path := filepath.Join(root, "directory", litertName)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, reason, _ := configuredRuntimeExecutable("litert", validResult(path)); !strings.Contains(reason, "regular file") {
			t.Fatalf("directory validation = %q", reason)
		}
	})
	t.Run("non executable", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows does not use Unix execute permission bits")
		}
		path := filepath.Join(root, "non-executable", litertName)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("not executable"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, reason, _ := configuredRuntimeExecutable("litert", validResult(path)); !strings.Contains(reason, "executable regular file") {
			t.Fatalf("non-executable validation = %q", reason)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		target := filepath.Join(root, "symlink-target", litertName)
		link := filepath.Join(root, "symlink", litertName)
		for _, directory := range []string{filepath.Dir(target), filepath.Dir(link)} {
			if err := os.MkdirAll(directory, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(target, []byte("executable"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("create symlink: %v", err)
		}
		if executable, reason, configured := configuredRuntimeExecutable("litert", validResult(link)); !configured || reason != "" || executable != link {
			t.Fatalf("symlink validation = %q, %q, %t", executable, reason, configured)
		}
	})
	t.Run("platform name", func(t *testing.T) {
		if _, reason, _ := configuredRuntimeExecutable("litert", validResult(llamaExecutable)); !strings.Contains(reason, "this platform") {
			t.Fatalf("platform validation = %q", reason)
		}
	})
	t.Run("absolute path", func(t *testing.T) {
		if _, reason, _ := configuredRuntimeExecutable("litert", validResult(litertName)); !strings.Contains(reason, "absolute path") {
			t.Fatalf("absolute-path validation = %q", reason)
		}
	})

	versionTests := map[string]runtimeconfig.ManagedRuntimeIdentity{
		"previous release": {RuntimeVersion: "0.18.1", APIVersion: "0.18.1", BuilderVersion: "0.18.1"},
		"runtime":          {RuntimeVersion: "0.14.0", APIVersion: "0.20.0", BuilderVersion: "0.20.0"},
		"api":              {RuntimeVersion: "0.20.0", APIVersion: "0.14.0", BuilderVersion: "0.20.0"},
		"builder":          {RuntimeVersion: "0.20.0", APIVersion: "0.20.0", BuilderVersion: "0.14.0"},
	}
	for name, identity := range versionTests {
		t.Run(name+" version", func(t *testing.T) {
			result := runtimeconfig.BackendResult{RuntimeExecutable: litertExecutable, ManagedRuntime: &identity}
			if _, reason, configured := configuredRuntimeExecutable("litert", result); !configured || !strings.Contains(reason, "validated 0.20.0") {
				t.Fatalf("version validation = %q, %t", reason, configured)
			}
		})
	}

	llamaConfigured := runtimeconfig.BackendResult{RuntimeExecutable: llamaExecutable}
	if executable, reason, configured := configuredRuntimeExecutable("llamacpp", llamaConfigured); configured || executable != "" || reason != "" {
		t.Fatalf("unsealed llama executable became authoritative: %q, %q, %t", executable, reason, configured)
	}
	if executable, reason := runtimeExecutableForCombo("llamacpp", llamaConfigured, llamaExecutable); executable != llamaExecutable || reason != "" {
		t.Fatalf("llama fallback = %q, %q", executable, reason)
	}
}

func TestPlanRuntimeBackendCombosPrefersConfiguredModel(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	configuredModelRelative := filepath.Join("custom", "configured.litertlm")
	configuredModel := filepath.Join(repoRoot, configuredModelRelative)
	if err := os.MkdirAll(filepath.Dir(configuredModel), 0o755); err != nil {
		t.Fatalf("create configured model directory: %v", err)
	}
	if err := os.WriteFile(configuredModel, []byte("configured model"), 0o644); err != nil {
		t.Fatalf("write configured model: %v", err)
	}
	catalogModel := filepath.Join(repoRoot, "models", "litert", "main", "gemma-4-E2B-it.litertlm")
	if err := os.MkdirAll(filepath.Dir(catalogModel), 0o755); err != nil {
		t.Fatalf("create catalog model directory: %v", err)
	}
	if err := os.WriteFile(catalogModel, []byte("catalog model"), 0o644); err != nil {
		t.Fatalf("write catalog model: %v", err)
	}

	configPath := filepath.Join(repoRoot, "native", "runtime-config", "backends.json")
	executable := filepath.Join(t.TempDir(), "litert-lm")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
	_, evidenceExecutable := writeLiteRTEvidenceFixture(t, repoRoot)
	setRuntimeBackendFixture(t, configPath, "litert", "cpu", configuredModel, evidenceExecutable, true)

	plan, err := PlanRuntimeBackendCombos(SuiteOptions{
		RepoRoot:          repoRoot,
		BackendConfigPath: configPath,
		LiteRTExecutable:  executable,
	})
	if err != nil {
		t.Fatalf("plan runtime backend combos: %v", err)
	}
	if plan.ReadyCount() != 1 {
		t.Fatalf("ready combo count = %d, want 1", plan.ReadyCount())
	}
	if got := plan.Combos[0].ModelPath; got != configuredModel {
		t.Fatalf("combo model path = %q, want configured model %q", got, configuredModel)
	}
	if plan.Combos[0].ModelID == "" {
		t.Fatal("configured model combo should keep a non-empty model id")
	}
}

func TestRuntimeBackendCommandDisablesLlamaReasoning(t *testing.T) {
	t.Parallel()

	command := runtimeBackendCommand(RuntimeBackendCombo{
		Runtime:       "llamacpp",
		ConfigBackend: "metal",
		RunnerBackend: "metal",
		Role:          "main",
		ModelID:       "qwen35-08b-gguf",
		ModelPath:     "/models/qwen.gguf",
		Executable:    "/bin/llama-server",
	}, "127.0.0.1", 9482)

	if !stringSliceContainsSequence(command, "--reasoning", "off") {
		t.Fatalf("command = %#v, want --reasoning off", command)
	}
	if !stringSliceContainsSequence(command, "--n-gpu-layers", "999") {
		t.Fatalf("command = %#v, want metal GPU offload", command)
	}
}

func TestLiteRTBackendProbeCommandUsesSelectedBackendAndExactSentinel(t *testing.T) {
	t.Parallel()

	command := liteRTBackendProbeCommand(context.Background(), RuntimeBackendCombo{
		Runtime:       "litert",
		ConfigBackend: "gpu",
		ModelID:       "gemma4-litert",
		Executable:    "/bin/litert-lm",
	})

	if !stringSliceContainsSequence(command.Args, "run", "gemma4-litert", "--backend=gpu", "--max-num-tokens=16384") ||
		!slices.Contains(command.Args, "--prompt=Reply with exactly G0LITELLAMA_PROBE_OK") ||
		!slices.Contains(command.Args, "--cache=disk") {
		t.Fatalf("command = %#v, want selected GPU backend and exact bounded sentinel", command.Args)
	}
	for _, argument := range command.Args {
		if strings.HasPrefix(argument, "--config") || strings.HasPrefix(argument, "--cache-dir") {
			t.Fatalf("external probe command patched managed-only setting: %#v", command.Args)
		}
	}
	if slices.Contains(command.Args, "--verbose") {
		t.Fatalf("GPU probe command unexpectedly enabled verbose output: %#v", command.Args)
	}
	npuCommand := liteRTBackendProbeCommand(context.Background(), RuntimeBackendCombo{
		ConfigBackend: "npu",
		RunnerBackend: "npu",
		ModelID:       "gemma4-litert",
		Executable:    "/bin/litert-lm",
	})
	if !slices.Contains(npuCommand.Args, "--verbose") {
		t.Fatalf("NPU probe command lacks runtime device logging: %#v", npuCommand.Args)
	}
}

func TestLiteRTNPUProbeCommandProducesSupportedRuntimeProof(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is Unix-specific")
	}
	executable := filepath.Join(t.TempDir(), "litert-lm")
	script := `#!/bin/sh
if [ "$1" != "run" ]; then
  exit 8
fi
backend=
verbose=
prompt=
for argument in "$@"; do
  case "$argument" in
    '--backend=npu') backend=1 ;;
    '--verbose') verbose=1 ;;
    '--prompt=Reply with exactly G0LITELLAMA_PROBE_OK') prompt=1 ;;
  esac
done
if [ "$backend$verbose$prompt" != "111" ]; then
  printf 'unexpected NPU probe arguments: %s\n' "$*" >&2
  exit 9
fi
printf '%s\n' \
  'INFO: [invocation_context.cc:200] Using Intel OpenVINO device: NPU' \
  'G0LITELLAMA_PROBE_OK'
`
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	command := liteRTBackendProbeCommand(context.Background(), RuntimeBackendCombo{
		ConfigBackend: "npu",
		RunnerBackend: "npu",
		ModelID:       "gemma4-litert",
		Executable:    executable,
	})
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("execute generated NPU probe command: %v: %s", err, output)
	}
	response := strings.TrimSpace(string(output))
	if strings.Contains(response, "Custom NPU execution latency stats:") {
		t.Fatal("generated NPU probe relied on debug-only executor logging")
	}
	hardware := `{"FriendlyName":"Intel(R) AI Boost","InstanceId":"PCI\\VEN_8086&DEV_7D1D","Status":"OK"}`
	if err := validateLiteRTNPUPhysicalEvidence(
		response,
		hardware,
		liteRTNPURuntimeDeviceProof(response, hardware),
	); err != nil {
		t.Fatalf("generated NPU probe runtime proof: %v", err)
	}
}

func TestLiteRTBackendProbeOutputRequiresExactSentinel(t *testing.T) {
	t.Parallel()
	if err := validateLiteRTBackendProbeOutput("G0LITELLAMA_PROBE_OK\n"); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{
		"OK",
		"OK.",
		"An error occurred: prompt was G0LITELLAMA_PROBE_OK",
		"G0LITELLAMA_PROBE_OK\nwarning",
	} {
		if err := validateLiteRTBackendProbeOutput(output); err == nil {
			t.Fatalf("output %q passed exact sentinel validation", output)
		}
	}
}

func TestValidateLiteRTNPUPhysicalEvidenceRequiresDeviceAndRuntimeProof(t *testing.T) {
	hardware := `{"FriendlyName":"Intel(R) AI Boost","InstanceId":"PCI\\VEN_8086&DEV_7D1D","Status":"OK"}`
	dispatchLog := "INFO: [invocation_context.cc:200] " + liteRTOpenVINONPUDeviceLog
	response := strings.Join([]string{
		dispatchLog,
		liteRTBackendProbeSentinel,
	}, "\n")
	proof := liteRTNPURuntimeDeviceProof(response, hardware)
	if err := validateLiteRTNPUPhysicalEvidence(response, hardware, proof); err != nil {
		t.Fatalf("valid NPU physical evidence: %v", err)
	}
	configuredProof := strings.Join([]string{
		"configured OpenVINO NPU inference execution backend",
		`Device instance: PCI\VEN_8086&DEV_7D1D`,
		dispatchLog,
	}, "\n")
	amdRuntimeProof := strings.Join([]string{
		dispatchLog,
		"OpenVINO runtime device: AMD NPU",
		`Device instance: PCI\VEN_1002&DEV_1502`,
	}, "\n")
	nonIntelRuntimeProof := strings.Join([]string{
		dispatchLog,
		`Device instance: PCI\VEN_10DE&DEV_28B0`,
	}, "\n")
	debugOnlyProof := strings.Join([]string{
		"Custom NPU execution latency stats:",
		`OpenVINO runtime device instance: PCI\VEN_8086&DEV_7D1D`,
	}, "\n")

	tests := []struct {
		name     string
		response string
		hardware string
		proof    string
	}{
		{"configured label", response, `{"FriendlyName":"npu","InstanceId":"npu","Status":"configured"}`, proof},
		{"AMD PCI device", response, `{"FriendlyName":"AMD NPU","InstanceId":"PCI\\VEN_1002&DEV_1502","Status":"OK"}`, proof},
		{"generic success", liteRTBackendProbeSentinel, hardware, ""},
		{"missing instance ID", response, `{"FriendlyName":"Intel NPU","Status":"OK"}`, proof},
		{"missing exact dispatch marker", response, hardware, `OpenVINO NPU device PCI\VEN_8086&DEV_7D1D inference executed`},
		{"debug-only executor marker", response, hardware, debugOnlyProof},
		{"missing runtime vendor", response, hardware, dispatchLog},
		{"configured runtime", response, hardware, configuredProof},
		{"AMD runtime device", response, hardware, amdRuntimeProof},
		{"other runtime vendor", response, hardware, nonIntelRuntimeProof},
		{"CPU accelerator", response + "\nCpuAccelerator", hardware, proof},
		{"XNNPACK fallback", response + "\nXNNPACK", hardware, proof},
		{"CPU fallback", response + "\nCPU fallback", hardware, proof},
		{"CPU device", response + "\ndevice=CPU", hardware, proof},
		{"CPU proof", response, hardware, proof + "\ndevice=CPU"},
		{"XNNPACK proof", response, hardware, proof + "\nXNNPACK"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateLiteRTNPUPhysicalEvidence(test.response, test.hardware, test.proof); err == nil {
				t.Fatal("invalid NPU physical evidence was accepted")
			}
		})
	}
}

func TestHasLiteRTOpenVINONPUDeviceLogRequiresPinnedCompleteRecord(t *testing.T) {
	t.Parallel()
	record := "INFO: [invocation_context.cc:200] " + liteRTOpenVINONPUDeviceLog
	for _, proof := range []string{
		record,
		"startup\r\nINFO: [C:\\src\\litert\\vendors\\intel_openvino\\dispatch\\invocation_context.cc:200] " + liteRTOpenVINONPUDeviceLog + "\r\nshutdown",
	} {
		if !hasLiteRTOpenVINONPUDeviceLog(proof) {
			t.Fatalf("valid pinned LiteRT logger record was rejected: %q", proof)
		}
	}

	for _, proof := range []string{
		liteRTOpenVINONPUDeviceLog,
		"Expected marker: " + record,
		`"` + record + `"`,
		"prefix " + record,
		record + " selected",
		"model output: " + record,
		"INFO: [invocation_context.cc:200]  " + liteRTOpenVINONPUDeviceLog,
		"INFO: [invocation_context.cc:] " + liteRTOpenVINONPUDeviceLog,
		"INFO: [invocation_context.cc:200a] " + liteRTOpenVINONPUDeviceLog,
		"I0823 12:34:56.123456 4124 invocation_context.cc:200] " + liteRTOpenVINONPUDeviceLog,
	} {
		if hasLiteRTOpenVINONPUDeviceLog(proof) {
			t.Fatalf("non-record NPU marker was accepted: %q", proof)
		}
	}
}

func TestValidateLiteRTBackendProbeResponseAcceptsVerboseNPUProof(t *testing.T) {
	combo := RuntimeBackendCombo{ConfigBackend: "npu", RunnerBackend: "npu"}
	hardware := `{"FriendlyName":"Intel(R) AI Boost","InstanceId":"PCI\\VEN_8086&DEV_7D1D","Status":"OK"}`
	verbose := strings.Join([]string{
		"verbose startup",
		"INFO: [invocation_context.cc:200] " + liteRTOpenVINONPUDeviceLog,
		liteRTBackendProbeSentinel,
		"verbose shutdown",
	}, "\n")
	proof := liteRTNPURuntimeDeviceProof(verbose, hardware)
	if err := validateLiteRTBackendProbeResponse(combo, verbose, hardware, proof); err != nil {
		t.Fatalf("valid verbose NPU response: %v", err)
	}

	for _, response := range []string{
		liteRTOpenVINONPUDeviceLog + "\nDevice instance: PCI\\VEN_8086&DEV_7D1D",
		liteRTOpenVINONPUDeviceLog + "\nDevice instance: PCI\\VEN_8086&DEV_7D1D\nmodel returned " + liteRTBackendProbeSentinel + " successfully",
	} {
		if err := validateLiteRTBackendProbeResponse(combo, response, hardware, liteRTNPURuntimeDeviceProof(response, hardware)); err == nil {
			t.Fatalf("NPU response without an exact sentinel line passed: %q", response)
		}
	}
}

func TestRunRuntimeBackendComboRejectsDefaultCacheReceiptWithoutRevision(t *testing.T) {
	modelPath := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelPath, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, revision := range []string{"", " \t"} {
		_, err := RunRuntimeBackendCombo(context.Background(), RuntimeBackendCombo{
			Runtime:            "litert",
			RepositoryRevision: revision,
			ConfigBackend:      "gpu",
			RunnerBackend:      "gpu",
			ModelID:            "gemma4-litert",
			ModelPath:          modelPath,
		})
		if err == nil || !strings.Contains(err.Error(), "requires a repository revision") {
			t.Fatalf("missing repository revision %q error = %v", revision, err)
		}
	}
}

func TestLiteRTBackendProbeClassifiesFailuresAndPreservesProof(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is Unix-specific")
	}
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	modelID := "fixture"
	model := filepath.Join(root, "model.litertlm")
	registeredModel := filepath.Join(registry, modelID, "model.litertlm")
	if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{model, registeredModel} {
		if err := os.WriteFile(path, []byte("model"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LITERT_TEST_REGISTRY", registry)
	executable := filepath.Join(root, "litert-lm")
	script := `#!/bin/sh
if [ "$1" = "list" ]; then
  printf 'Listing models in: %s\nID SIZE MODIFIED\nfixture 1 MB now\n' "$LITERT_TEST_REGISTRY"
  exit 0
fi
if [ "$1" = "run" ]; then
  if [ "$LITERT_TEST_PROBE_MODE" = "inference-failure" ]; then
    printf 'inference failed\n' >&2
    exit 7
  fi
  if [ "$LITERT_TEST_PROBE_MODE" = "wrong-sentinel" ]; then
    printf 'OK.\n'
    exit 0
  fi
  printf 'G0LITELLAMA_PROBE_OK\n'
  exit 0
fi
exit 1
`
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	combo := RuntimeBackendCombo{
		Runtime: "litert", RepositoryRevision: "test-revision", ConfigBackend: "gpu", ModelID: modelID, ModelPath: model, Executable: executable,
		ConfigResult: runtimeconfig.BackendResult{ManagedRuntime: &runtimeconfig.ManagedRuntimeIdentity{Generation: "managed-generation"}},
	}
	proof, receipt, err := runLiteRTBackendProbe(context.Background(), combo)
	if err != nil {
		t.Fatal(err)
	}
	if receipt == nil || !strings.Contains(receipt.Classification, "direct/unsupervised") ||
		!strings.Contains(receipt.Classification, "selected managed generation managed-generation") ||
		!strings.Contains(receipt.Classification, "shares the isolated registry cache with the subsequent supervised runner") ||
		!slices.Contains(receipt.Command, "--cache=disk") {
		t.Fatalf("external probe receipt = %#v", receipt)
	}
	want := "LiteRT gpu real response: " + liteRTBackendProbeSentinel
	if proof != want {
		t.Fatalf("probe proof = %q, want %q", proof, want)
	}
	downstream := withRuntimeBackendProof(proof, errors.New("forced downstream failure"))
	if !strings.Contains(downstream.Error(), want) {
		t.Fatalf("downstream error = %q, want retained proof %q", downstream, want)
	}

	t.Setenv("LITERT_TEST_PROBE_MODE", "inference-failure")
	_, err = RunRuntimeBackendCombo(context.Background(), combo)
	if err == nil || !strings.Contains(err.Error(), "exit status 7") || strings.Contains(err.Error(), "inference did not return the exact success sentinel") {
		t.Fatalf("inference failure classification = %v", err)
	}

	t.Setenv("LITERT_TEST_PROBE_MODE", "wrong-sentinel")
	_, err = RunRuntimeBackendCombo(context.Background(), combo)
	if err == nil || !strings.Contains(err.Error(), "inference did not return the exact success sentinel") || strings.Contains(err.Error(), "exit status 7") {
		t.Fatalf("sentinel failure classification = %v", err)
	}
}

func TestRuntimeChatRequestDisablesThinking(t *testing.T) {
	t.Parallel()

	var payload map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"OK"}}]}`)
	}))
	t.Cleanup(upstream.Close)

	if _, err := postChatCompletion(context.Background(), upstream.Client(), upstream.URL, "gemma4-litert"); err != nil {
		t.Fatal(err)
	}
	if payload["thinking"] != false {
		t.Fatalf("thinking = %#v, want false", payload["thinking"])
	}
	kwargs, ok := payload["chat_template_kwargs"].(map[string]any)
	if !ok || kwargs["enable_thinking"] != false {
		t.Fatalf("chat_template_kwargs = %#v, want enable_thinking false", payload["chat_template_kwargs"])
	}
}

func TestRuntimeBackendCommandAddsRoleFlags(t *testing.T) {
	t.Parallel()

	embedding := runtimeBackendCommand(RuntimeBackendCombo{
		Runtime: "llamacpp", Role: "embedding", ModelID: "embedding", ModelPath: "/models/embedding.gguf", Executable: "/bin/llama-server",
	}, "127.0.0.1", 9482)
	if !stringSliceContainsSequence(embedding, "--embedding", "--pooling", "last") {
		t.Fatalf("embedding command = %#v, want embedding pooling last", embedding)
	}

	reranking := runtimeBackendCommand(RuntimeBackendCombo{
		Runtime: "llamacpp", Role: "reranking", ModelID: "reranker", ModelPath: "/models/reranker.gguf", Executable: "/bin/llama-server",
	}, "127.0.0.1", 9483)
	if !stringSliceContainsSequence(reranking, "--embedding", "--pooling", "rank", "--reranking") {
		t.Fatalf("reranking command = %#v, want reranking flags", reranking)
	}
}

func stringSliceContainsSequence(values []string, want ...string) bool {
	if len(want) == 0 || len(values) < len(want) {
		return false
	}
	for index := 0; index <= len(values)-len(want); index++ {
		matches := true
		for offset := range want {
			if values[index+offset] != want[offset] {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}
