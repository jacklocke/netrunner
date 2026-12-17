package sshkeys

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestGenerateAndList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".ssh")
	info, err := Generate(dir, "id_test", "mario@pc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if info.Type != "ssh-ed25519" || !strings.HasPrefix(info.Fingerprint, "SHA256:") || info.Encrypted {
		t.Fatalf("info: %+v", info)
	}
	// La chiave privata è leggibile da OpenSSH/x-crypto e corrisponde alla pubblica.
	data, _ := os.ReadFile(filepath.Join(dir, "id_test"))
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		t.Fatal(err)
	}
	if ssh.FingerprintSHA256(signer.PublicKey()) != info.Fingerprint {
		t.Fatal("fingerprint della privata diverso da quello della pubblica")
	}
	pub, _ := os.ReadFile(filepath.Join(dir, "id_test.pub"))
	if !strings.HasSuffix(strings.TrimSpace(string(pub)), " mario@pc") {
		t.Fatalf("pubblica: %s", pub)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(filepath.Join(dir, "id_test"))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("permessi chiave privata: %v", st.Mode().Perm())
		}
		st, _ = os.Stat(dir)
		if st.Mode().Perm() != 0o700 {
			t.Fatalf("permessi cartella: %v", st.Mode().Perm())
		}
	}

	// Mai sovrascrivere.
	before, _ := os.ReadFile(filepath.Join(dir, "id_test"))
	if _, err := Generate(dir, "id_test", "", nil); err == nil {
		t.Fatal("sovrascrittura consentita")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "id_test"))
	if string(before) != string(after) {
		t.Fatal("chiave esistente modificata")
	}
	// Anche se esiste solo la .pub.
	_ = os.WriteFile(filepath.Join(dir, "orfana.pub"), []byte("x"), 0o644)
	if _, err := Generate(dir, "orfana", "", nil); err == nil {
		t.Fatal("sovrascrittura della .pub consentita")
	}
	for _, bad := range []string{"", "-x", "../x", "a/b", "known_hosts", "x.pub"} {
		if _, err := Generate(dir, bad, "", nil); err == nil {
			t.Errorf("nome %q accettato", bad)
		}
	}

	// Chiave con passphrase.
	enc, err := Generate(dir, "id_enc", "", []byte("segreta"))
	if err != nil || !enc.Encrypted {
		t.Fatalf("chiave cifrata: %+v %v", enc, err)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "id_enc"))
	if _, err := ssh.ParsePrivateKey(data); err == nil {
		t.Fatal("la chiave cifrata si legge senza passphrase")
	}
	if _, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte("segreta")); err != nil {
		t.Fatal(err)
	}

	// Elenco: le chiavi sì, gli altri file no.
	_ = os.WriteFile(filepath.Join(dir, "known_hosts"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "note.txt"), []byte("ciao"), 0o600)
	keys, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, k := range keys {
		names = append(names, k.Name)
	}
	if strings.Join(names, ",") != "id_enc,id_test" {
		t.Fatalf("chiavi elencate: %v", names)
	}
	if !keys[0].Encrypted || keys[0].Fingerprint != enc.Fingerprint || !keys[1].HasPub {
		t.Fatalf("dettagli: %+v", keys)
	}
}

func TestListPPK(t *testing.T) {
	dir := t.TempDir()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	sp, _ := ssh.NewPublicKey(pub)
	blob := strings.TrimSpace(strings.Fields(string(ssh.MarshalAuthorizedKey(sp)))[1])
	ppk := "PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\nComment: da-putty\nPublic-Lines: 1\n" + blob + "\nPrivate-Lines: 1\nAAAA\nPrivate-MAC: 00\n"
	_ = os.WriteFile(filepath.Join(dir, "k.ppk"), []byte(ppk), 0o600)
	keys, _ := List(dir)
	if len(keys) != 1 || keys[0].Format != "ppk" || keys[0].Fingerprint != ssh.FingerprintSHA256(sp) || keys[0].Comment != "da-putty" {
		t.Fatalf("ppk: %+v", keys)
	}
}

// ---- server SSH finto ----

