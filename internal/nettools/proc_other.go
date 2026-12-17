//go:build !windows

package nettools

import (
	"errors"
	"syscall"
)

// isRefused riporta se la connessione è stata rifiutata (porta chiusa).
func isRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }

// decodeOutput: sugli altri sistemi l'output è già UTF-8.
func decodeOutput(b []byte) string { return string(b) }
