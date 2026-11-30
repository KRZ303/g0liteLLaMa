package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/proxy"
	"g0litellama/internal/server"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

const (
	realRuntimeEnv              = "G0LITELLAMA_E2E_REAL"
	timeoutEnv                  = "G0LITELLAMA_E2E_TIMEOUT_SECONDS"
	liteRTBackendProbeSentinel  = "G0LITELLAMA_PROBE_OK"
	liteRTOpenVINONPUDeviceLog  = "Using Intel OpenVINO device: NPU"
	managedLiteRTRerankBoundary = "unsupported-upstream: LiteRT-LM 0.20.0 exposes no /v1/rerank"
)

type RuntimeBackendResult struct {
	RunnerID     string
	Endpoint     string
	ResponseText string
	Receipt      RuntimeBackendReceipt
}

type RuntimeBackendReceipt struct {
	Modalities                   *RuntimeBackendModalityReceipt      `json:"modalities,omitempty"`
	ExternalLiteRTProbe          *RuntimeBackendExternalProbeReceipt `json:"externalLiteRTProbe,omitempty"`
	Cache                        *RuntimeBackendCacheReceipt         `json:"cache,omitempty"`
	Runtime                      string                              `json:"runtime"`
	RepositoryRevision           string                              `json:"repositoryRevision"`
	Executable                   string                              `json:"executable"`
	ModelID                      string                              `json:"modelId"`
	ModelPath                    string                              `json:"modelPath"`
	Backend                      string                              `json:"backend"`
	ManagedRuntimeCandidate      string                              `json:"managedRuntimeCandidate,omitempty"`
	ManagedRuntimeGeneration     string                              `json:"managedRuntimeGeneration,omitempty"`
	Initial                      RuntimeBackendProcessReceipt        `json:"initial"`
	Restart                      *RuntimeBackendProcessReceipt       `json:"restart,omitempty"`
	DedicatedRerankerDisposition string                              `json:"dedicatedRerankerDisposition,omitempty"`
}

type RuntimeBackendModalityReceipt struct {
	Backend       string `json:"backend"`
	VisionBackend string `json:"visionBackend"`
	AudioBackend  string `json:"audioBackend"`
	ImageResponse string `json:"imageResponse"`
	AudioResponse string `json:"audioResponse"`
}

type RuntimeBackendExternalProbeReceipt struct {
	Command            []string `json:"command"`
	Classification     string   `json:"classification"`
	HardwareIdentity   string   `json:"hardwareIdentity,omitempty"`
	RuntimeDeviceProof string   `json:"runtimeDeviceProof,omitempty"`
}

type RuntimeBackendCacheReceipt struct {
	Initial                 RuntimeBackendCacheState  `json:"initial"`
	Restart                 RuntimeBackendCacheState  `json:"restart"`
	ReusedFiles             []string                  `json:"reusedFiles"`
	AfterCloseRetainedFiles []RuntimeBackendCacheFile `json:"afterCloseRetainedFiles"`
	CleanupRoot             string                    `json:"cleanupRoot"`
	CleanupRemoved          bool                      `json:"cleanupRemoved"`
}

type RuntimeBackendCacheState struct {
	VisionBackend         string                    `json:"visionBackend"`
	AudioBackend          string                    `json:"audioBackend"`
	ConfigPath            string                    `json:"configPath"`
	Backend               string                    `json:"backend"`
	MaxNumTokens          int                       `json:"maxNumTokens"`
	CPUThreadCount        int                       `json:"cpuThreadCount,omitempty"`
	Mode                  string                    `json:"mode"`
	CachePath             string                    `json:"cachePath"`
	DirectoryMode         string                    `json:"directoryMode,omitempty"`
	OwnerOnlyProtectedACL bool                      `json:"ownerOnlyProtectedAcl,omitempty"`
	Files                 []RuntimeBackendCacheFile `json:"files"`
}

type RuntimeBackendCacheFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type RuntimeBackendProcessReceipt struct {
	PID      int                    `json:"pid"`
	Command  []string               `json:"command"`
	State    string                 `json:"state"`
	Health   string                 `json:"health"`
	Exchange RuntimeBackendExchange `json:"exchange"`
}

type RuntimeBackendExchange struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Request  string `json:"request"`
	Status   int    `json:"status"`
	Response string `json:"response"`
}

func SuiteOptionsFromEnvironment() SuiteOptions {
	repoRoot := findRepoRoot()
	return SuiteOptions{
		RepoRoot:           repoRoot,
		RepositoryRevision: runtimeBackendRepositoryRevision(repoRoot),
		BackendConfigPath:  os.Getenv("RUNTIME_BACKEND_CONFIG"),
		ModelRoot:          os.Getenv("G0LITELLAMA_E2E_MODEL_ROOT"),
		LiteRTExecutable:   os.Getenv("LITERT_LM_BIN"),
		LlamaExecutable:    os.Getenv("LLAMA_SERVER_BIN"),
		LiteRTRuntimeRoot:  os.Getenv("LITERT_RUNTIME_ROOT"),
		LlamaRuntimeRoot:   os.Getenv("LLAMA_RUNTIME_ROOT"),
		ForceReal:          RealRuntimeE2EForced(),
	}
}

func runtimeBackendRepositoryRevision(repoRoot string) string {
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return ""
	}
	headOutput, err := exec.Command("git", "-C", repoRoot, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(headOutput))
	if head == "" {
		return ""
	}

	trackedDiff, err := exec.Command("git", "-C", repoRoot, "diff", "--binary", "HEAD").Output()
	if err != nil {
		return ""
	}
	untrackedOutput, err := exec.Command(
		"git", "-C", repoRoot, "ls-files", "--others", "--exclude-standard", "-z",
	).Output()
	if err != nil {
		return ""
	}
	var untrackedPaths []string
	for _, path := range bytes.Split(untrackedOutput, []byte{0}) {
		if len(path) != 0 {
			untrackedPaths = append(untrackedPaths, string(path))
		}
	}
	slices.Sort(untrackedPaths)
	if len(trackedDiff) == 0 && len(untrackedPaths) == 0 {
		return head
	}

	var fingerprintInput bytes.Buffer
	writeField := func(value []byte) {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(value)))
		fingerprintInput.Write(length[:])
		fingerprintInput.Write(value)
	}
	writeField(trackedDiff)
	for _, path := range untrackedPaths {
		blob, err := runtimeBackendUntrackedBlob(repoRoot, path)
		if err != nil {
			return ""
		}
		blobHash := sha256.Sum256(blob)
		writeField([]byte(path))
		writeField(blobHash[:])
	}
	fingerprint := sha256.Sum256(fingerprintInput.Bytes())
	return fmt.Sprintf("%s+dirty.%x", head, fingerprint)
}

