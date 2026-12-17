package store

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// FieldError è un errore di validazione legato a un campo.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError raccoglie uno o più errori di campo.
type ValidationError struct {
	Fields []FieldError `json:"fields"`
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + ": " + f.Message
	}
	return "dati non validi: " + strings.Join(parts, "; ")
}

// FieldErr crea un ValidationError con un solo campo.
func FieldErr(field, msg string) *ValidationError {
	return &ValidationError{Fields: []FieldError{{Field: field, Message: msg}}}
}

func (e *ValidationError) add(field, msg string) {
	e.Fields = append(e.Fields, FieldError{Field: field, Message: msg})
}

func (e *ValidationError) addErr(field string, err error) {
	if err != nil {
		e.add(field, err.Error())
	}
}

// merge aggiunge i campi di err, se è un ValidationError, con prefix davanti al nome.
func (e *ValidationError) merge(prefix string, err error) {
	var ve *ValidationError
	if errors.As(err, &ve) {
		for _, f := range ve.Fields {
			e.add(prefix+f.Field, f.Message)
		}
	}
}

func (e *ValidationError) orNil() error {
	if len(e.Fields) == 0 {
		return nil
	}
	return e
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

// badRune restituisce il primo carattere di s non accettato da ok.
func badRune(s string, ok func(rune) bool) (rune, bool) {
	for _, r := range s {
		if !ok(r) {
			return r, true
		}
	}
	return 0, false
}

func isASCIIAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// ValidateHost accetta un indirizzo IPv4/IPv6 o un hostname valido.
func ValidateHost(h string) error {
	if h == "" {
		return errors.New("host obbligatorio")
	}
	if strings.HasPrefix(h, "-") {
		return errors.New("l'host non può iniziare con '-'")
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return nil
	}
	// IPv6 tra parentesi quadre non è ammesso: il launcher aggiunge la porta a parte.
	if len(h) > 253 {
		return errors.New("host troppo lungo")
	}
	name := strings.TrimSuffix(h, ".")
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			return errors.New("hostname non valido")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return errors.New("hostname non valido: un'etichetta non può iniziare o finire con '-'")
		}
		if r, bad := badRune(label, func(r rune) bool { return isASCIIAlnum(r) || r == '-' || r == '_' }); bad {
			return fmt.Errorf("hostname non valido: carattere %q non ammesso", r)
		}
	}
	return nil
}

// ValidatePort accetta porte 1–65535.
func ValidatePort(p int) error {
	if p < 1 || p > 65535 {
		return errors.New("la porta deve essere tra 1 e 65535")
	}
	return nil
}

// validateUser accetta un nome utente senza spazi, caratteri di controllo,
// '@' o '-' iniziale. L'utente vuoto è ammesso (si usa quello di default del client).
func validateUser(u string) error {
	if u == "" {
		return nil
	}
	if strings.HasPrefix(u, "-") {
		return errors.New("l'utente non può iniziare con '-'")
	}
	if hasControl(u) || strings.ContainsFunc(u, unicode.IsSpace) {
		return errors.New("l'utente non può contenere spazi o caratteri di controllo")
	}
	if strings.ContainsAny(u, "@:/\"'`;&|<>") {
		return errors.New("l'utente contiene caratteri non ammessi")
	}
	if len(u) > 128 {
		return errors.New("utente troppo lungo")
	}
	return nil
}

// ValidateKeyName accetta un nome file (senza percorso) dentro ~/.ssh.
func ValidateKeyName(k string) error {
	if k == "" {
		return nil
	}
	if strings.HasPrefix(k, "-") || strings.HasPrefix(k, ".") {
		return errors.New("nome chiave non valido")
	}
	if strings.ContainsAny(k, `/\:`) || hasControl(k) {
		return errors.New("indica solo il nome del file dentro ~/.ssh, senza percorso")
	}
	// Set ristretto: alcuni client (es. wt.exe) interpretano caratteri come ';'.
	if _, bad := badRune(k, func(r rune) bool { return isASCIIAlnum(r) || strings.ContainsRune("._+@-", r) }); bad {
		return errors.New("il nome della chiave può contenere solo lettere, cifre e . _ + @ -")
	}
	return nil
}

// RequireKeyName è ValidateKeyName per quando la chiave è obbligatoria.
func RequireKeyName(k string) error {
	if k == "" {
		return errors.New("indica una chiave")
	}
	return ValidateKeyName(k)
}

