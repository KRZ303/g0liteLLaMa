package litert

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"g0litellama/internal/platform"
)

func TestBuildServeCommand(t *testing.T) {
	t.Parallel()

	cmd := BuildServeCommand("litert-lm", "127.0.0.1", 9381, true)
	got := cmd.Args
	want := []string{
		"litert-lm",
		"serve",
		"--host",
		"127.0.0.1",
		"--port",
		"9381",
		"--verbose",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestBuildImportCommand(t *testing.T) {
	t.Parallel()

	cmd := BuildImportCommand("litert-lm", "models/litert/main/gemma-4-E2B-it.litertlm", "gemma4-e2b")
	got := cmd.Args
	want := []string{
		"litert-lm",
		"import",
		"models/litert/main/gemma-4-E2B-it.litertlm",
		"gemma4-e2b",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestBuildImportCommandInjectsHuggingFaceTokenEnvironment(t *testing.T) {
	t.Parallel()

	cmd := BuildImportCommandWithHuggingFaceToken(
		"litert-lm",
		"models/litert/main/gemma-4-E2B-it.litertlm",
		"gemma4-e2b",
		"hf_secret",
	)

	assertCommandDoesNotLeakSecret(t, cmd, "hf_secret")
	assertCommandEnvContains(t, cmd, "HF_TOKEN", "hf_secret")
	assertCommandEnvContains(t, cmd, "HUGGING_FACE_HUB_TOKEN", "hf_secret")
}

func TestDefaultModelSearchPathsPreferLiteRTDirectory(t *testing.T) {
	t.Parallel()

	paths := defaultModelSearchPaths()
	want := filepath.Join("models", "litert", "main", "gemma-4-E2B-it.litertlm")

	if len(paths) == 0 {
		t.Fatal("default model search paths are empty")
	}
	if paths[0] != want {
		t.Fatalf("first default model path = %q, want %q", paths[0], want)
	}
}

func TestFindExecutableIgnoresImplicitCurrentWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH current-directory behavior is platform-specific")
	}

	dir := t.TempDir()
	writeExecutableFile(t, filepath.Join(dir, DefaultExecutableName))
	restore := chdir(t, dir)
	defer restore()
	t.Setenv("PATH", dir)

	_, err := FindExecutable()
	if err == nil {
		t.Fatal("expected current-directory executable to be ignored")
	}
}

func TestFindExecutableAcceptsExplicitRelativePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, DefaultExecutableName)
	writeExecutableFile(t, exe)
	restore := chdir(t, dir)
	defer restore()
	t.Setenv("PATH", "")

	got, err := FindExecutable("." + string(os.PathSeparator) + DefaultExecutableName)
	if err != nil {
		t.Fatalf("find explicit relative executable: %v", err)
	}
	if !samePath(t, got, exe) {
		t.Fatalf("executable = %q, want %q", got, exe)
	}
}

func TestFindExecutableUsesPATHLookup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, DefaultExecutableName)
	writeExecutableFile(t, exe)
	t.Setenv("PATH", dir)

	got, err := FindExecutable()
	if err != nil {
		t.Fatalf("find PATH executable: %v", err)
	}
	if !samePath(t, got, exe) {
		t.Fatalf("executable = %q, want %q", got, exe)
	}
}

func TestEnsureModelImportedRedactsHuggingFaceTokenFromImportOutput(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	exe := writeFailingTokenEchoHelper(t)
	modelFile := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelFile, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model file: %v", err)
	}

	err := EnsureModelImportedWithHuggingFaceToken(
		context.Background(),
		exe,
		modelFile,
		"gemma4-e2b",
		"hf_secret",
	)

	if err == nil {
		t.Fatal("expected import error")
	}
	if strings.Contains(err.Error(), "hf_secret") {
		t.Fatalf("import error leaked token: %s", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("import error = %q, want redaction marker", err.Error())
	}
}

