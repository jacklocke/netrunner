package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/jacklocke/netrunner/internal/store"
)

// Segnaposto riconosciuti negli argomenti di un launcher.
//
//	{host}         host del server
//	{port}         porta
//	{user}         utente (vuoto se non impostato)
//	{target}       user@host, oppure solo host se l'utente è vuoto
//	{keyPath}      percorso completo della chiave in ~/.ssh
//	{ppkPath}      percorso della chiave in formato PuTTY (.ppk)
//	{keyArg}       si espande in DUE argomenti: -i <keyPath>   (solo come argomento a sé)
//	{puttyKeyArg}  si espande in DUE argomenti: -i <ppkPath>   (solo come argomento a sé)
//	{path}         percorso web per http/https (es. /ui/); può essere vuoto
//	{baud}         velocità della linea seriale (per la seriale {host} è la porta, es. COM3)
//	{dir}          cartella di lavoro del terminale locale, con ~ e %VARIABILI% espansi
//
// Regole:
//   - un argomento che contiene un segnaposto vuoto viene eliminato del tutto
//     (es. "/u:{user}" senza utente sparisce): al processo non arrivano mai stringhe vuote;
//   - eccezione comoda: "{user}@" senza utente viene tolto, quindi "{user}@{host}" diventa "host";
//   - {path} vuoto non elimina l'argomento: "https://{host}:{port}{path}" resta valido;
//   - i valori del server vengono validati di nuovo prima dell'uso e non possono iniziare con '-'.
var placeholderRe = regexp.MustCompile(`\{([A-Za-z]+)\}`)

var known = map[string]bool{
	"host": true, "port": true, "user": true, "target": true,
	"keyPath": true, "ppkPath": true, "keyArg": true, "puttyKeyArg": true,
	"path": true, "baud": true, "dir": true,
}

// optional sono i segnaposto che, se vuoti, non eliminano l'argomento.
var optional = map[string]bool{"path": true}

// Codici di errore restituiti al frontend.
const (
	CodeInvalid     = "invalid"
	CodeNoLauncher  = "no_launcher"
	CodeWrongOS     = "wrong_os"
	CodeExeNotFound = "exe_not_found"
	CodeKeyNotFound = "key_not_found"
	CodePPKRequired = "ppk_required"
	CodeStartFailed = "start_failed"
)

