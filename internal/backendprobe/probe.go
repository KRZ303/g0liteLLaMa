package backendprobe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/redact"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

const defaultCommandTimeout = 2 * time.Minute

// managedProbeAttempts bounds retries for transient managed-runtime command
// failures, so one hiccup cannot erase authoritative evidence.
const managedProbeAttempts = 3

const managedProbeSentinel = "G0LITELLAMA_PROBE_OK"

type RuntimeLister interface {
	List(context.Context) ([]runtimeinstaller.Candidate, error)
}

type CommandRunner func(context.Context, string, []string) (string, error)

type Config struct {
	Root              string
	BackendConfigPath string
	RuntimeLister     RuntimeLister
	ManagedLiteRT     func(context.Context) (ManagedRuntime, error)
	LiteRTCacheDir    string
	LlamaCacheDir     string
	RunCommand        CommandRunner
	CommandTimeout    time.Duration
	Now               func() time.Time
}

type Prober struct {
	root              string
	backendConfigPath string
	runtimeLister     RuntimeLister
	managedLiteRT     func(context.Context) (ManagedRuntime, error)
	liteRTCacheDir    string
	llamaCacheDir     string
	runCommand        CommandRunner
	commandTimeout    time.Duration
	now               func() time.Time
}

type Probe struct {
	Runtime string   `json:"runtime"`
	Backend string   `json:"backend"`
	Command []string `json:"command,omitempty"`
	Model   string   `json:"model,omitempty"`
}

type ManagedProbe struct {
	Runtime string `json:"runtime"`
	Backend string `json:"backend"`
}

type ManagedRuntime struct {
	Executable string
	Model      string
	ModelID    string
	Identity   runtimeinstaller.ManagedLiteRTIdentity
}

type Request struct {
	Managed     []ManagedProbe `json:"managed,omitempty"`
	Diagnostics []Probe        `json:"diagnostics,omitempty"`
	Probes      []Probe        `json:"probes,omitempty"`
	MarkFailed  bool           `json:"markFailed,omitempty"`
}

type Result struct {
	Runtime string
	Backend string
	Working bool
	Command string
	Model   string
	Output  string
}

func New(config Config) *Prober {
	root := strings.TrimSpace(config.Root)
	if root == "" {
		root = "."
	}
	path := strings.TrimSpace(config.BackendConfigPath)
	if path == "" {
		path = runtimeconfig.DefaultPath(root)
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	commandTimeout := config.CommandTimeout
	if commandTimeout <= 0 {
		commandTimeout = defaultCommandTimeout
	}
	return &Prober{
		root:              root,
		backendConfigPath: path,
		runtimeLister:     config.RuntimeLister,
		managedLiteRT:     config.ManagedLiteRT,
		liteRTCacheDir:    config.LiteRTCacheDir,
		llamaCacheDir:     config.LlamaCacheDir,
		runCommand:        config.RunCommand,
		commandTimeout:    commandTimeout,
		now:               now,
	}
}

func (p *Prober) Run(ctx context.Context, request Request) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, probe := range request.Managed {
		if err := p.runManaged(ctx, probe, request.MarkFailed); err != nil {
			return err
		}
	}
	probes := append(append([]Probe(nil), request.Diagnostics...), request.Probes...)
	if len(request.Managed) == 0 && len(probes) == 0 {
		defaults, err := p.defaultProbes(ctx)
		if err != nil {
			return err
		}
		probes = defaults
	}
	for _, probe := range probes {
		if err := p.runOne(ctx, probe, request.MarkFailed); err != nil {
			return err
		}
	}
	return nil
}

