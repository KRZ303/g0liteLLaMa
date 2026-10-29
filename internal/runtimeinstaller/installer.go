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
	ErrNoSelectedLiteRT             = errors.New("no managed LiteRT runtime is selected")
	errLegacyMutableLiteRTSelection = errors.New("legacy mutable managed LiteRT selection is unsupported; reinstall or select an immutable generation")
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
	UpdateState          string   `json:"updateState"`
	Label                string   `json:"label"`
	TargetFolder         string   `json:"targetFolder"`
	SourceURL            string   `json:"sourceUrl,omitempty"`
	SourcePackage        string   `json:"sourcePackage,omitempty"`
	SHA256               string   `json:"sha256,omitempty"`
	Installed            bool     `json:"installed"`
	Selected             bool     `json:"selected"`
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
	validationCache     map[string]string
	// mutationMu serializes installs, selections, and deletions. operationMu
	// guards short state transitions so read paths can run during installs.
	mutationMu  sync.Mutex
	operationMu sync.RWMutex
}

const (
	defaultOpenVINOPackageURL = "https://pypi.org/pypi/openvino"
	managedLlamaRelease       = "b11669"
	llamaReleaseMarker        = ".g0litellama-llama-release"
	managedLiteRTVersion      = "0.18.1"
	managedLiteRTCommit       = "bda624851d74be34d4e1f7fac1fc4155939539c7"
	managedLiteRTPackage      = "litert-lm==" + managedLiteRTVersion
	managedLiteRTAPIPackage   = "litert-lm-api==" + managedLiteRTVersion
	managedLiteRTBuilder      = "litert-lm-builder==" + managedLiteRTVersion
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
	var found string
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || found != "" || entry.IsDir() {
			return nil
		}
		if strings.EqualFold(entry.Name(), "llama-server") || strings.EqualFold(entry.Name(), "llama-server.exe") {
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
		validationCache:     make(map[string]string),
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
	i.mutationMu.Lock()
	defer i.mutationMu.Unlock()
	def, err := i.definition(key)
	if err != nil {
		return Candidate{}, err
	}
	var diagnostic string
	committed := false
	switch def.Kind {
	case KindLiteRT:
		diagnostic, err = i.installLiteRT(ctx, def)
		if err != nil {
			return Candidate{}, err
		}
	case KindLlamaCPP:
		diagnostic, err = i.installLlama(ctx, def)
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
	uv, err := i.lookupPath("uv")
	if err != nil {
		return "", fmt.Errorf("missing prerequisite uv: %w", err)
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
	args := []string{
		"tool", "install", "--force",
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
	output, err := i.inspectCommand(ctx, executable, []string{"--version"}, nil)
	if err != nil {
		return fmt.Errorf("validate litert-lm executable: %w", err)
	}
	fields := strings.Fields(output)
	if len(fields) == 0 || strings.Trim(fields[len(fields)-1], ",") != managedLiteRTVersion {
		return fmt.Errorf("litert-lm executable version is %q, want %s", strings.TrimSpace(output), managedLiteRTVersion)
	}

	python := liteRTPython(target, i.goos)
	const script = "import importlib.metadata as m; print('\\n'.join(n + '=' + m.version(n) for n in ('litert-lm-api','litert-lm-builder','ai-edge-litert','sentencepiece')))"
	output, err = i.inspectCommand(ctx, python, []string{"-c", script}, nil)
	if err != nil {
		return fmt.Errorf("validate LiteRT-LM components: %w", err)
	}
	want := strings.Join([]string{
		"litert-lm-api=" + managedLiteRTVersion,
		"litert-lm-builder=" + managedLiteRTVersion,
		"ai-edge-litert=" + managedLiteRTCoreVersion,
		"sentencepiece=" + managedSentencePieceVersion,
	}, "\n")
	if strings.TrimSpace(output) != want {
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
	fingerprint, err := i.liteRTValidationFingerprint(target)
	if err != nil {
		return err
	}
	i.validationMu.Lock()
	defer i.validationMu.Unlock()
	if i.validationCache[target] == fingerprint {
		return nil
	}
	if err := i.validateLiteRT(ctx, target, false, liteRTStartupValidationTimeout); err != nil {
		return err
	}
	fingerprint, err = i.liteRTValidationFingerprint(target)
	if err != nil {
		return err
	}
	i.validationCache[target] = fingerprint
	return nil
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

func (i *Installer) installLlama(ctx context.Context, def Definition) (string, error) {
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
		path, err := i.download(ctx, tmp, archive)
		if err != nil {
			return "", err
		}
		destination := tmp
		if archive.Flatten {
			if destination, err = os.MkdirTemp(tmp, ".flatten-*"); err != nil {
				return "", err
			}
		}
		if err := extractArchive(path, archive.Archive, destination); err != nil {
			return "", err
		}
		if err := os.Remove(path); err != nil {
			return "", err
		}
		if archive.Flatten {
			if err := flattenIntoServerDir(destination, tmp); err != nil {
				return "", err
			}
		}
	}
	if def.OpenVINORuntime {
		executable := FindLlamaServerExecutable(tmp)
		if executable == "" {
			return "", fmt.Errorf("OpenVINO llama.cpp archive has no llama-server executable")
		}
		if err := i.installOpenVINORuntime(ctx, filepath.Dir(executable), path.Base(def.URL)); err != nil {
			return "", err
		}
	}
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
func flattenIntoServerDir(extracted string, root string) error {
	entries, err := os.ReadDir(extracted)
	if err != nil {
		return err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return fmt.Errorf("companion archive must contain one top-level directory, found %d entries", len(entries))
	}
	executable := FindLlamaServerExecutable(root)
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

func (i *Installer) installOpenVINORuntime(ctx context.Context, target string, llamaAsset string) error {
	version := openVINOVersion(llamaAsset)
	if version == "" {
		return fmt.Errorf("cannot determine OpenVINO version from llama.cpp asset %q", llamaAsset)
	}
	archive, err := i.openVINOArchive(ctx, version)
	if err != nil {
		return err
	}
	payload, err := os.MkdirTemp(target, ".openvino-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(payload)
	archivePath, err := i.download(ctx, payload, archive)
	if err != nil {
		return err
	}
	if err := extractArchive(archivePath, archive.Archive, payload); err != nil {
		return err
	}
	return copyTree(filepath.Join(payload, "openvino", "libs"), target)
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

func copyTree(source string, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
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
		_, copyErr := io.Copy(out, in)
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

func (i *Installer) download(ctx context.Context, dir string, archive Archive) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archive.URL, nil)
	if err != nil {
		return "", err
	}
	resp, err := i.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download %s: HTTP %d", archive.URL, resp.StatusCode)
	}
	if resp.ContentLength > maxManagedArchiveBytes {
		return "", fmt.Errorf("download %s exceeds the %d-byte archive limit", archive.URL, maxManagedArchiveBytes)
	}

	out, err := os.CreateTemp(dir, "archive-*")
	if err != nil {
		return "", err
	}
	defer out.Close()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(resp.Body, maxManagedArchiveBytes+1))
	if err != nil {
		return "", err
	}
	if written > maxManagedArchiveBytes {
		return "", fmt.Errorf("download %s exceeds the %d-byte archive limit", archive.URL, maxManagedArchiveBytes)
	}
	got := hex.EncodeToString(hash.Sum(nil))
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(archive.SHA256)), "sha256:")
	if want == "" {
		return "", fmt.Errorf("missing sha256 for %s", archive.URL)
	}
	if got != want {
		return "", fmt.Errorf("checksum mismatch for %s: got sha256:%s want sha256:%s", archive.URL, got, want)
	}
	return out.Name(), nil
}

func (i *Installer) candidate(ctx context.Context, def Definition, validatedLiteRT bool) (Candidate, error) {
	missing := []string{}
	if def.Kind == KindLiteRT {
		if _, err := i.lookupPath("uv"); err != nil {
			missing = append(missing, "uv")
		}
	}
	sourceURL := def.URL
	target := i.targetFolder(def)
	selected := i.selectedFolder(def.Kind) == def.Folder
	if def.Kind == KindLiteRT {
		var targetErr error
		target, selected, targetErr = i.liteRTCandidateTarget(def)
		if targetErr != nil {
			return Candidate{}, targetErr
		}
	}
	installed, present, diagnostic, err := i.installationState(ctx, def, target, validatedLiteRT)
	if err != nil {
		return Candidate{}, err
	}
	if diagnostic == "" {
		diagnostic = i.diagnostic(def.Key)
	}
	if diagnostic == "" {
		diagnostic = i.backupDiagnostic(def)
	}
	unavailableReason := def.UnavailableReason
	if installed {
		unavailableReason = ""
	} else if unavailableReason != "" {
		missing = append(missing, unavailableReason)
	}
	_, version, _ := strings.Cut(def.Package, "==")
	updateState := "current"
	if def.Kind == KindLlamaCPP {
		version = managedLlamaRelease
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
			return Definition{}, "", fmt.Errorf("selected managed LiteRT generation is incomplete: %w", err)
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
		return "", false, err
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
		return errors.New("generation completion receipt is invalid")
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
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func defaultInspectCommand(ctx context.Context, path string, args []string, env []string) (string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.CombinedOutput()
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

func extractArchive(path string, kind string, target string) error {
	budget := maxManagedExtractedBytes
	switch kind {
	case "tar.gz":
		return extractTarGz(path, target, &budget)
	case "zip":
		return extractZip(path, target, &budget)
	default:
		return fmt.Errorf("unsupported archive %q", kind)
	}
}

func extractTarGz(path string, target string, budget *int64) error {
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
	tr := tar.NewReader(gz)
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

func extractZip(path string, target string, budget *int64) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer reader.Close()
	if len(reader.File) > maxManagedArchiveEntries {
		return errArchiveEntryLimit
	}
	for _, entry := range reader.File {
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
		copyErr := copyArchiveEntry(out, in, budget, int64(entry.UncompressedSize64))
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
			Folder: "litert-macos-arm64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.18.1/",
			PlatformOS: "darwin", PlatformArch: "arm64",
		},
		{
			Key: "litert-linux-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Linux x64",
			Folder: "litert-linux-x64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.18.1/",
			PlatformOS: "linux", PlatformArch: "amd64",
		},
		{
			Key: "litert-linux-arm64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Linux arm64",
			Folder: "litert-linux-arm64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.18.1/",
			PlatformOS: "linux", PlatformArch: "arm64",
		},
		{
			Key: "litert-win-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Windows x64",
			Folder: "litert-win-x64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.18.1/",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Label: "llama.cpp macOS Apple Silicon",
			Folder: "llama-macos-arm64", Archive: "tar.gz", PlatformOS: "darwin", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-macos-arm64.tar.gz",
			SHA256: "dbed55493d72bc1ba2babc8770d669c2289b5bc4ee9fb2a4dfc158d45b7d13fd",
		},
		{
			Key: "macos-x64", Kind: KindLlamaCPP, Backend: "metal", Label: "llama.cpp macOS Intel",
			Folder: "llama-macos-x64", Archive: "tar.gz", PlatformOS: "darwin", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-macos-x64.tar.gz",
			SHA256: "cab28238d78158109b48deb27b05d50e0dcef56275d2e76da9ca8281526c7532",
		},
		{
			Key: "win-cpu-x64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Windows x64 CPU",
			Folder: "llama-win-cpu-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-cpu-x64.zip",
			SHA256: "37b3efcf962847ca869745fd4ccf7f5e7e8dacfeff9fa3523b4ca8cdc66d632b",
		},
		{
			Key: "win-cpu-arm64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Windows arm64 CPU",
			Folder: "llama-win-cpu-arm64", Archive: "zip", PlatformOS: "windows", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-cpu-arm64.zip",
			SHA256: "9cff39ffed17edcd03a7d876073f74d7b48cd43a1e5eafdd59ee094185ad871b",
		},
		{
			Key: "win-cuda13-x64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Windows x64 CUDA 13.4",
			Folder: "llama-win-cuda-13.4-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-cuda-13.4-x64.zip",
			SHA256: "3b92d5c064f5032e603e531d3ec8961f3bd6613e5dfad047399a92dec8e95dbc",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/cudart-llama-bin-win-cuda-13.4-x64.zip",
				SHA256: "738f8c251ac22b70c3ae6f83a10cf222725df0395246a2cf58f32bdb85fbe668", Archive: "zip",
			}},
		},
		{
			Key: "win-cuda13-arm64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Windows arm64 CUDA 13.4",
			Folder: "llama-win-cuda-13.4-arm64", Archive: "zip", PlatformOS: "windows", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-cuda-13.4-arm64.zip",
			SHA256: "6759d52197bef2955807c53778dc045110ac4e8677c4f113edad9fe5f8e9e97f",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/cudart-llama-bin-win-cuda-13.4-arm64.zip",
				SHA256: "642dcde8805b3e3165ca710a5443b3b4044b27d96bd3ee3132473988c9bcb774", Archive: "zip",
			}},
		},
		{
			Key: "win-cuda12-x64", Kind: KindLlamaCPP, Backend: "cuda12", Label: "llama.cpp Windows x64 CUDA 12.4",
			Folder: "llama-win-cuda-12.4-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-cuda-12.4-x64.zip",
			SHA256: "c2da1f73ed176ae093ac5aceb978a7b167a16113f6d74c6789eeaee2135cb8dc",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/cudart-llama-bin-win-cuda-12.4-x64.zip",
				SHA256: "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", Archive: "zip",
			}},
		},
		{
			Key: "win-vulkan-x64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Windows x64 Vulkan",
			Folder: "llama-win-vulkan-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-vulkan-x64.zip",
			SHA256: "2c07574e7bde71321cb785282b20cc821e951132149eeceeea32ddebdbf0598e",
		},
		{
			Key: "win-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "llama.cpp Windows x64 OpenVINO",
			Folder: "llama-win-openvino-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64", OpenVINORuntime: true,
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-openvino-2026.4.1-x64.zip",
			SHA256: "0d15abbc63ea3810144dca7f77a6791d67800a55aaf4d724f514c62eec039a49",
		},
		{
			Key: "win-sycl-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Windows x64 SYCL",
			Folder: "llama-win-sycl-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-sycl-x64.zip",
			SHA256: "a6fa46b20c5161ad71e5b8ec4a52f2dcf713573ce25cefde86aeff4ff0e56cf1",
		},
		{
			Key: "win-rocm-x64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Windows x64 ROCm 10.0",
			Folder: "llama-win-rocm-x64", Archive: "zip", PlatformOS: "windows", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-rocm-10.0-x64.zip",
			SHA256: "940aa2c42450500f73ddbbcf40c5101ce44062d8a9775e9cffc23804433f17ca",
		},
		{
			Key: "win-opencl-adreno-arm64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Windows arm64 OpenCL Adreno",
			Folder: "llama-win-opencl-adreno-arm64", Archive: "zip", PlatformOS: "windows", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-win-opencl-adreno-arm64.zip",
			SHA256: "3b10da78b5d7129bbafd302a95199233d2485536cc438eeb3d8ed1f904852ac0",
		},
		{
			Key: "linux-cpu-x64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Linux x64 CPU",
			Folder: "llama-linux-cpu-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-x64.tar.gz",
			SHA256: "cf07c1c112d709bd67e522017471de57ed0ec8bea031d732c5422351c07f65ac",
		},
		{
			Key: "linux-cpu-arm64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Linux arm64 CPU",
			Folder: "llama-linux-cpu-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-arm64.tar.gz",
			SHA256: "9ac6fda2058d35677608a06f751a50122ddfa4ce0ddb7f084466b8e79b6d4a99",
		},
		{
			Key: "linux-vulkan-x64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Linux x64 Vulkan",
			Folder: "llama-linux-vulkan-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-vulkan-x64.tar.gz",
			SHA256: "e8709e5ba6c1b093dea7f3de57f4aba842f9a188fba6b465782d65d6fcfa4d9f",
		},
		{
			Key: "linux-vulkan-arm64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Linux arm64 Vulkan",
			Folder: "llama-linux-vulkan-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-vulkan-arm64.tar.gz",
			SHA256: "d283522e479c0d532e3a04d715dd852ffb2d95925caa6d41ef2ba53a65e46a51",
		},
		{
			Key: "linux-cuda13-x64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Linux x64 CUDA 13.4",
			Folder: "llama-linux-cuda-13.4-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-cuda-13.4-x64.tar.gz",
			SHA256: "80878473d27278dbe9c38fb7e704f292a51e889d3c28a1e863137cdee1e2ba4e",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/cudart-llama-b11669-bin-ubuntu-cuda-13.4-x64.tar.gz",
				SHA256: "1108bd9300a281e8eabb18d3fa028d4240ecd983f9f90dbbbc3297671016d697", Archive: "tar.gz", Flatten: true,
			}},
		},
		{
			Key: "linux-cuda13-arm64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Linux arm64 CUDA 13.4",
			Folder: "llama-linux-cuda-13.4-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-cuda-13.4-arm64.tar.gz",
			SHA256: "19902edd0c02942ac736c2dea5e104ff219a196a5cd07f125a7adcd44c103e6b",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/cudart-llama-b11669-bin-ubuntu-cuda-13.4-arm64.tar.gz",
				SHA256: "6c81453d16a574eef3273662a7a8ceafa3537699a5b2ffec3fc853eb1a08f67c", Archive: "tar.gz", Flatten: true,
			}},
		},
		{
			Key: "linux-cuda12-x64", Kind: KindLlamaCPP, Backend: "cuda12", Label: "llama.cpp Linux x64 CUDA 12.8",
			Folder: "llama-linux-cuda-12.8-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-cuda-12.8-x64.tar.gz",
			SHA256: "4703ed1a3cd6e8504affb6cb9866f501e96d634d68a002dc9a8251c9e2819b49",
			Extras: []Archive{{
				URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/cudart-llama-b11669-bin-ubuntu-cuda-12.8-x64.tar.gz",
				SHA256: "ab3eda89a82096bcba00b6448218c3c11eec2016b0f38d64884dc29736549f26", Archive: "tar.gz", Flatten: true,
			}},
		},
		{
			Key: "linux-rocm-x64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Linux x64 ROCm 10.0",
			Folder: "llama-linux-rocm-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-rocm-10.0-x64.tar.gz",
			SHA256: "02d36f06accd8fdcb2d41078361b21fb2df5d139f169bf4efcb8424a7dbbef01",
		},
		{
			Key: "linux-sycl-fp16-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Linux x64 SYCL FP16",
			Folder: "llama-linux-sycl-fp16-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-sycl-fp16-x64.tar.gz",
			SHA256: "d139fc5a236ffba7de799607ede79f68942620a88f18dd16d90596b7f9a08b4a",
		},
		{
			Key: "linux-sycl-fp32-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Linux x64 SYCL FP32",
			Folder: "llama-linux-sycl-fp32-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-sycl-fp32-x64.tar.gz",
			SHA256: "bb18befb7a5c0ecbc01d334d5e671046e27d29275eec4fb3e44491e2faeef251",
		},
		{
			Key: "linux-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "llama.cpp Linux x64 OpenVINO",
			Folder: "llama-linux-openvino-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-ubuntu-openvino-2026.4.1-x64.tar.gz",
			SHA256: "923c021ca9f6d29dee1bd6737d3b3909a6ea916f5af65c34f19f47c161a6709a",
		},
		{
			Key: "linux-snapdragon-arm64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Linux arm64 Snapdragon",
			Folder: "llama-linux-snapdragon-arm64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "arm64",
			URL:    "https://github.com/ggml-org/llama.cpp/releases/download/b11669/llama-b11669-bin-linux-arm64-snapdragon.tar.gz",
			SHA256: "66f1daab79bc43a13f9206129a876cb906880ba1230e7ac3d197cd5c9fea9a4a",
		},
	}
}
