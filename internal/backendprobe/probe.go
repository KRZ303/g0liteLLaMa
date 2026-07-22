package backendprobe

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
)

const defaultCommandTimeout = 2 * time.Minute

type RuntimeLister interface {
	List(context.Context) ([]runtimeinstaller.Candidate, error)
}

type CommandRunner func(context.Context, string, []string) (string, error)

type Config struct {
	Root              string
	BackendConfigPath string
	RuntimeLister     RuntimeLister
	RunCommand        CommandRunner
	CommandTimeout    time.Duration
	Now               func() time.Time
}

type Prober struct {
	root              string
	backendConfigPath string
	runtimeLister     RuntimeLister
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

type Request struct {
	Probes     []Probe `json:"probes,omitempty"`
	MarkFailed bool    `json:"markFailed,omitempty"`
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
	runCommand := config.RunCommand
	if runCommand == nil {
		runCommand = defaultRunCommand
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
		runCommand:        runCommand,
		commandTimeout:    commandTimeout,
		now:               now,
	}
}

func (p *Prober) Run(ctx context.Context, request Request) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	probes := request.Probes
	if len(probes) == 0 {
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

func (p *Prober) Mark(ctx context.Context, result Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return runtimeconfig.SetBackendResult(p.backendConfigPath, result.Runtime, result.Backend, runtimeconfig.BackendResult{
		Working: result.Working,
		Command: result.Command,
		Model:   result.Model,
		Tested:  p.now().UTC().Format(time.RFC3339),
		Output:  result.Output,
	})
}

func (p *Prober) runOne(ctx context.Context, probe Probe, markFailed bool) error {
	if err := rejectSetupScript(probe.Command); err != nil {
		return err
	}
	if len(probe.Command) == 0 {
		return fmt.Errorf("probe command is empty")
	}
	ctx, cancel := p.commandContext(ctx)
	defer cancel()
	output, err := p.runCommand(ctx, probe.Command[0], probe.Command[1:])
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
	var probes []Probe
	for _, candidate := range candidates {
		if !candidate.Installed || !candidate.Selected || len(candidate.MissingPrerequisites) > 0 {
			continue
		}
		command, ok := candidateProbeCommand(candidate)
		if !ok {
			continue
		}
		probes = append(probes, Probe{
			Runtime: string(candidate.Kind),
			Backend: candidate.Backend,
			Command: command,
		})
	}
	if len(probes) == 0 {
		return nil, fmt.Errorf("no selected runtime backends to probe")
	}
	return probes, nil
}

func candidateProbeCommand(candidate runtimeinstaller.Candidate) ([]string, bool) {
	base := strings.TrimSpace(candidate.TargetFolder)
	if base == "" {
		return nil, false
	}
	switch candidate.Kind {
	case runtimeinstaller.KindLiteRT:
		return []string{filepath.Join(base, "bin", executableName("litert-lm")), "--version"}, true
	case runtimeinstaller.KindLlamaCPP:
		executable := runtimeinstaller.FindLlamaServerExecutable(base)
		if executable == "" {
			return nil, false
		}
		return []string{executable, "--version"}, true
	default:
		return nil, false
	}
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func rejectSetupScript(command []string) error {
	if len(command) == 0 {
		return nil
	}
	name := strings.ToLower(filepath.Base(command[0]))
	switch name {
	case "install.sh", "install.ps1", "configure.sh", "configure.ps1":
		return fmt.Errorf("release backend probes cannot invoke repo setup scripts")
	default:
		return nil
	}
}

func defaultRunCommand(ctx context.Context, exe string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	output, err := cmd.CombinedOutput()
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
