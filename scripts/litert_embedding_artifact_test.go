package scripts

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLiteRTEmbeddingArtifactToolRequiresNoticesAndPackagesValidArtifact(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "PROVENANCE.json", `{"schemaVersion":1}`)
	setArtifactExecutableModes(t, artifact)

	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	command := exec.Command("/usr/bin/python3", tool, "prepare", artifact)
	if output, err := command.CombinedOutput(); err == nil || !strings.Contains(string(output), "THIRD_PARTY_NOTICES.txt") {
		t.Fatalf("prepare without notices = %v: %s", err, output)
	}

	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	writeStrictProvenance(t, root, tool, artifact, "/usr/bin/python3")
	if output, err := exec.Command("/usr/bin/python3", tool, "prepare", artifact).CombinedOutput(); err != nil {
		t.Fatalf("prepare: %v: %s", err, output)
	}
	archive := filepath.Join(t.TempDir(), "embedding.zip")
	if output, err := exec.Command("/usr/bin/python3", tool, "package", artifact, archive).CombinedOutput(); err != nil {
		t.Fatalf("package: %v: %s", err, output)
	}
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archiveBytes)
	want := hex.EncodeToString(sum[:]) + "  embedding.zip\n"
	if got := string(mustReadFile(t, archive+".sha256")); got != want {
		t.Fatalf("archive checksum = %q, want %q", got, want)
	}
}

func TestLiteRTEmbeddingConsumerUsesMoveSafeInputDataConstruction(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	source := string(mustReadFile(t, filepath.Join(root, "native", "litert-embedding", "bazel-overlay", "python", "g0litellama_embedding", "main.cc")))
	if strings.Contains(source, "batch.push_back({InputText(input)});") {
		t.Fatal("consumer copies move-only LiteRT-LM InputData through an initializer list")
	}
	for _, required := range []string{"batch.emplace_back();", "batch.back().emplace_back(InputText(input));"} {
		if !strings.Contains(source, required) {
			t.Fatalf("consumer source omits %q", required)
		}
	}
}

func TestLiteRTEmbeddingNoticesComeFromBazelClosureAndAreHashed(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	external := t.TempDir()
	writeArtifactFile(t, external, "repo_b/NOTICE.txt", "Beta notice\n")
	writeArtifactFile(t, external, "repo_a/LICENSE", "Alpha license\n")
	writeArtifactFile(t, external, "unused/LICENSE", "Unused license\n")
	closure := filepath.Join(t.TempDir(), "closure.txt")
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), "@repo_b//:b\n//python/g0litellama_embedding:litert-embedding-engine\n@repo_a//:a\n")
	policy := filepath.Join(t.TempDir(), "policy.json")
	writeArtifactFile(t, filepath.Dir(policy), filepath.Base(policy), `{"schemaVersion":1,"repositories":{}}`)
	notices := filepath.Join(t.TempDir(), "THIRD_PARTY_NOTICES.txt")
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policy, notices).CombinedOutput(); err != nil {
		t.Fatalf("notices: %v: %s", err, output)
	}
	contents := string(mustReadFile(t, notices))
	for _, required := range []string{"Repository: @repo_a", "Alpha license", "Repository: @repo_b", "Beta notice"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated notices omit %q:\n%s", required, contents)
		}
	}
	for _, required := range []string{"Dependency repositories: 2", "Repositories with notices: 2", "Repositories with audited exclusions: 0", "Notice files: 2"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated notices omit count %q:\n%s", required, contents)
		}
	}
	if strings.Contains(contents, "Unused license") {
		t.Fatalf("generated notices include repository outside closure:\n%s", contents)
	}

	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", contents)
	setArtifactExecutableModes(t, artifact)
	writeStrictProvenance(t, root, tool, artifact, "/usr/bin/python3")
	if output, err := exec.Command("/usr/bin/python3", tool, "prepare", artifact).CombinedOutput(); err != nil {
		t.Fatalf("prepare: %v: %s", err, output)
	}
	noticeSum := sha256.Sum256([]byte(contents))
	wantManifestLine := hex.EncodeToString(noticeSum[:]) + "  THIRD_PARTY_NOTICES.txt"
	if manifest := string(mustReadFile(t, filepath.Join(artifact, "SHA256SUMS"))); !strings.Contains(manifest, wantManifestLine) {
		t.Fatalf("SHA256SUMS omits generated notices: %s", manifest)
	}
	archive := filepath.Join(t.TempDir(), "embedding.zip")
	if output, err := exec.Command("/usr/bin/python3", tool, "package", artifact, archive).CombinedOutput(); err != nil {
		t.Fatalf("package: %v: %s", err, output)
	}
	reader, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	found := false
	for _, file := range reader.File {
		if file.Name == "THIRD_PARTY_NOTICES.txt" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("packaged archive omits THIRD_PARTY_NOTICES.txt")
	}
}

func TestLiteRTEmbeddingNoticesIncludeNonstandardLicenseFiles(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	external := t.TempDir()
	writeArtifactFile(t, external, "licenses/LICENSES/Apache-2.0.txt", "Apache License\n")
	writeArtifactFile(t, external, "readme/readme.txt", "Copyright holder\nYou may use, copy, modify this code for any purpose.\n")
	writeArtifactFile(t, external, "info/MiniZip64_info.txt", "License\nPermission is granted to use and redistribute this software.\n")
	closure := filepath.Join(t.TempDir(), "closure.txt")
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), "@licenses//:x\n@readme//:x\n@info//:x\n")
	policy := filepath.Join(t.TempDir(), "policy.json")
	writeArtifactFile(t, filepath.Dir(policy), filepath.Base(policy), `{"schemaVersion":1,"repositories":{}}`)
	notices := filepath.Join(t.TempDir(), "notices.txt")
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policy, notices).CombinedOutput(); err != nil {
		t.Fatalf("notices: %v: %s", err, output)
	}
	contents := string(mustReadFile(t, notices))
	for _, required := range []string{"LICENSES/Apache-2.0.txt", "readme.txt", "MiniZip64_info.txt", "Repositories with notices: 3"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("generated notices omit %q:\n%s", required, contents)
		}
	}
}

