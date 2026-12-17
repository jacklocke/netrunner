//go:build !windows && !darwin

package sshkeys

import (
	"os"
	"time"
)

// createdAt restituisce la data di ultima modifica: su Linux la data di
// creazione non è disponibile in modo portabile, e per una chiave privata
// (che non si modifica) le due coincidono quasi sempre.
func createdAt(st os.FileInfo) time.Time { return st.ModTime() }