func (p *Prober) runManaged(ctx context.Context, probe ManagedProbe, markFailed bool) error {
	runtimeName := strings.ToLower(strings.TrimSpace(probe.Runtime))
	requestedBackend := strings.ToLower(strings.TrimSpace(probe.Backend))
	backend := runtimeconfig.CanonicalBackend(requestedBackend)
	if runtimeName != "litert" || requestedBackend != backend || !runtimeconfig.KnownBackend(runtimeName, backend) {
		return fmt.Errorf("managed probe does not support %s/%s", runtimeName, backend)
	}
	ctx = platform.WithCommandLogSource(ctx, "probe:"+backend)
	fail := func(err error) error {
		if clearErr := runtimeconfig.ClearAuthoritativeBackendResult(p.backendConfigPath, runtimeName, backend); clearErr != nil {
			return errors.Join(err, fmt.Errorf("clear failed managed probe evidence: %w", clearErr))
		}
		return err
	}
	if p.managedLiteRT == nil {
		return fail(fmt.Errorf("managed LiteRT runtime is not configured"))
	}
	managed, err := p.managedLiteRT(ctx)
	if err != nil {
		return fail(fmt.Errorf("resolve managed LiteRT runtime: %w", err))
	}
	executable, err := exactFile(managed.Executable)
	if err != nil {
		return fail(fmt.Errorf("resolve managed LiteRT executable: %w", err))
	}
	model, err := exactFile(managed.Model)
	if err != nil {
		return fail(fmt.Errorf("resolve managed LiteRT model: %w", err))
	}
	modelID := strings.TrimSpace(managed.ModelID)
	if modelID == "" {
		return fail(fmt.Errorf("managed LiteRT model ID is empty"))
	}
	if err := litert.ValidateModelID(modelID); err != nil {
		return fail(err)
	}
	runtimeDigest, err := fileSHA256(executable)
	if err != nil {
		return fail(err)
	}
	modelDigest, err := fileSHA256(model)
	if err != nil {
		return fail(err)
	}
	command := []string{
		executable, "run", modelID, "--backend=" + backend,
		"--max-num-tokens=1024", "--prompt=Reply with exactly " + managedProbeSentinel,
	}
	commandCtx, cancel := p.commandContext(ctx)
	defer cancel()
	list, listErr := p.runManagedCommand(commandCtx, executable, []string{"list"})
	if listErr != nil {
		if ctxErr := commandCtx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fail(fmt.Errorf("list managed LiteRT models: %w: %s", listErr, strings.TrimSpace(list)))
	}
	modelMatches := false
	if litert.ModelIDInList(list, modelID) {
		modelMatches, err = litert.RegistryModelMatches(list, model, modelID)
		if err != nil {
			return fail(fmt.Errorf("verify managed LiteRT registry model: %w", err))
		}
		if !modelMatches {
			output, deleteErr := p.runRuntimeCommand(commandCtx, runtimeinstaller.KindLiteRT, executable, []string{"delete", modelID})
			if deleteErr != nil {
				return fail(fmt.Errorf("remove stale managed LiteRT model: %w: %s", deleteErr, strings.TrimSpace(output)))
			}
		}
	}
	if !modelMatches {
		importOutput, importErr := p.runRuntimeCommand(commandCtx, runtimeinstaller.KindLiteRT, executable, []string{"import", model, modelID})
		if importErr != nil {
			cleanupErr := p.cleanupProbeModel(ctx, executable, modelID)
			if ctxErr := commandCtx.Err(); ctxErr != nil {
				return errors.Join(ctxErr, cleanupErr)
			}
			return fail(errors.Join(fmt.Errorf("import managed LiteRT model: %w: %s", importErr, strings.TrimSpace(importOutput)), cleanupErr))
		}
		list, listErr = p.runManagedCommand(commandCtx, executable, []string{"list"})
		if listErr != nil {
			return fail(fmt.Errorf("verify imported managed LiteRT model: %w: %s", listErr, strings.TrimSpace(list)))
		}
		modelMatches, err = litert.RegistryModelMatches(list, model, modelID)
		if err != nil || !litert.ModelIDInList(list, modelID) || !modelMatches {
			return fail(errors.Join(errors.New("imported managed LiteRT model does not match the requested file"), err))
		}
	}
	output, runErr := p.runManagedInference(commandCtx, executable, command[1:])
	result := runtimeconfig.BackendResult{
		Working:           runErr == nil,
		Command:           strings.Join(command, " "),
		Model:             model,
		ModelID:           modelID,
		ModelSHA256:       modelDigest,
		RuntimeExecutable: executable,
		RuntimeSHA256:     runtimeDigest,
		Protocol:          "litert-run-v1",
		Tested:            p.now().UTC().Format(time.RFC3339),
		Output:            strings.TrimSpace(output),
		Modalities:        []string{"text"},
		ManagedRuntime: &runtimeconfig.ManagedRuntimeIdentity{
			Candidate: managed.Identity.Candidate, Generation: managed.Identity.Generation,
			GenerationReceipt:    runtimeconfig.FileIdentity(managed.Identity.GenerationReceipt),
			PatchedEngine:        runtimeconfig.FileIdentity(managed.Identity.PatchedEngine),
			CompatibilityReceipt: runtimeconfig.FileIdentity(managed.Identity.CompatibilityReceipt),
			RuntimeVersion:       managed.Identity.RuntimeVersion, APIVersion: managed.Identity.APIVersion,
			BuilderVersion: managed.Identity.BuilderVersion,
		},
	}
	if runErr != nil {
		if ctxErr := commandCtx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !markFailed {
			return fail(runErr)
		}
		result.Output = strings.TrimSpace(output + "\n" + runErr.Error())
	}
	if result.Output == "" {
		return fail(fmt.Errorf("managed LiteRT inference returned no output"))
	}
	if err := runtimeconfig.SetAuthoritativeBackendResult(p.backendConfigPath, runtimeName, backend, result); err != nil {
		return fail(err)
	}
	return nil
}

