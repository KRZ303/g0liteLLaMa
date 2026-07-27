package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHostConfigurationReadUpdateAndOverrideEvidence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	launch := t.TempDir()
	restore := chdir(t, launch)
	defer restore()
	currentRoot := filepath.Join(t.TempDir(), "flag home")
	currentModels := filepath.Join(t.TempDir(), "models current")
	service := NewHostConfigurationService(HostConfigurationOptions{
		Current: ApplicationHome{
			Path: currentRoot, Source: "flag", DefaultPath: filepath.Join(home, applicationDirName),
			ModelPath: currentModels, ModelSource: "config", ConfigPath: filepath.Join(home, applicationDirName, "config.json"),
		},
		DatabasePath: filepath.Join(t.TempDir(), "override.db"), DatabaseSource: "environment",
		LlamaRuntimeRoot: filepath.Join(t.TempDir(), "llama override"), LlamaRuntimeSource: "environment",
		BackendConfigPath: filepath.Join(currentRoot, "runtime-config", "backends.json"),
	})

	initial, err := service.Read()
	if err != nil {
		t.Fatal(err)
	}
	if !initial.ApplicationHome.OverrideActive || initial.ApplicationHome.Source != "flag" || initial.ApplicationHome.SavedNextStart != filepath.Join(home, applicationDirName) {
		t.Fatalf("initial application home = %#v", initial.ApplicationHome)
	}
	if !initial.Database.OverrideActive || !initial.LlamaRuntimes.OverrideActive || initial.BackendConfig.OverrideActive {
		t.Fatalf("derived paths = %#v %#v %#v", initial.Database, initial.LlamaRuntimes, initial.BackendConfig)
	}

	savedRoot := filepath.Join(launch, "dane użytkownika")
	savedModels := filepath.Join(launch, "modele z odstępem")
	updated, err := service.Update(HostConfigurationUpdate{ApplicationHome: &savedRoot, ModelFolder: &savedModels})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ApplicationHome.SavedNextStart != savedRoot || updated.ModelFolder.SavedNextStart != savedModels {
		t.Fatalf("updated paths = %#v %#v", updated.ApplicationHome, updated.ModelFolder)
	}
	if !updated.ApplicationHome.RestartRequired || !updated.ModelFolder.RestartRequired || !updated.ApplicationHome.OverrideActive {
		t.Fatalf("restart evidence = %#v %#v", updated.ApplicationHome, updated.ModelFolder)
	}
	if _, err := os.Stat(savedRoot); !os.IsNotExist(err) {
		t.Fatalf("saved application home was created or moved: %v", err)
	}
	if _, err := os.Stat(savedModels); !os.IsNotExist(err) {
		t.Fatalf("saved model folder was created or moved: %v", err)
	}
}

func TestHostConfigurationRejectsInvalidDestinations(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	current := filepath.Join(home, applicationDirName)
	service := NewHostConfigurationService(HostConfigurationOptions{Current: ApplicationHome{
		Path: current, DefaultPath: current, ModelPath: filepath.Join(current, "models"), ConfigPath: filepath.Join(current, "config.json"),
	}})
	volumeRoot := filepath.VolumeName(home) + string(filepath.Separator)

	for name, test := range map[string]struct{ value, want string }{
		"empty":          {"", "empty"},
		"relative":       {"relative/path", "absolute"},
		"unsafe root":    {volumeRoot, "unsafe"},
		"missing parent": {filepath.Join(home, "missing", "child"), "does not exist"},
	} {
		t.Run(name, func(t *testing.T) {
			value := test.value
			_, err := service.Update(HostConfigurationUpdate{ApplicationHome: &value})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestHostConfigurationSamePathNeedsNoRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	current := filepath.Join(home, applicationDirName)
	service := NewHostConfigurationService(HostConfigurationOptions{Current: ApplicationHome{
		Path: current, Source: "default", DefaultPath: current, ModelPath: filepath.Join(current, "models"), ModelSource: "application home", ConfigPath: filepath.Join(current, "config.json"),
	}})
	configuration, err := service.Update(HostConfigurationUpdate{ApplicationHome: &current})
	if err != nil {
		t.Fatal(err)
	}
	if configuration.ApplicationHome.RestartRequired || configuration.ModelFolder.RestartRequired {
		t.Fatalf("same paths require restart: %#v", configuration)
	}
}

func TestHostConfigurationWriteFailurePreservesConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions are not enforced the same way on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	configDir := filepath.Join(home, applicationDirName)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "config.json")
	original := []byte("{\n  \"home\": \"/preserve\"\n}\n")
	if err := os.WriteFile(configPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(configDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(configDir, 0o755) })
	next := filepath.Join(home, "next")
	service := NewHostConfigurationService(HostConfigurationOptions{Current: ApplicationHome{
		Path: filepath.Join(home, "current"), DefaultPath: filepath.Join(home, applicationDirName), ModelPath: filepath.Join(home, "current", "models"), ConfigPath: configPath,
	}})
	if _, err := service.Update(HostConfigurationUpdate{ApplicationHome: &next}); err == nil {
		t.Fatal("expected atomic config write failure")
	}
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != string(original) {
		t.Fatalf("config changed after failure: %q, %v", data, err)
	}
}
