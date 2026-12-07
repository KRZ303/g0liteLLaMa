//go:build darwin || windows

package main

import (
	"context"
	"errors"
	"log"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"g0litellama/desktop/wails/assets"
	"g0litellama/pkg/desktopboot"
)

const (
	windowName  = "main"
	windowTitle = "g0liteLLaMa"
	devOrigin   = "http://127.0.0.1:5173"
	// shutdownWait must exceed the core's own bounded shutdown: it waits up to
	// 5 s for a runner start to unwind, 5 s for the HTTP server, and 5 s for
	// managed runners to close. Quitting earlier would leave a managed runtime
	// child alive with no supervisor.
	shutdownWait = 20 * time.Second

	// singleInstanceID identifies the desktop shell to the platform lock. A
	// second launch focuses the running window instead of booting a second core.
	singleInstanceID = "com.g0litellama.g0liteLLaMa.desktop"

	devModeEnv         = "G0LITELLAMA_DESKTOP_DEV"
	backgroundTestEnv  = "G0LITELLAMA_BACKGROUND_TEST"
	startupFailureText = "The local desktop core failed to start."
	initialFrameWait   = 2 * time.Second
)

// shell owns the window, tray, and in-process core for the desktop app.
type shell struct {
	app    *application.App
	window atomic.Pointer[application.WebviewWindow]
	// Written before window is published and read by the native message handler.
	windowOrigin string
	// Window chrome state belongs to the native UI thread.
	windowRuntimeReady bool
	windowDocument     windowChromeDocument
	windowFrameless    bool
	windowVisibility   mainWindowVisibility
	initialFrameReady  chan struct{}

	// targetReady receives the final window URL once the core is listening, or
	// an empty string when the core fails before readiness.
	targetReady chan string

	ctx          context.Context
	cancel       context.CancelFunc
	coreDone     chan struct{}
	coreOnce     sync.Once
	coreStop     sync.Once
	shutdownOnce sync.Once
	quitApp      func()

	devOrigin string

	ready           atomic.Bool
	quitting        atomic.Bool
	coreStopped     atomic.Bool
	exitCode        atomic.Int32
	startupReported atomic.Bool
}

func newShell() *shell {
	ctx, cancel := context.WithCancel(context.Background())
	result := &shell{
		ctx:               ctx,
		cancel:            cancel,
		coreDone:          make(chan struct{}),
		targetReady:       make(chan string, 1),
		initialFrameReady: make(chan struct{}, 1),
	}
	if os.Getenv(devModeEnv) == "1" {
		result.devOrigin = devOrigin
	}
	return result
}

// build creates the application and tray before booting the core. Readiness is
// consumed after the platform event loop starts, so slow model verification
// cannot freeze native Quit or strand a late ready core behind a blank window.
func (s *shell) build() *application.App {
	s.app = application.New(application.Options{
		Name:              windowTitle,
		Description:       "g0liteLLaMa desktop shell",
		Icon:              assets.AppIcon,
		RawMessageHandler: s.handleWindowChrome,
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyRegular,
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: singleInstanceID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				s.showMain()
			},
		},
		// macOS routes Cmd+Q and the application Quit item through
		// applicationShouldTerminate. Cancel it until the core has stopped so
		// the shutdown path always runs first.
		ShouldQuit: func() bool {
			if s.coreStopped.Load() {
				return true
			}
			go s.requestQuit()
			return false
		},
		OnShutdown: s.stopCore,
	})

	s.quitApp = s.app.Quit
	s.buildTray()
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go s.startCoreAndWindow()
	})

	return s.app
}

// startCoreAndWindow creates the window with its final URL. Navigating an
// already-created webview races its initial load on macOS.
func (s *shell) startCoreAndWindow() {
	go s.runCore()
	target, ok := waitForTarget(s.ctx, s.targetReady)
	if !ok || s.quitting.Load() {
		return
	}
	if target == "" {
		s.reportStartupFailure()
		return
	}
	s.createWindow(target)
	s.showInitialWindow()
}

func waitForTarget(ctx context.Context, ready <-chan string) (string, bool) {
	select {
	case <-ctx.Done():
		return "", false
	case target := <-ready:
		return target, ctx.Err() == nil
	}
}

