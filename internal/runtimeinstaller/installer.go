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
	KindLiteRT          Kind = "litert"
	KindLiteRTEmbedding Kind = "litert-embedding"
	KindLlamaCPP        Kind = "llamacpp"
)

const LiteRTEmbeddingArtifactUnavailable = "LiteRT-LM 0.15 embedding bridge artifact is unpublished; no release URL or SHA-256 is available"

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
	Candidate            string              `json:"candidate"`
	Generation           string              `json:"generation"`
	GenerationReceipt    ManagedFileIdentity `json:"generationReceipt"`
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
	LatestAsset       string
	Package           string
	PlatformOS        string
	PlatformArch      string
	Extras            []Archive
	OpenVINORuntime   bool
	UnavailableReason string
}

type Archive struct {
	URL         string
	SHA256      string
	Archive     string
	LatestAsset string
}

type Config struct {
	Root                string
	GOOS                string
	GOARCH              string
	HTTPClient          *http.Client
	Definitions         []Definition
	LlamaReleaseURL     string
	OpenVINOPackageURL  string
	LookupPath          func(string) (string, error)
	RunCommand          func(context.Context, string, []string, []string) error
	InspectCommand      func(context.Context, string, []string, []string) (string, error)
	CleanupBackup       func(string) error
	SyncDirectory       func(string) error
	LiteRTCompatibility []byte
}

type Installer struct {
	root                string
	goos                string
	goarch              string
	httpClient          *http.Client
	definitions         []Definition
	llamaReleaseURL     string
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
	operationMu         sync.RWMutex
}

