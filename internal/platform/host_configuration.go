package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var ErrInvalidHostConfiguration = errors.New("invalid host configuration")

type HostPathSetting struct {
	Current         string `json:"current"`
	SavedNextStart  string `json:"savedNextStart"`
	Source          string `json:"source"`
	OverrideActive  bool   `json:"overrideActive"`
	RestartRequired bool   `json:"restartRequired"`
}

type HostDerivedPath struct {
	Path           string `json:"path"`
	Source         string `json:"source"`
	OverrideActive bool   `json:"overrideActive"`
}

type HostConfiguration struct {
	ApplicationHome                     HostPathSetting `json:"applicationHome"`
	ModelFolder                         HostPathSetting `json:"modelFolder"`
	RuntimeFolder                       HostPathSetting `json:"runtimeFolder"`
	LiteRTCacheFolder                   HostPathSetting `json:"liteRTCacheFolder"`
	LlamaCacheFolder                    HostPathSetting `json:"llamaCacheFolder"`
	RuntimeFolderFollowsApplicationHome bool            `json:"runtimeFolderFollowsApplicationHome"`
	Database                            HostDerivedPath `json:"database"`
	LiteRTRuntimes                      HostDerivedPath `json:"liteRTRuntimes"`
	LlamaRuntimes                       HostDerivedPath `json:"llamaRuntimes"`
	BackendConfig                       HostDerivedPath `json:"backendConfig"`
	ConfigPath                          string          `json:"configPath"`
}

type HostConfigurationUpdate struct {
	ApplicationHome   *string `json:"applicationHome,omitempty"`
	ModelFolder       *string `json:"modelFolder,omitempty"`
	RuntimeFolder     *string `json:"runtimeFolder,omitempty"`
	LiteRTCacheFolder *string `json:"liteRTCacheFolder,omitempty"`
	LlamaCacheFolder  *string `json:"llamaCacheFolder,omitempty"`
}

type HostConfigurationOptions struct {
	Current             ApplicationHome
	DatabasePath        string
	DatabaseSource      string
	LlamaRuntimeRoot    string
	LlamaRuntimeSource  string
	BackendConfigPath   string
	BackendConfigSource string
}

// HostConfigurationService owns bootstrap path reads and atomic next-start writes.
// It never moves current data and is shared by terminal and HTTP adapters.
type HostConfigurationService struct {
	mu      sync.Mutex
	options HostConfigurationOptions
}

func NewHostConfigurationService(options HostConfigurationOptions) *HostConfigurationService {
	return &HostConfigurationService{options: options}
}

