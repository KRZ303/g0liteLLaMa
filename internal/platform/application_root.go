package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	sourceModule       = "g0litellama"
	ApplicationHomeEnv = "G0LITELLAMA_HOME"
	applicationDirName = ".g0liteLLaMa"
)

type ApplicationHome struct {
	Path         string
	Source       string
	DefaultPath  string
	AppPath      string
	AdjacentPath string
	ConfigPath   string
	ModelPath    string
	ModelSource  string
}

type applicationHomeConfig struct {
	Home      string `json:"home"`
	ModelPath string `json:"modelPath,omitempty"`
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
		value, source = strings.TrimSpace(config.Home), "config"
	}
	if value == "" {
		value, source = defaultPath, "default"
	}
	resolved, err := resolveHomePath(value, cwd, home)
	if err != nil {
		return ApplicationHome{}, err
	}
	if err := validateHomePath(resolved); err != nil {
		return ApplicationHome{}, err
	}
	modelPath := filepath.Join(resolved, "models")
	modelSource := "application home"
	if configErr == nil && strings.TrimSpace(config.ModelPath) != "" {
		modelPath, err = resolveStoragePath(config.ModelPath, cwd, home, "model folder")
		if err != nil {
			return ApplicationHome{}, err
		}
		modelSource = "config"
	}
	return ApplicationHome{
		Path:         resolved,
		Source:       source,
		DefaultPath:  defaultPath,
		AppPath:      appPath,
		AdjacentPath: filepath.Join(filepath.Dir(appPath), applicationDirName),
		ConfigPath:   configPath,
		ModelPath:    modelPath,
		ModelSource:  modelSource,
	}, nil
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
	resolved, err := resolveHomePath(value, cwd, home)
	if err != nil {
		return "", err
	}
	if err := validateHomePath(resolved); err != nil {
		return "", err
	}
	configPath := filepath.Join(home, applicationDirName, "config.json")
	config, _ := readApplicationHomeConfig(configPath)
	config.Home = resolved
	if err := writeApplicationHomeConfig(configPath, config); err != nil {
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
	resolved, err := resolveStoragePath(value, cwd, home, "model folder")
	if err != nil {
		return "", err
	}
	configPath := filepath.Join(home, applicationDirName, "config.json")
	config, _ := readApplicationHomeConfig(configPath)
	config.ModelPath = resolved
	if err := writeApplicationHomeConfig(configPath, config); err != nil {
		return "", err
	}
	return resolved, nil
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
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create application home config directory: %w", err)
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "config.json.tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err = tmp.Write(append(data, '\n')); err == nil {
		err = tmp.Close()
	} else {
		_ = tmp.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(tmpName, path)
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
