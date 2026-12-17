package launcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
)

// FindPuttygen cerca puttygen nel PATH o nelle cartelle tipiche.
func FindPuttygen(goos string) (string, bool) {
	p, err := ResolveExe("puttygen", goos)
	return p, err == nil
}

// ConvertResult descrive l'esito della conversione in .ppk.
type ConvertResult struct {
	PPKPath string `json:"ppkPath"`
	// Interactive è true quando è stata aperta la finestra di PuTTYgen
	// (Windows): l'utente deve salvare il file a mano.
	Interactive bool   `json:"interactive"`
	Message     string `json:"message"`
}

// ConvertToPPK crea la versione .ppk della chiave in un NUOVO file, senza
// toccare l'originale e senza mai sovrascrivere file esistenti.
//
// Su Linux/macOS usa "puttygen <chiave> -O private -o <file.ppk>".
// Il PuTTYgen per Windows non converte da riga di comando (solo dal menu
// Conversions): in quel caso lo apriamo con la chiave già caricata.
func ConvertToPPK(keyPath, goos string) (*ConvertResult, error) {
	puttygen, ok := FindPuttygen(goos)
	if !ok {
		e := errf(CodeExeNotFound, "PuTTYgen non trovato")
		e.Hint = "Installa PuTTY (include PuTTYgen) e riprova, oppure converti la chiave a mano."
		return nil, e
	}
	if !fileExists(keyPath) {
		return nil, errf(CodeKeyNotFound, "La chiave %s non esiste", keyPath)
	}
	ppk := ppkCandidates(keyPath)[0]
	if _, err := os.Stat(ppk); !errors.Is(err, fs.ErrNotExist) {
		return nil, errf(CodeInvalid, "Il file %s esiste già: non lo sovrascrivo", ppk)
	}

	if goos == "windows" {
		if err := Start(puttygen, []string{keyPath}); err != nil {
			return nil, err
		}
		return &ConvertResult{PPKPath: ppk, Interactive: true,
			Message: "Si è aperto PuTTYgen con la chiave caricata: premi \"Save private key\" e salvala come " + ppk}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, puttygen, keyPath, "-O", "private", "-o", ppk)
	cmd.Stdin = nil // niente prompt: una chiave con passphrase fa fallire la conversione
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		_ = os.Remove(ppk)
		msg := strings.TrimSpace(out.String())
		e := errf(CodeStartFailed, "Conversione non riuscita: %v %s", err, msg)
		e.Hint = "Se la chiave ha una passphrase, convertila a mano con PuTTYgen."
		return nil, e
	}
	_ = os.Chmod(ppk, 0o600)
	return &ConvertResult{PPKPath: ppk, Message: fmt.Sprintf("Creato %s", ppk)}, nil
}