func runtimeBackendUntrackedBlob(repoRoot, path string) ([]byte, error) {
	cleanPath := filepath.Clean(filepath.FromSlash(path))
	if path == "" || filepath.IsAbs(path) || cleanPath == "." || cleanPath == ".." ||
		strings.HasPrefix(cleanPath, ".."+string(os.PathSeparator)) {
		return nil, fmt.Errorf("invalid untracked repository path %q", path)
	}
	absolutePath := filepath.Join(repoRoot, cleanPath)
	info, err := os.Lstat(absolutePath)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(absolutePath)
		if err != nil {
			return nil, err
		}
		return []byte(target), nil
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("untracked repository path %q is not a regular file", path)
	}
	return os.ReadFile(absolutePath)
}

func RealRuntimeE2EForced() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(realRuntimeEnv))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func RuntimeBackendE2ETimeout() time.Duration {
	value := strings.TrimSpace(os.Getenv(timeoutEnv))
	if value == "" {
		return 4 * time.Minute
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return 4 * time.Minute
	}
	return time.Duration(seconds) * time.Second
}

func RunRuntimeBackendCombo(
	ctx context.Context,
	combo RuntimeBackendCombo,
) (RuntimeBackendResult, error) {
	if combo.SkipReason != "" {
		return RuntimeBackendResult{}, fmt.Errorf("combo prerequisites missing: %s", combo.SkipReason)
	}

	accountHome, err := os.MkdirTemp("", "g0litellama-runtime-account-")
	if err != nil {
		return RuntimeBackendResult{}, err
	}
	defer os.RemoveAll(accountHome)
	accountStore, password, err := createRuntimeAccount(accountHome)
	if err != nil {
		return RuntimeBackendResult{}, err
	}

	port, err := pickFreePort()
	if err != nil {
		return RuntimeBackendResult{}, err
	}
	cacheRoot, cachePath, liteRTSettings, err := prepareRuntimeBackendCache(&combo)
	if err != nil {
		return RuntimeBackendResult{}, err
	}
	if cacheRoot != "" {
		defer os.RemoveAll(cacheRoot)
	}
	if cachePath != "" && strings.TrimSpace(combo.RepositoryRevision) == "" {
		return RuntimeBackendResult{}, errors.New("physical LiteRT default-cache receipt requires a repository revision")
	}

	runtimeSupervisor := supervisor.New(supervisor.Config{
		DisableDefaultLiteRT: true,
		Logs:                 server.NewLogBroadcaster(128),
		ImportModel:          true,
	})

	runnerID := comboRunnerID(combo)
	command := runtimeBackendCommand(combo, "127.0.0.1", port)
	createdID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		LiteRT:     liteRTSettings,
		ID:         runnerID,
		Runtime:    supervisor.Runtime(combo.Runtime),
		Role:       supervisor.Role(combo.Role),
		Backend:    supervisor.Backend(combo.RunnerBackend),
		Executable: combo.Executable,
		ModelPath:  combo.ModelPath,
		ModelID:    combo.ModelID,
		Host:       "127.0.0.1",
		Port:       port,
		Launch:     true,
		Command:    command,
	})
	if err != nil {
		return RuntimeBackendResult{}, fmt.Errorf("create runner: %w", err)
	}
	runnerID = createdID

	var result RuntimeBackendResult
	backendProof := ""
	var backendProbe *RuntimeBackendExternalProbeReceipt
	var cacheReceipt *RuntimeBackendCacheReceipt
	if err := withOptionalIsolatedHome(combo, func() error {
		if combo.Runtime == "litert" {
			backendProof, backendProbe, err = runLiteRTBackendProbe(ctx, combo)
			if err != nil {
				return err
			}
		}
		if err := runtimeSupervisor.StartRunner(ctx, runnerID); err != nil {
			return fmt.Errorf("start runner: %w", err)
		}
		runnerOpen := true
		defer func() {
			if !runnerOpen {
				return
			}
			closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, _ = runtimeSupervisor.CloseRunner(closeCtx, runnerID)
		}()

		path := runtimeBackendPath(combo.Role)
		upstream, ok := runtimeSupervisor.UpstreamForPath(path)
		if !ok || strings.TrimSpace(upstream) == "" {
			return fmt.Errorf("runner did not register %s route", combo.Role)
		}
		upstreamProxy, err := proxy.New(upstream)
		if err != nil {
			return fmt.Errorf("create proxy: %w", err)
		}
		upstreamProxy.SetTargetResolver(func(r *http.Request) (string, bool) {
			return runtimeSupervisor.UpstreamForPath(r.URL.Path)
		})

		api := server.New(server.Options{
			Account:          accountStore,
			Proxy:            upstreamProxy,
			Logs:             server.NewLogBroadcaster(128),
			RunnerController: supervisoradapter.NewRunnerController(runtimeSupervisor),
		})
		defer api.Close()
		httpServer := httptest.NewServer(api.Handler())
		defer httpServer.Close()
		client, err := loginRuntimeAccount(ctx, httpServer.URL, password, 0)
		if err != nil {
			return err
		}

		endpoint := httpServer.URL + path
		responseText, exchange, err := postRuntimeEndpoint(ctx, client, endpoint, combo)
		if err != nil {
			return err
		}
		initial, ok := runtimeSupervisor.Runner(runnerID)
		if !ok {
			return fmt.Errorf("runner %q disappeared after response", runnerID)
		}

		receipt := RuntimeBackendReceipt{
			ExternalLiteRTProbe: backendProbe,
			Runtime:             combo.Runtime,
			RepositoryRevision:  combo.RepositoryRevision,
			Executable:          combo.Executable,
			ModelID:             combo.ModelID,
			ModelPath:           combo.ModelPath,
			Backend:             combo.ConfigBackend,
			Initial:             runtimeBackendProcessReceipt(initial, exchange),
		}
		if combo.ConfigResult.ManagedRuntime != nil {
			receipt.ManagedRuntimeCandidate = combo.ConfigResult.ManagedRuntime.Candidate
			receipt.ManagedRuntimeGeneration = combo.ConfigResult.ManagedRuntime.Generation
		}
		if combo.Runtime == "litert" && (combo.Role == "" || combo.Role == "main") {
			modalityReceipt, err := postRuntimeModalities(ctx, client, httpServer.URL, runnerID, initial)
			if err != nil {
				return fmt.Errorf("physical LiteRT modalities: %w", err)
			}
			receipt.Modalities = modalityReceipt
		}
		if combo.Runtime == "litert" {
			if cachePath != "" {
				initialCache, err := runtimeBackendCacheState(initial, cachePath)
				if err != nil {
					return fmt.Errorf("record initial LiteRT cache: %w", err)
				}
				cacheReceipt = &RuntimeBackendCacheReceipt{
					Initial:     initialCache,
					CleanupRoot: cacheRoot,
				}
				receipt.Cache = cacheReceipt
			}
			receipt.DedicatedRerankerDisposition, err = managedLiteRTRerankerDisposition(runtimeSupervisor, combo)
			if err != nil {
				return err
			}
		}
		if combo.Runtime == "litert" && (combo.Role == "" || combo.Role == "main") {
			if err := runtimeSupervisor.RestartRunner(ctx, runnerID); err != nil {
				return fmt.Errorf("restart runner: %w", err)
			}
			restartText, restartExchange, err := postRuntimeEndpoint(ctx, client, endpoint, combo)
			if err != nil {
				return fmt.Errorf("post-restart response: %w", err)
			}
			if err := requireSameRerankOrder(exchange, restartExchange); err != nil {
				return err
			}
			restarted, ok := runtimeSupervisor.Runner(runnerID)
			if !ok {
				return fmt.Errorf("runner %q disappeared after restart", runnerID)
			}
			if initial.PID == 0 || restarted.PID == 0 || initial.PID == restarted.PID {
				return fmt.Errorf("restart PID evidence invalid: before=%d after=%d", initial.PID, restarted.PID)
			}
			restartReceipt := runtimeBackendProcessReceipt(restarted, restartExchange)
			if cacheReceipt != nil {
				restartCache, err := runtimeBackendCacheState(restarted, cachePath)
				if err != nil {
					return fmt.Errorf("record restarted LiteRT cache: %w", err)
				}
				if restartCache.ConfigPath != cacheReceipt.Initial.ConfigPath {
					return fmt.Errorf("LiteRT config path changed after restart: initial=%q restart=%q", cacheReceipt.Initial.ConfigPath, restartCache.ConfigPath)
				}
				reusedFiles, err := requireRuntimeBackendCacheFilesPreserved(cacheReceipt.Initial.Files, restartCache.Files)
				if err != nil {
					return fmt.Errorf("verify restarted LiteRT cache: %w", err)
				}
				cacheReceipt.Restart = restartCache
				cacheReceipt.ReusedFiles = reusedFiles
			}
			receipt.Restart = &restartReceipt
			responseText += "; restart: " + restartText
			if cacheReceipt != nil {
				closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				_, closeErr := runtimeSupervisor.CloseRunner(closeCtx, runnerID)
				cancel()
				if closeErr != nil {
					return fmt.Errorf("close runner before cache retention check: %w", closeErr)
				}
				runnerOpen = false
				afterCloseFiles, err := runtimeBackendCacheFiles(cachePath)
				if err != nil {
					return fmt.Errorf("record LiteRT cache after close: %w", err)
				}
				if _, err := requireRuntimeBackendCacheFilesPreserved(cacheReceipt.Restart.Files, afterCloseFiles); err != nil {
					return fmt.Errorf("verify LiteRT cache after close: %w", err)
				}
				cacheReceipt.AfterCloseRetainedFiles = afterCloseFiles
				if err := os.RemoveAll(cacheRoot); err != nil {
					return fmt.Errorf("remove LiteRT cache receipt root: %w", err)
				}
				if _, err := os.Stat(cacheRoot); !os.IsNotExist(err) {
					return fmt.Errorf("LiteRT cache receipt root survived cleanup: %v", err)
				}
				cacheReceipt.CleanupRemoved = true
			}
		}

		result = RuntimeBackendResult{
			RunnerID:     runnerID,
			Endpoint:     endpoint,
			ResponseText: strings.TrimPrefix(backendProof+"; "+responseText, "; "),
			Receipt:      receipt,
		}
		return nil
	}); err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = runtimeSupervisor.CloseRunner(closeCtx, runnerID)
		return RuntimeBackendResult{}, withRuntimeBackendProof(backendProof, err)
	}
	return result, nil
}

