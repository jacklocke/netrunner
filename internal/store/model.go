// Package store contiene il modello dati di NetRunner, il caricamento e il
// salvataggio atomico del file YAML, la validazione e le operazioni sull'albero.
package store

import (
	"fmt"
	"strconv"
)

// Protocolli supportati.
const (
	ProtoSSH    = "ssh"
	ProtoRDP    = "rdp"
	ProtoTelnet = "telnet"
	ProtoFTP    = "ftp"
	ProtoHTTP   = "http"
	ProtoHTTPS  = "https"
	ProtoVNC    = "vnc"
	// ProtoSerial è una linea seriale locale: Host contiene il nome della
	// porta (COM3, /dev/ttyUSB0), Baud la velocità; Port non si usa.
	ProtoSerial = "serial"
	// ProtoLocal è un terminale locale: Host contiene la cartella di lavoro
	// (facoltativa, es. C:\Users\jack o ~); Port non si usa.
	ProtoLocal = "local"
)

// Protocols elenca i protocolli nell'ordine in cui li mostra l'interfaccia.
var Protocols = []string{ProtoSSH, ProtoRDP, ProtoTelnet, ProtoFTP, ProtoHTTP, ProtoHTTPS, ProtoVNC, ProtoSerial, ProtoLocal}

var defaultPorts = map[string]int{
	ProtoSSH: 22, ProtoRDP: 3389, ProtoTelnet: 23, ProtoFTP: 21,
	ProtoHTTP: 80, ProtoHTTPS: 443, ProtoVNC: 5900, ProtoSerial: 0, ProtoLocal: 0,
}

// DefaultBaud è la velocità predefinita delle linee seriali.
const DefaultBaud = 9600

// DefaultPort restituisce la porta predefinita per il protocollo (0 per la
// seriale, che non ne ha una).
func DefaultPort(protocol string) int {
	if p, ok := defaultPorts[protocol]; ok {
		return p
	}
	return 22
}

// IsNetwork riporta se il protocollo si collega a un host di rete (con porta
// e ping); falso per la seriale e il terminale locale.
func IsNetwork(protocol string) bool { return protocol != ProtoSerial && protocol != ProtoLocal }

// TargetText descrive la destinazione di un server per mostrarla:
// [utente@]host:porta[percorso], "COM3 · 9600 baud" per la seriale, la
// cartella (o "cartella predefinita") per il terminale locale. L'interfaccia
// web ha la stessa regola in web/app/core.js (targetText).
func TargetText(s *Server) string {
	switch s.Protocol {
	case ProtoSerial:
		return fmt.Sprintf("%s · %d baud", s.Host, s.Baud)
	case ProtoLocal:
		if s.Host == "" {
			return "cartella predefinita"
		}
		return s.Host
	}
	t := s.Host + ":" + strconv.Itoa(s.Port)
	if s.User != "" {
		t = s.User + "@" + t
	}
	if IsWeb(s.Protocol) {
		t += s.Path
	}
	return t
}

// IsWeb riporta se il protocollo è http o https (usano anche il campo Path).
func IsWeb(protocol string) bool { return protocol == ProtoHTTP || protocol == ProtoHTTPS }

// Config è il contenuto completo di servers.yaml.
// La radice dell'albero è una Folder "inline": le chiavi folders/servers
// stanno al primo livello del file e la radice ha ID vuoto.
type Config struct {
	Settings  Settings   `yaml:"settings" json:"settings"`
	Launchers []Launcher `yaml:"launchers" json:"launchers"`
	Folder    `yaml:",inline" json:"root"`
}

// Settings sono le impostazioni globali.
type Settings struct {
	// DefaultLauncher mappa protocollo -> id launcher.
	DefaultLauncher     map[string]string `yaml:"default_launcher" json:"defaultLauncher"`
	PingIntervalSeconds int               `yaml:"ping_interval_seconds" json:"pingIntervalSeconds"`
	// PingDisabled spegne tutti i ping (anche "Aggiorna ora"); per default sono attivi.
	PingDisabled bool `yaml:"ping_disabled,omitempty" json:"pingDisabled"`
}

