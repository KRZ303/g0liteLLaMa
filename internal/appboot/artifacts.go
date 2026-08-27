package appboot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/launch"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

const startupRuntimeInspectionTimeout = 3 * time.Second

type applicationArtifacts struct {
	root              string
	home              platform.ApplicationHome
	defaultModelFile  string
	llamaRuntimeRoot  string
	backendConfigPath string
	modelCatalog      *catalog.Catalog
	runtimeInstaller  *runtimeinstaller.Installer
	backendProber     *backendprobe.Prober
	hostConfiguration *platform.HostConfigurationService
}

func newApplicationArtifacts(explicitRoot string, executablePath string, installerConfigs ...runtimeinstaller.Config) (applicationArtifacts, error) {
	home, err := platform.ResolveApplicationHome(explicitRoot, executablePath)
	if err != nil {
		return applicationArtifacts{}, err
	}
	root := home.Path
	modelRoot := home.ModelPath
	if modelRoot == "" {
		modelRoot = filepath.Join(root, "models")
	}
	llamaRuntimeRoot := filepath.Join(root, "llama-runtimes")
	backendConfigPath := runtimeconfig.DefaultPath(root)
	if envRoot := strings.TrimSpace(os.Getenv("LLAMA_RUNTIME_ROOT")); envRoot != "" {
		llamaRuntimeRoot = applicationRelativePath(root, envRoot)
	}
	if envPath := strings.TrimSpace(os.Getenv("RUNTIME_BACKEND_CONFIG")); envPath != "" {
		backendConfigPath = applicationRelativePath(root, envPath)
	}
	databasePath := filepath.Join(root, "g0litellama.db")
	databaseSource := "application home"
	if envPath := strings.TrimSpace(os.Getenv("G0LITELLAMA_DB_PATH")); envPath != "" {
		databasePath = filepath.Clean(envPath)
		databaseSource = "environment"
	}
	llamaRuntimeSource := "application home"
	if strings.TrimSpace(os.Getenv("LLAMA_RUNTIME_ROOT")) != "" {
		llamaRuntimeSource = "environment"
	}
	backendConfigSource := "application home"
	if strings.TrimSpace(os.Getenv("RUNTIME_BACKEND_CONFIG")) != "" {
		backendConfigSource = "environment"
	}
	installerConfig := runtimeinstaller.Config{}
	if len(installerConfigs) > 0 {
		installerConfig = installerConfigs[0]
	}
	installerConfig.Root = root
	installer := runtimeinstaller.New(installerConfig)
	return applicationArtifacts{
		root:              root,
		home:              home,
		defaultModelFile:  filepath.Join(modelRoot, litert.DefaultModelDirectory, litert.DefaultModelFileName),
		llamaRuntimeRoot:  llamaRuntimeRoot,
		backendConfigPath: backendConfigPath,
		modelCatalog:      catalog.NewDefault(modelRoot),
		runtimeInstaller:  installer,
		backendProber: backendprobe.New(backendprobe.Config{
			Root:              root,
			BackendConfigPath: backendConfigPath,
			RuntimeLister:     installer,
		}),
		hostConfiguration: platform.NewHostConfigurationService(platform.HostConfigurationOptions{
			Current: home, DatabasePath: databasePath, DatabaseSource: databaseSource,
			LlamaRuntimeRoot: llamaRuntimeRoot, LlamaRuntimeSource: llamaRuntimeSource,
			BackendConfigPath: backendConfigPath, BackendConfigSource: backendConfigSource,
		}),
	}, nil
}

func applicationRelativePath(root string, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}

func selectedLiteRTExecutable(installer *runtimeinstaller.Installer) string {
	return selectedLiteRTExecutableWithin(installer, startupRuntimeInspectionTimeout)
}

func selectedLiteRTExecutableWithin(installer *runtimeinstaller.Installer, timeout time.Duration) string {
	executable, _ := selectedLiteRTExecutableResult(installer, timeout)
	return executable
}

func selectedLiteRTExecutableResult(installer *runtimeinstaller.Installer, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	runtime, err := installer.SelectedLiteRT(ctx)
	if err != nil {
		return "", err
	}
	return runtime.Executable, nil
}

func liteRTDefaultsResolver(installer *runtimeinstaller.Installer, followSelection bool, fallbackExecutable string, modelPath string) func() (string, string) {
	return func() (string, string) {
		if followSelection {
			return selectedLiteRTExecutable(installer), modelPath
		}
		return fallbackExecutable, modelPath
	}
}

func launchProfileFromStore(profile store.WizardState) launch.Profile {
	return launch.Profile{
		Runtime: profile.Runtime, Backend: profile.Backend, Role: profile.Role,
		Device: profile.Device, Variant: profile.Variant, ModelID: profile.ModelID,
		OffloadMode: profile.OffloadMode, OptionOverrides: cloneLaunchOptions(profile.OptionOverrides),
		CustomArgs: append([]string(nil), profile.CustomArgs...), RemovedDefaults: append([]string(nil), profile.RemovedDefaults...),
	}
}

func storeProfileFromLaunch(profile launch.Profile) store.WizardState {
	return store.WizardState{
		Runtime: profile.Runtime, Backend: profile.Backend, Role: profile.Role,
		Device: profile.Device, Variant: profile.Variant, ModelID: profile.ModelID,
		OffloadMode: profile.OffloadMode, OptionOverrides: cloneLaunchOptions(profile.OptionOverrides),
		CustomArgs: append([]string(nil), profile.CustomArgs...), RemovedDefaults: append([]string(nil), profile.RemovedDefaults...),
	}
}

func cloneLaunchOptions(options map[string]string) map[string]string {
	cloned := make(map[string]string, len(options))
	for key, value := range options {
		cloned[key] = value
	}
	return cloned
}

func managedRunnerExecutables(
	ctx context.Context,
	installer *runtimeinstaller.Installer,
	runners control.RunnerController,
	liteRTDefaults func() (string, string),
) []string {
	executables := []string{}
	if liteRTDefaults != nil {
		executable, _ := liteRTDefaults()
		if strings.TrimSpace(executable) != "" {
			executables = append(executables, executable)
		}
	}
	if installer != nil {
		if candidates, err := installer.List(ctx); err == nil {
			for _, candidate := range candidates {
				if candidate.Kind != runtimeinstaller.KindLlamaCPP || !candidate.Installed {
					continue
				}
				if executable := runtimeinstaller.FindLlamaServerExecutable(candidate.TargetFolder); executable != "" {
					executables = append(executables, executable)
				}
			}
		}
	}
	if runners != nil {
		for _, runner := range runners.Snapshot().Runners {
			if runner.Launch && strings.TrimSpace(runner.Executable) != "" {
				executables = append(executables, runner.Executable)
			}
		}
	}
	return executables
}
