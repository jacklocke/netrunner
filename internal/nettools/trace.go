package nettools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jacklocke/netrunner/internal/sysproc"
)

// toolDirs sono le cartelle di sistema in cui cercare mtr, traceroute e
// tracepath. Non si usa il PATH: una sua cartella scrivibile dall'utente
// potrebbe contenere un programma con lo stesso nome.
var toolDirs = []string{"/usr/bin", "/usr/sbin", "/bin", "/sbin", "/usr/local/bin", "/usr/local/sbin", "/opt/homebrew/bin", "/opt/homebrew/sbin"}

func findTool(name string) (string, error) {
	for _, d := range toolDirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}

// systemTool restituisce il percorso completo di un programma di Windows in
// System32 (non cercato nel PATH, per lo stesso motivo di toolDirs).
func systemTool(name string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", name)
}

// traceCommand sceglie lo strumento di sistema per il percorso verso host:
// mtr se c'è (Linux, macOS), altrimenti tracert (Windows) o traceroute /
// tracepath. host deve essere già validato (non può iniziare con '-').
func traceCommand(host string, resolveNames bool, goos string) (string, []string, error) {
	if goos == "windows" {
		args := []string{"-w", "1000", "-h", "30"}
		if !resolveNames {
			args = append([]string{"-d"}, args...)
		}
		return systemTool("tracert.exe"), append(args, host), nil
	}
	if p, err := findTool("mtr"); err == nil {
		args := []string{"--report", "--report-wide", "--report-cycles", "5"}
		if !resolveNames {
			args = append(args, "--no-dns")
		}
		return p, append(args, host), nil
	}
	if p, err := findTool("traceroute"); err == nil {
		args := []string{"-w", "2", "-q", "1", "-m", "30"}
		if !resolveNames {
			args = append([]string{"-n"}, args...)
		}
		return p, append(args, host), nil
	}
	if p, err := findTool("tracepath"); err == nil {
		args := []string{}
		if !resolveNames {
			args = append(args, "-n")
		}
		return p, append(args, host), nil
	}
	return "", nil, errors.New("nessuno strumento disponibile: installa mtr o traceroute")
}

// Trace esegue lo strumento di sistema (senza shell) e passa a line ogni riga
// dell'output, man mano che arriva. Si ferma quando ctx viene annullato.
func Trace(ctx context.Context, host string, resolveNames bool, line func(string)) error {
	exe, args, err := traceCommand(host, resolveNames, runtime.GOOS)
	if err != nil {
		return err
	}
	return runLines(ctx, exe, args, line, nil)
}

// maxLine è la lunghezza massima di una riga di output (gli script di nmap
// possono produrne di molto lunghe).
const maxLine = 1 << 20

// runLines esegue exe (senza shell), passa a line la riga di comando e poi
// ogni riga dell'output man mano che arriva, e si ferma quando ctx viene
// annullato. Un'uscita con errore non è un errore (tracert, traceroute e nmap
// escono con un codice diverso da zero anche quando la destinazione non
// risponde); seen, se c'è, vede ogni riga e può restituire un errore da
// riportare alla fine.
func runLines(ctx context.Context, exe string, args []string, line func(string), seen func(string) error) error {
	line("$ " + strings.Join(append([]string{exe}, args...), " "))
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(runCtx, exe, args...)
	cmd.SysProcAttr = sysproc.Hidden()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	var found error
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, maxLine)
	for sc.Scan() {
		if l := strings.TrimRight(decodeOutput(sc.Bytes()), " \r"); l != "" {
			line(l)
			if seen != nil && found == nil {
				found = seen(l)
			}
		}
	}
	readErr := sc.Err()
	if readErr != nil {
		stop() // nessuno legge più l'output: il processo resterebbe bloccato
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return errors.New("interrotto")
	}
	if readErr != nil {
		return fmt.Errorf("output incompleto, lettura interrotta: %w", readErr)
	}
	if found != nil {
		return found
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil
	}
	return err
}
