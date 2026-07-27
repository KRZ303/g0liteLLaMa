package runtimeinstaller

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSelectedLiteRTExecutableUsesInstalledSelectedCandidate(t *testing.T) {
	name := "litert-lm"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(t.TempDir(), "litert-runtimes", "selected")
	executable := filepath.Join(target, "bin", name)
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := SelectedLiteRTExecutable([]Candidate{
		{Kind: KindLiteRT, TargetFolder: filepath.Join(t.TempDir(), "ignored"), Installed: true},
		{Kind: KindLiteRT, TargetFolder: target, Installed: true, Selected: true},
	})
	if got != executable {
		t.Fatalf("selected executable = %q, want %q", got, executable)
	}
}

func TestListFiltersCandidatesAndReportsSelection(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "llama-runtimes", ".selected"), []byte("llama-macos-arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64"})
	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	got := findCandidate(t, candidates, "macos-arm64")
	if got.Kind != KindLlamaCPP || got.Backend != "metal" {
		t.Fatalf("candidate = %#v, want llama.cpp metal", got)
	}
	if got.Label != "llama.cpp macOS Apple Silicon" {
		t.Fatalf("label = %q, want explicit llama.cpp runtime", got.Label)
	}
	if got.TargetFolder != filepath.Join(root, "llama-runtimes", "llama-macos-arm64") {
		t.Fatalf("target folder = %q", got.TargetFolder)
	}
	if !got.Installed || !got.Selected {
		t.Fatalf("installed/selected = %v/%v, want true/true", got.Installed, got.Selected)
	}
	if got.Platform != "darwin/arm64" || got.Version != "latest" || got.UpdateState != "check-on-update" {
		t.Fatalf("platform/version/update = %q/%q/%q", got.Platform, got.Version, got.UpdateState)
	}
}

func TestSelectAndDeleteOnlyTouchLocalRuntimeRoot(t *testing.T) {
	root := t.TempDir()
	installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64"})
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := installer.Select(context.Background(), "macos-arm64"); err != nil {
		t.Fatalf("select: %v", err)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(root, "llama-runtimes", ".selected"))); got != "llama-macos-arm64" {
		t.Fatalf("selected marker = %q", got)
	}

	if err := installer.Delete(context.Background(), "macos-arm64"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target still exists or stat error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "llama-runtimes", ".selected")); !os.IsNotExist(err) {
		t.Fatalf("selected marker still exists or stat error: %v", err)
	}
	if err := installer.Delete(context.Background(), "../outside"); err == nil {
		t.Fatal("delete accepted path traversal key")
	}
}

func TestInstallLlamaDownloadsVerifiesChecksumAndExtractsThroughTemp(t *testing.T) {
	root := t.TempDir()
	archive := llamaTarGz(t)
	sum := sha256.Sum256(archive)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	}))
	t.Cleanup(server.Close)

	installer := New(Config{
		Root:   root,
		GOOS:   "darwin",
		GOARCH: "arm64",
		Definitions: []Definition{{
			Key:          "macos-arm64",
			Kind:         KindLlamaCPP,
			Backend:      "metal",
			Label:        "macOS Apple Silicon",
			Folder:       "llama-macos-arm64",
			URL:          server.URL + "/llama.tar.gz",
			SHA256:       "sha256:" + hex.EncodeToString(sum[:]),
			Archive:      "tar.gz",
			PlatformOS:   "darwin",
			PlatformArch: "arm64",
		}},
	})

	candidate, err := installer.Install(context.Background(), "macos-arm64")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	exe := filepath.Join(candidate.TargetFolder, "bin", "llama-server")
	if got := readFile(t, exe); got != "server" {
		t.Fatalf("extracted executable = %q", got)
	}
	link := filepath.Join(candidate.TargetFolder, "bin", "libllama.0.dylib")
	if got, err := os.Readlink(link); err != nil || got != "libllama.0.0.1.dylib" {
		t.Fatalf("extracted symlink = %q, %v", got, err)
	}
	if matches, err := filepath.Glob(filepath.Join(candidate.TargetFolder, "archive-*")); err != nil || len(matches) != 0 {
		t.Fatalf("download archive left in final runtime: matches=%v err=%v", matches, err)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(root, "llama-runtimes", ".selected"))); got != "llama-macos-arm64" {
		t.Fatalf("selected marker = %q", got)
	}
}

