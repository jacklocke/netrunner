package nettools

import (
	"bytes"
	"errors"
	"net"
	"net/netip"
)

// magicPacket costruisce il pacchetto Wake-on-LAN: 6 byte 0xFF seguiti dal
// MAC ripetuto 16 volte.
func magicPacket(mac net.HardwareAddr) []byte {
	p := bytes.Repeat([]byte{0xFF}, 6)
	for range 16 {
		p = append(p, mac...)
	}
	return p
}

// limitedBroadcast è il broadcast generico, che non esce dalla rete locale.
var limitedBroadcast = netip.AddrFrom4([4]byte{255, 255, 255, 255})

// broadcasts restituisce 255.255.255.255 e l'indirizzo di broadcast di ogni
// rete IPv4 locale attiva (su Windows il broadcast generico esce da una sola scheda).
func broadcasts() []netip.Addr {
	out := []netip.Addr{limitedBroadcast}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			ip, mask := ipn.IP.To4(), ipn.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			var b [4]byte
			for i := range 4 {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, netip.AddrFrom4(b))
		}
	}
	return out
}

// parseBroadcast controlla l'indirizzo di broadcast indicato dall'utente: solo
// reti locali (private o link-local) o il broadcast generico, così il pacchetto
// non può essere mandato verso un indirizzo qualsiasi su Internet.
func parseBroadcast(s string) (netip.Addr, error) {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return netip.Addr{}, errors.New("indirizzo di broadcast non valido: usa un IPv4, es. 192.168.1.255")
	}
	if !a.IsPrivate() && !a.IsLinkLocalUnicast() && a != limitedBroadcast {
		return netip.Addr{}, errors.New("il broadcast deve essere di una rete locale, es. 192.168.1.255")
	}
	return a, nil
}

// WakeOnLAN invia il magic packet per mac sulla porta UDP 9 a tutti i
// broadcast locali, più extra se indicato (es. 192.168.1.255). Restituisce le
// destinazioni raggiunte.
func WakeOnLAN(mac net.HardwareAddr, extra string) ([]string, error) {
	dests := broadcasts()
	if extra != "" {
		a, err := parseBroadcast(extra)
		if err != nil {
			return nil, err
		}
		dests = append(dests, a)
	}
	pkt := magicPacket(mac)
	var sent []string
	var lastErr error
	seen := map[netip.Addr]bool{}
	for _, d := range dests {
		if seen[d] {
			continue
		}
		seen[d] = true
		c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(d, 9)))
		if err != nil {
			lastErr = err
			continue
		}
		_, err = c.Write(pkt)
		c.Close()
		if err != nil {
			lastErr = err
			continue
		}
		sent = append(sent, d.String())
	}
	if len(sent) == 0 {
		return nil, errors.New("invio non riuscito: " + errString(lastErr))
	}
	return sent, nil
}

func errString(err error) string {
	if err == nil {
		return "nessuna rete disponibile"
	}
	return err.Error()
}
