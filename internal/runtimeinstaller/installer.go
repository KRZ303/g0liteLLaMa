package runtimeinstaller

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/platform"
)

type Kind string

const (
	KindLiteRT   Kind = "litert"
	KindLlamaCPP Kind = "llamacpp"
)

var (
	ErrNoSelectedLiteRT               = errors.New("no managed LiteRT runtime is selected")
	errLegacyMutableLiteRTSelection   = errors.New("legacy mutable managed LiteRT selection is unsupported; reinstall or select an immutable generation")
	errInvalidLiteRTGenerationReceipt = errors.New("generation completion receipt is invalid")
)

// ManagedLiteRT is the validated selected runtime. Callers do not need to
// know how immutable generations are stored or selected.
type ManagedLiteRT struct {
	Executable string
	Identity   ManagedLiteRTIdentity
}

type ManagedFileIdentity struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type ManagedLiteRTIdentity struct {
	Candidate         string              `json:"candidate"`
	Generation        string              `json:"generation"`
	GenerationReceipt ManagedFileIdentity `json:"generationReceipt"`
	// PatchedEngine retains its wire name; it identifies the unmodified upstream engine.
	PatchedEngine        ManagedFileIdentity `json:"patchedEngine"`
	CompatibilityReceipt ManagedFileIdentity `json:"compatibilityReceipt"`
	RuntimeVersion       string              `json:"runtimeVersion"`
	APIVersion           string              `json:"apiVersion"`
	BuilderVersion       string              `json:"builderVersion"`
}

type Candidate struct {
	Key                  string   `json:"key"`
	Kind                 Kind     `json:"kind"`
	Backend              string   `json:"backend"`
	Platform             string   `json:"platform"`
	Version              string   `json:"version"`
	ReleaseVersion       string   `json:"releaseVersion,omitempty"`
	UpdateState          string   `json:"updateState"`
	Label                string   `json:"label"`
	TargetFolder         string   `json:"targetFolder"`
	SourceURL            string   `json:"sourceUrl,omitempty"`
	SourcePackage        string   `json:"sourcePackage,omitempty"`
	SHA256               string   `json:"sha256,omitempty"`
	Installed            bool     `json:"installed"`
	Selected             bool     `json:"selected"`
	Recommended          bool     `json:"recommended"`
	MissingPrerequisites []string `json:"missingPrerequisites,omitempty"`
	UnavailableReason    string   `json:"unavailableReason,omitempty"`
	Diagnostic           string   `json:"diagnostic,omitempty"`
	runtimeFolder        string
}

type Definition struct {
	Key               string
	Kind              Kind
	Backend           string
	Label             string
	Folder            string
	URL               string
	SHA256            string
	Archive           string
	Package           string
	PlatformOS        string
	PlatformArch      string
	Extras            []Archive
	OpenVINORuntime   bool
	UnavailableReason string
}

type Archive struct {
	URL     string
	SHA256  string
	Archive string
	// Flatten moves the archive's single top-level directory into the
	// llama-server directory, for companion libraries packed in their own folder.
	Flatten bool
}

type Config struct {
	Root               string
	LiteRTCacheDir     string
	GOOS               string
	GOARCH             string
	HTTPClient         *http.Client
	Definitions        []Definition
	OpenVINOPackageURL string
	LookupPath         func(string) (string, error)
	RunCommand         func(context.Context, string, []string, []string) error
	InspectCommand     func(context.Context, string, []string, []string) (string, error)
	CleanupBackup      func(string) error
	SyncDirectory      func(string) error
	// LiteRTCompatibility retains its legacy name for injecting an unmodified-source integrity contract.
	LiteRTCompatibility []byte
}

type Installer struct {
	root                string
	liteRTCacheDir      string
	goos                string
	goarch              string
	httpClient          *http.Client
	definitions         []Definition
	openVINOPackageURL  string
	lookupPath          func(string) (string, error)
	runCommand          func(context.Context, string, []string, []string) error
	inspectCommand      func(context.Context, string, []string, []string) (string, error)
	cleanupBackup       func(string) error
	syncDirectory       func(string) error
	liteRTCompatibility []byte
	diagnosticMu        sync.Mutex
	diagnostics         map[string]string
	validationMu        sync.Mutex
	validationCache     map[string]liteRTValidation
	// mutationMu serializes installs, selections, and deletions. operationMu
	// guards short state transitions so read paths can run during installs.
	mutationMu  sync.Mutex
	operationMu sync.RWMutex
}

type liteRTValidation struct {
	fingerprint string
	err         error
}

const (
	defaultOpenVINOPackageURL = "https://pypi.org/pypi/openvino"
	managedLlamaVersion       = "v1.1.0"
	managedLlamaRelease       = "b12774"
	llamaReleaseMarker        = ".g0litellama-llama-release"
	managedLiteRTVersion      = "0.20.0"
	// managedLiteRTCommit identifies the checked Python sources.
	managedLiteRTCommit     = "95df4c2a932b4917ace66fcfef6c154e8d2a6699"
	managedLiteRTPackage    = "litert-lm==" + managedLiteRTVersion
	managedLiteRTAPIPackage = "litert-lm-api==" + managedLiteRTVersion
	managedLiteRTBuilder    = "litert-lm-builder==" + managedLiteRTVersion
	// Core LiteRT and SentencePiece run the single-graph EmbeddingGemma server.
	managedLiteRTCoreVersion             = "2.2.0"
	managedSentencePieceVersion          = "0.2.2"
	liteRTInstallValidationTimeout       = 30 * time.Second
	liteRTStartupValidationTimeout       = 3 * time.Second
	liteRTGenerationSchema               = 1
	liteRTGenerationRoot                 = ".generations"
	liteRTCompleteMarker                 = ".complete.json"
	liteRTCleanupDiagnostic              = ".cleanup-diagnostic"
	maxManagedArchiveBytes         int64 = 8 << 30
	maxManagedExtractedBytes       int64 = 16 << 30
	maxManagedArchiveEntries             = 100_000
)

type liteRTSelection struct {
	SchemaVersion int    `json:"schemaVersion"`
	Candidate     string `json:"candidate"`
	Generation    string `json:"generation"`
}

type liteRTGenerationReceipt struct {
	SchemaVersion int    `json:"schemaVersion"`
	Candidate     string `json:"candidate"`
	Version       string `json:"version"`
}

// SelectedLiteRT resolves and validates the exact managed generation named by
// the selection marker. It never falls back to another generation or PATH.
func (i *Installer) SelectedLiteRT(ctx context.Context) (ManagedLiteRT, error) {
	i.operationMu.RLock()
	defer i.operationMu.RUnlock()
	def, target, err := i.selectedLiteRTTarget()
	if err != nil {
		return ManagedLiteRT{}, err
	}
	ctx = platform.WithCommandLogSource(ctx, "runtime:"+def.Key)
	if err := i.validateInstalledLiteRT(ctx, target); err != nil {
		return ManagedLiteRT{}, fmt.Errorf("selected managed LiteRT runtime %q is invalid: %w", def.Key, err)
	}
	executable := filepath.Join(target, "bin", executableNameForOS("litert-lm", i.goos))
	executable, err = platform.ResolveExecutablePath(executable)
	if err != nil {
		return ManagedLiteRT{}, fmt.Errorf("resolve selected managed LiteRT executable: %w", err)
	}
	contract, err := parseLiteRTCompatibilityContract(i.liteRTCompatibility)
	if err != nil {
		return ManagedLiteRT{}, err
	}
	engine, _, err := findManagedLiteRTEngine(target, contract.Modules[0].InstalledModulePath)
	if err != nil {
		return ManagedLiteRT{}, err
	}
	generation, err := filepath.Rel(i.runtimeRoot(KindLiteRT), target)
	if err != nil {
		return ManagedLiteRT{}, err
	}
	completion, err := managedFileIdentity(filepath.Join(target, liteRTCompleteMarker))
	if err != nil {
		return ManagedLiteRT{}, err
	}
	patchedEngine, err := managedFileIdentity(engine)
	if err != nil {
		return ManagedLiteRT{}, err
	}
	compatibility, err := managedFileIdentity(filepath.Join(target, liteRTCompatibilityMarker))
	if err != nil {
		return ManagedLiteRT{}, err
	}
	return ManagedLiteRT{
		Executable: executable,
		Identity: ManagedLiteRTIdentity{
			Candidate: def.Folder, Generation: filepath.ToSlash(generation),
			GenerationReceipt: completion, PatchedEngine: patchedEngine, CompatibilityReceipt: compatibility,
			RuntimeVersion: managedLiteRTVersion, APIVersion: managedLiteRTVersion, BuilderVersion: managedLiteRTVersion,
		},
	}, nil
}

