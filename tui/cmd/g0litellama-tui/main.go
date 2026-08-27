package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/pkg/coreboot"
	"g0litellama/tui"
	"g0litellama/tui/clientstate"
)

// newEventSenders builds the two ways to push a message produced outside the
// Bubble Tea runtime into the program.
//
// send is for superseded updates — mirror changes and connection-state
// transitions. It never blocks the producer: on a full buffer the update is
// dropped, because the next mirror change or tick carries the same truth.
//
// sendTerminal is for a message with no successor, i.e. the owned core's exit.
// Dropping that one strands the TUI on a frozen screen with no diagnostics, so
// it waits for the program to take it rather than discarding it.
func newEventSenders(ctx context.Context, events chan tea.Msg) (send, sendTerminal func(tea.Msg)) {
	send = func(msg tea.Msg) {
		select {
		case events <- msg:
		default:
		}
	}
	sendTerminal = func(msg tea.Msg) {
		select {
		case events <- msg:
		case <-ctx.Done():
		}
	}
	return send, sendTerminal
}

// version is stamped at build time by scripts/build-release.sh via
// -ldflags "-X main.version=..." so a shipped binary can say what it is. A
// plain `go build` leaves the development default.
var version = "dev"

func main() {
	headless := flag.Bool("headless", false, "run the embedded core process without the interactive terminal UI (used by the TUI's own sidecar spawn)")
	connectURL := flag.String("connect", "", "attach the TUI to an already-running core at this URL")
	headlessBinary := flag.String("headless-binary", "", "path to the headless core binary (defaults to this executable)")
	appRoot := flag.String("app-root", "", "application home; passed to sidecar")

	// Sidecar-side flags forwarded to the headless binary.
	addr := flag.String("addr", "127.0.0.1:0", "sidecar listen address (ephemeral port)")
	upstream := flag.String("upstream", "", "litert-lm server URL")
	launchRuntime := flag.Bool("launch-runtime", false, "start litert-lm in sidecar")
	runtimeExe := flag.String("runtime-exe", "", "path to litert-lm")
	runtimeHost := flag.String("runtime-host", "127.0.0.1", "litert-lm host")
	runtimePort := flag.Int("runtime-port", 0, "litert-lm port")
	modelFile := flag.String("model-file", "", "local model file")
	modelID := flag.String("model-id", "", "model registry ID")
	importModel := flag.Bool("import-model", true, "import model into LiteRT-LM registry")
	runtimeVerbose := flag.Bool("runtime-verbose", false, "pass --verbose to litert-lm")
	allowUnsafeBind := flag.Bool("allow-unsafe-bind", false, "allow non-loopback listen address")
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Parse()
	launchRuntimeExplicit := false
	flag.Visit(func(current *flag.Flag) {
		launchRuntimeExplicit = launchRuntimeExplicit || current.Name == "launch-runtime"
	})
	effectiveLaunchRuntime := resolveLaunchRuntime(*headless, *launchRuntime, launchRuntimeExplicit)

	if *showVersion {
		fmt.Printf("g0litellama-tui %s\n", version)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// -headless embeds the core: this same binary re-executes itself with
	// -headless as its sidecar child (see resolveSidecarExecutable +
	// buildSidecarArgs), so the one distributable is both TUI and core.
	if *headless {
		err := coreboot.RunHeadless(ctx, coreboot.Config{
			Addr:            *addr,
			AppRoot:         *appRoot,
			AllowUnsafeBind: *allowUnsafeBind,
			Upstream:        *upstream,
			LaunchRuntime:   effectiveLaunchRuntime,
			RuntimeExe:      *runtimeExe,
			RuntimeHost:     *runtimeHost,
			RuntimePort:     *runtimePort,
			ModelFile:       *modelFile,
			ModelID:         *modelID,
			ImportModel:     *importModel,
			RuntimeVerbose:  *runtimeVerbose,
			EmitReadiness:   os.Getenv("G0LITELLAMA_TUI_SIDECAR") != "",
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Fatal(err)
		}
		return
	}

	var baseURL string
	var sidecar *sidecarProcess

	connect := strings.TrimSpace(*connectURL)
	if connect != "" {
		if err := validateConnectTarget(ctx, connect); err != nil {
			log.Fatalf("connect validation: %v", err)
		}
		baseURL = strings.TrimRight(connect, "/")
	} else {
		executable := resolveSidecarExecutable(*headlessBinary)
		sf := sidecarFlags{
			appRoot:        *appRoot,
			addr:           *addr,
			upstream:       *upstream,
			launchRuntime:  effectiveLaunchRuntime,
			runtimeExe:     *runtimeExe,
			runtimeHost:    *runtimeHost,
			runtimePort:    *runtimePort,
			modelFile:      *modelFile,
			modelID:        *modelID,
			importModel:    *importModel,
			runtimeVerbose: *runtimeVerbose,
			allowUnsafe:    *allowUnsafeBind,
		}
		var err error
		sidecar, err = startHeadlessSidecar(ctx, executable, sf)
		if err != nil {
			log.Fatalf("start headless sidecar: %v", err)
		}
		baseURL = sidecar.baseURL
	}

	apiClient, clientErr := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: baseURL})
	if clientErr != nil {
		log.Fatalf("create API client: %v", clientErr)
	}

	// events carries messages produced outside the Bubble Tea runtime into the
	// program.
	events := make(chan tea.Msg, 64)
	send, sendTerminal := newEventSenders(ctx, events)

	mirror, mirrorErr := clientstate.NewMirror(ctx, clientstate.MirrorOptions{
		BaseOrigin: baseURL,
		Listener: func(update clientstate.MirrorUpdate) {
			send(tui.MirrorUpdateMessage(update))
		},
		ConnectionListener: func(state clientstate.ConnectionState) {
			send(tui.ConnectionStateMessage(state))
		},
	})
	if mirrorErr != nil {
		log.Fatalf("create state mirror: %v", mirrorErr)
	}
	if _, startErr := mirror.Start(ctx); startErr != nil {
		log.Fatalf("start state mirror subscriptions: %v", startErr)
	}

	// Supervise the owned child for the life of the session. Its death is
	// terminal for the TUI; an attached (--connect) target has no child here.
	if sidecar != nil {
		go func() {
			waitErr := sidecar.wait()
			sendTerminal(tui.SidecarExitMessage(waitErr, sidecar.diagnostics()))
		}()
	}

	chatEndpoint := fmt.Sprintf("%s/v1/chat/completions", baseURL)
	tuiErr := tui.Run(
		tui.WithAPIClient(apiClient),
		tui.WithMirror(mirror),
		tui.WithChatEndpoint(chatEndpoint),
		tui.WithConnectionState(baseURL, sidecar != nil),
		tui.WithEvents(events),
	)
	if errors.Is(tuiErr, context.Canceled) {
		tuiErr = nil
	}

	// Attach (--connect) mode owns no child, so sidecar is nil and shutdown is a
	// no-op: the remote core is never signalled.
	sidecar.shutdown(sidecarShutdownGrace)

	if tuiErr != nil {
		log.Fatal(tuiErr)
	}
}

func resolveLaunchRuntime(headless bool, configured bool, explicitlySet bool) bool {
	if headless && !explicitlySet {
		return true
	}
	return configured
}

func resolveSidecarExecutable(explicitPath string) string {
	if strings.TrimSpace(explicitPath) != "" {
		return explicitPath
	}
	executable, err := os.Executable()
	if err != nil {
		return "g0litellama"
	}
	return executable
}
