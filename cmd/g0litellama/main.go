// Command g0litellama starts the headless core or opens the desktop app.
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

// version is stamped at build time by scripts/build-release.sh via
// -ldflags "-X main.version=..." so a shipped binary can say what it is. A
// plain `go build` leaves the development default.
var version = "dev"

func main() {
	serviceFile := flag.String("config", "", "headless service JSON file; sets the listener, runners, and startup settings")
	addr := flag.String("addr", platform.DefaultListenAddr, "g0liteLLaMa listen address")
	appRoot := flag.String("app-root", "", "application home; overrides G0LITELLAMA_HOME and defaults to ~/.g0liteLLaMa")
	allowUnsafeBind := flag.Bool("allow-unsafe-bind", false, "allow a non-loopback listen address (traffic is unencrypted without a TLS proxy or a tunnel)")
	upstream := flag.String("upstream", "", "explicit LiteRT-LM server URL; defaults to the runtime host and port")
	launchRuntime := flag.Bool("launch-runtime", true, "start and manage a litert-lm serve child process")
	runtimeExe := flag.String("runtime-exe", "", "path to litert-lm executable; empty follows the validated managed selection")
	runtimeHost := flag.String("runtime-host", litert.DefaultRuntimeHost, "litert-lm serve host")
	runtimePort := flag.Int("runtime-port", litert.DefaultRuntimePort, "litert-lm serve port")
	modelFile := flag.String("model-file", "", "local .litertlm file to import before serving; defaults under the configured model folder")
	modelID := flag.String("model-id", litert.DefaultModelID, "LiteRT-LM registry model ID")
	importModel := flag.Bool("import-model", true, "import -model-file into the LiteRT-LM registry when missing")
	runtimeVerbose := flag.Bool("runtime-verbose", false, "pass --verbose to litert-lm serve")
	headless := flag.Bool("headless", false, "run the headless core (default)")
	desktop := flag.Bool("desktop", false, "start the installed desktop companion and exit")
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), commandUsage)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Printf("g0litellama %s\n", version)
		return
	}
	configSet := false
	flag.Visit(func(option *flag.Flag) {
		configSet = configSet || option.Name == "config"
	})
	if configSet {
		if *serviceFile == "" {
			log.Fatal("-config requires a service file path")
		}
		if flag.NArg() != 0 || *desktop {
			log.Fatal("-config applies only when starting the headless service")
		}
		flag.Visit(func(option *flag.Flag) {
			switch option.Name {
			case "app-root", "config", "headless":
			default:
				log.Fatalf("-%s cannot be combined with -config; use the service file", option.Name)
			}
		})
	}
	if flag.NArg() != 0 {
		if err := runCommand(*appRoot, *addr, *allowUnsafeBind, flag.Args()); err != nil {
			log.Fatal(err)
		}
		return
	}
	mode, err := appboot.SelectMode(*headless, *desktop)
	if err != nil {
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

	emitReadiness := os.Getenv("G0LITELLAMA_EMIT_READINESS") != ""
	err = appboot.Boot(ctx, appboot.Config{
		Mode:               mode,
		ServiceFile:        *serviceFile,
		Addr:               *addr,
		AppRoot:            *appRoot,
		AllowUnsafeBind:    *allowUnsafeBind,
		AllowEphemeralPort: emitReadiness,
		Upstream:           *upstream,
		LaunchRuntime:      *launchRuntime,
		RuntimeExe:         *runtimeExe,
		RuntimeHost:        *runtimeHost,
		RuntimePort:        *runtimePort,
		ModelFile:          *modelFile,
		ModelID:            *modelID,
		ImportModel:        *importModel,
		RuntimeVerbose:     *runtimeVerbose,
		EmitReadiness:      emitReadiness,
		ReadinessWriter:    os.Stdout,
	})
	if err != nil {
		log.Fatal(err)
	}
}
