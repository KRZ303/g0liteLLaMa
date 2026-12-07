//go:build darwin || windows

package main

import (
	"runtime"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowRetainsSystemTitleBarUntilControlsMount(t *testing.T) {
	s := newShell()
	defer s.cancel()
	options := s.windowOptions("http://127.0.0.1:9379/")
	titleBar := options.Mac.TitleBar
	if options.Frameless || options.DisableResize || titleBar.Hide || titleBar.HideTitle || titleBar.AppearsTransparent {
		t.Fatal("startup options remove system window controls before the webview is ready")
	}
	if !options.Hidden {
		t.Fatal("the window can flash the system frame before WebView startup")
	}
	if options.Mac.CornerType != application.MacWindowCornerTypeSquare || !options.Windows.DisableFramelessWindowDecorations {
		t.Fatal("custom framing retains native outer decorations")
	}
	if runtime.GOOS == "darwin" && options.KeyBindings["Cmd+W"] == nil {
		t.Fatal("borderless AppKit window has no native Cmd+W close binding")
	}
}

func TestWindowsMaximizesOnlyAtFirstRequestedReveal(t *testing.T) {
	if state := initialWindowState("windows"); state != application.WindowStateNormal {
		t.Fatalf("Windows could show on hidden startup with state %v", state)
	}
	var visibility mainWindowVisibility
	if show, _ := visibility.reveal(); show {
		t.Fatal("Show bypassed the initial frame decision")
	}
	visibility.hidden = true
	visibility.frameDecided = true
	if show, _ := visibility.reveal(); show {
		t.Fatal("the frame decision bypassed an explicit Hide request")
	}
	visibility.hidden = false
	if show, first := visibility.reveal(); !show || !first {
		t.Fatal("the first requested Show did not get the initial maximize flag")
	}
	visibility.hidden = true
	visibility.hidden = false
	if show, first := visibility.reveal(); !show || first {
		t.Fatal("a later Show would reapply the initial maximize flag")
	}
}

func TestWindowChromeIgnoresReorderedMessagesFromUnloadedDocuments(t *testing.T) {
	var document windowChromeDocument
	for _, step := range []struct {
		action     string
		generation uint64
		accepted   bool
		live       uint64
		status     windowChromeStatus
	}{
		{"controls-rendered", 100, false, 0, chromeUnready},
		{"ready", 100, true, 100, chromeReady},
		{"ready", 100, true, 100, chromeReady},
		{"controls-rendered", 100, true, 100, chromeMounted},
		{"ready", 200, true, 200, chromeReady},
		{"controls-rendered", 200, true, 200, chromeMounted},
		{"unready", 100, false, 200, chromeMounted},
		{"ready", 100, false, 200, chromeMounted},
		{"controls-rendered", 100, false, 200, chromeMounted},
		{"close", 100, false, 200, chromeMounted},
		{"unready", 200, true, 200, chromeUnready},
		{"controls-rendered", 200, false, 200, chromeUnready},
		{"ready", 200, false, 200, chromeUnready},
		{"ready", 300, true, 300, chromeReady},
		{"controls-rendered", 300, true, 300, chromeMounted},
		{"unready", 400, true, 400, chromeUnready},
		{"ready", 400, false, 400, chromeUnready},
		{"controls-rendered", 400, false, 400, chromeUnready},
	} {
		accepted := document.accept(step.action, step.generation)
		if accepted != step.accepted || document.generation != step.live || document.status != step.status {
			t.Fatalf("%s:%d returned %t with %+v; want %t, %d, %d", step.action, step.generation, accepted, document, step.accepted, step.live, step.status)
		}
	}
}

func TestWindowChromeMessagesRequireSafeGeneration(t *testing.T) {
	action, generation, ok := parseWindowChromeMessage(windowChromePrefix + "resize:ne-resize:1800000000000000")
	if !ok || action != "resize:ne-resize" || generation != 1800000000000000 {
		t.Fatalf("resize message parsed as %q %d %t", action, generation, ok)
	}
	for _, suffix := range []string{"ready", "ready:0", "ready:-1", "ready:9007199254740992", "ready:xx"} {
		if _, _, accepted := parseWindowChromeMessage(windowChromePrefix + suffix); accepted {
			t.Fatalf("invalid message %q accepted", suffix)
		}
	}
}

func TestWindowChromeAcceptsOnlyTheShellDocument(t *testing.T) {
	const origin = "http://127.0.0.1:9379"
	const document = origin + "/library/models?from=setup"
	for _, test := range []struct {
		name     string
		platform string
		source   *application.OriginInfo
		want     bool
	}{
		{"macOS main frame", "darwin", &application.OriginInfo{Origin: document, IsMainFrame: true}, true},
		{"macOS child frame", "darwin", &application.OriginInfo{Origin: document}, false},
		{"Windows current page", "windows", &application.OriginInfo{Origin: document, TopOrigin: document}, true},
		{"Windows title bar after navigation", "windows", &application.OriginInfo{Origin: origin + "/#g0token=test", TopOrigin: document}, true},
		{"Windows fragment update", "windows", &application.OriginInfo{Origin: document + "#first", TopOrigin: document + "#second"}, true},
		{"Windows missing top document", "windows", &application.OriginInfo{Origin: document}, false},
		{"Windows top origin changed", "windows", &application.OriginInfo{Origin: document, TopOrigin: "https://example.com/"}, false},
		{"Windows top loopback port changed", "windows", &application.OriginInfo{Origin: document, TopOrigin: "http://127.0.0.1:5173/"}, false},
		{"Windows sender origin changed", "windows", &application.OriginInfo{Origin: "https://example.com/", TopOrigin: document}, false},
		{"different port", "darwin", &application.OriginInfo{Origin: "http://127.0.0.1:5173/", IsMainFrame: true}, false},
		{"foreign origin", "windows", &application.OriginInfo{Origin: "https://example.com/", TopOrigin: "https://example.com/"}, false},
		{"credentials in URL", "darwin", &application.OriginInfo{Origin: "http://me@127.0.0.1:9379/", IsMainFrame: true}, false},
		{"missing metadata", "darwin", nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if accepted := isWindowChromeSource(test.platform, origin, test.source); accepted != test.want {
				t.Fatalf("source accepted = %t, want %t", accepted, test.want)
			}
		})
	}
}
