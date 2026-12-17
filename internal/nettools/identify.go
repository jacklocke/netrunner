package nettools

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Porte su cui provare subito TLS (il servizio non parla per primo).
var tlsPorts = map[int]bool{
	443: true, 465: true, 636: true, 993: true, 995: true, 2083: true, 2376: true, 4443: true,
	5986: true, 6443: true, 8006: true, 8443: true, 9443: true,
}

// Algoritmi SSH di scambio chiavi resistenti ai computer quantistici (ibridi).
var sshPQKex = []string{
	"mlkem768x25519-sha256", "mlkem768nistp256-sha256", "mlkem1024nistp384-sha384",
	"sntrup761x25519-sha512", "sntrup761x25519-sha512@openssh.com",
}

const probeTimeout = 2 * time.Second

// Porte web note: il servizio non parla mai per primo, quindi si salta
// l'attesa del messaggio di benvenuto e si passa subito a HTTP.
var webPorts = map[int]bool{80: true, 81: true, 3000: true, 5000: true, 8000: true, 8008: true, 8080: true,
	8081: true, 8088: true, 8888: true, 9000: true, 9090: true}

// identify riconosce il servizio su una porta aperta. conn è la connessione
// appena aperta (viene chiusa o riusata); per le prove successive ne apre di nuove.
func identify(ctx context.Context, conn net.Conn, host, addr string, r *PortResult) {
	if webPorts[r.Port] {
		_ = conn.SetDeadline(time.Now().Add(probeTimeout + time.Second))
		if !probeHTTP(ctx, host, addr, r, conn) || r.wantsTLS {
			probeTLS(ctx, host, addr, r)
		}
		return
	}
	if tlsPorts[r.Port] {
		conn.Close()
		if !probeTLS(ctx, host, addr, r) {
			probeHTTP(ctx, host, addr, r, nil)
		}
		return
	}
	// 1. Molti servizi parlano per primi (SSH, FTP, SMTP, POP3, IMAP, MySQL, VNC).
	_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	buf := make([]byte, 4096)
	n, _ := conn.Read(buf)
	if n > 0 {
		greeting(conn, buf[:n], r)
		conn.Close()
		return
	}
	conn.Close()
	if ctx.Err() != nil {
		return
	}
	// 2. Servizi che aspettano il client.
	switch {
	case r.Port == 3389:
		probeRDP(ctx, addr, r)
	default:
		if !probeHTTP(ctx, host, addr, r, nil) || r.wantsTLS {
			// Niente HTTP in chiaro, oppure il server ha risposto "usa HTTPS"
			// (nginx: "plain HTTP request was sent to HTTPS port").
			probeTLS(ctx, host, addr, r)
		}
	}
}

func dialProbe(ctx context.Context, addr string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c, err := dialer.DialContext(ctx, "tcp", addr)
	if err == nil {
		_ = c.SetDeadline(time.Now().Add(probeTimeout + time.Second))
	}
	return c, err
}

// printable restituisce la prima riga di b ripulita dai caratteri non stampabili.
func printable(b []byte, max int) string {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	s := strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == 0xFFFD {
			return -1
		}
		return r
	}, string(line))
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max { // taglia a caratteri, non a byte: niente lettere spezzate
		s = string(r[:max]) + "…"
	}
	return s
}

