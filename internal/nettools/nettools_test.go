package nettools

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParsePorts(t *testing.T) {
	p, err := ParsePorts("443, 22 8000-8002;22")
	if err != nil || !slices.Equal(p, []int{22, 443, 8000, 8001, 8002}) {
		t.Fatalf("ParsePorts = %v, %v", p, err)
	}
	if p, _ := ParsePorts("common"); len(p) < 50 || !slices.Contains(p, 22) || !slices.Contains(p, 3389) {
		t.Fatalf("preset common: %v", p)
	}
	for _, bad := range []string{"", "0", "70000", "abc", "90-80", "1-6000", "-22"} {
		if _, err := ParsePorts(bad); err == nil {
			t.Errorf("ParsePorts(%q) accettato", bad)
		}
	}
}

// kexInitPacket costruisce un pacchetto SSH_MSG_KEXINIT con gli scambi indicati.
func kexInitPacket(kex string) []byte {
	payload := []byte{20}
	payload = append(payload, make([]byte, 16)...)
	payload = binary.BigEndian.AppendUint32(payload, uint32(len(kex)))
	payload = append(payload, kex...)
	pad := 4
	pkt := binary.BigEndian.AppendUint32(nil, uint32(1+len(payload)+pad))
	pkt = append(pkt, byte(pad))
	pkt = append(pkt, payload...)
	return append(pkt, make([]byte, pad)...)
}

func TestParseKexInit(t *testing.T) {
	kex, ok := parseKexInit(kexInitPacket("mlkem768x25519-sha256,curve25519-sha256"))
	if !ok || !slices.Equal(kex, []string{"mlkem768x25519-sha256", "curve25519-sha256"}) {
		t.Fatalf("parseKexInit = %v %v", kex, ok)
	}
	if _, ok := parseKexInit([]byte{0, 0, 0, 200, 1}); ok {
		t.Fatal("pacchetto troncato accettato")
	}
}

// serve avvia un servizio TCP finto su localhost e ne restituisce la porta.
func serve(t *testing.T, handle func(net.Conn)) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); handle(c) }()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

