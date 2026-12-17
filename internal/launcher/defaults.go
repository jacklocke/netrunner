// Package launcher gestisce i template di comando dei client esterni.
package launcher

import "github.com/jacklocke/netrunner/internal/store"

// Defaults restituisce i launcher predefiniti per il sistema operativo indicato
// (valori di runtime.GOOS). Vengono scritti nello YAML al primo avvio e si
// possono modificare liberamente.
//
// I segnaposto sono documentati in template.go.
//
// Note:
//   - "PowerShell + ssh" non è previsto come launcher: passare il comando a
//     powershell -Command significherebbe farlo interpretare da una shell.
//     "OpenSSH (console)" apre ssh.exe direttamente in una nuova finestra.
//   - Tabby: la CLI è "Tabby.exe quickConnect ssh [user@]host[:port]" e non
//     permette di indicare una chiave (va configurata nei profili di Tabby).
//   - Web (http/https): si apre l'URL con il gestore predefinito del sistema
//     (rundll32 url.dll,FileProtocolHandler su Windows, open su macOS,
//     xdg-open su Linux), lo stesso usato per aprire l'interfaccia di NetRunner.
//     Lo schema è fisso nel template: il server fornisce solo host, porta e percorso.
//   - VNC: "host::porta" indica la porta TCP (e non il numero di display) in
//     TigerVNC, RealVNC e UltraVNC.
//   - Terminale locale: Windows Terminal riceve la cartella come
//     "--startingDirectory=<cartella>", un solo argomento che sparisce se la
//     cartella è vuota (il terminale parte dalla sua cartella predefinita).
//     Non si passa nessun comando alla shell che il terminale apre.
//   - Seriale su macOS: non c'è un client che si possa avviare con gli
//     argomenti senza passare da una shell; si aggiunge a mano (es. CoolTerm).
func Defaults(goos string) []store.Launcher {
	switch goos {
	case "windows":
		return []store.Launcher{
			{ID: "windows-terminal", Name: "Windows Terminal (OpenSSH)", Protocol: "ssh", OS: "windows",
				Exe: "wt.exe", Args: []string{"-w", "0", "new-tab", "ssh", "-p", "{port}", "{keyArg}", "{target}"}},
			{ID: "openssh-console", Name: "OpenSSH (console)", Protocol: "ssh", OS: "windows",
				Exe: "ssh.exe", Args: []string{"-p", "{port}", "{keyArg}", "{target}"}},
			{ID: "putty", Name: "PuTTY", Protocol: "ssh", OS: "windows",
				Exe: "putty.exe", Args: []string{"-ssh", "{target}", "-P", "{port}", "{puttyKeyArg}"}},
			{ID: "tabby", Name: "Tabby (senza chiave da CLI)", Protocol: "ssh", OS: "windows",
				Exe: "Tabby.exe", Args: []string{"quickConnect", "ssh", "{target}:{port}"}},
			{ID: "mstsc", Name: "Desktop remoto", Protocol: "rdp", OS: "windows",
				Exe: "mstsc.exe", Args: []string{"/v:{host}:{port}"}},
			{ID: "putty-telnet", Name: "PuTTY (Telnet)", Protocol: "telnet", OS: "windows",
				Exe: "putty.exe", Args: []string{"-telnet", "{host}", "-P", "{port}"}},
			{ID: "winscp", Name: "WinSCP", Protocol: "ftp", OS: "windows",
				Exe: "WinSCP.exe", Args: []string{"ftp://{user}@{host}:{port}/"}},
			{ID: "filezilla", Name: "FileZilla", Protocol: "ftp", OS: "windows",
				Exe: "filezilla.exe", Args: []string{"ftp://{user}@{host}:{port}"}},
			browserLauncher("http", "windows"),
			browserLauncher("https", "windows"),
			{ID: "vncviewer", Name: "VNC Viewer (TigerVNC, RealVNC, UltraVNC)", Protocol: "vnc", OS: "windows",
				Exe: "vncviewer.exe", Args: []string{"{host}::{port}"}},
			{ID: "tightvnc", Name: "TightVNC Viewer", Protocol: "vnc", OS: "windows",
				Exe: "tvnviewer.exe", Args: []string{"-host={host}", "-port={port}"}},
			{ID: "putty-serial", Name: "PuTTY (seriale)", Protocol: "serial", OS: "windows",
				Exe: "putty.exe", Args: []string{"-serial", "{host}", "-sercfg", "{baud}"}},
			{ID: "wt-local", Name: "Windows Terminal", Protocol: "local", OS: "windows",
				Exe: "wt.exe", Args: []string{"-w", "0", "new-tab", "--startingDirectory={dir}"}},
		}
	case "darwin":
		return []store.Launcher{
			{ID: "terminal-ssh", Name: "Terminale (ssh)", Protocol: "ssh", OS: "darwin",
				Exe: "open", Args: []string{"ssh://{target}:{port}"}},
			{ID: "ms-rdp", Name: "Microsoft Remote Desktop", Protocol: "rdp", OS: "darwin",
				Exe: "open", Args: []string{"rdp://full%20address=s:{host}:{port}"}},
			{ID: "terminal-telnet", Name: "Terminale (telnet)", Protocol: "telnet", OS: "darwin",
				Exe: "open", Args: []string{"telnet://{host}:{port}"}},
			{ID: "open-ftp", Name: "Client FTP predefinito", Protocol: "ftp", OS: "darwin",
				Exe: "open", Args: []string{"ftp://{target}:{port}/"}},
			browserLauncher("http", "darwin"),
			browserLauncher("https", "darwin"),
			{ID: "screen-sharing", Name: "Condivisione schermo", Protocol: "vnc", OS: "darwin",
				Exe: "open", Args: []string{"vnc://{target}:{port}"}},
			{ID: "terminal-local", Name: "Terminale", Protocol: "local", OS: "darwin",
				Exe: "open", Args: []string{"-a", "Terminal", "{dir}"}},
		}
	default:
		return []store.Launcher{
			{ID: "terminal-ssh", Name: "Terminale (ssh)", Protocol: "ssh", OS: "linux",
				Exe: "x-terminal-emulator", Args: []string{"-e", "ssh", "-p", "{port}", "{keyArg}", "{target}"}},
			{ID: "xfreerdp", Name: "FreeRDP", Protocol: "rdp", OS: "linux",
				Exe: "xfreerdp", Args: []string{"/v:{host}:{port}", "/u:{user}"}},
			{ID: "terminal-telnet", Name: "Terminale (telnet)", Protocol: "telnet", OS: "linux",
				Exe: "x-terminal-emulator", Args: []string{"-e", "telnet", "{host}", "{port}"}},
			{ID: "open-ftp", Name: "Client FTP predefinito", Protocol: "ftp", OS: "linux",
				Exe: "xdg-open", Args: []string{"ftp://{target}:{port}/"}},
			browserLauncher("http", "linux"),
			browserLauncher("https", "linux"),
			{ID: "vncviewer", Name: "VNC Viewer (TigerVNC)", Protocol: "vnc", OS: "linux",
				Exe: "vncviewer", Args: []string{"{host}::{port}"}},
			{ID: "picocom", Name: "Terminale (picocom)", Protocol: "serial", OS: "linux",
				Exe: "x-terminal-emulator", Args: []string{"-e", "picocom", "-b", "{baud}", "{host}"}},
			{ID: "gnome-terminal-local", Name: "GNOME Terminal", Protocol: "local", OS: "linux",
				Exe: "gnome-terminal", Args: []string{"--working-directory={dir}"}},
		}
	}
}

