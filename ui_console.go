//go:build !desktop && !(tray && (windows || linux || (darwin && cgo)))

// Versione predefinita: console con banner, nessuna dipendenza in più.
// La tray si ottiene compilando con -tags tray (su macOS serve anche cgo),
// la finestra desktop con -tags desktop.

package main

import (
	"fmt"
	"log"
	"runtime"
)

type consoleUI struct{}

func newUI(dataDir string) ui { return consoleUI{} }

func (consoleUI) notice(msg string)                  { fmt.Println(msg) }
func (consoleUI) run(a *app, openBrowser bool) error { return runConsole(a, openBrowser) }

// fail mostra un errore fatale prima di uscire.
func fail(err error) {
	log.Printf("ERRORE: %v", err)
	if runtime.GOOS == "windows" {
		// Lascia leggere il messaggio prima che la console si chiuda.
		fmt.Println("Premi Invio per chiudere.")
		_, _ = fmt.Scanln()
	}
}