func (s *shell) buildTray() {
	menu := s.app.NewMenu()
	menu.Add("Show").OnClick(func(*application.Context) {
		s.showMain()
	})
	menu.Add("Hide").OnClick(func(*application.Context) {
		s.hideMain()
	})
	menu.Add("Quit").OnClick(func(*application.Context) {
		go s.requestQuit()
	})

	tray := s.app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(assets.TrayIcon)
		tray.SetLabel("G0")
	} else {
		tray.SetIcon(assets.WindowsTrayIcon)
	}
	tray.SetTooltip(windowTitle)
	tray.SetMenu(menu)
}

func (s *shell) runCore() {
	s.coreOnce.Do(func() {
		config := desktopboot.Config{
			ImportModel: true,
			DevOrigin:   s.devOrigin,
			NativeHost:  s,
			OnReady:     s.onReady,
		}
		err := desktopboot.Run(s.ctx, config)
		s.finishCore()

		if err != nil {
			log.Printf("g0liteLLaMa desktop core stopped: %v", err)
		}
		if s.quitting.Load() {
			return
		}
		if !s.ready.Load() {
			s.signalTarget("")
			return
		}
		go s.requestQuit()
	})
}

// onReady runs on the core goroutine while the core is listening and serving.
// It hands the session token to the page through the URL fragment. The token is
// never written to a log line or an error message.
func (s *shell) onReady(origin, token string) {
	if origin == "" || token == "" {
		log.Printf("g0liteLLaMa desktop core reported an incomplete session")
		s.signalTarget("")
		return
	}
	s.ready.Store(true)
	log.Printf("g0liteLLaMa desktop core listening at %s", origin)

	target := origin + "/#g0token=" + token
	if s.devOrigin != "" {
		log.Printf("g0liteLLaMa desktop loading development origin %s", s.devOrigin)
		target = s.devOrigin + "/#g0token=" + token
	}
	s.signalTarget(target)
}

// signalTarget delivers readiness without blocking a cancelled startup.
func (s *shell) signalTarget(target string) {
	select {
	case s.targetReady <- target:
	default:
	}
}

func (s *shell) inspectorEnabled() bool {
	return s.devOrigin != "" && os.Getenv("G0LITELLAMA_DESKTOP_INSPECTOR") == "1"
}

func initialWindowState(platform string) application.WindowState {
	if platform == "windows" {
		// SW_MAXIMIZE also shows the HWND, even when Wails starts hidden.
		return application.WindowStateNormal
	}
	return application.WindowStateMaximised
}

func (s *shell) windowOptions(target string) application.WebviewWindowOptions {
	if target == "" {
		target = "about:blank"
	}
	options := application.WebviewWindowOptions{
		Name:                   windowName,
		Title:                  windowTitle,
		URL:                    target,
		Hidden:                 true,
		Width:                  1280,
		Height:                 820,
		MinWidth:               1280,
		MinHeight:              800,
		StartState:             initialWindowState(runtime.GOOS),
		Mac:                    application.MacWindow{CornerType: application.MacWindowCornerTypeSquare, DisableShadow: true},
		Windows:                application.WindowsWindow{DisableFramelessWindowDecorations: true},
		OpenInspectorOnStartup: s.inspectorEnabled(),
	}
	if runtime.GOOS == "darwin" {
		// AppKit's performClose requires a Closable style bit, which the
		// borderless mask lacks. Route Cmd+W through our normal close hook.
		options.KeyBindings = map[string]func(application.Window){
			"Cmd+W": func(window application.Window) { window.Close() },
		}
	}
	return options
}

func (s *shell) createWindow(target string) {
	window := application.NewWindow(s.windowOptions(target))
	s.windowOrigin = windowPageOrigin(target)
	s.window.Store(window)

	// Register handlers before Run starts the first navigation.
	window.RegisterHook(events.Common.WindowClosing, s.onWindowClosing)
	s.observeWindowChrome(window)
	if runtime.GOOS == "darwin" && s.inspectorEnabled() {
		var opened sync.Once
		window.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
			opened.Do(func() {
				log.Print("g0liteLLaMa opening the development webview inspector")
				openDevelopmentInspector(window)
			})
		})
	}
	s.app.Window.Add(window)
	window.Run()
}

// onWindowClosing keeps the tray and core alive until an explicit Quit.
func (s *shell) onWindowClosing(event *application.WindowEvent) {
	if s.quitting.Load() {
		return
	}
	event.Cancel()
	s.hideMain()
}

