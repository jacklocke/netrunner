//go:build desktop || (tray && (windows || linux || (darwin && cgo)))

// Parti comuni alle varianti senza console (tray e desktop): file di log e
// errori fatali mostrati in una finestra di dialogo.

package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
)

// Oltre questa dimensione il log viene spostato in netrunner.log.old.
const maxLogSize = 1 << 20

// openLog apre il file di log in aggiunta, ruotandolo se è troppo grande.
func openLog(path string) (io.Writer, error) {
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogSize {
		_ = os.Rename(path, path+".old")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// logToFile manda i messaggi di log in <dataDir>/netrunner.log.
func logToFile(dataDir string) {
	if f, err := openLog(filepath.Join(dataDir, "netrunner.log")); err == nil {
		log.SetOutput(f)
	}
}

// fail registra un errore fatale e lo mostra in una finestra di dialogo,
// visto che non c'è una console in cui leggerlo.
func fail(err error) {
	log.Printf("ERRORE: %v", err)
	showError("NetRunner non è riuscito ad avviarsi:\n\n" + err.Error())
}
