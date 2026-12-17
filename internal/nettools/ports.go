// Package nettools contiene gli strumenti di rete di NetRunner: scansione delle
// porte con riconoscimento dei servizi, DNS, traceroute, profili nmap,
// certificati TLS e Wake-on-LAN. Tutto gira con i permessi dell'utente: il
// pacchetto apre solo normali connessioni TCP/UDP, e i pacchetti "raw" sono
// compito dei programmi esterni (mtr, traceroute, nmap).
package nettools

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jacklocke/netrunner/internal/store"
)

// maxPorts è il numero massimo di porte per una scansione.
const maxPorts = 5000

// serviceNames associa le porte più note al servizio che di solito le usa.
var serviceNames = map[int]string{
	21: "ftp", 22: "ssh", 23: "telnet", 25: "smtp", 53: "dns", 80: "http", 81: "http-alt",
	88: "kerberos", 110: "pop3", 111: "rpcbind", 135: "msrpc", 139: "netbios-ssn", 143: "imap",
	389: "ldap", 443: "https", 445: "smb", 465: "smtps", 515: "printer", 548: "afp", 587: "submission",
	631: "ipp", 636: "ldaps", 873: "rsync", 993: "imaps", 995: "pop3s", 1080: "socks",
	1194: "openvpn", 1433: "mssql", 1521: "oracle", 1723: "pptp", 1883: "mqtt", 2049: "nfs",
	2082: "cpanel", 2083: "cpanel-ssl", 2222: "ssh-alt", 2375: "docker", 2376: "docker-tls",
	2379: "etcd", 3000: "http-alt", 3128: "squid", 3268: "ldap-gc", 3306: "mysql", 3389: "rdp",
	3690: "svn", 4443: "https-alt", 5000: "http-alt", 5060: "sip", 5222: "xmpp", 5432: "postgresql",
	5601: "kibana", 5672: "amqp", 5900: "vnc", 5901: "vnc-1", 5985: "winrm", 5986: "winrm-https",
	6379: "redis", 6443: "kubernetes", 7001: "weblogic", 8000: "http-alt", 8006: "proxmox",
	8008: "http-alt", 8080: "http-proxy", 8081: "http-alt", 8086: "influxdb", 8088: "http-alt",
	8123: "home-assistant", 8200: "vault", 8443: "https-alt", 8888: "http-alt", 9000: "http-alt",
	9090: "http-alt", 9100: "jetdirect", 9200: "elasticsearch", 9443: "https-alt", 10000: "webmin",
	10050: "zabbix-agent", 10051: "zabbix", 11211: "memcached", 15672: "rabbitmq",
	25565: "minecraft", 27017: "mongodb", 32400: "plex",
}

// Preset di porte selezionabili dall'interfaccia.
var presets = map[string]func() []int{
	// Le porte note dell'elenco: servizi web, posta, database, accesso remoto.
	"common": func() []int {
		return slices.Sorted(maps.Keys(serviceNames))
	},
	// Solo l'accesso remoto e i pannelli di gestione.
	"admin": func() []int {
		return []int{22, 23, 80, 443, 2222, 3389, 5900, 5901, 5985, 5986, 8006, 8443, 9090, 10000}
	},
}

// serviceName restituisce il nome del servizio di solito associato alla porta.
func serviceName(port int) string { return serviceNames[port] }

// ParsePorts interpreta l'elenco delle porte: un preset ("common", "admin")
// oppure numeri e intervalli separati da virgole o spazi, es. "22,80,8000-8100".
func ParsePorts(spec string) ([]int, error) {
	spec = strings.TrimSpace(spec)
	if f, ok := presets[spec]; ok {
		return f(), nil
	}
	if spec == "" {
		return nil, errors.New("indica le porte, es. 22,80,443 o 8000-8100")
	}
	seen := map[int]bool{}
	var out []int
	add := func(p int) error {
		if store.ValidatePort(p) != nil {
			return fmt.Errorf("porta fuori intervallo: %d", p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
		if len(out) > maxPorts {
			return fmt.Errorf("troppe porte: al massimo %d per scansione", maxPorts)
		}
		return nil
	}
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			return nil, fmt.Errorf("porta non valida: %q", part)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil || b < a {
				return nil, fmt.Errorf("intervallo non valido: %q", part)
			}
			if b-a >= maxPorts {
				return nil, fmt.Errorf("troppe porte: al massimo %d per scansione", maxPorts)
			}
		}
		for p := a; p <= b; p++ {
			if err := add(p); err != nil {
				return nil, err
			}
		}
	}
	slices.Sort(out)
	return out, nil
}