// greeting interpreta il messaggio iniziale di un servizio.
func greeting(conn net.Conn, b []byte, r *PortResult) {
	text := string(b)
	switch {
	case strings.HasPrefix(text, "SSH-"):
		r.Service = "ssh"
		r.Product = printable(b, 120)
		r.OSHint = sshOSHint(r.Product)
		sshKex(conn, b, r)
	case b[0] == 0xFF: // negoziazione telnet (IAC)
		r.Service = "telnet"
	case strings.HasPrefix(text, "RFB "):
		r.Service = "vnc"
		r.Product = "VNC (" + printable(b, 20) + ")"
	case len(b) > 5 && b[4] == 0x0a && bytes.IndexByte(b[5:], 0) > 0: // handshake MySQL/MariaDB
		v := string(b[5 : 5+bytes.IndexByte(b[5:], 0)])
		r.Service = "mysql"
		r.Product = "MySQL " + v
		if strings.Contains(strings.ToLower(v), "mariadb") {
			r.Product = "MariaDB " + strings.TrimPrefix(v, "5.5.5-")
		}
	case strings.HasPrefix(text, "+OK"):
		r.Service, r.Product = "pop3", printable(b[3:], 100)
	case strings.HasPrefix(text, "* OK"):
		r.Service, r.Product = "imap", printable(b[4:], 100)
	case strings.HasPrefix(text, "220"):
		line := printable(b, 120)
		r.Product = strings.TrimSpace(strings.TrimLeft(line[3:], "- "))
		switch {
		case strings.Contains(strings.ToUpper(line), "FTP") || r.Port == 21:
			r.Service = "ftp"
		case strings.Contains(strings.ToUpper(line), "SMTP") || strings.Contains(line, "ESMTP") || r.Port == 25 || r.Port == 587:
			r.Service = "smtp"
		}
		if strings.Contains(line, "Microsoft") {
			r.OSHint = "Windows"
		}
	default:
		r.Detail = printable(b, 120)
	}
}

func sshOSHint(banner string) string {
	b := strings.ToLower(banner)
	switch {
	case strings.Contains(b, "for_windows") || strings.Contains(b, "windows"):
		return "Windows"
	case strings.Contains(b, "ubuntu"):
		return "Linux (Ubuntu)"
	case strings.Contains(b, "raspbian"):
		return "Linux (Raspberry Pi OS)"
	case strings.Contains(b, "debian"):
		return "Linux (Debian)"
	case strings.Contains(b, "freebsd"):
		return "FreeBSD"
	case strings.Contains(b, "rosssh"):
		return "MikroTik RouterOS"
	case strings.Contains(b, "dropbear"):
		return "Linux embedded (Dropbear: router, NAS, dispositivo)"
	case strings.Contains(b, "cisco"):
		return "Apparato Cisco"
	}
	return ""
}

// sshKex si presenta al server SSH e ne legge il messaggio KEXINIT (in chiaro)
// per sapere quali scambi di chiavi offre, in particolare quelli post-quantum.
func sshKex(conn net.Conn, first []byte, r *PortResult) {
	// Il KEXINIT del server può essere già arrivato dopo il banner.
	_, rest, _ := bytes.Cut(first, []byte("\n"))
	if _, err := io.WriteString(conn, "SSH-2.0-NetRunner_scan\r\n"); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Now().Add(probeTimeout))
	data := append([]byte{}, rest...)
	buf := make([]byte, 4096)
	for len(data) < 5 || len(data) < 4+int(binary.BigEndian.Uint32(data)) {
		if len(data) >= 4 && binary.BigEndian.Uint32(data) > 35000 {
			return
		}
		n, err := conn.Read(buf)
		data = append(data, buf[:n]...)
		if err != nil {
			break
		}
	}
	kex, ok := parseKexInit(data)
	if !ok {
		return
	}
	r.kexKnown = true
	var pq []string
	for _, k := range kex {
		for _, p := range sshPQKex {
			if k == p {
				pq = append(pq, strings.TrimSuffix(k, "@openssh.com"))
			}
		}
	}
	if len(pq) > 0 {
		r.PQ = "SSH offre " + strings.Join(pq, ", ")
	}
}

