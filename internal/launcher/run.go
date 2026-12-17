package launcher

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jacklocke/netrunner/internal/sysproc"
)

var winEnvRe = regexp.MustCompile(`%([A-Za-z0-9_()]+)%`)

// expandPath espande ~, $VAR/${VAR} e (su Windows) %VAR% nel percorso dell'eseguibile,
// così lo YAML resta portabile tra PC diversi.
func expandPath(p, goos string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	if goos == "windows" {
		p = winEnvRe.ReplaceAllStringFunc(p, func(m string) string {
			if v, ok := os.LookupEnv(m[1 : len(m)-1]); ok {
				return v
			}
			return m
		})
	}
	return os.ExpandEnv(p)
}

// extraDirs sono cartelle di installazione tipiche, controllate se l'eseguibile
// non è nel PATH.
func extraDirs(goos string) []string {
	switch goos {
	case "windows":
		pf, pf86, local := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")
		return []string{
			filepath.Join(pf, "PuTTY"), filepath.Join(pf86, "PuTTY"),
			filepath.Join(local, "Programs", "Tabby"), filepath.Join(pf, "Tabby"),
			filepath.Join(pf, "Mobatek", "MobaXterm"), filepath.Join(pf86, "Mobatek", "MobaXterm"),
			filepath.Join(local, "Microsoft", "WindowsApps"),
			filepath.Join(pf, "WinSCP"), filepath.Join(pf86, "WinSCP"), filepath.Join(local, "Programs", "WinSCP"),
			filepath.Join(pf, "FileZilla FTP Client"), filepath.Join(pf86, "FileZilla FTP Client"),
			filepath.Join(pf, "RealVNC", "VNC Viewer"), filepath.Join(pf, "TigerVNC"), filepath.Join(pf, "TigerVNC Viewer"),
			filepath.Join(pf, "uvnc bvba", "UltraVNC"), filepath.Join(pf, "TightVNC"),
		}
	case "darwin":
		return []string{"/opt/homebrew/bin", "/usr/local/bin", "/Applications/Tabby.app/Contents/MacOS"}
	default:
		return []string{"/usr/local/bin", "/usr/bin", "/snap/bin"}
	}
}

// ResolveExe trova l'eseguibile: percorso indicato, PATH o cartelle tipiche.
// Rifiuta i file batch anche quando ci si arriva dal PATH (es. "foo" trovato
// come foo.bat grazie a PATHEXT).
func ResolveExe(exe, goos string) (string, error) {
	p, err := resolveExe(exe, goos)
	if err == nil && isBatchFile(p) {
		return "", errf(CodeInvalid, "%s è un file .bat/.cmd: non è ammesso come launcher (verrebbe eseguito da una shell)", p)
	}
	return p, err
}

func resolveExe(exe, goos string) (string, error) {
	notFound := func() error {
		e := errf(CodeExeNotFound, "Eseguibile non trovato: %s", exe)
		e.Hint = "Installa il programma, aggiungilo al PATH oppure indica il percorso completo in Impostazioni → Launcher (sono ammessi ~ e %VARIABILI%)."
		return e
	}
	if exe == "" {
		return "", notFound()
	}
	p := expandPath(exe, goos)
	if strings.ContainsAny(p, `/\`) {
		if isExecutableFile(p) {
			return p, nil
		}
		return "", notFound()
	}
	if found, err := exec.LookPath(p); err == nil || errors.Is(err, exec.ErrDot) && found != "" {
		if abs, err := filepath.Abs(found); err == nil {
			return abs, nil
		}
		return found, nil
	}
	names := []string{p}
	if goos == "windows" && filepath.Ext(p) == "" {
		names = append(names, p+".exe")
	}
	for _, dir := range extraDirs(goos) {
		for _, n := range names {
			c := filepath.Join(dir, n)
			if isExecutableFile(c) {
				return c, nil
			}
		}
	}
	return "", notFound()
}

func isExecutableFile(p string) bool {
	st, err := os.Stat(p)
	if err != nil {
		// Gli alias di WindowsApps (es. wt.exe) sono reparse point che os.Stat
		// può non riuscire a seguire: basta che la voce esista.
		st, err = os.Lstat(p)
		return err == nil && !st.IsDir()
	}
	return !st.IsDir()
}

// Start avvia il processo senza shell, staccato da NetRunner (nuova console su
// Windows, nuova sessione altrove). Se il processo termina con errore entro
// pochi istanti, lo segnala.
func Start(exePath string, args []string) error {
	cmd := exec.Command(exePath, args...)
	cmd.SysProcAttr = sysproc.Detached()
	if err := cmd.Start(); err != nil {
		return errf(CodeStartFailed, "Impossibile avviare %s: %v", filepath.Base(exePath), err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return errf(CodeStartFailed, "%s è terminato subito: %v", filepath.Base(exePath), err)
		}
		return nil
	case <-time.After(800 * time.Millisecond):
		return nil // ancora in esecuzione: lo lasciamo andare (Wait continua in background)
	}
}

// Launch risolve l'eseguibile e avvia il comando.
func Launch(c *Command, goos string) error {
	exe, err := ResolveExe(c.Exe, goos)
	if err != nil {
		return err
	}
	return Start(exe, c.Args)
}
