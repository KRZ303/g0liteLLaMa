// Package coreboot is the root module's public boot package for the embedded
// core-spawn path. The TUI binary (a separate Go module) embeds the core by
// re-executing itself with -headless; that mode calls RunHeadless here.
//
// coreboot is the ONE public core package the TUI's cmd main is allowed to
// import (see scripts/check-architecture.py). It is a thin facade: the boot
// sequence itself lives in internal/appboot, the single composition root shared
// with the g0litellama command.
package coreboot

import (
	"context"
	"io"
	"os"

	"g0litellama/internal/appboot"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
)

// ReadinessProtocolVersion is the sidecar readiness protocol version emitted on
// stdout when Config.EmitReadiness is set. It matches the desktop-service
// readiness contract reused by the TUI sidecar.
const ReadinessProtocolVersion = appboot.ReadinessProtocolVersion

// Config configures a headless core process.
type Config struct {
	// Addr is the listen address. Use an ephemeral loopback address
	// ("127.0.0.1:0") for the TUI sidecar path.
	Addr string
	// AppRoot overrides G0LITELLAMA_HOME.
	AppRoot string
	// AllowUnsafeBind permits non-loopback listen addresses.
	AllowUnsafeBind bool
	// Upstream is the litert-lm server URL.
	Upstream string
	// LaunchRuntime starts and manages a litert-lm serve child process.
	LaunchRuntime bool
	// RuntimeExe is the path to litert-lm; empty follows the installed selection.
	RuntimeExe string
	// RuntimeHost is the litert-lm serve host.
	RuntimeHost string
	// RuntimePort is the litert-lm serve port.
	RuntimePort int
	// ModelFile is a local .litertlm file to import before serving.
	ModelFile string
	// ModelID is the LiteRT-LM registry model ID.
	ModelID string
	// ImportModel imports ModelFile into the registry when missing.
	ImportModel bool
	// RuntimeVerbose passes --verbose to litert-lm serve.
	RuntimeVerbose bool
	// EmitReadiness makes RunHeadless write a JSON readiness line to Stdout once
	// the HTTP server is listening. The TUI sidecar parent reads this line to
	// discover the ephemeral port.
	EmitReadiness bool
	// Stdout receives the readiness line; defaults to os.Stdout.
	Stdout io.Writer
}

// WithDefaults fills unset fields with the same defaults the g0litellama
// command uses.
func (c Config) WithDefaults() Config {
	if c.Addr == "" {
		c.Addr = platform.DefaultListenAddr
	}
	if c.Upstream == "" {
		c.Upstream = platform.DefaultUpstreamURL
	}
	if c.RuntimeHost == "" {
		c.RuntimeHost = litert.DefaultRuntimeHost
	}
	if c.RuntimePort == 0 {
		c.RuntimePort = litert.DefaultRuntimePort
	}
	if c.ModelID == "" {
		c.ModelID = litert.DefaultModelID
	}
	if c.Stdout == nil {
		c.Stdout = os.Stdout
	}
	return c
}

// RunHeadless boots the core in headless mode and serves until ctx is done or
// the HTTP server exits. It is the embedded-spawn entry point used by the TUI
// binary's -headless mode.
func RunHeadless(ctx context.Context, cfg Config) error {
	cfg = cfg.WithDefaults()
	return appboot.Boot(ctx, appboot.Config{
		Mode:               appboot.ModeHeadless,
		Addr:               cfg.Addr,
		AppRoot:            cfg.AppRoot,
		AllowUnsafeBind:    cfg.AllowUnsafeBind,
		AllowEphemeralPort: true,
		Upstream:           cfg.Upstream,
		LaunchRuntime:      cfg.LaunchRuntime,
		RuntimeExe:         cfg.RuntimeExe,
		RuntimeHost:        cfg.RuntimeHost,
		RuntimePort:        cfg.RuntimePort,
		ModelFile:          cfg.ModelFile,
		ModelID:            cfg.ModelID,
		ImportModel:        cfg.ImportModel,
		RuntimeVerbose:     cfg.RuntimeVerbose,
		EmitReadiness:      cfg.EmitReadiness,
		ReadinessWriter:    cfg.Stdout,
	})
}
