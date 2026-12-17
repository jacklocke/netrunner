package launcher

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jacklocke/netrunner/internal/store"
)

func sshDirWith(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var wt = store.Launcher{ID: "wt", Name: "WT", Protocol: "ssh", Exe: "wt.exe",
	Args: []string{"new-tab", "ssh", "-p", "{port}", "{keyArg}", "{target}"}}

func TestBuildWithKey(t *testing.T) {
	dir := sshDirWith(t, "id_ed25519")
	s := &store.Server{Protocol: "ssh", Host: "10.0.0.1", Port: 2222, User: "admin", Key: "id_ed25519"}
	c, err := Build(&wt, s, Context{SSHDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"new-tab", "ssh", "-p", "2222", "-i", filepath.Join(dir, "id_ed25519"), "admin@10.0.0.1"}
	if !reflect.DeepEqual(c.Args, want) {
		t.Fatalf("args = %q, atteso %q", c.Args, want)
	}
}

func TestEmptyPlaceholdersDropArgument(t *testing.T) {
	s := &store.Server{Protocol: "ssh", Host: "h.lan", Port: 22}
	c, err := Build(&wt, s, Context{SSHDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"new-tab", "ssh", "-p", "22", "h.lan"}
	if !reflect.DeepEqual(c.Args, want) {
		t.Fatalf("args = %q, atteso %q", c.Args, want)
	}
	for _, a := range c.Args {
		if a == "" {
			t.Fatal("argomento vuoto passato al processo")
		}
	}

	rdp := store.Launcher{ID: "x", Name: "x", Protocol: "rdp", Exe: "xfreerdp", Args: []string{"/v:{host}:{port}", "/u:{user}", "{user}@{host}"}}
	c, err = Build(&rdp, &store.Server{Protocol: "rdp", Host: "dc", Port: 3389}, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Args, []string{"/v:dc:3389", "dc"}) {
		t.Fatalf("args = %q", c.Args)
	}
}

func TestRejectsOptionInjection(t *testing.T) {
	bad := []*store.Server{
		{Protocol: "ssh", Host: "-oProxyCommand=calc", Port: 22},
		{Protocol: "ssh", Host: "h", Port: 22, User: "-oProxyCommand=calc"},
		{Protocol: "ssh", Host: "h", Port: 22, Key: "-i"},
		{Protocol: "ssh", Host: "h", Port: 0},
		{Protocol: "ssh", Host: "h;calc", Port: 22},
		{Protocol: "ssh", Host: "h", Port: 22, Key: "a;b"},
	}
	for _, s := range bad {
		_, err := Build(&wt, s, Context{SSHDir: t.TempDir(), Lenient: true})
		var le *Error
		if !errors.As(err, &le) || le.Code != CodeInvalid {
			t.Errorf("%+v: atteso errore invalid, ottenuto %v", s, err)
		}
	}
}

func TestCheckTemplate(t *testing.T) {
	cases := map[string][]string{
		"sconosciuto":        {"{hots}"},
		"keyArg non isolato": {"-i{keyArg}"},
	}
	for name, args := range cases {
		if CheckTemplate(&store.Launcher{ID: "x", Args: args}) == nil {
			t.Errorf("%s: atteso errore", name)
		}
	}
	if CheckTemplate(&store.Launcher{ID: "x", Exe: "run.bat"}) == nil {
		t.Error(".bat accettato")
	}
	if err := CheckTemplate(&wt); err != nil {
		t.Errorf("template valido rifiutato: %v", err)
	}
}

var putty = store.Launcher{ID: "putty", Name: "PuTTY", Protocol: "ssh", Exe: "putty.exe",
	Args: []string{"-ssh", "{target}", "-P", "{port}", "{puttyKeyArg}"}}

func TestPuTTYRequiresPPK(t *testing.T) {
	dir := sshDirWith(t, "id_rsa")
	s := &store.Server{Protocol: "ssh", Host: "h", Port: 22, User: "u", Key: "id_rsa"}
	_, err := Build(&putty, s, Context{SSHDir: dir})
	var le *Error
	if !errors.As(err, &le) || le.Code != CodePPKRequired || le.PPKPath != filepath.Join(dir, "id_rsa.ppk") {
		t.Fatalf("atteso ppk_required, ottenuto %v", err)
	}
	// In modalità lenient (copia comando) mostra il percorso previsto.
	c, err := Build(&putty, s, Context{SSHDir: dir, Lenient: true})
	if err != nil || c.Args[len(c.Args)-1] != filepath.Join(dir, "id_rsa.ppk") {
		t.Fatalf("lenient: %v %q", err, c)
	}
	// Con il .ppk accanto alla chiave viene usato.
	_ = os.WriteFile(filepath.Join(dir, "id_rsa.ppk"), []byte("x"), 0o600)
	c, err = Build(&putty, s, Context{SSHDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-ssh", "u@h", "-P", "22", "-i", filepath.Join(dir, "id_rsa.ppk")}
	if !reflect.DeepEqual(c.Args, want) {
		t.Fatalf("args = %q", c.Args)
	}
	// Una chiave .ppk non va bene per OpenSSH.
	s.Key = "id_rsa.ppk"
	if _, err := Build(&wt, s, Context{SSHDir: dir}); err == nil {
		t.Fatal("chiave .ppk accettata per OpenSSH")
	}
}

func TestKeyNotFound(t *testing.T) {
	s := &store.Server{Protocol: "ssh", Host: "h", Port: 22, Key: "missing"}
	_, err := Build(&wt, s, Context{SSHDir: t.TempDir()})
	var le *Error
	if !errors.As(err, &le) || le.Code != CodeKeyNotFound {
		t.Fatalf("atteso key_not_found, ottenuto %v", err)
	}
	// Un launcher che non usa la chiave non deve fallire.
	tabby := store.Launcher{ID: "t", Name: "t", Protocol: "ssh", Exe: "tabby", Args: []string{"quickConnect", "ssh", "{target}:{port}"}}
	if _, err := Build(&tabby, s, Context{SSHDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
}

func TestWrongOS(t *testing.T) {
	l := wt
	l.OS = "windows"
	_, err := Build(&l, &store.Server{Protocol: "ssh", Host: "h", Port: 22}, Context{GOOS: "linux"})
	var le *Error
	if !errors.As(err, &le) || le.Code != CodeWrongOS {
		t.Fatalf("atteso wrong_os, ottenuto %v", err)
	}
}

func TestPick(t *testing.T) {
	c := &store.Config{
		Settings:  store.Settings{DefaultLauncher: map[string]string{"ssh": "wt"}},
		Launchers: []store.Launcher{wt, putty},
	}
	l, err := Pick(c, &store.Server{Protocol: "ssh"})
	if err != nil || l.ID != "wt" {
		t.Fatalf("predefinito: %v %v", l, err)
	}
	l, err = Pick(c, &store.Server{Protocol: "ssh", Launcher: "putty"})
	if err != nil || l.ID != "putty" {
		t.Fatalf("override: %v %v", l, err)
	}
	if _, err := Pick(c, &store.Server{Protocol: "rdp"}); err == nil {
		t.Fatal("atteso errore senza predefinito RDP")
	}
}

func TestCommandLineQuoting(t *testing.T) {
	got := CommandLine("ssh", []string{"-i", `C:\Users\Mario Rossi\.ssh\id`, "a@b"}, "windows")
	if got != `ssh -i "C:\Users\Mario Rossi\.ssh\id" a@b` {
		t.Fatalf("windows: %s", got)
	}
	got = CommandLine("ssh", []string{"-i", "/home/m r/.ssh/it's", "a@b"}, "linux")
	if got != `ssh -i '/home/m r/.ssh/it'\''s' a@b` {
		t.Fatalf("posix: %s", got)
	}
	if q := quoteWindows(`a "b" c\`); q != `"a \"b\" c\\"` {
		t.Fatalf("quoteWindows: %s", q)
	}
}

func TestSSHVariant(t *testing.T) {
	s := &store.Server{Protocol: "ssh", Host: "h", Port: 22, User: "u", Key: "k"}
	c, err := SSHVariant(s, Context{SSHDir: "/home/x/.ssh"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-p", "22", "-i", filepath.Join("/home/x/.ssh", "k"), "u@h"}
	if c.Exe != "ssh" || !reflect.DeepEqual(c.Args, want) {
		t.Fatalf("variante ssh: %s %q", c.Exe, c.Args)
	}
}

func TestResolveExe(t *testing.T) {
	if _, err := ResolveExe("definitely-not-a-real-program-xyz", "windows"); err == nil {
		t.Fatal("eseguibile inesistente trovato")
	} else {
		var le *Error
		if !errors.As(err, &le) || le.Code != CodeExeNotFound || le.Hint == "" {
			t.Fatalf("errore non conforme: %v", err)
		}
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "tool.exe")
	_ = os.WriteFile(p, []byte("x"), 0o700)
	if got, err := ResolveExe(p, "windows"); err != nil || got != p {
		t.Fatalf("percorso assoluto: %q %v", got, err)
	}
	t.Setenv("NR_TEST_DIR", dir)
	if got, err := ResolveExe("$NR_TEST_DIR/tool.exe", "linux"); err != nil || got != filepath.Join(dir, "tool.exe") && got != dir+"/tool.exe" {
		t.Fatalf("variabile d'ambiente: %q %v", got, err)
	}
}
