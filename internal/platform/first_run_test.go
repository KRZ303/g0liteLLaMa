package platform

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"g0litellama/internal/account"
)

func firstRunHost(t *testing.T) (ApplicationHome, string) {
	t.Helper()
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("USERPROFILE", userHome)
	for _, name := range []string{
		ApplicationHomeEnv, LiteRTCacheEnv, LlamaCacheEnv, "HF_HUB_CACHE",
		"HUGGINGFACE_HUB_CACHE", "HF_HOME", "XDG_CACHE_HOME",
	} {
		t.Setenv(name, "")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	initial, err := ResolveApplicationHome("", executable)
	if err != nil {
		t.Fatal(err)
	}
	return initial, executable
}

func TestFirstRunPreparesSelectedHomeAndKeepsOmittedChoices(t *testing.T) {
	initial, executable := firstRunHost(t)
	service := NewHostConfigurationService(HostConfigurationOptions{Current: initial})
	liteRT := filepath.Join(t.TempDir(), "existing choice")
	if err := service.Save(HostConfigurationUpdate{LiteRTCacheFolder: &liteRT}); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(t.TempDir(), ".g0litellama")
	models := filepath.Join(selected, "library")
	llama := filepath.Join(t.TempDir(), "drafts")
	update := HostConfigurationUpdate{ApplicationHome: &selected, ModelFolder: &models, LlamaCacheFolder: &llama}
	var prepared ApplicationHome
	if err := service.Setup(update, "operator", "disposable password", func(next ApplicationHome) error {
		prepared = next
		if next.Path != selected || next.ModelPath != models || next.RuntimePath != selected ||
			next.LiteRTCachePath != liteRT || next.LlamaCachePath != llama {
			t.Errorf("workspace prepared with unexpected paths: %#v", next)
		}
		if _, err := os.Stat(selected); err != nil {
			t.Errorf("workspace home was unavailable: %v", err)
		}
		assertAccountMissing(t, selected)
		config, err := readApplicationHomeConfig(initial.ConfigPath)
		if err != nil || config.Home != "" || config.LlamaCachePath != "" {
			t.Errorf("configuration became visible before the workspace was ready: %#v, %v", config, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	active, err := ResolveApplicationHome("", executable)
	if err != nil || active != prepared {
		t.Fatalf("reopened home = %#v, %v, want %#v", active, err, prepared)
	}
	record, err := account.NewStore(selected).Load()
	if err != nil || record.Username != "operator" || !record.CheckPassword("disposable password") {
		t.Fatal("account was not created in the selected home")
	}
	assertAccountMissing(t, initial.Path)
}

func TestFirstRunRejectsInvalidPathsAndActiveOverrides(t *testing.T) {
	initial, executable := firstRunHost(t)
	t.Setenv(ApplicationHomeEnv, initial.Path)
	t.Setenv(LiteRTCacheEnv, filepath.Join(t.TempDir(), "runtime registry"))
	t.Setenv(LlamaCacheEnv, filepath.Join(t.TempDir(), "runtime draft cache"))
	active, err := ResolveApplicationHome("", executable)
	if err != nil {
		t.Fatal(err)
	}
	service := NewHostConfigurationService(HostConfigurationOptions{Current: active})
	chosen := filepath.Join(t.TempDir(), "chosen")
	missingModelParent := filepath.Join(t.TempDir(), "missing", "models")
	for _, update := range []HostConfigurationUpdate{
		{ApplicationHome: &chosen},
		{LiteRTCacheFolder: &chosen},
		{LlamaCacheFolder: &chosen},
		{ModelFolder: &missingModelParent},
	} {
		err := service.Setup(update, "operator", "disposable password", rejectSetupPreparation(t))
		if !errors.Is(err, ErrInvalidHostConfiguration) {
			t.Fatalf("invalid path choice error = %v", err)
		}
	}
	assertAccountMissing(t, initial.Path)
	assertAccountMissing(t, chosen)
	assertNoBootstrapConfig(t, initial.ConfigPath)
}

func TestFirstRunFailureLeavesConfigurationAndAccountAvailableForRetry(t *testing.T) {
	initial, _ := firstRunHost(t)
	service := NewHostConfigurationService(HostConfigurationOptions{Current: initial})
	selected := filepath.Join(t.TempDir(), ".g0litellama")
	update := HostConfigurationUpdate{ApplicationHome: &selected}
	if err := service.Setup(update, "operator", "short", rejectSetupPreparation(t)); !errors.Is(err, account.ErrPasswordTooShort) {
		t.Fatalf("invalid credentials error = %v", err)
	}
	assertAccountMissing(t, selected)
	assertNoBootstrapConfig(t, initial.ConfigPath)

	prepareFailed := errors.New("workspace startup failed")
	if err := service.Setup(update, "operator", "disposable password", func(ApplicationHome) error { return prepareFailed }); !errors.Is(err, prepareFailed) {
		t.Fatalf("workspace startup error = %v", err)
	}
	assertAccountMissing(t, selected)
	assertNoBootstrapConfig(t, initial.ConfigPath)

	// Force the config rename to fail after preparation and before account publication.
	err := service.Setup(update, "operator", "disposable password", func(ApplicationHome) error {
		return os.Mkdir(initial.ConfigPath, 0o700)
	})
	if err == nil {
		t.Fatal("expected configuration commit failure")
	}
	assertAccountMissing(t, selected)
	if err := os.Remove(initial.ConfigPath); err != nil {
		t.Fatal(err)
	}
	if err := service.Setup(update, "operator", "disposable password", func(ApplicationHome) error { return nil }); err != nil {
		t.Fatalf("retry setup: %v", err)
	}
}

func TestFirstRunRestoresConfigWhenAccountPublicationFails(t *testing.T) {
	initial, _ := firstRunHost(t)
	service := NewHostConfigurationService(HostConfigurationOptions{Current: initial})
	if err := os.MkdirAll(filepath.Dir(initial.ConfigPath), 0o700); err != nil {
		t.Fatal(err)
	}
	original := "{\n  \"home\": \"\", \"unrecognized\": true\n}\n"
	if err := os.WriteFile(initial.ConfigPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(t.TempDir(), ".g0litellama")
	update := HostConfigurationUpdate{ApplicationHome: &selected}
	occupied := filepath.Join(selected, "account.json")
	err := service.Setup(update, "operator", "disposable password", func(ApplicationHome) error {
		// Occupy the account destination after it was checked.
		return os.Mkdir(occupied, 0o700)
	})
	if err == nil {
		t.Fatal("expected account commit failure")
	}
	actual, err := os.ReadFile(initial.ConfigPath)
	if err != nil || string(actual) != original {
		t.Fatalf("previous config was not restored: %q, %v", actual, err)
	}
	if info, err := os.Stat(occupied); err != nil || !info.IsDir() {
		t.Fatal("rollback changed the occupied account destination")
	}
}

func TestFirstRunPreservesExistingTargetAccount(t *testing.T) {
	initial, _ := firstRunHost(t)
	service := NewHostConfigurationService(HostConfigurationOptions{Current: initial})
	target := t.TempDir()
	store := account.NewStore(target)
	if err := store.Create("existing", "original password"); err != nil {
		t.Fatal(err)
	}
	err := service.Setup(HostConfigurationUpdate{ApplicationHome: &target}, "operator", "disposable password", rejectSetupPreparation(t))
	if !errors.Is(err, account.ErrAccountExists) {
		t.Fatalf("existing target error = %v", err)
	}
	record, err := store.Load()
	if err != nil || record.Username != "existing" || !record.CheckPassword("original password") {
		t.Fatal("existing account changed")
	}
	assertNoBootstrapConfig(t, initial.ConfigPath)
}

func TestFirstRunSerializesDifferentDestinations(t *testing.T) {
	initial, executable := firstRunHost(t)
	targets := []string{t.TempDir(), t.TempDir()}
	results := make([]error, len(targets))
	var workers sync.WaitGroup
	for index, target := range targets {
		workers.Go(func() {
			service := NewHostConfigurationService(HostConfigurationOptions{Current: initial})
			results[index] = service.Setup(HostConfigurationUpdate{ApplicationHome: &target}, "operator", "disposable password", func(ApplicationHome) error { return nil })
		})
	}
	workers.Wait()
	active, err := ResolveApplicationHome("", executable)
	if err != nil {
		t.Fatal(err)
	}
	for index, target := range targets {
		if active.Path == target {
			if results[index] != nil {
				t.Fatal(results[index])
			}
			if _, err := account.NewStore(target).Load(); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if !errors.Is(results[index], account.ErrAccountExists) {
			t.Fatalf("competing setup error = %v", results[index])
		}
		assertAccountMissing(t, target)
	}
}

func assertAccountMissing(t *testing.T, root string) {
	t.Helper()
	if _, err := account.NewStore(root).Load(); !errors.Is(err, account.ErrNoAccount) {
		t.Fatalf("account became visible in %q: %v", root, err)
	}
}

func assertNoBootstrapConfig(t *testing.T, configPath string) {
	t.Helper()
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("configuration became visible at %q: %v", configPath, err)
	}
}

func rejectSetupPreparation(t *testing.T) func(ApplicationHome) error {
	t.Helper()
	return func(ApplicationHome) error {
		t.Error("workspace preparation ran after invalid setup")
		return errors.New("unexpected workspace preparation")
	}
}
