package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"g0litellama/internal/filelock"
)

const (
	sourceModule       = "g0litellama"
	ApplicationHomeEnv = "G0LITELLAMA_HOME"
	applicationDirName = ".g0liteLLaMa"
)

type ApplicationHome struct {
	Path              string
	Source            string
	DefaultPath       string
	AppPath           string
	AdjacentPath      string
	ConfigPath        string
	ModelPath         string
	ModelSource       string
	RuntimePath       string
	RuntimeSource     string
	LiteRTCachePath   string
	LiteRTCacheSource string
	LlamaCachePath    string
	LlamaCacheSource  string
}

type applicationHomeConfig struct {
	Home            string `json:"home"`
	ModelPath       string `json:"modelPath,omitempty"`
	RuntimePath     string `json:"runtimePath,omitempty"`
	LiteRTCachePath string `json:"liteRTCachePath,omitempty"`
	LlamaCachePath  string `json:"llamaCachePath,omitempty"`
}

func (home ApplicationHome) SavedLiteRTCache() string {
	if home.LiteRTCacheSource == "config" {
		return home.LiteRTCachePath
	}
	return ""
}

func (home ApplicationHome) SavedLlamaCache() string {
	if home.LlamaCacheSource == "config" {
		return home.LlamaCachePath
	}
	return ""
}

// ResolveApplicationHome chooses one root for all application-owned data.
func ResolveApplicationHome(explicitRoot string, executablePath string) (ApplicationHome, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return ApplicationHome{}, fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ApplicationHome{}, fmt.Errorf("get current directory: %w", err)
	}
	defaultPath := filepath.Join(home, applicationDirName)
	appPath, err := resolveAppPath(cwd, executablePath)
	if err != nil {
		return ApplicationHome{}, err
	}
	configPath := filepath.Join(defaultPath, "config.json")
	config, configErr := readApplicationHomeConfig(configPath)
	value, source := strings.TrimSpace(explicitRoot), "flag"
	if value == "" {
		value, source = strings.TrimSpace(os.Getenv(ApplicationHomeEnv)), "environment"
	}
	if value == "" {
		if configErr != nil {
			return ApplicationHome{}, configErr
		}
		value, source = config.applicationHomeChoice(defaultPath)
	}
	application := ApplicationHome{
		DefaultPath:  defaultPath,
		AppPath:      appPath,
		AdjacentPath: filepath.Join(filepath.Dir(appPath), applicationDirName),
		ConfigPath:   configPath,
	}
	return application.withPaths(value, source, cwd, home, config)
}

func (config applicationHomeConfig) applicationHomeChoice(defaultPath string) (path, source string) {
	if value := strings.TrimSpace(config.Home); value != "" {
		return value, "config"
	}
	return defaultPath, "default"
}

func (application ApplicationHome) withPaths(value, source, cwd, home string, config applicationHomeConfig) (ApplicationHome, error) {
	resolved, err := resolveHomePath(value, cwd, home)
	if err != nil {
		return ApplicationHome{}, err
	}
	if err := validateHomePath(resolved); err != nil {
		return ApplicationHome{}, err
	}
	storage, err := config.storagePaths(cwd, home, resolved, true)
	if err != nil {
		return ApplicationHome{}, err
	}
	application.Path, application.Source = resolved, source
	application.ModelPath, application.ModelSource = storage.model.path, storage.model.source
	application.RuntimePath, application.RuntimeSource = storage.runtime.path, storage.runtime.source
	application.LiteRTCachePath, application.LiteRTCacheSource = storage.liteRTCache.path, storage.liteRTCache.source
	application.LlamaCachePath, application.LlamaCacheSource = storage.llamaCache.path, storage.llamaCache.source
	return application, nil
}

const (
	LiteRTCacheEnv = "LITERT_LM_DIR"
	LlamaCacheEnv  = "LLAMA_CACHE"
)

type storagePathChoice struct {
	path   string
	source string
}

type storagePaths struct {
	model, runtime, liteRTCache, llamaCache storagePathChoice
}

