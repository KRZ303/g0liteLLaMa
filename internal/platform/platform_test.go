package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBackendEvidenceForRunningRuntimeEnablesLiteRTBackends(t *testing.T) {
	t.Parallel()

	evidence := BackendEvidenceForRuntime("running")

	assertBackendEvidence(t, evidence, "cpu", "available")
	assertBackendEvidence(t, evidence, "gpu", "available")
	assertBackendEvidence(t, evidence, "npu", "available")
	assertBackendEvidence(t, evidence, "cuda", "not-a-litert-backend")
}

func TestBackendEvidenceForUnavailableRuntimeDisablesLiteRTBackends(t *testing.T) {
	t.Parallel()

	evidence := BackendEvidenceForRuntime("unavailable")

	assertBackendEvidence(t, evidence, "cpu", "unavailable")
	assertBackendEvidence(t, evidence, "gpu", "unavailable")
	assertBackendEvidence(t, evidence, "npu", "unavailable")
	assertBackendEvidence(t, evidence, "cuda", "not-a-litert-backend")
}

func TestBackendEvidenceFromModelIDsUsesAdvertisedServerBackends(t *testing.T) {
	t.Parallel()

	evidence := BackendEvidenceFromModelIDs(
		"gemma4-e2b",
		[]string{"gemma4-e2b", "gemma4-e2b,gpu"},
	)

	assertBackendEvidence(t, evidence, "cpu", "available")
	assertBackendEvidence(t, evidence, "gpu", "available")
	assertBackendEvidence(t, evidence, "npu", "unavailable")
	assertBackendEvidence(t, evidence, "cuda", "not-a-litert-backend")
}

func TestResolveExecutablePathAcceptsExplicitAbsoluteAndRelativePaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod executable-bit setup is platform-specific")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "runner")
	writeExecutableFile(t, exe)

	absolute, err := ResolveExecutablePath(exe)
	if err != nil {
		t.Fatalf("resolve absolute executable: %v", err)
	}
	if !samePath(t, absolute, exe) {
		t.Fatalf("absolute executable = %q, want %q", absolute, exe)
	}

	restore := chdir(t, dir)
	defer restore()

	relative, err := ResolveExecutablePath("." + string(os.PathSeparator) + "runner")
	if err != nil {
		t.Fatalf("resolve relative executable: %v", err)
	}
	if !samePath(t, relative, exe) {
		t.Fatalf("relative executable = %q, want %q", relative, exe)
	}
}

func TestResolveExecutablePathUsesPATHLookup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATHEXT lookup is platform-specific")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "runner")
	writeExecutableFile(t, exe)
	t.Setenv("PATH", dir)

	got, err := ResolveExecutablePath("runner")
	if err != nil {
		t.Fatalf("resolve PATH executable: %v", err)
	}
	if !samePath(t, got, exe) {
		t.Fatalf("PATH executable = %q, want %q", got, exe)
	}
}

func TestResolveExecutablePathRejectsImplicitCurrentDirectoryFromPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH current-directory behavior is platform-specific")
	}

	dir := t.TempDir()
	writeExecutableFile(t, filepath.Join(dir, "runner"))
	restore := chdir(t, dir)
	defer restore()
	t.Setenv("PATH", dir)

	if _, err := ResolveExecutablePath("runner"); err == nil {
		t.Fatal("expected current-directory PATH executable to be rejected")
	}
}

func TestResolveExecutablePathNormalizesSymlinkedCurrentDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink setup is platform-specific")
	}

	parent := t.TempDir()
	realDir := filepath.Join(parent, "real")
	linkDir := filepath.Join(parent, "link")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatalf("make real dir: %v", err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("make symlink dir: %v", err)
	}
	writeExecutableFile(t, filepath.Join(realDir, "runner"))
	restore := chdir(t, linkDir)
	defer restore()
	t.Setenv("PATH", realDir)

	if _, err := ResolveExecutablePath("runner"); err == nil {
		t.Fatal("expected symlinked current-directory executable to be rejected")
	}
}

