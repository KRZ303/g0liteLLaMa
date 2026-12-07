package runtimeinstaller

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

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
	incomplete, err := installer.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := findCandidate(t, incomplete, "macos-arm64"); got.Installed || got.Selected || got.Diagnostic == "" {
		t.Fatalf("empty runtime target reported installed: %#v", got)
	}
	if err := os.WriteFile(filepath.Join(target, "llama-server"), []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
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
	if got.Platform != "darwin/arm64" || got.Version != managedLlamaRelease || got.UpdateState != "update-needed" {
		t.Fatalf("platform/version/update = %q/%q/%q", got.Platform, got.Version, got.UpdateState)
	}
}

func TestLiteRTCandidatesMatchPublishedAPIWheels(t *testing.T) {
	for _, test := range []struct {
		goos string
		arch string
		key  string
	}{
		{goos: "darwin", arch: "arm64", key: "litert-macos-arm64"},
		{goos: "darwin", arch: "amd64"},
		{goos: "linux", arch: "amd64", key: "litert-linux-x64"},
		{goos: "linux", arch: "arm64", key: "litert-linux-arm64"},
		{goos: "windows", arch: "amd64", key: "litert-win-x64"},
		{goos: "windows", arch: "arm64"},
	} {
		t.Run(test.goos+"/"+test.arch, func(t *testing.T) {
			candidates, err := New(Config{
				Root: t.TempDir(), GOOS: test.goos, GOARCH: test.arch,
			}).List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var got []Candidate
			for _, candidate := range candidates {
				if candidate.Kind == KindLiteRT {
					got = append(got, candidate)
				}
			}
			if test.key == "" {
				if len(got) != 0 {
					t.Fatalf("LiteRT candidates = %#v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Key != test.key || got[0].SourcePackage != "litert-lm==0.20.0" {
				t.Fatalf("LiteRT candidates = %#v, want %q at 0.20.0", got, test.key)
			}
		})
	}
}

func TestSelectAndDeleteOnlyTouchLocalRuntimeRoot(t *testing.T) {
	root := t.TempDir()
	installer := New(Config{Root: root, GOOS: "darwin", GOARCH: "arm64"})
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "llama-server"), []byte("fixture"), 0o755); err != nil {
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
	root := filepath.Join(t.TempDir(), "runtime folder")
	llamaRoot := filepath.Join(root, "llama-runtimes")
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
	if candidate.TargetFolder != filepath.Join(llamaRoot, "llama-macos-arm64") {
		t.Fatalf("install target = %q, want saved runtime folder", candidate.TargetFolder)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(llamaRoot, ".selected"))); got != "llama-macos-arm64" {
		t.Fatalf("selected marker = %q", got)
	}
}

