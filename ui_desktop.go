//go:build desktop

// Variante con finestra desktop (go build -tags desktop): cartelle e server
// sono pulsanti circolari in un'interfaccia HUD (vedi internal/desktop).
// L'interfaccia web resta attiva sulla stessa porta per modificare i server,
// le impostazioni e le chiavi: la finestra la apre nel browser quando serve.
// Chiudendo la finestra si chiude l'app; i messaggi vanno in
// ~/.netrunner/netrunner.log.

package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/jacklocke/netrunner/internal/desktop"
	"github.com/jacklocke/netrunner/internal/launcher"
)

//go:embed assets/netrunner.png
var windowIcon []byte

type desktopUI struct{}

func newUI(dataDir string) ui {
	platformInit()
	logToFile(dataDir)
	return desktopUI{}
}

func (desktopUI) notice(msg string) {
	log.Print(msg)
	fmt.Fprintln(os.Stderr, msg)
}

// run apre la finestra; l'apertura automatica del browser non serve: lo si
// apre dalla finestra (Modifica, Impostazioni, Chiavi).
func (desktopUI) run(a *app, _ bool) error {
	log.Printf("NetRunner (desktop) in ascolto su http://127.0.0.1:%d, file dati %s", a.port, a.dataFile)
	errc := make(chan error, 1)
	go func() { errc <- a.serve() }()

	err := desktop.Run(desktop.Options{
		Store:   a.store,
		Pinger:  a.pinger,
		Ctx:     a.ctx,
		BaseURL: fmt.Sprintf("http://127.0.0.1:%d", a.port),
		Token:   a.token,
		Icon:    windowIcon,
		// Preferenze della finestra (audio) accanto a servers.yaml.
		PrefsPath: filepath.Join(filepath.Dir(a.dataFile), "desktop.json"),
		OpenWeb: func(fragment string) error {
			u := a.url
			if fragment != "" {
				u += "#" + fragment
			}
			return launcher.OpenURL(u)
		},
	})
	a.stop()
	if serr := <-errc; err == nil {
		err = serr
	}
	return err
}