func TestScanIdentifies(t *testing.T) {
	sshPort := serve(t, func(c net.Conn) {
		_, _ = c.Write([]byte("SSH-2.0-OpenSSH_9.9p1 Ubuntu-3ubuntu13\r\n"))
		_, _ = c.Write(kexInitPacket("mlkem768x25519-sha256,sntrup761x25519-sha512@openssh.com,curve25519-sha256"))
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, _ = c.Read(make([]byte, 100))
	})
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "nginx/1.24.0")
		_, _ = w.Write([]byte("<html><head><title> Pannello &amp; test </title></head></html>"))
	}))
	defer web.Close()
	webPort := web.Listener.Addr().(*net.TCPAddr).Port
	closed := freePort(t)

	var got = map[int]PortResult{}
	var done ScanEvent
	err := Scan(context.Background(), ScanOptions{Host: "127.0.0.1", Ports: []int{sshPort, webPort, closed}, All: true, Identify: true},
		func(ev ScanEvent) {
			switch ev.Type {
			case "port":
				got[ev.Port.Port] = *ev.Port
			case "done":
				done = ev
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	s := got[sshPort]
	if s.State != portOpen || s.Service != "ssh" || !strings.Contains(s.Product, "OpenSSH_9.9p1") || s.OSHint != "Linux (Ubuntu)" {
		t.Errorf("ssh: %+v", s)
	}
	if !strings.Contains(s.PQ, "mlkem768x25519-sha256") || !strings.Contains(s.PQ, "sntrup761x25519-sha512") {
		t.Errorf("post-quantum SSH non rilevato: %q", s.PQ)
	}
	h := got[webPort]
	if h.Service != "http" || h.Product != "nginx/1.24.0" || !strings.Contains(h.Detail, "«Pannello & test»") {
		t.Errorf("http: %+v", h)
	}
	if got[closed].State != portClosed { // sul loopback il rifiuto arriva sempre
		t.Errorf("porta chiusa: %+v", got[closed])
	}
	if done.Open != 2 {
		t.Errorf("riassunto: %+v", done)
	}
	sum := strings.Join(done.Summary, "\n")
	for _, want := range []string{"Linux (Ubuntu)", "nginx/1.24.0", "Post-quantum: " + strconv.Itoa(sshPort)} {
		if !strings.Contains(sum, want) {
			t.Errorf("riassunto senza %q:\n%s", want, sum)
		}
	}
}

func TestScanTLSAndInspect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<title>sicuro</title>"))
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port

	// Nella scansione: una porta non nota prova prima HTTP, poi TLS.
	var r PortResult
	err := Scan(context.Background(), ScanOptions{Host: "127.0.0.1", Ports: []int{port}, Identify: true},
		func(ev ScanEvent) {
			if ev.Type == "port" {
				r = *ev.Port
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if r.TLS == nil || r.Service != "https" || !strings.Contains(r.Detail, "sicuro") {
		t.Fatalf("https non riconosciuto: %+v", r)
	}

	// Controllo completo: il server di test Go usa lo scambio ibrido ML-KEM,
	// il certificato è autofirmato (non valido) e con firma classica.
	rep, err := InspectTLS(context.Background(), "127.0.0.1", port)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.KexPQ || !strings.Contains(rep.KeyExchange, "MLKEM") {
		t.Errorf("scambio chiavi post-quantum non rilevato: %s", rep.KeyExchange)
	}
	if rep.Valid || rep.VerifyError == "" {
		t.Errorf("certificato di test accettato come valido")
	}
	if rep.CertPQ || len(rep.PQ) != 2 || !strings.Contains(rep.PQ[1], "classica") {
		t.Errorf("valutazione post-quantum del certificato: %v", rep.PQ)
	}
	if len(rep.Chain) == 0 || rep.Chain[0].SHA256 == "" {
		t.Errorf("catena: %+v", rep.Chain)
	}
}

func TestProbeRDP(t *testing.T) {
	port := serve(t, func(c net.Conn) {
		_, _ = c.Read(make([]byte, 19))
		// Connection Confirm con RDP_NEG_RSP, protocollo 2 (CredSSP/NLA).
		_, _ = c.Write([]byte{0x03, 0x00, 0x00, 0x13, 0x0e, 0xd0, 0, 0, 0x12, 0x34, 0, 0x02, 0x00, 0x08, 0x00, 0x02, 0, 0, 0})
	})
	r := PortResult{Port: 3389}
	probeRDP(context.Background(), net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), &r)
	if r.Service != "rdp" || !strings.Contains(r.Detail, "NLA") {
		t.Fatalf("rdp: %+v", r)
	}
}

func TestWakeOnLANPacket(t *testing.T) {
	p := magicPacket(net.HardwareAddr{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF})
	if len(p) != 102 || p[0] != 0xFF || p[5] != 0xFF || p[6] != 0xAA || p[101] != 0xFF || p[96] != 0xAA {
		t.Fatalf("magic packet errato: % x", p)
	}
}

func TestParseBroadcast(t *testing.T) {
	for _, ok := range []string{"192.168.1.255", "10.255.255.255", "172.16.3.255", "169.254.255.255", "255.255.255.255"} {
		if _, err := parseBroadcast(ok); err != nil {
			t.Errorf("%s rifiutato: %v", ok, err)
		}
	}
	for _, bad := range []string{"8.8.8.8", "1.2.3.255", "fe80::1", "x", ""} {
		if _, err := parseBroadcast(bad); err == nil {
			t.Errorf("%q accettato", bad)
		}
	}
}

func TestPrintableRunes(t *testing.T) {
	if got := printable([]byte("\u00e0\u00e8\u00ec\u00f2\u00f9\x01\u00e0\u00e8\u00ec\u00f2\u00f9"), 7); got != "\u00e0\u00e8\u00ec\u00f2\u00f9\u00e0\u00e8\u2026" {
		t.Fatalf("printable = %q", got)
	}
}

func TestScanSlots(t *testing.T) {
	scanSlots <- struct{}{}
	scanSlots <- struct{}{}
	defer func() { <-scanSlots; <-scanSlots }()
	err := Scan(context.Background(), ScanOptions{Host: "127.0.0.1", Ports: []int{1}}, func(ScanEvent) {})
	if err == nil || !strings.Contains(err.Error(), "due scansioni") {
		t.Fatalf("terza scansione accettata: %v", err)
	}
	if _, err := acquireScanSlot(); err == nil {
		t.Fatal("posto concesso con due scansioni in corso")
	}
}

func TestTraceCommand(t *testing.T) {
	exe, args, err := traceCommand("example.com", false, "windows")
	if err != nil || !strings.HasSuffix(exe, filepath.Join("System32", "tracert.exe")) || args[0] != "-d" || args[len(args)-1] != "example.com" {
		t.Fatalf("windows: %s %v %v", exe, args, err)
	}
	if _, args, _ := traceCommand("example.com", true, "windows"); slices.Contains(args, "-d") {
		t.Fatalf("con la risoluzione dei nomi non serve -d: %v", args)
	}
}

func TestParseDNSServer(t *testing.T) {
	for in, want := range map[string]string{"1.1.1.1": "1.1.1.1:53", "1.1.1.1:5353": "1.1.1.1:5353", "2606:4700::1111": "[2606:4700::1111]:53"} {
		if ap, err := ParseDNSServer(in); err != nil || ap.String() != want {
			t.Errorf("ParseDNSServer(%q) = %v, %v", in, ap, err)
		}
	}
	for _, bad := range []string{"dns.google", "1.1.1.1:0", "-1.1.1.1"} {
		if _, err := ParseDNSServer(bad); err == nil {
			t.Errorf("server DNS %q accettato", bad)
		}
	}
}

func TestValidateNmapTarget(t *testing.T) {
	for in, wantNet := range map[string]bool{"example.com": false, "10.0.0.1": false, "192.168.1.0/24": true, "10.0.0.0/16": true, "fd00::/120": true} {
		if network, err := ValidateNmapTarget(in); err != nil || network != wantNet {
			t.Errorf("ValidateNmapTarget(%q) = %v, %v", in, network, err)
		}
	}
	for _, bad := range []string{"", "-sV", "10.0.0.0/8", "fd00::/64", "10.0.0.0/33", "a b", "10.0.0.1 -oN x", "--script=x"} {
		if _, err := ValidateNmapTarget(bad); err == nil {
			t.Errorf("destinazione %q accettata", bad)
		}
	}
}

func TestNmapProfiles(t *testing.T) {
	if _, ok := NmapProfileByID("nope"); ok {
		t.Fatal("profilo sconosciuto accettato")
	}
	for _, id := range []string{"discovery", "quick", "deep", "vuln", "udp"} {
		p, ok := NmapProfileByID(id)
		if !ok {
			t.Fatalf("profilo %q mancante", id)
		}
		if id == "discovery" && len(p.SingleHostArgs) != 0 {
			t.Errorf("la discovery non deve saltare il ping: %v", p.SingleHostArgs)
		}
		if id != "discovery" && !slices.Contains(p.SingleHostArgs, "-Pn") {
			t.Errorf("%s: su un solo host serve -Pn", id)
		}
	}
	if nmapHint("You requested a scan type which requires root privileges.") == nil || nmapHint("PORT STATE SERVICE") != nil {
		t.Fatal("nmapHint")
	}
	if nmapHint("WARNING: Could not import all necessary Npcap functions.") == nil || nmapHint("dnet: Failed to open device eth0") == nil {
		t.Error("errore di Npcap non riconosciuto")
	}
	for _, l := range []string{"Nmap scan report for npcap.example.com (10.0.0.1)", "8080/tcp open http Npcap download page"} {
		if err := nmapHint(l); err != nil {
			t.Errorf("%q scambiata per un errore: %v", l, err)
		}
	}
}

// Il test rilancia se stesso come programma esterno che stampa una riga lunga
// NR_TEST_LINE byte e poi "fine".
func TestRunLinesLongLine(t *testing.T) {
	if n, _ := strconv.Atoi(os.Getenv("NR_TEST_LINE")); n > 0 {
		fmt.Println(strings.Repeat("x", n))
		fmt.Println("fine")
		os.Exit(0)
	}
	run := func(n int) (longest int, last string, err error) {
		t.Setenv("NR_TEST_LINE", strconv.Itoa(n))
		err = runLines(context.Background(), os.Args[0], []string{"-test.run=^TestRunLinesLongLine$"}, func(l string) {
			longest, last = max(longest, len(l)), l
		}, nil)
		return longest, last, err
	}
	if longest, last, err := run(200_000); err != nil || longest != 200_000 || last != "fine" {
		t.Fatalf("riga di 200000 byte: letti %d, ultima %.20q, errore %v", longest, last, err)
	}
	if _, _, err := run(2 * maxLine); err == nil || !strings.Contains(err.Error(), "incompleto") {
		t.Fatalf("riga oltre il limite non segnalata: %v", err)
	}
}

// I profili mostrati dall'interfaccia (NMAP_PROFILES) devono avere gli stessi
// argomenti di quelli eseguiti.
func TestNmapProfilesMatchUI(t *testing.T) {
	js, err := os.ReadFile(filepath.Join("..", "..", "web", "app", "net.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range nmapProfiles {
		_, entry, _ := strings.Cut(string(js), `{ id: "`+p.ID+`", label:`)
		entry, _, _ = strings.Cut(entry, "\n")
		want := `args: "` + strings.Join(p.Args, " ") + `",`
		if len(p.SingleHostArgs) > 0 {
			want += ` singleHost: "` + strings.Join(p.SingleHostArgs, " ") + `",`
		}
		if !strings.HasSuffix(entry, want) {
			t.Errorf("%s: in net.js c'è %q, atteso %q", p.ID, entry, want)
		}
	}
}