type fakeServer struct {
	addr     string
	hostKey  ssh.Signer
	mu       sync.Mutex
	authKeys []string // righe di authorized_keys
	commands []string
}

func newFakeServer(t *testing.T, hostKey ssh.Signer, extraHostKeys ...ssh.Signer) *fakeServer {
	t.Helper()
	if hostKey == nil {
		_, priv, _ := ed25519.GenerateKey(rand.Reader)
		hostKey, _ = ssh.NewSignerFromKey(priv)
	}
	fs := &fakeServer{hostKey: hostKey}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == "mario" && string(pw) == "pw" {
				return nil, nil
			}
			return nil, errors.New("password errata")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			body := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
			fs.mu.Lock()
			defer fs.mu.Unlock()
			for _, l := range fs.authKeys {
				if strings.HasPrefix(l, body) {
					return nil, nil
				}
			}
			return nil, errors.New("chiave sconosciuta")
		},
	}
	cfg.AddHostKey(hostKey)
	for _, k := range extraHostKeys {
		cfg.AddHostKey(k)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	fs.addr = ln.Addr().String()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go fs.serve(conn, cfg)
		}
	}()
	return fs
}

func (fs *fakeServer) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer ch.Close()
			for req := range creqs {
				if req.Type != "exec" {
					_ = req.Reply(false, nil)
					continue
				}
				var p struct{ Command string }
				_ = ssh.Unmarshal(req.Payload, &p)
				_ = req.Reply(true, nil)
				fs.mu.Lock()
				fs.commands = append(fs.commands, p.Command)
				fs.mu.Unlock()
				status := uint32(0)
				if p.Command != "true" {
					// Emula remoteScript: legge corpo e riga da stdin.
					in, _ := io.ReadAll(ch)
					sc := bufio.NewScanner(strings.NewReader(string(in)))
					sc.Scan()
					body := sc.Text()
					sc.Scan()
					line := sc.Text()
					fs.mu.Lock()
					already := false
					for _, l := range fs.authKeys {
						if strings.Contains(l, body) {
							already = true
						}
					}
					if already {
						_, _ = io.WriteString(ch, "NR_ALREADY\n")
					} else {
						fs.authKeys = append(fs.authKeys, line)
						_, _ = io.WriteString(ch, "NR_ADDED\n")
					}
					fs.mu.Unlock()
				}
				_ = ch.CloseWrite()
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
				return
			}
		}()
	}
}

func installReq(fs *fakeServer, dir, accept string) InstallRequest {
	host, port, _ := net.SplitHostPort(fs.addr)
	p := 0
	for _, c := range port {
		p = p*10 + int(c-'0')
	}
	return InstallRequest{
		Host: host, Port: p, User: "mario", Password: "pw",
		KeyPath: filepath.Join(dir, "id_test"), KnownHosts: filepath.Join(dir, "known_hosts"),
		AcceptHostKey: accept,
	}
}

