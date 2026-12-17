// Package sysproc raccoglie gli attributi di processo che dipendono dal
// sistema: avvio staccato per i client e finestra nascosta per gli strumenti.
package sysproc

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// Detached dà ai client da console (es. ssh.exe) una finestra propria: così
// non condividono la console di NetRunner e sopravvivono alla sua chiusura.
func Detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE | windows.CREATE_NEW_PROCESS_GROUP}
}

// Hidden evita che gli strumenti a riga di comando (tracert, clip.exe…)
// aprano o facciano lampeggiare una finestra, anche nella build senza console.
func Hidden() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
