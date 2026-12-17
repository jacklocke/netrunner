package launcher

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Un exe senza estensione che nel PATH corrisponde a un .bat (grazie a
// PATHEXT) va rifiutato: verrebbe eseguito da cmd.exe.
func TestResolveExeRejectsBatchFromPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PATHEXT esiste solo su Windows")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nrtestlauncher.bat"), []byte("@echo off\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	if p, err := ResolveExe("nrtestlauncher", "windows"); err == nil {
		t.Fatalf("atteso errore, risolto in %s", p)
	}
	if _, err := ResolveExe(filepath.Join(dir, "nrtestlauncher.bat"), "windows"); err == nil {
		t.Fatal("atteso errore per il percorso .bat esplicito")
	}
}
