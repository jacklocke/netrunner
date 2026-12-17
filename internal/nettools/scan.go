package nettools

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jacklocke/netrunner/internal/netutil"
)

// Stati di una porta.
const (
	portOpen     = "open"     // la connessione riesce
	portClosed   = "closed"   // l'host risponde rifiutando (RST)
	portFiltered = "filtered" // nessuna risposta: firewall o host spento
)

// PortResult descrive una porta controllata.
type PortResult struct {
	Port    int       `json:"port"`
	State   string    `json:"state"`
	Ms      float64   `json:"ms,omitempty"`      // tempo di connessione
	Service string    `json:"service,omitempty"` // servizio riconosciuto o tipico della porta
	Product string    `json:"product,omitempty"` // es. "OpenSSH_9.6p1 Ubuntu-3ubuntu13", "nginx/1.24.0"
	Detail  string    `json:"detail,omitempty"`  // es. titolo della pagina, messaggio di benvenuto
	TLS     *TLSBrief `json:"tls,omitempty"`
	PQ      string    `json:"pq,omitempty"`     // algoritmi post-quantum offerti (SSH) o usati (TLS)
	OSHint  string    `json:"osHint,omitempty"` // indizio sul sistema operativo

	kexKnown bool // per SSH: elenco degli scambi di chiavi letto dal server
	wantsTLS bool // per HTTP: il server ha risposto che serve HTTPS
}

// ScanEvent è un aggiornamento della scansione, inviato man mano.
type ScanEvent struct {
	Type      string      `json:"type"` // start | port | progress | done | error
	IP        string      `json:"ip,omitempty"`
	Total     int         `json:"total"`
	Done      int         `json:"done"`
	Port      *PortResult `json:"port,omitempty"`
	Open      int         `json:"open"`
	Closed    int         `json:"closed"`
	Filtered  int         `json:"filtered"`
	Summary   []string    `json:"summary,omitempty"`
	ElapsedMs int64       `json:"elapsedMs,omitempty"`
	Error     string      `json:"error,omitempty"`
}

// ScanOptions configura una scansione.
type ScanOptions struct {
	Host        string
	Ports       []int
	All         bool          // riporta anche le porte chiuse e filtrate (es. controllo di una sola porta)
	Identify    bool          // prova a riconoscere i servizi sulle porte aperte
	Concurrency int           // connessioni contemporanee (predefinito 150)
	Timeout     time.Duration // attesa massima per porta (predefinito 2,5 s)
}

var dialer net.Dialer

// scanSlots limita le scansioni contemporanee, nmap compreso (ognuna apre molte
// connessioni).
var scanSlots = make(chan struct{}, 2)

// acquireScanSlot occupa uno dei posti di scanSlots, da liberare con release.
func acquireScanSlot() (release func(), err error) {
	select {
	case scanSlots <- struct{}{}:
		return func() { <-scanSlots }, nil
	default:
		return nil, errors.New("ci sono già due scansioni in corso: attendi che finiscano o interrompile")
	}
}

// Resolve restituisce l'indirizzo da usare per host (preferendo IPv4).
func Resolve(ctx context.Context, host string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return a, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("impossibile risolvere %s: %w", host, err)
	}
	if i := slices.IndexFunc(ips, netip.Addr.Is4); i >= 0 {
		return ips[i], nil
	}
	return ips[0].Unmap(), nil
}

// Scan controlla le porte indicate e chiama emit per ogni evento. Le chiamate
// a emit non sono mai concorrenti. Si ferma quando ctx viene annullato.
func Scan(ctx context.Context, o ScanOptions, emit func(ScanEvent)) error {
	if o.Concurrency <= 0 {
		o.Concurrency = 150
	}
	if o.Timeout <= 0 {
		o.Timeout = 2500 * time.Millisecond
	}
	release, err := acquireScanSlot()
	if err != nil {
		return err
	}
	defer release()
	start := time.Now()
	ip, err := Resolve(ctx, o.Host)
	if err != nil {
		return err
	}
	var mu sync.Mutex
	send := func(ev ScanEvent) { mu.Lock(); emit(ev); mu.Unlock() }
	send(ScanEvent{Type: "start", IP: ip.String(), Total: len(o.Ports)})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		open           []PortResult
		closed, filter int
		done           int
		blocked        error
	)
	sem := make(chan struct{}, o.Concurrency)
	var wg sync.WaitGroup
	lastProgress := time.Now()
	for _, port := range o.Ports {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-sem }()
			r := probePort(ctx, o, ip, port)
			mu.Lock()
			defer mu.Unlock()
			done++
			switch r.State {
			case portOpen:
				open = append(open, r)
			case portClosed:
				closed++
			case portFiltered:
				filter++
			case "blocked":
				if blocked == nil {
					blocked = errors.New(netutil.BlockedMessage)
					cancel()
				}
				return
			}
			if ctx.Err() == nil && (r.State == portOpen || o.All) {
				emit(ScanEvent{Type: "port", Port: &r})
			}
			if time.Since(lastProgress) > 300*time.Millisecond || done == len(o.Ports) {
				lastProgress = time.Now()
				emit(ScanEvent{Type: "progress", Done: done, Total: len(o.Ports)})
			}
		})
	}
	wg.Wait()
	if blocked != nil {
		return blocked
	}
	if ctx.Err() != nil && done < len(o.Ports) {
		return errors.New("scansione interrotta")
	}
	slices.SortFunc(open, func(a, b PortResult) int { return a.Port - b.Port })
	send(ScanEvent{Type: "done", Open: len(open), Closed: closed, Filtered: filter,
		Summary: summarize(open), ElapsedMs: time.Since(start).Milliseconds()})
	return nil
}