func TestInstallPinnedLlamaOpenVINOIncludesRuntimeDLLs(t *testing.T) {
	root := t.TempDir()
	llama := zipArchive(t, map[string]string{"llama-server.exe": "server"})
	openvino := zipArchive(t, map[string]string{
		"openvino/libs/openvino.dll": "dll",
		"openvino/libs/plugins.xml":  "plugins",
		"openvino/__init__.py":       "python payload",
	})
	llamaSum := sha256.Sum256(llama)
	openVINOSum := sha256.Sum256(openvino)
	firstProgress := make(chan struct{})
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/llama-b9999-bin-win-openvino-2026.2.1-x64.zip":
			w.Header().Set("Content-Length", strconv.Itoa(len(llama)))
			_, _ = w.Write(llama[:len(llama)/2])
			w.(http.Flusher).Flush()
			select {
			case <-firstProgress:
				_, _ = w.Write(llama[len(llama)/2:])
			case <-r.Context().Done():
			}
		case "/pypi/openvino/2026.2.1/json":
			fmt.Fprintf(w, `{"urls":[{"filename":"openvino-2026.2.1-cp311-cp311-win_amd64.whl","url":%q,"digests":{"sha256":%q}}]}`,
				server.URL+"/openvino.whl", hex.EncodeToString(openVINOSum[:]))
		case "/openvino.whl":
			_, _ = w.Write(openvino)
			w.(http.Flusher).Flush()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	installer := New(Config{
		Root:               root,
		GOOS:               "windows",
		GOARCH:             "amd64",
		OpenVINOPackageURL: server.URL + "/pypi/openvino",
		Definitions: []Definition{{
			Key: "win-openvino-x64", Kind: KindLlamaCPP, Backend: "openvino", Label: "Windows x64 OpenVINO",
			Folder: "llama-win-openvino-x64", Archive: "zip",
			URL: server.URL + "/llama-b9999-bin-win-openvino-2026.2.1-x64.zip", SHA256: hex.EncodeToString(llamaSum[:]),
			PlatformOS: "windows", PlatformArch: "amd64", OpenVINORuntime: true,
		}},
	})

	var updates []InstallProgress
	var observedPartial bool
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	candidate, err := installer.InstallWithProgress(ctx, "win-openvino-x64", func(progress InstallProgress) {
		updates = append(updates, progress)
		if !observedPartial && strings.HasPrefix(progress.Message, "Downloading llama-") && progress.Percent > 0 && progress.Percent < 99 {
			observedPartial = true
			close(firstProgress)
		}
	})
	if err != nil {
		t.Fatalf("install pinned OpenVINO runtime: %v", err)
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
	var observedUnknown bool
	for _, update := range updates {
		if update.Percent >= 100 {
			t.Fatalf("premature completion: %+v", update)
		}
		if strings.HasPrefix(update.Message, "Downloading openvino.whl · ") && update.Indeterminate {
			observedUnknown = true
		}
	}
	if !observedPartial || !observedUnknown {
		t.Fatalf("missing streaming progress: %+v", updates)
	}
	for _, phase := range []string{"Verifying llama-", "Extracting llama-", "Verifying openvino.whl", "Extracting openvino.whl", "Finalizing runtime installation"} {
		observed := false
		for _, update := range updates {
			observed = observed || update.Indeterminate && strings.HasPrefix(update.Message, phase)
		}
		if !observed {
			t.Fatalf("missing phase %q: %+v", phase, updates)
		}
	}
}

func TestCancelLlamaInstallWhileDownloading(t *testing.T) {
	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial archive"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	installer := New(Config{Root: root, GOOS: "windows", GOARCH: "amd64", Definitions: []Definition{{
		Key: "win-cpu-x64", Kind: KindLlamaCPP, Backend: "cpu", Folder: "llama-win-cpu-x64", Archive: "zip",
		PlatformOS: "windows", PlatformArch: "amd64", URL: server.URL + "/llama.zip",
	}}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := installer.InstallWithProgress(ctx, "win-cpu-x64", func(progress InstallProgress) {
		if strings.HasPrefix(progress.Message, "Downloading llama.zip · ") {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("install error = %v, want context cancellation", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "llama-runtimes"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("cancelled install left files: %v, error: %v", entries, err)
	}
}

func TestDefaultLlamaDefinitionsPinOneReleaseForEveryPlatform(t *testing.T) {
	prefix := "https://github.com/ggml-org/llama.cpp/releases/download/" + managedLlamaRelease + "/"
	platforms := map[string]int{}
	for _, def := range defaultDefinitions() {
		if def.Kind != KindLlamaCPP {
			continue
		}
		platforms[def.PlatformOS+"/"+def.PlatformArch]++
		archives := append([]Archive{{URL: def.URL, SHA256: def.SHA256, Archive: def.Archive}}, def.Extras...)
		for _, archive := range archives {
			if !strings.HasPrefix(archive.URL, prefix) {
				t.Fatalf("%s archive %q is not pinned to %s", def.Key, archive.URL, managedLlamaRelease)
			}
			if len(archive.SHA256) != 64 || strings.Trim(archive.SHA256, "0123456789abcdef") != "" {
				t.Fatalf("%s archive %q has invalid SHA-256 %q", def.Key, archive.URL, archive.SHA256)
			}
		}
	}
	for _, platform := range []string{"darwin/arm64", "darwin/amd64", "windows/amd64", "windows/arm64", "linux/amd64", "linux/arm64"} {
		if platforms[platform] == 0 {
			t.Fatalf("no pinned llama.cpp runtime for %s: %v", platform, platforms)
		}
	}
}

func TestInstallLlamaFlattensCompanionLibrariesAndRecordsRelease(t *testing.T) {
	root := t.TempDir()
	server := tarGzArchive(t, map[string]string{"llama-b1/llama-server": "server"})
	cudart := tarGzArchive(t, map[string]string{"cudart-llama-b1/libcublas.so.12": "cublas"})
	serverSum := sha256.Sum256(server)
	cudartSum := sha256.Sum256(cudart)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/llama.tar.gz":
			_, _ = w.Write(server)
		case "/cudart.tar.gz":
			_, _ = w.Write(cudart)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(httpServer.Close)
	installer := New(Config{Root: root, GOOS: "linux", GOARCH: "amd64", Definitions: []Definition{{
		Key: "linux-cuda12-x64", Kind: KindLlamaCPP, Backend: "cuda12", Label: "Linux CUDA",
		Folder: "llama-linux-cuda-12.8-x64", Archive: "tar.gz", PlatformOS: "linux", PlatformArch: "amd64",
		URL: httpServer.URL + "/llama.tar.gz", SHA256: hex.EncodeToString(serverSum[:]),
		Extras: []Archive{{URL: httpServer.URL + "/cudart.tar.gz", SHA256: hex.EncodeToString(cudartSum[:]), Archive: "tar.gz", Flatten: true}},
	}}})

	candidate, err := installer.Install(context.Background(), "linux-cuda12-x64")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if got := readFile(t, filepath.Join(candidate.TargetFolder, "llama-b1", "libcublas.so.12")); got != "cublas" {
		t.Fatalf("companion library = %q, want next to llama-server", got)
	}
	if _, err := os.Stat(filepath.Join(candidate.TargetFolder, "cudart-llama-b1")); !os.IsNotExist(err) {
		t.Fatalf("companion top-level directory left behind: %v", err)
	}
	if candidate.Version != managedLlamaRelease || candidate.UpdateState != "current" {
		t.Fatalf("version/update = %q/%q, want %s/current", candidate.Version, candidate.UpdateState, managedLlamaRelease)
	}
	if candidate.ReleaseVersion != managedLlamaVersion {
		t.Fatalf("release version = %q, want %q", candidate.ReleaseVersion, managedLlamaVersion)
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

func TestInstallKeepsCommittedRuntimeWhenBackupCleanupFails(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	oldExe := filepath.Join(target, "bin", "llama-server")
	if err := os.MkdirAll(filepath.Dir(oldExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldExe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := llamaTarGz(t)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(server.Close)
	installer := New(Config{
		Root:   root,
		GOOS:   "darwin",
		GOARCH: "arm64",
		CleanupBackup: func(string) error {
			return errors.New("cleanup denied")
		},
		Definitions: []Definition{{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Folder: "llama-macos-arm64",
			URL: server.URL, SHA256: "sha256:" + hex.EncodeToString(sum[:]), Archive: "tar.gz",
			PlatformOS: "darwin", PlatformArch: "arm64",
		}},
	})

	candidate, err := installer.Install(context.Background(), "macos-arm64")
	if err != nil {
		t.Fatalf("install reported committed cleanup failure: %v", err)
	}
	if got := readFile(t, oldExe); got != "server" {
		t.Fatalf("runtime content = %q, want committed replacement", got)
	}
	if !strings.Contains(candidate.Diagnostic, "cleanup denied") {
		t.Fatalf("diagnostic = %q, want cleanup warning", candidate.Diagnostic)
	}
	candidates, listErr := installer.List(context.Background())
	if listErr != nil {
		t.Fatal(listErr)
	}
	if diagnostic := findCandidate(t, candidates, candidate.Key).Diagnostic; !strings.Contains(diagnostic, "cleanup denied") {
		t.Fatalf("listed diagnostic = %q, want cleanup warning", diagnostic)
	}
	matches, globErr := filepath.Glob(filepath.Join(root, "llama-runtimes", ".llama-macos-arm64.old-*"))
	if globErr != nil || len(matches) != 1 {
		t.Fatalf("obsolete backup matches = %v, err = %v", matches, globErr)
	}
	restarted := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64",
		Definitions: []Definition{{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Folder: "llama-macos-arm64",
			URL: server.URL, SHA256: "sha256:" + hex.EncodeToString(sum[:]), Archive: "tar.gz",
			PlatformOS: "darwin", PlatformArch: "arm64",
		}},
	})
	restartedCandidates, err := restarted.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	restartedDiagnostic := findCandidate(t, restartedCandidates, candidate.Key).Diagnostic
	if !strings.Contains(restartedDiagnostic, "obsolete backup") || !strings.Contains(restartedDiagnostic, filepath.Base(matches[0])) {
		t.Fatalf("restarted diagnostic = %q, want durable obsolete-backup warning", restartedDiagnostic)
	}
}

func TestInstallCancellationAfterCommitReturnsSuccessAndPersistsSelection(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "llama-runtimes", "llama-macos-arm64")
	oldExe := filepath.Join(target, "bin", "llama-server")
	if err := os.MkdirAll(filepath.Dir(oldExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldExe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := llamaTarGz(t)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(context.Background())
	installer := New(Config{
		Root:   root,
		GOOS:   "darwin",
		GOARCH: "arm64",
		CleanupBackup: func(string) error {
			cancel()
			return errors.New("cleanup denied after commit")
		},
		Definitions: []Definition{{
			Key: "macos-arm64", Kind: KindLlamaCPP, Backend: "metal", Folder: "llama-macos-arm64",
			URL: server.URL, SHA256: "sha256:" + hex.EncodeToString(sum[:]), Archive: "tar.gz",
			PlatformOS: "darwin", PlatformArch: "arm64",
		}},
	})

	candidate, err := installer.Install(ctx, "macos-arm64")
	if err != nil {
		t.Fatalf("install after commit: %v", err)
	}
	if !candidate.Installed || !candidate.Selected {
		t.Fatalf("candidate installed/selected = %v/%v, want true/true", candidate.Installed, candidate.Selected)
	}
	if !strings.Contains(candidate.Diagnostic, "cleanup denied after commit") {
		t.Fatalf("diagnostic = %q, want retained cleanup failure", candidate.Diagnostic)
	}
	if got := readFile(t, oldExe); got != "server" {
		t.Fatalf("runtime = %q, want committed replacement", got)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(root, "llama-runtimes", ".selected"))); got != "llama-macos-arm64" {
		t.Fatalf("selected marker = %q, want committed runtime", got)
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

func TestListLiteRTDoesNotRequireExternalUV(t *testing.T) {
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
	if len(got.MissingPrerequisites) != 0 {
		t.Fatalf("missing prerequisites = %#v", got.MissingPrerequisites)
	}
	if !strings.HasSuffix(got.TargetFolder, filepath.Join("litert-runtimes", "litert-macos-arm64")) {
		t.Fatalf("target folder = %q", got.TargetFolder)
	}
	if got := installer.UVState(); got != "first-install" {
		t.Fatalf("uv state = %q, want first-install", got)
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
	contract, source, _ := testLiteRTCompatibilityContract(t)
	var sawToolDir bool
	var sawBinDir bool
	var binDir string
	installer := New(Config{
		Root:                root,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		LiteRTCompatibility: contract,
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(ctx context.Context, path string, args []string, env []string) error {
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_DIR=") && strings.HasSuffix(item, string(filepath.Separator)+"tool") {
					sawToolDir = true
				}
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") && strings.HasSuffix(item, string(filepath.Separator)+"bin") {
					sawBinDir = true
					binDir = strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
				}
			}
			if path != "/bin/uv" || strings.Join(args, " ") != "tool install --force --python 3.14.10 --with litert-lm-api==0.20.0 --with litert-lm-builder==0.20.0 --with ai-edge-litert==2.2.0 --with sentencepiece==0.2.2 litert-lm==0.20.0" {
				t.Fatalf("command = %s %v", path, args)
			}
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("bin"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, filepath.Dir(binDir), source)
			return nil
		},
		InspectCommand: func(_ context.Context, _ string, args []string, _ []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "litert-lm, version 0.20.0\n", nil
			}
			return "litert-lm-api=0.20.0\nlitert-lm-builder=0.20.0\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
		},
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatalf("install: %v", err)
	}
	if !sawToolDir || !sawBinDir {
		t.Fatalf("uv local env missing: tool=%v bin=%v", sawToolDir, sawBinDir)
	}
	selected, err := installer.SelectedLiteRT(context.Background())
	if err != nil || selected.Executable == "" {
		t.Fatalf("selected managed runtime = %#v, %v", selected, err)
	}
}

func TestValidateLiteRTAllowsColdStartBeyondThreeSeconds(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	if err := recordLiteRTIntegrity(target, contract); err != nil {
		t.Fatal(err)
	}
	calls := 0
	installer := New(Config{
		Root:                t.TempDir(),
		GOOS:                "darwin",
		GOARCH:              "arm64",
		LiteRTCompatibility: contract,
		InspectCommand: func(ctx context.Context, _ string, args []string, _ []string) (string, error) {
			calls++
			if len(args) == 1 && args[0] == "--version" {
				timer := time.NewTimer(3100 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-timer.C:
					return "litert-lm, version 0.20.0\n", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			return "litert-lm-api=0.20.0\nlitert-lm-builder=0.20.0\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
		},
	})
	if err := installer.validateLiteRT(context.Background(), target, false, liteRTInstallValidationTimeout); err != nil {
		t.Fatalf("validate cold runtime: %v", err)
	}
	if calls != 2 {
		t.Fatalf("inspect calls = %d, want 2", calls)
	}
}

func TestValidateLiteRTWindowsComponentVersionsUseCRLF(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	if err := recordLiteRTIntegrity(target, contract); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		GOOS:                "windows",
		GOARCH:              "amd64",
		LiteRTCompatibility: contract,
		InspectCommand: func(ctx context.Context, path string, args []string, env []string) (string, error) {
			output, err := validLiteRTInspectCommand(ctx, path, args, env)
			return strings.ReplaceAll(output, "\n", "\r\n"), err
		},
	})
	if err := installer.validateLiteRT(t.Context(), target, false, liteRTInstallValidationTimeout); err != nil {
		t.Fatalf("validate Windows runtime: %v", err)
	}
}

func TestListCachesFailedLiteRTValidation(t *testing.T) {
	definition := Definition{
		Key: "litert-test", Kind: KindLiteRT, Folder: "test", PlatformOS: "windows", PlatformArch: "amd64",
	}
	checks := 0
	installer := New(Config{
		Root: t.TempDir(), GOOS: "windows", GOARCH: "amd64",
		Definitions: []Definition{definition},
		InspectCommand: func(ctx context.Context, path string, args []string, env []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				checks++
				return validLiteRTInspectCommand(ctx, path, args, env)
			}
			return "", errors.New("components could not be read")
		},
	})
	target := installer.targetFolder(definition)
	if err := os.MkdirAll(filepath.Join(target, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	list := func() {
		t.Helper()
		candidates, err := installer.List(t.Context())
		if err != nil || len(candidates) != 1 {
			t.Fatalf("list runtimes = %#v, %v", candidates, err)
		}
		if got := candidates[0]; got.Installed || !strings.Contains(got.Diagnostic, "components could not be read") {
			t.Fatalf("invalid runtime = %#v", got)
		}
	}
	list()
	list()
	if checks != 1 {
		t.Fatalf("LiteRT checks = %d, want 1", checks)
	}
	if err := os.WriteFile(filepath.Join(target, "bin", "litert-lm.exe"), []byte("updated"), 0o600); err != nil {
		t.Fatal(err)
	}
	list()
	if checks != 2 {
		t.Fatalf("checks after fingerprint changed = %d, want 2", checks)
	}
	if _, err := installer.Select(t.Context(), definition.Key); err == nil {
		t.Fatal("selected an invalid runtime")
	}
	if checks != 3 {
		t.Fatalf("checks after selection attempt = %d, want 3", checks)
	}
}

func TestInstallLiteRTUsesFinalPathsInGeneratedLauncher(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	legacyTarget := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	var target string
	installer := New(Config{
		Root:                root,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		LiteRTCompatibility: contract,
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			var toolDir, binDir string
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_DIR=") {
					toolDir = strings.TrimPrefix(item, "UV_TOOL_DIR=")
				}
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir = strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
				}
			}
			target = filepath.Dir(toolDir)
			if binDir != filepath.Join(target, "bin") || target == legacyTarget {
				return fmt.Errorf("uv paths = %q, %q; want one immutable generation", toolDir, binDir)
			}
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("#!"+filepath.Join(toolDir, "litert-lm", "bin", "python")+"\n"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return nil
		},
		InspectCommand: validLiteRTInspectCommand,
	})

	candidate, err := installer.Install(context.Background(), "litert-macos-arm64")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	selected, err := installer.SelectedLiteRT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	launcher := readFile(t, selected.Executable)
	if filepath.Dir(filepath.Dir(selected.Executable)) != target || !strings.Contains(launcher, target) {
		t.Fatalf("launcher = %q, want final runtime path", launcher)
	}
	if candidate.TargetFolder != legacyTarget {
		t.Fatalf("public target folder = %q, want stable %q", candidate.TargetFolder, legacyTarget)
	}
}

func TestInstallLiteRTPreservesLegacyMutableRuntime(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyProof := filepath.Join(legacy, "legacy-0.14.txt")
	if err := os.WriteFile(legacyProof, []byte("preserve"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte("litert-macos-arm64\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	contract, source, _ := testLiteRTCompatibilityContract(t)
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			target, binDir := liteRTFixturePaths(t, env)
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("new"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return nil
		},
		InspectCommand: validLiteRTInspectCommand,
	})
	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, legacyProof); got != "preserve" {
		t.Fatalf("legacy runtime proof = %q, want preserved 0.14 layout", got)
	}
}

func TestManagedLiteRTSelectionResolvesOneCompleteGeneration(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			target, binDir := liteRTFixturePaths(t, env)
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("bin"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return nil
		},
		InspectCommand: validLiteRTInspectCommand,
	})
	candidate, err := installer.Install(context.Background(), "litert-macos-arm64")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := installer.SelectedLiteRT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(selected.Executable) != "litert-lm" {
		t.Fatalf("selected executable = %q", selected.Executable)
	}
	generation := filepath.Dir(filepath.Dir(selected.Executable))
	receiptInfo, receiptErr := os.Stat(selected.Identity.GenerationReceipt.Path)
	expectedReceiptInfo, expectedReceiptErr := os.Stat(filepath.Join(generation, liteRTCompleteMarker))
	if selected.Identity.Candidate != candidate.Key || selected.Identity.Generation == "" ||
		receiptErr != nil || expectedReceiptErr != nil || !os.SameFile(receiptInfo, expectedReceiptInfo) ||
		selected.Identity.PatchedEngine.Path == "" || selected.Identity.CompatibilityReceipt.Path == "" ||
		selected.Identity.GenerationReceipt.SHA256 == "" || selected.Identity.PatchedEngine.SHA256 == "" ||
		selected.Identity.CompatibilityReceipt.SHA256 == "" || selected.Identity.RuntimeVersion != "0.20.0" ||
		selected.Identity.APIVersion != "0.20.0" || selected.Identity.BuilderVersion != "0.20.0" {
		t.Fatalf("selected immutable identity = %#v", selected.Identity)
	}
	if generation == candidate.TargetFolder || filepath.Dir(generation) != filepath.Join(root, "litert-runtimes", liteRTGenerationRoot, candidate.Key) {
		t.Fatalf("generation path leaked through public candidate: %#v", candidate)
	}
	publicCandidate, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(publicCandidate, []byte(liteRTGenerationRoot)) {
		t.Fatalf("generation path leaked through public candidate JSON: %s", publicCandidate)
	}
	if _, err := os.Stat(filepath.Join(generation, liteRTCompleteMarker)); err != nil {
		t.Fatalf("complete generation marker: %v", err)
	}
}