func TestLiteRTEmbeddingNoticesRequireEveryClosureRepository(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	external := t.TempDir()
	writeArtifactFile(t, external, "licensed/LICENSE", "license")
	if err := os.MkdirAll(filepath.Join(external, "excluded"), 0o755); err != nil {
		t.Fatal(err)
	}
	closure := filepath.Join(t.TempDir(), "closure.txt")
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), "@licensed//:x\n@excluded//:y\n")
	policy := filepath.Join(t.TempDir(), "policy.json")
	writeArtifactFile(t, filepath.Dir(policy), filepath.Base(policy), `{"schemaVersion":1,"repositories":{"excluded":"generated repository contains no redistributable source or license payload"}}`)
	notices := filepath.Join(t.TempDir(), "notices.txt")
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policy, notices).CombinedOutput(); err != nil {
		t.Fatalf("audited exclusion: %v: %s", err, output)
	}
	contents := string(mustReadFile(t, notices))
	for _, required := range []string{"Dependency repositories: 2", "Repositories with notices: 1", "Repositories with audited exclusions: 1", "Audited exclusion:"} {
		if !strings.Contains(contents, required) {
			t.Fatalf("notice evidence omits %q: %s", required, contents)
		}
	}
	writeArtifactFile(t, filepath.Dir(policy), filepath.Base(policy), `{"schemaVersion":1,"repositories":{}}`)
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policy, notices).CombinedOutput(); err == nil || !strings.Contains(string(output), "@excluded") {
		t.Fatalf("unaccounted repository = %v: %s", err, output)
	}
	writeArtifactFile(t, filepath.Dir(policy), filepath.Base(policy), `{"schemaVersion":1,"repositories":{"unknown":"not in closure"}}`)
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policy, notices).CombinedOutput(); err == nil || !strings.Contains(string(output), "outside the closure") {
		t.Fatalf("unknown exclusion = %v: %s", err, output)
	}
}

func TestLiteRTEmbeddingNoticesScopeGeneratedHostToolchainsByPlatform(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	var policy struct {
		Repositories map[string]any `json:"repositories"`
	}
	if err := json.Unmarshal(mustReadFile(t, filepath.Join(root, "native", "litert-embedding", "notice-exclusions.json")), &policy); err != nil {
		t.Fatal(err)
	}
	matrices := []struct {
		repository string
		platforms  []string
	}{
		{repository: "local_config_cc", platforms: []string{"linux", "windows"}},
		{repository: "local_config_xcode", platforms: []string{"darwin", "linux"}},
	}
	selected := make(map[string]any, len(matrices))
	external := t.TempDir()
	for _, matrix := range matrices {
		entry, ok := policy.Repositories[matrix.repository].(map[string]any)
		if !ok {
			t.Fatalf("%s exclusion is not platform-scoped", matrix.repository)
		}
		platforms, ok := entry["platforms"].([]any)
		if !ok || len(platforms) != len(matrix.platforms) {
			t.Fatalf("%s platforms = %#v", matrix.repository, platforms)
		}
		for index, expected := range matrix.platforms {
			if platforms[index] != expected {
				t.Fatalf("%s platforms = %#v", matrix.repository, platforms)
			}
		}
		selected[matrix.repository] = entry
		if err := os.MkdirAll(filepath.Join(external, matrix.repository), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := json.Marshal(map[string]any{"schemaVersion": 1, "repositories": selected})
	if err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	writeArtifactFile(t, filepath.Dir(policyPath), filepath.Base(policyPath), string(payload))
	closure := filepath.Join(t.TempDir(), "closure.txt")
	labels, ok := map[string]string{
		"darwin":  "@local_config_xcode//:toolchain\n",
		"linux":   "@local_config_cc//:toolchain\n@local_config_xcode//:toolchain\n",
		"windows": "@local_config_cc//:toolchain\n",
	}[runtime.GOOS]
	if !ok {
		t.Fatalf("unsupported test platform: %s", runtime.GOOS)
	}
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), labels)
	notices := filepath.Join(t.TempDir(), "notices.txt")
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policyPath, notices).CombinedOutput(); err != nil {
		t.Fatalf("generated host toolchain exclusions: %v: %s", err, output)
	}
	if err := os.MkdirAll(filepath.Join(external, "unknown_repository"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), labels+"@unknown_repository//:dependency\n")
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policyPath, notices).CombinedOutput(); err == nil || !strings.Contains(string(output), "@unknown_repository") {
		t.Fatalf("unknown repository = %v: %s", err, output)
	}
}

