package sshkeys

import (
	"os"
	"syscall"
	"time"
)

// createdAt restituisce la data di creazione del file.
func createdAt(st os.FileInfo) time.Time {
	if d, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return st.ModTime()
}
