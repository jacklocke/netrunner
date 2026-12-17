package sshkeys

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/jacklocke/netrunner/internal/store"
)

func TestTestLogin(t *testing.T) {
	dir := t.TempDir()
	if _, err := Generate(dir, "id_test", "", nil); err != nil {
		t.Fatal(err)
	}
	fs := newFakeServer(t, nil)
	ctx := context.Background()
	fp := ssh.FingerprintSHA256(fs.hostKey.PublicKey())
	var ie *InstallError

	// Host sconosciuto: serve la conferma del fingerprint.
	if _, err := TestLogin(ctx, installReq(fs, dir, "")); !errors.As(err, &ie) || ie.Code != CodeHostKeyUnknown {
		t.Fatalf("atteso hostkey_unknown, ottenuto %v", err)
	}
	// Chiave non ancora installata: rifiutata, con un messaggio che spiega perché.
	if _, err := TestLogin(ctx, installReq(fs, dir, fp)); !errors.As(err, &ie) || ie.Code != CodeAuthFailed || !strings.Contains(ie.Message, "authorized_keys") {
		t.Fatalf("atteso auth_failed, ottenuto %v", err)
	}
	// Dopo l'installazione l'accesso con la chiave funziona (host ormai noto).
	if _, err := Install(ctx, installReq(fs, dir, "")); err != nil {
		t.Fatal(err)
	}
	res, err := TestLogin(ctx, installReq(fs, dir, ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.HostKeyAdded || !strings.Contains(res.Message, "riuscito") {
		t.Fatalf("esito inatteso: %+v", res)
	}
}

func TestTestLoginEncryptedKey(t *testing.T) {
	dir := t.TempDir()
	if _, err := Generate(dir, "id_test", "", []byte("segreta")); err != nil {
		t.Fatal(err)
	}
	fs := newFakeServer(t, nil)
	fp := ssh.FingerprintSHA256(fs.hostKey.PublicKey())
	var ie *InstallError
	if _, err := TestLogin(context.Background(), installReq(fs, dir, fp)); !errors.As(err, &ie) || ie.Code != CodePassphrase {
		t.Fatalf("atteso key_passphrase, ottenuto %v", err)
	}
	req := installReq(fs, dir, fp)
	req.Passphrase = "sbagliata"
	if _, err := TestLogin(context.Background(), req); !errors.As(err, &ie) || ie.Code != CodeKey {
		t.Fatalf("atteso key_error con passphrase errata, ottenuto %v", err)
	}
}

func TestRegeneratePub(t *testing.T) {
	dir := t.TempDir()
	orig, err := Generate(dir, "id_test", "commento", []byte("segreta"))
	if err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(dir, "id_test.pub")
	var ve *store.ValidationError

	// Il .pub esiste già: non viene mai sovrascritto.
	if _, err := RegeneratePub(dir, "id_test", nil); !errors.As(err, &ve) {
		t.Fatalf("atteso errore con .pub esistente, ottenuto %v", err)
	}
	// Senza .pub: una chiave OpenSSH cifrata contiene già la pubblica, niente passphrase.
	if err := os.Remove(pubPath); err != nil {
		t.Fatal(err)
	}
	info, err := RegeneratePub(dir, "id_test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasPub || info.Fingerprint != orig.Fingerprint || info.PubPath != pubPath {
		t.Fatalf("pubblica rigenerata diversa: %+v (attesa %s)", info, orig.Fingerprint)
	}
	if _, err := RegeneratePub(dir, "../x", nil); !errors.As(err, &ve) {
		t.Fatalf("nome con percorso accettato: %v", err)
	}
}

func TestListPaths(t *testing.T) {
	dir := t.TempDir()
	if _, err := Generate(dir, "id_test", "", nil); err != nil {
		t.Fatal(err)
	}
	keys, _ := List(dir)
	if len(keys) != 1 || keys[0].Path != filepath.Join(dir, "id_test") || keys[0].PubPath != filepath.Join(dir, "id_test.pub") {
		t.Fatalf("percorsi: %+v", keys)
	}
}