func TestInstallFlow(t *testing.T) {
	dir := t.TempDir()
	if _, err := Generate(dir, "id_test", "test", nil); err != nil {
		t.Fatal(err)
	}
	fs := newFakeServer(t, nil)
	ctx := context.Background()

	// 1. Host sconosciuto: serve conferma, nulla viene scritto.
	_, err := Install(ctx, installReq(fs, dir, ""))
	var ie *InstallError
	if !errors.As(err, &ie) || ie.Code != CodeHostKeyUnknown {
		t.Fatalf("atteso hostkey_unknown, ottenuto %v", err)
	}
	if ie.Fingerprint != ssh.FingerprintSHA256(fs.hostKey.PublicKey()) {
		t.Fatalf("fingerprint mostrato errato: %s", ie.Fingerprint)
	}
	if _, err := os.Stat(filepath.Join(dir, "known_hosts")); err == nil {
		t.Fatal("known_hosts scritto senza conferma")
	}
	if len(fs.authKeys) != 0 {
		t.Fatal("chiave installata senza conferma dell'host")
	}

	// 2. Un fingerprint diverso da quello reale non viene accettato.
	if _, err := Install(ctx, installReq(fs, dir, "SHA256:sbagliato")); !errors.As(err, &ie) || ie.Code != CodeHostKeyUnknown {
		t.Fatalf("fingerprint errato accettato: %v", err)
	}

	// 3. Password errata.
	req := installReq(fs, dir, ie.Fingerprint)
	req.Password = "no"
	if _, err := Install(ctx, req); !errors.As(err, &ie) || ie.Code != CodeAuthFailed {
		t.Fatalf("atteso auth_failed, ottenuto %v", err)
	}

	// 4. Conferma: installazione, known_hosts aggiornato, verifica con la chiave.
	res, err := Install(ctx, installReq(fs, dir, ssh.FingerprintSHA256(fs.hostKey.PublicKey())))
	if err != nil {
		t.Fatal(err)
	}
	if res.AlreadyPresent || !res.Verified || len(fs.authKeys) != 1 {
		t.Fatalf("esito: %+v, authorized_keys: %v", res, fs.authKeys)
	}
	kh, _ := os.ReadFile(filepath.Join(dir, "known_hosts"))
	host, port, _ := net.SplitHostPort(fs.addr)
	if !strings.HasPrefix(string(kh), "["+host+"]:"+port+" ssh-ed25519 ") {
		t.Fatalf("riga known_hosts non in formato OpenSSH: %q", kh)
	}

	// 5. Seconda volta: host già noto, chiave già presente (non duplicata).
	res, err = Install(ctx, installReq(fs, dir, ""))
	if err != nil {
		t.Fatal(err)
	}
	if !res.AlreadyPresent || res.HostKeyAdded || !res.Verified || len(fs.authKeys) != 1 {
		t.Fatalf("secondo giro: %+v, authorized_keys: %v", res, fs.authKeys)
	}
	for _, c := range fs.commands {
		if strings.Contains(c, "ssh-ed25519") {
			t.Fatal("la chiave è stata interpolata nel comando remoto invece di passare da stdin")
		}
	}
}

// Il server ha più host key (es. ECDSA ed ed25519) e known_hosts, scritto da
// OpenSSH, ne contiene una sola: non è un cambio di chiave e la connessione
// deve usare proprio quella già nota.
func TestKnownHostOtherKeyType(t *testing.T) {
	dir := t.TempDir()
	_, _ = Generate(dir, "id_test", "", nil)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecSigner, _ := ssh.NewSignerFromKey(ec)
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	edSigner, _ := ssh.NewSignerFromKey(ed)
	fs := newFakeServer(t, ecSigner, edSigner)
	host, port, _ := net.SplitHostPort(fs.addr)
	_ = os.WriteFile(filepath.Join(dir, "known_hosts"),
		[]byte("["+host+"]:"+port+" "+string(ssh.MarshalAuthorizedKey(edSigner.PublicKey()))), 0o600)

	res, err := Install(context.Background(), installReq(fs, dir, ""))
	if err != nil {
		t.Fatalf("host noto con un altro tipo di chiave: %v", err)
	}
	if res.HostKeyAdded {
		t.Fatal("known_hosts riscritto anche se l'host era già noto")
	}
}

func TestInstallHostKeyChanged(t *testing.T) {
	dir := t.TempDir()
	_, _ = Generate(dir, "id_test", "", nil)
	fs := newFakeServer(t, nil)
	// known_hosts contiene già una chiave DIVERSA per lo stesso host:porta.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	otherSigner, _ := ssh.NewSignerFromKey(other)
	host, port, _ := net.SplitHostPort(fs.addr)
	_ = os.WriteFile(filepath.Join(dir, "known_hosts"),
		[]byte("["+host+"]:"+port+" "+string(ssh.MarshalAuthorizedKey(otherSigner.PublicKey()))), 0o600)

	// Anche confermando il nuovo fingerprint, il cambio non viene accettato.
	_, err := Install(context.Background(), installReq(fs, dir, ssh.FingerprintSHA256(fs.hostKey.PublicKey())))
	var ie *InstallError
	if !errors.As(err, &ie) || ie.Code != CodeHostKeyChanged {
		t.Fatalf("atteso hostkey_changed, ottenuto %v", err)
	}
	if len(fs.authKeys) != 0 {
		t.Fatal("chiave installata nonostante la host key cambiata")
	}
}