func TestResolveApplicationHomePrecedenceAndPaths(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	cwd := t.TempDir()
	restore := chdir(t, cwd)
	defer restore()
	cwd, _ = os.Getwd()
	executable := filepath.Join(t.TempDir(), "release", "g0litellama")

	resolved, err := ResolveApplicationHome("", executable)
	if err != nil {
		t.Fatal(err)
	}
	defaultPath := filepath.Join(homeDir, applicationDirName)
	if resolved.Path != defaultPath || resolved.Source != "default" || resolved.ConfigPath != filepath.Join(defaultPath, "config.json") || resolved.ModelPath != filepath.Join(defaultPath, "models") {
		t.Fatalf("default application home = %#v", resolved)
	}
	if resolved.AdjacentPath != filepath.Join(filepath.Dir(resolved.AppPath), applicationDirName) {
		t.Fatalf("adjacent application home = %q", resolved.AdjacentPath)
	}

	configuredPath := filepath.Join(cwd, "configured")
	if _, err := SaveApplicationHome(configuredPath); err != nil {
		t.Fatal(err)
	}
	resolved, err = ResolveApplicationHome("", executable)
	if err != nil || !samePath(t, resolved.Path, configuredPath) || resolved.Source != "config" {
		t.Fatalf("configured application home = %#v, err=%v", resolved, err)
	}

	t.Setenv(ApplicationHomeEnv, "~/environment")
	resolved, err = ResolveApplicationHome("", executable)
	if err != nil || !samePath(t, resolved.Path, filepath.Join(homeDir, "environment")) || resolved.Source != "environment" {
		t.Fatalf("environment application home = %#v, err=%v", resolved, err)
	}

	resolved, err = ResolveApplicationHome("explicit/../flag", executable)
	if err != nil || !samePath(t, resolved.Path, filepath.Join(cwd, "flag")) || resolved.Source != "flag" {
		t.Fatalf("flag application home = %#v, err=%v", resolved, err)
	}
}

func TestSaveApplicationHomeIsAtomicAndDoesNotMoveData(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	oldData := filepath.Join(homeDir, applicationDirName, "models", "model.gguf")
	if err := os.MkdirAll(filepath.Dir(oldData), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldData, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(t.TempDir(), "custom")
	customModels := filepath.Join(t.TempDir(), "model-library")
	if got, err := SaveModelPath(customModels); err != nil || got != customModels {
		t.Fatalf("save model path = %q, %v", got, err)
	}
	got, err := SaveApplicationHome(custom)
	if err != nil || got != custom {
		t.Fatalf("save application home = %q, %v", got, err)
	}
	data, err := os.ReadFile(filepath.Join(homeDir, applicationDirName, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config applicationHomeConfig
	if err := json.Unmarshal(data, &config); err != nil || config.Home != custom || config.ModelPath != customModels {
		t.Fatalf("config = %#v, err=%v", config, err)
	}
	if _, err := os.Stat(oldData); err != nil {
		t.Fatalf("existing data moved: %v", err)
	}
	if _, err := os.Stat(custom); !os.IsNotExist(err) {
		t.Fatalf("custom root created or populated before restart: %v", err)
	}
	resolved, err := ResolveApplicationHome("", filepath.Join(t.TempDir(), "g0litellama"))
	if err != nil || resolved.ModelPath != customModels || resolved.ModelSource != "config" {
		t.Fatalf("configured model folder = %#v, err=%v", resolved, err)
	}
}

func TestApplicationHomeFlagOverridesBrokenBootstrapConfig(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	configDir := filepath.Join(homeDir, applicationDirName)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := t.TempDir()
	resolved, err := ResolveApplicationHome(want, filepath.Join(t.TempDir(), "g0litellama"))
	if err != nil || resolved.Path != want || resolved.Source != "flag" {
		t.Fatalf("flag override = %#v, err=%v", resolved, err)
	}
}

func TestExecutableModeOKForWindowsAllowsRegularFiles(t *testing.T) {
	t.Parallel()

	if !ExecutableModeOKFor("windows", 0o644) {
		t.Fatal("windows should not require executable bits")
	}
	if ExecutableModeOKFor("darwin", 0o644) {
		t.Fatal("darwin should require executable bits")
	}
	if !ExecutableModeOKFor("linux", 0o755) {
		t.Fatal("linux should accept executable bits")
	}
}

func assertBackendEvidence(
	t *testing.T,
	evidence []BackendEvidence,
	backend string,
	state string,
) {
	t.Helper()

	for _, item := range evidence {
		if item.Backend == backend {
			if item.State != state {
				t.Fatalf("%s state = %q, want %q", backend, item.State, state)
			}
			return
		}
	}

	t.Fatalf("backend %q not found in %#v", backend, evidence)
}

func writeExecutableFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
}

func chdir(t *testing.T, dir string) func() {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("get cwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	return func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatalf("restore cwd %s: %v", previous, err)
		}
	}
}

func samePath(t *testing.T, left string, right string) bool {
	t.Helper()
	leftAbs, err := filepath.Abs(left)
	if err != nil {
		t.Fatalf("abs %s: %v", left, err)
	}
	rightAbs, err := filepath.Abs(right)
	if err != nil {
		t.Fatalf("abs %s: %v", right, err)
	}
	if resolved, err := filepath.EvalSymlinks(leftAbs); err == nil {
		leftAbs = resolved
	}
	if resolved, err := filepath.EvalSymlinks(rightAbs); err == nil {
		rightAbs = resolved
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}