func TestSelectLiteRTSyncsActivationDirectory(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	target := writeLiteRTGenerationSelectionFixture(t, root, "litert-macos-arm64")
	if err := os.Remove(filepath.Join(root, "litert-runtimes", ".selected")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "bin", "litert-lm"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, target, source)
	if err := recordLiteRTIntegrity(target, contract); err != nil {
		t.Fatal(err)
	}
	var synced []string
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		InspectCommand: validLiteRTInspectCommand,
		SyncDirectory: func(path string) error {
			synced = append(synced, path)
			return nil
		},
	})

	candidate, err := installer.Select(context.Background(), "litert-macos-arm64")
	if err != nil {
		t.Fatal(err)
	}
	if !candidate.Selected {
		t.Fatalf("selected candidate = %#v", candidate)
	}
	want := []string{filepath.Join(root, "litert-runtimes")}
	if !reflect.DeepEqual(synced, want) {
		t.Fatalf("synced directories = %v, want %v", synced, want)
	}
}

func TestLiteRTCleanupDiagnosticSurvivesInstallerRestart(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	obsolete := writeLiteRTGenerationSelectionFixture(t, root, "litert-macos-arm64")
	contract, source, _ := testLiteRTCompatibilityContract(t)
	if err := os.MkdirAll(filepath.Join(legacy, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "bin", "litert-lm"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, legacy, source)
	if err := recordLiteRTIntegrity(legacy, contract); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte("litert-macos-arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var lifecycle []string
	config := Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		SyncDirectory: func(path string) error {
			if path != filepath.Join(root, "litert-runtimes") {
				t.Fatalf("sync path = %q", path)
			}
			lifecycle = append(lifecycle, "sync")
			return nil
		},
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			target, binDir := liteRTFixturePaths(t, env)
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("new"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return nil
		},
		InspectCommand: validLiteRTInspectCommand,
		CleanupBackup: func(path string) error {
			lifecycle = append(lifecycle, "cleanup")
			if path == legacy {
				t.Fatalf("cleanup attempted to remove preserved legacy runtime %q", path)
			}
			if path == obsolete {
				return errors.New("cleanup denied")
			}
			return os.RemoveAll(path)
		},
	}
	candidate, err := New(config).Install(context.Background(), "litert-macos-arm64")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(candidate.Diagnostic, "cleanup denied") {
		t.Fatalf("install diagnostic = %q", candidate.Diagnostic)
	}
	if strings.Contains(candidate.Diagnostic, liteRTGenerationRoot) || strings.Contains(candidate.Diagnostic, root) {
		t.Fatalf("public diagnostic exposes runtime storage: %q", candidate.Diagnostic)
	}
	if strings.Join(lifecycle, ",") != "sync,cleanup" {
		t.Fatalf("selection lifecycle = %v, want sync before cleanup", lifecycle)
	}
	candidates, err := New(config).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	listed := findCandidate(t, candidates, candidate.Key)
	if !listed.Installed || !listed.Selected || !strings.Contains(listed.Diagnostic, "cleanup denied") {
		t.Fatalf("restarted installer candidate = %#v", listed)
	}
}

func TestSelectedLiteRTRejectsLegacyMutableSelection(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	legacy := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	if err := os.MkdirAll(filepath.Join(legacy, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "bin", "litert-lm"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, legacy, source)
	if err := recordLiteRTIntegrity(legacy, contract); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte("litert-macos-arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		InspectCommand: validLiteRTInspectCommand,
	})
	if _, err := installer.SelectedLiteRT(context.Background()); err == nil || !strings.Contains(err.Error(), "legacy mutable") {
		t.Fatalf("SelectedLiteRT error = %v, want legacy mutable selection rejection", err)
	}
}

func TestSelectLiteRTRejectsCompatibleMutableLayout(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	legacy := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	if err := os.MkdirAll(filepath.Join(legacy, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "bin", "litert-lm"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, legacy, source)
	if err := recordLiteRTIntegrity(legacy, contract); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "litert-runtimes", ".selected")
	if err := os.WriteFile(selected, []byte("litert-macos-arm64\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		InspectCommand: validLiteRTInspectCommand,
	})
	if _, err := installer.Select(context.Background(), "litert-macos-arm64"); err == nil || !strings.Contains(err.Error(), "immutable generation") {
		t.Fatalf("Select error = %v, want immutable generation rejection", err)
	}
	if got := readFile(t, selected); got != "litert-macos-arm64\n" {
		t.Fatalf("selected marker = %q, want unchanged legacy marker", got)
	}
}

func TestListReportsLegacyMutableLiteRTAsUpdateNeeded(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	if err := os.MkdirAll(filepath.Join(legacy, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "bin", "litert-lm"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte("litert-macos-arm64\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64",
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand: func(_ context.Context, _ string, _ []string, _ []string) (string, error) {
			return "litert-lm, version 0.14.0\n", nil
		},
	})
	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	candidate := findCandidate(t, candidates, "litert-macos-arm64")
	if candidate.Installed || candidate.Selected || candidate.UpdateState != "update-needed" {
		t.Fatalf("legacy candidate = %#v, want present unselected update-needed runtime", candidate)
	}
}

func TestListRejectsInvalidLiteRTSelectionMarkers(t *testing.T) {
	for name, marker := range map[string]string{
		"malformed JSON": "{\n",
		"unknown marker": "unknown-runtime\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "litert-runtimes"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), []byte(marker), 0o600); err != nil {
				t.Fatal(err)
			}
			installer := New(Config{
				Root: root, GOOS: "darwin", GOARCH: "arm64",
				LookupPath: func(string) (string, error) { return "/bin/uv", nil },
			})
			if _, err := installer.List(context.Background()); err == nil {
				t.Fatalf("List accepted invalid selection marker %q", marker)
			}
		})
	}
}

