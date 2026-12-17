//go:build !windows

package sshagent

import (
	"errors"
	"io"
	"net"
	"os"
	"time"
)

// EnableFlag esiste per uniformità con Windows: altrove non è usato.
const EnableFlag = "enable-ssh-agent"

// ErrCancelled: non usato fuori da Windows.
var ErrCancelled = errors.New("richiesta annullata")

func dial() (io.ReadWriteCloser, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, ErrNotRunning
	}
	return net.DialTimeout("unix", sock, 2*time.Second)
}

func serviceStatus(st *Status) {
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		st.Hint = "SSH_AUTH_SOCK non è impostata: avvia ssh-agent nella sessione da cui lanci NetRunner."
	}
}

// RequestEnable non è disponibile: l'agent si gestisce dalla sessione utente.
func RequestEnable(time.Duration) error { return ErrNotSupported }

// EnableService non è disponibile fuori da Windows.
func EnableService() error { return ErrNotSupported }
