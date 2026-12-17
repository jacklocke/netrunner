package launcher

import (
	"os/exec"
	"runtime"

	"github.com/jacklocke/netrunner/internal/store"
)

// startDetached avvia cmd senza aspettarne la fine; la Wait in background
// raccoglie il processo quando termina. Per i programmi che passano subito la
// mano ad altri (browser, file manager), il cui codice di uscita non conta.
func startDetached(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// urlOpener restituisce il programma che apre un URL con il gestore
// predefinito del sistema, e gli argomenti che precedono l'URL.
func urlOpener(goos string) (exe string, args []string) {
	switch goos {
	case "windows":
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler"}
	case "darwin":
		return "open", nil
	default:
		return "xdg-open", nil
	}
}

// OpenURL apre l'URL nel browser (o nel programma) predefinito, senza shell.
func OpenURL(url string) error {
	exe, args := urlOpener(runtime.GOOS)
	return startDetached(exec.Command(exe, append(args, url)...))
}

// browserLauncher è il launcher predefinito per http/https: lo stesso
// gestore di OpenURL, con l'URL costruito dal template.
func browserLauncher(protocol, goos string) store.Launcher {
	exe, args := urlOpener(goos)
	return store.Launcher{ID: "browser-" + protocol, Name: "Browser predefinito", Protocol: protocol, OS: goos,
		Exe: exe, Args: append(args, protocol+"://{host}:{port}{path}")}
}
