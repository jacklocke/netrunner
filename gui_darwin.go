//go:build (tray || desktop) && darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// platformInit completa il PATH: un'app avviata dal Finder riceve solo
// /usr/bin:/bin:/usr/sbin:/sbin, e i client installati con Homebrew
// (es. xfreerdp) non verrebbero trovati.
func platformInit() {
	path := filepath.SplitList(os.Getenv("PATH"))
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if !slices.Contains(path, dir) {
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				path = append(path, dir)
			}
		}
	}
	_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
}

// showError usa una finestra di AppleScript. Il messaggio passa come
// argomento (argv), mai dentro il codice dello script.
func showError(msg string) {
	_ = exec.Command("osascript",
		"-e", "on run argv",
		"-e", `display alert "NetRunner" message (item 1 of argv) as critical`,
		"-e", "end run",
		msg).Run()
}
