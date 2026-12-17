package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVT riporta se stdout è una console e, nella console classica di
// Windows, attiva l'interpretazione delle sequenze ANSI (Windows Terminal le
// supporta già). Se l'output è rediretto su file o pipe restituisce false.
func enableVT() bool {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return false
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true
	}
	return windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
