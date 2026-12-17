//go:build tray && !desktop && (windows || linux || (darwin && cgo))

// Versione con icona nella tray (go build -tags tray): niente console,
// i messaggi vanno in ~/.netrunner/netrunner.log e l'app si chiude dal menu
// dell'icona. Se l'area di notifica non c'è (Linux senza ambiente grafico o
// senza supporto StatusNotifier) si comporta come la versione con console.
//
// I file tray_<os>.go forniscono: trayIcon, leftClickOpens, trayAvailable,
// platformInit e showError.

package main

import (
	"fmt"
	"log"

	"fyne.io/systray"

	"github.com/jacklocke/netrunner/internal/launcher"
)

type trayUI struct{ fallback bool }

func newUI(dataDir string) ui {
	platformInit()
	if !trayAvailable() {
		log.Print("area di notifica non disponibile: uso la console")
		return trayUI{fallback: true}
	}
	logToFile(dataDir)
	return trayUI{}
}

func (t trayUI) notice(msg string) {
	if t.fallback {
		fmt.Println(msg)
		return
	}
	log.Print(msg)
}

func (t trayUI) run(a *app, openBrowser bool) error {
	if t.fallback {
		return runConsole(a, openBrowser)
	}
	log.Printf("NetRunner in ascolto su http://127.0.0.1:%d, file dati %s", a.port, a.dataFile)

	open := func() {
		if err := launcher.OpenURL(a.url); err != nil {
			log.Printf("avviso: impossibile aprire il browser: %v", err)
		}
	}

	// Il server parte prima della tray: se systray.Run tornasse subito per
	// un errore, errc riceve comunque un valore dopo a.stop().
	errc := make(chan error, 1)
	go func() {
		errc <- a.serve()
		systray.Quit() // chiusura da /api/shutdown, segnale o errore del server
	}()

	// systray.Run deve girare sul thread principale (lo blocca il pacchetto
	// nel suo init) e torna dopo systray.Quit.
	systray.Run(func() {
		systray.SetIcon(trayIcon)
		systray.SetTooltip("NetRunner")
		mOpen := systray.AddMenuItem("Apri NetRunner", "Apre l'interfaccia nel browser")
		mReveal := systray.AddMenuItem("Mostra file dati", a.dataFile)
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Esci", "Chiude NetRunner")
		if leftClickOpens {
			systray.SetOnTapped(open)
		}
		go func() {
			for {
				select {
				case <-mOpen.ClickedCh:
					open()
				case <-mReveal.ClickedCh:
					if err := launcher.RevealFile(a.dataFile); err != nil {
						log.Printf("avviso: impossibile mostrare il file dati: %v", err)
					}
				case <-mQuit.ClickedCh:
					a.stop()
				case <-a.ctx.Done():
					return
				}
			}
		}()
		if openBrowser {
			open()
		}
	}, nil)

	a.stop()
	return <-errc
}
