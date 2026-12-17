//go:build tray && !desktop && windows

package main

import (
	_ "embed"
)

// Su Windows la tray vuole un .ico: quello con tutte le dimensioni.
//
//go:embed assets/netrunner.ico
var trayIcon []byte

// Click sinistro: apre l'interfaccia. Click destro: menu.
const leftClickOpens = true

func trayAvailable() bool { return true }
