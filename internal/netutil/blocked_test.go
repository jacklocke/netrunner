package netutil

import (
	"errors"
	"fmt"
	"syscall"
	"testing"
)

func TestIsLocallyBlocked(t *testing.T) {
	blocked := []error{
		fmt.Errorf("dial tcp 1.2.3.4:22: connect: %w", syscall.Errno(10013)),
		errors.New("dial tcp 1.2.3.4:22: connectex: Tentativo di accesso al socket con modalità non consentite dalle rispettive autorizzazioni di accesso."),
		errors.New("An attempt was made to access a socket in a way forbidden by its access permissions."),
	}
	for _, err := range blocked {
		if !IsLocallyBlocked(err) {
			t.Errorf("non riconosciuto: %v", err)
		}
	}
	for _, err := range []error{nil, errors.New("i/o timeout"), errors.New("connection refused"), errors.New("nessuna risposta")} {
		if IsLocallyBlocked(err) {
			t.Errorf("falso positivo: %v", err)
		}
	}
}
