//go:build !windows

package launcher

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// RevealFile apre il file manager sulla cartella del file (su macOS con il
// file selezionato).
func RevealFile(path string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", "-R", path)
	} else {
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	return startDetached(cmd)
}