func (s *HostConfigurationService) Read() (HostConfiguration, error) {
	if s == nil {
		return HostConfiguration{}, fmt.Errorf("host configuration is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *HostConfigurationService) Update(update HostConfigurationUpdate) (HostConfiguration, error) {
	if s == nil {
		return HostConfiguration{}, fmt.Errorf("host configuration is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.save(update); err != nil {
		return HostConfiguration{}, err
	}
	return s.read()
}

// Save writes new choices without resolving current paths so a stale choice can be repaired.
func (s *HostConfigurationService) Save(update HostConfigurationUpdate) error {
	if s == nil {
		return fmt.Errorf("host configuration is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(update)
}

func (s *HostConfigurationService) save(update HostConfigurationUpdate) error {
	if update == (HostConfigurationUpdate{}) {
		return fmt.Errorf("%w: at least one storage folder is required", ErrInvalidHostConfiguration)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get current directory: %w", err)
	}
	paths, err := update.resolvePaths(cwd, home, "")
	if err != nil {
		return err
	}
	configPath := s.options.Current.ConfigPath
	if configPath == "" {
		configPath = filepath.Join(home, applicationDirName, "config.json")
	}
	return updateApplicationHomeConfig(configPath, paths.mergeInto)
}

func (update HostConfigurationUpdate) resolvePaths(cwd, home, pendingApplicationHome string) (applicationHomeConfig, error) {
	var paths applicationHomeConfig
	for _, field := range []struct {
		value      *string
		resolved   *string
		label      string
		executable bool
	}{
		{update.ApplicationHome, &paths.Home, "application home", false},
		{update.ModelFolder, &paths.ModelPath, "model folder", false},
		{update.RuntimeFolder, &paths.RuntimePath, "runtime folder", true},
		{update.LiteRTCacheFolder, &paths.LiteRTCachePath, "LiteRT-LM cache folder", false},
		{update.LlamaCacheFolder, &paths.LlamaCachePath, "llama.cpp cache folder", false},
	} {
		if field.value == nil {
			continue
		}
		resolved, err := resolveSavedPath(*field.value, cwd, home, field.label)
		if err == nil {
			err = validateSavedStoragePath(resolved, field.label, field.executable, pendingApplicationHome)
		}
		if err != nil {
			return applicationHomeConfig{}, fmt.Errorf("%w: %v", ErrInvalidHostConfiguration, err)
		}
		*field.resolved = resolved
		if field.resolved == &paths.Home && pendingApplicationHome != "" {
			pendingApplicationHome = resolved
		}
	}
	return paths, nil
}

func (paths applicationHomeConfig) mergeInto(config *applicationHomeConfig) {
	if paths.Home != "" {
		config.Home = paths.Home
	}
	if paths.ModelPath != "" {
		config.ModelPath = paths.ModelPath
	}
	if paths.RuntimePath != "" {
		config.RuntimePath = paths.RuntimePath
	}
	if paths.LiteRTCachePath != "" {
		config.LiteRTCachePath = paths.LiteRTCachePath
	}
	if paths.LlamaCachePath != "" {
		config.LlamaCachePath = paths.LlamaCachePath
	}
}

func (s *HostConfigurationService) SaveApplicationHome(path string) (string, error) {
	configuration, err := s.Update(HostConfigurationUpdate{ApplicationHome: &path})
	return configuration.ApplicationHome.SavedNextStart, err
}

func (s *HostConfigurationService) SaveModelFolder(path string) (string, error) {
	configuration, err := s.Update(HostConfigurationUpdate{ModelFolder: &path})
	return configuration.ModelFolder.SavedNextStart, err
}

func (s *HostConfigurationService) read() (HostConfiguration, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return HostConfiguration{}, fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return HostConfiguration{}, fmt.Errorf("get current directory: %w", err)
	}
	current := s.options.Current
	configPath := current.ConfigPath
	if configPath == "" {
		configPath = filepath.Join(home, applicationDirName, "config.json")
	}
	config, err := readApplicationHomeConfig(configPath)
	if err != nil {
		return HostConfiguration{}, err
	}
	savedHome := current.DefaultPath
	if strings.TrimSpace(config.Home) != "" {
		savedHome, err = resolveHomePath(config.Home, cwd, home)
		if err != nil {
			return HostConfiguration{}, err
		}
	}
	saved, err := config.storagePaths(cwd, home, savedHome, false)
	if err != nil {
		return HostConfiguration{}, err
	}
	applicationOverride := current.Source == "flag" || current.Source == "environment"
	databaseSource := fallbackHostSource(s.options.DatabaseSource, "application home")
	runtimeSource := "application home"
	if current.RuntimeSource == "config" {
		runtimeSource = "runtime folder"
	}
	llamaSource := fallbackHostSource(s.options.LlamaRuntimeSource, runtimeSource)
	backendSource := fallbackHostSource(s.options.BackendConfigSource, "application home")
	runtimePath := fallbackHostSource(current.RuntimePath, current.Path)
	return HostConfiguration{
		ApplicationHome: HostPathSetting{
			Current: current.Path, SavedNextStart: savedHome, Source: fallbackHostSource(current.Source, "default"),
			OverrideActive: applicationOverride, RestartRequired: !sameHostPath(current.Path, savedHome),
		},
		ModelFolder:                         hostStorageChoice(current.ModelPath, current.ModelSource, saved.model),
		RuntimeFolder:                       hostStorageChoice(runtimePath, current.RuntimeSource, saved.runtime),
		LiteRTCacheFolder:                   hostStorageChoice(fallbackHostSource(current.LiteRTCachePath, filepath.Join(home, ".litert-lm")), current.LiteRTCacheSource, saved.liteRTCache),
		LlamaCacheFolder:                    hostStorageChoice(fallbackHostSource(current.LlamaCachePath, defaultLlamaCachePath(home)), current.LlamaCacheSource, saved.llamaCache),
		RuntimeFolderFollowsApplicationHome: saved.runtime.source != "config",
		Database:                            HostDerivedPath{Path: s.options.DatabasePath, Source: databaseSource, OverrideActive: databaseSource == "environment"},
		LiteRTRuntimes:                      HostDerivedPath{Path: filepath.Join(runtimePath, "litert-runtimes"), Source: runtimeSource},
		LlamaRuntimes:                       HostDerivedPath{Path: s.options.LlamaRuntimeRoot, Source: llamaSource, OverrideActive: llamaSource == "environment"},
		BackendConfig:                       HostDerivedPath{Path: s.options.BackendConfigPath, Source: backendSource, OverrideActive: backendSource == "environment"},
		ConfigPath:                          configPath,
	}, nil
}

func hostStorageChoice(path string, source string, saved storagePathChoice) HostPathSetting {
	override := source == "environment"
	return HostPathSetting{
		Current: path, SavedNextStart: saved.path, Source: fallbackHostSource(source, saved.source),
		OverrideActive: override, RestartRequired: (!override || saved.source == "config") && !sameHostPath(path, saved.path),
	}
}

func fallbackHostSource(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func sameHostPath(left, right string) bool {
	return left != "" && right != "" && filepath.Clean(left) == filepath.Clean(right)
}
