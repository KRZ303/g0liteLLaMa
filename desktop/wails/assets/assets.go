// Package assets holds the desktop shell's embedded images.
package assets

import _ "embed"

// TrayIcon is the macOS template tray image copied from the Tauri shell.
//
//go:embed tray-icon.png
var TrayIcon []byte
