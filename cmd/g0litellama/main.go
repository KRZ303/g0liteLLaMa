// Command g0litellama is the core binary. It parses the CLI surface and hands
// every boot to internal/appboot, the single composition root shared with the
// public pkg/coreboot facade the TUI binary embeds.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"g0litellama/internal/appboot"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
)

// tuiSidecarEnv marks a headless child spawned by a parent that waits on a
// readiness record.
const tuiSidecarEnv = "G0LITELLAMA_TUI_SIDECAR"

// version is stamped at build time by scripts/build-release.sh via
// -ldflags "-X main.version=..." so a shipped binary can say what it is. A
// plain `go build` leaves the development default.
var version = "dev"

func main() {
	addr := flag.String("addr", platform.DefaultListenAddr, "g0liteLLaMa listen address")
	appRoot := flag.String("app-root", "", "application home; overrides G0LITELLAMA_HOME and defaults to ~/.g0liteLLaMa")
	allowUnsafeBind := flag.Bool("allow-unsafe-bind", false, "allow non-loopback listen address; unsafe, do not expose this localhost-only command API to a LAN")
	upstream := flag.String("upstream", platform.DefaultUpstreamURL, "litert-lm server URL")
	launchRuntime := flag.Bool("launch-runtime", true, "start and manage a litert-lm serve child process")
	runtimeExe := flag.String("runtime-exe", "", "path to litert-lm executable; empty follows the validated managed selection")
	runtimeHost := flag.String("runtime-host", litert.DefaultRuntimeHost, "litert-lm serve host")
	runtimePort := flag.Int("runtime-port", litert.DefaultRuntimePort, "litert-lm serve port")
	modelFile := flag.String("model-file", "", "local .litertlm file to import before serving; defaults under the configured model folder")
	modelID := flag.String("model-id", litert.DefaultModelID, "LiteRT-LM registry model ID")
	importModel := flag.Bool("import-model", true, "import -model-file into the LiteRT-LM registry when missing")
	runtimeVerbose := flag.Bool("runtime-verbose", false, "pass --verbose to litert-lm serve")
	headless := flag.Bool("headless", false, "run without the interactive terminal UI")
	desktop := flag.Bool("desktop", false, "start the installed desktop companion and exit")
	desktopService := flag.Bool("desktop-service", false, "internal desktop companion service mode")
	desktopDevOrigin := flag.String("desktop-dev-origin", "", "exact HTTP loopback Vite origin matching the desktop-service host")
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Printf("g0litellama %s\n", version)
		return
	}
	mode, err := appboot.SelectMode(*headless, *desktop, *desktopService)
	if err != nil {
		log.Fatal(err)
	}
	if *desktopDevOrigin != "" && mode != appboot.ModeDesktopService {
		log.Fatal("-desktop-dev-origin requires --desktop-service")
	}
	if err := appboot.ValidateDesktopDevOrigin(*desktopDevOrigin); err != nil {
		log.Fatal(err)
	}
	if mode == appboot.ModeDesktopService && *allowUnsafeBind {
		log.Fatal("-allow-unsafe-bind is incompatible with --desktop-service")
	}
	if mode == appboot.ModeDesktopService {
		addressSet := false
		flag.Visit(func(current *flag.Flag) { addressSet = addressSet || current.Name == "addr" })
		if !addressSet {
			*addr = "127.0.0.1:0"
		}
	}
	sidecar := os.Getenv(tuiSidecarEnv) != ""
	allowEphemeralPort := mode == appboot.ModeDesktopService || sidecar
	if err := appboot.ValidateListenAddr(*addr, *allowUnsafeBind, allowEphemeralPort); err != nil {
		log.Fatal(err)
	}
	if mode == appboot.ModeDesktopLauncher {
		if err := appboot.LaunchDesktopCompanion(); err != nil {
			log.Fatal(err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = appboot.Boot(ctx, appboot.Config{
		Mode:               mode,
		Addr:               *addr,
		AppRoot:            *appRoot,
		AllowUnsafeBind:    *allowUnsafeBind,
		AllowEphemeralPort: allowEphemeralPort,
		Upstream:           *upstream,
		LaunchRuntime:      *launchRuntime,
		RuntimeExe:         *runtimeExe,
		RuntimeHost:        *runtimeHost,
		RuntimePort:        *runtimePort,
		ModelFile:          *modelFile,
		ModelID:            *modelID,
		ImportModel:        *importModel,
		RuntimeVerbose:     *runtimeVerbose,
		EmitReadiness:      mode == appboot.ModeDesktopService || sidecar,
		ReadinessWriter:    os.Stdout,
		DesktopDevOrigin:   *desktopDevOrigin,
		DesktopInput:       os.Stdin,
	})
	if err != nil {
		log.Fatal(err)
	}
}
