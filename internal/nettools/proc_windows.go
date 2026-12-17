package nettools

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isRefused riporta se la connessione è stata rifiutata (porta chiusa).
func isRefused(err error) bool {
	return errors.Is(err, windows.WSAECONNREFUSED)
}

// decodeOutput converte l'output dei programmi di console, scritto nella
// codepage OEM (es. 850 in italiano), in UTF-8.
func decodeOutput(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	const cpOEM = 1 // CP_OEMCP
	n, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n == 0 {
		return string(b)
	}
	w := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), &w[0], n); err != nil {
		return string(b)
	}
	return windows.UTF16ToString(w)
}
