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
	ApplicationHome HostPathSetting `json:"applicationHome"`
	ModelFolder     HostPathSetting `json:"modelFolder"`
	Database        HostDerivedPath `json:"database"`
	LiteRTRuntimes  HostDerivedPath `json:"liteRTRuntimes"`
	LlamaRuntimes   HostDerivedPath `json:"llamaRuntimes"`
	BackendConfig   HostDerivedPath `json:"backendConfig"`
	ConfigPath      string          `json:"configPath"`
}

type HostConfigurationUpdate struct {
	ApplicationHome *string `json:"applicationHome,omitempty"`
	ModelFolder     *string `json:"modelFolder,omitempty"`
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
	if update.ApplicationHome == nil && update.ModelFolder == nil {
		return HostConfiguration{}, fmt.Errorf("%w: applicationHome or modelFolder is required", ErrInvalidHostConfiguration)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	home, err := os.UserHomeDir()
	if err != nil {
		return HostConfiguration{}, fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return HostConfiguration{}, fmt.Errorf("get current directory: %w", err)
	}
	var applicationHome, modelFolder string
	if update.ApplicationHome != nil {
		applicationHome, err = resolveSavedPath(*update.ApplicationHome, cwd, home, "application home")
		if err == nil {
			err = validateSavedStoragePath(applicationHome, "application home")
		}
		if err != nil {
			return HostConfiguration{}, fmt.Errorf("%w: %v", ErrInvalidHostConfiguration, err)
		}
	}
	if update.ModelFolder != nil {
		modelFolder, err = resolveSavedPath(*update.ModelFolder, cwd, home, "model folder")
		if err == nil {
			err = validateSavedStoragePath(modelFolder, "model folder")
		}
		if err != nil {
			return HostConfiguration{}, fmt.Errorf("%w: %v", ErrInvalidHostConfiguration, err)
		}
	}
	configPath := s.options.Current.ConfigPath
	if configPath == "" {
		configPath = filepath.Join(home, applicationDirName, "config.json")
	}
	if err := updateApplicationHomeConfig(configPath, func(config *applicationHomeConfig) {
		if update.ApplicationHome != nil {
			config.Home = applicationHome
		}
		if update.ModelFolder != nil {
			config.ModelPath = modelFolder
		}
	}); err != nil {
		return HostConfiguration{}, err
	}
	return s.read()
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
	savedModel := filepath.Join(savedHome, "models")
	if strings.TrimSpace(config.ModelPath) != "" {
		savedModel, err = resolveStoragePath(config.ModelPath, cwd, home, "model folder")
		if err != nil {
			return HostConfiguration{}, err
		}
	}
	applicationOverride := current.Source == "flag" || current.Source == "environment"
	databaseSource := fallbackHostSource(s.options.DatabaseSource, "application home")
	llamaSource := fallbackHostSource(s.options.LlamaRuntimeSource, "application home")
	backendSource := fallbackHostSource(s.options.BackendConfigSource, "application home")
	return HostConfiguration{
		ApplicationHome: HostPathSetting{
			Current: current.Path, SavedNextStart: savedHome, Source: fallbackHostSource(current.Source, "default"),
			OverrideActive: applicationOverride, RestartRequired: !sameHostPath(current.Path, savedHome),
		},
		ModelFolder: HostPathSetting{
			Current: current.ModelPath, SavedNextStart: savedModel, Source: fallbackHostSource(current.ModelSource, "application home"),
			RestartRequired: !sameHostPath(current.ModelPath, savedModel),
		},
		Database:       HostDerivedPath{Path: s.options.DatabasePath, Source: databaseSource, OverrideActive: databaseSource == "environment"},
		LiteRTRuntimes: HostDerivedPath{Path: filepath.Join(current.Path, "litert-runtimes"), Source: "application home"},
		LlamaRuntimes:  HostDerivedPath{Path: s.options.LlamaRuntimeRoot, Source: llamaSource, OverrideActive: llamaSource == "environment"},
		BackendConfig:  HostDerivedPath{Path: s.options.BackendConfigPath, Source: backendSource, OverrideActive: backendSource == "environment"},
		ConfigPath:     configPath,
	}, nil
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