func TestEnsureModelImportedWithEnvironmentUsesChildValuesWithoutLoggingSecrets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "litert-lm")
	model := filepath.Join(dir, "fixture.litertlm")
	script := `#!/bin/sh
printf '%s %s %s %s\n' "$1" "$LITERT_LM_DIR" "$BACKEND_PASSWORD" "$INHERITED_PASSWORD"
exit 1
`
	if err := os.WriteFile(exe, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	const password = "weak"
	const inheritedPassword = "mock"
	t.Setenv("INHERITED_PASSWORD", inheritedPassword)
	cache := filepath.Join(dir, "runner registry")
	err := CacheDir(dir).EnsureModelImportedWithEnvironment(
		t.Context(), exe, model, "fixture", "", map[string]string{
			"BACKEND_PASSWORD": password,
			"LITERT_LM_DIR":    cache,
		},
	)
	if err == nil {
		t.Fatal("expected the fixture import to fail")
	}
	for _, command := range []string{"list", "import"} {
		if !strings.Contains(err.Error(), command+" "+cache+" [redacted] [redacted]") {
			t.Errorf("%s did not use the configured registry and redacted environment", command)
		}
	}
	if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), inheritedPassword) {
		t.Fatal("import diagnostic included a child credential")
	}
}

func TestEnsureModelImportedBoundsImportErrorOutput(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	exe := writeNoisyFailingImportHelper(t)
	modelFile := filepath.Join(t.TempDir(), "model.litertlm")
	if err := os.WriteFile(modelFile, []byte("model"), 0o600); err != nil {
		t.Fatalf("write model file: %v", err)
	}

	err := EnsureModelImportedWithHuggingFaceToken(
		context.Background(),
		exe,
		modelFile,
		"gemma4-e2b",
		"",
	)

	if err == nil {
		t.Fatal("expected import error")
	}
	if len(err.Error()) > 65*1024 {
		t.Fatalf("import error length = %d, want bounded output", len(err.Error()))
	}
	if !strings.Contains(err.Error(), "output truncated") {
		t.Fatalf("import error = %q, want truncation marker", err.Error())
	}
}