func TestInstallLiteRTFailureRestoresRuntimeAndSelection(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	oldLauncher := filepath.Join(target, "bin", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(oldLauncher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldLauncher, []byte("old runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "litert-runtimes", ".selected")
	selection := []byte("another-runtime\n")
	if err := os.WriteFile(selected, selection, 0o644); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root:       root,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir := strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
					if err := os.MkdirAll(binDir, 0o755); err != nil {
						return err
					}
					if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("partial runtime"), 0o755); err != nil {
						return err
					}
				}
			}
			return errors.New("uv install failed")
		},
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err == nil || !strings.Contains(err.Error(), "uv install failed") {
		t.Fatalf("install error = %v, want uv failure", err)
	}
	if got := readFile(t, oldLauncher); got != "old runtime" {
		t.Fatalf("runtime = %q, want restored old runtime", got)
	}
	gotSelection, err := os.ReadFile(selected)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotSelection, selection) {
		t.Fatalf("selection = %q, want %q", gotSelection, selection)
	}
}

func TestInstallLiteRTCancellationBeforeCommitRestoresRuntimeAndSelection(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	target := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	oldLauncher := filepath.Join(target, "bin", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(oldLauncher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldLauncher, []byte("old runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "litert-runtimes", ".selected")
	selection := []byte("another-runtime\n")
	if err := os.WriteFile(selected, selection, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	installer := New(Config{
		Root:                root,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		LiteRTCompatibility: contract,
		LookupPath:          func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			defer cancel()
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir := strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
					if err := os.MkdirAll(binDir, 0o755); err != nil {
						return err
					}
					if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("new runtime"), 0o755); err != nil {
						return err
					}
					writeLiteRTEngineFixture(t, filepath.Dir(binDir), source)
					return nil
				}
			}
			return errors.New("UV_TOOL_BIN_DIR missing")
		},
		InspectCommand: validLiteRTInspectCommand,
	})

	if _, err := installer.Install(ctx, "litert-macos-arm64"); !errors.Is(err, context.Canceled) {
		t.Fatalf("install error = %v, want context cancellation", err)
	}
	if got := readFile(t, oldLauncher); got != "old runtime" {
		t.Fatalf("runtime = %q, want restored old runtime", got)
	}
	gotSelection, err := os.ReadFile(selected)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotSelection, selection) {
		t.Fatalf("selection = %q, want %q", gotSelection, selection)
	}
}

