package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"g0litellama/internal/account"
	"g0litellama/internal/filelock"
)

// Setup applies first-run storage choices and creates the account in the
// selected home. It prepares the workspace before publishing either change.
func (s *HostConfigurationService) Setup(update HostConfigurationUpdate, username, password string, prepare func(ApplicationHome) error) error {
	current := s.options.Current
	if current.ConfigPath == "" {
		return errors.New("first-run application home is not configured")
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get current directory: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(current.ConfigPath), 0o700); err != nil {
		return fmt.Errorf("create application home config directory: %w", err)
	}
	lock, err := filelock.Acquire(current.ConfigPath+".lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()
	config, err := readApplicationHomeConfig(current.ConfigPath)
	if err != nil {
		return err
	}

	rootFixed := current.Source == "flag" || current.Source == "environment"
	if rootFixed && update.ApplicationHome != nil {
		return fmt.Errorf("%w: application home is set at startup", ErrInvalidHostConfiguration)
	}
	if update.LiteRTCacheFolder != nil && os.Getenv(LiteRTCacheEnv) != "" {
		return fmt.Errorf("%w: LiteRT-LM cache folder is set by %s", ErrInvalidHostConfiguration, LiteRTCacheEnv)
	}
	if update.LlamaCacheFolder != nil && os.Getenv(LlamaCacheEnv) != "" {
		return fmt.Errorf("%w: llama.cpp cache folder is set by %s", ErrInvalidHostConfiguration, LlamaCacheEnv)
	}

	value, source := current.Path, current.Source
	if !rootFixed {
		value, source = config.applicationHomeChoice(current.DefaultPath)
	}
	activePath, err := resolveHomePath(value, cwd, userHome)
	if err != nil {
		return err
	}
	// Another process may have completed setup while this window was open.
	for _, root := range []string{current.Path, activePath} {
		_, err := account.NewStore(root).Load()
		if err == nil {
			return account.ErrAccountExists
		}
		if !errors.Is(err, account.ErrNoAccount) {
			return err
		}
	}

	paths, err := update.resolvePaths(cwd, userHome, activePath)
	if err != nil {
		return err
	}
	nextConfig := config
	paths.mergeInto(&nextConfig)
	if paths.Home != "" {
		value, source = paths.Home, "config"
	}
	next, err := current.withPaths(value, source, cwd, userHome, nextConfig)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidHostConfiguration, err)
	}
	if paths.Home != "" && next.RuntimeSource == "application home" {
		if err := validateSavedStoragePath(next.RuntimePath, "runtime folder", true, next.Path); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidHostConfiguration, err)
		}
	}

	var staged string
	var restore func() error
	if nextConfig != config {
		staged, err = stageApplicationHomeConfig(current.ConfigPath, nextConfig)
		if err != nil {
			return err
		}
		defer os.Remove(staged)

		previous, err := os.ReadFile(current.ConfigPath)
		switch {
		case errors.Is(err, os.ErrNotExist):
			restore = func() error { return os.Remove(current.ConfigPath) }
		case err != nil:
			return fmt.Errorf("back up application home config: %w", err)
		default:
			backup, err := stageApplicationHomeConfigBytes(current.ConfigPath, previous)
			if err != nil {
				return err
			}
			defer os.Remove(backup)
			restore = func() error { return replaceApplicationHomeConfig(backup, current.ConfigPath) }
		}
	}
	err = account.NewStore(next.Path).CreateForSetup(username, password, func() (func() error, error) {
		if err := prepare(next); err != nil {
			return nil, err
		}
		if staged == "" {
			return nil, nil
		}
		// If setup is interrupted here, the next start opens the selected
		// home and still sees a first-run workspace until the account exists.
		if err := replaceApplicationHomeConfig(staged, current.ConfigPath); err != nil {
			return nil, err
		}
		return restore, nil
	})
	if errors.Is(err, account.ErrPrivateStorage) {
		return fmt.Errorf("%w: application home %q must support owner-only account files", ErrInvalidHostConfiguration, next.Path)
	}
	return err
}
