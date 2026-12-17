//go:build tray && !desktop && darwin && cgo

package main

import (
	_ "embed"
)

//go:embed assets/tray.png
var trayIcon []byte

// Su macOS il click sull'icona apre il menu, come per le altre app della
// barra dei menu.
const leftClickOpens = false

func trayAvailable() bool { return true }