// defaultSelection restituisce il launcher predefinito per ogni protocollo:
// il primo di Defaults per quel protocollo.
func defaultSelection(goos string) map[string]string {
	out := map[string]string{}
	for _, l := range Defaults(goos) {
		if _, ok := out[l.Protocol]; !ok {
			out[l.Protocol] = l.ID
		}
	}
	return out
}

// AddMissingProtocols aggiunge i launcher predefiniti di goos per i protocolli
// che nella configurazione non ne hanno nessuno (es. un servers.yaml creato da
// una versione che conosceva solo ssh e rdp) e, se manca, imposta il
// predefinito. Non tocca i protocolli che hanno già almeno un launcher.
// Restituisce true se ha cambiato qualcosa.
func AddMissingProtocols(c *store.Config, goos string) bool {
	has := map[string]bool{}
	ids := map[string]bool{}
	for _, l := range c.Launchers {
		has[l.Protocol] = true
		ids[l.ID] = true
	}
	if c.Settings.DefaultLauncher == nil {
		c.Settings.DefaultLauncher = map[string]string{}
	}
	changed := false
	for _, l := range Defaults(goos) {
		if has[l.Protocol] || ids[l.ID] {
			continue
		}
		c.Launchers = append(c.Launchers, l)
		ids[l.ID] = true
		if c.Settings.DefaultLauncher[l.Protocol] == "" {
			c.Settings.DefaultLauncher[l.Protocol] = l.ID
		}
		changed = true
	}
	return changed
}

// ExampleConfig è la configurazione creata al primo avvio (le porte mancanti
// le riempie store.Open con quelle predefinite del protocollo).
func ExampleConfig(goos string) *store.Config {
	return &store.Config{
		Settings: store.Settings{
			DefaultLauncher:     defaultSelection(goos),
			PingIntervalSeconds: 30,
		},
		Launchers: Defaults(goos),
		Folder: store.Folder{
			Folders: []*store.Folder{{
				ID: "f1", Name: "Clienti",
				Folders: []*store.Folder{{
					ID: "f2", Name: "Acme",
					Servers: []*store.Server{
						{ID: "s1", Name: "web-01", Protocol: "ssh", Host: "10.0.0.12", User: "admin",
							Tags: []string{"prod", "web"}, Ping: true, Notes: "nginx dietro LB"},
						{ID: "s2", Name: "dc-01", Protocol: "rdp", Host: "10.0.0.20",
							Tags: []string{"prod", "windows"}, Ping: true},
					},
				}},
			}, {
				ID: "f3", Name: "Casa",
				Servers: []*store.Server{
					{ID: "s3", Name: "router", Protocol: "ssh", Host: "192.168.1.1", User: "root",
						Tags: []string{"lan"}, Ping: true},
				},
			}},
		},
	}
}
