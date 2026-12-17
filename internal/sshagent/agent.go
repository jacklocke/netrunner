// Package sshagent parla con l'ssh-agent di sistema (OpenSSH): stato, elenco
// delle chiavi caricate e caricamento di una chiave (equivalente di ssh-add).
// Su Windows sa anche attivare il servizio ssh-agent, previa conferma UAC.
package sshagent

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

var (
	// ErrNotRunning: l'agent non è in esecuzione o non è raggiungibile.
	ErrNotRunning = errors.New("ssh-agent non è in esecuzione")
	// ErrPassphraseRequired: la chiave è cifrata e serve la passphrase.
	ErrPassphraseRequired = errors.New("la chiave è protetta da passphrase")
	// ErrWrongPassphrase: passphrase errata.
	ErrWrongPassphrase = errors.New("passphrase errata")
	// ErrNotSupported: operazione non disponibile su questo sistema.
	ErrNotSupported = errors.New("operazione non disponibile su questo sistema")
)

// Key è una chiave caricata nell'agent.
type Key struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
}

// Status descrive l'agent e, dove esiste, il servizio di sistema.
type Status struct {
	Running   bool   `json:"running"`
	Keys      []Key  `json:"keys"`
	Error     string `json:"error,omitempty"`
	Service   string `json:"service,omitempty"`   // stato del servizio (Windows): running, stopped, missing…
	StartType string `json:"startType,omitempty"` // automatic, manual, disabled
	CanEnable bool   `json:"canEnable"`           // NetRunner può attivarlo (con UAC)
	Hint      string `json:"hint,omitempty"`
}

// dialFn è sostituibile nei test.
var dialFn = dial

// withClient apre una connessione all'agent, esegue fn e la chiude.
func withClient(fn func(agent.ExtendedAgent) error) error {
	conn, err := dialFn()
	if err != nil {
		return ErrNotRunning
	}
	defer conn.Close()
	return fn(agent.NewClient(conn))
}

// GetStatus legge lo stato dell'agent e delle chiavi caricate.
func GetStatus() Status {
	st := Status{Keys: []Key{}}
	serviceStatus(&st)
	err := withClient(func(c agent.ExtendedAgent) error {
		keys, err := c.List()
		if err != nil {
			return err
		}
		st.Running = true
		for _, k := range keys {
			st.Keys = append(st.Keys, Key{Type: k.Type(), Fingerprint: ssh.FingerprintSHA256(k), Comment: k.Comment})
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrNotRunning) {
		st.Error = err.Error()
	}
	return st
}

// AddResult è l'esito di AddKey.
type AddResult struct {
	AlreadyLoaded bool   `json:"alreadyLoaded"`
	Fingerprint   string `json:"fingerprint"`
}

// AddKey carica nell'agent la chiave privata indicata, se non c'è già.
// La passphrase resta solo in memoria e non viene mai salvata.
func AddKey(path string, passphrase []byte) (AddResult, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return AddResult{}, fmt.Errorf("chiave non trovata: %s (controlla il campo Chiave del server)", path)
	}
	if err != nil {
		return AddResult{}, fmt.Errorf("lettura chiave: %w", err)
	}
	var raw any
	if len(passphrase) > 0 {
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase(data, passphrase)
	} else {
		raw, err = ssh.ParseRawPrivateKey(data)
	}
	if err != nil {
		var missing *ssh.PassphraseMissingError
		switch {
		case errors.As(err, &missing):
			return AddResult{}, ErrPassphraseRequired
		case errors.Is(err, x509.IncorrectPasswordError):
			return AddResult{}, ErrWrongPassphrase
		}
		return AddResult{}, fmt.Errorf("chiave non leggibile (formato OpenSSH o PEM richiesto): %w", err)
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return AddResult{}, fmt.Errorf("chiave non supportata: %w", err)
	}
	pub := signer.PublicKey()
	res := AddResult{Fingerprint: ssh.FingerprintSHA256(pub)}
	err = withClient(func(c agent.ExtendedAgent) error {
		keys, err := c.List()
		if err != nil {
			return err
		}
		for _, k := range keys {
			if bytes.Equal(k.Marshal(), pub.Marshal()) {
				res.AlreadyLoaded = true
				return nil
			}
		}
		return c.Add(agent.AddedKey{PrivateKey: raw, Comment: filepath.Base(path)})
	})
	return res, err
}