func (config applicationHomeConfig) storagePaths(cwd, home, appHome string, useEnvironment bool) (storagePaths, error) {
	llamaCachePath, err := filepath.Abs(defaultLlamaCachePath(home))
	if err != nil {
		return storagePaths{}, err
	}
	paths := storagePaths{
		model:       storagePathChoice{path: filepath.Join(appHome, "models"), source: "application home"},
		runtime:     storagePathChoice{path: appHome, source: "application home"},
		liteRTCache: storagePathChoice{path: filepath.Join(home, ".litert-lm"), source: "runtime default"},
		llamaCache:  storagePathChoice{path: llamaCachePath, source: "runtime default"},
	}
	for _, entry := range []struct {
		value, label, env string
		choice            *storagePathChoice
	}{
		{config.ModelPath, "model folder", "", &paths.model},
		{config.RuntimePath, "runtime folder", "", &paths.runtime},
		{config.LiteRTCachePath, "LiteRT-LM cache folder", LiteRTCacheEnv, &paths.liteRTCache},
		{config.LlamaCachePath, "llama.cpp cache folder", LlamaCacheEnv, &paths.llamaCache},
	} {
		if useEnvironment && entry.env != "" {
			if value := os.Getenv(entry.env); value != "" {
				path, err := filepath.Abs(value)
				if err != nil {
					return storagePaths{}, err
				}
				*entry.choice = storagePathChoice{path: path, source: "environment"}
				continue
			}
		}
		if strings.TrimSpace(entry.value) == "" {
			continue
		}
		path, err := resolveStoragePath(entry.value, cwd, home, entry.label)
		if err != nil {
			return storagePaths{}, err
		}
		*entry.choice = storagePathChoice{path: path, source: "config"}
	}
	return paths, nil
}

func defaultLlamaCachePath(home string) string {
	// The draft-model option uses the Hugging Face hub cache.
	for _, key := range []string{"HF_HUB_CACHE", "HUGGINGFACE_HUB_CACHE"} {
		if path := os.Getenv(key); path != "" {
			return path
		}
	}
	if hfHome := os.Getenv("HF_HOME"); hfHome != "" {
		return filepath.Join(hfHome, "hub")
	}
	if xdgCache := os.Getenv("XDG_CACHE_HOME"); xdgCache != "" {
		return filepath.Join(xdgCache, "huggingface", "hub")
	}
	return filepath.Join(home, ".cache", "huggingface", "hub")
}

// SaveApplicationHome saves the next-start default in the fixed bootstrap config.
func SaveApplicationHome(value string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get current directory: %w", err)
	}
	resolved, err := resolveSavedPath(value, cwd, home, "application home")
	if err != nil {
		return "", err
	}
	if err := validateSavedStoragePath(resolved, "application home", false, ""); err != nil {
		return "", err
	}
	configPath := filepath.Join(home, applicationDirName, "config.json")
	if err := updateApplicationHomeConfig(configPath, func(config *applicationHomeConfig) {
		config.Home = resolved
	}); err != nil {
		return "", err
	}
	return resolved, nil
}

// SaveModelPath saves the model folder independently from the application home.
func SaveModelPath(value string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home dir: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get current directory: %w", err)
	}
	resolved, err := resolveSavedPath(value, cwd, home, "model folder")
	if err != nil {
		return "", err
	}
	if err := validateSavedStoragePath(resolved, "model folder", false, ""); err != nil {
		return "", err
	}
	configPath := filepath.Join(home, applicationDirName, "config.json")
	if err := updateApplicationHomeConfig(configPath, func(config *applicationHomeConfig) {
		config.ModelPath = resolved
	}); err != nil {
		return "", err
	}
	return resolved, nil
}

func updateApplicationHomeConfig(path string, update func(*applicationHomeConfig)) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create application home config directory: %w", err)
	}
	lock, err := filelock.Acquire(path+".lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()
	config, err := readApplicationHomeConfig(path)
	if err != nil {
		return err
	}
	update(&config)
	return writeApplicationHomeConfig(path, config)
}

func readApplicationHomeConfig(path string) (applicationHomeConfig, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return applicationHomeConfig{}, nil
	}
	if err != nil {
		return applicationHomeConfig{}, fmt.Errorf("read application home config: %w", err)
	}
	var config applicationHomeConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return applicationHomeConfig{}, fmt.Errorf("read application home config: %w", err)
	}
	return config, nil
}

func writeApplicationHomeConfig(path string, config applicationHomeConfig) error {
	stagedPath, err := stageApplicationHomeConfig(path, config)
	if err != nil {
		return err
	}
	defer os.Remove(stagedPath)
	return replaceApplicationHomeConfig(stagedPath, path)
}

func stageApplicationHomeConfig(path string, config applicationHomeConfig) (string, error) {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return "", err
	}
	return stageApplicationHomeConfigBytes(path, append(data, '\n'))
}

func stageApplicationHomeConfigBytes(path string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "config.json.tmp-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(data)
	}
	if err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("write application home config: %w", err)
	}
	return tmpName, nil
}

