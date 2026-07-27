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
	"strings"

	"g0litellama/internal/platform"
)

type Kind string

const (
	KindLiteRT   Kind = "litert"
	KindLlamaCPP Kind = "llamacpp"
)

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
}

type Definition struct {
	Key             string
	Kind            Kind
	Backend         string
	Label           string
	Folder          string
	URL             string
	SHA256          string
	Archive         string
	LatestAsset     string
	Package         string
	PlatformOS      string
	PlatformArch    string
	Extras          []Archive
	OpenVINORuntime bool
}

type Archive struct {
	URL         string
	SHA256      string
	Archive     string
	LatestAsset string
}

type Config struct {
	Root               string
	GOOS               string
	GOARCH             string
	HTTPClient         *http.Client
	Definitions        []Definition
	LlamaReleaseURL    string
	OpenVINOPackageURL string
	LookupPath         func(string) (string, error)
	RunCommand         func(context.Context, string, []string, []string) error
}

type Installer struct {
	root               string
	goos               string
	goarch             string
	httpClient         *http.Client
	definitions        []Definition
	llamaReleaseURL    string
	openVINOPackageURL string
	lookupPath         func(string) (string, error)
	runCommand         func(context.Context, string, []string, []string) error
}

const (
	defaultLlamaReleaseURL    = "https://api.github.com/repos/ggml-org/llama.cpp/releases/latest"
	defaultOpenVINOPackageURL = "https://pypi.org/pypi/openvino"
)

// SelectedLiteRTExecutable returns the installed binary for the selected LiteRT candidate.
func SelectedLiteRTExecutable(candidates []Candidate) string {
	name := "litert-lm"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, candidate := range candidates {
		if candidate.Kind != KindLiteRT || !candidate.Installed || !candidate.Selected {
			continue
		}
		path, err := platform.ResolveExecutablePath(filepath.Join(candidate.TargetFolder, "bin", name))
		if err == nil {
			return path
		}
	}
	return ""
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
	defs := config.Definitions
	if defs == nil {
		defs = defaultDefinitions()
	}
	return &Installer{
		root:               root,
		goos:               goos,
		goarch:             goarch,
		httpClient:         client,
		definitions:        defs,
		llamaReleaseURL:    firstNonEmpty(config.LlamaReleaseURL, defaultLlamaReleaseURL),
		openVINOPackageURL: firstNonEmpty(config.OpenVINOPackageURL, defaultOpenVINOPackageURL),
		lookupPath:         lookupPath,
		runCommand:         runCommand,
	}
}

