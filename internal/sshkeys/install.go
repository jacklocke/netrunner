package sshkeys

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/jacklocke/netrunner/internal/netutil"
)

// Codici di errore dell'installazione.
const (
	CodeHostKeyUnknown = "hostkey_unknown" // host non in known_hosts: serve conferma
	CodeHostKeyChanged = "hostkey_changed" // host key diversa da quella salvata: possibile attacco
	CodeAuthFailed     = "auth_failed"
	CodeConnect        = "connect_failed"
	CodeKey            = "key_error"
	CodeRemote         = "remote_error"
	CodePassphrase     = "key_passphrase" // chiave cifrata: serve la passphrase
)

// InstallError è un errore con codice; per hostkey_unknown contiene il fingerprint da confermare.
type InstallError struct {
	Code        string `json:"code"`
	Message     string `json:"error"`
	Fingerprint string `json:"fingerprint,omitempty"`
	KeyType     string `json:"keyType,omitempty"`
	Host        string `json:"host,omitempty"`
}

func (e *InstallError) Error() string { return e.Message }

// InstallRequest contiene i dati per installare una chiave pubblica sul server.
type InstallRequest struct {
	Host string
	Port int
	User string
	// Password del server: usata solo per questa connessione, mai salvata né registrata.
	Password string
	// KeyPath è la chiave privata; la pubblica è KeyPath+".pub" o ricavata dalla privata.
	KeyPath string
	// Passphrase della chiave privata (solo per la verifica finale, se cifrata).
	Passphrase string
	// KnownHosts è il file known_hosts (~/.ssh/known_hosts).
	KnownHosts string
	// AcceptHostKey è il fingerprint SHA256 confermato dall'utente per un host nuovo.
	AcceptHostKey string
	Timeout       time.Duration // zero = defaultTimeout
}

const defaultTimeout = 15 * time.Second

// addr restituisce la destinazione nella forma host:porta.
func (r InstallRequest) addr() string { return net.JoinHostPort(r.Host, strconv.Itoa(r.Port)) }

// InstallResult è l'esito dell'installazione.
type InstallResult struct {
	AlreadyPresent bool   `json:"alreadyPresent"`
	HostKeyAdded   bool   `json:"hostKeyAdded"`
	Verified       bool   `json:"verified"`
	VerifyError    string `json:"verifyError,omitempty"`
	Message        string `json:"message"`
}

// remoteScript legge dallo stdin due righe: il corpo della chiave ("tipo base64")
// e la riga completa da aggiungere. Crea ~/.ssh (700) e authorized_keys (600)
// e aggiunge la chiave solo se non c'è già. Gira sulla shell del server remoto:
// la chiave arriva via stdin, quindi non viene mai interpolata nel comando.
const remoteScript = `umask 077
mkdir -p "$HOME/.ssh" && chmod 700 "$HOME/.ssh" || exit 11
f="$HOME/.ssh/authorized_keys"
touch "$f" && chmod 600 "$f" || exit 12
IFS= read -r body || exit 13
IFS= read -r line || exit 13
if grep -qF -- "$body" "$f"; then echo NR_ALREADY; exit 0; fi
if [ -s "$f" ] && [ -n "$(tail -c 1 "$f")" ]; then echo >> "$f"; fi
printf '%s\n' "$line" >> "$f" || exit 14
echo NR_ADDED`

// publicKeyFor ricava la chiave pubblica (riga authorized_keys) di una chiave privata.
func publicKeyFor(keyPath, passphrase string) (ssh.PublicKey, string, error) {
	if data, err := os.ReadFile(keyPath + ".pub"); err == nil {
		if k, comment, _, _, err := ssh.ParseAuthorizedKey(data); err == nil {
			return k, comment, nil
		}
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, "", err
	}
	pub, _, err := publicFromPrivate(data, passphrase)
	return pub, "", err
}

// hostKeyCallback verifica la host key con known_hosts. Un host sconosciuto è
// accettato solo se il suo fingerprint è quello confermato dall'utente, e in
// quel caso viene aggiunto a known_hosts nel formato di OpenSSH.
func hostKeyCallback(knownHostsPath, accept string, added *bool) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if _, err := os.Stat(knownHostsPath); err == nil {
			check, err := knownhosts.New(knownHostsPath)
			if err != nil {
				return &InstallError{Code: CodeConnect, Message: "known_hosts non leggibile: " + err.Error()}
			}
			err = check(hostname, remote, key)
			var ke *knownhosts.KeyError
			switch {
			case err == nil:
				return nil
			case errors.As(err, &ke) && len(ke.Want) > 0:
				return &InstallError{Code: CodeHostKeyChanged, Host: hostname, Fingerprint: fp, KeyType: key.Type(),
					Message: "ATTENZIONE: la host key di " + hostname + " è diversa da quella salvata in known_hosts. " +
						"Potrebbe essere un attacco man-in-the-middle oppure il server è stato reinstallato. " +
						"Verifica con l'amministratore e, se è legittimo, rimuovi la vecchia riga da known_hosts."}
			case !errors.As(err, &ke):
				return &InstallError{Code: CodeConnect, Message: err.Error()}
			}
		}
		// Host sconosciuto.
		if accept == "" || accept != fp {
			return &InstallError{Code: CodeHostKeyUnknown, Host: hostname, Fingerprint: fp, KeyType: key.Type(),
				Message: "L'host " + hostname + " non è in known_hosts: verifica e conferma il fingerprint."}
		}
		if err := appendKnownHost(knownHostsPath, hostname, key); err != nil {
			return &InstallError{Code: CodeConnect, Message: "impossibile aggiornare known_hosts: " + err.Error()}
		}
		*added = true
		return nil
	}
}

