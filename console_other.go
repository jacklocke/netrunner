//go:build !windows

package main

import "os"

// enableVT riporta se stdout è un terminale (i terminali Unix interpretano
// già le sequenze ANSI). Se l'output è rediretto su file o pipe restituisce false.
func enableVT() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