func managedFileIdentity(path string) (ManagedFileIdentity, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ManagedFileIdentity{}, err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ManagedFileIdentity{}, err
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return ManagedFileIdentity{}, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return ManagedFileIdentity{}, err
	}
	if !info.Mode().IsRegular() {
		return ManagedFileIdentity{}, fmt.Errorf("managed identity path %q is not a regular file", resolved)
	}
	return ManagedFileIdentity{Path: resolved, SHA256: sha256Hex(data)}, nil
}

// FindLlamaServerExecutable resolves official llama.cpp archives regardless of
// whether the release puts the executable at the archive root or under bin/.
func FindLlamaServerExecutable(root string) string {
	return findLlamaServerExecutable(root, runtime.GOOS)
}

func findLlamaServerExecutable(root, goos string) string {
	var found string
	name := executableNameForOS("llama-server", goos)
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.EqualFold(entry.Name(), name) {
			return nil
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && (goos == "windows" || platform.ExecutableModeOK(info.Mode())) {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func New(config Config) *Installer {
	root := strings.TrimSpace(config.Root)
	if root == "" {
		root = "."
	}
	goos := config.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := config.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	client := config.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	lookupPath := config.LookupPath
	if lookupPath == nil {
		lookupPath = exec.LookPath
	}
	runCommand := config.RunCommand
	if runCommand == nil {
		runCommand = defaultRunCommand
	}
	inspectCommand := config.InspectCommand
	if inspectCommand == nil {
		inspectCommand = defaultInspectCommand
	}
	cleanupBackup := config.CleanupBackup
	if cleanupBackup == nil {
		cleanupBackup = os.RemoveAll
	}
	syncDirectory := config.SyncDirectory
	if syncDirectory == nil {
		syncDirectory = defaultSyncDirectory
	}
	liteRTCompatibility := config.LiteRTCompatibility
	if liteRTCompatibility == nil {
		liteRTCompatibility = managedLiteRTCompatibility
	}
	defs := config.Definitions
	if defs == nil {
		defs = defaultDefinitions()
	}
	return &Installer{
		root:                root,
		liteRTCacheDir:      config.LiteRTCacheDir,
		goos:                goos,
		goarch:              goarch,
		httpClient:          client,
		definitions:         defs,
		openVINOPackageURL:  firstNonEmpty(config.OpenVINOPackageURL, defaultOpenVINOPackageURL),
		lookupPath:          lookupPath,
		runCommand:          runCommand,
		inspectCommand:      inspectCommand,
		cleanupBackup:       cleanupBackup,
		syncDirectory:       syncDirectory,
		liteRTCompatibility: append([]byte(nil), liteRTCompatibility...),
		diagnostics:         make(map[string]string),
		validationCache:     make(map[string]liteRTValidation),
	}
}

func firstNonEmpty(value string, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func (i *Installer) List(ctx context.Context) ([]Candidate, error) {
	i.operationMu.RLock()
	defer i.operationMu.RUnlock()
	defs := i.platformDefinitions()
	out := make([]Candidate, 0, len(defs))
	for _, def := range defs {
		candidate, err := i.candidate(ctx, def, false)
		if err != nil {
			return nil, err
		}
		out = append(out, candidate)
	}
	return out, nil
}

func (i *Installer) Install(ctx context.Context, key string) (Candidate, error) {
	return i.InstallWithProgress(ctx, key, nil)
}

// InstallWithProgress reports download and installation phases for one candidate.
func (i *Installer) InstallWithProgress(ctx context.Context, key string, report func(InstallProgress)) (Candidate, error) {
	reportInstallPhase(report, "Waiting to install runtime")
	i.mutationMu.Lock()
	defer i.mutationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return Candidate{}, err
	}
	def, err := i.definition(key)
	if err != nil {
		return Candidate{}, err
	}
	ctx = platform.WithCommandLogSource(ctx, "runtime:"+def.Key)
	var diagnostic string
	committed := false
	switch def.Kind {
	case KindLiteRT:
		defer i.clearLiteRTValidation()
		reportInstallPhase(report, "Installing and checking LiteRT-LM")
		diagnostic, err = i.installLiteRT(ctx, def)
		if err != nil {
			return Candidate{}, err
		}
	case KindLlamaCPP:
		diagnostic, err = i.installLlama(ctx, def, report)
		if err != nil {
			return Candidate{}, err
		}
	default:
		return Candidate{}, fmt.Errorf("unsupported runtime kind %q", def.Kind)
	}
	committed = true
	i.operationMu.Lock()
	var commitErr error
	if def.Kind == KindLlamaCPP {
		commitErr = i.writeSelected(def, i.targetFolder(def))
	}
	if commitErr == nil {
		i.setDiagnostic(def.Key, diagnostic)
	}
	i.operationMu.Unlock()
	if commitErr != nil {
		return Candidate{}, commitErr
	}
	candidateContext := ctx
	if committed {
		candidateContext = context.WithoutCancel(ctx)
	}
	candidate, err := i.candidate(candidateContext, def, committed && def.Kind == KindLiteRT)
	if err != nil {
		return Candidate{}, err
	}
	if diagnostic != "" {
		candidate.Diagnostic = diagnostic
	}
	return candidate, nil
}

func (i *Installer) Select(ctx context.Context, key string) (Candidate, error) {
	i.mutationMu.Lock()
	defer i.mutationMu.Unlock()
	i.operationMu.Lock()
	defer i.operationMu.Unlock()
	def, err := i.definition(key)
	if err != nil {
		return Candidate{}, err
	}
	if def.Kind == KindLiteRT {
		i.clearLiteRTValidation()
	}
	candidate, err := i.candidate(ctx, def, false)
	if err != nil {
		return Candidate{}, err
	}
	if !candidate.Installed {
		if candidate.Diagnostic != "" {
			return Candidate{}, fmt.Errorf("runtime %q is not installed: %s", key, candidate.Diagnostic)
		}
		return Candidate{}, fmt.Errorf("runtime %q is not installed", key)
	}
	selectionTarget := candidate.TargetFolder
	if candidate.runtimeFolder != "" {
		selectionTarget = candidate.runtimeFolder
	}
	if def.Kind == KindLiteRT {
		if _, err := i.activateLiteRT(def, selectionTarget); err != nil {
			return Candidate{}, err
		}
	} else if err := i.writeSelected(def, selectionTarget); err != nil {
		return Candidate{}, err
	}
	candidate.Selected = true
	return candidate, nil
}

func (i *Installer) Delete(ctx context.Context, key string) error {
	i.mutationMu.Lock()
	defer i.mutationMu.Unlock()
	i.operationMu.Lock()
	defer i.operationMu.Unlock()
	def, err := i.definition(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if def.Kind == KindLiteRT {
		defer i.clearLiteRTValidation()
	}
	target := i.targetFolder(def)
	for _, path := range []string{target, i.generationRoot(def)} {
		if err := ensureInside(i.runtimeRoot(def.Kind), path); err != nil {
			return err
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	if i.selectedFolder(def.Kind) == def.Folder {
		if err := os.Remove(i.selectedPath(def.Kind)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	i.setDiagnostic(def.Key, "")
	return ctx.Err()
}

func (i *Installer) installLiteRT(ctx context.Context, def Definition) (diagnostic string, err error) {
	if err := i.checkLiteRTLinux(ctx); err != nil {
		return "", err
	}
	uv, err := i.uvForInstall(ctx)
	if err != nil {
		return "", err
	}
	root := i.runtimeRoot(def.Kind)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	generationRoot := i.generationRoot(def)
	if err := os.MkdirAll(generationRoot, 0o755); err != nil {
		return "", err
	}
	target, err := os.MkdirTemp(generationRoot, "generation-")
	if err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if cleanupErr := i.cleanupBackup(target); cleanupErr != nil {
			diagnostic := fmt.Sprintf("incomplete %s cleanup failed: %v", i.logicalRuntimePath(def, target), i.sanitizeRuntimeError(cleanupErr, target))
			i.setDiagnostic(def.Key, diagnostic)
			_ = i.writeCleanupDiagnostic(def, diagnostic)
			err = errors.Join(err, cleanupErr)
		}
	}()
	toolDir := filepath.Join(target, "tool")
	binDir := filepath.Join(target, "bin")
	env := []string{
		"UV_TOOL_DIR=" + toolDir,
		"UV_TOOL_BIN_DIR=" + binDir,
	}
	// Core LiteRT 2.2.0 has no Python 3.15 wheel.
	args := []string{
		"tool", "install", "--force", "--python", "3.14.10",
		"--with", managedLiteRTAPIPackage,
		"--with", managedLiteRTBuilder,
		"--with", "ai-edge-litert==" + managedLiteRTCoreVersion,
		"--with", "sentencepiece==" + managedSentencePieceVersion,
		def.Package,
	}
	if err := i.runCommand(ctx, uv, args, env); err != nil {
		return "", fmt.Errorf("uv tool install %s: %w", def.Package, err)
	}
	if err := i.validateLiteRT(ctx, target, true, liteRTInstallValidationTimeout); err != nil {
		return "", err
	}
	if err := i.writeGenerationComplete(def, target); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	committed, err = i.activateLiteRT(def, target)
	if err != nil && !committed {
		return "", err
	}
	if err != nil {
		diagnostic = fmt.Sprintf("runtime committed; selection directory sync failed: %v", i.sanitizeRuntimeError(err, i.runtimeRoot(def.Kind)))
		i.setDiagnostic(def.Key, diagnostic)
		_ = i.writeCleanupDiagnostic(def, diagnostic)
		return diagnostic, nil
	}
	if err := i.cleanupObsoleteLiteRT(def, target); err != nil {
		diagnostic = fmt.Sprintf("runtime committed; obsolete generation cleanup failed: %v", err)
		i.setDiagnostic(def.Key, diagnostic)
		_ = i.writeCleanupDiagnostic(def, diagnostic)
		return diagnostic, nil
	}
	i.clearCleanupDiagnostic(def)
	return "", nil
}

func (i *Installer) cleanupObsoleteLiteRT(def Definition, selected string) error {
	var paths []string
	entries, err := os.ReadDir(i.generationRoot(def))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			paths = append(paths, filepath.Join(i.generationRoot(def), entry.Name()))
		}
	}
	var cleanupErr error
	for _, path := range paths {
		if path == selected {
			continue
		}
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
			continue
		}
		if err := i.cleanupBackup(path); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("%s: %s", i.logicalRuntimePath(def, path), i.sanitizeRuntimeError(err, path)))
		}
	}
	return cleanupErr
}

func (i *Installer) validateLiteRT(ctx context.Context, target string, recordIntegrity bool, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	executable := filepath.Join(target, "bin", executableNameForOS("litert-lm", i.goos))
	var env []string
	if i.liteRTCacheDir != "" {
		env = []string{platform.LiteRTCacheEnv + "=" + i.liteRTCacheDir}
	}
	output, err := i.inspectCommand(ctx, executable, []string{"--version"}, env)
	if err != nil {
		return fmt.Errorf("validate litert-lm executable: %w", err)
	}
	fields := strings.Fields(output)
	if len(fields) == 0 || strings.Trim(fields[len(fields)-1], ",") != managedLiteRTVersion {
		return fmt.Errorf("litert-lm executable version is %q, want %s", strings.TrimSpace(output), managedLiteRTVersion)
	}

	python := liteRTPython(target, i.goos)
	const script = "import importlib.metadata as m; print('\\n'.join(n + '=' + m.version(n) for n in ('litert-lm-api','litert-lm-builder','ai-edge-litert','sentencepiece')))"
	output, err = i.inspectCommand(ctx, python, []string{"-c", script}, env)
	if err != nil {
		return fmt.Errorf("validate LiteRT-LM components: %w", err)
	}
	want := strings.Join([]string{
		"litert-lm-api=" + managedLiteRTVersion,
		"litert-lm-builder=" + managedLiteRTVersion,
		"ai-edge-litert=" + managedLiteRTCoreVersion,
		"sentencepiece=" + managedSentencePieceVersion,
	}, "\n")
	if strings.TrimSpace(strings.ReplaceAll(output, "\r\n", "\n")) != want {
		return fmt.Errorf("LiteRT-LM component versions are %q, want %q", strings.TrimSpace(output), want)
	}
	if recordIntegrity {
		return recordLiteRTIntegrity(target, i.liteRTCompatibility)
	}
	return validateLiteRTIntegrity(target, i.liteRTCompatibility)
}

// ManagedLiteRTPython returns the Python interpreter of the managed LiteRT-LM
// generation that owns executable, which is <generation>/bin/litert-lm.
func ManagedLiteRTPython(executable string, goos string) string {
	return liteRTPython(filepath.Dir(filepath.Dir(executable)), goos)
}

func liteRTPython(target string, goos string) string {
	if goos == "windows" {
		return filepath.Join(target, "tool", "litert-lm", "Scripts", "python.exe")
	}
	return filepath.Join(target, "tool", "litert-lm", "bin", "python")
}

func (i *Installer) validateInstalledLiteRT(ctx context.Context, target string) error {
	i.validationMu.Lock()
	defer i.validationMu.Unlock()
	fingerprint, err := i.liteRTValidationFingerprint(target)
	if err != nil {
		return err
	}
	if cached, ok := i.validationCache[target]; ok && cached.fingerprint == fingerprint {
		return cached.err
	}
	validationErr := i.validateLiteRT(ctx, target, false, liteRTStartupValidationTimeout)
	if err := ctx.Err(); err != nil {
		return err
	}
	currentFingerprint, err := i.liteRTValidationFingerprint(target)
	if err != nil {
		return errors.Join(validationErr, err)
	}
	if currentFingerprint == fingerprint {
		i.validationCache[target] = liteRTValidation{fingerprint: fingerprint, err: validationErr}
	}
	return validationErr
}

func (i *Installer) clearLiteRTValidation() {
	i.validationMu.Lock()
	clear(i.validationCache)
	i.validationMu.Unlock()
}

func (i *Installer) liteRTValidationFingerprint(target string) (string, error) {
	python := liteRTPython(target, i.goos)
	receiptPath := filepath.Join(target, liteRTCompatibilityMarker)
	paths := []string{
		filepath.Join(target, "bin", executableNameForOS("litert-lm", i.goos)),
		python,
		receiptPath,
	}
	if data, err := os.ReadFile(receiptPath); err == nil {
		var receipt liteRTCompatibilityReceipt
		if json.Unmarshal(data, &receipt) == nil && receipt.SchemaVersion == 3 {
			for _, module := range receipt.Modules {
				if validateCompatibilityPath(module.ModulePath) == nil {
					modulePath := filepath.Join(target, filepath.FromSlash(module.ModulePath))
					if ensureInside(target, modulePath) == nil {
						paths = append(paths, modulePath)
					}
				}
			}
		}
	}
	if strings.Contains(target, string(filepath.Separator)+liteRTGenerationRoot+string(filepath.Separator)) {
		paths = append(paths, filepath.Join(target, liteRTCompleteMarker))
	}
	var fingerprint strings.Builder
	for _, path := range paths {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(&fingerprint, "%s:missing\n", path)
			continue
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&fingerprint, "%s:%d:%d:%d\n", path, info.Size(), info.Mode(), info.ModTime().UnixNano())
	}
	return fingerprint.String(), nil
}

func executableNameForOS(name string, goos string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

func (i *Installer) installLlama(ctx context.Context, def Definition, report func(InstallProgress)) (string, error) {
	root := i.runtimeRoot(def.Kind)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(root, "."+def.Folder+".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	archives := append([]Archive{{URL: def.URL, SHA256: def.SHA256, Archive: def.Archive}}, def.Extras...)
	for _, archive := range archives {
		path, err := download(ctx, i.httpClient, tmp, archive, report)
		if err != nil {
			return "", err
		}
		destination := tmp
		if archive.Flatten {
			if destination, err = os.MkdirTemp(tmp, ".flatten-*"); err != nil {
				return "", err
			}
		}
		reportInstallPhase(report, "Extracting "+archiveName(archive))
		if err := extractArchive(ctx, path, archive.Archive, destination); err != nil {
			return "", err
		}
		if err := os.Remove(path); err != nil {
			return "", err
		}
		if archive.Flatten {
			reportInstallPhase(report, "Installing libraries from "+archiveName(archive))
			if err := flattenIntoServerDir(destination, tmp, i.goos); err != nil {
				return "", err
			}
		}
	}
	executable := findLlamaServerExecutable(tmp, i.goos)
	if executable == "" {
		return "", errors.New("llama.cpp archive has no llama-server executable")
	}
	if def.OpenVINORuntime {
		if err := i.installOpenVINORuntime(ctx, filepath.Dir(executable), archiveName(archives[0]), report); err != nil {
			return "", err
		}
	}
	reportInstallPhase(report, "Finalizing runtime installation")
	if err := os.WriteFile(filepath.Join(tmp, llamaReleaseMarker), []byte(managedLlamaRelease+"\n"), 0o644); err != nil {
		return "", err
	}

	target := i.targetFolder(def)
	if err := ensureInside(root, target); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return i.replaceRuntimeDir(root, target, tmp)
}

// flattenIntoServerDir moves the single top-level directory of an extracted
// companion archive next to llama-server, so its shared libraries resolve.
func flattenIntoServerDir(extracted, root, goos string) error {
	entries, err := os.ReadDir(extracted)
	if err != nil {
		return err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return fmt.Errorf("companion archive must contain one top-level directory, found %d entries", len(entries))
	}
	executable := findLlamaServerExecutable(root, goos)
	if executable == "" {
		return errors.New("llama.cpp archive has no llama-server executable for companion libraries")
	}
	source := filepath.Join(extracted, entries[0].Name())
	files, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := os.Rename(filepath.Join(source, file.Name()), filepath.Join(filepath.Dir(executable), file.Name())); err != nil {
			return err
		}
	}
	return os.RemoveAll(extracted)
}

func (i *Installer) installOpenVINORuntime(ctx context.Context, target string, llamaAsset string, report func(InstallProgress)) error {
	version := openVINOVersion(llamaAsset)
	if version == "" {
		return fmt.Errorf("cannot determine OpenVINO version from llama.cpp asset %q", llamaAsset)
	}
	reportInstallPhase(report, "Finding OpenVINO "+version)
	archive, err := i.openVINOArchive(ctx, version)
	if err != nil {
		return err
	}
	payload, err := os.MkdirTemp(target, ".openvino-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(payload)
	archivePath, err := download(ctx, i.httpClient, payload, archive, report)
	if err != nil {
		return err
	}
	reportInstallPhase(report, "Extracting "+archiveName(archive))
	if err := extractArchive(ctx, archivePath, archive.Archive, payload); err != nil {
		return err
	}
	reportInstallPhase(report, "Installing OpenVINO libraries")
	return copyTree(ctx, filepath.Join(payload, "openvino", "libs"), target)
}

func openVINOVersion(asset string) string {
	const marker = "openvino-"
	index := strings.Index(asset, marker)
	if index < 0 {
		return ""
	}
	version := asset[index+len(marker):]
	version, _, _ = strings.Cut(version, "-")
	return version
}

func (i *Installer) openVINOArchive(ctx context.Context, version string) (Archive, error) {
	url := strings.TrimRight(i.openVINOPackageURL, "/") + "/" + version + "/json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Archive{}, err
	}
	resp, err := i.httpClient.Do(req)
	if err != nil {
		return Archive{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Archive{}, fmt.Errorf("OpenVINO %s package: HTTP %d", version, resp.StatusCode)
	}
	var release struct {
		URLs []struct {
			Filename string `json:"filename"`
			URL      string `json:"url"`
			Digests  struct {
				SHA256 string `json:"sha256"`
			} `json:"digests"`
		} `json:"urls"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return Archive{}, fmt.Errorf("decode OpenVINO %s package: %w", version, err)
	}
	for _, file := range release.URLs {
		if strings.Contains(file.Filename, "win_amd64") && file.URL != "" && file.Digests.SHA256 != "" {
			return Archive{URL: file.URL, SHA256: "sha256:" + file.Digests.SHA256, Archive: "zip"}, nil
		}
	}
	return Archive{}, fmt.Errorf("OpenVINO %s has no Windows x64 wheel", version)
}

func copyTree(ctx context.Context, source string, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported OpenVINO runtime entry %q", path)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, cancelableReader{ctx, in})
		return errors.Join(copyErr, out.Close())
	})
}

func (i *Installer) replaceRuntimeDir(root string, target string, tmp string) (string, error) {
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		return "", os.Rename(tmp, target)
	} else if err != nil {
		return "", err
	}

	backup, err := os.MkdirTemp(root, "."+filepath.Base(target)+".old-*")
	if err != nil {
		return "", err
	}
	if err := os.Remove(backup); err != nil {
		return "", err
	}
	if err := os.Rename(target, backup); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		restoreErr := os.Rename(backup, target)
		return "", errors.Join(err, restoreErr)
	}
	if err := i.cleanupBackup(backup); err != nil {
		return fmt.Sprintf("runtime committed; obsolete backup %q cleanup failed: %v", backup, err), nil
	}
	return "", nil
}

func download(ctx context.Context, client *http.Client, dir string, archive Archive, report func(InstallProgress)) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archive.URL, nil)
	if err != nil {
		return "", err
	}
	name := path.Base(req.URL.Path)
	reportInstallPhase(report, "Downloading "+name)
	resp, err := client.Do(req)
	if err != nil {
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
		}
		return "", fmt.Errorf("download %s: %w", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download %s: HTTP %d", name, resp.StatusCode)
	}
	if resp.ContentLength > maxManagedArchiveBytes {
		return "", fmt.Errorf("download %s exceeds the %d-byte archive limit", name, maxManagedArchiveBytes)
	}

	out, err := os.CreateTemp(dir, "archive-*")
	if err != nil {
		return "", err
	}
	defer out.Close()
	hash := sha256.New()
	destination := io.MultiWriter(out, hash)
	if report != nil {
		destination = io.MultiWriter(destination, &archiveProgress{name: name, total: resp.ContentLength, report: report})
	}
	written, err := io.Copy(destination, io.LimitReader(resp.Body, maxManagedArchiveBytes+1))
	if err != nil {
		return "", err
	}
	if written > maxManagedArchiveBytes {
		return "", fmt.Errorf("download %s exceeds the %d-byte archive limit", name, maxManagedArchiveBytes)
	}
	reportInstallPhase(report, "Verifying "+name)
	got := hex.EncodeToString(hash.Sum(nil))
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(archive.SHA256)), "sha256:")
	if want == "" {
		return "", fmt.Errorf("missing sha256 for %s", name)
	}
	if got != want {
		return "", fmt.Errorf("checksum mismatch for %s", name)
	}
	return out.Name(), nil
}

func (i *Installer) candidate(ctx context.Context, def Definition, validatedLiteRT bool) (Candidate, error) {
	if err := ctx.Err(); err != nil {
		return Candidate{}, err
	}
	ctx = platform.WithCommandLogSource(ctx, "runtime:"+def.Key)
	missing := []string{}
	sourceURL := def.URL
	target := i.targetFolder(def)
	selected := i.selectedFolder(def.Kind) == def.Folder
	selectionDiagnostic := ""
	if def.Kind == KindLiteRT {
		var targetErr error
		target, selected, targetErr = i.liteRTCandidateTarget(def)
		if targetErr != nil {
			if !errors.Is(targetErr, errInvalidLiteRTGenerationReceipt) {
				return Candidate{}, targetErr
			}
			selectionDiagnostic = targetErr.Error()
		}
	}
	installed, present, diagnostic := false, selectionDiagnostic != "", selectionDiagnostic
	if selectionDiagnostic == "" {
		var err error
		installed, present, diagnostic, err = i.installationState(ctx, def, target, validatedLiteRT)
		if err != nil {
			return Candidate{}, err
		}
	}
	if diagnostic == "" {
		diagnostic = i.diagnostic(def.Key)
	}
	if diagnostic == "" {
		diagnostic = i.backupDiagnostic(def)
	}
	unavailableReason := def.UnavailableReason
	if unavailableReason == "" && def.Kind == KindLiteRT {
		if err := i.checkLiteRTLinux(ctx); err != nil {
			if ctx.Err() != nil {
				return Candidate{}, ctx.Err()
			}
			unavailableReason = err.Error()
		}
	}
	if installed {
		unavailableReason = ""
	} else if unavailableReason != "" {
		missing = append(missing, unavailableReason)
	}
	_, version, _ := strings.Cut(def.Package, "==")
	var releaseVersion string
	updateState := "current"
	if def.Kind == KindLlamaCPP {
		version = managedLlamaRelease
		releaseVersion = managedLlamaVersion
		if installed && !i.llamaReleaseCurrent(target) {
			updateState = "update-needed"
		}
	}
	if !installed && present {
		updateState = "update-needed"
	} else if !installed {
		updateState = "not-installed"
	}
	return Candidate{
		Key:                  def.Key,
		Kind:                 def.Kind,
		Backend:              def.Backend,
		Platform:             i.goos + "/" + i.goarch,
		Version:              version,
		ReleaseVersion:       releaseVersion,
		UpdateState:          updateState,
		Label:                def.Label,
		TargetFolder:         i.targetFolder(def),
		SourceURL:            sourceURL,
		SourcePackage:        def.Package,
		SHA256:               def.SHA256,
		Installed:            installed,
		Selected:             installed && selected,
		MissingPrerequisites: missing,
		UnavailableReason:    unavailableReason,
		Diagnostic:           diagnostic,
		runtimeFolder:        target,
	}, nil
}

func (i *Installer) diagnostic(key string) string {
	i.diagnosticMu.Lock()
	defer i.diagnosticMu.Unlock()
	return i.diagnostics[key]
}

func (i *Installer) setDiagnostic(key string, diagnostic string) {
	i.diagnosticMu.Lock()
	defer i.diagnosticMu.Unlock()
	if diagnostic == "" {
		delete(i.diagnostics, key)
		return
	}
	i.diagnostics[key] = diagnostic
}

func (i *Installer) backupDiagnostic(def Definition) string {
	if data, err := os.ReadFile(i.cleanupDiagnosticPath(def)); err == nil {
		return strings.TrimSpace(string(data))
	}
	entries, err := os.ReadDir(i.runtimeRoot(def.Kind))
	if err != nil {
		return ""
	}
	prefix := "." + def.Folder + ".old-"
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			return fmt.Sprintf("runtime committed; obsolete backup %q cleanup remains pending", entry.Name())
		}
	}
	return ""
}

func (i *Installer) installationState(ctx context.Context, def Definition, target string, validatedLiteRT bool) (bool, bool, string, error) {
	info, err := os.Stat(target)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, "", nil
	}
	if err != nil {
		return false, false, "", err
	}
	if !info.IsDir() {
		return false, true, "runtime target is not a directory", nil
	}
	if def.Kind == KindLiteRT {
		if !validatedLiteRT {
			if err := i.validateInstalledLiteRT(ctx, target); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return false, true, "", ctxErr
				}
				return false, true, err.Error(), nil
			}
		}
		return true, true, "", nil
	}
	if findLlamaServerExecutable(target, i.goos) == "" {
		return false, true, "llama-server executable is missing", nil
	}
	return true, true, "", nil
}

func (i *Installer) llamaReleaseCurrent(target string) bool {
	data, err := os.ReadFile(filepath.Join(target, llamaReleaseMarker))
	return err == nil && strings.TrimSpace(string(data)) == managedLlamaRelease
}

func (i *Installer) definition(key string) (Definition, error) {
	for _, def := range i.platformDefinitions() {
		if def.Key == key {
			return def, nil
		}
	}
	return Definition{}, fmt.Errorf("runtime candidate %q not found", key)
}

func (i *Installer) platformDefinitions() []Definition {
	defs := make([]Definition, 0, len(i.definitions))
	for _, def := range i.definitions {
		if def.PlatformOS == i.goos && def.PlatformArch == i.goarch {
			defs = append(defs, def)
		}
	}
	return defs
}

func (i *Installer) targetFolder(def Definition) string {
	return filepath.Join(i.runtimeRoot(def.Kind), def.Folder)
}

func (i *Installer) generationRoot(def Definition) string {
	return filepath.Join(i.runtimeRoot(def.Kind), liteRTGenerationRoot, def.Folder)
}

func (i *Installer) isGeneration(def Definition, target string) bool {
	relative, err := filepath.Rel(i.generationRoot(def), target)
	return err == nil && relative != "." && filepath.Dir(relative) == "." && !strings.HasPrefix(relative, "..")
}

func (i *Installer) selectedLiteRTTarget() (Definition, string, error) {
	data, err := os.ReadFile(i.selectedPath(KindLiteRT))
	if errors.Is(err, os.ErrNotExist) {
		return Definition{}, "", ErrNoSelectedLiteRT
	}
	if err != nil {
		return Definition{}, "", fmt.Errorf("read managed LiteRT selection: %w", err)
	}
	selection := liteRTSelection{}
	if json.Unmarshal(data, &selection) == nil {
		if selection.SchemaVersion != liteRTGenerationSchema || selection.Candidate == "" || selection.Generation == "" {
			return Definition{}, "", errors.New("managed LiteRT selection marker is invalid")
		}
		def, err := i.definitionByFolder(KindLiteRT, selection.Candidate)
		if err != nil {
			return Definition{}, "", err
		}
		target := filepath.Join(i.runtimeRoot(KindLiteRT), filepath.FromSlash(selection.Generation))
		if !i.isGeneration(def, target) {
			return Definition{}, "", errors.New("managed LiteRT selection escapes its generation root")
		}
		if err := i.validateGenerationComplete(def, target); err != nil {
			return def, target, fmt.Errorf("selected managed LiteRT generation is incomplete: %w", err)
		}
		return def, target, nil
	}
	legacy := strings.TrimSpace(string(data))
	if legacy == "" {
		return Definition{}, "", errors.New("managed LiteRT selection marker is empty")
	}
	def, definitionErr := i.definitionByFolder(KindLiteRT, legacy)
	if definitionErr == nil && def.PlatformOS == i.goos && def.PlatformArch == i.goarch {
		return Definition{}, "", errLegacyMutableLiteRTSelection
	}
	return Definition{}, "", errors.New("managed LiteRT selection marker is invalid")
}

func (i *Installer) logicalRuntimePath(def Definition, target string) string {
	if i.isGeneration(def, target) {
		return fmt.Sprintf("runtime %q generation %q", def.Key, filepath.Base(target))
	}
	return fmt.Sprintf("runtime %q legacy layout", def.Key)
}

func (i *Installer) sanitizeRuntimeError(err error, paths ...string) string {
	message := err.Error()
	for _, path := range paths {
		message = strings.ReplaceAll(message, path, "managed runtime")
	}
	message = strings.ReplaceAll(message, i.runtimeRoot(KindLiteRT), "managed runtime storage")
	message = strings.ReplaceAll(message, liteRTGenerationRoot, "generation storage")
	return message
}

func (i *Installer) liteRTCandidateTarget(def Definition) (string, bool, error) {
	selectedDef, selectedTarget, err := i.selectedLiteRTTarget()
	if err == nil && selectedDef.Folder == def.Folder {
		return selectedTarget, true, nil
	}
	if err != nil && !errors.Is(err, ErrNoSelectedLiteRT) && !errors.Is(err, errLegacyMutableLiteRTSelection) {
		if !errors.Is(err, errInvalidLiteRTGenerationReceipt) || selectedDef.Folder == def.Folder {
			return selectedTarget, false, err
		}
	}
	if target := i.latestCompleteGeneration(def); target != "" {
		return target, false, nil
	}
	return i.targetFolder(def), false, nil
}

func (i *Installer) latestCompleteGeneration(def Definition) string {
	entries, err := os.ReadDir(i.generationRoot(def))
	if err != nil {
		return ""
	}
	type generation struct {
		path     string
		modified time.Time
	}
	generations := make([]generation, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		target := filepath.Join(i.generationRoot(def), entry.Name())
		marker, err := os.Stat(filepath.Join(target, liteRTCompleteMarker))
		if err == nil && marker.Mode().IsRegular() && i.validateGenerationComplete(def, target) == nil {
			generations = append(generations, generation{path: target, modified: marker.ModTime()})
		}
	}
	sort.Slice(generations, func(left, right int) bool {
		return generations[left].modified.After(generations[right].modified)
	})
	if len(generations) == 0 {
		return ""
	}
	return generations[0].path
}

func (i *Installer) definitionByFolder(kind Kind, folder string) (Definition, error) {
	for _, def := range i.platformDefinitions() {
		if def.Kind == kind && def.Folder == folder {
			return def, nil
		}
	}
	return Definition{}, fmt.Errorf("selected managed runtime %q is not a platform candidate", folder)
}

func (i *Installer) writeGenerationComplete(def Definition, target string) error {
	if !i.isGeneration(def, target) {
		return fmt.Errorf("LiteRT generation %q is outside its generation root", target)
	}
	data, err := json.Marshal(liteRTGenerationReceipt{liteRTGenerationSchema, def.Folder, managedLiteRTVersion})
	if err != nil {
		return err
	}
	return atomicReplaceFile(filepath.Join(target, liteRTCompleteMarker), append(data, '\n'), 0o600)
}

func (i *Installer) validateGenerationComplete(def Definition, target string) error {
	data, err := os.ReadFile(filepath.Join(target, liteRTCompleteMarker))
	if err != nil {
		return err
	}
	var receipt liteRTGenerationReceipt
	if json.Unmarshal(data, &receipt) != nil || receipt != (liteRTGenerationReceipt{
		SchemaVersion: liteRTGenerationSchema,
		Candidate:     def.Folder,
		Version:       managedLiteRTVersion,
	}) {
		return errInvalidLiteRTGenerationReceipt
	}
	return nil
}

func (i *Installer) cleanupDiagnosticPath(def Definition) string {
	return filepath.Join(i.generationRoot(def), liteRTCleanupDiagnostic)
}

func (i *Installer) writeCleanupDiagnostic(def Definition, diagnostic string) error {
	if err := os.MkdirAll(i.generationRoot(def), 0o755); err != nil {
		return err
	}
	return atomicReplaceFile(i.cleanupDiagnosticPath(def), []byte(diagnostic+"\n"), 0o600)
}

func (i *Installer) clearCleanupDiagnostic(def Definition) {
	_ = os.Remove(i.cleanupDiagnosticPath(def))
}

func (i *Installer) runtimeRoot(kind Kind) string {
	switch kind {
	case KindLiteRT:
		return filepath.Join(i.root, "litert-runtimes")
	default:
		return filepath.Join(i.root, "llama-runtimes")
	}
}

func (i *Installer) selectedPath(kind Kind) string {
	return filepath.Join(i.runtimeRoot(kind), ".selected")
}

func (i *Installer) selectedFolder(kind Kind) string {
	data, err := os.ReadFile(i.selectedPath(kind))
	if err != nil {
		return ""
	}
	if kind == KindLiteRT {
		var selection liteRTSelection
		if json.Unmarshal(data, &selection) == nil && selection.SchemaVersion == liteRTGenerationSchema {
			return selection.Candidate
		}
	}
	return strings.TrimSpace(string(data))
}

func (i *Installer) activateLiteRT(def Definition, target string) (bool, error) {
	if !i.isGeneration(def, target) {
		return false, errors.New("managed LiteRT activation requires an immutable generation")
	}
	if err := i.writeSelected(def, target); err != nil {
		return false, err
	}
	return true, i.syncDirectory(i.runtimeRoot(def.Kind))
}

func (i *Installer) writeSelected(def Definition, target string) error {
	root := i.runtimeRoot(def.Kind)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(root, ".selected.tmp-*")
	if err != nil {
		return err
	}
	selection := []byte(def.Folder + "\n")
	if def.Kind == KindLiteRT && i.isGeneration(def, target) {
		relative, err := filepath.Rel(root, target)
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return err
		}
		selection, err = json.Marshal(liteRTSelection{
			SchemaVersion: liteRTGenerationSchema,
			Candidate:     def.Folder,
			Generation:    filepath.ToSlash(relative),
		})
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return err
		}
		selection = append(selection, '\n')
	}
	_, writeErr := tmp.Write(selection)
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		os.Remove(tmp.Name())
		return errors.Join(writeErr, syncErr, closeErr)
	}
	if err := os.Rename(tmp.Name(), i.selectedPath(def.Kind)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func defaultRunCommand(ctx context.Context, path string, args []string, env []string) error {
	cmd := platform.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), env...)
	output, err := platform.CombinedOutput(ctx, cmd)
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func defaultInspectCommand(ctx context.Context, path string, args []string, env []string) (string, error) {
	cmd := platform.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), env...)
	output, err := platform.CombinedOutput(ctx, cmd)
	if err != nil {
		return string(output), fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}

func defaultSyncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func extractArchive(ctx context.Context, path string, kind string, target string) error {
	budget := maxManagedExtractedBytes
	switch kind {
	case "tar.gz":
		return extractTarGz(ctx, path, target, &budget)
	case "zip":
		return extractZip(ctx, path, target, &budget)
	default:
		return fmt.Errorf("unsupported archive %q", kind)
	}
}

func extractTarGz(ctx context.Context, path string, target string, budget *int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(cancelableReader{ctx, gz})
	entries := 0
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		entries++
		if entries > maxManagedArchiveEntries {
			return errArchiveEntryLimit
		}
		if err := extractTarEntryBudget(target, header, tr, budget); err != nil {
			return err
		}
	}
}

func extractTarEntry(target string, header *tar.Header, r io.Reader) error {
	budget := maxManagedExtractedBytes
	return extractTarEntryBudget(target, header, r, &budget)
}

func extractTarEntryBudget(target string, header *tar.Header, r io.Reader, budget *int64) error {
	path, err := safeArchivePath(target, header.Name)
	if err != nil {
		return err
	}
	if err := rejectSymlinkParent(target, path); err != nil {
		return err
	}
	if err := rejectSymlinkEntry(path, header.Name); err != nil {
		return err
	}
	switch header.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(path, os.FileMode(header.Mode)&0o777)
	case tar.TypeReg:
		if header.Size > *budget {
			return errArchiveExtractionLimit
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(header.Mode)&0o777)
		if err != nil {
			return err
		}
		copyErr := copyArchiveEntry(file, r, budget, header.Size)
		closeErr := file.Close()
		return errors.Join(copyErr, closeErr)
	case tar.TypeSymlink:
		linkTarget := filepath.FromSlash(header.Linkname)
		if filepath.IsAbs(linkTarget) {
			return fmt.Errorf("unsafe archive symlink %q", header.Linkname)
		}
		if err := ensureInside(target, filepath.Join(filepath.Dir(path), linkTarget)); err != nil {
			return fmt.Errorf("unsafe archive symlink %q: %w", header.Linkname, err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.Symlink(linkTarget, path)
	default:
		return nil
	}
}

var (
	errArchiveExtractionLimit = fmt.Errorf("archive expands beyond the %d-byte extraction limit", maxManagedExtractedBytes)
	errArchiveEntryLimit      = fmt.Errorf("archive contains more than %d entries", maxManagedArchiveEntries)
)

// copyArchiveEntry copies one archive entry and charges the shared
// decompressed-size budget. The declared size is checked before any bytes are
// written, and the copy is bounded in case the entry underreports it.
func copyArchiveEntry(dst io.Writer, src io.Reader, budget *int64, size int64) error {
	if size > *budget {
		return errArchiveExtractionLimit
	}
	written, err := io.Copy(dst, io.LimitReader(src, *budget+1))
	if err != nil {
		return err
	}
	if written > *budget {
		return errArchiveExtractionLimit
	}
	*budget -= written
	return nil
}

func rejectSymlinkParent(root string, target string) error {
	relative, err := filepath.Rel(root, filepath.Dir(target))
	if err != nil {
		return err
	}
	current := root
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe archive path through symlink %q", current)
		}
	}
	return nil
}

func rejectSymlinkEntry(path string, name string) error {
	info, err := os.Lstat(path)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe archive path through symlink %q", name)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func extractZip(ctx context.Context, path string, target string, budget *int64) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer reader.Close()
	if len(reader.File) > maxManagedArchiveEntries {
		return errArchiveEntryLimit
	}
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		path, err := safeArchivePath(target, entry.Name)
		if err != nil {
			return err
		}
		if err := rejectSymlinkParent(target, path); err != nil {
			return err
		}
		if err := rejectSymlinkEntry(path, entry.Name); err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, entry.Mode()&0o777); err != nil {
				return err
			}
			continue
		}
		if entry.UncompressedSize64 > uint64(*budget) {
			return errArchiveExtractionLimit
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		in, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, entry.Mode()&0o777)
		if err != nil {
			in.Close()
			return err
		}
		copyErr := copyArchiveEntry(out, cancelableReader{ctx, in}, budget, int64(entry.UncompressedSize64))
		closeErr := errors.Join(in.Close(), out.Close())
		if copyErr != nil || closeErr != nil {
			return errors.Join(copyErr, closeErr)
		}
	}
	return nil
}

func safeArchivePath(root string, name string) (string, error) {
	if filepath.IsAbs(name) || strings.Contains(name, "..") || strings.ContainsAny(name, ":\\") || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := ensureInside(root, path); err != nil {
		return "", err
	}
	return path, nil
}

func ensureInside(root string, path string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return err
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == ".." {
		return fmt.Errorf("path %q escapes %q", path, root)
	}
	return nil
}

func defaultDefinitions() []Definition {
	return []Definition{
		{
			Key: "litert-macos-arm64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM macOS Apple Silicon",
			Folder: "litert-macos-arm64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/" + managedLiteRTVersion + "/",
			PlatformOS: "darwin", PlatformArch: "arm64",
		},
		{
			Key: "litert-linux-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Linux x64",
			Folder: "litert-linux-x64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/" + managedLiteRTVersion + "/",
			PlatformOS: "linux", PlatformArch: "amd64",
		},
		{
			Key: "litert-linux-arm64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Linux arm64",
			Folder: "litert-linux-arm64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/" + managedLiteRTVersion + "/",
			PlatformOS: "linux", PlatformArch: "arm64",
		},
		{
			Key: "litert-win-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Windows x64",
			Folder: "litert-win-x64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/" + managedLiteRTVersion + "/",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Label: "llama.cpp macOS Apple Silicon",
			Folder: "llama-macos-arm64", Archive: "tar.gz", PlatformOS: "darwin", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-macos-arm64.tar.gz",
			SHA256: "70311c4751ed3221e63f47769327dd088d7400f76dcfb81c66ec843db165814d",
		},
		{
			Key: "macos-x64", Kind: KindLlamaCPP, Backend: "metal", Label: "llama.cpp macOS Intel",
			Folder: "llama-macos-x64", Archive: "tar.gz", PlatformOS: "darwin", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-macos-x64.tar.gz",
			SHA256: "0368e3dbdae70065a928c130aa235efc84090bb7817c3267998f00df4e6ed862",
		},
		{
			Key: "win-cpu-x64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Windows x64 CPU",
			Folder: "llama-win-cpu-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-cpu-x64.zip",
			SHA256: "44b70b20f3374eec3d16a002beceefef33cc3565678caeb3eea5f6cacba61836",
		},
		{
			Key: "win-cpu-arm64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Windows arm64 CPU",
			Folder: "llama-win-cpu-arm64", Archive: "zip", PlatformOS: "windows", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-cpu-arm64.zip",
			SHA256: "0ba8524390eee562ce196a5a901ea26cc4af1ea539b932fef0e91f4a5f7c8b3c",
		},
		{
			Key: "win-cuda13-x64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Windows x64 CUDA 13.5",
			Folder: "llama-win-cuda-13.5-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-cuda-13.5-x64.zip",
			SHA256: "28ebbb62c43039b54e3e0b6da9c2cf869c5747ddb5731070684a2c5ec106638f",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/cudart-llama-bin-win-cuda-13.5-x64.zip",
				SHA256: "c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba", Archive: "zip",
			}},
		},
		{
			Key: "win-cuda13-arm64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Windows arm64 CUDA 13.5",
			Folder: "llama-win-cuda-13.5-arm64", Archive: "zip", PlatformOS: "windows", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-cuda-13.5-arm64.zip",
			SHA256: "54633894c149f45ea051271f117aca9fa960b3e004b618c521570fc9ff0148f3",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/cudart-llama-bin-win-cuda-13.5-arm64.zip",
				SHA256: "f89e7b2457f627d052dd99f42205ddfd01964454809754cdc649cffc74320dca", Archive: "zip",
			}},
		},
		{
			Key: "win-cuda12-x64", Kind: KindLlamaCPP, Backend: "cuda12", Label: "llama.cpp Windows x64 CUDA 12.4",
			Folder: "llama-win-cuda-12.4-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-cuda-12.4-x64.zip",
			SHA256: "7c2f8e99f7ffe244e5cba92e6c2b65f1d04fbabe8d4eb304d3fa200778ccf8f3",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/cudart-llama-bin-win-cuda-12.4-x64.zip",
				SHA256: "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", Archive: "zip",
			}},
		},
		{
			Key: "win-vulkan-x64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Windows x64 Vulkan",
			Folder: "llama-win-vulkan-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-vulkan-x64.zip",
			SHA256: "d29a16265d26ef7598209caaf1a544cbfa6abe2858c24b0ce4ae6bff87a76f22",
		},
		{
			Key: "win-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "llama.cpp Windows x64 OpenVINO",
			Folder: "llama-win-openvino-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64", OpenVINORuntime: true,
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-openvino-2026.4.1-x64.zip",
			SHA256: "c0329d18109909403690d0e15b930399be05259980176ac6ef7ce69c00849a59",
		},
		{
			Key: "win-sycl-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Windows x64 SYCL",
			Folder: "llama-win-sycl-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-sycl-x64.zip",
			SHA256: "a11aac0560df0dc88f4d11d12b4e0da3405e14a3d25bb81e88eecb2e99281631",
		},
		{
			Key: "win-rocm-x64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Windows x64 ROCm 10.0",
			Folder: "llama-win-rocm-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-rocm-10.0-x64.zip",
			SHA256: "3c8ed914882c0d1be62ea8174772d61e18deddfc5c316e069e6a05ecd8a9d0f0",
		},
		{
			Key: "win-opencl-adreno-arm64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Windows arm64 OpenCL Adreno",
			Folder: "llama-win-opencl-adreno-arm64", Archive: "zip", PlatformOS: "windows", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-win-opencl-adreno-arm64.zip",
			SHA256: "af7a4cb04682c5cb9991bb7974eb68fad78dea4ae97447bbf01048963f8568c6",
		},
		{
			Key: "linux-cpu-x64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Linux x64 CPU",
			Folder: "llama-linux-cpu-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-x64.tar.gz",
			SHA256: "ab5837cca2317cfb7ecb5f85b550934e7355cd9df74cdde6e106581457034dbb",
		},
		{
			Key: "linux-cpu-arm64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Linux arm64 CPU",
			Folder: "llama-linux-cpu-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-arm64.tar.gz",
			SHA256: "068e15b27cfaf2733855c313baad26fbce84952cbb770500e806073c41aa4214",
		},
		{
			Key: "linux-vulkan-x64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Linux x64 Vulkan",
			Folder: "llama-linux-vulkan-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-vulkan-x64.tar.gz",
			SHA256: "75b7044df1232bd5bc78ffc753f14a5a44d9f3b5c67228b6103705c57084d02d",
		},
		{
			Key: "linux-vulkan-arm64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Linux arm64 Vulkan",
			Folder: "llama-linux-vulkan-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-vulkan-arm64.tar.gz",
			SHA256: "e5023727501802ee7692396cf2a018790bb2f0acf989d8c8964bb44ea2b25c7b",
		},
		{
			Key: "linux-cuda13-x64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Linux x64 CUDA 13.5",
			Folder: "llama-linux-cuda-13.5-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-cuda-13.5-x64.tar.gz",
			SHA256: "15ffe2e6ab20d9383d22ce96e1376a05966b343c3b23e8b4294a602318b5274f",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/cudart-llama-b12774-bin-ubuntu-cuda-13.5-x64.tar.gz",
				SHA256: "bf83f2f5c3a0885fd99b3910cf69997d62976fd6b81b9a8e1230d6f698306bf5", Archive: "tar.gz", Flatten: true,
			}},
		},
		{
			Key: "linux-cuda13-arm64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Linux arm64 CUDA 13.5",
			Folder: "llama-linux-cuda-13.5-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-cuda-13.5-arm64.tar.gz",
			SHA256: "3f654b5d2043a6706af30a506fe732dd8a13e01dcb006a0ba54bf767df7fcca9",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/cudart-llama-b12774-bin-ubuntu-cuda-13.5-arm64.tar.gz",
				SHA256: "1037bcd9fafa31d1d348cba306af4150da2fdb642fe2535c776a1e89bfac744e", Archive: "tar.gz", Flatten: true,
			}},
		},
		{
			Key: "linux-cuda12-x64", Kind: KindLlamaCPP, Backend: "cuda12", Label: "llama.cpp Linux x64 CUDA 12.8",
			Folder: "llama-linux-cuda-12.8-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-cuda-12.8-x64.tar.gz",
			SHA256: "0b21de91989e04e7cca05a320b1c075046ce427b59256ba51038df61e52bd5fe",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/cudart-llama-b12774-bin-ubuntu-cuda-12.8-x64.tar.gz",
				SHA256: "b8fd3ce0bf1a3f437bcd2b2df81e635828d58f3c9f0606faddbe813d56589590", Archive: "tar.gz", Flatten: true,
			}},
		},
		{
			Key: "linux-rocm-x64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Linux x64 ROCm 10.0",
			Folder: "llama-linux-rocm-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-rocm-10.0-x64.tar.gz",
			SHA256: "3d77aaa712a3253b0fc4c892bc1a1430d90dc7a103c11c7cb80c2a20cee9921d",
		},
		{
			Key: "linux-sycl-fp16-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Linux x64 SYCL FP16",
			Folder: "llama-linux-sycl-fp16-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-sycl-fp16-x64.tar.gz",
			SHA256: "fe42de4d9359a6f3270f9e09668ee3c51ac47c20f89a9af355b9d0daae9f8478",
		},
		{
			Key: "linux-sycl-fp32-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Linux x64 SYCL FP32",
			Folder: "llama-linux-sycl-fp32-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-sycl-fp32-x64.tar.gz",
			SHA256: "02d58790bf8ba0cda1c09e0cced8f8826f1f98339b2aa32b75f35bab1e39a208",
		},
		{
			Key: "linux-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "llama.cpp Linux x64 OpenVINO",
			Folder: "llama-linux-openvino-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-ubuntu-openvino-2026.4.1-x64.tar.gz",
			SHA256: "c805e6978981d08e22e06ac290e56cd12e43f70cb7f8e433897d64828bba618e",
		},
		{
			Key: "linux-snapdragon-arm64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Linux arm64 Snapdragon",
			Folder: "llama-linux-snapdragon-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b12774/llama-b12774-bin-linux-arm64-snapdragon.tar.gz",
			SHA256: "6c3cdb3003fba448dc1e45a506a36af71dc217420233c61e3fb60b3867b5fb0d",
		},
	}
}