func appendKnownHost(path, hostname string, key ssh.PublicKey) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// Se il file non termina con un a capo, lo aggiungiamo prima.
	if st, err := f.Stat(); err == nil && st.Size() > 0 && !endsWithNewline(path, st.Size()) {
		line = "\n" + line
	}
	_, err = f.WriteString(line + "\n")
	return err
}

// endsWithNewline legge solo l'ultimo byte del file (in caso di errore
// risponde true, cioè non aggiunge nulla).
func endsWithNewline(path string, size int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	b := make([]byte, 1)
	if _, err := f.ReadAt(b, size-1); err != nil {
		return true
	}
	return b[0] == '\n'
}

func dial(ctx context.Context, addr string, cfg *ssh.ClientConfig, knownHostsPath string) (*ssh.Client, error) {
	d := net.Dialer{Timeout: cfg.Timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if algos := knownHostAlgorithms(knownHostsPath, addr, conn.RemoteAddr()); len(algos) > 0 {
		cfg.HostKeyAlgorithms = algos
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// knownHostAlgorithms restituisce gli algoritmi delle host key già salvate in
// known_hosts per addr. Chiedere al server proprio quelli evita che ne negozi
// un altro tipo (es. ECDSA quando OpenSSH ha salvato ed25519): la libreria lo
// scambierebbe per una chiave cambiata e darebbe un falso allarme.
func knownHostAlgorithms(path, addr string, remote net.Addr) []string {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	check, err := knownhosts.New(path)
	if err != nil {
		return nil
	}
	// Con una chiave che non può essere in known_hosts, l'errore elenca
	// quelle salvate per l'host (Want).
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	probe, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil
	}
	var ke *knownhosts.KeyError
	if !errors.As(check(addr, remote, probe), &ke) {
		return nil
	}
	var out []string
	for _, k := range ke.Want {
		algos := []string{k.Key.Type()}
		if k.Key.Type() == ssh.KeyAlgoRSA {
			algos = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
		}
		for _, a := range algos {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// classify traduce gli errori di connessione in InstallError.
func classify(err error) error {
	var ie *InstallError
	if errors.As(err, &ie) {
		return ie
	}
	msg := err.Error()
	if netutil.IsLocallyBlocked(err) {
		return &InstallError{Code: CodeConnect, Message: "Connessione " + netutil.BlockedMessage}
	}
	if strings.Contains(msg, "unable to authenticate") {
		return &InstallError{Code: CodeAuthFailed, Message: "Autenticazione non riuscita: password o utente errati"}
	}
	return &InstallError{Code: CodeConnect, Message: "Connessione non riuscita: " + msg}
}

// Install copia la chiave pubblica sul server (come ssh-copy-id) e poi verifica
// l'accesso con la chiave.
func Install(ctx context.Context, req InstallRequest) (*InstallResult, error) {
	req.Timeout = cmp.Or(req.Timeout, defaultTimeout)
	ctx, cancel := context.WithTimeout(ctx, 2*req.Timeout)
	defer cancel()

	if req.User == "" {
		return nil, &InstallError{Code: CodeKey, Message: "Imposta l'utente del server prima di installare la chiave"}
	}
	if req.Password == "" {
		return nil, &InstallError{Code: CodeAuthFailed, Message: "Password obbligatoria"}
	}
	pub, comment, err := publicKeyFor(req.KeyPath, req.Passphrase)
	if err != nil {
		return nil, &InstallError{Code: CodeKey, Message: "Impossibile leggere la chiave pubblica: " + err.Error()}
	}
	body, line := authorizedLine(pub, ""), authorizedLine(pub, comment)

	addr := req.addr()
	res := &InstallResult{}
	// La password serve solo per questa connessione: req, senza password,
	// prosegue fino alla verifica finale, che deve riuscire con la sola chiave.
	password := req.Password
	req.Password = ""
	cfg := &ssh.ClientConfig{
		User: req.User,
		Auth: []ssh.AuthMethod{
			ssh.Password(password),
			// Molti server chiedono la password via keyboard-interactive.
			ssh.KeyboardInteractive(func(_, _ string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					if !echos[i] {
						answers[i] = password
					}
				}
				return answers, nil
			}),
		},
		HostKeyCallback: hostKeyCallback(req.KnownHosts, req.AcceptHostKey, &res.HostKeyAdded),
		Timeout:         req.Timeout,
	}

	client, err := dial(ctx, addr, cfg, req.KnownHosts)
	if err != nil {
		return nil, classify(err)
	}
	out, runErr := runScript(client, body, line)
	client.Close()
	// La password non serve più: togliamo i riferimenti.
	password = ""
	cfg.Auth = nil
	if runErr != nil {
		return nil, &InstallError{Code: CodeRemote, Message: "Installazione non riuscita sul server: " + runErr.Error()}
	}
	switch {
	case strings.Contains(out, "NR_ALREADY"):
		res.AlreadyPresent = true
	case strings.Contains(out, "NR_ADDED"):
	default:
		return nil, &InstallError{Code: CodeRemote, Message: "Risposta inattesa dal server (la shell remota è POSIX?): " + strings.TrimSpace(out)}
	}

	// Verifica: nuovo login usando solo la chiave.
	res.Verified, res.VerifyError = verify(ctx, addr, req)
	switch {
	case res.AlreadyPresent && res.Verified:
		res.Message = "La chiave era già installata; l'accesso con la chiave funziona."
	case res.Verified:
		res.Message = "Chiave installata; l'accesso con la chiave funziona."
	default:
		res.Message = "Chiave installata, ma la verifica dell'accesso non è riuscita: " + res.VerifyError
	}
	return res, nil
}

func runScript(client *ssh.Client, body, line string) (string, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	sess.Stdin = strings.NewReader(body + "\n" + line + "\n")
	// Buffer separati: due io.Copy concorrenti sullo stesso bytes.Buffer si
	// sovrascriverebbero a vicenda (ReadFrom non è sicuro in concorrenza).
	var out, errOut bytes.Buffer
	sess.Stdout, sess.Stderr = &out, &errOut
	if err := sess.Run(remoteScript); err != nil {
		return out.String(), fmt.Errorf("%v %s", err, strings.TrimSpace(errOut.String()+" "+out.String()))
	}
	return out.String(), nil
}

// verify prova il login con la sola chiave privata, dopo l'installazione.
func verify(ctx context.Context, addr string, req InstallRequest) (bool, string) {
	var unused bool
	err := loginWithKey(ctx, addr, req, "", &unused) // ora l'host è in known_hosts
	var ie *InstallError
	switch {
	case err == nil:
		return true, ""
	case errors.As(err, &ie) && ie.Code == CodePassphrase:
		return false, "la chiave è protetta da passphrase: verifica saltata"
	}
	return false, err.Error()
}

// loginWithKey si collega usando solo la chiave privata req.KeyPath. Basta
// che l'autenticazione riesca: non esegue comandi, così funziona anche con
// server Windows o shell limitate.
func loginWithKey(ctx context.Context, addr string, req InstallRequest, accept string, added *bool) error {
	data, err := os.ReadFile(req.KeyPath)
	if err != nil {
		return &InstallError{Code: CodeKey, Message: "Chiave non leggibile: " + err.Error()}
	}
	signer, err := parseSigner(data, req.Passphrase)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		return &InstallError{Code: CodePassphrase, Message: "La chiave è protetta da passphrase: inseriscila per provare l'accesso"}
	}
	if err != nil {
		return &InstallError{Code: CodeKey, Message: "Chiave non leggibile (passphrase errata o formato non supportato): " + err.Error()}
	}
	cfg := &ssh.ClientConfig{
		User:            req.User,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: hostKeyCallback(req.KnownHosts, accept, added),
		Timeout:         req.Timeout,
	}
	client, err := dial(ctx, addr, cfg, req.KnownHosts)
	if err != nil {
		ie := classify(err).(*InstallError)
		if ie.Code == CodeAuthFailed {
			ie.Message = "Il server ha rifiutato la chiave: la pubblica non è in ~/.ssh/authorized_keys di " + req.User + " (o i permessi del file non vanno bene)"
		}
		return ie
	}
	return client.Close()
}

// TestResult è l'esito di TestLogin.
type TestResult struct {
	HostKeyAdded bool   `json:"hostKeyAdded"`
	Message      string `json:"message"`
}

// TestLogin verifica che l'accesso con la chiave funzioni, senza password.
// La host key segue le stesse regole di Install (AcceptHostKey per un host nuovo).
func TestLogin(ctx context.Context, req InstallRequest) (*TestResult, error) {
	req.Timeout = cmp.Or(req.Timeout, defaultTimeout)
	ctx, cancel := context.WithTimeout(ctx, req.Timeout+5*time.Second)
	defer cancel()
	if req.User == "" {
		return nil, &InstallError{Code: CodeKey, Message: "Imposta l'utente del server prima di provare l'accesso"}
	}
	res := &TestResult{}
	if err := loginWithKey(ctx, req.addr(), req, req.AcceptHostKey, &res.HostKeyAdded); err != nil {
		return nil, err
	}
	res.Message = "Accesso con la chiave riuscito: " + req.User + "@" + req.Host + " non chiede la password."
	return res, nil
}
