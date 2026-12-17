package launcher

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

// RevealFile apre Esplora file sulla cartella del file, con il file selezionato.
// Explorer non segue le regole di quoting standard per "/select,": la riga di
// comando è composta a mano, ma senza shell e con un percorso già controllato.
func RevealFile(path string) error {
	if strings.ContainsAny(path, "\"\r\n") {
		return errors.New("percorso non valido")
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	// explorer.exe termina subito (spesso con codice 1 anche se ha funzionato).
	return startDetached(cmd)
}
