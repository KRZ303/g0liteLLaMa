package main

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

const (
	dwmWindowCornerPreference w32.DWMWINDOWATTRIBUTE = 33
	dwmWindowBorderColor      w32.DWMWINDOWATTRIBUTE = 34
	dwmCornerDefault          uint32                 = 0
	dwmCornerSquare           uint32                 = 1
	dwmColorDefault           uint32                 = 0xffffffff
	dwmColorNone              uint32                 = 0xfffffffe
)

func setNativeWindowBorder(window *application.WebviewWindow, frameless bool) {
	hwnd := uintptr(window.NativeWindow())
	if hwnd == 0 {
		return
	}
	border, corners := dwmColorDefault, dwmCornerDefault
	if frameless {
		border, corners = dwmColorNone, dwmCornerSquare
	}
	// Windows 11 can draw an additional border over the frameless client
	// area. Windows 10 ignores these attributes and uses Wails' frame trim.
	w32.DwmSetWindowAttribute(hwnd, dwmWindowBorderColor, unsafe.Pointer(&border), unsafe.Sizeof(border))
	w32.DwmSetWindowAttribute(hwnd, dwmWindowCornerPreference, unsafe.Pointer(&corners), unsafe.Sizeof(corners))
}