func TestLiteRTEmbeddingNoticesIgnoreForeignPlatformExclusions(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	external := t.TempDir()
	writeArtifactFile(t, external, "licensed/LICENSE", "license")
	closure := filepath.Join(t.TempDir(), "closure.txt")
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), "@licensed//:x\n")
	foreignPlatform := "linux"
	if runtime.GOOS == foreignPlatform {
		foreignPlatform = "darwin"
	}
	payload, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"repositories": map[string]any{
			"foreign_toolchain": map[string]any{
				"reason":    "generated only on another platform",
				"platforms": []string{foreignPlatform},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	policy := filepath.Join(t.TempDir(), "policy.json")
	writeArtifactFile(t, filepath.Dir(policy), filepath.Base(policy), string(payload))
	notices := filepath.Join(t.TempDir(), "notices.txt")
	if output, err := exec.Command("/usr/bin/python3", tool, "notices", closure, external, policy, notices).CombinedOutput(); err != nil {
		t.Fatalf("foreign-platform exclusion: %v: %s", err, output)
	}
}

func TestLiteRTEmbeddingBuildGeneratesNoticesFromBazelClosure(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	if !strings.Contains(script, "litert-embedding-artifact.py\" notices") {
		t.Fatal("build does not generate notices from the resolved Bazel closure")
	}
	if strings.Contains(script, "LITERT_EMBEDDING_THIRD_PARTY_NOTICES") {
		t.Fatal("build accepts unverified external notices")
	}
	for _, required := range []string{"notice-exclusions.json", "PROVENANCE.json", "MACOSX_DEPLOYMENT_TARGET", "--macos_minimum_os", "--host_macos_minimum_os", "otool", "provenance-before.json", "provenance-after.json", " capture ", " finalize "} {
		if !strings.Contains(script, required) {
			t.Fatalf("build omits %q", required)
		}
	}
	if strings.Count(script, `"${bazel_platform_flags[@]}"`) < 3 {
		t.Fatal("build and closure queries do not share the frozen platform flags")
	}
	if !strings.Contains(script, `cmp -s "$provenance_before" "$provenance_after"`) {
		t.Fatal("build does not reject artifact-affecting input drift")
	}
}

func TestLiteRTEmbeddingBuildPinsNativePlatformLibraries(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	for _, required := range []string{
		"Darwin)", "Linux)", "MINGW*|MSYS*|CYGWIN*)",
		"prebuilt/macos_arm64", "prebuilt/linux_x86_64", "prebuilt/linux_arm64", "prebuilt/windows_x86_64",
		"libGemmaModelConstraintProvider.dylib", "libLiteRt.dylib", "libLiteRtMetalAccelerator.dylib",
		"libLiteRtTopKMetalSampler.dylib", "libLiteRtTopKWebGpuSampler.dylib",
		"libLiteRtWebGpuAccelerator.dylib", "libwebgpu_dawn.dylib",
		"libGemmaModelConstraintProvider.so", "libLiteRt.so", "libLiteRtTopKWebGpuSampler.so",
		"libLiteRtWebGpuAccelerator.so", "libwebgpu_dawn.so",
		"libGemmaModelConstraintProvider.dll", "libLiteRt.dll", "libLiteRtTopKWebGpuSampler.dll",
		"libLiteRtWebGpuAccelerator.dll", "libwebgpu_dawn.dll",
		"engine_suffix='.exe'", "$artifact_root/lib",
		"pinned accelerator library must not be a symlink", "missing pinned accelerator library",
		"empty pinned accelerator library",
	} {
		if !strings.Contains(script, required) {
			t.Fatalf("build script omits %q", required)
		}
	}
	for _, forbidden := range []string{"library_glob", "*.dylib", "*.so", "*.dll", "*.lib"} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("build script uses non-exact library selection %q", forbidden)
		}
	}
}

func TestLiteRTEmbeddingBuildResolvesWindowsBazelExecutable(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	resolver := `case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    if [[ "$bazel_executable" != *.exe && -f "$bazel_executable.exe" ]]; then
      bazel_executable="$bazel_executable.exe"
    fi
    ;;
esac`
	if !strings.Contains(script, resolver) {
		t.Fatal("build script does not normalize the Windows Bazel executable")
	}
}

func TestLiteRTEmbeddingBuildUsesDriveFreeWindowsOverlayPath(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	for _, required := range []string{
		`package_path_root="$package_root"`,
		`os.path.relpath(sys.argv[2], sys.argv[1]).replace(os.sep, "/")`,
	} {
		if !strings.Contains(script, required) {
			t.Fatalf("build script omits Windows overlay path handling %q", required)
		}
	}
	if strings.Count(script, `--package_path="%workspace%:$package_path_root"`) != 3 {
		t.Fatal("build and closure queries do not share the drive-free overlay path")
	}
	if strings.Contains(script, `--package_path="%workspace%:$package_root"`) {
		t.Fatal("build passes the drive-qualified overlay path to Bazel")
	}
}

func TestLiteRTEmbeddingBuildStopsWindowsBazelBeforeCleanup(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	cleanup := `cleanup() {
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
      (cd "$source_root" && "$bazel_executable" --output_user_root="$temp_root/bazel" --output_base="$temp_root/output" shutdown) >/dev/null 2>&1 || true
      ;;
    *)
      chmod -R u+w "$temp_root" 2>/dev/null || true
      ;;
  esac
  rm -rf "$temp_root" || true
}`
	if !strings.Contains(script, cleanup) {
		t.Fatal("build cleanup does not stop the Windows Bazel server before direct deletion")
	}
}

func TestLiteRTEmbeddingBuildOwnsFixedShortWindowsRoot(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	selection := `case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    temp_root="/c/w"
    if [[ -e "$temp_root" ]]; then
      echo "ERROR: Windows build root already exists: $temp_root" >&2
      exit 1
    fi
    mkdir "$temp_root"
    ;;
  *)
    temp_root="$(mktemp -d)"
    ;;
esac`
	selectionIndex := strings.Index(script, selection)
	if selectionIndex < 0 {
		t.Fatal("build does not reserve the fixed short Windows root")
	}
	trapIndex := strings.Index(script, "trap cleanup EXIT")
	if trapIndex < selectionIndex+len(selection) || !strings.Contains(script, `rm -rf "$temp_root" || true`) {
		t.Fatal("build cleanup can remove a Windows root it did not create")
	}
}

func TestLiteRTEmbeddingBuildStripsWindowsBazelOutputPaths(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "build-litert-embedding-fixture.sh")))
	windowsFlags := `    bazel_platform_flags+=("--experimental_output_paths=strip")
    bazel_flags_json='["--experimental_output_paths=strip"]'
    engine_suffix='.exe'`
	if !strings.Contains(script, windowsFlags) {
		t.Fatal("build does not bind stripped Bazel output paths to Windows provenance")
	}
	if strings.Count(script, "--experimental_output_paths=strip") != 2 {
		t.Fatal("stripped Bazel output paths are not Windows-only")
	}
}

func TestLiteRTEmbeddingFixtureUsesTokensWithinLookupTable(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	script := string(mustReadFile(t, filepath.Join(root, "scripts", "verify-litert-embedding-fixture.sh")))
	if !strings.Contains(script, `"input": ["a", "the"]`) {
		t.Fatal("fixture verification inputs exceed the official fixture's 100-row lookup table")
	}
}

