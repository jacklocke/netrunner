package nettools

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jacklocke/netrunner/internal/store"
)

// NmapProfile è uno dei profili di scansione nmap offerti dal pannello di rete.
// Gli argomenti sono fissi: dall'esterno arrivano solo il nome del profilo e la
// destinazione (validata). Gli stessi profili, con la descrizione, sono in
// web/app/net.js (NMAP_PROFILES): vanno cambiati insieme.
type NmapProfile struct {
	ID   string
	Args []string
	// SingleHostArgs si aggiungono quando la destinazione è un solo host e non
	// una rete: -Pn salta la verifica "host attivo", che con un firewall che
	// blocca il ping farebbe credere l'host spento.
	SingleHostArgs []string
}

var nmapProfiles = []NmapProfile{
	// Host discovery: solo chi risponde, nessuna porta.
	{ID: "discovery", Args: []string{"-sn", "-T4"}},
	// Quick recon: le 100 porte TCP più comuni, con una versione leggera dei servizi.
	{ID: "quick", Args: []string{"-T4", "-F", "-sV", "--version-light", "--open", "--stats-every", "15s"}, SingleHostArgs: []string{"-Pn"}},
	// Deep enumeration: tutte le 65535 porte TCP, versioni e script NSE predefiniti.
	{ID: "deep", Args: []string{"-T4", "-p-", "-sV", "-sC", "--open", "-v", "--stats-every", "30s"}, SingleHostArgs: []string{"-Pn"}},
	// Vulnerability scan: script NSE della categoria "vuln" sulle 1000 porte comuni.
	{ID: "vuln", Args: []string{"-T4", "-sV", "--script", "vuln", "--stats-every", "30s"}, SingleHostArgs: []string{"-Pn"}},
	// UDP scan: le 100 porte UDP più comuni (richiede privilegi elevati).
	{ID: "udp", Args: []string{"-sU", "-T4", "--top-ports", "100", "--max-retries", "2", "--open", "--stats-every", "30s"}, SingleHostArgs: []string{"-Pn"}},
}

// NmapProfileByID restituisce il profilo con quell'id.
func NmapProfileByID(id string) (NmapProfile, bool) {
	for _, p := range nmapProfiles {
		if p.ID == id {
			return p, true
		}
	}
	return NmapProfile{}, false
}

// ValidateNmapTarget accetta un host o IP (come gli altri strumenti) oppure una
// rete in notazione CIDR, non più grande di /16 in IPv4 e /112 in IPv6.
// Restituisce true se la destinazione è una rete.
func ValidateNmapTarget(target string) (network bool, err error) {
	if !strings.Contains(target, "/") {
		return false, store.ValidateHost(target)
	}
	pfx, err := netip.ParsePrefix(target)
	if err != nil {
		return true, errors.New("rete non valida: usa la notazione CIDR, es. 192.168.1.0/24")
	}
	minBits := 16
	if pfx.Addr().Is6() {
		minBits = 112
	}
	if pfx.Bits() < minBits {
		return true, fmt.Errorf("rete troppo grande: il massimo è /%d", minBits)
	}
	return true, nil
}

// nmapCommand restituisce eseguibile e argomenti per il profilo sulla
// destinazione, che deve essere già validata con ValidateNmapTarget.
func nmapCommand(profile NmapProfile, target string, network bool, goos string) (string, []string, error) {
	exe, err := findNmap(goos)
	if err != nil {
		return "", nil, err
	}
	args := append([]string{}, profile.Args...)
	if !network {
		args = append(args, profile.SingleHostArgs...)
	}
	return exe, append(args, target), nil
}

// findNmap cerca nmap nelle cartelle di installazione note, non nel PATH (vedi toolDirs).
func findNmap(goos string) (string, error) {
	if goos != "windows" {
		if p, err := findTool("nmap"); err == nil {
			return p, nil
		}
		return "", errors.New("nmap non trovato: installalo con il gestore di pacchetti (es. apt install nmap, brew install nmap)")
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if dir := os.Getenv(env); dir != "" {
			p := filepath.Join(dir, "Nmap", "nmap.exe")
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, nil
			}
		}
	}
	return "", errors.New("nmap non trovato: installalo da https://nmap.org/download (con Npcap) nella cartella predefinita")
}

// Nmap esegue il profilo sulla destinazione e passa a line ogni riga
// dell'output, man mano che arriva. Si ferma quando ctx viene annullato.
func Nmap(ctx context.Context, profile NmapProfile, target string, network bool, line func(string)) error {
	exe, args, err := nmapCommand(profile, target, network, runtime.GOOS)
	if err != nil {
		return err
	}
	release, err := acquireScanSlot()
	if err != nil {
		return err
	}
	defer release()
	return runLines(ctx, exe, args, line, nmapHint)
}

// nmapHint riconosce nell'output gli errori di nmap che hanno una soluzione da
// suggerire. "Npcap" da solo non basta: può comparire nel nome di un host o in
// un servizio trovato. Conta solo negli avvisi di nmap ("WARNING: Could not
// import all necessary Npcap functions…").
func nmapHint(l string) error {
	low := strings.ToLower(l)
	switch {
	case strings.Contains(low, "requires root privileges"):
		return errors.New("questa scansione richiede privilegi di root: avvia NetRunner con sudo, oppure usa un profilo TCP")
	case strings.HasPrefix(low, "warning:") && (strings.Contains(low, "npcap") || strings.Contains(low, "winpcap")),
		strings.HasPrefix(low, "dnet: failed to open device"):
		return errors.New("nmap non trova Npcap: reinstalla nmap includendo Npcap, oppure avvia NetRunner come amministratore")
	}
	return nil
}
