//go:build darwin && private_mac_apis && !production

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdio.h>
#include <stdlib.h>

// Reuse Wails' opt-in inspector bridge. Modern Wails enables remote
// inspection but skips the developer extras required by its local inspector.
extern void wailsPrivateEnableWebInspector(void *window);
@protocol G0InspectorWindow
@property (nonatomic, retain) WKWebView *webView;
@end

static void prepareInspector(const char *title) {
    for (NSWindow *window in NSApp.windows) {
        if (![window.title isEqualToString:[NSString stringWithUTF8String:title]]) continue;
        wailsPrivateEnableWebInspector((void *)window);
        NSScreen *screen = window.screen;
        NSRect display = screen.frame;
        NSRect usable = screen.visibleFrame;
        NSRect frame = window.frame;
        NSRect content = window.contentView.bounds;
        NSRect webview = ((NSWindow<G0InspectorWindow> *)window).webView.bounds;
        fprintf(stderr, "g0liteLLaMa native metrics display=(%.0f,%.0f,%.0f,%.0f) usable=(%.0f,%.0f,%.0f,%.0f) window=(%.0f,%.0f,%.0f,%.0f) content=(%.0f,%.0f,%.0f,%.0f) webview=(%.0f,%.0f,%.0f,%.0f) scale=%.1f\n",
            display.origin.x, display.origin.y, display.size.width, display.size.height,
            usable.origin.x, usable.origin.y, usable.size.width, usable.size.height,
            frame.origin.x, frame.origin.y, frame.size.width, frame.size.height,
            content.origin.x, content.origin.y, content.size.width, content.size.height,
            webview.origin.x, webview.origin.y, webview.size.width, webview.size.height,
            window.backingScaleFactor);
        return;
    }
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func openDevelopmentInspector(window *application.WebviewWindow) {
	title := C.CString(windowTitle)
	defer C.free(unsafe.Pointer(title))
	application.InvokeSync(func() { C.prepareInspector(title) })
	window.OpenDevTools()
}