func TestLiteRTEmbeddingProvenanceBindsEveryBuildInput(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	setArtifactExecutableModes(t, artifact)
	provenance := writeStrictProvenance(t, root, tool, artifact, "/usr/bin/python3")

	var value map[string]any
	if err := json.Unmarshal(mustReadFile(t, provenance), &value); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schemaVersion", "platform", "upstream", "inputs", "toolchains", "bazel", "outputs"} {
		if _, ok := value[key]; !ok {
			t.Fatalf("provenance omits %q: %#v", key, value)
		}
	}
	inputs := value["inputs"].(map[string]any)
	goFiles := provenancePaths(t, inputs["go"].(map[string]any))
	for _, required := range []string{"cmd/g0litellama-litert-embedding/main.go", "internal/litertembedding/bridge.go", "go.mod", "go.sum"} {
		if !containsString(goFiles, required) {
			t.Fatalf("Go provenance omits %q: %#v", required, goFiles)
		}
	}
	buildFiles := provenancePaths(t, inputs["build"].(map[string]any))
	for _, required := range []string{"scripts/build-litert-embedding-fixture.sh", "scripts/litert-embedding-artifact.py", "scripts/check-litert-v015-source-contract.py", "native/litert-embedding/source-contract.json", "native/litert-embedding/notice-exclusions.json"} {
		if !containsString(buildFiles, required) {
			t.Fatalf("build provenance omits %q: %#v", required, buildFiles)
		}
	}
}

func TestLiteRTEmbeddingArtifactRejectsMalformedProvenanceAndPayload(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	setArtifactExecutableModes(t, artifact)
	writeStrictProvenance(t, root, tool, artifact, "/usr/bin/python3")
	if output, err := exec.Command("/usr/bin/python3", tool, "prepare", artifact).CombinedOutput(); err != nil {
		t.Fatalf("valid strict provenance under system Python 3.9: %v: %s", err, output)
	}

	t.Run("legacy schema", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		writeArtifactFile(t, copy, "PROVENANCE.json", `{"schemaVersion":1}`)
		assertArtifactError(t, tool, copy, "unsupported provenance schema")
	})
	t.Run("schema only", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		writeArtifactFile(t, copy, "PROVENANCE.json", `{"schemaVersion":2}`)
		assertArtifactError(t, tool, copy, "provenance fields")
	})
	t.Run("extra field", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		value := readProvenance(t, copy)
		value["unexpected"] = true
		writeJSONFile(t, filepath.Join(copy, "PROVENANCE.json"), value)
		assertArtifactError(t, tool, copy, "provenance fields")
	})
	t.Run("platform", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		value := readProvenance(t, copy)
		value["platform"].(map[string]any)["os"] = "plan9"
		writeJSONFile(t, filepath.Join(copy, "PROVENANCE.json"), value)
		assertArtifactError(t, tool, copy, "platform")
	})
	t.Run("output digest", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		value := readProvenance(t, copy)
		value["outputs"].([]any)[0].(map[string]any)["sha256"] = strings.Repeat("0", 64)
		writeJSONFile(t, filepath.Join(copy, "PROVENANCE.json"), value)
		assertArtifactError(t, tool, copy, "output digest")
	})
	t.Run("executable mode", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		if err := os.Chmod(filepath.Join(copy, "bin", "litert-embedding-engine"), 0o644); err != nil {
			t.Fatal(err)
		}
		assertArtifactError(t, tool, copy, "mode")
	})
	t.Run("extra payload", func(t *testing.T) {
		copy := copyArtifact(t, artifact)
		writeArtifactFile(t, copy, "extra.txt", "not declared")
		assertArtifactError(t, tool, copy, "payload filenames")
	})
}

func TestLiteRTEmbeddingSourceContractChecksExactCommitLabelsAndProofs(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	writeArtifactFile(t, source, "runtime/core/BUILD", "cc_library(\n    name = \"embedding_engine_impl\",\n)\n")
	writeArtifactFile(t, source, "runtime/core/embedding_engine_impl.h", "class EmbeddingEngineImpl {};\n")
	writeArtifactFile(t, source, "python/litert_lm/engine.py", "settings = create_settings()\nengine = create_engine(settings)\n")
	git := func(args ...string) string {
		command := exec.Command("git", append([]string{"-C", source}, args...)...)
		command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "fixture")
	commit := git("rev-parse", "HEAD")
	git("tag", "v0.15.0")
	compatibilityContract := map[string]any{
		"schemaVersion":  2,
		"packageVersion": "0.15.0",
		"upstreamCommit": commit,
		"patches": []map[string]any{{
			"sourcePath":          "python/litert_lm/engine.py",
			"installedModulePath": "litert_lm/engine.py",
			"beforeSha256":        hex.EncodeToString(sha256.New().Sum(nil)),
			"afterSha256":         hex.EncodeToString(sha256.New().Sum(nil)),
			"replacements": []map[string]string{{
				"old": "settings = create_settings()\n",
				"new": "settings = create_settings()\napply_gpu_decode_steps()\n",
			}},
		}},
	}
	contract := map[string]any{
		"schemaVersion":        1,
		"upstream":             map[string]any{"repository": "https://example.invalid/LiteRT-LM", "tag": "v0.15.0", "commit": commit},
		"labels":               []string{"//runtime/core:embedding_engine_impl"},
		"headers":              []string{"runtime/core/embedding_engine_impl.h"},
		"proofs":               []map[string]any{{"path": "python/litert_lm/engine.py", "contains": []string{"settings = create_settings()", "engine = create_engine(settings)"}}},
		"compatibilityPatches": []map[string]any{compatibilityContract},
	}
	before := sha256.Sum256([]byte("settings = create_settings()\nengine = create_engine(settings)\n"))
	after := sha256.Sum256([]byte("settings = create_settings()\napply_gpu_decode_steps()\nengine = create_engine(settings)\n"))
	patch := compatibilityContract["patches"].([]map[string]any)[0]
	patch["beforeSha256"] = hex.EncodeToString(before[:])
	patch["afterSha256"] = hex.EncodeToString(after[:])
	data, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	contractPath := filepath.Join(t.TempDir(), "contract.json")
	if err := os.WriteFile(contractPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	checker := filepath.Join(root, "scripts", "check-litert-v015-source-contract.py")
	if output, err := exec.Command("/usr/bin/python3", checker, source, contractPath).CombinedOutput(); err != nil {
		t.Fatalf("valid source contract: %v: %s", err, output)
	}
	compatibilityContract["upstreamCommit"] = "wrong-commit"
	data, err = json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/usr/bin/python3", checker, source, contractPath).CombinedOutput(); err == nil || !strings.Contains(string(output), "upstream commit") {
		t.Fatalf("mismatched compatibility commit = %v: %s", err, output)
	}
	compatibilityContract["upstreamCommit"] = commit
	patch["beforeSha256"] = strings.Repeat("0", sha256.Size*2)
	data, err = json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/usr/bin/python3", checker, source, contractPath).CombinedOutput(); err == nil || !strings.Contains(string(output), "before SHA-256") {
		t.Fatalf("unguarded compatibility patch = %v: %s", err, output)
	}
	patch["beforeSha256"] = hex.EncodeToString(before[:])
	consumerRoot := filepath.Dir(contractPath)
	writeArtifactFile(t, consumerRoot, "bazel-overlay/python/g0litellama_embedding/BUILD", "deps = [\"//runtime/core:embedding_engine_impl\"]\n")
	writeArtifactFile(t, consumerRoot, "bazel-overlay/python/g0litellama_embedding/main.cc", "#include \"runtime/core/embedding_engine_impl.h\"\nbatch.push_back({InputText(input)});\n")
	contract["consumer"] = map[string]any{
		"overlayRoot":    "bazel-overlay",
		"buildFile":      "bazel-overlay/python/g0litellama_embedding/BUILD",
		"sourceFile":     "bazel-overlay/python/g0litellama_embedding/main.cc",
		"target":         "//python/g0litellama_embedding:litert-embedding-engine",
		"sourceContains": []string{"batch.emplace_back();"},
		"sourceAbsent":   []string{"batch.push_back({InputText(input)});"},
	}
	data, err = json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/usr/bin/python3", checker, source, contractPath).CombinedOutput(); err == nil || !strings.Contains(string(output), "consumer source") {
		t.Fatalf("move-unsafe consumer = %v: %s", err, output)
	}
	contract["labels"] = []string{"//runtime/core:missing_embedding_engine_impl"}
	data, err = json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/usr/bin/python3", checker, source, contractPath).CombinedOutput(); err == nil || !strings.Contains(string(output), "embedding_engine_impl") {
		t.Fatalf("missing label = %v: %s", err, output)
	}
}

