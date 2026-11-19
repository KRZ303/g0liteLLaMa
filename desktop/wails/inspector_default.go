//go:build windows || (darwin && (!private_mac_apis || production))

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func openDevelopmentInspector(window *application.WebviewWindow) {
	window.OpenDevTools()
}
