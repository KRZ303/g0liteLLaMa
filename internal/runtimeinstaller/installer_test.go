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
	"sort"
	"strings"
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
			if len(got) != 1 || got[0].Key != test.key || got[0].SourcePackage != "litert-lm==0.15.0" {
				t.Fatalf("LiteRT candidates = %#v, want %q at 0.15.0", got, test.key)
			}
		})
	}
}

func TestLiteRTEmbeddingArtifactIsTruthfullyUnpublished(t *testing.T) {
	installer := New(Config{Root: t.TempDir(), GOOS: "darwin", GOARCH: "arm64"})
	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bridge := findCandidate(t, candidates, "litert-embedding-macos-arm64")
	if bridge.Kind != KindLiteRTEmbedding || bridge.Installed || bridge.SourceURL != "" || bridge.SHA256 != "" {
		t.Fatalf("bridge candidate = %#v", bridge)
	}
	if bridge.UnavailableReason != LiteRTEmbeddingArtifactUnavailable {
		t.Fatalf("unavailable reason = %q", bridge.UnavailableReason)
	}
	if !reflect.DeepEqual(bridge.MissingPrerequisites, []string{LiteRTEmbeddingArtifactUnavailable}) {
		t.Fatalf("missing prerequisites = %#v", bridge.MissingPrerequisites)
	}
	if _, err := installer.Install(context.Background(), bridge.Key); err == nil || !strings.Contains(err.Error(), LiteRTEmbeddingArtifactUnavailable) {
		t.Fatalf("install error = %v", err)
	}
}

func TestEmbeddingArtifactOutputNamesMatchPlatformContract(t *testing.T) {
	for _, platform := range []struct {
		goos   string
		goarch string
	}{
		{goos: "darwin", goarch: "arm64"},
		{goos: "linux", goarch: "amd64"},
		{goos: "linux", goarch: "arm64"},
		{goos: "windows", goarch: "amd64"},
	} {
		t.Run(platform.goos+"-"+platform.goarch, func(t *testing.T) {
			got, err := embeddingArtifactOutputNames(platform.goos, platform.goarch)
			if err != nil {
				t.Fatal(err)
			}
			want := embeddingArtifactFixtureOutputNames(t, platform.goos, platform.goarch)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("output names = %#v, want %#v", got, want)
			}
		})
	}
}