func TestLiteRTEmbeddingSourceContractHashesEveryOverlayInputAndRejectsShadowing(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	checker := filepath.Join(root, "scripts", "check-litert-v015-source-contract.py")
	makeSource := func(shadow bool) (string, string) {
		t.Helper()
		source := t.TempDir()
		writeArtifactFile(t, source, "README.md", "fixture\n")
		if shadow {
			writeArtifactFile(t, source, "python/g0litellama_embedding/BUILD", "# upstream shadow\n")
		}
		command := exec.Command("git", "-C", source, "init", "-q")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, output)
		}
		for _, args := range [][]string{{"add", "."}, {"-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-qm", "fixture"}} {
			if output, err := exec.Command("git", append([]string{"-C", source}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, output)
			}
		}
		commitBytes, err := exec.Command("git", "-C", source, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		commit := strings.TrimSpace(string(commitBytes))
		if output, err := exec.Command("git", "-C", source, "tag", "v0.15.0").CombinedOutput(); err != nil {
			t.Fatalf("git tag: %v: %s", err, output)
		}
		return source, commit
	}
	writeContract := func(commit string) string {
		t.Helper()
		contractRoot := t.TempDir()
		writeArtifactFile(t, contractRoot, "bazel-overlay/python/g0litellama_embedding/BUILD", "cc_binary(name = \"litert-embedding-engine\")\n")
		writeArtifactFile(t, contractRoot, "bazel-overlay/python/g0litellama_embedding/main.cc", "int main() { return 0; }\n")
		contract := map[string]any{
			"schemaVersion": 1,
			"upstream":      map[string]any{"repository": "https://example.invalid/LiteRT-LM", "tag": "v0.15.0", "commit": commit},
			"consumer": map[string]any{
				"overlayRoot": "bazel-overlay",
				"buildFile":   "bazel-overlay/python/g0litellama_embedding/BUILD",
				"sourceFile":  "bazel-overlay/python/g0litellama_embedding/main.cc",
				"target":      "//python/g0litellama_embedding:litert-embedding-engine",
			},
		}
		data, err := json.Marshal(contract)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(contractRoot, "contract.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	source, commit := makeSource(false)
	contract := writeContract(commit)
	first := filepath.Join(t.TempDir(), "first.json")
	if output, err := exec.Command("/usr/bin/python3", checker, source, contract, first).CombinedOutput(); err != nil {
		t.Fatalf("first provenance: %v: %s", err, output)
	}
	var firstProvenance struct {
		Overlay struct {
			SHA256 string `json:"sha256"`
			Inputs []any  `json:"inputs"`
		} `json:"overlay"`
	}
	if err := json.Unmarshal(mustReadFile(t, first), &firstProvenance); err != nil {
		t.Fatal(err)
	}
	writeArtifactFile(t, filepath.Dir(contract), "bazel-overlay/untracked.input", "included")
	second := filepath.Join(t.TempDir(), "second.json")
	if output, err := exec.Command("/usr/bin/python3", checker, source, contract, second).CombinedOutput(); err != nil {
		t.Fatalf("second provenance: %v: %s", err, output)
	}
	var secondProvenance struct {
		Overlay struct {
			SHA256 string `json:"sha256"`
			Inputs []any  `json:"inputs"`
		} `json:"overlay"`
	}
	if err := json.Unmarshal(mustReadFile(t, second), &secondProvenance); err != nil {
		t.Fatal(err)
	}
	if firstProvenance.Overlay.SHA256 == secondProvenance.Overlay.SHA256 || len(secondProvenance.Overlay.Inputs) != len(firstProvenance.Overlay.Inputs)+1 {
		t.Fatalf("overlay provenance did not include the untracked input: %#v %#v", firstProvenance, secondProvenance)
	}

	shadowSource, shadowCommit := makeSource(true)
	shadowContract := writeContract(shadowCommit)
	if output, err := exec.Command("/usr/bin/python3", checker, shadowSource, shadowContract).CombinedOutput(); err == nil || !strings.Contains(string(output), "shadows the consumer overlay") {
		t.Fatalf("shadowed overlay = %v: %s", err, output)
	}
}

func TestLiteRTEmbeddingManifestPinsNoticesChecksumsAndUnpublishedTargets(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Upstream struct {
			Commit string `json:"commit"`
		} `json:"upstream"`
		Files                      []string          `json:"files"`
		RedistributionRequirements map[string]string `json:"redistributionRequirements"`
		Targets                    []struct {
			Status string `json:"status"`
			URL    string `json:"url"`
			SHA256 string `json:"sha256"`
		} `json:"targets"`
	}
	data := mustReadFile(t, filepath.Join(root, "native", "litert-embedding", "artifacts.json"))
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Upstream.Commit != "2117fc4314670e00047bc8469783f02a68c33f0c" {
		t.Fatalf("upstream commit = %q", manifest.Upstream.Commit)
	}
	for _, required := range []string{"LICENSES/LiteRT-LM.txt", "PROVENANCE.json", "THIRD_PARTY_NOTICES.txt", "SHA256SUMS"} {
		if !containsString(manifest.Files, required) {
			t.Fatalf("manifest files omit %q: %#v", required, manifest.Files)
		}
	}
	if len(manifest.RedistributionRequirements) != 4 {
		t.Fatalf("redistribution requirements = %#v", manifest.RedistributionRequirements)
	}
	for _, target := range manifest.Targets {
		if target.Status != "unpublished" || target.URL != "" || target.SHA256 != "" {
			t.Fatalf("published target without release evidence: %#v", target)
		}
	}
	var contract struct {
		Capabilities map[string]struct {
			Status          string `json:"status"`
			ManagedExposure string `json:"managedExposure"`
		} `json:"capabilities"`
	}
	data = mustReadFile(t, filepath.Join(root, "native", "litert-embedding", "source-contract.json"))
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	gpu := contract.Capabilities["gpuDecodeStepsPerSync"]
	if gpu.Status != "managed-exact-hash-patch" || gpu.ManagedExposure != "artisan-gpu-effective-only" {
		t.Fatalf("GPU decode capability = %#v", gpu)
	}
}

