package nettools

import (
	"cmp"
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

// DNSRecord è un record trovato.
type DNSRecord struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// DNSResult è l'esito di una ricerca DNS (equivalente di nslookup).
type DNSResult struct {
	Name    string            `json:"name"`
	Server  string            `json:"server"` // "sistema" o l'indirizzo del server DNS usato
	Records []DNSRecord       `json:"records"`
	Errors  map[string]string `json:"errors,omitempty"` // errori per tipo di record (non "nessun record")
	Ms      float64           `json:"ms"`
}

// ParseDNSServer accetta "1.1.1.1", "1.1.1.1:53", "2606:4700::1111" o "[::1]:5353".
func ParseDNSServer(s string) (netip.AddrPort, error) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.AddrPortFrom(a, 53), nil
	}
	ap, err := netip.ParseAddrPort(s)
	if err != nil || ap.Port() == 0 {
		return netip.AddrPort{}, errors.New("server DNS non valido: indica un indirizzo IP, es. 1.1.1.1")
	}
	return ap, nil
}

func resolver(server string) (*net.Resolver, string, error) {
	if server == "" {
		return net.DefaultResolver, "sistema", nil
	}
	ap, err := ParseDNSServer(server)
	if err != nil {
		return nil, "", err
	}
	addr := ap.String()
	d := &net.Dialer{Timeout: 3 * time.Second}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, addr)
		},
	}, addr, nil
}

func notFound(err error) bool {
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

// LookupAll cerca tutti i record utili di name: A, AAAA, CNAME, MX, NS, TXT;
// per un indirizzo IP la ricerca inversa (PTR). server vuoto = DNS del sistema.
func LookupAll(ctx context.Context, name, server string) (*DNSResult, error) {
	res, label, err := resolver(server)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out := &DNSResult{Name: name, Server: label, Records: []DNSRecord{}, Errors: map[string]string{}}
	var mu sync.Mutex
	add := func(typ, val string) {
		mu.Lock()
		out.Records = append(out.Records, DNSRecord{typ, val})
		mu.Unlock()
	}
	fail := func(typ string, err error) {
		if err != nil && !notFound(err) {
			mu.Lock()
			out.Errors[typ] = err.Error()
			mu.Unlock()
		}
	}
	start := time.Now()
	var wg sync.WaitGroup
	if ip, err := netip.ParseAddr(name); err == nil {
		wg.Go(func() {
			names, err := res.LookupAddr(ctx, ip.String())
			fail("PTR", err)
			for _, n := range names {
				add("PTR", n)
			}
		})
	} else {
		for _, fam := range []struct{ typ, net string }{{"A", "ip4"}, {"AAAA", "ip6"}} {
			wg.Go(func() {
				ips, err := res.LookupNetIP(ctx, fam.net, name)
				fail(fam.typ, err)
				for _, ip := range ips {
					add(fam.typ, ip.Unmap().String())
				}
			})
		}
		wg.Go(func() {
			c, err := res.LookupCNAME(ctx, name)
			if err == nil && !strings.EqualFold(strings.TrimSuffix(c, "."), strings.TrimSuffix(name, ".")) {
				add("CNAME", c)
			}
		})
		wg.Go(func() {
			mx, err := res.LookupMX(ctx, name)
			fail("MX", err)
			for _, m := range mx {
				add("MX", strconv.Itoa(int(m.Pref))+" "+m.Host)
			}
		})
		wg.Go(func() {
			ns, err := res.LookupNS(ctx, name)
			fail("NS", err)
			for _, n := range ns {
				add("NS", n.Host)
			}
		})
		wg.Go(func() {
			txt, err := res.LookupTXT(ctx, name)
			fail("TXT", err)
			for _, t := range txt {
				add("TXT", t)
			}
		})
	}
	wg.Wait()
	out.Ms = netutil.Millis(time.Since(start))
	order := map[string]int{"A": 0, "AAAA": 1, "CNAME": 2, "MX": 3, "NS": 4, "TXT": 5, "PTR": 6}
	slices.SortFunc(out.Records, func(a, b DNSRecord) int {
		return cmp.Or(order[a.Type]-order[b.Type], strings.Compare(a.Value, b.Value))
	})
	if len(out.Records) == 0 && len(out.Errors) > 0 {
		var parts []string
		for t, e := range out.Errors {
			parts = append(parts, t+": "+e)
		}
		slices.Sort(parts)
		return nil, fmt.Errorf("ricerca DNS non riuscita: %s", strings.Join(parts, "; "))
	}
	return out, nil
}