func TestInstallLiteRTSelectionFailureRestoresRuntime(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	oldLauncher := filepath.Join(target, "bin", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(oldLauncher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldLauncher, []byte("old runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "litert-runtimes", ".selected"), 0o755); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root:       root,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir := strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
					if err := os.MkdirAll(binDir, 0o755); err != nil {
						return err
					}
					return os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("new runtime"), 0o755)
				}
			}
			return errors.New("UV_TOOL_BIN_DIR missing")
		},
		InspectCommand: validLiteRTInspectCommand,
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err == nil {
		t.Fatal("install with unwritable selection target succeeded")
	}
	if got := readFile(t, oldLauncher); got != "old runtime" {
		t.Fatalf("runtime = %q, want restored old runtime", got)
	}
}

func TestInstallLiteRTValidatesPinnedComponentsBeforeAtomicUpgrade(t *testing.T) {
	root := t.TempDir()
	const key = "litert-macos-arm64"
	oldTarget := writeLiteRTGenerationSelectionFixture(t, root, key)
	oldReceipt := filepath.Join(oldTarget, liteRTCompleteMarker)
	previous := `{"schemaVersion":1,"candidate":"litert-macos-arm64","version":"0.19.2"}` + "\n"
	if err := os.WriteFile(oldReceipt, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "litert-runtimes", ".selected")
	oldSelection := readFile(t, selected)
	contract, source, _ := testLiteRTCompatibilityContract(t)
	invalidComponents := true

	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, args []string, env []string) error {
			got := strings.Join(args, " ")
			want := "tool install --force --python 3.14.10 --with litert-lm-api==0.20.0 --with litert-lm-builder==0.20.0 --with ai-edge-litert==2.2.0 --with sentencepiece==0.2.2 litert-lm==0.20.0"
			if got != want {
				t.Fatalf("install arguments = %q, want %q", got, want)
			}
			target, binDir := liteRTFixturePaths(t, env)
			if target == oldTarget || filepath.Dir(target) != filepath.Dir(oldTarget) {
				t.Fatalf("UV_TOOL_BIN_DIR = %q, want new immutable generation", binDir)
			}
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("bin"), 0o755)
		},
		InspectCommand: func(ctx context.Context, path string, args []string, env []string) (string, error) {
			if invalidComponents && args[0] == "-c" {
				return "litert-lm-api=0.16.1\nlitert-lm-builder=0.20.0\n", nil
			}
			return validLiteRTInspectCommand(ctx, path, args, env)
		},
	})

	if _, err := installer.Install(t.Context(), key); err == nil || !strings.Contains(err.Error(), "litert-lm-api") {
		t.Fatalf("install error = %v, want mismatched litert-lm-api version", err)
	}
	if readFile(t, oldReceipt) != previous || readFile(t, selected) != oldSelection {
		t.Fatal("failed upgrade changed the previous generation or selection")
	}
	candidates, err := installer.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if candidate := findCandidate(t, candidates, key); candidate.UpdateState != "update-needed" {
		t.Fatalf("candidate = %#v, want pending upgrade", candidate)
	}

	invalidComponents = false
	candidate, err := installer.Install(t.Context(), key)
	if err != nil || !candidate.Installed || !candidate.Selected || candidate.UpdateState != "current" {
		t.Fatalf("retry candidate = %#v, %v, want current selection", candidate, err)
	}
	runtime, err := installer.SelectedLiteRT(t.Context())
	if err != nil || runtime.Identity.RuntimeVersion != "0.20.0" || readFile(t, selected) == oldSelection {
		t.Fatalf("selected runtime = %#v, %v, want new 0.20.0 generation", runtime, err)
	}
}