// validateProtocol accetta uno dei protocolli di Protocols.
func validateProtocol(p string) error {
	if _, ok := defaultPorts[p]; !ok {
		return fmt.Errorf("protocollo non supportato (usa %s)", strings.Join(Protocols, ", "))
	}
	return nil
}

var (
	winSerialRe  = regexp.MustCompile(`^(?i:COM)[1-9][0-9]{0,2}$`)
	unixSerialRe = regexp.MustCompile(`^/dev/[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// validateSerialLine accetta il nome di una porta seriale: COM1–COM999 su
// Windows, /dev/<nome> (es. /dev/ttyUSB0, /dev/tty.usbserial-1410) altrove.
func validateSerialLine(l string) error {
	if l == "" {
		return errors.New("porta seriale obbligatoria (es. COM3 o /dev/ttyUSB0)")
	}
	if !winSerialRe.MatchString(l) && !unixSerialRe.MatchString(l) {
		return errors.New("porta seriale non valida: usa COM3 su Windows o /dev/ttyUSB0 su Linux e macOS")
	}
	return nil
}

var localDirStart = regexp.MustCompile(`^([A-Za-z]:[\\/]|\\\\|/|~|%|\$)`)

// validateLocalDir controlla la cartella di lavoro del terminale locale:
// vuota (cartella predefinita del terminale) oppure un percorso assoluto
// (C:\..., \\server\share, /...) o che parte da ~, %VARIABILE% o $VARIABILE.
// Niente ';' (Windows Terminal lo usa per separare i comandi), virgolette,
// caratteri jolly o di controllo.
func validateLocalDir(d string) error {
	if d == "" {
		return nil
	}
	if len(d) > 1024 {
		return errors.New("percorso troppo lungo")
	}
	if !localDirStart.MatchString(d) {
		return errors.New("indica un percorso completo, es. C:\\Users\\nome, /home/nome oppure ~")
	}
	if hasControl(d) || strings.ContainsAny(d, "\";|<>*?`") {
		return errors.New("la cartella non può contenere ; \" | < > * ? o caratteri di controllo")
	}
	return nil
}

// validateBaud accetta le velocità seriali tra 50 e 4.000.000 baud.
func validateBaud(b int) error {
	if b < 50 || b > 4_000_000 {
		return errors.New("velocità non valida: indica i baud, es. 9600 o 115200")
	}
	return nil
}

// validatePath controlla il percorso web (http/https): vuoto oppure "/…",
// senza spazi, virgolette o caratteri di controllo.
func validatePath(p string) error {
	if p == "" {
		return nil
	}
	if !strings.HasPrefix(p, "/") {
		return errors.New("il percorso deve iniziare con '/' (es. /ui/)")
	}
	if len(p) > 1024 {
		return errors.New("percorso troppo lungo")
	}
	if hasControl(p) || strings.ContainsFunc(p, unicode.IsSpace) || strings.ContainsAny(p, "\"<>\\`") {
		return errors.New("il percorso non può contenere spazi, virgolette, < > \\ o caratteri di controllo")
	}
	return nil
}

// ValidateTarget controlla i campi usati per collegarsi (host o linea
// seriale, porta, velocità, percorso, utente, chiave), in base al protocollo.
// La usano la validazione del server e, di nuovo, il launcher prima del lancio.
func ValidateTarget(s *Server) error {
	ve := &ValidationError{}
	ve.addErr("protocol", validateProtocol(s.Protocol))
	switch s.Protocol {
	case ProtoSerial:
		ve.addErr("host", validateSerialLine(s.Host))
		ve.addErr("baud", validateBaud(s.Baud))
	case ProtoLocal:
		ve.addErr("host", validateLocalDir(s.Host))
	default:
		ve.addErr("host", ValidateHost(s.Host))
		ve.addErr("port", ValidatePort(s.Port))
	}
	if IsWeb(s.Protocol) {
		ve.addErr("path", validatePath(s.Path))
	} else if s.Path != "" {
		ve.add("path", "il percorso si usa solo con http e https")
	}
	ve.addErr("user", validateUser(s.User))
	ve.addErr("key", ValidateKeyName(s.Key))
	return ve.orNil()
}

var linkScheme = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)

