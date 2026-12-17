# Progetto: NetRunner

Crea in Go un'applicazione chiamata **NetRunner**: un gestore di server personale con interfaccia web locale. Si distribuisce come **un unico eseguibile** (frontend incorporato con `embed`) e la piattaforma principale è **Windows**. Il codice deve restare compilabile ed eseguibile anche su Linux e macOS.

## Obiettivo
All'avvio, l'eseguibile apre il browser predefinito su un'interfaccia scura che mostra:
- un **albero di cartelle annidate** che contengono server;
- **tag** su ogni server;
- lo **stato del ping**, opzionale per ogni server.

Da lì posso modificare i server (icona matita ✏️), duplicarli, copiare negli appunti i singoli campi o il comando di connessione, e lanciare la connessione (SSH, RDP, Telnet, FTP, HTTP/HTTPS, VNC, seriale o terminale locale) con il client che preferisco.

## Stack e vincoli
- Go recente (1.26+, vedi `go.mod`), solo libreria standard dove possibile. Dipendenze ammesse:
  - `gopkg.in/yaml.v3`
  - `github.com/prometheus-community/pro-bing` (ping ICMP; su Windows serve `SetPrivileged(true)`, che non richiede diritti di amministratore)
  - `golang.org/x/crypto/ssh` (gestione chiavi e installazione chiave remota)
  - `fyne.io/systray` (e la sua dipendenza `github.com/godbus/dbus/v5`), **solo** nella variante con tray (`-tags tray`): la build predefinita non deve includerla
  - `github.com/hajimehoshi/ebiten/v2`, **solo** nella variante desktop (`-tags desktop`)
- Frontend in **HTML + CSS + JavaScript vanilla**, senza build step né Node, incorporato con `//go:embed`.
- **Tema scuro**, pulito e moderno, utilizzabile anche da tastiera.
- Tre varianti dallo stesso codice:
  - **predefinita** (`go build`): nessuna icona nella tray, nessuna dipendenza in più; si lancia l'exe, si apre il browser, e chiudendo la console/processo si chiude l'app;
  - **tray** (`go build -tags tray`, su Windows con `-H=windowsgui`, su macOS con cgo e pacchetto `NetRunner.app`): icona nella tray/barra dei menu con "Apri NetRunner", "Mostra file dati", "Esci"; niente console, log in `~/.netrunner/netrunner.log`. Se l'area di notifica non c'è (Linux senza StatusNotifier) si comporta come la predefinita;
  - **desktop** (`go build -tags desktop`): finestra HUD (internal/desktop) con cartelle e server come pulsanti circolari; per modifiche e impostazioni apre l'interfaccia web. Log in `~/.netrunner/netrunner.log`, preferenze della finestra (audio) in `~/.netrunner/desktop.json`.
- **Istanza singola**: se NetRunner è già in esecuzione, un secondo avvio apre solo il browser sull'istanza esistente.

## Sicurezza (obbligatoria)
1. Il server HTTP ascolta **solo su `127.0.0.1`**: porta predefinita 47800, con fallback a una porta libera.
2. All'avvio si genera un **token casuale** (32 byte). L'URL aperto nel browser lo contiene, il backend lo scambia con un cookie `HttpOnly; SameSite=Strict`, e ogni chiamata API senza token o cookie valido riceve 401.
3. Per tutte le richieste che modificano dati o lanciano processi si controlla l'header `Origin`/`Host`, che deve corrispondere all'origine locale.
4. I processi esterni si lanciano **sempre** con `exec.Command(eseguibile, args...)`: **mai** tramite shell (`cmd /c`, `sh -c`), mai concatenando stringhe.
5. Host (o porta seriale, o cartella del terminale locale), utente, porta e percorso web vengono validati prima dell'uso (hostname/IP validi, porta 1–65535, utente senza spazi né caratteri di controllo). Un valore che inizia con `-` viene rifiutato, per evitare l'iniezione di opzioni.
6. Le password non vengono **mai** salvate su disco né scritte nei log.

## Dati
- File: `<home utente>/.netrunner/servers.yaml` (su Windows `%USERPROFILE%\.netrunner\servers.yaml`), creato al primo avvio con un esempio.
- Scrittura **atomica** (file temporaneo + rename), con una copia `servers.yaml.bak` della versione precedente.
- Il file deve restare leggibile e modificabile a mano. Se il file viene modificato da fuori mentre l'app è aperta, l'app lo rilegge (controllo della data di modifica o pulsante "Ricarica").
- Struttura indicativa:

```yaml
settings:
  default_launcher:
    ssh: windows-terminal
    rdp: mstsc
  ping_interval_seconds: 30

launchers:
  - id: windows-terminal
    name: Windows Terminal (OpenSSH)
    protocol: ssh
    os: windows
    exe: wt.exe
    args: ["new-tab", "ssh", "-p", "{port}", "{keyArg}", "{user}@{host}"]
  - id: putty
    name: PuTTY
    protocol: ssh
    os: windows
    exe: putty.exe
    args: ["-ssh", "{user}@{host}", "-P", "{port}", "{puttyKeyArg}"]
  - id: mstsc
    name: Desktop remoto
    protocol: rdp
    os: windows
    exe: mstsc.exe
    args: ["/v:{host}:{port}"]

folders:
  - id: f1
    name: Clienti
    folders:
      - id: f2
        name: Acme
        servers:
          - id: s1
            name: web-01
            protocol: ssh          # ssh | rdp | telnet | ftp | http | https | vnc | serial | local
            host: 10.0.0.12
            port: 22
            user: admin
            key: id_ed25519_acme   # nome file in ~/.ssh, opzionale
            launcher: ""           # vuoto = predefinito per il protocollo
            tags: [prod, web]
            ping: true
            notes: "nginx dietro LB"
```

- I segnaposto vuoti (es. `{keyArg}` senza chiave) **eliminano l'argomento**: nessuna stringa vuota passata al processo.
- Launcher predefiniti per sistema operativo: Windows Terminal, PowerShell+ssh, PuTTY, Tabby, mstsc su Windows; un terminale + `ssh` e `xfreerdp` su Linux; Terminal + `ssh` e Microsoft Remote Desktop su macOS.
- Per **Tabby**, verifica la sintassi corretta della sua CLI e documentala. Se non è affidabile, lascia il launcher come esempio modificabile.

## Funzioni

### Albero e navigazione
- Pannello sinistro con le cartelle annidate (espandi/comprimi, stato ricordato nel browser) e i server dentro le cartelle.
- **Drag & drop**: sposta server tra cartelle, cartelle dentro altre cartelle, e riordina. L'ordine viene salvato nello YAML.
- Crea, rinomina ed elimina cartelle. Eliminare una cartella non vuota chiede conferma e dice quanti server contiene.
- Ogni server mostra: pallino di stato, nome, host, tag come chip colorate (colore stabile derivato dal nome del tag), icona ✏️, pulsante "Connetti".

### Ricerca e filtri
- Barra di ricerca istantanea (scorciatoia `/` o `Ctrl+K`) su nome, host, utente, tag e note.
- Filtro per tag cliccando su una chip; più tag combinati in AND.
- Durante la ricerca, le cartelle che contengono risultati si espandono da sole.

