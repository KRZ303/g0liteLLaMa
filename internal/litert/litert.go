package litert

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/platform"
	"g0litellama/internal/redact"
)

const (
	DefaultExecutableName = "litert-lm"
	DefaultModelFileName  = "gemma-4-E2B-it.litertlm"
	DefaultModelDirectory = "litert/main"
	DefaultModelID        = "gemma4-litert"
	DefaultRuntimeHost    = "127.0.0.1"
	DefaultRuntimePort    = 9381
)

const maxCapturedCommandOutput = 64 * 1024

func ValidateCacheBackend(cache, backend string) error {
	if cache == "memory" && backend != "cpu" {
		return fmt.Errorf("LiteRT cache=memory requires the CPU backend; use cache=disk, cache=no, or upstream-default with the %s backend", backend)
	}
	return nil
}

type RunRequest struct {
	CacheDir                        CacheDir
	ModelID                         string
	Backend                         string
	VisionBackend                   string
	AudioBackend                    string
	Prompt                          string
	MaxNumTokens                    int
	TopK                            int
	TopP                            *float64
	Temperature                     *float64
	Seed                            int64
	Preset                          string
	NoTemplate                      bool
	FilterChannelContentFromKVCache bool
	EnableSpeculativeDecoding       string
	Cache                           string
	Verbose                         bool
	FromHuggingFaceRepo             string
	HuggingFaceToken                string
	AttachmentPaths                 []string
}

func FindExecutable(candidates ...string) (string, error) {
	for _, candidate := range append(candidates, executableSearchPaths()...) {
		if candidate == "" {
			continue
		}

		if path, err := platform.ResolveExecutablePath(candidate); err == nil {
			return path, nil
		}
	}

	return "", fmt.Errorf("litert-lm executable was not found; pass -runtime-exe or put %q on PATH", platformExecutableName())
}

func FindDefaultModelFile() string {
	for _, candidate := range defaultModelSearchPaths() {
		if stat, err := os.Stat(candidate); err == nil && !stat.IsDir() {
			if abs, err := filepath.Abs(candidate); err == nil {
				return abs
			}
			return candidate
		}
	}

	return ""
}

func EnsureModelImported(ctx context.Context, exe string, modelFile string, modelID string) error {
	return EnsureModelImportedWithHuggingFaceToken(ctx, exe, modelFile, modelID, "")
}

func EnsureModelImportedWithHuggingFaceToken(
	ctx context.Context,
	exe string,
	modelFile string,
	modelID string,
	huggingFaceToken string,
) error {
	return CacheDir("").EnsureModelImported(ctx, exe, modelFile, modelID, huggingFaceToken)
}

// CacheDir is a saved LiteRT-LM registry and cache location for child processes.
type CacheDir string

func (dir CacheDir) apply(cmd *exec.Cmd) *exec.Cmd {
	return platform.SetCommandEnv(cmd, platform.LiteRTCacheEnv, string(dir))
}

func (dir CacheDir) EnsureModelImported(
	ctx context.Context,
	exe string,
	modelFile string,
	modelID string,
	huggingFaceToken string,
) error {
	return dir.EnsureModelImportedWithEnvironment(ctx, exe, modelFile, modelID, huggingFaceToken, nil)
}

