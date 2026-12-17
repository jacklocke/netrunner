// Package sshkeys elenca e genera chiavi SSH in ~/.ssh e le installa sui server.
package sshkeys

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jacklocke/netrunner/internal/store"
)

// KeyInfo descrive una chiave privata trovata in ~/.ssh.
type KeyInfo struct {
	Name        string    `json:"name"`
	Type        string    `json:"type"`        // es. ssh-ed25519, ssh-rsa
	Fingerprint string    `json:"fingerprint"` // SHA256:...
	Comment     string    `json:"comment,omitempty"`
	Format      string    `json:"format"` // openssh | pem | ppk
	Encrypted   bool      `json:"encrypted"`
	HasPub      bool      `json:"hasPub"`
	PublicKey   string    `json:"publicKey,omitempty"` // riga authorized_keys, se nota
	Created     time.Time `json:"created,omitzero"`    // data di creazione del file della chiave privata
	Path        string    `json:"path"`                // percorso completo della chiave privata
	PubPath     string    `json:"pubPath,omitempty"`   // percorso della chiave pubblica (.pub), se esiste
}

// File di ~/.ssh che non sono chiavi private.
var skipNames = map[string]bool{
	"known_hosts": true, "known_hosts.old": true, "authorized_keys": true,
	"authorized_keys2": true, "config": true, "environment": true, "rc": true,
}

const maxKeySize = 64 << 10

// List restituisce le chiavi private presenti in dir, ordinate per nome.
func List(dir string) ([]KeyInfo, error) {
	entries, err := os.ReadDir(dir) // già in ordine di nome
	if errors.Is(err, fs.ErrNotExist) {
		return []KeyInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []KeyInfo{}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || skipNames[name] || strings.HasSuffix(name, ".pub") || strings.HasPrefix(name, ".") {
			continue
		}
		info, ok := inspect(filepath.Join(dir, name))
		if !ok {
			continue
		}
		info.Name = name
		out = append(out, info)
	}
	return out, nil
}

// inspect riconosce una chiave privata e ne ricava tipo e fingerprint.
func inspect(path string) (KeyInfo, bool) {
	st, err := os.Stat(path)
	if err != nil || st.Size() > maxKeySize {
		return KeyInfo{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return KeyInfo{}, false
	}
	info := KeyInfo{Created: createdAt(st), Path: path}
	var pub ssh.PublicKey

	switch {
	case bytes.HasPrefix(data, []byte("PuTTY-User-Key-File-")):
		info.Format = "ppk"
		pub, info.Comment, info.Encrypted = parsePPK(data)
	case bytes.Contains(data, []byte("-----BEGIN ")) && bytes.Contains(data, []byte("PRIVATE KEY-----")):
		info.Format = "pem"
		if bytes.Contains(data, []byte("BEGIN OPENSSH PRIVATE KEY")) {
			info.Format = "openssh"
		}
		signer, err := parseSigner(data, "")
		var missing *ssh.PassphraseMissingError
		switch {
		case err == nil:
			pub = signer.PublicKey()
		case errors.As(err, &missing):
			info.Encrypted = true
			pub = missing.PublicKey // presente solo nel formato OpenSSH
		default:
			// PEM cifrato (vecchio formato) o tipo non supportato: lo mostriamo comunque.
			info.Encrypted = bytes.Contains(data, []byte("ENCRYPTED"))
		}
	default:
		return KeyInfo{}, false
	}

	if pubData, err := os.ReadFile(path + ".pub"); err == nil {
		if k, comment, _, _, err := ssh.ParseAuthorizedKey(pubData); err == nil {
			info.HasPub, info.PubPath = true, path+".pub"
			if pub == nil {
				pub = k
			}
			if info.Comment == "" {
				info.Comment = comment
			}
		}
	}
	if pub != nil {
		info.Type = pub.Type()
		info.Fingerprint = ssh.FingerprintSHA256(pub)
		info.PublicKey = authorizedLine(pub, info.Comment)
	}
	return info, true
}

// authorizedLine restituisce la chiave pubblica come riga di authorized_keys
// ("tipo base64 commento"), senza a capo finale.
func authorizedLine(pub ssh.PublicKey, comment string) string {
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		line += " " + comment
	}
	return line
}

// parseSigner decodifica una chiave privata (OpenSSH o PEM), usando la
// passphrase se la chiave è cifrata. Senza passphrase, per una chiave cifrata
// restituisce *ssh.PassphraseMissingError, che nel formato OpenSSH porta anche
// la chiave pubblica.
func parseSigner(data []byte, passphrase string) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) && passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	}
	return signer, err
}

// publicFromPrivate ricava la chiave pubblica da una privata. Prova prima
// senza passphrase (il formato OpenSSH espone la pubblica anche se la chiave è
// cifrata), poi con la passphrase. encrypted riporta se la chiave è cifrata;
// se serve la passphrase e manca, err è *ssh.PassphraseMissingError.
func publicFromPrivate(data []byte, passphrase string) (pub ssh.PublicKey, encrypted bool, err error) {
	signer, err := parseSigner(data, "")
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		if err != nil {
			return nil, false, err
		}
		return signer.PublicKey(), false, nil
	}
	if missing.PublicKey != nil {
		return missing.PublicKey, true, nil
	}
	if passphrase == "" {
		return nil, true, err
	}
	if signer, err = parseSigner(data, passphrase); err != nil {
		return nil, true, err
	}
	return signer.PublicKey(), true, nil
}

