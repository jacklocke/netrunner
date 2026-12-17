// Package netutil contiene piccoli aiuti comuni per errori e tempi di rete.
package netutil

import (
	"errors"
	"strings"
	"syscall"
)

// wsaeacces è l'errore Windows 10013: "Tentativo di accesso al socket con
// modalità non consentite". Capita quando un firewall locale basato su WFP
// (es. simplewall) blocca il programma.
const wsaeacces = syscall.Errno(10013)

// BlockedMessage è il testo mostrato quando la connessione è bloccata sul PC.
const BlockedMessage = "bloccato da un firewall locale: consenti netrunner.exe (e il client SSH) nel firewall, es. simplewall"

// IsLocallyBlocked riporta se l'errore indica che il sistema operativo ha
// rifiutato la connessione in uscita (firewall locale), non il server remoto.
func IsLocallyBlocked(err error) bool {
	if err == nil {
		return false
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && (errno == wsaeacces || errno == syscall.EACCES || errno == syscall.EPERM) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "10013") ||
		strings.Contains(msg, "forbidden by its access permissions") ||
		strings.Contains(msg, "modalità non consentite") ||
		strings.Contains(msg, "operation not permitted")
}