func (dir CacheDir) EnsureModelImportedWithEnvironment(
	ctx context.Context,
	exe string,
	modelFile string,
	modelID string,
	huggingFaceToken string,
	environment map[string]string,
) error {
	if modelID == "" {
		modelID = DefaultModelID
	}
	if err := ValidateModelID(modelID); err != nil {
		return err
	}
	if modelFile != "" {
		if stat, err := os.Stat(modelFile); err != nil || stat.IsDir() {
			if err == nil {
				err = fmt.Errorf("%s is a directory", modelFile)
			}
			return fmt.Errorf("model file %q is not usable: %w", modelFile, err)
		}
	}

	imported, listOutput, listErr := dir.modelInRegistry(ctx, exe, modelID, environment)
	if imported {
		if modelFile == "" {
			return nil
		}
		matches, err := RegistryModelMatches(listOutput, modelFile, modelID)
		if err != nil {
			return fmt.Errorf("verify LiteRT-LM registry model %q: %w", modelID, err)
		}
		if matches {
			return nil
		}
	}

	if modelFile == "" {
		if listErr != nil {
			return fmt.Errorf("check LiteRT-LM registry for %q: %w", modelID, listErr)
		}
		return fmt.Errorf("LiteRT-LM model %q is not in the registry and no model file was found; run litert-lm import or pass -model-file", modelID)
	}

	cmd := BuildImportCommandContextWithHuggingFaceToken(ctx, exe, modelFile, modelID, huggingFaceToken)
	platform.SetCommandEnvironment(dir.apply(cmd), environment)
	output, err := boundedCombinedOutput(ctx, cmd)
	if err != nil {
		secrets := append(redact.EnvironmentSecrets(cmd.Environ()), huggingFaceToken)
		detail := redactSensitiveText(output, secrets...)
		if listOutput != "" {
			detail = strings.TrimSpace(
				detail + "\n" + redactSensitiveText(listOutput, secrets...),
			)
		}
		if detail != "" {
			return fmt.Errorf("import LiteRT-LM model %q: %w: %s", modelID, err, detail)
		}
		return fmt.Errorf("import LiteRT-LM model %q: %w", modelID, err)
	}

	imported, listOutput, err = dir.modelInRegistry(ctx, exe, modelID, environment)
	if err != nil {
		return fmt.Errorf("verify imported LiteRT-LM model %q: %w", modelID, err)
	}
	if !imported {
		return fmt.Errorf("imported LiteRT-LM model %q is absent from the registry", modelID)
	}
	matches, err := RegistryModelMatches(listOutput, modelFile, modelID)
	if err != nil {
		return fmt.Errorf("verify imported LiteRT-LM model %q: %w", modelID, err)
	}
	if !matches {
		return fmt.Errorf("imported LiteRT-LM model %q does not match model file %q", modelID, modelFile)
	}
	return nil
}