// Schemi mai consentiti nei link alle note:
//   - quelli che il browser eseguirebbe nella pagina o che aprono file locali;
//   - protocolli di Windows usati in attacchi reali per avviare programmi o
//     scaricare file da un link (es. ms-msdt "Follina", search-ms,
//     ms-officecmd, ms-appinstaller). Contano soprattutto se si importa un
//     servers.yaml scritto da altri.
var blockedSchemes = map[string]bool{
	"javascript": true, "vbscript": true, "data": true, "file": true, "blob": true, "about": true,
	"ms-msdt": true, "search-ms": true, "search": true, "ms-officecmd": true, "ms-appinstaller": true,
	"ms-cxh": true, "ms-cxh-full": true, "hcp": true, "its": true, "ms-its": true, "mk": true, "mhtml": true,
}

// BlockedSchemes restituisce gli schemi vietati nei link (l'interfaccia li usa
// come seconda difesa, senza tenerne una copia propria).
func BlockedSchemes() []string {
	return slices.Sorted(maps.Keys(blockedSchemes))
}

// validateLink controlla il link alle note: un URL con schema (http, https o
// quello di un'app come obsidian:, onenote:, notion:…), senza caratteri di controllo.
func validateLink(l string) error {
	if l == "" {
		return nil
	}
	if len(l) > 2048 {
		return errors.New("link troppo lungo")
	}
	if hasControl(l) {
		return errors.New("il link non può contenere caratteri di controllo")
	}
	m := linkScheme.FindStringSubmatch(l)
	if m == nil {
		return errors.New("indica un link completo, es. https://wiki/... oppure obsidian://open?...")
	}
	scheme := strings.ToLower(m[1])
	if blockedSchemes[scheme] {
		return fmt.Errorf("schema %q non consentito", scheme)
	}
	if (scheme == "http" || scheme == "https") && !strings.HasPrefix(l[len(scheme)+1:], "//") {
		return errors.New("link web non valido")
	}
	return nil
}

// ParseMAC interpreta un MAC Ethernet a 6 byte (aa:bb:cc:dd:ee:ff, aa-bb-…, aabb.ccdd.eeff).
func ParseMAC(m string) (net.HardwareAddr, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(m))
	if err != nil || len(hw) != 6 {
		return nil, errors.New("MAC non valido: usa il formato aa:bb:cc:dd:ee:ff")
	}
	return hw, nil
}

// validateMAC accetta un MAC Ethernet (6 byte) o il valore vuoto.
func validateMAC(m string) error {
	if m == "" {
		return nil
	}
	_, err := ParseMAC(m)
	return err
}

// NormalizeServer pulisce i campi (spazi, tag duplicati, porta di default).
// La usano sia le API sia il caricamento del file (Config.normalize).
func NormalizeServer(s *Server) {
	s.Name = strings.TrimSpace(s.Name)
	s.Protocol = strings.ToLower(strings.TrimSpace(s.Protocol))
	s.Host = strings.TrimSpace(s.Host)
	s.User = strings.TrimSpace(s.User)
	s.Key = strings.TrimSpace(s.Key)
	s.Launcher = strings.TrimSpace(s.Launcher)
	s.Notes = strings.TrimRight(s.Notes, " \t\r\n")
	s.Link = strings.TrimSpace(s.Link)
	s.MAC = strings.TrimSpace(s.MAC)
	if hw, err := ParseMAC(s.MAC); err == nil {
		s.MAC = hw.String() // forma unica aa:bb:cc:dd:ee:ff
	}
	s.Path = strings.TrimSpace(s.Path)
	if !IsNetwork(s.Protocol) {
		s.Port = 0
		s.Ping = false
	}
	if s.Protocol == ProtoSerial {
		if s.Baud == 0 {
			s.Baud = DefaultBaud
		}
	} else {
		s.Baud = 0
		if s.Port == 0 {
			s.Port = DefaultPort(s.Protocol)
		}
	}
	seen := map[string]bool{}
	tags := []string{}
	for _, t := range s.Tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		tags = append(tags, t)
	}
	s.Tags = tags
}