### Matita (modifica server)
- Pannello laterale o modale con tutti i campi: nome, protocollo, host, porta (predefinita 22 o 3389 in base al protocollo), utente, chiave SSH (menu a tendina dalle chiavi trovate), launcher (con l'opzione "Predefinito"), tag (input a chip con suggerimenti dai tag esistenti), ping sì/no, note.
- Validazione lato client e lato server.
- Pulsanti: Salva, Annulla, **Duplica**, Elimina (con conferma).

### Duplica
- Crea "<nome> (copia)" nella stessa cartella, subito sotto l'originale, e apre la matita sulla copia.

### Copia negli appunti
- Icona 📋 accanto a ogni campo (host, porta, utente, nome, note) nella vista dettaglio.
- **"Copia comando"**: copia la riga di comando completa del launcher che verrebbe usato. Per SSH offre anche la variante `ssh -p PORT -i KEY user@host`.
- Breve notifica "Copiato ✓" a conferma.

### Connessione
- "Connetti" (o doppio click) lancia il launcher del server, oppure il predefinito per il protocollo.
- Se l'eseguibile non si trova (né nel PATH né al percorso indicato), mostra un errore chiaro con il suggerimento per configurarlo.
- Con PuTTY: se la chiave non è in formato `.ppk`, avvisa. Se `puttygen` è disponibile, offri la conversione in un nuovo file, senza toccare l'originale.
- Per RDP le credenziali sono gestite da mstsc: NetRunner passa solo host e porta.

### Impostazioni
- Pagina impostazioni con: launcher predefinito per SSH e per RDP, intervallo del ping, elenco dei launcher (aggiungi/modifica/elimina, con anteprima del comando risultante su un server di esempio).
- In evidenza il percorso del file dati, con pulsante per copiarlo.

### Ping
- Ping ICMP con `pro-bing`, solo per i server con `ping: true`. Ogni 30 secondi (configurabile) più un pulsante "Aggiorna ora", globale e per singolo server.
- Esecuzione concorrente con un limite (es. 20 alla volta) e timeout di 2 s.
- Stato: verde (risponde, con latenza in ms nel tooltip), rosso (non risponde), grigio (disattivato o non ancora controllato).
- Aggiornamento dell'interfaccia tramite **Server-Sent Events**, senza ricaricare la pagina.

### Chiavi SSH
- Sezione "Chiavi" che elenca le chiavi in `~/.ssh` (nome, tipo, fingerprint, se esiste la `.pub`).
- **Crea chiave**: ed25519, nome file e commento scelti dall'utente, passphrase opzionale. Generata con `x/crypto`, scritta con permessi corretti, senza mai sovrascrivere file esistenti.
- **Installa chiave sul server** (equivalente di `ssh-copy-id`):
  1. chiede la password una volta sola, solo in memoria;
  2. si collega e mostra il **fingerprint della host key** da confermare se l'host non è in `known_hosts`, aggiungendolo poi in modo compatibile con OpenSSH;
  3. crea `~/.ssh` (700) e aggiunge la chiave pubblica ad `authorized_keys` (600) **solo se non è già presente**;
  4. scarta la password e verifica il login con la chiave, riportando l'esito;
  5. associa la chiave al server nello YAML.

## Struttura progetto suggerita
```
netrunner/
  main.go
  internal/store/      # modello, load/save YAML atomico, validazione
  internal/launcher/   # template, segnaposto, exec sicuro, default per OS
  internal/ping/       # scheduler ping + broadcast SSE
  internal/sshkeys/    # elenco, generazione, installazione remota
  internal/server/     # HTTP, auth token, API JSON, SSE
  internal/desktop/    # finestra HUD (solo -tags desktop)
  internal/nettools/   # strumenti di rete (porte, DNS, traceroute, nmap, TLS, WoL)
  internal/sysproc/    # attributi di processo per sistema (avvio staccato, finestra nascosta)
  web/                 # index.html, boot.js, fx.js, style.css, themes/ (embed)
  web/app/             # interfaccia divisa per area: script classici caricati in ordine
  README.md
```

## API (JSON, sotto `/api`)
Endpoint REST per albero, server (CRUD, duplica, sposta), cartelle (CRUD, sposta), impostazioni, launcher, connect, ping-now, chiavi (elenco, crea, installa), più `/api/events` per gli SSE. Scegli tu i nomi, in modo coerente.

## Qualità
- Test unitari almeno per: validazione, sostituzione dei segnaposto (inclusa l'eliminazione degli argomenti vuoti e il rifiuto dei valori che iniziano con `-`), salvataggio atomico, spostamenti nell'albero (niente cicli: una cartella non può finire dentro se stessa).
- Gestione errori chiara nell'interfaccia, mai stack trace all'utente.
- Build Windows senza finestra console opzionale (`-ldflags -H=windowsgui`) documentata, ma per default con console, così chiudendola si chiude l'app.

## README
Deve contenere:
- cos'è NetRunner e come avviarlo;
- **in evidenza: qual è il file da portarsi dietro** (`~/.netrunner/servers.yaml`) per spostare la configurazione su un altro PC, e cosa fare con le chiavi in `~/.ssh`;
- come compilare per Windows, Linux e macOS;
- come aggiungere un launcher personalizzato nello YAML, con esempi (Windows Terminal, PuTTY, Tabby, MobaXterm);
- note di sicurezza (solo localhost, token, nessuna password salvata).

## Criteri di accettazione
- [ ] Un solo `netrunner.exe`: doppio click → si apre il browser con l'albero.
- [ ] Creo cartelle e server, li trascino, li modifico con la matita, li duplico: tutto finisce nello YAML.
- [ ] La ricerca e il filtro per tag funzionano in tempo reale.
- [ ] Il ping aggiorna i pallini ogni 30 s senza ricaricare la pagina.
- [ ] "Connetti" apre Windows Terminal/PuTTY/mstsc secondo il predefinito o l'override del server.
- [ ] Copio negli appunti singoli campi e il comando completo.
- [ ] Creo una chiave e la installo su un server Linux; il login successivo funziona senza password.
- [ ] Una richiesta all'API da un'altra origine o senza token viene rifiutata.

Procedi per fasi:
1. modello + store + API;
2. interfaccia albero/modifica/ricerca;
3. launcher;
4. ping + SSE;
5. chiavi SSH;
6. README e test.

Al termine di ogni fase, fermati e mostrami cosa funziona.

## Evoluzioni rispetto alla specifica iniziale
- **Protocolli**: oltre a `ssh` e `rdp` ci sono `telnet`, `ftp`, `http`, `https` (campo `path`), `vnc`, `serial` (in `host` la porta seriale, es. `COM3`, più `baud`) e `local` (terminale locale; in `host` la cartella di lavoro, facoltativa). Porte, validazione e launcher predefiniti per protocollo sono in `internal/store` e `internal/launcher/defaults.go`; all'avvio si aggiungono i launcher dei protocolli che non ne hanno nessuno.
- **Segnaposto** in più: `{path}` (vuoto non elimina l'argomento), `{baud}`, `{dir}` (cartella del terminale locale, con `~` e `%VAR%` espansi).
- **Sposta**: oltre al drag & drop, il pulsante "Sposta…" apre l'albero delle cartelle.
- **Ping**: i server sullo stesso host condividono un solo ping per giro; seriale e locale non si pingano.
- **Salvataggio**: se una modifica non cambia nulla il file non viene riscritto, così `servers.yaml.bak` resta la vera versione precedente.
- Le regole condivise tra backend e frontend (elenco protocolli e porte, testo della destinazione, campi della ricerca) esistono in Go (`internal/store`) e in JavaScript (`web/app/core.js`, `tree.js`): vanno cambiate insieme. Lo stesso vale per i profili nmap (`internal/nettools/nmap.go` e `NMAP_PROFILES` in `web/app/net.js`).