func TestLiteRTEmbeddingCaptureUsesPinnedSourceWorkspaceForBazelVersion(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	setArtifactExecutableModes(t, artifact)
	writeStrictProvenance(t, root, filepath.Join(root, "scripts", "litert-embedding-artifact.py"), artifact, "/usr/bin/python3")
	toolchains := readProvenance(t, artifact)["toolchains"].(map[string]any)
	bazel := toolchains["bazel"].(map[string]any)
	if bazel["version"] != "bazel workspace-selected-8.4.1" {
		t.Fatalf("Bazel version = %q", bazel["version"])
	}
}

func TestLiteRTEmbeddingArtifactRecordsAndChecksPlatformLibraries(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	setArtifactExecutableModes(t, artifact)
	writeStrictProvenance(t, root, tool, artifact, "/usr/bin/python3")

	outputs := readProvenance(t, artifact)["outputs"].([]any)
	outputPaths := make(map[string]bool, len(outputs))
	for _, output := range outputs {
		outputPaths[output.(map[string]any)["path"].(string)] = true
	}
	if output, err := exec.Command("/usr/bin/python3", tool, "prepare", artifact).CombinedOutput(); err != nil {
		t.Fatalf("prepare artifact with accelerator library: %v: %s", err, output)
	}
	manifest := string(mustReadFile(t, filepath.Join(artifact, "SHA256SUMS")))
	for _, library := range artifactPlatformLibraries("darwin/arm64") {
		if !outputPaths[library] {
			t.Fatalf("provenance outputs omit %s: %#v", library, outputs)
		}
		if !strings.Contains(manifest, " "+library+"\n") {
			t.Fatalf("SHA256SUMS omits %s: %s", library, manifest)
		}
	}
}

func TestLiteRTEmbeddingArtifactEnforcesNativePlatformLibraries(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	for _, platform := range []string{"darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64"} {
		t.Run(platform, func(t *testing.T) {
			artifact := t.TempDir()
			suffix := ""
			if strings.HasPrefix(platform, "windows/") {
				suffix = ".exe"
			}
			writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding"+suffix, "bridge")
			writeArtifactFile(t, artifact, "bin/litert-embedding-engine"+suffix, "engine")
			writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
			writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
			setArtifactExecutableModesForPlatform(t, artifact, platform)
			writeStrictProvenanceForPlatform(t, root, tool, artifact, "/usr/bin/python3", platform)
			if output, err := exec.Command("/usr/bin/python3", tool, "prepare", artifact).CombinedOutput(); err != nil {
				t.Fatalf("prepare %s: %v: %s", platform, err, output)
			}
			outputs := readProvenance(t, artifact)["outputs"].([]any)
			manifest := string(mustReadFile(t, filepath.Join(artifact, "SHA256SUMS")))
			for _, library := range artifactPlatformLibraries(platform) {
				found := false
				for _, output := range outputs {
					found = found || output.(map[string]any)["path"] == library
				}
				if !found || !strings.Contains(manifest, " "+library+"\n") {
					t.Fatalf("%s provenance or SHA256SUMS omits %s", platform, library)
				}
			}

			missing := copyArtifact(t, artifact)
			if err := os.Remove(filepath.Join(missing, filepath.FromSlash(artifactPlatformLibraries(platform)[0]))); err != nil {
				t.Fatal(err)
			}
			assertArtifactError(t, tool, missing, "output digest mismatch")

			extra := copyArtifact(t, artifact)
			writeArtifactFile(t, extra, "lib/extra"+filepath.Ext(artifactPlatformLibraries(platform)[0]), "extra")
			assertArtifactError(t, tool, extra, "payload filenames differ")
		})
	}

	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding.exe", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine.exe", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	setArtifactExecutableModesForPlatform(t, artifact, "windows/amd64")
	writeStrictProvenanceForPlatform(t, root, tool, artifact, "/usr/bin/python3", "windows/amd64")
	writeArtifactFile(t, artifact, "lib/libLiteRtTopKWebGpuSampler.so", "wrong platform library")
	assertArtifactError(t, tool, artifact, "payload filenames differ")

	empty := copyArtifact(t, artifact)
	if err := os.Remove(filepath.Join(empty, "lib", "libLiteRtTopKWebGpuSampler.so")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(empty, filepath.FromSlash(artifactPlatformLibraries("windows/amd64")[0])), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	assertArtifactError(t, tool, empty, "output digest mismatch")

	symlinked := copyArtifact(t, artifact)
	if err := os.Remove(filepath.Join(symlinked, "lib", "libLiteRtTopKWebGpuSampler.so")); err != nil {
		t.Fatal(err)
	}
	library := filepath.Join(symlinked, filepath.FromSlash(artifactPlatformLibraries("windows/amd64")[0]))
	if err := os.Remove(library); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(filepath.FromSlash(artifactPlatformLibraries("windows/amd64")[1])), library); err != nil {
		t.Fatal(err)
	}
	assertArtifactError(t, tool, symlinked, "symbolic link")

	missing := copyArtifact(t, artifact)
	if err := os.RemoveAll(filepath.Join(missing, "lib")); err != nil {
		t.Fatal(err)
	}
	assertArtifactError(t, tool, missing, "output digest mismatch")
}