// ValidateServer controlla i campi di un server (già normalizzato).
func ValidateServer(s *Server) error {
	ve := &ValidationError{}
	if s.Name == "" {
		ve.add("name", "nome obbligatorio")
	} else if hasControl(s.Name) {
		ve.add("name", "il nome non può contenere caratteri di controllo")
	}
	ve.merge("", ValidateTarget(s))
	ve.addErr("link", validateLink(s.Link))
	ve.addErr("mac", validateMAC(s.MAC))
	if strings.HasPrefix(s.Launcher, "-") {
		ve.add("launcher", "launcher non valido")
	}
	for _, t := range s.Tags {
		if hasControl(t) || strings.ContainsAny(t, ",") || len(t) > 40 {
			ve.add("tags", fmt.Sprintf("tag non valido: %q", t))
			break
		}
	}
	return ve.orNil()
}

// ValidateServerRefs controlla che il launcher indicato esista e sia del protocollo giusto.
func ValidateServerRefs(c *Config, s *Server) error {
	if s.Launcher == "" {
		return nil
	}
	l := c.FindLauncher(s.Launcher)
	if l == nil {
		return FieldErr("launcher", "launcher inesistente: "+s.Launcher)
	}
	if l.Protocol != s.Protocol {
		return FieldErr("launcher", "il launcher scelto è per il protocollo "+l.Protocol)
	}
	return nil
}

// validateLauncher controlla un launcher.
func validateLauncher(l *Launcher) error {
	ve := &ValidationError{}
	if _, bad := badRune(l.ID, func(r rune) bool { return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' }); l.ID == "" || bad {
		ve.add("id", "id obbligatorio: solo lettere minuscole, cifre, '-' e '_'")
	}
	if strings.TrimSpace(l.Name) == "" {
		ve.add("name", "nome obbligatorio")
	}
	ve.addErr("protocol", validateProtocol(l.Protocol))
	switch l.OS {
	case "", "windows", "linux", "darwin":
	default:
		ve.add("os", "sistema operativo non valido (windows, linux, darwin o vuoto)")
	}
	if strings.TrimSpace(l.Exe) == "" {
		ve.add("exe", "eseguibile obbligatorio")
	} else if strings.HasPrefix(l.Exe, "-") || hasControl(l.Exe) {
		ve.add("exe", "eseguibile non valido")
	}
	for _, a := range l.Args {
		if hasControl(a) {
			ve.add("args", "gli argomenti non possono contenere caratteri di controllo")
			break
		}
	}
	return ve.orNil()
}

// validateSettings controlla le impostazioni rispetto ai launcher esistenti.
func validateSettings(c *Config) error {
	ve := &ValidationError{}
	if c.Settings.PingIntervalSeconds < 5 || c.Settings.PingIntervalSeconds > 3600 {
		ve.add("pingIntervalSeconds", "l'intervallo del ping deve essere tra 5 e 3600 secondi")
	}
	for proto, id := range c.Settings.DefaultLauncher {
		if validateProtocol(proto) != nil {
			ve.add("defaultLauncher", "protocollo sconosciuto: "+proto)
			continue
		}
		if id == "" {
			continue
		}
		l := c.FindLauncher(id)
		if l == nil {
			ve.add("defaultLauncher."+proto, "launcher inesistente: "+id)
		} else if l.Protocol != proto {
			ve.add("defaultLauncher."+proto, "il launcher "+id+" non è per "+proto)
		}
	}
	return ve.orNil()
}

// ValidateConfig controlla l'intera configurazione prima del salvataggio.
func ValidateConfig(c *Config) error {
	ve := &ValidationError{}
	ids := map[string]bool{}
	for i := range c.Launchers {
		l := &c.Launchers[i]
		prefix := "launchers." + strconv.Itoa(i) + "."
		ve.merge(prefix, validateLauncher(l))
		if ids[l.ID] {
			ve.add(prefix+"id", "id launcher duplicato: "+l.ID)
		}
		ids[l.ID] = true
	}
	ve.merge("", validateSettings(c))
	seen := map[string]bool{}
	walk(&c.Folder, func(f *Folder) {
		if f != &c.Folder {
			if err := folderNameError(strings.TrimSpace(f.Name)); err != nil {
				ve.add("folder", "nome cartella non valido: "+strconv.Quote(f.Name))
			}
			if seen[f.ID] {
				ve.add("folder", "id duplicato: "+f.ID)
			}
			seen[f.ID] = true
		}
		for _, s := range f.Servers {
			if err := ValidateServer(s); err != nil {
				ve.add("server["+s.Name+"]", err.Error())
			}
			if seen[s.ID] {
				ve.add("server", "id duplicato: "+s.ID)
			}
			seen[s.ID] = true
		}
	})
	return ve.orNil()
}