func replaceApplicationHomeConfig(stagedPath, path string) error {
	if err := os.Rename(stagedPath, path); err != nil {
		return fmt.Errorf("replace application home config: %w", err)
	}
	return nil
}

// ResolveApplicationRoot remains as the narrow path-only compatibility helper.
func ResolveApplicationRoot(explicitRoot string, executablePath string) (string, error) {
	home, err := ResolveApplicationHome(explicitRoot, executablePath)
	return home.Path, err
}

func resolveHomePath(value string, cwd string, home string) (string, error) {
	return resolvePath(value, cwd, home, "application home")
}

func resolveStoragePath(value string, cwd string, home string, label string) (string, error) {
	resolved, err := resolvePath(value, cwd, home, label)
	if err != nil {
		return "", err
	}
	if err := validateStoragePath(resolved, label); err != nil {
		return "", err
	}
	return resolved, nil
}

func resolveSavedPath(value string, cwd string, home string, label string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%s is empty; choose an absolute directory", label)
	}
	if value != "~" && !strings.HasPrefix(value, "~/") && !strings.HasPrefix(value, `~\`) && !filepath.IsAbs(value) {
		return "", fmt.Errorf("%s must be an absolute path", label)
	}
	return resolvePath(value, cwd, home, label)
}

func resolvePath(value string, cwd string, home string, label string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%s is empty", label)
	}
	if value == "~" {
		value = home
	} else if strings.HasPrefix(value, "~/") || strings.HasPrefix(value, `~\`) {
		value = filepath.Join(home, value[2:])
	}
	return absolutePath(cwd, value)
}

func validateHomePath(path string) error {
	return validateStoragePath(path, "application home")
}

func validateStoragePath(path string, label string) error {
	info, err := os.Stat(path)
	if err == nil && !info.IsDir() {
		return fmt.Errorf("%s %q is not a directory", label, path)
	}
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect %s %q: %w", label, path, err)
	}
	return nil
}

func validateSavedStoragePath(path string, label string, executable bool, pendingApplicationHome string) error {
	if err := validateStoragePath(path, label); err != nil {
		return err
	}
	if filepath.Dir(path) == path {
		return fmt.Errorf("%s %q is unsafe; choose a dedicated directory", label, path)
	}
	probeRoot := path
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		probeRoot = filepath.Dir(path)
		info, err = os.Stat(probeRoot)
		if os.IsNotExist(err) && sameHostPath(probeRoot, pendingApplicationHome) {
			// First run creates the application home before it opens the workspace.
			probeRoot = filepath.Dir(probeRoot)
			info, err = os.Stat(probeRoot)
		}
		if os.IsNotExist(err) {
			return fmt.Errorf("%s parent %q does not exist; create it first", label, probeRoot)
		}
	}
	if err != nil {
		return fmt.Errorf("inspect %s parent %q: %w", label, probeRoot, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s parent %q is not a directory", label, probeRoot)
	}
	probe, err := os.CreateTemp(probeRoot, ".g0litellama-write-test-*")
	if err != nil {
		return fmt.Errorf("%s %q is not writable; choose a writable directory: %w", label, path, err)
	}
	probeName := probe.Name()
	var execErr error
	if executable && runtime.GOOS != "windows" {
		execErr = probe.Chmod(0o700)
	}
	closeErr := probe.Close()
	if executable && closeErr == nil && execErr == nil {
		execErr = checkFileExecution(probeName)
	}
	removeErr := os.Remove(probeName)
	if closeErr != nil || removeErr != nil {
		return fmt.Errorf("validate writable %s %q: %w", label, path, errors.Join(closeErr, removeErr))
	}
	if execErr != nil {
		return fmt.Errorf("%s %q does not permit file execution: %w", label, path, execErr)
	}
	return nil
}

func resolveAppPath(cwd string, executablePath string) (string, error) {
	if isSourceRepositoryRoot(cwd) {
		return absolutePath("", cwd)
	}
	if strings.TrimSpace(executablePath) == "" {
		return "", fmt.Errorf("executable path is empty")
	}
	if resolved, err := ResolveExecutablePath(executablePath); err == nil {
		executablePath = resolved
		if target, err := filepath.EvalSymlinks(resolved); err == nil {
			executablePath = target
		}
	}
	return absolutePath(cwd, filepath.Dir(executablePath))
}

func absolutePath(base string, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func isSourceRepositoryRoot(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return fields[1] == sourceModule
		}
	}
	return false
}
