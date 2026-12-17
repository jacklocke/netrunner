package sshagent

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// fakeAgent sostituisce dial con un keyring in memoria.
func fakeAgent(t *testing.T) agent.Agent {
	t.Helper()
	ring := agent.NewKeyring()
	old := dialFn
	dialFn = func() (io.ReadWriteCloser, error) {
		c1, c2 := net.Pipe()
		go func() { _ = agent.ServeAgent(ring, c2); c2.Close() }()
		return c1, nil
	}
	t.Cleanup(func() { dialFn = old })
	return ring
}

func writeKey(t *testing.T, dir, name string, pass []byte) string {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	var blk *pem.Block
	var err error
	if pass != nil {
		blk, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "test", pass)
	} else {
		blk, err = ssh.MarshalPrivateKey(priv, "test")
	}
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, pem.EncodeToMemory(blk), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAddKey(t *testing.T) {
	ring := fakeAgent(t)
	dir := t.TempDir()
	plain := writeKey(t, dir, "k1", nil)

	r, err := AddKey(plain, nil)
	if err != nil || r.AlreadyLoaded {
		t.Fatalf("primo caricamento: %+v %v", r, err)
	}
	if r, err = AddKey(plain, nil); err != nil || !r.AlreadyLoaded {
		t.Fatalf("secondo caricamento deve risultare già presente: %+v %v", r, err)
	}
	keys, _ := ring.List()
	if len(keys) != 1 || keys[0].Comment != "k1" {
		t.Fatalf("chiavi nell'agent: %v", keys)
	}

	enc := writeKey(t, dir, "k2", []byte("segreta"))
	if _, err := AddKey(enc, nil); !errors.Is(err, ErrPassphraseRequired) {
		t.Fatalf("attesa passphrase richiesta, ottenuto %v", err)
	}
	if _, err := AddKey(enc, []byte("sbagliata")); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("attesa passphrase errata, ottenuto %v", err)
	}
	if _, err := AddKey(enc, []byte("segreta")); err != nil {
		t.Fatal(err)
	}
	st := GetStatus()
	if !st.Running || len(st.Keys) != 2 {
		t.Fatalf("stato: %+v", st)
	}
}

func TestNotRunning(t *testing.T) {
	old := dialFn
	dialFn = func() (io.ReadWriteCloser, error) { return nil, errors.New("pipe assente") }
	defer func() { dialFn = old }()
	p := writeKey(t, t.TempDir(), "k", nil)
	if _, err := AddKey(p, nil); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("atteso ErrNotRunning, ottenuto %v", err)
	}
	if GetStatus().Running {
		t.Fatal("non deve risultare attivo")
	}
}