func firstNonEmpty(value string, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func (i *Installer) List(ctx context.Context) ([]Candidate, error) {
	defs := i.platformDefinitions()
	out := make([]Candidate, 0, len(defs))
	for _, def := range defs {
		out = append(out, i.candidate(def))
	}
	return out, nil
}

func (i *Installer) Install(ctx context.Context, key string) (Candidate, error) {
	def, err := i.definition(key)
	if err != nil {
		return Candidate{}, err
	}
	switch def.Kind {
	case KindLiteRT:
		if err := i.installLiteRT(ctx, def); err != nil {
			return Candidate{}, err
		}
	case KindLlamaCPP:
		if err := i.installLlama(ctx, def); err != nil {
			return Candidate{}, err
		}
	default:
		return Candidate{}, fmt.Errorf("unsupported runtime kind %q", def.Kind)
	}
	if err := ctx.Err(); err != nil {
		return Candidate{}, err
	}
	if err := i.writeSelected(def); err != nil {
		return Candidate{}, err
	}
	return i.candidate(def), nil
}

func (i *Installer) Select(ctx context.Context, key string) (Candidate, error) {
	def, err := i.definition(key)
	if err != nil {
		return Candidate{}, err
	}
	if !i.installed(def) {
		return Candidate{}, fmt.Errorf("runtime %q is not installed", key)
	}
	if err := i.writeSelected(def); err != nil {
		return Candidate{}, err
	}
	return i.candidate(def), nil
}

func (i *Installer) Delete(ctx context.Context, key string) error {
	def, err := i.definition(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	target := i.targetFolder(def)
	if err := ensureInside(i.runtimeRoot(def.Kind), target); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if i.selectedFolder(def.Kind) == def.Folder {
		if err := os.Remove(i.selectedPath(def.Kind)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return ctx.Err()
}

func (i *Installer) installLiteRT(ctx context.Context, def Definition) error {
	uv, err := i.lookupPath("uv")
	if err != nil {
		return fmt.Errorf("missing prerequisite uv: %w", err)
	}
	target := i.targetFolder(def)
	toolDir := filepath.Join(target, "tool")
	binDir := filepath.Join(target, "bin")
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	env := []string{
		"UV_TOOL_DIR=" + toolDir,
		"UV_TOOL_BIN_DIR=" + binDir,
	}
	if err := i.runCommand(ctx, uv, []string{"tool", "install", "--force", def.Package}, env); err != nil {
		return fmt.Errorf("uv tool install %s: %w", def.Package, err)
	}
	return nil
}

func (i *Installer) installLlama(ctx context.Context, def Definition) error {
	root := i.runtimeRoot(def.Kind)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, "."+def.Folder+".tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	archives, primaryAsset, err := i.llamaArchives(ctx, def)
	if err != nil {
		return err
	}
	for _, archive := range archives {
		path, err := i.download(ctx, tmp, archive)
		if err != nil {
			return err
		}
		if err := extractArchive(path, archive.Archive, tmp); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	if def.OpenVINORuntime {
		executable := FindLlamaServerExecutable(tmp)
		if executable == "" {
			return fmt.Errorf("OpenVINO llama.cpp archive has no llama-server executable")
		}
		if err := i.installOpenVINORuntime(ctx, filepath.Dir(executable), primaryAsset); err != nil {
			return err
		}
	}

	target := i.targetFolder(def)
	if err := ensureInside(root, target); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := i.replaceRuntimeDir(root, target, tmp); err != nil {
		return err
	}
	return nil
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
	var release llamaRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("decode latest llama.cpp release: %w", err)
	}
	if len(release.Assets) == 0 {
		return nil, errors.New("latest llama.cpp release has no assets")
	}
	return release.Assets, nil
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

func (i *Installer) replaceRuntimeDir(root string, target string, tmp string) error {
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		return os.Rename(tmp, target)
	} else if err != nil {
		return err
	}

	backup, err := os.MkdirTemp(root, "."+filepath.Base(target)+".old-*")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		restoreErr := os.Rename(backup, target)
		return errors.Join(err, restoreErr)
	}
	return os.RemoveAll(backup)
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

func (i *Installer) candidate(def Definition) Candidate {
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
	installed := i.installed(def)
	version := "latest"
	updateState := "check-on-update"
	if _, pinned, ok := strings.Cut(def.Package, "=="); ok {
		version = pinned
		updateState = "current"
	}
	if !installed {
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
		Selected:             i.selectedFolder(def.Kind) == def.Folder,
		MissingPrerequisites: missing,
	}
}

func (i *Installer) installed(def Definition) bool {
	info, err := os.Stat(i.targetFolder(def))
	return err == nil && info.IsDir()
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
	return strings.TrimSpace(string(data))
}

func (i *Installer) writeSelected(def Definition) error {
	root := i.runtimeRoot(def.Kind)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(root, ".selected.tmp-*")
	if err != nil {
		return err
	}
	_, writeErr := tmp.WriteString(def.Folder + "\n")
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(tmp.Name())
		return errors.Join(writeErr, closeErr)
	}
	return os.Rename(tmp.Name(), i.selectedPath(def.Kind))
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
			Key: "litert-macos-arm64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM macOS Apple Silicon",
			Folder: "litert-macos-arm64", Package: "litert-lm==0.14.0", URL: "https://pypi.org/project/litert-lm/0.14.0/",
			PlatformOS: "darwin", PlatformArch: "arm64",
		},
		{
			Key: "litert-macos-x64", Kind: KindLiteRT, Backend: "cpu", Label: "LiteRT-LM macOS Intel",
			Folder: "litert-macos-x64", Package: "litert-lm==0.14.0", URL: "https://pypi.org/project/litert-lm/0.14.0/",
			PlatformOS: "darwin", PlatformArch: "amd64",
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