func prepareRuntimeBackendCache(combo *RuntimeBackendCombo) (string, string, *supervisor.LiteRTSettings, error) {
	if combo.Runtime != "litert" || (combo.Role != "" && combo.Role != "main") {
		return "", "", nil, nil
	}
	modelPath, err := filepath.EvalSymlinks(combo.ModelPath)
	if err != nil {
		return "", "", nil, fmt.Errorf("resolve LiteRT cache receipt model: %w", err)
	}
	root, err := os.MkdirTemp("", "g0litellama-e2e-default-cache.")
	if err != nil {
		return "", "", nil, fmt.Errorf("create LiteRT cache receipt root: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		_ = os.RemoveAll(root)
		return "", "", nil, fmt.Errorf("resolve LiteRT cache receipt root: %w", err)
	}
	if err := litert.ValidateModelID(combo.ModelID); err != nil {
		_ = os.RemoveAll(resolvedRoot)
		return "", "", nil, fmt.Errorf("validate LiteRT cache receipt model ID: %w", err)
	}
	combo.ModelPath = modelPath
	combo.liteRTRegistryDir = filepath.Join(resolvedRoot, "registry")
	cachePath := filepath.Join(combo.liteRTRegistryDir, "models", strings.ReplaceAll(combo.ModelID, "/", "--"))
	if _, err := os.Lstat(cachePath); !os.IsNotExist(err) {
		_ = os.RemoveAll(resolvedRoot)
		return "", "", nil, fmt.Errorf("LiteRT default cache path must start absent: %v", err)
	}
	backend := combo.RunnerBackend
	if backend == "" {
		backend = string(supervisor.BackendCPU)
	}
	settings := &supervisor.LiteRTSettings{
		Backend:       backend,
		VisionBackend: backend,
		AudioBackend:  string(supervisor.BackendCPU),
		MaxNumTokens:  16384,
		Cache:         "disk",
		UpstreamDefaults: []string{
			"cpuThreadCount",
			"gpuDecodeStepsPerSync",
			"speculativeDecoding",
			"activationDataType",
			"visionBackend",
			"audioBackend",
			"thinking",
			"thinkingBudget",
		},
	}
	settings.UpstreamDefaults = slices.DeleteFunc(settings.UpstreamDefaults, func(field string) bool {
		return field == "visionBackend" || field == "audioBackend"
	})
	if backend == string(supervisor.BackendNPU) {
		settings.AudioBackend = backend
	}
	if backend == string(supervisor.BackendCPU) {
		settings.CPUThreadCount = 6
		settings.UpstreamDefaults = slices.DeleteFunc(settings.UpstreamDefaults, func(field string) bool {
			return field == "cpuThreadCount"
		})
	}
	return resolvedRoot, cachePath, settings, nil
}

func runtimeBackendCacheState(runner supervisor.RunnerSnapshot, cachePath string) (RuntimeBackendCacheState, error) {
	if runner.LiteRT == nil || runner.LiteRT.ConfigPath == "" {
		return RuntimeBackendCacheState{}, errors.New("managed LiteRT runner has no private config path")
	}
	if runner.LiteRT.CachePath != "" {
		return RuntimeBackendCacheState{}, fmt.Errorf("unpatched LiteRT runner must use the upstream cache directory, got cachePath %q", runner.LiteRT.CachePath)
	}
	if !runtimeBackendCommandUsesConfig(runner.Command, runner.LiteRT.ConfigPath) {
		return RuntimeBackendCacheState{}, fmt.Errorf("runner command does not use private config %q", runner.LiteRT.ConfigPath)
	}
	data, err := os.ReadFile(runner.LiteRT.ConfigPath)
	if err != nil {
		return RuntimeBackendCacheState{}, fmt.Errorf("read private LiteRT config: %w", err)
	}
	var config struct {
		Models map[string]struct {
			Backend        string          `json:"backend"`
			VisionBackend  string          `json:"vision_backend"`
			AudioBackend   string          `json:"audio_backend"`
			MaxNumTokens   int             `json:"max_num_tokens"`
			CPUThreadCount int             `json:"cpu_thread_count"`
			Cache          string          `json:"cache"`
			CacheDir       json.RawMessage `json:"cache_dir"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return RuntimeBackendCacheState{}, fmt.Errorf("decode private LiteRT config: %w", err)
	}
	model, ok := config.Models[runner.ModelID]
	if !ok {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT config has no model %q", runner.ModelID)
	}
	if model.MaxNumTokens != 16384 {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT max_num_tokens = %d, want 16384", model.MaxNumTokens)
	}
	if model.Backend != runner.LiteRT.Backend {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT backend = %q, want %q", model.Backend, runner.LiteRT.Backend)
	}
	if model.VisionBackend != runner.LiteRT.VisionBackend {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT vision_backend = %q, want %q", model.VisionBackend, runner.LiteRT.VisionBackend)
	}
	if model.AudioBackend != runner.LiteRT.AudioBackend {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT audio_backend = %q, want %q", model.AudioBackend, runner.LiteRT.AudioBackend)
	}
	if runner.LiteRT.Backend == string(supervisor.BackendCPU) && model.CPUThreadCount != 6 {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT cpu_thread_count = %d, want 6", model.CPUThreadCount)
	}
	if model.Cache != "disk" {
		return RuntimeBackendCacheState{}, fmt.Errorf("private LiteRT cache = %q, want disk", model.Cache)
	}
	if len(model.CacheDir) != 0 {
		return RuntimeBackendCacheState{}, errors.New("unpatched LiteRT config must not contain cache_dir")
	}
	cacheInfo, err := os.Stat(cachePath)
	if err != nil {
		return RuntimeBackendCacheState{}, fmt.Errorf("inspect LiteRT cache directory: %w", err)
	}
	if !cacheInfo.IsDir() {
		return RuntimeBackendCacheState{}, fmt.Errorf("LiteRT cache path is not a directory: %s", cachePath)
	}
	directoryMode := ""
	if runtime.GOOS != "windows" {
		directoryMode = fmt.Sprintf("%04o", cacheInfo.Mode().Perm())
	}
	files, err := runtimeBackendCacheFiles(cachePath)
	if err != nil {
		return RuntimeBackendCacheState{}, err
	}
	return RuntimeBackendCacheState{
		ConfigPath:     runner.LiteRT.ConfigPath,
		Backend:        model.Backend,
		VisionBackend:  model.VisionBackend,
		AudioBackend:   model.AudioBackend,
		MaxNumTokens:   model.MaxNumTokens,
		CPUThreadCount: model.CPUThreadCount,
		Mode:           model.Cache,
		CachePath:      cachePath,
		DirectoryMode:  directoryMode,
		Files:          files,
	}, nil
}

func runtimeBackendCommandUsesConfig(command []string, configPath string) bool {
	for index, argument := range command {
		if argument == "--config" && index+1 < len(command) && command[index+1] == configPath {
			return true
		}
		if argument == "--config="+configPath {
			return true
		}
	}
	return false
}

func runtimeBackendCacheFiles(cachePath string) ([]RuntimeBackendCacheFile, error) {
	files := []RuntimeBackendCacheFile{}
	hasData := false
	err := filepath.Walk(cachePath, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !info.Mode().IsRegular() ||
			(!strings.Contains(info.Name(), ".xnnpack_cache") && !strings.Contains(info.Name(), "_mldrift_")) {
			return nil
		}
		relative, err := filepath.Rel(cachePath, path)
		if err != nil {
			return err
		}
		files = append(files, RuntimeBackendCacheFile{Path: filepath.ToSlash(relative), Size: info.Size()})
		if info.Size() > 0 {
			hasData = true
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk LiteRT cache files: %w", err)
	}
	if !hasData {
		return nil, errors.New("LiteRT cache has no non-empty runtime-created data file")
	}
	slices.SortFunc(files, func(left, right RuntimeBackendCacheFile) int {
		return strings.Compare(left.Path, right.Path)
	})
	return files, nil
}

func requireRuntimeBackendCacheFilesPreserved(before, after []RuntimeBackendCacheFile) ([]string, error) {
	afterByPath := make(map[string]int64, len(after))
	for _, file := range after {
		afterByPath[file.Path] = file.Size
	}
	reused := make([]string, 0, len(before))
	for _, file := range before {
		size, ok := afterByPath[file.Path]
		if !ok {
			return nil, fmt.Errorf("cache file %q disappeared", file.Path)
		}
		if size < file.Size {
			return nil, fmt.Errorf("cache file %q was truncated from %d to %d bytes", file.Path, file.Size, size)
		}
		reused = append(reused, file.Path)
	}
	slices.Sort(reused)
	return reused, nil
}

func runtimeBackendProcessReceipt(
	runner supervisor.RunnerSnapshot,
	exchange RuntimeBackendExchange,
) RuntimeBackendProcessReceipt {
	return RuntimeBackendProcessReceipt{
		PID:      runner.PID,
		Command:  append([]string(nil), runner.Command...),
		State:    string(runner.State),
		Health:   string(runner.Health),
		Exchange: exchange,
	}
}

func managedLiteRTRerankerDisposition(
	runtimeSupervisor *supervisor.Supervisor,
	combo RuntimeBackendCombo,
) (string, error) {
	port, err := pickFreePort()
	if err != nil {
		return "", err
	}
	createdID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:         comboRunnerID(combo) + "-dedicated-reranker",
		Runtime:    supervisor.RuntimeLiteRT,
		Role:       supervisor.RoleReranking,
		Backend:    supervisor.Backend(combo.RunnerBackend),
		Executable: combo.Executable,
		ModelPath:  combo.ModelPath,
		ModelID:    combo.ModelID,
		Host:       "127.0.0.1",
		Port:       port,
		Launch:     true,
	})
	if err == nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = runtimeSupervisor.CloseRunner(closeCtx, createdID)
		return "", errors.New("managed dedicated LiteRT reranker was accepted")
	}
	if !strings.Contains(err.Error(), "selected main runner adapter") ||
		!strings.Contains(err.Error(), "dedicated LiteRT reranker") {
		return "", fmt.Errorf("unexpected managed dedicated LiteRT rejection: %w", err)
	}
	return managedLiteRTRerankBoundary + "; managed rejection: " + err.Error(), nil
}

func withRuntimeBackendProof(proof string, err error) error {
	proof = strings.TrimSpace(proof)
	if proof == "" || err == nil {
		return err
	}
	return fmt.Errorf("%s; %w", proof, err)
}

func runLiteRTBackendProbe(ctx context.Context, combo RuntimeBackendCombo) (string, *RuntimeBackendExternalProbeReceipt, error) {
	if err := litert.EnsureModelImported(ctx, combo.Executable, combo.ModelPath, combo.ModelID); err != nil {
		return "", nil, fmt.Errorf("import LiteRT model for backend probe: %w", err)
	}
	command := liteRTBackendProbeCommand(ctx, combo)
	provenance := "external executable"
	if managed := combo.ConfigResult.ManagedRuntime; managed != nil {
		provenance = "selected managed generation " + managed.Generation
	}
	receipt := &RuntimeBackendExternalProbeReceipt{
		Command:        append([]string(nil), command.Args...),
		Classification: "direct/unsupervised LiteRT-LM CLI probe using " + provenance + "; uses upstream --cache=disk without custom cache_dir; shares the isolated registry cache with the subsequent supervised runner, whose execution is recorded separately",
	}
	output, err := command.CombinedOutput()
	if err != nil {
		return "", receipt, fmt.Errorf("LiteRT %s real response: %w: %s", combo.ConfigBackend, err, strings.TrimSpace(string(output)))
	}
	response := strings.TrimSpace(string(output))
	npuProbe := combo.ConfigBackend == "npu" || combo.RunnerBackend == "npu"
	if npuProbe {
		hardwareIdentity, err := liteRTNPUHardwareIdentity(ctx)
		if err != nil {
			return "", receipt, fmt.Errorf("LiteRT NPU physical evidence: %w", err)
		}
		receipt.HardwareIdentity = hardwareIdentity
		receipt.RuntimeDeviceProof = liteRTNPURuntimeDeviceProof(response, hardwareIdentity)
	}
	if err := validateLiteRTBackendProbeResponse(combo, response, receipt.HardwareIdentity, receipt.RuntimeDeviceProof); err != nil {
		if npuProbe {
			return "", receipt, fmt.Errorf("LiteRT NPU physical evidence: %w", err)
		}
		return "", receipt, fmt.Errorf("LiteRT %s real response: %w: %s", combo.ConfigBackend, err, response)
	}
	return "LiteRT " + combo.ConfigBackend + " real response: " + response, receipt, nil
}

func validateLiteRTBackendProbeOutput(output string) error {
	if strings.TrimSpace(output) != liteRTBackendProbeSentinel {
		return errors.New("inference did not return the exact success sentinel")
	}
	return nil
}

func validateLiteRTBackendProbeResponse(combo RuntimeBackendCombo, response, hardwareIdentity, runtimeDeviceProof string) error {
	if combo.ConfigBackend == "npu" || combo.RunnerBackend == "npu" {
		return validateLiteRTNPUPhysicalEvidence(response, hardwareIdentity, runtimeDeviceProof)
	}
	return validateLiteRTBackendProbeOutput(response)
}

type liteRTNPUDeviceIdentity struct {
	FriendlyName string `json:"FriendlyName"`
	InstanceID   string `json:"InstanceId"`
	Status       string `json:"Status"`
}

func liteRTNPUHardwareIdentity(ctx context.Context) (string, error) {
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("NPU hardware identity is unavailable on %s", runtime.GOOS)
	}
	const script = `$device = Get-PnpDevice -PresentOnly | Where-Object { $_.FriendlyName -match 'NPU|Neural|AI Boost' } | Select-Object -First 1 FriendlyName,InstanceId,Status; if ($null -eq $device) { exit 3 }; $device | ConvertTo-Json -Compress`
	command := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("query present Windows NPU device: %w: %s", err, strings.TrimSpace(string(output)))
	}
	identity := strings.TrimSpace(string(output))
	if err := validateLiteRTNPUHardwareIdentity(identity); err != nil {
		return "", err
	}
	return identity, nil
}

func validateLiteRTNPUHardwareIdentity(identity string) error {
	var device liteRTNPUDeviceIdentity
	if err := json.Unmarshal([]byte(strings.TrimSpace(identity)), &device); err != nil {
		return errors.New("NPU hardware identity is not a physical Windows device record")
	}
	if strings.TrimSpace(device.FriendlyName) == "" || strings.TrimSpace(device.InstanceID) == "" {
		return errors.New("NPU hardware identity lacks a friendly name or instance ID")
	}
	friendlyName := strings.ToLower(strings.TrimSpace(device.FriendlyName))
	if friendlyName == "npu" || friendlyName == "openvino" {
		return errors.New("NPU hardware identity is only a configured backend label")
	}
	instanceID := strings.ToUpper(strings.TrimSpace(device.InstanceID))
	if !strings.HasPrefix(instanceID, `PCI\VEN_8086&`) {
		return errors.New("NPU hardware identity is not an Intel PCI VEN_8086 device")
	}
	if strings.TrimSpace(device.Status) == "" {
		return errors.New("NPU hardware identity lacks device status")
	}
	return nil
}

func liteRTNPURuntimeDeviceProof(output, hardwareIdentity string) string {
	var proof []string
	evidence := output + "\n" + hardwareIdentity
	for _, line := range strings.Split(strings.ReplaceAll(evidence, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		upper := strings.ToUpper(line)
		if line != "" && (strings.Contains(lower, "npu") || strings.Contains(lower, "openvino") || strings.Contains(upper, "VEN_")) {
			proof = append(proof, line)
		}
	}
	return strings.Join(proof, "\n")
}

func validateLiteRTNPUPhysicalEvidence(response, hardwareIdentity, runtimeDeviceProof string) error {
	if !hasExactRuntimeBackendLine(response, liteRTBackendProbeSentinel) {
		return errors.New("NPU inference did not return an exact success sentinel line")
	}
	if err := validateLiteRTNPUHardwareIdentity(hardwareIdentity); err != nil {
		return err
	}
	lowerEvidence := strings.ToLower(response + "\n" + runtimeDeviceProof)
	for _, fallback := range []string{
		"cpuaccelerator",
		"xnnpack",
		"cpu fallback",
		"cpu accelerator",
		"cpu device",
		"device=cpu",
		"device: cpu",
		"openvino cpu",
	} {
		if strings.Contains(lowerEvidence, fallback) {
			return fmt.Errorf("NPU runtime proof contains CPU fallback evidence %q", fallback)
		}
	}
	lowerRuntimeProof := strings.ToLower(runtimeDeviceProof)
	if strings.Contains(lowerRuntimeProof, "configured openvino npu inference execution backend") {
		return errors.New("NPU runtime proof contains only a configured OpenVINO NPU backend label")
	}
	if strings.Contains(lowerRuntimeProof, "amd") || hasLiteRTRuntimeNonIntelVendor(runtimeDeviceProof) {
		return errors.New("NPU runtime proof identifies a non-Intel device vendor")
	}
	if !hasLiteRTOpenVINONPUDeviceLog(runtimeDeviceProof) {
		return fmt.Errorf("NPU runtime proof lacks %q", liteRTOpenVINONPUDeviceLog)
	}
	if !hasLiteRTOpenVINONPUIdentity(runtimeDeviceProof) {
		return errors.New("NPU runtime proof lacks an OpenVINO NPU device identity")
	}
	if !strings.Contains(strings.ToUpper(runtimeDeviceProof), "VEN_8086") {
		return errors.New("NPU runtime proof lacks Intel VEN_8086 device evidence")
	}
	return nil
}

func hasLiteRTOpenVINONPUDeviceLog(proof string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(proof, "\r\n", "\n"), "\n") {
		const prefix = "INFO: ["
		const suffix = "] " + liteRTOpenVINONPUDeviceLog
		if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
			continue
		}

		location := line[len(prefix) : len(line)-len(suffix)]
		separator := strings.LastIndexByte(location, ':')
		if separator <= 0 || separator == len(location)-1 {
			continue
		}
		source, lineNumber := location[:separator], location[separator+1:]
		if source != "invocation_context.cc" &&
			!strings.HasSuffix(source, "/invocation_context.cc") &&
			!strings.HasSuffix(source, `\invocation_context.cc`) {
			continue
		}
		if strings.ContainsAny(source, "[]\r\n") {
			continue
		}
		validLineNumber := true
		for _, character := range lineNumber {
			if character < '0' || character > '9' {
				validLineNumber = false
				break
			}
		}
		if validLineNumber {
			return true
		}
	}
	return false
}

func hasLiteRTOpenVINONPUIdentity(proof string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(proof, "\r\n", "\n"), "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "openvino") && strings.Contains(lower, "npu") {
			return true
		}
	}
	return false
}

func hasLiteRTRuntimeNonIntelVendor(proof string) bool {
	remaining := strings.ToUpper(proof)
	for {
		index := strings.Index(remaining, "VEN_")
		if index < 0 {
			return false
		}
		remaining = remaining[index+len("VEN_"):]
		if len(remaining) < 4 || remaining[:4] != "8086" {
			return true
		}
		remaining = remaining[4:]
	}
}

func hasExactRuntimeBackendLine(output, want string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

func liteRTBackendProbeCommand(ctx context.Context, combo RuntimeBackendCombo) *exec.Cmd {
	temperature := 0.0
	return litert.BuildRunCommandContext(ctx, combo.Executable, litert.RunRequest{
		ModelID:      combo.ModelID,
		Backend:      combo.ConfigBackend,
		Prompt:       "Reply with exactly " + liteRTBackendProbeSentinel,
		MaxNumTokens: 16384,
		Temperature:  &temperature,
		Cache:        "disk",
		Verbose:      combo.ConfigBackend == "npu" || combo.RunnerBackend == "npu",
	})
}

func runtimeBackendPath(role string) string {
	switch role {
	case "embedding":
		return "/v1/embeddings"
	case "reranking":
		return "/v1/rerank"
	default:
		return "/v1/chat/completions"
	}
}

func postRuntimeEndpoint(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	combo RuntimeBackendCombo,
) (string, RuntimeBackendExchange, error) {
	switch combo.Role {
	case "embedding":
		return postEmbedding(ctx, client, endpoint, combo.ModelID)
	case "reranking":
		return postRerankWithReceipt(ctx, client, endpoint, combo.ModelID)
	default:
		content, err := postChatCompletion(ctx, client, endpoint, combo.ModelID)
		if err != nil {
			return "", RuntimeBackendExchange{}, err
		}
		adapterEndpoint := strings.TrimSuffix(endpoint, "/v1/chat/completions") + "/v1/rerank"
		rerankResult, exchange, err := postRerankWithReceipt(ctx, client, adapterEndpoint, combo.ModelID)
		if err != nil {
			return "", exchange, fmt.Errorf("main-model rerank adapter: %w", err)
		}
		return content + "; main-model rerank: " + rerankResult, exchange, nil
	}
}

func postRuntimeModalities(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	runnerID string,
	runner supervisor.RunnerSnapshot,
) (*RuntimeBackendModalityReceipt, error) {
	if runner.LiteRT == nil {
		return nil, errors.New("LiteRT modality runner has no settings receipt")
	}
	backend := runner.LiteRT.Backend
	if backend == "" || runner.LiteRT.VisionBackend == "" || runner.LiteRT.AudioBackend == "" {
		return nil, fmt.Errorf("LiteRT modality backend receipt incomplete: main=%q vision=%q audio=%q", backend, runner.LiteRT.VisionBackend, runner.LiteRT.AudioBackend)
	}
	endpoint := strings.TrimSuffix(baseURL, "/") + "/g0litellama/v1/multimodal"
	imageText, err := postRuntimeModality(ctx, client, endpoint, runnerID, "Describe the image briefly.", map[string]any{
		"name":       "sample.png",
		"mimeType":   "image/png",
		"dataBase64": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMB/6X+XioAAAAASUVORK5CYII=",
	})
	if err != nil {
		return nil, fmt.Errorf("image on %s: %w", runner.LiteRT.VisionBackend, err)
	}
	audioText, err := postRuntimeModality(ctx, client, endpoint, runnerID, "Describe the attached audio briefly.", map[string]any{
		"name":       "silence.wav",
		"mimeType":   "audio/wav",
		"dataBase64": base64.StdEncoding.EncodeToString(runtimeBackendSilentWAV()),
	})
	if err != nil {
		return nil, fmt.Errorf("audio on %s: %w", runner.LiteRT.AudioBackend, err)
	}
	return &RuntimeBackendModalityReceipt{
		Backend:       backend,
		VisionBackend: runner.LiteRT.VisionBackend,
		AudioBackend:  runner.LiteRT.AudioBackend,
		ImageResponse: imageText,
		AudioResponse: audioText,
	}, nil
}

func postRuntimeModality(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	runnerID string,
	prompt string,
	attachment map[string]any,
) (string, error) {
	body, _, err := postJSONWithReceipt(ctx, client, endpoint, map[string]any{
		"runnerId": runnerID,
		"prompt":   prompt,
		"attachments": []map[string]any{
			attachment,
		},
	})
	if err != nil {
		return "", err
	}
	var response server.MultimodalRunResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if strings.TrimSpace(response.Text) == "" {
		return "", errors.New("response had no text")
	}
	return strings.TrimSpace(response.Text), nil
}

func runtimeBackendSilentWAV() []byte {
	const (
		sampleRate  = 16000
		sampleBytes = sampleRate * 2
	)
	wav := make([]byte, 44+sampleBytes)
	copy(wav[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 1)
	binary.LittleEndian.PutUint32(wav[24:28], sampleRate)
	binary.LittleEndian.PutUint32(wav[28:32], sampleRate*2)
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], sampleBytes)
	return wav
}

func postEmbedding(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	modelID string,
) (string, RuntimeBackendExchange, error) {
	body, exchange, err := postJSONWithReceipt(ctx, client, endpoint, map[string]any{"model": modelID, "input": []string{"hello", "world"}})
	if err != nil {
		return "", exchange, fmt.Errorf("embedding: %w", err)
	}
	var decoded struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil || len(decoded.Data) != 2 || len(decoded.Data[0].Embedding) == 0 ||
		len(decoded.Data[1].Embedding) != len(decoded.Data[0].Embedding) {
		return "", exchange, fmt.Errorf("invalid embedding response: %s", strings.TrimSpace(string(body)))
	}
	return fmt.Sprintf("2 vectors x %d dimensions", len(decoded.Data[0].Embedding)), exchange, nil
}

func postRerankWithReceipt(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	modelID string,
) (string, RuntimeBackendExchange, error) {
	body, exchange, err := postJSONWithReceipt(ctx, client, endpoint, map[string]any{
		"model":     modelID,
		"query":     "capital of France",
		"documents": []string{"France is a country in Europe, but this document does not name its capital.", "Paris is the capital of France.", "Bananas grow in warm climates."},
		"top_n":     3,
	})
	if err != nil {
		return "", exchange, fmt.Errorf("rerank: %w", err)
	}
	order, err := rerankOrder(body)
	if err != nil {
		return "", exchange, err
	}
	return fmt.Sprintf("3 ranks; top index %d", order[0]), exchange, nil
}

func rerankOrder(body []byte) ([]int, error) {
	var decoded struct {
		Results []struct {
			Index int `json:"index"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil || len(decoded.Results) != 3 {
		return nil, fmt.Errorf("invalid rerank response: %s", strings.TrimSpace(string(body)))
	}
	seen := [3]bool{}
	order := make([]int, len(decoded.Results))
	for index, result := range decoded.Results {
		if result.Index < 0 || result.Index >= len(seen) || seen[result.Index] {
			return nil, fmt.Errorf("invalid rerank indexes: %s", strings.TrimSpace(string(body)))
		}
		seen[result.Index] = true
		order[index] = result.Index
	}
	if order[0] != 1 {
		return nil, fmt.Errorf("rerank chose index %d, want relevant index 1: %s", order[0], strings.TrimSpace(string(body)))
	}
	return order, nil
}

func requireSameRerankOrder(initial, restart RuntimeBackendExchange) error {
	initialOrder, err := rerankOrder([]byte(initial.Response))
	if err != nil {
		return fmt.Errorf("read initial rerank order: %w", err)
	}
	restartOrder, err := rerankOrder([]byte(restart.Response))
	if err != nil {
		return fmt.Errorf("read post-restart rerank order: %w", err)
	}
	if !slices.Equal(initialOrder, restartOrder) {
		return fmt.Errorf("rerank order changed after restart: initial=%v restart=%v", initialOrder, restartOrder)
	}
	return nil
}

func postJSONWithReceipt(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	payload any,
) ([]byte, RuntimeBackendExchange, error) {
	exchange := RuntimeBackendExchange{Method: http.MethodPost}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, exchange, fmt.Errorf("encode payload: %w", err)
	}
	exchange.Request = string(body)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, exchange, fmt.Errorf("create request: %w", err)
	}
	exchange.Path = request.URL.EscapedPath()
	request.Header.Set("content-type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, exchange, fmt.Errorf("post request: %w", err)
	}
	defer response.Body.Close()
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return nil, exchange, fmt.Errorf("read response: %w", readErr)
	}
	exchange.Status = response.StatusCode
	exchange.Response = string(responseBody)
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, exchange, fmt.Errorf("status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return responseBody, exchange, nil
}

func postChatCompletion(ctx context.Context, client *http.Client, endpoint string, modelID string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model": modelID,
		"messages": []map[string]string{
			{"role": "user", "content": "Say OK."},
		},
		"stream":   false,
		"thinking": false,
		"chat_template_kwargs": map[string]any{
			"enable_thinking": false,
		},
	})
	if err != nil {
		return "", fmt.Errorf("encode chat payload: %w", err)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return "", fmt.Errorf("create chat request: %w", err)
	}
	request.Header.Set("content-type", "application/json")

	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("post chat completion: %w", err)
	}
	defer response.Body.Close()

	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return "", fmt.Errorf("read chat response: %w", readErr)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("chat completion status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var decoded struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &decoded); err != nil {
		return "", fmt.Errorf("decode chat response: %w: %s", err, strings.TrimSpace(string(responseBody)))
	}
	if len(decoded.Choices) == 0 {
		return "", fmt.Errorf("chat response had no choices: %s", strings.TrimSpace(string(responseBody)))
	}
	content := strings.TrimSpace(decoded.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("chat response had empty assistant content: %s", strings.TrimSpace(string(responseBody)))
	}
	return content, nil
}