func TestInstallLiteRTInspectsEachPinnedComponentOnce(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	counts := map[string]int{}
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir := strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
					if err := os.MkdirAll(binDir, 0o755); err != nil {
						return err
					}
					writeLiteRTEngineFixture(t, filepath.Dir(binDir), source)
					return nil
				}
			}
			return errors.New("UV_TOOL_BIN_DIR missing")
		},
		InspectCommand: func(_ context.Context, _ string, args []string, _ []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				counts["litert-lm"]++
				return "litert-lm, version 0.20.0\n", nil
			}
			script := strings.Join(args, " ")
			versions := []string{}
			for _, component := range []string{"litert-lm", "litert-lm-api", "litert-lm-builder", "ai-edge-litert", "sentencepiece"} {
				if strings.Contains(script, "'"+component+"'") {
					counts[component]++
					version := map[string]string{"ai-edge-litert": "2.2.0", "sentencepiece": "0.2.2"}[component]
					versions = append(versions, component+"="+firstNonEmpty(version, "0.20.0"))
				}
			}
			return strings.Join(versions, "\n") + "\n", nil
		},
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, component := range []string{"litert-lm", "litert-lm-api", "litert-lm-builder"} {
		if counts[component] != 1 {
			t.Fatalf("%s inspection count = %d, want 1; all counts = %#v", component, counts[component], counts)
		}
	}
	t.Logf("component inspection counts: %#v", counts)
}

func TestListCachesBoundedLiteRTComponentValidation(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	inspections := 0
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			target, binDir := liteRTFixturePaths(t, env)
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("bin"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return nil
		},
		InspectCommand: func(ctx context.Context, _ string, args []string, _ []string) (string, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("LiteRT inspection has no deadline")
			}
			inspections++
			if len(args) == 1 && args[0] == "--version" {
				return "litert-lm, version 0.20.0\n", nil
			}
			return "litert-lm-api=0.20.0\nlitert-lm-builder=0.20.0\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
		},
	})
	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err != nil {
		t.Fatal(err)
	}
	inspections = 0
	for range 2 {
		if _, err := installer.List(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if inspections != 2 {
		t.Fatalf("component inspections = %d, want 2 from one cached validation", inspections)
	}
}

func TestInstallLiteRTRecordsUnmodifiedSourcesBeforeCommit(t *testing.T) {
	root := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			target, binDir := liteRTFixturePaths(t, env)
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("bin"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, target, source)
			return nil
		},
		InspectCommand: validLiteRTInspectCommand,
	})

	candidate, err := installer.Install(context.Background(), "litert-macos-arm64")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	selected, err := installer.SelectedLiteRT(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	engine, _, err := findManagedLiteRTEngine(filepath.Dir(filepath.Dir(selected.Executable)), "litert_lm/engine.py")
	if err != nil {
		t.Fatal(err)
	}
	if got := mustReadBytes(t, engine); !bytes.Equal(got, source) {
		t.Fatalf("installed engine = %q, want %q", got, source)
	}
	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	listed := findCandidate(t, candidates, candidate.Key)
	if !listed.Installed || !listed.Selected {
		t.Fatalf("listed candidate = %#v, want installed and selected", listed)
	}
}

func TestInstallLiteRTSourceMismatchRestoresRuntimeAndSelection(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	oldLauncher := filepath.Join(target, "bin", "litert-lm")
	if err := os.MkdirAll(filepath.Dir(oldLauncher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldLauncher, []byte("old runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "litert-runtimes", ".selected")
	selection := []byte("another-runtime\n")
	if err := os.WriteFile(selected, selection, 0o644); err != nil {
		t.Fatal(err)
	}
	contract, _, _ := testLiteRTCompatibilityContract(t)
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			fixtureTarget, binDir := liteRTFixturePaths(t, env)
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("new runtime"), 0o755); err != nil {
				return err
			}
			writeLiteRTEngineFixture(t, fixtureTarget, []byte("unexpected source\n"))
			return nil
		},
		InspectCommand: validLiteRTInspectCommand,
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err == nil || !strings.Contains(err.Error(), "source SHA-256") {
		t.Fatalf("install error = %v, want exact source rejection", err)
	}
	if got := readFile(t, oldLauncher); got != "old runtime" {
		t.Fatalf("runtime = %q, want restored old runtime", got)
	}
	if got := mustReadBytes(t, selected); !bytes.Equal(got, selection) {
		t.Fatalf("selection = %q, want %q", got, selection)
	}
}

func TestListAndSelectRejectStaleLiteRTRuntime(t *testing.T) {
	root := t.TempDir()
	target := writeLiteRTGenerationSelectionFixture(t, root, "litert-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root:       root,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand: func(_ context.Context, _ string, args []string, _ []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "litert-lm, version 0.14.0\n", nil
			}
			return "litert-lm-api=0.20.0\nlitert-lm-builder=0.20.0\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
		},
	})

	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stale := findCandidate(t, candidates, "litert-macos-arm64")
	if stale.Installed || stale.Selected || stale.UpdateState != "update-needed" {
		t.Fatalf("stale candidate = %#v, want uninstalled, unselected, update-needed", stale)
	}
	if !strings.Contains(stale.Diagnostic, "0.14.0") {
		t.Fatalf("diagnostic = %q, want stale version", stale.Diagnostic)
	}
	if _, err := installer.Select(context.Background(), stale.Key); err == nil || !strings.Contains(err.Error(), "0.14.0") {
		t.Fatalf("select error = %v, want stale version rejection", err)
	}
}

