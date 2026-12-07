//go:build darwin || windows

package main

import (
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const windowChromePrefix = "g0litellama:window:"

type windowChromeStatus uint8

const (
	chromeUnready windowChromeStatus = iota
	chromeReady
	chromeMounted
)

type windowChromeDocument struct {
	generation uint64
	status     windowChromeStatus
}

// Keep the most recent generation even after unload. Wails handles raw
// messages in separate goroutines, so earlier posts can arrive late.
func (document *windowChromeDocument) accept(action string, generation uint64) bool {
	if generation < document.generation {
		return false
	}
	switch action {
	case "ready":
		if generation > document.generation {
			*document = windowChromeDocument{generation, chromeReady}
		}
		return document.status != chromeUnready
	case "unready":
		*document = windowChromeDocument{generation, chromeUnready}
		return true
	case "controls-rendered":
		if generation != document.generation || document.status == chromeUnready {
			return false
		}
		document.status = chromeMounted
		return true
	default:
		return generation == document.generation && document.status == chromeMounted
	}
}

func parseWindowChromeMessage(message string) (string, uint64, bool) {
	command, ok := strings.CutPrefix(message, windowChromePrefix)
	separator := strings.LastIndexByte(command, ':')
	if !ok || separator < 1 {
		return "", 0, false
	}
	generation, err := strconv.ParseUint(command[separator+1:], 10, 64)
	return command[:separator], generation, err == nil && generation > 0 && generation <= (1<<53)-1
}

func windowPageOrigin(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.Port() == "" || parsed.User != nil {
		return ""
	}
	return "http://" + parsed.Host
}

func isWindowChromeSource(platform, expected string, source *application.OriginInfo) bool {
	if expected == "" || source == nil || windowPageOrigin(source.Origin) != expected {
		return false
	}
	if platform == "windows" {
		// WebView2 delivers this event from the top-level document. Its
		// reported sender and current URLs can differ after SPA navigation.
		return windowPageOrigin(source.TopOrigin) == expected
	}
	return platform == "darwin" && source.IsMainFrame
}

func (s *shell) handleWindowChrome(sender application.Window, message string, source *application.OriginInfo) {
	action, generation, found := parseWindowChromeMessage(message)
	window := s.window.Load()
	if !found || window == nil || sender != window || s.quitting.Load() || !isWindowChromeSource(runtime.GOOS, s.windowOrigin, source) {
		return
	}
	application.InvokeSync(func() { s.runWindowChromeAction(window, action, generation) })
}

func (s *shell) runWindowChromeAction(window *application.WebviewWindow, action string, generation uint64) {
	if s.quitting.Load() || !s.windowDocument.accept(action, generation) {
		return
	}
	switch action {
	case "ready":
		// Our page uses the in-process core directly. Mark it ready for
		// ExecJS through Wails without loading the Wails HTTP runtime.
		if !s.windowRuntimeReady {
			window.HandleMessage("wails:runtime:ready")
			s.windowRuntimeReady = true
		}
		s.syncWindowFrame(window)
		s.publishWindowChrome(window, s.windowDocument.status == chromeReady)
		return
	case "controls-rendered", "unready":
		s.syncWindowFrame(window)
		return
	}
	switch action {
	case "close":
		window.Close()
	case "minimize":
		window.Minimise()
	case "toggle-maximize":
		if window.IsFullscreen() {
			window.UnFullscreen()
		} else {
			window.ToggleMaximise()
		}
		s.publishWindowChrome(window, false)
	case "toggle-fullscreen":
		if runtime.GOOS == "darwin" {
			window.ToggleFullscreen()
		}
	case "drag":
		window.HandleMessage("wails:drag")
	case "double-click":
		if runtime.GOOS == "darwin" {
			window.HandleMessage("wails:drag:doubleclick")
		} else if !window.IsFullscreen() {
			window.ToggleMaximise()
		}
		s.publishWindowChrome(window, false)
	case "resize:n-resize", "resize:ne-resize", "resize:e-resize", "resize:se-resize",
		"resize:s-resize", "resize:sw-resize", "resize:w-resize", "resize:nw-resize":
		if runtime.GOOS == "windows" && window.Resizable() && !window.IsMaximised() {
			window.HandleMessage("wails:" + action)
		}
	}
}

func (s *shell) observeWindowChrome(window *application.WebviewWindow) {
	for _, event := range []events.WindowEventType{
		events.Common.WindowMaximise, events.Common.WindowUnMaximise, events.Common.WindowRestore,
		events.Common.WindowFullscreen, events.Common.WindowUnFullscreen,
	} {
		window.OnWindowEvent(event, func(*application.WindowEvent) {
			application.InvokeSync(func() {
				if event == events.Common.WindowUnFullscreen {
					s.syncWindowFrame(window)
				}
				s.publishWindowChrome(window, false)
			})
		})
	}
}

func (s *shell) syncWindowFrame(window *application.WebviewWindow) {
	frameless := s.windowDocument.status == chromeMounted
	if s.windowFrameless == frameless || window.IsFullscreen() || s.quitting.Load() {
		return
	}
	window.SetFrameless(frameless)
	setNativeWindowBorder(window, frameless)
	s.windowFrameless = frameless
	if frameless {
		select {
		case s.initialFrameReady <- struct{}{}:
		default:
		}
	}
}

func (s *shell) publishWindowChrome(window *application.WebviewWindow, requestControls bool) {
	if s.windowDocument.status == chromeUnready || s.quitting.Load() {
		return
	}
	window.ExecJS(fmt.Sprintf(
		`if (window.location.origin === %q) window.dispatchEvent(new CustomEvent("g0lite-window-state", {detail:{platform:%q,maximized:%t,fullscreen:%t,generation:%d,requestControls:%t}}));`,
		s.windowOrigin, runtime.GOOS, window.IsMaximised(), window.IsFullscreen(), s.windowDocument.generation, requestControls,
	))
}
