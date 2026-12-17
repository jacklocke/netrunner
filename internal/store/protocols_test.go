package store

import "testing"

func TestValidateSerialLine(t *testing.T) {
	for _, ok := range []string{"COM1", "com5", "COM123", "/dev/ttyUSB0", "/dev/tty.usbserial-1410", "/dev/cu.SLAB_USBtoUART"} {
		if err := validateSerialLine(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "COM0", "COM", "COM1234", "-COM1", "/dev/", "/dev/../x", "/dev/a/b", "/etc/passwd", "COM1 ", `\\.\COM1`} {
		if validateSerialLine(bad) == nil {
			t.Errorf("%q: accettato", bad)
		}
	}
}

func TestValidatePath(t *testing.T) {
	for _, ok := range []string{"", "/", "/ui/#/login", "/sm/en-US/#/home", "/a?b=c&d=e"} {
		if err := validatePath(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"ui", "/a b", "/a\nb", `/a"b`, "/<x>", `/a\b`} {
		if validatePath(bad) == nil {
			t.Errorf("%q: accettato", bad)
		}
	}
}

func TestNormalizeAndValidateProtocols(t *testing.T) {
	for _, p := range Protocols {
		s := &Server{Name: "x", Protocol: p, Host: "10.0.0.1"}
		switch p {
		case ProtoSerial:
			s.Host = "COM3"
		case ProtoLocal:
			s.Host = ""
		}
		s.Ping = true
		NormalizeServer(s)
		if err := ValidateServer(s); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		if p == ProtoLocal {
			if s.Port != 0 || s.Baud != 0 || s.Ping {
				t.Errorf("locale normalizzato male: %+v", s)
			}
		} else if p == ProtoSerial {
			if s.Port != 0 || s.Baud != DefaultBaud || s.Ping {
				t.Errorf("seriale normalizzata male: %+v", s)
			}
		} else if s.Port != DefaultPort(p) || s.Baud != 0 {
			t.Errorf("%s: porta %d baud %d", p, s.Port, s.Baud)
		}
	}
	// Il percorso è ammesso solo per http/https.
	s := &Server{Name: "x", Protocol: ProtoSSH, Host: "h", Path: "/x"}
	NormalizeServer(s)
	if ValidateServer(s) == nil {
		t.Error("percorso accettato per ssh")
	}
	if validateProtocol("powershell") == nil {
		t.Error("protocollo sconosciuto accettato")
	}
}

func TestPingSkipsSerial(t *testing.T) {
	c := &Config{}
	if c.PingActive(&Server{Protocol: ProtoSerial, Ping: true}) {
		t.Error("ping attivo su una seriale")
	}
}

func TestValidateLocalDir(t *testing.T) {
	for _, ok := range []string{"", `C:\Users\jack`, "c:/temp", `\\nas\share`, "/home/jack", "~", "~/src", `%USERPROFILE%\Desktop`, "$HOME/src"} {
		if err := validateLocalDir(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"-d", "Users", `C:\a;b`, `C:\a"b`, "/a|b", "/a*", "/a\nb"} {
		if validateLocalDir(bad) == nil {
			t.Errorf("%q: accettata", bad)
		}
	}
}