func TestInstallLiteRTEmbeddingValidatesNoticesAndChecksumsBeforeCommit(t *testing.T) {
	files := embeddingArtifactFiles(t, "darwin", "arm64")
	files["PROVENANCE.json"] = embeddingProvenance(t, "darwin", "arm64", files)
	checksums := embeddingChecksums(files)
	library := "lib/libGemmaModelConstraintProvider.dylib"
	librarySum := sha256.Sum256([]byte(files[library]))
	tests := []struct {
		name  string
		edit  func(map[string]string)
		match string
	}{
		{name: "missing license", edit: func(files map[string]string) { delete(files, "LICENSES/LiteRT-LM.txt") }, match: "LICENSES/LiteRT-LM.txt"},
		{name: "missing notices", edit: func(files map[string]string) { delete(files, "THIRD_PARTY_NOTICES.txt") }, match: "THIRD_PARTY_NOTICES.txt"},
		{name: "missing provenance", edit: func(files map[string]string) { delete(files, "PROVENANCE.json") }, match: "PROVENANCE.json"},
		{name: "malformed provenance", edit: func(files map[string]string) { files["PROVENANCE.json"] = "{" }, match: "invalid PROVENANCE.json"},
		{name: "mismatched provenance platform", edit: func(files map[string]string) {
			files["PROVENANCE.json"] = strings.Replace(files["PROVENANCE.json"], `"arch":"arm64"`, `"arch":"amd64"`, 1)
		}, match: "provenance platform"},
		{name: "missing platform library", edit: func(files map[string]string) {
			delete(files, library)
		}, match: library},
		{name: "mismatched provenance output", edit: func(files map[string]string) {
			files["PROVENANCE.json"] = strings.Replace(files["PROVENANCE.json"], hex.EncodeToString(librarySum[:]), strings.Repeat("0", 64), 1)
		}, match: "provenance output digest"},
		{name: "wrong Bazel flags", edit: func(files map[string]string) {
			files["PROVENANCE.json"] = strings.Replace(files["PROVENANCE.json"], "--macos_minimum_os=12.0", "--wrong", 1)
		}, match: "frozen platform flags"},
		{name: "missing checksums", edit: func(files map[string]string) { delete(files, "SHA256SUMS") }, match: "SHA256SUMS"},
		{name: "mismatched checksum", edit: func(files map[string]string) {
			files["SHA256SUMS"] = strings.Replace(files["SHA256SUMS"], checksums[0:64], strings.Repeat("0", 64), 1)
		}, match: "checksum mismatch"},
		{name: "valid artifact"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, "litert-runtimes", "embedding-bridge", "fixture")
			if err := os.MkdirAll(filepath.Join(target, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(target, "bin", "litert-embedding-engine"), []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}

			artifactFiles := make(map[string]string, len(files)+1)
			for name, content := range files {
				artifactFiles[name] = content
			}
			artifactFiles["SHA256SUMS"] = checksums
			if test.edit != nil {
				test.edit(artifactFiles)
			}
			archive := zipArchiveWithModes(t, artifactFiles, map[string]os.FileMode{
				"bin/g0litellama-litert-embedding": 0o755,
				"bin/litert-embedding-engine":      0o755,
			})
			sum := sha256.Sum256(archive)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(archive)
			}))
			t.Cleanup(server.Close)
			installer := New(Config{
				Root: root, GOOS: "darwin", GOARCH: "arm64",
				Definitions: []Definition{{
					Key: "fixture", Kind: KindLiteRTEmbedding, Backend: "cpu", Folder: "fixture",
					URL: server.URL, SHA256: "sha256:" + hex.EncodeToString(sum[:]), Archive: "zip",
					PlatformOS: "darwin", PlatformArch: "arm64",
				}},
			})

			candidate, err := installer.Install(context.Background(), "fixture")
			if test.match != "" {
				if err == nil || !strings.Contains(err.Error(), test.match) {
					t.Fatalf("install error = %v, want %q", err, test.match)
				}
				if got := readFile(t, filepath.Join(target, "bin", "litert-embedding-engine")); got != "old" {
					t.Fatalf("committed runtime changed to %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("install: %v", err)
			}
			if got := readFile(t, filepath.Join(candidate.TargetFolder, "THIRD_PARTY_NOTICES.txt")); got != "generated third-party notices" {
				t.Fatalf("installed notices = %q", got)
			}
		})
	}
}

func TestInstallLiteRTEmbeddingRejectsEachNonExecutablePOSIXBinary(t *testing.T) {
	for _, nonExecutable := range []string{
		"bin/g0litellama-litert-embedding",
		"bin/litert-embedding-engine",
	} {
		t.Run(nonExecutable, func(t *testing.T) {
			files := embeddingArtifactFiles(t, "darwin", "arm64")
			files["PROVENANCE.json"] = embeddingProvenance(t, "darwin", "arm64", files)
			files["SHA256SUMS"] = embeddingChecksums(files)
			modes := map[string]os.FileMode{
				"bin/g0litellama-litert-embedding": 0o755,
				"bin/litert-embedding-engine":      0o755,
			}
			modes[nonExecutable] = 0o644
			archive := zipArchiveWithModes(t, files, modes)
			sum := sha256.Sum256(archive)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(archive)
			}))
			t.Cleanup(server.Close)
			installer := New(Config{
				Root: t.TempDir(), GOOS: "darwin", GOARCH: "arm64",
				Definitions: []Definition{{
					Key: "fixture", Kind: KindLiteRTEmbedding, Folder: "fixture",
					URL: server.URL, SHA256: hex.EncodeToString(sum[:]), Archive: "zip",
					PlatformOS: "darwin", PlatformArch: "arm64",
				}},
			})

			if _, err := installer.Install(context.Background(), "fixture"); err == nil || !strings.Contains(err.Error(), nonExecutable) {
				t.Fatalf("install error = %v, want executable-mode rejection for %s", err, nonExecutable)
			}
		})
	}
}