func TestEnsureModelImportedReplacesMismatchedRegistryModel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	modelID := "gemma4-e2b"
	registeredModel := filepath.Join(registry, modelID, "model.litertlm")
	if err := os.MkdirAll(filepath.Dir(registeredModel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registeredModel, []byte("stale model"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantedModel := filepath.Join(root, "wanted.litertlm")
	if err := os.WriteFile(wantedModel, []byte("wanted model"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv(platform.LiteRTCacheEnv, "")
	exe := filepath.Join(root, "litert-lm")
	script := `#!/bin/sh
if [ "$1" = "list" ]; then
  printf 'Listing models in: %s\nID SIZE MODIFIED\n%s 1 MB now\n' "$LITERT_LM_DIR" "gemma4-e2b"
  exit 0
fi
if [ "$1" = "import" ]; then
  cp "$2" "$LITERT_LM_DIR/$3/model.litertlm"
  exit 0
fi
exit 1
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := CacheDir(registry).EnsureModelImported(context.Background(), exe, wantedModel, modelID, ""); err != nil {
		t.Fatalf("ensure model imported: %v", err)
	}
	contents, err := os.ReadFile(registeredModel)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "wanted model" {
		t.Fatalf("registered model = %q, want exact requested model", contents)
	}
}

func TestEnsureModelImportedRejectsUnsafeModelIDBeforeImport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	root := t.TempDir()
	modelFile := filepath.Join(root, "model.litertlm")
	if err := os.WriteFile(modelFile, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(root, "imported")
	t.Setenv("LITERT_TEST_SENTINEL", sentinel)
	exe := filepath.Join(root, "litert-lm")
	script := `#!/bin/sh
if [ "$1" = "list" ]; then
  exit 0
fi
printf invoked > "$LITERT_TEST_SENTINEL"
exit 0
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, modelID := range []string{"/absolute", "../traversal", "org/../traversal", `org\model`, "C:/model", "org//model"} {
		t.Run(modelID, func(t *testing.T) {
			if err := os.Remove(sentinel); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := EnsureModelImported(context.Background(), exe, modelFile, modelID); err == nil {
				t.Fatal("unsafe model ID was accepted")
			}
			if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
				t.Fatalf("unsafe model ID reached import: %v", err)
			}
		})
	}
}

func TestBuildRunCommandIncludesMultimodalAttachments(t *testing.T) {
	t.Parallel()

	cmd := BuildRunCommand("litert-lm", RunRequest{
		ModelID:         "gemma4-e2b",
		Backend:         "gpu",
		VisionBackend:   "gpu",
		AudioBackend:    "npu",
		Prompt:          "Describe this image.",
		AttachmentPaths: []string{"/tmp/sample.png", "/tmp/audio.wav"},
	})
	got := cmd.Args
	want := []string{
		"litert-lm",
		"run",
		"gemma4-e2b",
		"--backend=gpu",
		"--vision-backend=gpu",
		"--audio-backend=npu",
		"--attachment=/tmp/sample.png",
		"--attachment=/tmp/audio.wav",
		"--prompt=Describe this image.",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestBuildRunCommandIncludesAdvancedRunOptions(t *testing.T) {
	t.Parallel()

	topP := 0.75
	temperature := 0.2
	cmd := BuildRunCommand("litert-lm", RunRequest{
		ModelID:                         "gemma4-e2b",
		Backend:                         "cpu",
		Prompt:                          "Hello",
		MaxNumTokens:                    4096,
		TopK:                            8,
		TopP:                            &topP,
		Temperature:                     &temperature,
		Seed:                            123,
		Preset:                          "creative.json",
		NoTemplate:                      true,
		FilterChannelContentFromKVCache: true,
		EnableSpeculativeDecoding:       "false",
		Cache:                           "memory",
		Verbose:                         true,
		FromHuggingFaceRepo:             "google/gemma",
		HuggingFaceToken:                "hf_secret",
	})
	got := cmd.Args
	want := []string{
		"litert-lm",
		"run",
		"gemma4-e2b",
		"--backend=cpu",
		"--max-num-tokens=4096",
		"--top-k=8",
		"--top-p=0.75",
		"--temperature=0.2",
		"--seed=123",
		"--preset=creative.json",
		"--no-template",
		"--filter-channel-content-from-kv-cache",
		"--enable-speculative-decoding=false",
		"--cache=memory",
		"--verbose",
		"--from-huggingface-repo=google/gemma",
		"--prompt=Hello",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
	assertCommandDoesNotLeakSecret(t, cmd, "hf_secret")
	assertCommandEnvContains(t, cmd, "HF_TOKEN", "hf_secret")
	assertCommandEnvContains(t, cmd, "HUGGING_FACE_HUB_TOKEN", "hf_secret")
}

func TestRunOnceRedactsHuggingFaceTokenFromFailedOutput(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}

	exe := writeFailingTokenEchoHelper(t)

	_, err := RunOnce(context.Background(), exe, RunRequest{
		ModelID:          "gemma4-e2b",
		Prompt:           "hello",
		HuggingFaceToken: "hf_secret",
	})

	if err == nil {
		t.Fatal("expected run error")
	}
	if strings.Contains(err.Error(), "hf_secret") {
		t.Fatalf("run error leaked token: %s", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("run error = %q, want redaction marker", err.Error())
	}
}

func TestRunOnceRejectsUnsafeModelIDBeforeExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix-specific")
	}
	root := t.TempDir()
	sentinel := filepath.Join(root, "invoked")
	t.Setenv("LITERT_TEST_SENTINEL", sentinel)
	exe := filepath.Join(root, "litert-lm")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf invoked > \"$LITERT_TEST_SENTINEL\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := RunOnce(context.Background(), exe, RunRequest{ModelID: "../unsafe", Prompt: "hello"}); err == nil {
		t.Fatal("unsafe model ID was accepted")
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("unsafe model ID reached execution: %v", err)
	}
}

func TestBuildRunCommandPreservesZeroFloatOptions(t *testing.T) {
	t.Parallel()

	topP := 0.0
	temperature := 0.0
	cmd := BuildRunCommand("litert-lm", RunRequest{
		ModelID:     "gemma4-e2b",
		TopP:        &topP,
		Temperature: &temperature,
		Prompt:      "Hello",
	})
	got := cmd.Args
	want := []string{
		"litert-lm",
		"run",
		"gemma4-e2b",
		"--top-p=0",
		"--temperature=0",
		"--prompt=Hello",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestModelIDInList(t *testing.T) {
	t.Parallel()

	output := `ID              SIZE            MODIFIED
gemma3-1b       557.3 MB        2026-03-05 17:00:53
gemma4-e2b      2.4 GB          2026-04-02 10:44:33
`

	if !ModelIDInList(output, "gemma4-e2b") {
		t.Fatal("gemma4-e2b was not detected")
	}
	if ModelIDInList(output, "gemma4") {
		t.Fatal("partial model ID matched unexpectedly")
	}
}

func TestBuildUpstreamURL(t *testing.T) {
	t.Parallel()

	got := BuildUpstreamURL("127.0.0.1", 9381)
	want := "http://127.0.0.1:9381"
	if got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}

func TestPlatformExecutableNameForWindows(t *testing.T) {
	t.Parallel()

	if got := platformExecutableNameFor("windows"); got != "litert-lm.exe" {
		t.Fatalf("windows executable name = %q", got)
	}
	if got := platformExecutableNameFor("darwin"); got != "litert-lm" {
		t.Fatalf("darwin executable name = %q", got)
	}
	if got := platformExecutableNameFor("linux"); got != "litert-lm" {
		t.Fatalf("linux executable name = %q", got)
	}
}

func writeFailingTokenEchoHelper(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	exe := filepath.Join(dir, "litert-lm-token-echo")
	script := `#!/bin/sh
if [ "$1" = "list" ]; then
  exit 0
fi
echo "child output token=$HF_TOKEN" >&2
exit 1
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write token echo helper: %v", err)
	}

	return exe
}

func writeNoisyFailingImportHelper(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	exe := filepath.Join(dir, "litert-lm-noisy-import")
	script := `#!/bin/sh
if [ "$1" = "list" ]; then
  exit 0
fi
if [ "$1" = "import" ]; then
  i=0
  while [ "$i" -lt 7000 ]; do
    printf '0123456789abcdef'
    i=$((i + 1))
  done
  exit 1
fi
exit 0
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatalf("write noisy import helper: %v", err)
	}

	return exe
}

func writeExecutableFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
}

func chdir(t *testing.T, dir string) func() {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("get cwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	return func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatalf("restore cwd %s: %v", previous, err)
		}
	}
}

func samePath(t *testing.T, left string, right string) bool {
	t.Helper()
	leftAbs, err := filepath.Abs(left)
	if err != nil {
		t.Fatalf("abs %s: %v", left, err)
	}
	rightAbs, err := filepath.Abs(right)
	if err != nil {
		t.Fatalf("abs %s: %v", right, err)
	}
	if resolved, err := filepath.EvalSymlinks(leftAbs); err == nil {
		leftAbs = resolved
	}
	if resolved, err := filepath.EvalSymlinks(rightAbs); err == nil {
		rightAbs = resolved
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func assertCommandDoesNotLeakSecret(t *testing.T, cmd *exec.Cmd, secret string) {
	t.Helper()

	if strings.Contains(strings.Join(cmd.Args, "\x00"), secret) {
		t.Fatalf("command args leak secret %q: %#v", secret, cmd.Args)
	}
}

func assertCommandEnvContains(t *testing.T, cmd *exec.Cmd, key string, value string) {
	t.Helper()

	prefix := key + "="
	for _, item := range cmd.Env {
		if strings.HasPrefix(item, prefix) {
			if got := strings.TrimPrefix(item, prefix); got != value {
				t.Fatalf("%s = %q, want %q", key, got, value)
			}
			return
		}
	}

	t.Fatalf("%s was not set in command environment", key)
}