// parseKexInit estrae dal primo pacchetto SSH l'elenco degli scambi di chiavi.
func parseKexInit(p []byte) ([]string, bool) {
	if len(p) < 5 {
		return nil, false
	}
	plen := int(binary.BigEndian.Uint32(p))
	if plen < 2 || len(p) < 4+plen {
		return nil, false
	}
	pad := int(p[4])
	if 1+pad > plen {
		return nil, false
	}
	payload := p[5 : 4+plen-pad]
	if len(payload) < 21 || payload[0] != 20 { // SSH_MSG_KEXINIT + cookie di 16 byte
		return nil, false
	}
	n := int(binary.BigEndian.Uint32(payload[17:21]))
	if 21+n > len(payload) {
		return nil, false
	}
	return strings.Split(string(payload[21:21+n]), ","), true
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// probeHTTP invia una richiesta GET; se conn è nil apre una nuova connessione.
// Restituisce false se il servizio non risponde in HTTP.
func probeHTTP(ctx context.Context, host, addr string, r *PortResult, conn net.Conn) bool {
	if conn == nil {
		c, err := dialProbe(ctx, addr)
		if err != nil {
			return false
		}
		conn = c
	}
	defer conn.Close()
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.Host = host
	req.Header.Set("User-Agent", "NetRunner")
	req.Header.Set("Connection", "close")
	if err := req.Write(conn); err != nil {
		return false
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	r.Service = "http"
	if r.TLS != nil {
		r.Service = "https"
	}
	r.wantsTLS = r.TLS == nil && resp.StatusCode == http.StatusBadRequest &&
		strings.Contains(strings.ToUpper(string(body)), "HTTPS")
	server := resp.Header.Get("Server")
	if p := resp.Header.Get("X-Powered-By"); p != "" {
		server = strings.TrimSpace(server + " " + p)
	}
	r.Product = printable([]byte(server), 80)
	detail := resp.Status
	if m := titleRe.FindSubmatch(body); m != nil {
		if t := printable([]byte(html.UnescapeString(strings.Join(strings.Fields(string(m[1])), " "))), 100); t != "" {
			detail = "«" + t + "» · " + detail
		}
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		detail += " → " + printable([]byte(loc), 80)
	}
	r.Detail = detail
	if strings.Contains(server, "Microsoft-IIS") || strings.Contains(server, "Microsoft-HTTPAPI") {
		r.OSHint = "Windows"
	}
	return true
}

// probeTLS fa l'handshake TLS e, se riesce, prova HTTP sopra TLS.
func probeTLS(ctx context.Context, host, addr string, r *PortResult) bool {
	c, err := dialProbe(ctx, addr)
	if err != nil {
		return false
	}
	tc := tls.Client(c, inspectConfig(host))
	if err := tc.HandshakeContext(ctx); err != nil {
		c.Close()
		return false
	}
	r.TLS = brief(tc.ConnectionState())
	if r.TLS.PQ {
		r.PQ = "TLS usa " + r.TLS.KeyExchange
	}
	if !probeHTTP(ctx, host, addr, r, tc) {
		tc.Close()
		if r.Service == "" {
			r.Service = "tls"
		}
		r.Detail = "TLS " + r.TLS.Subject
	}
	return true
}

// probeRDP invia la richiesta di connessione RDP (X.224) e legge il protocollo
// di sicurezza scelto dal server.
func probeRDP(ctx context.Context, addr string, r *PortResult) {
	c, err := dialProbe(ctx, addr)
	if err != nil {
		return
	}
	defer c.Close()
	req := []byte{
		0x03, 0x00, 0x00, 0x13, // TPKT, lunghezza 19
		0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00, // X.224 Connection Request
		0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00, // RDP_NEG_REQ: TLS | CredSSP
	}
	if _, err := c.Write(req); err != nil {
		return
	}
	resp := make([]byte, 19)
	n, _ := io.ReadAtLeast(c, resp, 11)
	if n < 11 || resp[0] != 0x03 {
		return
	}
	r.Service = "rdp"
	r.Product = "Remote Desktop"
	r.OSHint = "Windows (o xrdp)"
	if n >= 19 && resp[11] == 0x02 {
		switch binary.LittleEndian.Uint32(resp[15:19]) {
		case 2, 8:
			r.Detail = "autenticazione di rete (NLA) richiesta"
		case 1:
			r.Detail = "TLS senza NLA"
		case 0:
			r.Detail = "sicurezza RDP classica, senza TLS"
		}
	}
}