// PingActive riporta se il server va controllato: ping attivo nelle
// impostazioni generali e per il server.
// Seriale e terminale locale non hanno un indirizzo di rete: non si controllano mai.
func (c *Config) PingActive(s *Server) bool {
	return s.Ping && !c.Settings.PingDisabled && IsNetwork(s.Protocol)
}

// Launcher descrive come lanciare un client esterno.
type Launcher struct {
	ID       string   `yaml:"id" json:"id"`
	Name     string   `yaml:"name" json:"name"`
	Protocol string   `yaml:"protocol" json:"protocol"`
	OS       string   `yaml:"os,omitempty" json:"os"` // windows | linux | darwin; vuoto = tutti
	Exe      string   `yaml:"exe" json:"exe"`
	Args     []string `yaml:"args,flow" json:"args"`
}

// Folder è una cartella dell'albero.
type Folder struct {
	ID      string    `yaml:"id,omitempty" json:"id"`
	Name    string    `yaml:"name,omitempty" json:"name"`
	Folders []*Folder `yaml:"folders,omitempty" json:"folders"`
	Servers []*Server `yaml:"servers,omitempty" json:"servers"`
}

// Server è una voce connettibile.
type Server struct {
	ID       string   `yaml:"id" json:"id"`
	Name     string   `yaml:"name" json:"name"`
	Protocol string   `yaml:"protocol" json:"protocol"`
	Host     string   `yaml:"host" json:"host"`
	Port     int      `yaml:"port,omitempty" json:"port"` // 0 solo per la seriale
	User     string   `yaml:"user,omitempty" json:"user"`
	Key      string   `yaml:"key,omitempty" json:"key"`
	Launcher string   `yaml:"launcher,omitempty" json:"launcher"`
	Tags     []string `yaml:"tags,flow,omitempty" json:"tags"`
	Ping     bool     `yaml:"ping" json:"ping"`
	Notes    string   `yaml:"notes,omitempty" json:"notes"`
	// Link alle note del server: URL web (es. DokuWiki) o di un'app (es. obsidian://).
	Link string `yaml:"link,omitempty" json:"link"`
	// MAC della scheda di rete, per accendere il server con Wake-on-LAN.
	MAC string `yaml:"mac,omitempty" json:"mac"`
	// Path è il percorso dopo host:porta per http/https (es. /ui/#/login).
	Path string `yaml:"path,omitempty" json:"path"`
	// Baud è la velocità della linea seriale.
	Baud int `yaml:"baud,omitempty" json:"baud"`
}

// FindLauncher restituisce il launcher con l'id dato.
func (c *Config) FindLauncher(id string) *Launcher {
	for i := range c.Launchers {
		if c.Launchers[i].ID == id {
			return &c.Launchers[i]
		}
	}
	return nil
}

// normalize sostituisce gli slice nil con slice vuoti (JSON più semplice
// per il frontend) e riempie i default mancanti.
func (c *Config) normalize() {
	if c.Settings.DefaultLauncher == nil {
		c.Settings.DefaultLauncher = map[string]string{}
	}
	if c.Settings.PingIntervalSeconds <= 0 {
		c.Settings.PingIntervalSeconds = 30
	}
	if c.Launchers == nil {
		c.Launchers = []Launcher{}
	}
	for i := range c.Launchers {
		if c.Launchers[i].Args == nil {
			c.Launchers[i].Args = []string{}
		}
	}
	c.Folder.ID = ""
	c.Folder.Name = ""
	walk(&c.Folder, func(f *Folder) {
		if f.Folders == nil {
			f.Folders = []*Folder{}
		}
		if f.Servers == nil {
			f.Servers = []*Server{}
		}
		for _, s := range f.Servers {
			NormalizeServer(s)
		}
	})
}

// walk visita f e tutte le sottocartelle in profondità.
func walk(f *Folder, fn func(*Folder)) {
	walkUntil(f, func(x *Folder) bool { fn(x); return false })
}

// walkUntil visita f e le sottocartelle in profondità finché fn non
// restituisce true; riporta se la visita è stata interrotta.
func walkUntil(f *Folder, fn func(*Folder) bool) bool {
	if fn(f) {
		return true
	}
	for _, sub := range f.Folders {
		if walkUntil(sub, fn) {
			return true
		}
	}
	return false
}