// runManagedCommand retries a managed-runtime command when it fails, so a
// single transient error does not clear authoritative evidence.
func (p *Prober) runManagedCommand(ctx context.Context, executable string, args []string) (string, error) {
	output, err := p.runRuntimeCommand(ctx, runtimeinstaller.KindLiteRT, executable, args)
	for attempt := 1; err != nil && attempt < managedProbeAttempts; attempt++ {
		if ctx.Err() != nil {
			return output, err
		}
		output, err = p.runRuntimeCommand(ctx, runtimeinstaller.KindLiteRT, executable, args)
	}
	return output, err
}

// runManagedInference retries the inference command until it returns the
// exact success sentinel. Cancellation stops further attempts.
func (p *Prober) runManagedInference(ctx context.Context, executable string, args []string) (string, error) {
	var output string
	var err error
	for attempt := 0; attempt < managedProbeAttempts; attempt++ {
		if attempt > 0 && ctx.Err() != nil {
			break
		}
		output, err = p.runRuntimeCommand(ctx, runtimeinstaller.KindLiteRT, executable, args)
		if err == nil && strings.TrimSpace(output) == managedProbeSentinel {
			return output, nil
		}
		if err == nil {
			err = errors.New("managed LiteRT inference did not return the exact success sentinel")
		}
	}
	return output, err
}

func (p *Prober) cleanupProbeModel(ctx context.Context, executable, modelID string) error {
	timeout := p.commandTimeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	output, err := p.runRuntimeCommand(ctx, runtimeinstaller.KindLiteRT, executable, []string{"delete", modelID})
	if err != nil {
		return fmt.Errorf("clean managed LiteRT probe model: %w: %s", err, strings.TrimSpace(output))
	}
	return nil
}

func exactFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", resolved)
	}
	return resolved, nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (p *Prober) Mark(ctx context.Context, result Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if result.Working && strings.TrimSpace(result.Command) == "" {
		return fmt.Errorf("working probe result requires a non-empty command")
	}
	stored := runtimeconfig.BackendResult{
		Working: result.Working,
		Command: result.Command,
		Model:   result.Model,
		Tested:  p.now().UTC().Format(time.RFC3339),
		Output:  result.Output,
	}
	return runtimeconfig.SetBackendResult(p.backendConfigPath, result.Runtime, result.Backend, stored)
}