func probePort(ctx context.Context, o ScanOptions, ip netip.Addr, port int) PortResult {
	r := PortResult{Port: port, Service: serviceName(port)}
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(port))
	dctx, cancel := context.WithTimeout(ctx, o.Timeout)
	t0 := time.Now()
	conn, err := dialer.DialContext(dctx, "tcp", addr)
	cancel()
	if err != nil {
		switch {
		case netutil.IsLocallyBlocked(err):
			r.State = "blocked"
		case isRefused(err):
			r.State = portClosed
		default:
			r.State = portFiltered
		}
		return r
	}
	r.State = portOpen
	r.Ms = netutil.Millis(time.Since(t0))
	if o.Identify {
		identify(ctx, conn, o.Host, addr, &r)
	} else {
		conn.Close()
	}
	return r
}

// summarize ricava dalle porte aperte un riassunto leggibile: sistema
// probabile, servizi principali, post-quantum.
func summarize(open []PortResult) []string {
	var out []string
	// Sistema operativo: prima gli indizi diretti (banner), poi le porte tipiche.
	hints := map[string][]string{}
	var order []string
	for _, r := range open {
		if r.OSHint != "" {
			if _, ok := hints[r.OSHint]; !ok {
				order = append(order, r.OSHint)
			}
			hints[r.OSHint] = append(hints[r.OSHint], fmt.Sprintf("%s %d", orDash(r.Service), r.Port))
		}
	}
	var winPorts []string
	for _, r := range open {
		switch r.Port {
		case 135, 139, 445, 3389, 5985, 5986:
			winPorts = append(winPorts, strconv.Itoa(r.Port))
		}
	}
	for _, os := range order {
		out = append(out, "Sistema probabile: "+os+" (da "+strings.Join(hints[os], ", ")+")")
	}
	if len(order) == 0 && len(winPorts) > 0 {
		out = append(out, "Sistema probabile: Windows (porte "+strings.Join(winPorts, ", ")+")")
	}
	if len(order) == 0 && len(winPorts) == 0 && len(open) > 0 {
		out = append(out, "Sistema: non riconosciuto dai servizi esposti")
	}
	// Servizi con un prodotto riconosciuto.
	var prods []string
	for _, r := range open {
		if r.Product != "" {
			prods = append(prods, fmt.Sprintf("%d %s", r.Port, r.Product))
		}
	}
	if len(prods) > 0 {
		out = append(out, "Software: "+strings.Join(prods, " · "))
	}
	// Accesso remoto esposto.
	var remote []string
	for _, r := range open {
		switch r.Service {
		case "ssh", "ssh-alt", "rdp", "telnet", "vnc", "vnc-1", "winrm", "winrm-https":
			remote = append(remote, fmt.Sprintf("%s (%d)", r.Service, r.Port))
		}
	}
	if len(remote) > 0 {
		out = append(out, "Accesso remoto: "+strings.Join(remote, ", "))
	}
	for _, r := range open {
		if r.Service == "telnet" {
			out = append(out, "Attenzione: telnet trasmette le password in chiaro")
			break
		}
	}
	// Post-quantum.
	var pq, classic []string
	for _, r := range open {
		switch {
		case r.PQ != "":
			pq = append(pq, fmt.Sprintf("%d %s", r.Port, r.PQ))
		case r.kexKnown || r.TLS != nil:
			classic = append(classic, strconv.Itoa(r.Port))
		}
	}
	if len(pq) > 0 {
		out = append(out, "Post-quantum: "+strings.Join(pq, " · "))
	}
	if len(classic) > 0 {
		out = append(out, "Senza scambio chiavi post-quantum: porte "+strings.Join(classic, ", "))
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "porta"
	}
	return s
}
