//go:build (tray || desktop) && windows

package main

import "golang.org/x/sys/windows"

func platformInit() {}

func showError(msg string) {
	text, _ := windows.UTF16PtrFromString(msg)
	title, _ := windows.UTF16PtrFromString("NetRunner")
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}