// Error è un errore con un codice e un suggerimento per l'utente.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"error"`
	Hint    string `json:"hint,omitempty"`
	KeyPath string `json:"keyPath,omitempty"`
	PPKPath string `json:"ppkPath,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func errf(code, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// Context contiene le informazioni dell'ambiente necessarie all'espansione.
type Context struct {
	SSHDir string // cartella delle chiavi (~/.ssh)
	GOOS   string // sistema corrente
	// Lenient non controlla l'esistenza dei file chiave: serve per mostrare
	// o copiare il comando anche se la chiave .ppk non esiste ancora.
	Lenient bool
}

// Command è il risultato dell'espansione di un launcher.
type Command struct {
	Exe  string
	Args []string
}

// isBatchFile riporta se p è un file batch di Windows: CreateProcess lo
// eseguirebbe tramite cmd.exe, cioè attraverso una shell.
func isBatchFile(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".bat" || ext == ".cmd"
}

// CheckTemplate verifica che un launcher usi solo segnaposto validi.
func CheckTemplate(l *store.Launcher) error {
	if isBatchFile(l.Exe) {
		// CreateProcess eseguirebbe i .bat/.cmd tramite cmd.exe: sarebbe una shell.
		return errf(CodeInvalid, "launcher %s: i file .bat/.cmd non sono ammessi (verrebbero eseguiti da una shell)", l.ID)
	}
	for _, a := range l.Args {
		for _, m := range placeholderRe.FindAllStringSubmatch(a, -1) {
			if !known[m[1]] {
				return errf(CodeInvalid, "launcher %s: segnaposto sconosciuto {%s}", l.ID, m[1])
			}
			if (m[1] == "keyArg" || m[1] == "puttyKeyArg") && a != m[0] {
				return errf(CodeInvalid, "launcher %s: {%s} deve essere un argomento a sé", l.ID, m[1])
			}
		}
	}
	return nil
}

// UsesKeyArgs riporta se il launcher passa da sé la chiave al client (con uno
// dei segnaposto della chiave). Se non lo fa, la chiave va caricata in ssh-agent.
func UsesKeyArgs(l *store.Launcher) bool {
	return usesPlaceholder(l, "keyArg", "keyPath", "puttyKeyArg", "ppkPath")
}

func usesPlaceholder(l *store.Launcher, names ...string) bool {
	for _, a := range l.Args {
		for _, n := range names {
			if strings.Contains(a, "{"+n+"}") {
				return true
			}
		}
	}
	return false
}

// Pick sceglie il launcher del server: quello indicato, altrimenti il
// predefinito per il protocollo.
func Pick(c *store.Config, s *store.Server) (*store.Launcher, error) {
	id := s.Launcher
	if id == "" {
		id = c.Settings.DefaultLauncher[s.Protocol]
	}
	if id == "" {
		e := errf(CodeNoLauncher, "Nessun launcher predefinito per %s", strings.ToUpper(s.Protocol))
		e.Hint = "Scegline uno in Impostazioni oppure nella modifica del server."
		return nil, e
	}
	l := c.FindLauncher(id)
	if l == nil {
		e := errf(CodeNoLauncher, "Il launcher %q non esiste", id)
		e.Hint = "Controlla Impostazioni → Launcher."
		return nil, e
	}
	if l.Protocol != s.Protocol {
		return nil, errf(CodeNoLauncher, "Il launcher %q è per %s, non per %s", id, l.Protocol, s.Protocol)
	}
	return l, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func isPPK(name string) bool { return strings.EqualFold(filepath.Ext(name), ".ppk") }

// ppkCandidates restituisce i percorsi in cui cercare la versione .ppk di una chiave.
func ppkCandidates(keyPath string) []string {
	if isPPK(keyPath) {
		return []string{keyPath}
	}
	c := []string{keyPath + ".ppk"}
	if ext := filepath.Ext(keyPath); ext != "" {
		c = append(c, strings.TrimSuffix(keyPath, ext)+".ppk")
	}
	return c
}

// Build espande il launcher per il server indicato.
func Build(l *store.Launcher, s *store.Server, ctx Context) (*Command, error) {
	if err := CheckTemplate(l); err != nil {
		return nil, err
	}
	if l.OS != "" && ctx.GOOS != "" && l.OS != ctx.GOOS {
		e := errf(CodeWrongOS, "Il launcher %q è per %s, non per questo sistema (%s)", l.Name, l.OS, ctx.GOOS)
		e.Hint = "Scegli un altro launcher per il server o cambia il predefinito in Impostazioni."
		return nil, e
	}
	// Seconda validazione: i dati possono arrivare da un file modificato a mano.
	if err := store.ValidateTarget(s); err != nil {
		return nil, errf(CodeInvalid, "Dati del server non validi: %v", err)
	}

	target := s.Host
	if s.User != "" {
		target = s.User + "@" + s.Host
	}
	vals := map[string]string{
		"host": s.Host, "port": "", "user": s.User, "target": target,
		"keyPath": "", "ppkPath": "", "path": s.Path, "baud": "",
	}
	if s.Port > 0 {
		vals["port"] = strconv.Itoa(s.Port)
	}
	if s.Baud > 0 {
		vals["baud"] = strconv.Itoa(s.Baud)
	}
	if s.Protocol == store.ProtoLocal {
		vals["target"] = ""
		if s.Host != "" {
			goos := ctx.GOOS
			if goos == "" {
				goos = runtime.GOOS
			}
			vals["dir"] = expandPath(s.Host, goos)
		}
	}

	if s.Key != "" {
		keyPath := filepath.Join(ctx.SSHDir, s.Key)
		wantsOpenSSH := usesPlaceholder(l, "keyArg", "keyPath")
		wantsPPK := usesPlaceholder(l, "puttyKeyArg", "ppkPath")
		if wantsOpenSSH && !ctx.Lenient && !fileExists(keyPath) {
			e := errf(CodeKeyNotFound, "La chiave %s non esiste", keyPath)
			e.Hint = "Controlla il campo Chiave del server o la cartella ~/.ssh."
			e.KeyPath = keyPath
			return nil, e
		}
		if wantsOpenSSH && isPPK(s.Key) {
			return nil, errf(CodeInvalid, "OpenSSH non può usare la chiave PuTTY %s: indica la chiave in formato OpenSSH", s.Key)
		}
		vals["keyPath"] = keyPath
		if wantsPPK {
			candidates := ppkCandidates(keyPath)
			found := ""
			for _, c := range candidates {
				if fileExists(c) {
					found = c
					break
				}
			}
			if found == "" {
				suggested := candidates[0]
				if !ctx.Lenient {
					e := errf(CodePPKRequired, "PuTTY richiede la chiave in formato .ppk, ma %s non esiste", suggested)
					e.Hint = "Converti la chiave con PuTTYgen (Conversions → Import key, poi Save private key)."
					e.KeyPath, e.PPKPath = keyPath, suggested
					return nil, e
				}
				found = suggested
			}
			vals["ppkPath"] = found
		}
	}

	args := []string{}
	for _, a := range l.Args {
		switch a {
		case "{keyArg}":
			if vals["keyPath"] != "" {
				args = append(args, "-i", vals["keyPath"])
			}
			continue
		case "{puttyKeyArg}":
			if vals["ppkPath"] != "" {
				args = append(args, "-i", vals["ppkPath"])
			}
			continue
		}
		if s.User == "" {
			a = strings.ReplaceAll(a, "{user}@", "")
		}
		empty := false
		out := placeholderRe.ReplaceAllStringFunc(a, func(m string) string {
			name := m[1 : len(m)-1]
			v := vals[name]
			if v == "" && !optional[name] {
				empty = true
			}
			return v
		})
		if empty || out == "" {
			continue
		}
		args = append(args, out)
	}
	return &Command{Exe: l.Exe, Args: args}, nil
}

// SSHVariant è il comando OpenSSH "puro": ssh -p PORT [-i KEY] [user@]host.
func SSHVariant(s *store.Server, ctx Context) (*Command, error) {
	l := &store.Launcher{ID: "ssh", Name: "OpenSSH", Protocol: "ssh", Exe: "ssh",
		Args: []string{"-p", "{port}", "{keyArg}", "{target}"}}
	ctx.GOOS = ""
	ctx.Lenient = true
	return Build(l, s, ctx)
}

// CommandLine formatta il comando per mostrarlo o copiarlo, con le regole di
// quoting del sistema indicato. Serve solo per la visualizzazione: il lancio
// vero passa gli argomenti separati, senza shell.
func CommandLine(exe string, args []string, goos string) string {
	q := quotePosix
	if goos == "windows" {
		q = quoteWindows
	}
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, q(exe))
	for _, a := range args {
		parts = append(parts, q(a))
	}
	return strings.Join(parts, " ")
}

var posixSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./~-]+$`)

func quotePosix(s string) string {
	if s != "" && posixSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// quoteWindows segue le regole di CommandLineToArgvW (come syscall.EscapeArg).
func quoteWindows(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
		default:
			slashes = 0
		}
		b.WriteByte(c)
	}
	b.WriteString(strings.Repeat(`\`, slashes))
	b.WriteByte('"')
	return b.String()
}