func runtimeBackendCommand(combo RuntimeBackendCombo, host string, port int) []string {
	if combo.Runtime != "llamacpp" {
		return nil
	}
	modelID := combo.ModelID
	if modelID == "" {
		modelID = comboRunnerID(combo)
	}
	command := []string{
		combo.Executable,
		"-m",
		combo.ModelPath,
		"--alias",
		modelID,
		"--host",
		host,
		"--port",
		strconv.Itoa(port),
		"--reasoning",
		"off",
	}
	if llamaBackendUsesGPU(combo.RunnerBackend) {
		command = append(command, "--n-gpu-layers", "999")
	}
	switch combo.Role {
	case "embedding":
		command = append(command, "--embedding", "--pooling", "last")
	case "reranking":
		command = append(command, "--embedding", "--pooling", "rank", "--reranking")
	}
	return command
}

func llamaBackendUsesGPU(backend string) bool {
	switch backend {
	case "gpu", "metal", "vulkan", "cuda", "openvino", "sycl", "npu":
		return true
	default:
		return false
	}
}

func comboRunnerID(combo RuntimeBackendCombo) string {
	role := combo.Role
	if role == "" {
		role = "main"
	}
	return strings.NewReplacer("/", "-", "_", "-").Replace(
		"e2e-" + combo.Runtime + "-" + combo.ConfigBackend + "-" + role,
	)
}

func withOptionalIsolatedHome(combo RuntimeBackendCombo, run func() error) error {
	if combo.Runtime != "litert" {
		return run()
	}
	registry := combo.liteRTRegistryDir
	if registry == "" {
		root, err := os.MkdirTemp("", "g0litellama-e2e-registry.")
		if err != nil {
			return fmt.Errorf("create isolated LiteRT registry: %w", err)
		}
		defer os.RemoveAll(root)
		registry = filepath.Join(root, "registry")
	}
	previous, hadPrevious := os.LookupEnv("LITERT_LM_DIR")
	if err := os.Setenv("LITERT_LM_DIR", registry); err != nil {
		return fmt.Errorf("set isolated LiteRT registry: %w", err)
	}
	defer func() {
		if hadPrevious {
			_ = os.Setenv("LITERT_LM_DIR", previous)
		} else {
			_ = os.Unsetenv("LITERT_LM_DIR")
		}
	}()
	return run()
}

func pickFreePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("pick free port: %w", err)
	}
	defer listener.Close()

	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("free port listener address was %T", listener.Addr())
	}
	return address.Port, nil
}