func TestInstallLiteRTEmbeddingAcceptsWindowsArtifactContract(t *testing.T) {
	wantOutputs := []string{
		"LICENSES/LiteRT-LM.txt",
		"THIRD_PARTY_NOTICES.txt",
		"bin/g0litellama-litert-embedding.exe",
		"bin/litert-embedding-engine.exe",
		"lib/libGemmaModelConstraintProvider.dll",
		"lib/libLiteRt.dll",
		"lib/libLiteRtTopKWebGpuSampler.dll",
		"lib/libLiteRtWebGpuAccelerator.dll",
		"lib/libwebgpu_dawn.dll",
	}
	files := embeddingArtifactFiles(t, "windows", "amd64")
	files["PROVENANCE.json"] = embeddingProvenance(t, "windows", "amd64", files)
	var provenance embeddingArtifactProvenance
	if err := json.Unmarshal([]byte(files["PROVENANCE.json"]), &provenance); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(provenance.Bazel.Flags, []string{"--experimental_output_paths=strip"}) {
		t.Fatalf("Windows Bazel flags = %#v", provenance.Bazel.Flags)
	}
	if len(provenance.Outputs) != len(wantOutputs) {
		t.Fatalf("Windows outputs = %#v, want %#v", provenance.Outputs, wantOutputs)
	}
	for index, output := range provenance.Outputs {
		wantMode := "0644"
		if strings.HasPrefix(wantOutputs[index], "bin/") {
			wantMode = "0755"
		}
		if output.Path != wantOutputs[index] || output.Mode != wantMode {
			t.Fatalf("Windows output %d = %#v, want %s mode %s", index, output, wantOutputs[index], wantMode)
		}
	}
	files["SHA256SUMS"] = embeddingChecksums(files)
	modes := make(map[string]os.FileMode, len(files))
	for name := range files {
		modes[name] = 0o600
	}
	archive := zipArchiveWithModes(t, files, modes)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(server.Close)
	installer := New(Config{
		Root: t.TempDir(), GOOS: "windows", GOARCH: "amd64",
		Definitions: []Definition{{
			Key: "fixture", Kind: KindLiteRTEmbedding, Folder: "fixture",
			URL: server.URL, SHA256: hex.EncodeToString(sum[:]), Archive: "zip",
			PlatformOS: "windows", PlatformArch: "amd64",
		}},
	})
	candidate, err := installer.Install(context.Background(), "fixture")
	if err != nil {
		t.Fatalf("install Windows artifact: %v", err)
	}
	for _, name := range wantOutputs {
		if _, err := os.Stat(filepath.Join(candidate.TargetFolder, filepath.FromSlash(name))); err != nil {
			t.Fatalf("installed Windows output %s: %v", name, err)
		}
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

func TestLatestLlamaAssetsAcceptsNewestReleaseList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"assets":[{"name":"llama-b10590-bin-macos-arm64.tar.gz","browser_download_url":"https://example.invalid/llama.tar.gz","digest":"sha256:abc"}]}]`))
	}))
	t.Cleanup(server.Close)

	installer := New(Config{Root: t.TempDir(), GOOS: "darwin", GOARCH: "arm64", LlamaReleaseURL: server.URL})
	assets, err := installer.latestLlamaAssets(context.Background())
	if err != nil {
		t.Fatalf("latest assets: %v", err)
	}
	if len(assets) != 1 || assets[0].Name != "llama-b10590-bin-macos-arm64.tar.gz" {
		t.Fatalf("assets = %#v", assets)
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
			if path != "/bin/uv" || strings.Join(args, " ") != "tool install --force --with litert-lm-api==0.15.0 --with litert-lm-builder==0.15.0 litert-lm==0.15.0" {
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
				return "litert-lm, version 0.15.0\n", nil
			}
			return "litert-lm-api=0.15.0\nlitert-lm-builder=0.15.0\n", nil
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
	if err := applyLiteRTCompatibility(target, contract); err != nil {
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
					return "litert-lm, version 0.15.0\n", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			return "litert-lm-api=0.15.0\nlitert-lm-builder=0.15.0\n", nil
		},
	})
	if err := installer.validateLiteRT(context.Background(), target, false, liteRTInstallValidationTimeout); err != nil {
		t.Fatalf("validate cold runtime: %v", err)
	}
	if calls != 2 {
		t.Fatalf("inspect calls = %d, want 2", calls)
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
		selected.Identity.CompatibilityReceipt.SHA256 == "" || selected.Identity.RuntimeVersion != "0.15.0" ||
		selected.Identity.APIVersion != "0.15.0" || selected.Identity.BuilderVersion != "0.15.0" {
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
	if err := applyLiteRTCompatibility(target, contract); err != nil {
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
	if err := applyLiteRTCompatibility(legacy, contract); err != nil {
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
	if err := applyLiteRTCompatibility(legacy, contract); err != nil {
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
	if err := applyLiteRTCompatibility(legacy, contract); err != nil {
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
	target := filepath.Join(root, "litert-runtimes", "litert-macos-arm64")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "previous"), []byte("0.14.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, "litert-runtimes", ".selected")
	if err := os.WriteFile(selected, []byte("litert-macos-arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	installer := New(Config{
		Root:       root,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		LookupPath: func(string) (string, error) { return "/bin/uv", nil },
		RunCommand: func(_ context.Context, _ string, args []string, env []string) error {
			got := strings.Join(args, " ")
			want := "tool install --force --with litert-lm-api==0.15.0 --with litert-lm-builder==0.15.0 litert-lm==0.15.0"
			if got != want {
				t.Fatalf("install arguments = %q, want %q", got, want)
			}
			for _, item := range env {
				if strings.HasPrefix(item, "UV_TOOL_BIN_DIR=") {
					binDir := strings.TrimPrefix(item, "UV_TOOL_BIN_DIR=")
					if binDir == filepath.Join(target, "bin") || !strings.Contains(binDir, liteRTGenerationRoot) {
						t.Fatalf("UV_TOOL_BIN_DIR = %q, want immutable generation", binDir)
					}
					if err := os.MkdirAll(binDir, 0o755); err != nil {
						return err
					}
					return os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte("bin"), 0o755)
				}
			}
			return errors.New("UV_TOOL_BIN_DIR missing")
		},
		InspectCommand: func(_ context.Context, _ string, args []string, _ []string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "litert-lm, version 0.15.0\n", nil
			}
			return "litert-lm-api=0.14.0\nlitert-lm-builder=0.15.0\n", nil
		},
	})

	if _, err := installer.Install(context.Background(), "litert-macos-arm64"); err == nil || !strings.Contains(err.Error(), "litert-lm-api") {
		t.Fatalf("install error = %v, want mismatched litert-lm-api version", err)
	}
	if got := readFile(t, filepath.Join(target, "previous")); got != "0.14.0" {
		t.Fatalf("previous runtime = %q, want preserved 0.14.0", got)
	}
	if got := readFile(t, selected); got != "litert-macos-arm64\n" {
		t.Fatalf("selected marker = %q, want preserved legacy selection", got)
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
				return "litert-lm, version 0.15.0\n", nil
			}
			script := strings.Join(args, " ")
			versions := []string{}
			for _, component := range []string{"litert-lm", "litert-lm-api", "litert-lm-builder"} {
				if strings.Contains(script, "'"+component+"'") {
					counts[component]++
					versions = append(versions, component+"=0.15.0")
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
				return "litert-lm, version 0.15.0\n", nil
			}
			return "litert-lm-api=0.15.0\nlitert-lm-builder=0.15.0\n", nil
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

func TestInstallLiteRTAppliesGuardedCompatibilityBeforeCommit(t *testing.T) {
	root := t.TempDir()
	contract, source, patched := testLiteRTCompatibilityContract(t)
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
	if got := mustReadBytes(t, engine); !bytes.Equal(got, patched) {
		t.Fatalf("installed engine = %q, want %q", got, patched)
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
			return "litert-lm-api=0.15.0\nlitert-lm-builder=0.15.0\n", nil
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
	if err := applyLiteRTCompatibility(target, contract); err != nil {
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

func TestApplyLiteRTCompatibilityPatchesFourFilesAndIsIdempotent(t *testing.T) {
	target := t.TempDir()
	contract, source, patched := testLiteRTCompatibilityContract(t)
	engine := writeLiteRTEngineFixture(t, target, source)
	writes := 0
	writer := func(path string, data []byte, mode os.FileMode) error {
		writes++
		return atomicReplaceFile(path, data, mode)
	}

	if err := applyLiteRTCompatibilityWithWriter(target, contract, writer); err != nil {
		t.Fatalf("apply compatibility: %v", err)
	}
	for _, path := range testLiteRTModulePaths(target) {
		if got := mustReadBytes(t, path); !bytes.Equal(got, patched) {
			t.Fatalf("patched module %q = %q, want %q", path, got, patched)
		}
	}
	if writes != 5 {
		t.Fatalf("atomic writes = %d, want four modules and one receipt", writes)
	}
	writes = 0
	if err := applyLiteRTCompatibilityWithWriter(target, contract, writer); err != nil {
		t.Fatalf("idempotent compatibility apply: %v", err)
	}
	if writes != 0 {
		t.Fatalf("idempotent apply performed %d writes", writes)
	}
	if err := validateLiteRTCompatibility(target, contract); err != nil {
		t.Fatalf("validate compatibility: %v", err)
	}
	receipt := filepath.Join(target, liteRTCompatibilityMarker)
	validReceipt := mustReadBytes(t, receipt)
	if err := os.WriteFile(receipt, append(validReceipt, []byte("unexpected")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateLiteRTCompatibility(target, contract); err == nil {
		t.Fatal("mismatched compatibility receipt accepted")
	}
	if err := os.WriteFile(receipt, validReceipt, 0o600); err != nil {
		t.Fatal(err)
	}
	if matches, err := filepath.Glob(filepath.Join(filepath.Dir(engine), ".engine.py.compat-*")); err != nil || len(matches) != 0 {
		t.Fatalf("compatibility temp files = %v, err = %v", matches, err)
	}

	if err := os.WriteFile(engine, []byte("unexpected upstream source\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := applyLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "source SHA-256") {
		t.Fatalf("mismatched source error = %v", err)
	}
}

func TestApplyLiteRTCompatibilityPreparesEveryPostimageBeforeMutation(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	paths := testLiteRTModulePaths(target)
	if err := os.WriteFile(paths[len(paths)-1], []byte("unexpected source\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writes := 0
	err := applyLiteRTCompatibilityWithWriter(target, contract, func(path string, data []byte, mode os.FileMode) error {
		writes++
		return atomicReplaceFile(path, data, mode)
	})
	if err == nil || !strings.Contains(err.Error(), "source SHA-256") {
		t.Fatalf("preimage mismatch error = %v", err)
	}
	if writes != 0 {
		t.Fatalf("preimage mismatch performed %d writes", writes)
	}
	for _, path := range paths[:len(paths)-1] {
		if got := mustReadBytes(t, path); !bytes.Equal(got, source) {
			t.Fatalf("module %q mutated before preparation completed", path)
		}
	}
}

func TestApplyLiteRTCompatibilityRollsBackLaterFileFailure(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	paths := testLiteRTModulePaths(target)
	writes := 0
	injected := errors.New("injected later-file failure")
	err := applyLiteRTCompatibilityWithWriter(target, contract, func(path string, data []byte, mode os.FileMode) error {
		writes++
		if writes == 3 {
			return injected
		}
		return atomicReplaceFile(path, data, mode)
	})
	if !errors.Is(err, injected) {
		t.Fatalf("apply error = %v, want injected failure", err)
	}
	for _, path := range paths {
		if got := mustReadBytes(t, path); !bytes.Equal(got, source) {
			t.Fatalf("module %q was not rolled back: %q", path, got)
		}
	}
	if _, err := os.Stat(filepath.Join(target, liteRTCompatibilityMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("receipt exists after rollback: %v", err)
	}
}

func TestApplyLiteRTCompatibilityRollsBackReceiptFailure(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, target, source)
	injected := errors.New("injected receipt failure")
	err := applyLiteRTCompatibilityWithWriter(target, contract, func(path string, data []byte, mode os.FileMode) error {
		if path == filepath.Join(target, liteRTCompatibilityMarker) {
			return injected
		}
		return atomicReplaceFile(path, data, mode)
	})
	if !errors.Is(err, injected) {
		t.Fatalf("apply error = %v, want injected failure", err)
	}
	for _, path := range testLiteRTModulePaths(target) {
		if got := mustReadBytes(t, path); !bytes.Equal(got, source) {
			t.Fatalf("module %q was not rolled back: %q", path, got)
		}
	}
}

func TestValidateLiteRTCompatibilityDetectsEveryPatchedFileTamper(t *testing.T) {
	contract, source, _ := testLiteRTCompatibilityContract(t)
	for index := range testLiteRTInstalledModulePaths {
		t.Run(filepath.Base(testLiteRTInstalledModulePaths[index]), func(t *testing.T) {
			target := t.TempDir()
			writeLiteRTEngineFixture(t, target, source)
			if err := applyLiteRTCompatibility(target, contract); err != nil {
				t.Fatal(err)
			}
			path := testLiteRTModulePaths(target)[index]
			if err := os.WriteFile(path, []byte("tampered\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := validateLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "source SHA-256") {
				t.Fatalf("tampered module error = %v", err)
			}
		})
	}
}

func TestApplyLiteRTCompatibilityRequiresOfficialUpstreamCommit(t *testing.T) {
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

	if err := applyLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "upstream commit") {
		t.Fatalf("wrong upstream commit error = %v", err)
	}
}

func TestApplyLiteRTCompatibilityRequiresExactPostimageHash(t *testing.T) {
	target := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	var decoded map[string]any
	if err := json.Unmarshal(contract, &decoded); err != nil {
		t.Fatal(err)
	}
	patches := decoded["patches"].([]any)
	patches[0].(map[string]any)["afterSha256"] = strings.Repeat("0", sha256.Size*2)
	contract, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, target, source)

	if err := applyLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "patched source SHA-256") {
		t.Fatalf("wrong postimage error = %v", err)
	}
}

func TestApplyLiteRTCompatibilityRequiresOneExactReplacement(t *testing.T) {
	target := t.TempDir()
	old := "before engine creation\n"
	newValue := "apply gpu decode steps\nbefore engine creation\n"
	source := []byte(old + old)
	patched := bytes.Replace(source, []byte(old), []byte(newValue), 1)
	before := sha256.Sum256(source)
	after := sha256.Sum256(patched)
	patches := testLiteRTCompatibilityPatches(source, patched)
	patches[0]["beforeSha256"] = hex.EncodeToString(before[:])
	patches[0]["afterSha256"] = hex.EncodeToString(after[:])
	patches[0]["replacements"] = []map[string]string{{"old": old, "new": newValue}}
	contract, err := json.Marshal(map[string]any{
		"schemaVersion": 2, "packageVersion": managedLiteRTVersion, "upstreamCommit": managedLiteRTCommit,
		"patches": patches,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeLiteRTEngineFixture(t, target, source)

	if err := applyLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "is 2, want 1") {
		t.Fatalf("duplicate replacement error = %v", err)
	}
}

func TestApplyLiteRTCompatibilityRejectsSymlinkedManagedPath(t *testing.T) {
	target := t.TempDir()
	victim := t.TempDir()
	contract, source, _ := testLiteRTCompatibilityContract(t)
	writeLiteRTEngineFixture(t, victim, source)
	if err := os.Symlink(filepath.Join(victim, "tool"), filepath.Join(target, "tool")); err != nil {
		t.Fatal(err)
	}
	if err := applyLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked source error = %v", err)
	}
}

func TestApplyLiteRTCompatibilityRejectsSymlinkedReceipt(t *testing.T) {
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
	if err := applyLiteRTCompatibility(target, contract); err == nil || !strings.Contains(err.Error(), "receipt is not a regular file") {
		t.Fatalf("symlinked receipt error = %v", err)
	}
	if got := readFile(t, victim); got != "victim\n" {
		t.Fatalf("symlink victim = %q", got)
	}
}

func TestApplyLiteRTCompatibilityRejectsUnsafeAndAmbiguousModulePaths(t *testing.T) {
	for _, test := range []struct {
		name    string
		mutate  func(map[string]any)
		prepare func(*testing.T, string, []byte)
		match   string
	}{
		{
			name: "traversal",
			mutate: func(contract map[string]any) {
				contract["patches"].([]any)[0].(map[string]any)["installedModulePath"] = "../engine.py"
			},
			match: "module path",
		},
		{
			name: "duplicate",
			mutate: func(contract map[string]any) {
				patches := contract["patches"].([]any)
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
			if err := applyLiteRTCompatibility(target, contractData); err == nil || !strings.Contains(err.Error(), test.match) {
				t.Fatalf("unsafe contract error = %v, want %q", err, test.match)
			}
		})
	}
}

var testLiteRTInstalledModulePaths = []string{
	"litert_lm/engine.py",
	"litert_lm_cli/config_schema.json",
	"litert_lm_cli/config.py",
	"litert_lm_cli/commands/serve_util.py",
}

var testLiteRTSourcePaths = []string{
	"python/litert_lm/engine.py",
	"python/litert_lm_cli/config_schema.json",
	"python/litert_lm_cli/config.py",
	"python/litert_lm_cli/commands/serve_util.py",
}

func testLiteRTCompatibilityContract(t *testing.T) ([]byte, []byte, []byte) {
	t.Helper()
	source := []byte("before engine creation\n")
	patched := []byte("apply gpu decode steps\nbefore engine creation\n")
	contract := map[string]any{
		"schemaVersion":  2,
		"packageVersion": "0.15.0",
		"upstreamCommit": "2117fc4314670e00047bc8469783f02a68c33f0c",
		"patches":        testLiteRTCompatibilityPatches(source, patched),
	}
	data, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	return data, source, patched
}

func testLiteRTCompatibilityPatches(source, patched []byte) []map[string]any {
	before := sha256.Sum256(source)
	after := sha256.Sum256(patched)
	patches := make([]map[string]any, len(testLiteRTInstalledModulePaths))
	for index := range patches {
		patches[index] = map[string]any{
			"sourcePath":          testLiteRTSourcePaths[index],
			"installedModulePath": testLiteRTInstalledModulePaths[index],
			"beforeSha256":        hex.EncodeToString(before[:]),
			"afterSha256":         hex.EncodeToString(after[:]),
			"replacements": []map[string]string{{
				"old": "before engine creation\n", "new": "apply gpu decode steps\nbefore engine creation\n",
			}},
		}
	}
	return patches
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
		return "litert-lm, version 0.15.0\n", nil
	}
	return "litert-lm-api=0.15.0\nlitert-lm-builder=0.15.0\n", nil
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

func embeddingArtifactFixtureOutputNames(t *testing.T, goos, goarch string) []string {
	t.Helper()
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
		t.Fatalf("unsupported fixture platform %s/%s", goos, goarch)
	}
	outputs := []string{
		"LICENSES/LiteRT-LM.txt",
		"THIRD_PARTY_NOTICES.txt",
		filepath.ToSlash(filepath.Join("bin", executableNameForOS("g0litellama-litert-embedding", goos))),
		filepath.ToSlash(filepath.Join("bin", executableNameForOS("litert-embedding-engine", goos))),
	}
	return append(outputs, libraries...)
}

func embeddingArtifactFiles(t *testing.T, goos, goarch string) map[string]string {
	t.Helper()
	names := embeddingArtifactFixtureOutputNames(t, goos, goarch)
	files := make(map[string]string, len(names))
	for _, name := range names {
		files[name] = "content for " + name
	}
	files[filepath.ToSlash(filepath.Join("bin", executableNameForOS("g0litellama-litert-embedding", goos)))] = "bridge"
	files[filepath.ToSlash(filepath.Join("bin", executableNameForOS("litert-embedding-engine", goos)))] = "engine"
	files["LICENSES/LiteRT-LM.txt"] = "Apache License 2.0"
	files["THIRD_PARTY_NOTICES.txt"] = "generated third-party notices"
	return files
}

func embeddingChecksums(files map[string]string) string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var lines []string
	for _, name := range names {
		sum := sha256.Sum256([]byte(files[name]))
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	return strings.Join(lines, "\n") + "\n"
}

func embeddingProvenance(t *testing.T, goos, goarch string, files map[string]string) string {
	t.Helper()
	deploymentTarget := any(nil)
	flags := []string{}
	if goos == "darwin" {
		deploymentTarget = "12.0"
		flags = []string{
			"--macos_minimum_os=12.0",
			"--host_macos_minimum_os=12.0",
			"--action_env=MACOSX_DEPLOYMENT_TARGET=12.0",
			"--host_action_env=MACOSX_DEPLOYMENT_TARGET=12.0",
			"--copt=-mmacosx-version-min=12.0",
			"--linkopt=-mmacosx-version-min=12.0",
		}
	} else if goos == "windows" {
		flags = []string{"--experimental_output_paths=strip"}
	}
	outputNames := embeddingArtifactFixtureOutputNames(t, goos, goarch)
	outputs := make([]map[string]string, 0, len(outputNames))
	for _, name := range outputNames {
		sum := sha256.Sum256([]byte(files[name]))
		mode := "0644"
		if strings.HasPrefix(name, "bin/") {
			mode = "0755"
		}
		outputs = append(outputs, map[string]string{"path": name, "sha256": hex.EncodeToString(sum[:]), "mode": mode})
	}
	value := map[string]any{
		"schemaVersion": 2,
		"platform":      map[string]any{"os": goos, "arch": goarch, "deploymentTarget": deploymentTarget},
		"upstream":      map[string]any{"repository": "https://github.com/google-ai-edge/LiteRT-LM", "tag": "v0.15.0", "commit": "2117fc4314670e00047bc8469783f02a68c33f0c"},
		"inputs": map[string]any{
			"overlay": embeddingProvenanceInputs("python/g0litellama_embedding/BUILD", "python/g0litellama_embedding/main.cc"),
			"go":      embeddingProvenanceInputs("cmd/g0litellama-litert-embedding/main.go", "go.mod", "go.sum", "internal/litertembedding/bridge.go"),
			"build": embeddingProvenanceInputs(
				"native/litert-embedding/notice-exclusions.json",
				"native/litert-embedding/source-contract.json",
				"scripts/build-litert-embedding-fixture.sh",
				"scripts/check-litert-v015-source-contract.py",
				"scripts/litert-embedding-artifact.py",
			),
		},
		"toolchains": map[string]any{
			"bazel":  map[string]any{"path": "/toolchains/bazel", "version": "bazel 9.2.0", "sha256": strings.Repeat("2", 64)},
			"go":     map[string]any{"path": "/toolchains/go", "version": "go1.26.4", "sha256": strings.Repeat("3", 64)},
			"python": map[string]any{"path": "/toolchains/python3", "version": "Python 3.9", "sha256": strings.Repeat("4", 64)},
		},
		"bazel":   map[string]any{"target": "//python/g0litellama_embedding:litert-embedding-engine", "flags": flags, "closureLabelsSha256": strings.Repeat("1", 64)},
		"outputs": outputs,
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func embeddingProvenanceInputs(paths ...string) map[string]any {
	files := make([]map[string]string, 0, len(paths))
	aggregate := sha256.New()
	for _, name := range paths {
		sum := sha256.Sum256([]byte(name))
		digest := hex.EncodeToString(sum[:])
		files = append(files, map[string]string{"path": name, "sha256": digest})
		_, _ = aggregate.Write([]byte(name))
		_, _ = aggregate.Write([]byte{0})
		_, _ = aggregate.Write([]byte(digest))
		_, _ = aggregate.Write([]byte{'\n'})
	}
	return map[string]any{"sha256": hex.EncodeToString(aggregate.Sum(nil)), "files": files}
}