// parsePPK legge l'intestazione di un file PuTTY: chiave pubblica, commento e cifratura.
func parsePPK(data []byte) (ssh.PublicKey, string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	var comment string
	encrypted := false
	for sc.Scan() {
		line := sc.Text()
		k, v, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		switch k {
		case "Encryption":
			encrypted = v != "none"
		case "Comment":
			comment = v
		case "Public-Lines":
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n <= 0 || n > 100 {
				return nil, comment, encrypted
			}
			var b64 strings.Builder
			for i := 0; i < n && sc.Scan(); i++ {
				b64.WriteString(strings.TrimSpace(sc.Text()))
			}
			blob, err := base64.StdEncoding.DecodeString(b64.String())
			if err != nil {
				return nil, comment, encrypted
			}
			pub, err := ssh.ParsePublicKey(blob)
			if err != nil {
				return nil, comment, encrypted
			}
			return pub, comment, encrypted
		}
	}
	return nil, comment, encrypted
}

// Generate crea una nuova chiave ed25519 in dir/name (e name.pub).
// Non sovrascrive mai file esistenti.
func Generate(dir, name, comment string, passphrase []byte) (KeyInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return KeyInfo{}, store.FieldErr("name", "nome file obbligatorio")
	}
	if err := store.ValidateKeyName(name); err != nil || strings.HasSuffix(name, ".pub") || skipNames[name] {
		msg := "nome file non valido"
		if err != nil {
			msg = err.Error()
		}
		return KeyInfo{}, store.FieldErr("name", msg)
	}
	comment = strings.TrimSpace(comment)
	if strings.ContainsAny(comment, "\r\n") {
		return KeyInfo{}, store.FieldErr("comment", "il commento non può andare a capo")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return KeyInfo{}, err
	}
	privPath := filepath.Join(dir, name)
	pubPath := privPath + ".pub"
	for _, p := range []string{privPath, pubPath} {
		if _, err := os.Lstat(p); err == nil {
			return KeyInfo{}, store.FieldErr("name", "esiste già "+filepath.Base(p)+": scegli un altro nome")
		}
	}

	pubRaw, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return KeyInfo{}, err
	}
	var block *pem.Block
	if len(passphrase) > 0 {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, comment, passphrase)
	} else {
		block, err = ssh.MarshalPrivateKey(priv, comment)
	}
	if err != nil {
		return KeyInfo{}, err
	}
	sshPub, err := ssh.NewPublicKey(pubRaw)
	if err != nil {
		return KeyInfo{}, err
	}
	pubLine := authorizedLine(sshPub, comment)

	if err := writeExclusive(privPath, pem.EncodeToMemory(block), 0o600); err != nil {
		return KeyInfo{}, err
	}
	if err := writeExclusive(pubPath, []byte(pubLine+"\n"), 0o644); err != nil {
		_ = os.Remove(privPath)
		return KeyInfo{}, err
	}
	return KeyInfo{
		Name: name, Type: sshPub.Type(), Fingerprint: ssh.FingerprintSHA256(sshPub),
		Comment: comment, Format: "openssh", Encrypted: len(passphrase) > 0, HasPub: true, PublicKey: pubLine,
		Created: time.Now(), Path: privPath, PubPath: pubPath,
	}, nil
}

// RegeneratePub ricrea name.pub dalla chiave privata dir/name, quando il file
// pubblico manca. Una chiave OpenSSH cifrata contiene già la pubblica; negli
// altri formati cifrati serve la passphrase. Non sovrascrive mai un file esistente.
func RegeneratePub(dir, name string, passphrase []byte) (KeyInfo, error) {
	if err := store.RequireKeyName(name); err != nil {
		return KeyInfo{}, store.FieldErr("name", "nome chiave non valido")
	}
	privPath := filepath.Join(dir, name)
	data, err := os.ReadFile(privPath)
	if err != nil {
		return KeyInfo{}, err
	}
	pub, encrypted, err := publicFromPrivate(data, string(passphrase))
	var missing *ssh.PassphraseMissingError
	switch {
	case err == nil:
	case errors.As(err, &missing):
		return KeyInfo{}, store.FieldErr("passphrase", "la chiave è protetta da passphrase: inseriscila per ricavare la pubblica")
	case encrypted:
		return KeyInfo{}, store.FieldErr("passphrase", "passphrase errata")
	default:
		return KeyInfo{}, store.FieldErr("name", "non è una chiave privata OpenSSH o PEM leggibile")
	}
	line := authorizedLine(pub, name)
	if err := writeExclusive(privPath+".pub", []byte(line+"\n"), 0o644); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return KeyInfo{}, store.FieldErr("name", "esiste già "+name+".pub: non viene sovrascritto")
		}
		return KeyInfo{}, err
	}
	info, ok := inspect(privPath)
	if !ok {
		return KeyInfo{}, errors.New("chiave non leggibile dopo la scrittura")
	}
	info.Name = name
	return info, nil
}

// writeExclusive crea il file solo se non esiste (O_EXCL).
func writeExclusive(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}
