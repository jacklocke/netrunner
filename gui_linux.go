//go:build (tray || desktop) && linux

package main

import (
	"os"
	"os/exec"
)

func platformInit() {}

// showError usa zenity o kdialog se ci sono, altrimenti una notifica.
// Il messaggio è sempre un argomento separato, senza shell.
func showError(msg string) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return
	}
	for _, c := range [][]string{
		{"zenity", "--error", "--no-markup", "--title=NetRunner", "--text", msg},
		{"kdialog", "--title", "NetRunner", "--error", msg},
		{"notify-send", "--urgency=critical", "--", "NetRunner", msg},
	} {
		if p, err := exec.LookPath(c[0]); err == nil {
			_ = exec.Command(p, c[1:]...).Run()
			return
		}
	}
}