func TestInstallLatestLlamaOpenVINOIncludesRuntimeDLLs(t *testing.T) {
	root := t.TempDir()
	llama := zipArchive(t, map[string]string{"llama-server.exe": "server"})
	openvino := zipArchive(t, map[string]string{
		"openvino/libs/openvino.dll": "dll",
		"openvino/libs/plugins.xml":  "plugins",
		"openvino/__init__.py":       "python payload",
	})
	llamaSum := sha256.Sum256(llama)
	openVINOSum := sha256.Sum256(openvino)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"assets":[{"name":"llama-b9999-bin-win-openvino-2026.2.1-x64.zip","browser_download_url":%q,"digest":"sha256:%s"}]}`,
				server.URL+"/llama.zip", hex.EncodeToString(llamaSum[:]))
		case "/llama.zip":
			_, _ = w.Write(llama)
		case "/pypi/openvino/2026.2.1/json":
			fmt.Fprintf(w, `{"urls":[{"filename":"openvino-2026.2.1-cp311-cp311-win_amd64.whl","url":%q,"digests":{"sha256":%q}}]}`,
				server.URL+"/openvino.whl", hex.EncodeToString(openVINOSum[:]))
		case "/openvino.whl":
			_, _ = w.Write(openvino)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	installer := New(Config{
		Root:               root,
		GOOS:               "windows",
		GOARCH:             "amd64",
		LlamaReleaseURL:    server.URL + "/latest",
		OpenVINOPackageURL: server.URL + "/pypi/openvino",
		Definitions: []Definition{{
			Key: "win-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "Windows x64 OpenVINO",
			Folder: "llama-win-openvino-x64", LatestAsset: "llama-*-bin-win-openvino-*-x64.zip", Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64", OpenVINORuntime: true,
		}},
	})

	candidate, err := installer.Install(context.Background(), "win-openvino-x64")
	if err != nil {
		t.Fatalf("install latest OpenVINO runtime: %v", err)
	}
	if got := readFile(t, filepath.Join(candidate.TargetFolder, "llama-server.exe")); got != "server" {
		t.Fatalf("llama-server = %q", got)
	}
	if got := readFile(t, filepath.Join(candidate.TargetFolder, "openvino.dll")); got != "dll" {
		t.Fatalf("OpenVINO DLL = %q", got)
	}
	if _, err := os.Stat(filepath.Join(candidate.TargetFolder, "openvino")); !os.IsNotExist(err) {
		t.Fatalf("Python wheel payload left behind: %v", err)
	}
}

func TestDefaultLlamaDefinitionsUseLatestReleaseAssets(t *testing.T) {
	for _, def := range defaultDefinitions() {
		if def.Kind != KindLlamaCPP {
			continue
		}
		if def.LatestAsset == "" || strings.Contains(def.URL, "b9897") || strings.Contains(def.SHA256, "sha256:") {
			t.Fatalf("llama definition is pinned instead of latest: %#v", def)
		}
	}
}

func TestInstallLlamaReplacesExistingRuntimeAfterSuccessfulExtract(t *testing.T) {
	root := t.TempDir()
	oldExe := filepath.Join(root, "llama-runtimes", "llama-macos-arm64", "bin", "llama-server")
	if err := os.MkdirAll(filepath.Dir(oldExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldExe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := llamaTarGz(t)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	}))
	t.Cleanup(server.Close)

	installer := New(Config{
		Root:   root,
		GOOS:   "darwin",
		GOARCH: "arm64",
		Definitions: []Definition{{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Label: "macOS Apple Silicon",
			Folder: "llama-macos-arm64", URL: server.URL + "/llama.tar.gz",
			SHA256: "sha256:" + hex.EncodeToString(sum[:]), Archive: "tar.gz",
			PlatformOS: "darwin", PlatformArch: "arm64",
		}},
	})

	if _, err := installer.Install(context.Background(), "macos-arm64"); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got := readFile(t, oldExe); got != "server" {
		t.Fatalf("runtime content = %q, want replacement", got)
	}
	if matches, err := filepath.Glob(filepath.Join(root, "llama-runtimes", ".llama-macos-arm64.old-*")); err != nil || len(matches) != 0 {
		t.Fatalf("backup dirs left behind: matches=%v err=%v", matches, err)
	}
}

func TestInstallLlamaChecksumMismatchCleansTempAndKeepsSelection(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "llama-runtimes", ".selected")
	if err := os.MkdirAll(filepath.Dir(selected), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(selected, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(llamaTarGz(t))
	}))
	t.Cleanup(server.Close)

	installer := New(Config{
		Root:   root,
		GOOS:   "darwin",
		GOARCH: "arm64",
		Definitions: []Definition{{
			Key:          "macos-arm64",
			Kind:         KindLlamaCPP,
			Backend:      "metal",
			Label:        "macOS Apple Silicon",
			Folder:       "llama-macos-arm64",
			URL:          server.URL + "/llama.tar.gz",
			SHA256:       "sha256:0000",
			Archive:      "tar.gz",
			PlatformOS:   "darwin",
			PlatformArch: "arm64",
		}},
	})

	if _, err := installer.Install(context.Background(), "macos-arm64"); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("install error = %v, want checksum mismatch", err)
	}
	if got := strings.TrimSpace(readFile(t, selected)); got != "old" {
		t.Fatalf("selected marker = %q, want old", got)
	}
	matches, err := filepath.Glob(filepath.Join(root, "llama-runtimes", ".*tmp*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temp dirs left behind: %v", matches)
	}
}

func TestInstallLiteRTRequiresUVAndReportsLocalLayout(t *testing.T) {
	root := t.TempDir()
	installer := New(Config{
		Root:       root,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		LookupPath: func(string) (string, error) { return "", os.ErrNotExist },
	})

	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	got := findCandidate(t, candidates, "litert-macos-arm64")
	if len(got.MissingPrerequisites) != 1 || got.MissingPrerequisites[0] != "uv" {
		t.Fatalf("missing prerequisites = %#v", got.MissingPrerequisites)
	}
	if !strings.HasSuffix(got.TargetFolder, filepath.Join("litert-runtimes", "litert-macos-arm64")) {
		t.Fatalf("target folder = %q", got.TargetFolder)
	}
	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err == nil || !strings.Contains(err.Error(), "uv") {
		t.Fatalf("install error = %v, want uv missing", err)
	}
	if _, err := os.Stat(filepath.Join(root, "litert-runtimes", ".selected")); !os.IsNotExist(err) {
		t.Fatalf("selected marker exists after failed install: %v", err)
	}
}

func TestDeleteHonorsCancelledContextBeforeRemovingRuntime(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64"})
	if err := installer.Delete(ctx, "macos-arm64"); err == nil {
		t.Fatal("delete with cancelled context succeeded")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("target removed after cancelled delete: %v", err)
	}
}

func TestDeleteClearsSelectedMarkerAfterRemovingRuntimeDespiteCancelledContext(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "llama-runtimes", ".selected")
	if err := os.WriteFile(selected, []byte("llama-macos-arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64"})
	if err := installer.Delete(&cancelAfterFirstStatContext{Context: ctx, cancel: cancel}, "macos-arm64"); err == nil {
		t.Fatal("delete with post-remove cancelled context succeeded")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target still exists or stat error: %v", err)
	}
	if _, err := os.Stat(selected); !os.IsNotExist(err) {
		t.Fatalf("selected marker still exists or stat error: %v", err)
	}
}

func TestInstallLiteRTPinsUVToolDirsToRuntimeFolder(t *testing.T) {
	root := t.TempDir()
	var sawToolDir bool
	var sawBinDir bool
	installer := New(Config{
		Root:       root,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(ctx context.Context, path string, args []string, env []string) error {
			wantTool := "UV_TOOL_DIR=" + filepath.Join(root, "litert-runtimes", "litert-macos-arm64", "tool")
			wantBin := "UV_TOOL_BIN_DIR=" + filepath.Join(root, "litert-runtimes", "litert-macos-arm64", "bin")
			for _, item := range env {
				if item == wantTool {
					sawToolDir = true
				}
				if item == wantBin {
					sawBinDir = true
				}
			}
			if path != "/bin/uv" || strings.Join(args, " ") != "tool install --force litert-lm==0.14.0" {
				t.Fatalf("command = %s %v", path, args)
			}
			if err := os.MkdirAll(filepath.Join(root, "litert-runtimes", "litert-macos-arm64", "bin"), 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(root, "litert-runtimes", "litert-macos-arm64", "bin", "litert-lm"), []byte("bin"), 0o755)
		},
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !sawToolDir || !sawBinDir {
		t.Fatalf("uv local env missing: tool=%v bin=%v", sawToolDir, sawBinDir)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(root, "litert-runtimes", ".selected"))); got != "litert-macos-arm64" {
		t.Fatalf("selected marker = %q", got)
	}
}

type cancelAfterFirstStatContext struct {
	context.Context
	cancel context.CancelFunc
	seen   bool
}

func (c *cancelAfterFirstStatContext) Err() error {
	if c.seen {
		c.cancel()
		return c.Context.Err()
	}
	c.seen = true
	return c.Context.Err()
}

func findCandidate(t *testing.T, candidates []Candidate, key string) Candidate {
	t.Helper()
	for _, candidate := range candidates {
		if candidate.Key == key {
			return candidate
		}
	}
	t.Fatalf("candidate %q missing in %#v", key, candidates)
	return Candidate{}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func llamaTarGz(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "bin/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	body := []byte("server")
	if err := tw.WriteHeader(&tar.Header{Name: "bin/llama-server", Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "bin/libllama.0.dylib", Typeflag: tar.TypeSymlink, Linkname: "libllama.0.0.1.dylib", Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractTarEntryRejectsEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	header := &tar.Header{Name: "bin/library.dylib", Typeflag: tar.TypeSymlink, Linkname: "../../outside"}
	if err := extractTarEntry(root, header, strings.NewReader("")); err == nil {
		t.Fatal("extractTarEntry accepted escaping symlink")
	}
}

func TestExtractTarEntryRejectsWriteThroughSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	header := &tar.Header{Name: "link/payload", Typeflag: tar.TypeReg, Mode: 0o644}
	if err := extractTarEntry(root, header, strings.NewReader("payload")); err == nil {
		t.Fatal("extractTarEntry accepted write through symlink")
	}
}

func zipArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