// ValidateModelID rejects IDs that LiteRT-LM could resolve outside its model registry.
func ValidateModelID(modelID string) error {
	if filepath.IsAbs(modelID) || strings.Contains(modelID, `\`) || (len(modelID) >= 2 && modelID[1] == ':') {
		return fmt.Errorf("unsafe LiteRT-LM model ID %q", modelID)
	}
	for _, segment := range strings.Split(modelID, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("unsafe LiteRT-LM model ID %q", modelID)
		}
	}
	return nil
}

// RegistryModelMatches verifies that the configured registry entry has the requested file digest.
func RegistryModelMatches(listOutput, modelFile, modelID string) (bool, error) {
	const prefix = "Listing models in:"
	var registry string
	for _, line := range strings.Split(listOutput, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			registry = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), prefix))
			break
		}
	}
	if registry == "" || !filepath.IsAbs(registry) {
		return false, fmt.Errorf("registry listing omitted an absolute model directory")
	}
	registeredModel := filepath.Join(registry, strings.ReplaceAll(modelID, "/", "--"), "model.litertlm")
	relative, err := filepath.Rel(registry, registeredModel)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return false, fmt.Errorf("model ID resolves outside the registry")
	}
	wantedDigest, err := fileDigest(modelFile)
	if err != nil {
		return false, err
	}
	registeredDigest, err := fileDigest(registeredModel)
	if err != nil {
		return false, err
	}
	return wantedDigest == registeredDigest, nil
}

func fileDigest(path string) ([sha256.Size]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return [sha256.Size]byte{}, err
	}
	var result [sha256.Size]byte
	copy(result[:], digest.Sum(nil))
	return result, nil
}

func boundedCombinedOutput(ctx context.Context, cmd *exec.Cmd) (string, error) {
	output := &limitedCommandOutput{limit: maxCapturedCommandOutput}
	cmd.Stdout = output
	cmd.Stderr = output
	err := platform.RunCapturedCommand(ctx, cmd)
	return output.Text(), err
}

type limitedCommandOutput struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (o *limitedCommandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if remaining := o.limit - o.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			_, _ = o.buf.Write(p[:remaining])
			o.truncated = true
		} else {
			_, _ = o.buf.Write(p)
		}
	} else {
		o.truncated = true
	}
	return len(p), nil
}

func (o *limitedCommandOutput) Text() string {
	o.mu.Lock()
	defer o.mu.Unlock()

	text := strings.TrimSpace(o.buf.String())
	if o.truncated {
		text = strings.TrimSpace(text + "\n[output truncated]")
	}
	return text
}

func (dir CacheDir) modelInRegistry(ctx context.Context, exe string, modelID string, environment map[string]string) (bool, string, error) {
	cmd := dir.apply(platform.CommandContext(ctx, exe, "list"))
	platform.SetCommandEnvironment(cmd, environment)
	outputText, err := boundedCombinedOutput(ctx, cmd)
	if err != nil {
		return false, outputText, err
	}

	return ModelIDInList(outputText, modelID), outputText, nil
}

func ModelIDInList(output string, modelID string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == modelID {
			return true
		}
	}

	return false
}

func BuildServeCommand(exe string, host string, port int, verbose bool) *exec.Cmd {
	return BuildServeCommandContext(context.Background(), exe, host, port, verbose)
}

func BuildServeCommandContext(ctx context.Context, exe string, host string, port int, verbose bool) *exec.Cmd {
	args := []string{
		"serve",
		"--host",
		host,
		"--port",
		strconv.Itoa(port),
	}
	if verbose {
		args = append(args, "--verbose")
	}

	return platform.CommandContext(ctx, exe, args...)
}

func BuildImportCommand(exe string, modelFile string, modelID string) *exec.Cmd {
	return BuildImportCommandWithHuggingFaceToken(exe, modelFile, modelID, "")
}

func BuildImportCommandWithHuggingFaceToken(
	exe string,
	modelFile string,
	modelID string,
	huggingFaceToken string,
) *exec.Cmd {
	return BuildImportCommandContextWithHuggingFaceToken(
		context.Background(),
		exe,
		modelFile,
		modelID,
		huggingFaceToken,
	)
}

func BuildImportCommandContext(ctx context.Context, exe string, modelFile string, modelID string) *exec.Cmd {
	return BuildImportCommandContextWithHuggingFaceToken(ctx, exe, modelFile, modelID, "")
}

func BuildImportCommandContextWithHuggingFaceToken(
	ctx context.Context,
	exe string,
	modelFile string,
	modelID string,
	huggingFaceToken string,
) *exec.Cmd {
	cmd := platform.CommandContext(
		ctx,
		exe,
		"import",
		modelFile,
		modelID,
	)
	return withHuggingFaceTokenEnv(cmd, huggingFaceToken)
}

func BuildRunCommand(exe string, request RunRequest) *exec.Cmd {
	return BuildRunCommandContext(context.Background(), exe, request)
}

func BuildRunCommandContext(ctx context.Context, exe string, request RunRequest) *exec.Cmd {
	modelID := request.ModelID
	if modelID == "" {
		modelID = DefaultModelID
	}

	args := []string{"run", modelID}
	if isConcreteLiteRTBackend(request.Backend) {
		args = append(args, "--backend="+request.Backend)
	}
	if isConcreteAttachmentBackend(request.VisionBackend) {
		args = append(args, "--vision-backend="+request.VisionBackend)
	}
	if isConcreteAttachmentBackend(request.AudioBackend) {
		args = append(args, "--audio-backend="+request.AudioBackend)
	}
	if request.MaxNumTokens > 0 {
		args = append(args, "--max-num-tokens="+strconv.Itoa(request.MaxNumTokens))
	}
	if request.TopK > 0 {
		args = append(args, "--top-k="+strconv.Itoa(request.TopK))
	}
	if request.TopP != nil {
		args = append(args, "--top-p="+strconv.FormatFloat(*request.TopP, 'f', -1, 64))
	}
	if request.Temperature != nil {
		args = append(args, "--temperature="+strconv.FormatFloat(*request.Temperature, 'f', -1, 64))
	}
	if request.Seed > 0 {
		args = append(args, "--seed="+strconv.FormatInt(request.Seed, 10))
	}
	if request.Preset != "" {
		args = append(args, "--preset="+request.Preset)
	}
	if request.NoTemplate {
		args = append(args, "--no-template")
	}
	if request.FilterChannelContentFromKVCache {
		args = append(args, "--filter-channel-content-from-kv-cache")
	}
	if isSpeculativeDecodingValue(request.EnableSpeculativeDecoding) {
		args = append(args, "--enable-speculative-decoding="+request.EnableSpeculativeDecoding)
	}
	if isCacheValue(request.Cache) {
		args = append(args, "--cache="+request.Cache)
	}
	if request.Verbose {
		args = append(args, "--verbose")
	}
	if request.FromHuggingFaceRepo != "" {
		args = append(args, "--from-huggingface-repo="+request.FromHuggingFaceRepo)
	}
	for _, path := range request.AttachmentPaths {
		if path != "" {
			args = append(args, "--attachment="+path)
		}
	}
	if request.Prompt != "" {
		args = append(args, "--prompt="+request.Prompt)
	}

	return request.CacheDir.apply(withHuggingFaceTokenEnv(platform.CommandContext(ctx, exe, args...), request.HuggingFaceToken))
}

func withHuggingFaceTokenEnv(cmd *exec.Cmd, huggingFaceToken string) *exec.Cmd {
	huggingFaceToken = strings.TrimSpace(huggingFaceToken)
	if huggingFaceToken == "" {
		return cmd
	}

	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	env = upsertEnv(env, "HF_TOKEN", huggingFaceToken)
	env = upsertEnv(env, "HUGGING_FACE_HUB_TOKEN", huggingFaceToken)
	cmd.Env = env
	return cmd
}

func upsertEnv(env []string, key string, value string) []string {
	prefix := key + "="
	for index, item := range env {
		if strings.HasPrefix(item, prefix) {
			env[index] = prefix + value
			return env
		}
	}

	return append(env, prefix+value)
}

func RunOnce(ctx context.Context, exe string, request RunRequest) (string, error) {
	modelID := request.ModelID
	if modelID == "" {
		modelID = DefaultModelID
	}
	if err := ValidateModelID(modelID); err != nil {
		return "", err
	}
	cmd := BuildRunCommandContext(ctx, exe, request)
	// Inference includes user prompts and attachments. Keep it out of Activity logs.
	outputText, err := boundedCombinedOutput(platform.WithCommandLogs(ctx, nil), cmd)
	text := redactSensitiveText(strings.TrimSpace(outputText), request.HuggingFaceToken)
	if err != nil {
		if text != "" {
			return "", fmt.Errorf("run litert-lm prompt: %w: %s", err, text)
		}
		return "", fmt.Errorf("run litert-lm prompt: %w", err)
	}

	return text, nil
}

func redactSensitiveText(text string, secrets ...string) string {
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}

	return text
}

func (dir CacheDir) DetectVersion(ctx context.Context, exe string) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()

	output, err := platform.CombinedOutput(ctx, dir.apply(platform.CommandContext(ctx, exe, "--version")))
	if err != nil {
		return "unknown"
	}

	version := strings.TrimSpace(string(output))
	if version == "" {
		return "unknown"
	}

	return version
}

func BuildUpstreamURL(host string, port int) string {
	if host == "" {
		host = DefaultRuntimeHost
	}
	if port == 0 {
		port = DefaultRuntimePort
	}

	return (&url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}).String()
}

func executableSearchPaths() []string {
	name := platformExecutableName()
	paths := []string{name}

	if currentExe, err := os.Executable(); err == nil {
		dir := filepath.Dir(currentExe)
		paths = append(paths,
			filepath.Join(dir, name),
			filepath.Join(dir, "bin", name),
			filepath.Join(dir, "..", "bin", name),
		)
	}

	return paths
}

func defaultModelSearchPaths() []string {
	name := DefaultModelFileName
	dir := DefaultModelDirectory
	paths := []string{
		filepath.Join("models", dir, name),
		filepath.Join("..", "models", dir, name),
		filepath.Join("..", "..", "models", dir, name),
		filepath.Join("..", "..", "..", "models", dir, name),
		filepath.Join("models", name),
		filepath.Join("..", "models", name),
		filepath.Join("..", "..", "models", name),
		filepath.Join("..", "..", "..", "models", name),
	}

	if currentExe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(currentExe)
		paths = append(paths,
			filepath.Join(exeDir, "models", dir, name),
			filepath.Join(exeDir, "..", "models", dir, name),
			filepath.Join(exeDir, "..", "..", "models", dir, name),
			filepath.Join(exeDir, "..", "..", "..", "models", dir, name),
			filepath.Join(exeDir, "models", name),
			filepath.Join(exeDir, "..", "models", name),
			filepath.Join(exeDir, "..", "..", "models", name),
			filepath.Join(exeDir, "..", "..", "..", "models", name),
		)
	}

	return paths
}

func platformExecutableName() string {
	return platformExecutableNameFor(runtime.GOOS)
}

func platformExecutableNameFor(goos string) string {
	if goos == "windows" {
		return DefaultExecutableName + ".exe"
	}

	return DefaultExecutableName
}

func isConcreteLiteRTBackend(backend string) bool {
	return backend != "" && backend != "auto" && backend != "cuda"
}

func isConcreteAttachmentBackend(backend string) bool {
	return backend == "cpu" || backend == "gpu" || backend == "npu"
}

func isSpeculativeDecodingValue(value string) bool {
	return value == "auto" || value == "true" || value == "false"
}

func isCacheValue(value string) bool {
	return value == "disk" || value == "memory" || value == "no"
}
