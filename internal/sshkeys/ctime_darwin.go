package sshkeys

import (
	"os"
	"syscall"
	"time"
)

// createdAt restituisce la data di creazione (birth time) del file.
func createdAt(st os.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Birthtimespec.Unix())
	}
	return st.ModTime()
}
