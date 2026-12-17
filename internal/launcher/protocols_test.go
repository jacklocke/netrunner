package launcher

import (
	"os"
	"reflect"
	"testing"

	"github.com/jacklocke/netrunner/internal/store"
)

func TestBuildWebPathOptional(t *testing.T) {
	l := &store.Launcher{ID: "b", Name: "b", Protocol: "https", Exe: "open", Args: []string{"https://{host}:{port}{path}"}}
	for _, tc := range []struct{ path, want string }{
		{"", "https://10.1.4.41:443"},
		{"/ui/#/login", "https://10.1.4.41:443/ui/#/login"},
	} {
		s := &store.Server{Protocol: "https", Host: "10.1.4.41", Port: 443, Path: tc.path}
		c, err := Build(l, s, Context{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c.Args, []string{tc.want}) {
			t.Errorf("path %q: args = %q, want %q", tc.path, c.Args, tc.want)
		}
	}
}

func TestBuildSerial(t *testing.T) {
	l := &store.Launcher{ID: "p", Name: "p", Protocol: "serial", Exe: "putty.exe", Args: []string{"-serial", "{host}", "-sercfg", "{baud}", "-P", "{port}"}}
	s := &store.Server{Protocol: "serial", Host: "COM5", Baud: 115200}
	c, err := Build(l, s, Context{})
	if err != nil {
		t.Fatal(err)
	}
	// {port} è vuoto per la seriale: l'argomento sparisce ("-P" resta perché è letterale).
	want := []string{"-serial", "COM5", "-sercfg", "115200", "-P"}
	if !reflect.DeepEqual(c.Args, want) {
		t.Errorf("args = %q, want %q", c.Args, want)
	}
}

func TestBuildRejectsBadTarget(t *testing.T) {
	cases := []*store.Server{
		{Protocol: "serial", Host: "-COM1", Baud: 9600},
		{Protocol: "serial", Host: "COM1; calc", Baud: 9600},
		{Protocol: "serial", Host: "/dev/../etc/passwd", Baud: 9600},
		{Protocol: "https", Host: "h", Port: 443, Path: "/a b"},
		{Protocol: "https", Host: "h", Port: 443, Path: "x"},
		{Protocol: "telnet", Host: "-oProxy", Port: 23},
	}
	for _, s := range cases {
		l := &store.Launcher{ID: "x", Name: "x", Protocol: s.Protocol, Exe: "x", Args: []string{"{host}", "{path}"}}
		if _, err := Build(l, s, Context{}); err == nil {
			t.Errorf("%+v: accettato", s)
		}
	}
}

func TestAddMissingProtocols(t *testing.T) {
	c := &store.Config{
		Settings:  store.Settings{DefaultLauncher: map[string]string{"ssh": "my-ssh"}},
		Launchers: []store.Launcher{{ID: "my-ssh", Name: "x", Protocol: "ssh", Exe: "ssh"}},
	}
	if !AddMissingProtocols(c, "windows") {
		t.Fatal("nessuna modifica")
	}
	if c.Settings.DefaultLauncher["ssh"] != "my-ssh" {
		t.Error("ha cambiato il predefinito ssh esistente")
	}
	for _, l := range c.Launchers {
		if l.Protocol == "ssh" && l.ID != "my-ssh" {
			t.Errorf("ha aggiunto un launcher ssh (%s) anche se ce n'era già uno", l.ID)
		}
	}
	for _, p := range []string{"rdp", "telnet", "ftp", "http", "https", "vnc", "serial", "local"} {
		if l := c.FindLauncher(c.Settings.DefaultLauncher[p]); l == nil || l.Protocol != p {
			t.Errorf("manca il predefinito per %s", p)
		}
	}
	if AddMissingProtocols(c, "windows") {
		t.Error("seconda chiamata: non dovrebbe cambiare nulla")
	}
}

func TestBuildLocal(t *testing.T) {
	l := &store.Launcher{ID: "wt", Name: "wt", Protocol: "local", Exe: "wt.exe", Args: []string{"-w", "0", "new-tab", "--startingDirectory={dir}", "{target}"}}
	// Senza cartella l'argomento sparisce (e {target} è sempre vuoto per il locale).
	c, err := Build(l, &store.Server{Protocol: "local"}, Context{GOOS: "windows"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"-w", "0", "new-tab"}; !reflect.DeepEqual(c.Args, want) {
		t.Errorf("args = %q, want %q", c.Args, want)
	}
	c, err = Build(l, &store.Server{Protocol: "local", Host: `C:\Users\jack`}, Context{GOOS: "windows"})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Args[3]; got != `--startingDirectory=C:\Users\jack` {
		t.Errorf("cartella = %q", got)
	}
	home, _ := os.UserHomeDir()
	c, err = Build(l, &store.Server{Protocol: "local", Host: "~"}, Context{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Args[3]; got != "--startingDirectory="+home {
		t.Errorf("~ non espansa: %q", got)
	}
	for _, bad := range []string{"-x", "rel/dir", `C:\a;wt new-tab cmd`, `C:\a"b`, "/a|b"} {
		if _, err := Build(l, &store.Server{Protocol: "local", Host: bad}, Context{GOOS: "windows"}); err == nil {
			t.Errorf("%q: accettata", bad)
		}
	}
}
