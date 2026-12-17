//go:build tray && !desktop && linux

package main

import (
	_ "embed"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
)

//go:embed assets/tray.png
var trayIcon []byte

// Click sinistro (Activate): apre l'interfaccia. Click destro: menu.
const leftClickOpens = true

// trayAvailable verifica che ci sia una sessione grafica con un'area di
// notifica StatusNotifier (KDE, XFCE, Cinnamon, MATE, Ubuntu; su GNOME
// serve l'estensione AppIndicator). Senza, l'icona sarebbe invisibile e non
// ci sarebbe modo di chiudere NetRunner. All'accesso il pannello potrebbe
// non essere ancora pronto: aspetta qualche secondo.
func trayAvailable() bool {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	for i := 0; i < 10; i++ {
		var has bool
		if conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has) == nil && has {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}
