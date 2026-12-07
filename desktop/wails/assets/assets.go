// Package assets holds the desktop shell's embedded images.
package assets

import _ "embed"

//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in windows-icon.json --out ../appicon --arch amd64,arm64

// AppIcon is the application and window icon.
//
//go:embed icon.png
var AppIcon []byte

// TrayIcon is the macOS template icon.
//
//go:embed tray-icon.png
var TrayIcon []byte

// WindowsTrayIcon is the Windows notification area icon.
//
//go:embed 32x32.png
var WindowsTrayIcon []byte