func TestListAndSelectRejectLiteRTRuntimeWithMismatchedCompatibilityReceipt(t *testing.T) {
	root := t.TempDir()
	target := writeLiteRTGenerationSelectionFixture(t, root, "litert-macos-arm64")
	contract, source, _ := testLiteRTCompatibilityContract(t)
	if err := os.MkdirAll(filepath.Join(target, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "bin", "litert-lm"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, target, source)
	if err := recordLiteRTIntegrity(target, contract); err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(target, liteRTCompatibilityMarker)
	if err := os.WriteFile(receipt, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64", LiteRTCompatibility: contract,
		LookupPath:     func(string) (string, error) { return "/bin/uv", nil },
		InspectCommand: validLiteRTInspectCommand,
	})

	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stale := findCandidate(t, candidates, "litert-macos-arm64")
	if stale.Installed || stale.Selected || stale.UpdateState != "update-needed" || !strings.Contains(stale.Diagnostic, "receipt") {
		t.Fatalf("stale candidate = %#v", stale)
	}
	if _, err := installer.Select(context.Background(), stale.Key); err == nil || !strings.Contains(err.Error(), "receipt") {
		t.Fatalf("select error = %v, want receipt rejection", err)
	}
}

func TestRecordLiteRTIntegrityLeavesEveryUpstreamModuleUnchanged(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	if err := recordLiteRTIntegrity(target, contract); err != nil {
		t.Fatal(err)
	}
	for _, path := range testLiteRTModulePaths(target) {
		if got := mustReadBytes(t, path); !bytes.Equal(got, source) {
			t.Fatalf("upstream module %s changed", path)
		}
	}
	if err := recordLiteRTIntegrity(target, contract); err != nil {
		t.Fatalf("idempotent recording: %v", err)
	}
	if err := validateLiteRTIntegrity(target, contract); err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(target, liteRTCompatibilityMarker)
	if err := os.WriteFile(receipt, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := recordLiteRTIntegrity(target, contract); err == nil {
		t.Fatal("mismatched receipt was overwritten")
	}
}

func TestRecordLiteRTIntegrityChecksEveryModuleBeforeReceipt(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	paths := testLiteRTModulePaths(target)
	if err := os.WriteFile(paths[len(paths)-1], []byte("modified upstream"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordLiteRTIntegrity(target, contract); err == nil || !strings.Contains(err.Error(), "source SHA-256") {
		t.Fatalf("source mismatch error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, liteRTCompatibilityMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("receipt exists after source rejection: %v", err)
	}
	for _, path := range paths[:len(paths)-1] {
		if got := mustReadBytes(t, path); !bytes.Equal(got, source) {
			t.Fatalf("upstream module %s changed", path)
		}
	}
}

func TestValidateLiteRTIntegrityDetectsEveryModuleTamper(t *testing.T) {
	contract, source, _ := testLiteRTCompatibilityContract(t)
	for index := range testLiteRTInstalledModulePaths {
		t.Run(testLiteRTInstalledModulePaths[index], func(t *testing.T) {
			target := t.TempDir()
			writeLiteRTEngineFixture(t, target, source)
			if err := recordLiteRTIntegrity(target, contract); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(testLiteRTModulePaths(target)[index], []byte("tampered"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := validateLiteRTIntegrity(target, contract); err == nil || !strings.Contains(err.Error(), "source SHA-256") {
				t.Fatalf("tamper error = %v", err)
			}
		})
	}
}

func TestRecordLiteRTIntegrityRequiresOfficialUpstreamCommit(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	var decoded map[string]any
	if err := json.Unmarshal(contract, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded["upstreamCommit"] = "wrong-commit"
	contract, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, target, source)
	if err := recordLiteRTIntegrity(target, contract); err == nil || !strings.Contains(err.Error(), "upstream commit") {
		t.Fatalf("upstream commit error = %v", err)
	}
}

func TestRecordLiteRTIntegrityRejectsSymlinkedManagedPath(t *testing.T) {
	target := t.TempDir()
	victim := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, victim, source)
	if err := os.Symlink(filepath.Join(victim, "tool"), filepath.Join(target, "tool")); err != nil {
		t.Fatal(err)
	}
	if err := recordLiteRTIntegrity(target, contract); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked source error = %v", err)
	}
}

func TestRecordLiteRTIntegrityRejectsSymlinkedReceipt(t *testing.T) {
	target := t.TempDir()
	victim := filepath.Join(t.TempDir(), "receipt.json")
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	if err := os.WriteFile(victim, []byte("victim\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(target, liteRTCompatibilityMarker)); err != nil {
		t.Fatal(err)
	}
	if err := recordLiteRTIntegrity(target, contract); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("symlinked receipt error = %v", err)
	}
	if got := readFile(t, victim); got != "victim\n" {
		t.Fatalf("symlink victim = %q", got)
	}
}

func TestRecordLiteRTIntegrityRejectsUnsafeAndAmbiguousModulePaths(t *testing.T) {
	for _, test := range []struct {
		name    string
		mutate  func(map[string]any)
		prepare func(*testing.T, string, []byte)
		match   string
	}{
		{
			name: "traversal",
			mutate: func(contract map[string]any) {
				contract["modules"].([]any)[0].(map[string]any)["installedModulePath"] = "../engine.py"
			},
			match: "module path",
		},
		{
			name: "duplicate",
			mutate: func(contract map[string]any) {
				patches := contract["modules"].([]any)
				patches[1].(map[string]any)["installedModulePath"] = patches[0].(map[string]any)["installedModulePath"]
			},
			match: "duplicate",
		},
		{
			name:   "ambiguous",
			mutate: func(map[string]any) {},
			prepare: func(t *testing.T, target string, source []byte) {
				path := filepath.Join(target, "tool", "litert-lm", "lib", "python3.12", "site-packages", filepath.FromSlash(testLiteRTInstalledModulePaths[0]))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, source, 0o644); err != nil {
					t.Fatal(err)
				}
			},
			match: "matches 2 files",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := t.TempDir()
			contractData, source, _ := testLiteRTCompatibilityContract(t)
			writeLiteRTEngineFixture(t, target, source)
			var contract map[string]any
			if err := json.Unmarshal(contractData, &contract); err != nil {
				t.Fatal(err)
			}
			test.mutate(contract)
			if test.prepare != nil {
				test.prepare(t, target, source)
			}
			contractData, err := json.Marshal(contract)
			if err != nil {
				t.Fatal(err)
			}
			if err := recordLiteRTIntegrity(target, contractData); err == nil || !strings.Contains(err.Error(), test.match) {
				t.Fatalf("unsafe contract error = %v, want %q", err, test.match)
			}
		})
	}
}

var testLiteRTInstalledModulePaths = []string{
	"litert_lm/engine.py",
	"litert_lm_cli/config_schema.json",
	"litert_lm_cli/config.py",
	"litert_lm_cli/commands/serve/util.py",
	"litert_lm/embedding_engine.py",
	"litert_lm_cli/commands/serve/openai_embeddings.py",
}

var testLiteRTSourcePaths = []string{
	"python/litert_lm/engine.py",
	"python/litert_lm_cli/config_schema.json",
	"python/litert_lm_cli/config.py",
	"python/litert_lm_cli/commands/serve/util.py",
	"python/litert_lm/embedding_engine.py",
	"python/litert_lm_cli/commands/serve/openai_embeddings.py",
}

func testLiteRTCompatibilityContract(t *testing.T) ([]byte, []byte, []byte) {
	t.Helper()
	source := []byte("official upstream engine creation\n")
	digest := sha256.Sum256(source)
	modules := make([]map[string]any, len(testLiteRTInstalledModulePaths))
	for index := range modules {
		modules[index] = map[string]any{"sourcePath": testLiteRTSourcePaths[index], "installedModulePath": testLiteRTInstalledModulePaths[index], "sha256": hex.EncodeToString(digest[:])}
	}
	data, err := json.Marshal(map[string]any{"schemaVersion": 3, "packageVersion": managedLiteRTVersion, "upstreamCommit": managedLiteRTCommit, "modules": modules})
	if err != nil {
		t.Fatal(err)
	}
	return data, source, source
}

func writeLiteRTGenerationSelectionFixture(t *testing.T, root, candidate string) string {
	t.Helper()
	generation := filepath.ToSlash(filepath.Join(liteRTGenerationRoot, candidate, "generation-test"))
	target := filepath.Join(root, "litert-runtimes", filepath.FromSlash(generation))
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	receipt, err := json.Marshal(liteRTGenerationReceipt{liteRTGenerationSchema, candidate, managedLiteRTVersion})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, liteRTCompleteMarker), append(receipt, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	selection, err := json.Marshal(liteRTSelection{liteRTGenerationSchema, candidate, generation})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "litert-runtimes", ".selected"), append(selection, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return target
}

func writeLiteRTEngineFixture(t *testing.T, target string, source []byte) string {
	t.Helper()
	paths := testLiteRTModulePaths(target)
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, source, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return paths[0]
}

func testLiteRTModulePaths(target string) []string {
	base := filepath.Join(target, "tool", "litert-lm", "lib", "python3.13", "site-packages")
	paths := make([]string, len(testLiteRTInstalledModulePaths))
	for index, module := range testLiteRTInstalledModulePaths {
		paths[index] = filepath.Join(base, filepath.FromSlash(module))
	}
	return paths
}

func liteRTFixturePaths(t *testing.T, env []string) (string, string) {
	t.Helper()
	var toolDir, binDir string
	for _, item := range env {
		if strings.HasPrefix(item, "UV_TOOL_DIR=") {
			toolDir = strings.TrimPrefix(item, "UV_TOOL_DIR=")
		}
		if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
			binDir = strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
		}
	}
	if toolDir == "" || binDir == "" {
		t.Fatalf("runtime fixture paths missing from env: %v", env)
	}
	return filepath.Dir(toolDir), binDir
}

func mustReadBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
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

func validLiteRTInspectCommand(_ context.Context, _ string, args []string, _ []string) (string, error) {
	if len(args) == 1 && args[0] == "--version" {
		return "litert-lm, version 0.20.0\n", nil
	}
	return "litert-lm-api=0.20.0\nlitert-lm-builder=0.20.0\nai-edge-litert=2.2.0\nsentencepiece=0.2.2\n", nil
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

func tarGzArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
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

func zipArchiveWithModes(t *testing.T, files map[string]string, modes map[string]os.FileMode) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		mode := modes[name]
		if mode == 0 {
			mode = 0o644
		}
		header.SetMode(mode)
		entry, err := writer.CreateHeader(header)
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

func TestInstallKeepsReadPathsAvailableDuringLongCommand(t *testing.T) {
	root := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var commands atomic.Int64
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64",
		LookupPath: func(string) (string, error) { return "/usr/bin/uv", nil },
		RunCommand: func(ctx context.Context, _ string, _ []string, _ []string) error {
			commands.Add(1)
			select {
			case <-started:
			default:
				close(started)
			}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		InspectCommand: func(context.Context, string, []string, []string) (string, error) {
			return "", errors.New("inspection is not available in this test")
		},
	})

	first := make(chan error, 1)
	go func() {
		_, err := installer.Install(context.Background(), "litert-macos-arm64")
		first <- err
	}()
	<-started

	// A second mutation must wait for the first install to finish.
	second := make(chan error, 1)
	go func() {
		_, err := installer.Install(context.Background(), "litert-macos-arm64")
		second <- err
	}()
	time.Sleep(100 * time.Millisecond)
	if got := commands.Load(); got != 1 {
		t.Fatalf("concurrent install commands = %d, want 1", got)
	}

	// Reads must not wait for the multi-minute install command.
	listed := make(chan error, 1)
	go func() {
		_, err := installer.List(context.Background())
		listed <- err
	}()
	select {
	case err := <-listed:
		if err != nil {
			t.Fatalf("list during install: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("list blocked behind the install command")
	}

	selected := make(chan error, 1)
	go func() {
		_, err := installer.SelectedLiteRT(context.Background())
		selected <- err
	}()
	select {
	case <-selected:
	case <-time.After(2 * time.Second):
		t.Fatal("selected runtime lookup blocked behind the install command")
	}

	close(release)
	if err := <-first; err == nil {
		t.Fatal("first install succeeded without a valid runtime")
	}
	if err := <-second; err == nil {
		t.Fatal("second install succeeded without a valid runtime")
	}
}

func TestExtractZipRejectsWriteThroughSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(archive, zipArchive(t, map[string]string{"link/payload": "payload"}), 0o600); err != nil {
		t.Fatal(err)
	}
	budget := maxManagedExtractedBytes
	if err := extractZip(t.Context(), archive, root, &budget); err == nil {
		t.Fatal("extractZip accepted write through symlink")
	}
}

func TestExtractZipRejectsExistingSymlinkTarget(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(root, "bin", "lib.dylib")); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(archive, zipArchive(t, map[string]string{"bin/lib.dylib": "overwritten"}), 0o600); err != nil {
		t.Fatal(err)
	}
	budget := maxManagedExtractedBytes
	if err := extractZip(t.Context(), archive, root, &budget); err == nil {
		t.Fatal("extractZip accepted a symlink entry target")
	}
}

func TestSafeArchivePathRejectsWindowsNames(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		`bin\payload.dll`,
		"bin/payload.dll:stream",
		`C:\payload.dll`,
		"bin/payload\x00.dll",
	} {
		if _, err := safeArchivePath(root, name); err == nil {
			t.Fatalf("safeArchivePath accepted %q", name)
		}
	}
	if _, err := safeArchivePath(root, "bin/payload.dll"); err != nil {
		t.Fatalf("safeArchivePath rejected a portable name: %v", err)
	}
}

func TestExtractionBudgetRejectsOversizedEntry(t *testing.T) {
	root := t.TempDir()
	budget := int64(4)
	header := &tar.Header{Name: "bin/payload", Typeflag: tar.TypeReg, Mode: 0o644, Size: 5}
	if err := extractTarEntryBudget(root, header, strings.NewReader("hello"), &budget); err == nil {
		t.Fatal("extraction budget accepted an oversized entry")
	}
	if budget != 4 {
		t.Fatalf("budget = %d, want unchanged", budget)
	}
}