const (
	defaultLlamaReleaseURL         = "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=10"
	defaultOpenVINOPackageURL      = "https://pypi.org/pypi/openvino"
	managedLiteRTVersion           = "0.15.0"
	managedLiteRTCommit            = "2117fc4314670e00047bc8469783f02a68c33f0c"
	managedLiteRTPackage           = "litert-lm==" + managedLiteRTVersion
	managedLiteRTAPIPackage        = "litert-lm-api==" + managedLiteRTVersion
	managedLiteRTBuilder           = "litert-lm-builder==" + managedLiteRTVersion
	liteRTInstallValidationTimeout = 30 * time.Second
	liteRTStartupValidationTimeout = 3 * time.Second
	liteRTGenerationSchema         = 1
	liteRTGenerationRoot           = ".generations"
	liteRTCompleteMarker           = ".complete.json"
	liteRTCleanupDiagnostic        = ".cleanup-diagnostic"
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
	engine, _, err := findManagedLiteRTEngine(target, contract.Patches[0].InstalledModulePath)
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

// LiteRTEmbeddingBridge returns the two fixed executables from one installed
// platform candidate. Unpublished candidates keep the exact release gate.
func LiteRTEmbeddingBridge(candidates []Candidate) (string, string, error) {
	reason := LiteRTEmbeddingArtifactUnavailable
	for _, candidate := range candidates {
		if candidate.Kind != KindLiteRTEmbedding {
			continue
		}
		if candidate.UnavailableReason != "" {
			reason = candidate.UnavailableReason
		}
		if !candidate.Installed {
			continue
		}
		goos, _, _ := strings.Cut(candidate.Platform, "/")
		bridge := filepath.Join(candidate.TargetFolder, "bin", executableNameForOS("g0litellama-litert-embedding", goos))
		engine := filepath.Join(candidate.TargetFolder, "bin", executableNameForOS("litert-embedding-engine", goos))
		return bridge, engine, nil
	}
	return "", "", errors.New(reason)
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
		llamaReleaseURL:     firstNonEmpty(config.LlamaReleaseURL, defaultLlamaReleaseURL),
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
	i.operationMu.Lock()
	defer i.operationMu.Unlock()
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
	case KindLiteRTEmbedding:
		if def.UnavailableReason != "" {
			return Candidate{}, errors.New(def.UnavailableReason)
		}
		diagnostic, err = i.installEmbeddingBridge(ctx, def)
		if err != nil {
			return Candidate{}, err
		}
	default:
		return Candidate{}, fmt.Errorf("unsupported runtime kind %q", def.Kind)
	}
	committed = true
	if def.Kind == KindLlamaCPP {
		if err := i.writeSelected(def, i.targetFolder(def)); err != nil {
			return Candidate{}, err
		}
	}
	i.setDiagnostic(def.Key, diagnostic)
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
	if def.Kind == KindLiteRTEmbedding {
		return candidate, nil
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

func (i *Installer) installEmbeddingBridge(ctx context.Context, def Definition) (string, error) {
	if def.URL == "" || def.SHA256 == "" || def.Archive == "" {
		return "", errors.New(LiteRTEmbeddingArtifactUnavailable)
	}
	root := i.runtimeRoot(def.Kind)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	staged, err := os.MkdirTemp(root, "."+def.Folder+".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staged)
	archive, err := i.download(ctx, staged, Archive{URL: def.URL, SHA256: def.SHA256, Archive: def.Archive})
	if err != nil {
		return "", err
	}
	if err := extractArchive(archive, def.Archive, staged); err != nil {
		return "", err
	}
	if err := os.Remove(archive); err != nil {
		return "", err
	}
	if err := validateEmbeddingArtifact(staged, i.goos, i.goarch); err != nil {
		return "", err
	}
	return i.replaceRuntimeDir(root, i.targetFolder(def), staged)
}

type embeddingArtifactProvenance struct {
	SchemaVersion int `json:"schemaVersion"`
	Platform      struct {
		OS               string  `json:"os"`
		Arch             string  `json:"arch"`
		DeploymentTarget *string `json:"deploymentTarget"`
	} `json:"platform"`
	Upstream struct {
		Repository string `json:"repository"`
		Tag        string `json:"tag"`
		Commit     string `json:"commit"`
	} `json:"upstream"`
	Inputs struct {
		Overlay embeddingProvenanceInputGroup `json:"overlay"`
		Go      embeddingProvenanceInputGroup `json:"go"`
		Build   embeddingProvenanceInputGroup `json:"build"`
	} `json:"inputs"`
	Toolchains struct {
		Bazel  embeddingProvenanceToolchain `json:"bazel"`
		Go     embeddingProvenanceToolchain `json:"go"`
		Python embeddingProvenanceToolchain `json:"python"`
	} `json:"toolchains"`
	Bazel struct {
		Target              string   `json:"target"`
		Flags               []string `json:"flags"`
		ClosureLabelsSHA256 string   `json:"closureLabelsSha256"`
	} `json:"bazel"`
	Outputs []embeddingProvenanceOutput `json:"outputs"`
}

type embeddingProvenanceInputGroup struct {
	SHA256 string                     `json:"sha256"`
	Files  []embeddingProvenanceInput `json:"files"`
}

type embeddingProvenanceInput struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type embeddingProvenanceToolchain struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type embeddingProvenanceOutput struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Mode   string `json:"mode"`
}

func embeddingArtifactOutputNames(goos string, goarch string) ([]string, error) {
	var libraries []string
	switch goos + "/" + goarch {
	case "darwin/arm64":
		libraries = []string{
			"lib/libGemmaModelConstraintProvider.dylib",
			"lib/libLiteRt.dylib",
			"lib/libLiteRtMetalAccelerator.dylib",
			"lib/libLiteRtTopKMetalSampler.dylib",
			"lib/libLiteRtTopKWebGpuSampler.dylib",
			"lib/libLiteRtWebGpuAccelerator.dylib",
			"lib/libwebgpu_dawn.dylib",
		}
	case "linux/amd64", "linux/arm64":
		libraries = []string{
			"lib/libGemmaModelConstraintProvider.so",
			"lib/libLiteRt.so",
			"lib/libLiteRtTopKWebGpuSampler.so",
			"lib/libLiteRtWebGpuAccelerator.so",
			"lib/libwebgpu_dawn.so",
		}
	case "windows/amd64":
		libraries = []string{
			"lib/libGemmaModelConstraintProvider.dll",
			"lib/libLiteRt.dll",
			"lib/libLiteRtTopKWebGpuSampler.dll",
			"lib/libLiteRtWebGpuAccelerator.dll",
			"lib/libwebgpu_dawn.dll",
		}
	default:
		return nil, fmt.Errorf("unsupported embedding bridge artifact platform %s/%s", goos, goarch)
	}
	outputs := []string{
		"LICENSES/LiteRT-LM.txt",
		"THIRD_PARTY_NOTICES.txt",
		filepath.ToSlash(filepath.Join("bin", executableNameForOS("g0litellama-litert-embedding", goos))),
		filepath.ToSlash(filepath.Join("bin", executableNameForOS("litert-embedding-engine", goos))),
	}
	return append(outputs, libraries...), nil
}

func validateEmbeddingArtifact(root string, goos string, goarch string) error {
	required, err := embeddingArtifactOutputNames(goos, goarch)
	if err != nil {
		return err
	}
	required = append(required, "PROVENANCE.json")
	for _, name := range required {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("embedding bridge artifact is missing non-empty %s", name)
		}
		wantMode := os.FileMode(0o644)
		if strings.HasPrefix(name, "bin/") {
			wantMode = 0o755
		}
		if goos != "windows" && info.Mode().Perm() != wantMode {
			return fmt.Errorf("embedding bridge artifact has mode %04o for %s; want %04o", info.Mode().Perm(), name, wantMode)
		}
	}
	provenance, err := validateEmbeddingProvenance(root, goos, goarch)
	if err != nil {
		return err
	}
	manifestPath := filepath.Join(root, "SHA256SUMS")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return errors.New("embedding bridge artifact is missing SHA256SUMS")
	}
	if info, err := os.Stat(manifestPath); err != nil || (goos != "windows" && info.Mode().Perm() != 0o644) {
		return errors.New("embedding bridge artifact has invalid SHA256SUMS mode; want 0644")
	}
	checksums := make(map[string]string)
	for lineNumber, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 {
			return fmt.Errorf("invalid SHA256SUMS line %d", lineNumber+1)
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return fmt.Errorf("invalid SHA256SUMS digest on line %d", lineNumber+1)
		}
		name := filepath.ToSlash(fields[1])
		if _, exists := checksums[name]; exists {
			return fmt.Errorf("duplicate SHA256SUMS entry %q", name)
		}
		checksums[name] = strings.ToLower(fields[0])
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("embedding bridge artifact contains unsupported entry %q", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if name != "SHA256SUMS" {
			files = append(files, name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(files) != len(checksums) {
		return fmt.Errorf("SHA256SUMS covers %d files; artifact contains %d", len(checksums), len(files))
	}
	for _, name := range files {
		want, ok := checksums[name]
		if !ok {
			return fmt.Errorf("SHA256SUMS is missing %s", name)
		}
		file, err := os.Open(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return err
		}
		if hex.EncodeToString(hash.Sum(nil)) != want {
			return fmt.Errorf("checksum mismatch for %s", name)
		}
	}
	for _, output := range provenance.Outputs {
		if checksums[output.Path] != output.SHA256 {
			return fmt.Errorf("SHA256SUMS and provenance disagree for %s", output.Path)
		}
	}
	return nil
}

func validateEmbeddingProvenance(root string, goos string, goarch string) (embeddingArtifactProvenance, error) {
	var provenance embeddingArtifactProvenance
	data, err := os.ReadFile(filepath.Join(root, "PROVENANCE.json"))
	if err != nil {
		return provenance, errors.New("embedding bridge artifact is missing PROVENANCE.json")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&provenance); err != nil {
		return provenance, fmt.Errorf("invalid PROVENANCE.json: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return provenance, errors.New("invalid PROVENANCE.json: trailing content")
	}
	if provenance.SchemaVersion != 2 {
		return provenance, fmt.Errorf("unsupported PROVENANCE.json schema version %d", provenance.SchemaVersion)
	}
	if provenance.Platform.OS != goos || provenance.Platform.Arch != goarch {
		return provenance, fmt.Errorf("provenance platform %s/%s does not match %s/%s", provenance.Platform.OS, provenance.Platform.Arch, goos, goarch)
	}
	if goos == "darwin" {
		if provenance.Platform.DeploymentTarget == nil || *provenance.Platform.DeploymentTarget != "12.0" {
			return provenance, errors.New("provenance platform requires macOS deployment target 12.0")
		}
	} else if provenance.Platform.DeploymentTarget != nil {
		return provenance, fmt.Errorf("provenance platform %s/%s must not set a deployment target", goos, goarch)
	}
	if provenance.Upstream.Repository != "https://github.com/google-ai-edge/LiteRT-LM" || provenance.Upstream.Tag != "v0.15.0" || provenance.Upstream.Commit != "2117fc4314670e00047bc8469783f02a68c33f0c" {
		return provenance, errors.New("provenance upstream differs from the pinned LiteRT-LM revision")
	}
	for name, group := range map[string]embeddingProvenanceInputGroup{
		"overlay": provenance.Inputs.Overlay,
		"Go":      provenance.Inputs.Go,
		"build":   provenance.Inputs.Build,
	} {
		if err := validateEmbeddingProvenanceInputGroup(name, group); err != nil {
			return provenance, err
		}
	}
	if !provenanceInputIncludes(provenance.Inputs.Overlay, "python/g0litellama_embedding/BUILD", "python/g0litellama_embedding/main.cc") {
		return provenance, errors.New("overlay provenance omits required consumer inputs")
	}
	if !provenanceInputIncludes(provenance.Inputs.Go, "cmd/g0litellama-litert-embedding/main.go", "internal/litertembedding/bridge.go", "go.mod", "go.sum") {
		return provenance, errors.New("Go provenance omits required wrapper or module inputs")
	}
	wantBuildInputs := []string{
		"native/litert-embedding/notice-exclusions.json",
		"native/litert-embedding/source-contract.json",
		"scripts/build-litert-embedding-fixture.sh",
		"scripts/check-litert-v015-source-contract.py",
		"scripts/litert-embedding-artifact.py",
	}
	if !provenanceInputPathsEqual(provenance.Inputs.Build, wantBuildInputs) {
		return provenance, errors.New("build provenance filenames differ from the build contract")
	}
	for name, toolchain := range map[string]embeddingProvenanceToolchain{
		"Bazel":  provenance.Toolchains.Bazel,
		"Go":     provenance.Toolchains.Go,
		"Python": provenance.Toolchains.Python,
	} {
		if !filepath.IsAbs(toolchain.Path) || strings.TrimSpace(toolchain.Version) == "" || !validLowerSHA256(toolchain.SHA256) {
			return provenance, fmt.Errorf("invalid %s toolchain provenance", name)
		}
	}
	if provenance.Bazel.Target != "//python/g0litellama_embedding:litert-embedding-engine" || !validLowerSHA256(provenance.Bazel.ClosureLabelsSHA256) {
		return provenance, errors.New("invalid Bazel provenance")
	}
	wantFlags := []string{}
	if goos == "darwin" {
		wantFlags = []string{
			"--macos_minimum_os=12.0",
			"--host_macos_minimum_os=12.0",
			"--action_env=MACOSX_DEPLOYMENT_TARGET=12.0",
			"--host_action_env=MACOSX_DEPLOYMENT_TARGET=12.0",
			"--copt=-mmacosx-version-min=12.0",
			"--linkopt=-mmacosx-version-min=12.0",
		}
	} else if goos == "windows" {
		wantFlags = []string{"--experimental_output_paths=strip"}
	}
	if !equalStrings(provenance.Bazel.Flags, wantFlags) {
		return provenance, errors.New("Bazel provenance flags differ from the frozen platform flags")
	}
	wantOutputs, err := embeddingArtifactOutputNames(goos, goarch)
	if err != nil {
		return provenance, err
	}
	if len(provenance.Outputs) != len(wantOutputs) {
		return provenance, errors.New("provenance output filenames differ from the platform contract")
	}
	for index, output := range provenance.Outputs {
		name := wantOutputs[index]
		wantMode := "0644"
		if strings.HasPrefix(name, "bin/") {
			wantMode = "0755"
		}
		if output.Path != name || output.Mode != wantMode || !validLowerSHA256(output.SHA256) {
			return provenance, fmt.Errorf("invalid provenance output for %s", name)
		}
		contents, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || sha256Hex(contents) != output.SHA256 {
			return provenance, fmt.Errorf("provenance output digest mismatch for %s", name)
		}
	}
	return provenance, nil
}

func validateEmbeddingProvenanceInputGroup(name string, group embeddingProvenanceInputGroup) error {
	if len(group.Files) == 0 || !validLowerSHA256(group.SHA256) {
		return fmt.Errorf("invalid %s provenance input group", name)
	}
	hash := sha256.New()
	previous := ""
	for _, input := range group.Files {
		if input.Path == "" || input.Path <= previous || strings.Contains(input.Path, "\\") || path.IsAbs(input.Path) || strings.Contains("/"+path.Clean(input.Path)+"/", "/../") || !validLowerSHA256(input.SHA256) {
			return fmt.Errorf("invalid %s provenance input", name)
		}
		_, _ = io.WriteString(hash, input.Path)
		_, _ = hash.Write([]byte{0})
		_, _ = io.WriteString(hash, input.SHA256)
		_, _ = hash.Write([]byte{'\n'})
		previous = input.Path
	}
	if hex.EncodeToString(hash.Sum(nil)) != group.SHA256 {
		return fmt.Errorf("%s provenance aggregate SHA-256 does not match its files", name)
	}
	return nil
}

func provenanceInputIncludes(group embeddingProvenanceInputGroup, required ...string) bool {
	paths := make(map[string]bool, len(group.Files))
	for _, input := range group.Files {
		paths[input.Path] = true
	}
	for _, name := range required {
		if !paths[name] {
			return false
		}
	}
	return true
}

func provenanceInputPathsEqual(group embeddingProvenanceInputGroup, expected []string) bool {
	if len(group.Files) != len(expected) {
		return false
	}
	for index, input := range group.Files {
		if input.Path != expected[index] {
			return false
		}
	}
	return true
}

func validLowerSHA256(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func equalStrings(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (i *Installer) validateLiteRT(ctx context.Context, target string, applyCompatibility bool, timeout time.Duration) error {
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

	python := filepath.Join(target, "tool", "litert-lm", "bin", "python")
	if i.goos == "windows" {
		python = filepath.Join(target, "tool", "litert-lm", "Scripts", "python.exe")
	}
	const script = "import importlib.metadata as m; print('\\n'.join(n + '=' + m.version(n) for n in ('litert-lm-api','litert-lm-builder')))"
	output, err = i.inspectCommand(ctx, python, []string{"-c", script}, nil)
	if err != nil {
		return fmt.Errorf("validate LiteRT-LM components: %w", err)
	}
	want := strings.Join([]string{
		"litert-lm-api=" + managedLiteRTVersion,
		"litert-lm-builder=" + managedLiteRTVersion,
	}, "\n")
	if strings.TrimSpace(output) != want {
		return fmt.Errorf("LiteRT-LM component versions are %q, want %q", strings.TrimSpace(output), want)
	}
	if applyCompatibility {
		return applyLiteRTCompatibility(target, i.liteRTCompatibility)
	}
	return validateLiteRTCompatibility(target, i.liteRTCompatibility)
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
	python := filepath.Join(target, "tool", "litert-lm", "bin", "python")
	if i.goos == "windows" {
		python = filepath.Join(target, "tool", "litert-lm", "Scripts", "python.exe")
	}
	receiptPath := filepath.Join(target, liteRTCompatibilityMarker)
	paths := []string{
		filepath.Join(target, "bin", executableNameForOS("litert-lm", i.goos)),
		python,
		receiptPath,
	}
	if data, err := os.ReadFile(receiptPath); err == nil {
		var receipt liteRTCompatibilityReceipt
		if json.Unmarshal(data, &receipt) == nil && receipt.SchemaVersion == 2 {
			for _, patch := range receipt.Patches {
				if validateCompatibilityPath(patch.ModulePath) == nil {
					modulePath := filepath.Join(target, filepath.FromSlash(patch.ModulePath))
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

	archives, primaryAsset, err := i.llamaArchives(ctx, def)
	if err != nil {
		return "", err
	}
	for _, archive := range archives {
		path, err := i.download(ctx, tmp, archive)
		if err != nil {
			return "", err
		}
		if err := extractArchive(path, archive.Archive, tmp); err != nil {
			return "", err
		}
		if err := os.Remove(path); err != nil {
			return "", err
		}
	}
	if def.OpenVINORuntime {
		executable := FindLlamaServerExecutable(tmp)
		if executable == "" {
			return "", fmt.Errorf("OpenVINO llama.cpp archive has no llama-server executable")
		}
		if err := i.installOpenVINORuntime(ctx, filepath.Dir(executable), primaryAsset); err != nil {
			return "", err
		}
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

func (i *Installer) llamaArchives(ctx context.Context, def Definition) ([]Archive, string, error) {
	primary := Archive{URL: def.URL, SHA256: def.SHA256, Archive: def.Archive}
	archives := append([]Archive{primary}, def.Extras...)
	if def.LatestAsset == "" {
		return archives, "", nil
	}
	assets, err := i.latestLlamaAssets(ctx)
	if err != nil {
		return nil, "", err
	}
	primary, primaryName, err := releaseArchive(assets, def.LatestAsset, def.Archive)
	if err != nil {
		return nil, "", err
	}
	archives[0] = primary
	for index := range def.Extras {
		if def.Extras[index].LatestAsset == "" {
			continue
		}
		archive, _, err := releaseArchive(assets, def.Extras[index].LatestAsset, def.Extras[index].Archive)
		if err != nil {
			return nil, "", err
		}
		archives[index+1] = archive
	}
	return archives, primaryName, nil
}

type llamaRelease struct {
	Assets []llamaReleaseAsset `json:"assets"`
}

type llamaReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

func (i *Installer) latestLlamaAssets(ctx context.Context) ([]llamaReleaseAsset, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, i.llamaReleaseURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := i.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("latest llama.cpp release: HTTP %d", resp.StatusCode)
	}
	var payload json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode latest llama.cpp release: %w", err)
	}
	var releases []llamaRelease
	if err := json.Unmarshal(payload, &releases); err != nil {
		var release llamaRelease
		if err := json.Unmarshal(payload, &release); err != nil {
			return nil, fmt.Errorf("decode latest llama.cpp release: %w", err)
		}
		releases = []llamaRelease{release}
	}
	var assets []llamaReleaseAsset
	for _, release := range releases {
		assets = append(assets, release.Assets...)
	}
	if len(assets) == 0 {
		return nil, errors.New("latest llama.cpp release has no assets")
	}
	return assets, nil
}

func releaseArchive(assets []llamaReleaseAsset, pattern string, archiveType string) (Archive, string, error) {
	for _, asset := range assets {
		matched, err := path.Match(pattern, asset.Name)
		if err != nil {
			return Archive{}, "", fmt.Errorf("invalid llama.cpp asset pattern %q: %w", pattern, err)
		}
		if !matched {
			continue
		}
		if asset.BrowserDownloadURL == "" || asset.Digest == "" {
			return Archive{}, "", fmt.Errorf("latest llama.cpp asset %q lacks URL or SHA256 digest", asset.Name)
		}
		return Archive{URL: asset.BrowserDownloadURL, SHA256: asset.Digest, Archive: archiveType}, asset.Name, nil
	}
	return Archive{}, "", fmt.Errorf("latest llama.cpp release has no asset matching %q", pattern)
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

	out, err := os.CreateTemp(dir, "archive-*")
	if err != nil {
		return "", err
	}
	defer out.Close()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hash), resp.Body); err != nil {
		return "", err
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
	if def.LatestAsset != "" {
		sourceURL = i.llamaReleaseURL
	}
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
	version := "latest"
	updateState := "check-on-update"
	if _, pinned, ok := strings.Cut(def.Package, "=="); ok {
		version = pinned
		updateState = "current"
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
		Selected:             installed && def.Kind != KindLiteRTEmbedding && selected,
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
	if def.Kind != KindLiteRTEmbedding {
		return true, true, "", nil
	}
	if err := validateEmbeddingArtifact(target, i.goos, i.goarch); err != nil {
		return false, true, err.Error(), nil
	}
	return true, true, "", nil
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
	case KindLiteRTEmbedding:
		return filepath.Join(i.root, "litert-runtimes", "embedding-bridge")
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
	switch kind {
	case "tar.gz":
		return extractTarGz(path, target)
	case "zip":
		return extractZip(path, target)
	default:
		return fmt.Errorf("unsupported archive %q", kind)
	}
}

func extractTarGz(path string, target string) error {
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
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := extractTarEntry(target, header, tr); err != nil {
			return err
		}
	}
}

func extractTarEntry(target string, header *tar.Header, r io.Reader) error {
	path, err := safeArchivePath(target, header.Name)
	if err != nil {
		return err
	}
	if err := rejectSymlinkParent(target, path); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe archive path through symlink %q", header.Name)
	}
	switch header.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(path, os.FileMode(header.Mode)&0o777)
	case tar.TypeReg:
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(header.Mode)&0o777)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(file, r)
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

func extractZip(path string, target string) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		path, err := safeArchivePath(target, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, entry.Mode()&0o777); err != nil {
				return err
			}
			continue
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
		_, copyErr := io.Copy(out, in)
		closeErr := errors.Join(in.Close(), out.Close())
		if copyErr != nil || closeErr != nil {
			return errors.Join(copyErr, closeErr)
		}
	}
	return nil
}

func safeArchivePath(root string, name string) (string, error) {
	if filepath.IsAbs(name) || strings.Contains(name, "..") {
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
			Key: "litert-embedding-macos-arm64", Kind: KindLiteRTEmbedding, Backend: "cpu", Label: "LiteRT-LM embedding bridge macOS Apple Silicon (unpublished)",
			Folder: "litert-embedding-macos-arm64", PlatformOS: "darwin", PlatformArch: "arm64", UnavailableReason: LiteRTEmbeddingArtifactUnavailable,
		},
		{
			Key: "litert-embedding-linux-x64", Kind: KindLiteRTEmbedding, Backend: "cpu", Label: "LiteRT-LM embedding bridge Linux x64 (unpublished)",
			Folder: "litert-embedding-linux-x64", PlatformOS: "linux", PlatformArch: "amd64", UnavailableReason: LiteRTEmbeddingArtifactUnavailable,
		},
		{
			Key: "litert-embedding-linux-arm64", Kind: KindLiteRTEmbedding, Backend: "cpu", Label: "LiteRT-LM embedding bridge Linux arm64 (unpublished)",
			Folder: "litert-embedding-linux-arm64", PlatformOS: "linux", PlatformArch: "arm64", UnavailableReason: LiteRTEmbeddingArtifactUnavailable,
		},
		{
			Key: "litert-embedding-win-x64", Kind: KindLiteRTEmbedding, Backend: "cpu", Label: "LiteRT-LM embedding bridge Windows x64 (unpublished)",
			Folder: "litert-embedding-win-x64", PlatformOS: "windows", PlatformArch: "amd64", UnavailableReason: LiteRTEmbeddingArtifactUnavailable,
		},
		{
			Key: "litert-macos-arm64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM macOS Apple Silicon",
			Folder: "litert-macos-arm64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.15.0/",
			PlatformOS: "darwin", PlatformArch: "arm64",
		},
		{
			Key: "litert-linux-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Linux x64",
			Folder: "litert-linux-x64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.15.0/",
			PlatformOS: "linux", PlatformArch: "amd64",
		},
		{
			Key: "litert-linux-arm64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Linux arm64",
			Folder: "litert-linux-arm64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.15.0/",
			PlatformOS: "linux", PlatformArch: "arm64",
		},
		{
			Key: "litert-win-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM Windows x64",
			Folder: "litert-win-x64", Package: managedLiteRTPackage, URL: "https://pypi.org/project/litert-lm/0.15.0/",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Label: "llama.cpp macOS Apple Silicon",
			Folder: "llama-macos-arm64", LatestAsset: "llama-*-bin-macos-arm64.tar.gz", Archive: "tar.gz",
			PlatformOS: "darwin", PlatformArch: "arm64",
		},
		{
			Key: "macos-x64", Kind: KindLlamaCPP, Backend: "metal", Label: "llama.cpp macOS Intel",
			Folder: "llama-macos-x64", LatestAsset: "llama-*-bin-macos-x64.tar.gz", Archive: "tar.gz",
			PlatformOS: "darwin", PlatformArch: "amd64",
		},
		{
			Key: "win-cpu-x64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Windows x64 CPU",
			Folder: "llama-win-cpu-x64", LatestAsset: "llama-*-bin-win-cpu-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "win-cpu-arm64", Kind: KindLlamaCPP, Backend: "cpu", Label: "llama.cpp Windows arm64 CPU",
			Folder: "llama-win-cpu-arm64", LatestAsset: "llama-*-bin-win-cpu-arm64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "arm64",
		},
		{
			Key: "win-cuda13-x64", Kind: KindLlamaCPP, Backend: "cuda13", Label: "llama.cpp Windows x64 CUDA 13.3",
			Folder: "llama-win-cuda-13.3-x64", LatestAsset: "llama-*-bin-win-cuda-13.3-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
			Extras: []Archive{{
				LatestAsset: "cudart-llama-bin-win-cuda-13.3-x64.zip", Archive: "zip",
			}},
		},
		{
			Key: "win-cuda12-x64", Kind: KindLlamaCPP, Backend: "cuda12", Label: "llama.cpp Windows x64 CUDA 12.4",
			Folder: "llama-win-cuda-12.4-x64", LatestAsset: "llama-*-bin-win-cuda-12.4-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
			Extras: []Archive{{
				LatestAsset: "cudart-llama-bin-win-cuda-12.4-x64.zip", Archive: "zip",
			}},
		},
		{
			Key: "win-vulkan-x64", Kind: KindLlamaCPP, Backend: "vulkan", Label: "llama.cpp Windows x64 Vulkan",
			Folder: "llama-win-vulkan-x64", LatestAsset: "llama-*-bin-win-vulkan-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "win-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "llama.cpp Windows x64 OpenVINO",
			Folder: "llama-win-openvino-x64", LatestAsset: "llama-*-bin-win-openvino-*-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64", OpenVINORuntime: true,
		},
		{
			Key: "win-sycl-x64", Kind: KindLlamaCPP, Backend: "sycl", Label: "llama.cpp Windows x64 SYCL",
			Folder: "llama-win-sycl-x64", LatestAsset: "llama-*-bin-win-sycl-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "win-hip-x64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Windows x64 HIP Radeon",
			Folder: "llama-win-hip-radeon-x64", LatestAsset: "llama-*-bin-win-hip-radeon-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
		},
		{
			Key: "win-opencl-adreno-arm64", Kind: KindLlamaCPP, Backend: "gpu", Label: "llama.cpp Windows arm64 OpenCL Adreno",
			Folder: "llama-win-opencl-adreno-arm64", LatestAsset: "llama-*-bin-win-opencl-adreno-arm64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "arm64",
		},
	}
}
