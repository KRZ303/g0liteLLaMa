// Package desktopboot is the root module's public boot package for the desktop
// shell. The shell is a separate Go module that links Wails and cgo platform
// libraries, so it must not import internal packages directly. This facade is
// the one public entry point it uses; the boot sequence itself stays in
// internal/appboot, the single composition root shared with the g0litellama
// command, pkg/coreboot, and the TUI.
package desktopboot

import (
	"context"

	"g0litellama/internal/appboot"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/server"
)

// NativeHost is implemented by the desktop shell and surfaced to the web UI as
// authenticated core routes. A nil host disables those routes, which is what
// every non-desktop boot wants.
type NativeHost interface {
	// SelectDirectory prompts for one folder. found is false when the user
	// cancels.
	SelectDirectory(ctx context.Context) (path string, found bool, err error)
	// Quit asks the shell to shut the application down.
	Quit(ctx context.Context) error
}

// Config configures the embedded desktop core.
type Config struct {
	// Addr is the loopback listen address. Leave empty for an ephemeral port
	// on 127.0.0.1.
	Addr string
	// AppRoot overrides G0LITELLAMA_HOME.
	AppRoot string
	// Upstream is the litert-lm server URL.
	Upstream string
	// RuntimeExe is the path to litert-lm; empty follows the managed selection.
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
	// DevOrigin is the exact Vite origin allowed in development builds.
	DevOrigin string
	// NativeHost receives desktop native commands.
	NativeHost NativeHost
	// OnReady runs once the core is listening, before any request is served
	// for long. It receives the loopback origin and the desktop session token.
	// The shell navigates to origin and hands the token to the page.
	OnReady func(origin, token string)
}

// WithDefaults fills unset fields with the same defaults the g0litellama
// command uses.
func (c Config) WithDefaults() Config {
	if c.Addr == "" {
		c.Addr = "127.0.0.1:0"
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
	return c
}

// Run boots the core inside the caller's process and serves until ctx is done
// or the HTTP server exits.
func Run(ctx context.Context, cfg Config) error {
	cfg = cfg.WithDefaults()
	session, token, err := server.NewDesktopSessionToken()
	if err != nil {
		return err
	}
	var host server.NativeHost
	if cfg.NativeHost != nil {
		host = cfg.NativeHost
	}
	return appboot.Boot(ctx, appboot.Config{
		Mode:               appboot.ModeDesktopService,
		Addr:               cfg.Addr,
		AppRoot:            cfg.AppRoot,
		AllowEphemeralPort: true,
		Upstream:           cfg.Upstream,
		RuntimeExe:         cfg.RuntimeExe,
		RuntimeHost:        cfg.RuntimeHost,
		RuntimePort:        cfg.RuntimePort,
		ModelFile:          cfg.ModelFile,
		ModelID:            cfg.ModelID,
		ImportModel:        cfg.ImportModel,
		RuntimeVerbose:     cfg.RuntimeVerbose,
		DesktopDevOrigin:   cfg.DevOrigin,
		Embedded:           true,
		DesktopSession:     session,
		NativeHost:         host,
		OnListening: func(baseURL string) {
			if cfg.OnReady != nil {
				cfg.OnReady(baseURL, token)
			}
		},
	})
}