type mainWindowVisibility struct {
	frameDecided bool
	hidden       bool
	shown        bool
}

func (visibility *mainWindowVisibility) reveal() (show, first bool) {
	if !visibility.frameDecided || visibility.hidden {
		return false, false
	}
	first = !visibility.shown
	visibility.shown = true
	return true, first
}

// Keep the window hidden until the page takes over its frame. If rendering
// fails, show the normal system window so the user can still operate it.
func (s *shell) showInitialWindow() {
	if backgroundTest() {
		return
	}
	timer := time.NewTimer(initialFrameWait)
	defer timer.Stop()
	select {
	case <-s.ctx.Done():
		return
	case <-s.initialFrameReady:
	case <-timer.C:
	}
	application.InvokeSync(func() {
		s.windowVisibility.frameDecided = true
		s.showMainWindow()
	})
}

func (s *shell) showMain() {
	if s.app == nil || backgroundTest() {
		return
	}
	application.InvokeSync(func() {
		s.windowVisibility.hidden = false
		s.showMainWindow()
	})
}

func (s *shell) showMainWindow() {
	window := s.window.Load()
	if window == nil || s.quitting.Load() {
		return
	}
	show, first := s.windowVisibility.reveal()
	if !show {
		return
	}
	if first && runtime.GOOS == "windows" {
		window.Maximise()
	}
	if window.IsMinimised() {
		window.UnMinimise()
	}
	window.Show()
	window.Focus()
}

func (s *shell) hideMain() {
	if s.app == nil {
		return
	}
	application.InvokeSync(func() {
		s.windowVisibility.hidden = true
		if window := s.window.Load(); window != nil {
			window.Hide()
		}
	})
}

// requestQuit is the single shutdown path for the tray menu, the native quit
// route, Cmd+Q, and a late core failure. Only the first caller continues.
func (s *shell) requestQuit() {
	if !s.quitting.CompareAndSwap(false, true) {
		return
	}
	s.stopCore()
	s.quitApp()
}

// stopCore cancels the core and waits a bounded time for desktopboot.Run to
// return. It is idempotent and safe to call from the shutdown hook.
func (s *shell) stopCore() {
	s.stopCoreWithin(shutdownWait)
}

func (s *shell) stopCoreWithin(timeout time.Duration) {
	s.shutdownOnce.Do(func() {
		defer s.coreStopped.Store(true)
		s.cancel()
		select {
		case <-s.coreDone:
		case <-time.After(timeout):
			log.Printf("g0liteLLaMa desktop core did not stop within %s", timeout)
		}
	})
}

// finishCore records that desktopboot.Run has returned.
func (s *shell) finishCore() {
	s.coreStop.Do(func() {
		close(s.coreDone)
	})
}

func (s *shell) reportStartupFailure() {
	if !s.startupReported.CompareAndSwap(false, true) {
		return
	}
	log.Printf("g0liteLLaMa desktop core failed before the window was ready")
	s.exitCode.Store(1)

	dialog := s.app.Dialog.Error().
		SetTitle(windowTitle).
		SetMessage(startupFailureText)
	button := dialog.AddButton("Quit")
	button.SetAsDefault()
	button.SetAsCancel()
	button.OnClick(func() {
		// AppKit can end the process during terminate. Preserve the failure
		// status, but join the core before exiting from the dialog action.
		go func() {
			s.stopCore()
			os.Exit(int(s.exitCode.Load()))
		}()
	})
	dialog.Show()
}

// SelectDirectory implements desktopboot.NativeHost.
func (s *shell) SelectDirectory(ctx context.Context) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if s.app == nil {
		return "", false, errors.New("desktop window is unavailable")
	}
	window := s.window.Load()
	if window == nil {
		return "", false, errors.New("desktop window is unavailable")
	}
	path, err := s.app.Dialog.OpenFile().
		SetTitle("Select a directory").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		AttachToWindow(window).
		PromptForSingleSelection()
	if err != nil {
		return "", false, err
	}
	if path == "" {
		return "", false, nil
	}
	return path, true, nil
}

// Quit implements desktopboot.NativeHost. The HTTP response must be written
// before the process stops, so the shutdown runs asynchronously.
func (s *shell) Quit(context.Context) error {
	go s.requestQuit()
	return nil
}

func backgroundTest() bool {
	return os.Getenv(backgroundTestEnv) == "1"
}