func (p *Prober) runOne(ctx context.Context, probe Probe, markFailed bool) error {
	if err := rejectSetupScript(probe.Command); err != nil {
		return err
	}
	if len(probe.Command) == 0 {
		return fmt.Errorf("probe command is empty")
	}
	ctx = platform.WithCommandLogSource(ctx, diagnosticLogSource(probe))
	ctx, cancel := p.commandContext(ctx)
	defer cancel()
	output, err := p.runRuntimeCommand(ctx, runtimeinstaller.Kind(strings.ToLower(strings.TrimSpace(probe.Runtime))), probe.Command[0], probe.Command[1:])
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if markFailed {
			return p.Mark(context.Background(), Result{
				Runtime: probe.Runtime,
				Backend: probe.Backend,
				Working: false,
				Command: strings.Join(probe.Command, " "),
				Model:   probe.Model,
				Output:  strings.TrimSpace(output + "\n" + err.Error()),
			})
		}
		return err
	}
	return p.Mark(ctx, Result{
		Runtime: probe.Runtime,
		Backend: probe.Backend,
		Working: true,
		Command: strings.Join(probe.Command, " "),
		Model:   probe.Model,
		Output:  output,
	})
}

func diagnosticLogSource(probe Probe) string {
	backend := runtimeconfig.CanonicalBackend(probe.Backend)
	if runtimeconfig.KnownBackend("litert", backend) || runtimeconfig.KnownBackend("llamacpp", backend) {
		return "probe:" + backend
	}
	if len(probe.Backend) > 256 || strings.ContainsAny(probe.Backend, "\r\n") {
		return "probe:[source omitted]"
	}
	_, argumentSecrets := redact.CommandArgs(probe.Command[1:])
	secrets := append(redact.EnvironmentSecrets(os.Environ()), argumentSecrets...)
	return "probe:" + runtimeconfig.CanonicalBackend(redact.Secrets(probe.Backend, secrets...))
}

func (p *Prober) commandContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if p.commandTimeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, p.commandTimeout)
}

func (p *Prober) defaultProbes(ctx context.Context) ([]Probe, error) {
	if p.runtimeLister == nil {
		return nil, fmt.Errorf("runtime lister is not configured")
	}
	candidates, err := p.runtimeLister.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		if !candidate.Installed || !candidate.Selected || len(candidate.MissingPrerequisites) > 0 {
			continue
		}
		return nil, fmt.Errorf("selected runtime %q requires an explicit model-bearing live inference probe", candidate.Key)
	}
	return nil, fmt.Errorf("no selected runtime backends to probe")
}

func rejectSetupScript(command []string) error {
	if len(command) == 0 {
		return nil
	}
	name := strings.ToLower(filepath.Base(command[0]))
	switch name {
	case "build-all.sh", "build-all.ps1", "install.sh", "install.ps1", "configure.sh", "configure.ps1":
		return fmt.Errorf("release backend probes cannot invoke repo setup scripts")
	default:
		return nil
	}
}

func (p *Prober) runRuntimeCommand(ctx context.Context, kind runtimeinstaller.Kind, exe string, args []string) (string, error) {
	if p.runCommand != nil {
		return p.runCommand(ctx, exe, args)
	}
	cmd := platform.CommandContext(ctx, exe, args...)
	switch kind {
	case runtimeinstaller.KindLiteRT:
		platform.SetCommandEnv(cmd, platform.LiteRTCacheEnv, p.liteRTCacheDir)
	case runtimeinstaller.KindLlamaCPP:
		platform.SetCommandEnv(cmd, platform.LlamaCacheEnv, p.llamaCacheDir)
	}
	output, err := platform.CombinedOutput(ctx, cmd)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return string(output), ctxErr
	}
	if err != nil {
		return string(output), err
	}
	return string(output), nil
}

func IsCancel(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