func TestLiteRTEmbeddingArtifactSkipsWindowsOutputModeBitsOnly(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	for _, test := range []struct {
		platform string
		wantErr  bool
	}{
		{platform: "darwin/arm64", wantErr: true},
		{platform: "linux/amd64", wantErr: true},
		{platform: "windows/amd64", wantErr: false},
	} {
		t.Run(test.platform, func(t *testing.T) {
			artifact := t.TempDir()
			suffix := ""
			if strings.HasPrefix(test.platform, "windows/") {
				suffix = ".exe"
			}
			writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding"+suffix, "bridge")
			writeArtifactFile(t, artifact, "bin/litert-embedding-engine"+suffix, "engine")
			writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
			writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
			setArtifactExecutableModesForPlatform(t, artifact, test.platform)
			writeStrictProvenanceForPlatform(t, root, tool, artifact, "/usr/bin/python3", test.platform)
			for _, output := range readProvenance(t, artifact)["outputs"].([]any) {
				entry := output.(map[string]any)
				wantMode := "0644"
				if strings.HasPrefix(entry["path"].(string), "bin/") {
					wantMode = "0755"
				}
				if entry["mode"] != wantMode {
					t.Fatalf("provenance mode for %s = %q, want %s", entry["path"], entry["mode"], wantMode)
				}
			}
			for _, name := range []string{"bin/g0litellama-litert-embedding" + suffix, "bin/litert-embedding-engine" + suffix} {
				if err := os.Chmod(filepath.Join(artifact, filepath.FromSlash(name)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			output, err := exec.Command("/usr/bin/python3", tool, "prepare", artifact).CombinedOutput()
			if test.wantErr {
				if err == nil || !strings.Contains(string(output), "mode") {
					t.Fatalf("prepare non-executable %s = %v, want mode error: %s", test.platform, err, output)
				}
			} else if err != nil {
				t.Fatalf("prepare Windows NTFS-style modes: %v: %s", err, output)
			} else {
				for _, name := range append(artifactPlatformLibraries(test.platform), "PROVENANCE.json", "SHA256SUMS") {
					if err := os.Chmod(filepath.Join(artifact, filepath.FromSlash(name)), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if output, err := exec.Command("/usr/bin/python3", tool, "verify", artifact).CombinedOutput(); err != nil {
					t.Fatalf("verify Windows NTFS-style modes: %v: %s", err, output)
				}
			}
		})
	}
}

func TestLiteRTEmbeddingWindowsProvenanceRequiresStrippedOutputPaths(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "scripts", "litert-embedding-artifact.py")
	artifact := t.TempDir()
	writeArtifactFile(t, artifact, "bin/g0litellama-litert-embedding.exe", "bridge")
	writeArtifactFile(t, artifact, "bin/litert-embedding-engine.exe", "engine")
	writeArtifactFile(t, artifact, "LICENSES/LiteRT-LM.txt", "Apache License 2.0")
	writeArtifactFile(t, artifact, "THIRD_PARTY_NOTICES.txt", "generated notices")
	setArtifactExecutableModesForPlatform(t, artifact, "windows/amd64")
	writeStrictProvenanceForPlatform(t, root, tool, artifact, "/usr/bin/python3", "windows/amd64")
	provenance := readProvenance(t, artifact)
	flags := provenance["bazel"].(map[string]any)["flags"].([]any)
	if len(flags) != 1 || flags[0] != "--experimental_output_paths=strip" {
		t.Fatalf("Windows Bazel flags = %#v", flags)
	}
	provenance["bazel"].(map[string]any)["flags"] = []string{"--experimental_output_paths=content"}
	writeJSONFile(t, filepath.Join(artifact, "PROVENANCE.json"), provenance)
	assertArtifactError(t, tool, artifact, "Bazel flags differ from the frozen platform flags")
}

func writeArtifactFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setArtifactExecutableModes(t *testing.T, artifact string) {
	t.Helper()
	setArtifactExecutableModesForPlatform(t, artifact, "darwin/arm64")
}

func setArtifactExecutableModesForPlatform(t *testing.T, artifact, platform string) {
	t.Helper()
	suffix := ""
	if strings.HasPrefix(platform, "windows/") {
		suffix = ".exe"
	}
	for _, name := range []string{"bin/g0litellama-litert-embedding" + suffix, "bin/litert-embedding-engine" + suffix} {
		if err := os.Chmod(filepath.Join(artifact, filepath.FromSlash(name)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func writeStrictProvenance(t *testing.T, root, tool, artifact, python string) string {
	t.Helper()
	return writeStrictProvenanceForPlatform(t, root, tool, artifact, python, "darwin/arm64")
}

func writeStrictProvenanceForPlatform(t *testing.T, root, tool, artifact, python, platform string) string {
	t.Helper()
	for _, library := range artifactPlatformLibraries(platform) {
		if _, err := os.Stat(filepath.Join(artifact, filepath.FromSlash(library))); os.IsNotExist(err) {
			writeArtifactFile(t, artifact, library, "accelerator")
		}
	}
	buildHash := sha256.Sum256([]byte("build"))
	mainHash := sha256.Sum256([]byte("main"))
	overlayFiles := []map[string]string{
		{"path": "python/g0litellama_embedding/BUILD", "sha256": hex.EncodeToString(buildHash[:])},
		{"path": "python/g0litellama_embedding/main.cc", "sha256": hex.EncodeToString(mainHash[:])},
	}
	overlayAggregate := sha256.New()
	for _, file := range overlayFiles {
		overlayAggregate.Write([]byte(file["path"]))
		overlayAggregate.Write([]byte{0})
		overlayAggregate.Write([]byte(file["sha256"]))
		overlayAggregate.Write([]byte{'\n'})
	}
	source := map[string]any{
		"schemaVersion": 1,
		"upstream": map[string]any{
			"repository": "https://github.com/google-ai-edge/LiteRT-LM",
			"tag":        "v0.15.0",
			"commit":     "2117fc4314670e00047bc8469783f02a68c33f0c",
		},
		"overlay": map[string]any{
			"sha256": hex.EncodeToString(overlayAggregate.Sum(nil)),
			"inputs": overlayFiles,
		},
	}
	sourcePath := filepath.Join(t.TempDir(), "source.json")
	writeJSONFile(t, sourcePath, source)
	sourceWorkspace := t.TempDir()
	writeArtifactFile(t, sourceWorkspace, ".bazelversion", "workspace-selected-8.4.1\n")
	bazel := filepath.Join(t.TempDir(), "bazel")
	writeArtifactFile(t, filepath.Dir(bazel), filepath.Base(bazel), "#!/bin/sh\nprintf 'bazel %s\\n' \"$(cat .bazelversion)\"\n")
	if err := os.Chmod(bazel, 0o755); err != nil {
		t.Fatal(err)
	}
	flags, deploymentTarget := artifactPlatformFlags(platform)
	snapshot := filepath.Join(t.TempDir(), "snapshot.json")
	command := exec.Command(python, tool, "capture", root, sourcePath, sourceWorkspace, bazel, platform, deploymentTarget, flags, snapshot)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("capture provenance: %v: %s", err, output)
	}
	closure := filepath.Join(t.TempDir(), "closure.txt")
	writeArtifactFile(t, filepath.Dir(closure), filepath.Base(closure), "@repo//:target\n")
	provenance := filepath.Join(artifact, "PROVENANCE.json")
	command = exec.Command(python, tool, "finalize", snapshot, closure, artifact)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("finalize provenance: %v: %s", err, output)
	}
	return provenance
}

func artifactPlatformLibraries(platform string) []string {
	switch strings.Split(platform, "/")[0] {
	case "darwin":
		return []string{
			"lib/libGemmaModelConstraintProvider.dylib",
			"lib/libLiteRt.dylib",
			"lib/libLiteRtMetalAccelerator.dylib",
			"lib/libLiteRtTopKMetalSampler.dylib",
			"lib/libLiteRtTopKWebGpuSampler.dylib",
			"lib/libLiteRtWebGpuAccelerator.dylib",
			"lib/libwebgpu_dawn.dylib",
		}
	case "linux":
		return []string{
			"lib/libGemmaModelConstraintProvider.so",
			"lib/libLiteRt.so",
			"lib/libLiteRtTopKWebGpuSampler.so",
			"lib/libLiteRtWebGpuAccelerator.so",
			"lib/libwebgpu_dawn.so",
		}
	case "windows":
		return []string{
			"lib/libGemmaModelConstraintProvider.dll",
			"lib/libLiteRt.dll",
			"lib/libLiteRtTopKWebGpuSampler.dll",
			"lib/libLiteRtWebGpuAccelerator.dll",
			"lib/libwebgpu_dawn.dll",
		}
	default:
		return nil
	}
}

func artifactPlatformFlags(platform string) (string, string) {
	if strings.HasPrefix(platform, "darwin/") {
		return `["--macos_minimum_os=12.0","--host_macos_minimum_os=12.0","--action_env=MACOSX_DEPLOYMENT_TARGET=12.0","--host_action_env=MACOSX_DEPLOYMENT_TARGET=12.0","--copt=-mmacosx-version-min=12.0","--linkopt=-mmacosx-version-min=12.0"]`, "12.0"
	}
	if strings.HasPrefix(platform, "windows/") {
		return `["--experimental_output_paths=strip"]`, "-"
	}
	return `[]`, "-"
}

func provenancePaths(t *testing.T, group map[string]any) []string {
	t.Helper()
	files, ok := group["files"].([]any)
	if !ok {
		t.Fatalf("provenance files = %#v", group["files"])
	}
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.(map[string]any)["path"].(string))
	}
	return paths
}

func copyArtifact(t *testing.T, source string) string {
	t.Helper()
	destination := t.TempDir()
	err := filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil || relative == "." {
			return err
		}
		target := filepath.Join(destination, relative)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
	return destination
}

func readProvenance(t *testing.T, artifact string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(mustReadFile(t, filepath.Join(artifact, "PROVENANCE.json")), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func writeJSONFile(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertArtifactError(t *testing.T, tool, artifact, want string) {
	t.Helper()
	output, err := exec.Command("/usr/bin/python3", tool, "verify", artifact).CombinedOutput()
	if err == nil || !strings.Contains(string(output), want) {
		t.Fatalf("verify malformed artifact = %v, want %q: %s", err, want, output)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
