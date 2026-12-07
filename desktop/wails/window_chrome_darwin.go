//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

@protocol G0ChromeWindow
- (WKWebView *)webView;
@end

static void syncDesktopFrame(void *handle, bool frameless) {
	NSWindow *window = (NSWindow *)handle;
	if (frameless) [window setHasShadow:NO];
	if (![window respondsToSelector:@selector(webView)]) return;
	NSView *content = [window contentView];
	WKWebView *webView = [(id<G0ChromeWindow>)window webView];
	if ([webView superview] == content) {
		[webView setFrame:[content bounds]];
	}
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

func setNativeWindowBorder(window *application.WebviewWindow, frameless bool) {
	if handle := window.NativeWindow(); handle != nil {
		// Wails creates its content one point smaller than its WKWebView.
		// Match the frames so the app's right and bottom strokes fit.
		C.syncDesktopFrame(handle, C.bool(frameless))
	}
}
