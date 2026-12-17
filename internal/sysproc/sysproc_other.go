//go:build !windows

// Package sysproc raccoglie gli attributi di processo che dipendono dal
// sistema: avvio staccato per i client e finestra nascosta per gli strumenti.
package sysproc

import "syscall"

// Detached avvia il client in una nuova sessione, staccato da NetRunner.
func Detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

// Hidden non serve fuori da Windows: nessun attributo.
func Hidden() *syscall.SysProcAttr { return nil }
