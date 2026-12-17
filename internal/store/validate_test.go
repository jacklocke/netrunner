package store

import "testing"

func TestValidateHost(t *testing.T) {
	good := []string{"10.0.0.1", "::1", "fe80::1", "example.com", "web-01", "srv_01.lan", "a.b.c."}
	bad := []string{"", "-oProxyCommand=x", "foo bar", "a..b", "-host", "host-", "ex;ample", "a/b", "[::1]", "x@y"}
	for _, h := range good {
		if err := ValidateHost(h); err != nil {
			t.Errorf("ValidateHost(%q) = %v, atteso ok", h, err)
		}
	}
	for _, h := range bad {
		if ValidateHost(h) == nil {
			t.Errorf("ValidateHost(%q) = ok, atteso errore", h)
		}
	}
}

func TestValidatePort(t *testing.T) {
	for _, p := range []int{1, 22, 3389, 65535} {
		if ValidatePort(p) != nil {
			t.Errorf("porta %d rifiutata", p)
		}
	}
	for _, p := range []int{0, -1, 65536} {
		if ValidatePort(p) == nil {
			t.Errorf("porta %d accettata", p)
		}
	}
}

func TestValidateUser(t *testing.T) {
	for _, u := range []string{"", "admin", "user.name", "DOMAIN_x"} {
		if validateUser(u) != nil {
			t.Errorf("utente %q rifiutato", u)
		}
	}
	for _, u := range []string{"-oX", "a b", "a\tb", "a\nb", "a@b", "x;y"} {
		if validateUser(u) == nil {
			t.Errorf("utente %q accettato", u)
		}
	}
}

func TestValidateKeyName(t *testing.T) {
	if ValidateKeyName("id_ed25519") != nil {
		t.Error("chiave valida rifiutata")
	}
	for _, k := range []string{"-i", "../x", `C:\x`, "a/b", ".hidden"} {
		if ValidateKeyName(k) == nil {
			t.Errorf("chiave %q accettata", k)
		}
	}
}

func TestNormalizeAndValidateServer(t *testing.T) {
	s := &Server{Name: "  web ", Protocol: "SSH", Host: " 10.0.0.1 ", Tags: []string{"prod", " ", "Prod", "web"}}
	NormalizeServer(s)
	if s.Port != 22 || s.Name != "web" || s.Protocol != "ssh" || s.Host != "10.0.0.1" {
		t.Fatalf("normalizzazione errata: %+v", s)
	}
	if len(s.Tags) != 2 {
		t.Fatalf("tag attesi 2, trovati %v", s.Tags)
	}
	if err := ValidateServer(s); err != nil {
		t.Fatal(err)
	}

	r := &Server{Name: "dc", Protocol: "rdp", Host: "dc"}
	NormalizeServer(r)
	if r.Port != 3389 {
		t.Fatalf("porta RDP predefinita = %d", r.Port)
	}

	bad := &Server{Name: "", Protocol: "gopher", Host: "-x", Port: 70000, User: "a b"}
	err := ValidateServer(bad)
	ve, ok := err.(*ValidationError)
	if !ok || len(ve.Fields) != 5 {
		t.Fatalf("attesi 5 errori di campo, ottenuto %v", err)
	}
}

func TestValidateServerRefs(t *testing.T) {
	c := &Config{Launchers: []Launcher{{ID: "putty", Protocol: "ssh"}, {ID: "mstsc", Protocol: "rdp"}}}
	if ValidateServerRefs(c, &Server{Protocol: "ssh", Launcher: "putty"}) != nil {
		t.Error("riferimento valido rifiutato")
	}
	if ValidateServerRefs(c, &Server{Protocol: "ssh", Launcher: "mstsc"}) == nil {
		t.Error("launcher di protocollo diverso accettato")
	}
	if ValidateServerRefs(c, &Server{Protocol: "ssh", Launcher: "nope"}) == nil {
		t.Error("launcher inesistente accettato")
	}
}

func TestValidateLink(t *testing.T) {
	ok := []string{
		"",
		"https://wiki.example.com/doku.php?id=server:web-01",
		"http://dokuwiki.lan/server/web-01",
		"obsidian://open?vault=Esempio.md&file=server%2Fweb-01%20note",
		"obsidian://open?vault=Esempio&file=server/web-01 note",
		"onenote:https://d.docs.live.net/x",
		"notion://www.notion.so/page",
		"ms-word:ofe|u|https://intranet/sites/it/doc.docx", // documenti Office: consentiti
	}
	for _, l := range ok {
		if err := validateLink(l); err != nil {
			t.Errorf("%q dovrebbe essere valido: %v", l, err)
		}
	}
	bad := []string{
		"javascript:alert(1)",
		"JavaScript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox",
		"file:///C:/Windows/System32/calc.exe",
		"wiki/pagina",
		"https:pagina",
		"https://x\n.example",
		"ms-msdt:/id PCWDiagnostic /skip force",
		`search-ms:query=x&crumb=location:\\attacker\share`,
		"MS-OfficeCmd:{}",
		"ms-appinstaller:?source=https://attacker/app.msix",
	}
	for _, l := range bad {
		if err := validateLink(l); err == nil {
			t.Errorf("%q dovrebbe essere rifiutato", l)
		}
	}
}

func TestMACNormalizeAndValidate(t *testing.T) {
	s := &Server{Name: "x", Protocol: ProtoSSH, Host: "h", Port: 22, MAC: " AA-BB-CC-DD-EE-01 "}
	NormalizeServer(s)
	if s.MAC != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("MAC normalizzato = %q", s.MAC)
	}
	for _, bad := range []string{"aa:bb:cc", "zz:bb:cc:dd:ee:ff", "00:00:5e:00:53:00:00:01"} {
		if validateMAC(bad) == nil {
			t.Errorf("MAC %q accettato", bad)
		}
	}
	if validateMAC("") != nil {
		t.Error("MAC vuoto rifiutato")
	}
}
