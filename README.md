# NetRunner

Gestore personale di connessioni SSH, RDP, Telnet, FTP, web (HTTP/HTTPS), VNC e seriali, più terminali locali, con interfaccia web locale, in **un unico eseguibile**: lo avvii, si apre il browser e trovi i tuoi server in cartelle, con tag, stato del ping e connessione con un doppio click.

![NetRunner: albero dei server con tag e ping, dettaglio del server e grafo sullo sfondo](docs/screenshot.png)

- Albero di cartelle annidate con drag & drop, tag colorati, ricerca istantanea e filtro per tag.
- Modifica, duplicazione, copia negli appunti dei campi e del comando completo.
- Connessione con il client che preferisci: Windows Terminal, PuTTY, Tabby, mstsc e altri.
- Ping ICMP periodico con aggiornamento in tempo reale (disattivabile).
- Chiavi SSH: creazione ed25519 e installazione sul server, come `ssh-copy-id`.
- Strumenti di rete: porte e servizi, DNS, traceroute, profili nmap, certificati TLS e post-quantum, ping continuo, Wake-on-LAN, subnet.

Piattaforma principale **Windows**; funziona anche su Linux e macOS.

**Download**: [Releases](https://github.com/jacklocke/netrunner/releases).

---

## Spostare NetRunner su un altro PC

> **Il file da portarti dietro è uno solo:** `servers.yaml`
>
> - Windows: `%USERPROFILE%\.netrunner\servers.yaml`
> - Linux / macOS: `~/.netrunner/servers.yaml`
>
> Contiene cartelle, server, tag, note, launcher e impostazioni, **mai password**. Copialo nella stessa posizione sul nuovo PC: se NetRunner è già aperto lo rilegge da solo. Il percorso esatto è anche in **Impostazioni**, con i pulsanti "Ricarica" e "Apri".

Nella stessa cartella ci sono anche `servers.yaml.bak` (la versione precedente, utile se sbagli qualcosa) e `instance.json`, che **non va copiato**: contiene il token della sessione in corso.

> **Usa solo un `servers.yaml` tuo o di qualcuno di cui ti fidi.** I launcher decidono quale programma avviare con "Connetti": prima di usare un file ricevuto, controlla la sezione `launchers`. I link pericolosi nelle note (`javascript:`, `ms-msdt:`…) sono comunque sempre rifiutati.

**Chiavi SSH.** Lo YAML contiene solo il *nome* della chiave (es. `key: id_ed25519_acme`), cercata in `~/.ssh`. Per usare le stesse chiavi:

1. copia privata e `.pub` (ed eventualmente `known_hosts` e i `.ppk` di PuTTY) da `~/.ssh` del vecchio PC a quello nuovo, con un mezzo sicuro (chiavetta cifrata, gestore di password; niente email);
2. sistema i permessi, altrimenti OpenSSH rifiuta la chiave:
   - Linux / macOS: `chmod 700 ~/.ssh && chmod 600 ~/.ssh/id_ed25519_acme`
   - Windows, solo se OpenSSH si lamenta: `icacls $env:USERPROFILE\.ssh\id_ed25519_acme /inheritance:r /grant:r "${env:USERNAME}:F"`

In alternativa crea chiavi nuove dal pannello **Chiavi** e installale sui server.

---

## Avvio

Doppio click su `netrunner.exe` (su Linux e macOS `./netrunner`): si apre il browser e, al primo avvio, viene creato `servers.yaml` con alcuni esempi. Per chiudere NetRunner chiudi la console o premi `Ctrl+C`.

Un secondo avvio apre solo il browser sull'istanza già in esecuzione; se quella è una versione diversa dell'eseguibile, viene sostituita. Se il browser non si apre, la console mostra l'indirizzo (`http://127.0.0.1:47800/auth?token=…`).

| Opzione | Significato |
|---|---|
| `-no-browser` | non apre il browser |
| `-data <cartella>` | cartella dati al posto di `~/.netrunner` (utile per le prove) |
| `-ssh-dir <cartella>` | cartella chiavi al posto di `~/.ssh` |

## Uso rapido

| Azione | Come |
|---|---|
| Cercare | inizia a scrivere ovunque, oppure `/` o `Ctrl+K` |
| Filtrare per tag | click su un tag; più tag si combinano in AND |
| Connettere | doppio click, "Connetti" o `Ctrl+Invio`; la freccia accanto a "Connetti" sceglie un altro client |
| Modificare | icona matita o `F2`; nel modulo `Ctrl+Invio` salva, `Esc` annulla |
| Navigare | frecce (sinistra/destra chiudono e aprono le cartelle), `Invio` apre, `Canc` elimina |
| Spostare | trascina server e cartelle sopra, sotto o dentro un'altra cartella, oppure "Sposta…" (icona cartella sulla riga o nel dettaglio) e scegli la cartella dall'albero |
| Ping | "Ping" in alto per tutti, l'icona nel dettaglio per uno solo; si spengono tutti in Impostazioni |
| Copiare | icona accanto ai campi, "Copia comando" e "Copia ssh" nel dettaglio |
| Tema e testo | `Alt+T` cambia tema; `Alt` + `+` / `-` / `0` regola il testo |
| Home | click su "NetRunner" in alto: chiude i pannelli e azzera ricerca e filtri |

### Protocolli

| Protocollo | Porta | Note |
|---|---|---|
| `ssh` | 22 | chiave in `~/.ssh` facoltativa |
| `rdp` | 3389 | credenziali gestite dal client |
| `telnet` | 23 | |
| `ftp` | 21 | l'utente finisce nell'URL (`ftp://utente@host:porta/`), la password la chiede il client |
| `http` / `https` | 80 / 443 | campo **Percorso** facoltativo (es. `/ui/#/login`); si aprono nel browser predefinito |
| `vnc` | 5900 | |
| `serial` | — | **Host** è la porta seriale (`COM3`, `/dev/ttyUSB0`), più la velocità in `baud` (predefinita 9600); niente ping |
| `local` | — | terminale locale (Windows Terminal, Terminale su macOS, GNOME Terminal su Linux); **Host** è la cartella di lavoro, facoltativa: `C:\Users\nome`, `%USERPROFILE%\Desktop`, `~`. Si apre la shell predefinita del terminale, senza passarle comandi |

```yaml
- { name: Console switch, protocol: serial, host: COM5, baud: 115200 }
- { name: PowerShell, protocol: local, host: "~" }
- { name: ESX01, protocol: https, host: 10.1.4.41, port: 443, path: "/ui/#/login" }
```

Aprendo un `servers.yaml` creato da una versione precedente, NetRunner aggiunge da solo i launcher predefiniti dei protocolli che non ne hanno nessuno.

`servers.yaml` si può **modificare a mano** con l'app aperta: viene ricontrollato ogni 10 secondi (o subito con "Ricarica"). Se contiene un errore, l'app lo segnala e non lo sovrascrive finché non lo correggi.

---

## Compilare

Serve Go 1.26 o successivo (`go.mod` chiede `toolchain go1.27.5`, che `go` scarica da solo e che include le correzioni di sicurezza). Niente cgo né Node: il frontend è incorporato con `go:embed`.

### Tre varianti: console, icona nella tray, finestra desktop

Dallo stesso codice si ottengono tre eseguibili:

| Variante | Come si chiude | Dipendenze in più |
|---|---|---|
| **Console** (predefinita, `go build`) | chiudendo la finestra del terminale o con Ctrl+C | nessuna |
| **Tray** (`go build -tags tray`) | dal menu dell'icona: **Esci** | `fyne.io/systray` (+ `godbus` per Linux) |
| **Desktop** (`go build -tags desktop`) | dal pulsante **esci** della finestra o con Ctrl+Q | `ebiten/v2` |

La versione con tray non apre nessun terminale: lascia un'icona nell'area di notifica (barra dei menu su macOS) con **Apri NetRunner**, **Mostra file dati** ed **Esci**. Su Windows e Linux anche il click sull'icona apre l'interfaccia. I messaggi finiscono in `~/.netrunner/netrunner.log`, e un errore all'avvio compare in una finestra di dialogo.

- **Windows**: funziona ovunque.
- **macOS**: richiede cgo, quindi gli strumenti di Xcode (`xcode-select --install`), e si compila solo su un Mac. Lo script crea `NetRunner.app`, che non mostra l'icona nel Dock. Se compili con il tag ma senza cgo, ottieni la versione con console.
- **Linux**: usa il protocollo StatusNotifier, supportato da KDE, XFCE, Cinnamon, MATE e Ubuntu; su GNOME "puro" serve l'estensione *AppIndicator*. Se l'area di notifica manca, NetRunner lo rileva e funziona come la versione con console.

### Variante sperimentale: finestra desktop HUD (`-tags desktop`)

La variante desktop sostituisce la lista del browser con una **finestra desktop** in stile HUD futuristico:

![Finestra desktop: cartelle e server come pulsanti circolari attorno al nucleo, con il dettaglio del server selezionato](docs/desktop.png)

- cartelle e server sono **pulsanti circolari** disposti ad anelli attorno a un nucleo centrale;
- aprendo una cartella, quella cliccata **vola nel nucleo** e ci si fonde mentre le altre si dissolvono; poi compare il nuovo contenuto. Le **cartelle** escono dal nucleo in linea retta mentre il loro contorno si disegna; i **server** vengono raggiunti da un raggio partito dal nucleo e si **materializzano come ologrammi**, con una scansione dall'alto in basso. Ci sono suoni diversi per cartelle e server, spenti per default (`Ctrl+M` o il pulsante **AUDIO** per accenderli);
- sullo sfondo scorre **codice fluttuante** generato dai dati veri (comandi ssh, ping, traceroute) e un radar ruota attorno al nucleo;
- ogni server mostra lo stato del ping (anello verde con onde sonar, rosso che pulsa, grigio tratteggiato che ruota) e la latenza;
- le cartelle sono **piccoli sistemi orbitali**: più grandi, con un giroscopio che ruota e un satellite per ogni elemento contenuto (le sottocartelle nel colore della cartella, i server nel colore del loro stato). I server sono **terminali con un mirino**: se sono online emettono onde sonar, se sono offline ogni tanto hanno un glitch rosso;
- per le cartelle, un anello a segmenti mostra quanti dei loro server (sottocartelle comprese) sono online, offline o senza dati, e sotto il nome c'è il riepilogo (`3 SRV · 1 ON · 2 OFF`). Se sono tutti offline la cartella pulsa di rosso. Verde e rosso indicano solo lo stato: cartelle e tag usano altri colori;
- la finestra è **senza bordi**: si sposta trascinando la barra superiore (doppio click per ingrandirla), si ridimensiona dalla maniglia nell'angolo in basso a destra, e in alto a destra ci sono riduci, ingrandisci ed **esci**. L'uscita chiede sempre conferma, anche con `Ctrl+Q` o con la scorciatoia del sistema (Cmd+Q, Alt+F4);
- il pannello a destra mostra i dettagli: click su un campo per copiarlo, pulsanti **Connetti**, **Copia comando**, **Copia SSH**, **Modifica**, **Ping ora**.

Comandi: click su una cartella per aprirla, click su un server per selezionarlo, **doppio click** o **Invio** per connettersi; click sul nucleo, tasto destro, **Esc** o **Backspace** per tornare indietro; frecce/Tab per scorrere; si **digita direttamente** per cercare; `Ctrl+E` modifica (nel browser), `Ctrl+C` copia il comando, `F5` ping, `Ctrl+N` strumenti di rete (nel browser, già puntati sul server selezionato), `Ctrl+O` apre l'interfaccia web, `Ctrl+,` impostazioni, `Ctrl+Q` esci. Su macOS al posto di Ctrl si può usare ⌘. Anche il pulsante **RETE** nella barra in alto e **STRUMENTI RETE** nel pannello del server aprono gli strumenti di rete.

**L'interfaccia web resta**: modifiche ai server, impostazioni, launcher e chiavi si fanno lì (i moduli sono molto più comodi nel browser), e la finestra la apre al punto giusto: il pulsante **WEB** (con l'icona di lancio) nella barra superiore apre l'elenco completo, gli altri pulsanti aprono direttamente (`#edit=<id>`, `#settings`, `#keys`). Il server HTTP gira nello stesso processo con le stesse protezioni; uscendo dalla finestra si chiude l'app. Log in `~/.netrunner/netrunner.log`.

```sh
go build -trimpath -tags desktop -ldflags "-s -w" -o netrunner-desktop .                     # macOS (non serve cgo)
go build -trimpath -tags desktop -ldflags "-s -w -H=windowsgui" -o netrunner-desktop.exe .  # Windows (non serve cgo)
go build -trimpath -tags desktop -ldflags "-s -w" -o netrunner-desktop .                     # Linux: serve cgo e le librerie X11/OpenGL di sviluppo
```

Usa [Ebitengine](https://ebitengine.org) (`github.com/hajimehoshi/ebiten/v2`), solo in questa variante: le altre build non lo includono. Il pulsante "ingrandisci" (o il doppio click sulla barra in alto) su macOS porta la finestra al **tutto schermo di sistema**, in uno Space dedicato con barra dei menu e Dock nascosti; si entra e si esce anche con ⌃⌘F. Su Windows e Linux la finestra si ingrandisce fino allo schermo. L'audio parte spento al primo avvio; poi NetRunner ricorda l'ultima scelta (Ctrl+M o il pulsante) in `~/.netrunner/desktop.json`. `NETRUNNER_AUDIO=1` lo accende comunque all'avvio, `NETRUNNER_AUDIO=0` lo esclude del tutto. Gli effetti sonori dell'interfaccia web sono a parte: anche loro partono spenti e la scelta resta salvata nel browser. Su Linux si può accendere solo con `NETRUNNER_AUDIO=1` (senza un dispositivo audio Ebitengine fermerebbe la finestra).

Le varianti condividono dati e istanza singola: avviandone una mentre gira l'altra, la nuova prende il posto della vecchia.

### Compilazione al volo: cartella `scripts/`

Ogni script compila **tutte le varianti in parallelo** (console, tray e desktop HUD) in una cartella per sistema (`dist/windows`, `dist/macos`, `dist/linux`, così le compilazioni per sistemi diversi non si sovrascrivono) e al termine apre la cartella con l'eseguibile.

| Sistema | Comando | Risultato | Opzioni |
|---|---|---|---|
| Windows | doppio click su `scripts\build-windows.bat`, oppure `.\scripts\build-windows.ps1` | `netrunner.exe`, `netrunner-tray.exe`, `netrunner-desktop.exe` | `-Variant all\|both\|console\|tray\|desktop`, `-Arch amd64\|arm64\|386`, `-Test`, `-NoOpen` |
| macOS | `scripts/build-macos.sh` | `netrunner`, `NetRunner.app`, `NetRunnerHUD.app` | `all`, `both`, `console`, `tray`, `desktop`, `arm64`, `amd64`, `universal` (Apple Silicon + Intel), `--test`, `--no-open` |
| Linux | `scripts/build-linux.sh` | `netrunner`, `netrunner-tray`, `netrunner-desktop` | `all`, `both`, `console`, `tray`, `desktop`, `amd64`, `arm64`, `386`, `arm`, `--test`, `--no-open` |

Le varianti sono **indipendenti**: se una non si compila (per esempio la desktop su Linux senza le librerie grafiche) le altre vengono prodotte comunque; lo script elenca riuscite e fallite, toglie l'eventuale file vecchio della variante fallita (così non lo si scambia per nuovo) e termina con errore. Per default si compilano tutte le varianti (`all`); `both` compila solo console e tray, come prima. Su macOS la variante desktop diventa `NetRunnerHUD.app`, che a differenza di `NetRunner.app` ha l'icona nel Dock. Su Linux la variante desktop richiede cgo, quindi un compilatore C e le librerie di sviluppo X11/OpenGL (`--help` mostra i pacchetti), e si compila solo su Linux per l'architettura del PC: altrimenti lo script la salta con un avviso. Per default si compila per l'architettura del PC in uso. Gli argomenti del `.bat` passano allo script PowerShell (es. `build-windows.bat -Variant tray`). Su macOS, se gli strumenti di Xcode mancano, lo script avvisa e compila solo la versione da terminale.

`NetRunner.app` ha una firma locale (ad hoc). Se lo copi su un altro Mac scaricandolo, macOS potrebbe bloccarlo: aprilo con click destro → Apri, oppure `xattr -dr com.apple.quarantine NetRunner.app`.

### Icona

Su Windows `netrunner.exe` ha l'icona di NetRunner anche compilando a mano: le risorse sono nei file `rsrc_windows_*.syso` nella radice, che `go build` collega da solo quando compila per Windows. Sono generati da `web/favicon.svg`, insieme a `assets/netrunner.ico`, `assets/netrunner.png`, `assets/netrunner.icns` (icona di `NetRunner.app`) e `assets/tray.png` (icona della tray); se cambi la favicon, rigenerali con:

```sh
go generate .
```

(un test segnala se i file non sono più allineati alla favicon). Su macOS l'icona è quella di `NetRunner.app`; un eseguibile semplice, su macOS come su Linux, non ha un'icona propria. Su Linux puoi usare `assets/netrunner.png` (copiato anche in `dist/linux`) in un file `.desktop`.

### A mano

```sh
# Windows (PowerShell: $env:CGO_ENABLED = "0")
go build -trimpath -ldflags "-s -w" -o netrunner.exe .

# Linux / macOS
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o netrunner .

# Un altro sistema, es. da Bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/netrunner-linux-amd64 .

# Versione con tray
go build -trimpath -tags tray -ldflags "-s -w -H=windowsgui" -o netrunner-tray.exe .   # Windows
CGO_ENABLED=0 go build -trimpath -tags tray -ldflags "-s -w" -o netrunner-tray .       # Linux
CGO_ENABLED=1 go build -trimpath -tags tray -ldflags "-s -w" -o netrunner-tray .       # macOS (meglio lo script, che crea NetRunner.app)
```

Test: `go test ./...`

---

## Launcher personalizzati

![Impostazioni: launcher predefiniti per protocollo e scheda di un launcher con l'anteprima del comando](docs/impostazioni.png)

Un *launcher* dice quale programma avviare e con quali argomenti. Si gestiscono da **Impostazioni**, con l'anteprima del comando, oppure nello YAML:

```yaml
settings:
  default_launcher:
    ssh: windows-terminal   # usato dai server con launcher vuoto
    rdp: mstsc
launchers:
  - id: windows-terminal
    name: Windows Terminal (OpenSSH)
    protocol: ssh           # ssh | rdp | telnet | ftp | http | https | vnc | serial | local
    os: windows             # windows | linux | darwin; vuoto = tutti
    exe: wt.exe             # nome nel PATH o percorso completo
    args: [-w, "0", new-tab, ssh, -p, "{port}", "{keyArg}", "{target}"]
```

Un server sceglie un launcher con `launcher: <id>` (vuoto = predefinito del protocollo). "Aggiungi predefiniti mancanti" in Impostazioni recupera i launcher di NetRunner assenti dal tuo file.

| Segnaposto | Valore |
|---|---|
| `{host}` `{port}` `{user}` | dati del server (`{user}` può essere vuoto) |
| `{target}` | `user@host`, oppure `host` se l'utente è vuoto |
| `{keyPath}` / `{ppkPath}` | percorso della chiave / della sua versione PuTTY `.ppk` |
| `{keyArg}` / `{puttyKeyArg}` | i due argomenti `-i <percorso>`; vanno scritti da soli |
| `{path}` | percorso web (http/https); **se è vuoto l'argomento resta**, così `https://{host}:{port}{path}` funziona sempre |
| `{baud}` | velocità della seriale; per la seriale `{host}` è la porta (`COM3`) e `{port}` è vuoto |
| `{dir}` | cartella del terminale locale, con `~` e `%VARIABILI%` espansi; vuota se non indicata |

- **Un argomento con un segnaposto vuoto viene eliminato del tutto**: al programma non arrivano mai stringhe vuote.
- In `exe` puoi usare `~`, `$VAR` e `%VARIABILI%` (es. `%ProgramFiles%\PuTTY\putty.exe`). Se non è nel PATH, NetRunner guarda anche nelle cartelle di installazione tipiche.
- `.bat` e `.cmd` non sono ammessi, perché passerebbero da `cmd.exe`.

### Esempi

```yaml
# PuTTY (vuole la chiave .ppk)
- { id: putty, name: PuTTY, protocol: ssh, os: windows, exe: putty.exe,
    args: [-ssh, "{target}", -P, "{port}", "{puttyKeyArg}"] }

# Tabby
- { id: tabby, name: Tabby, protocol: ssh, os: windows, exe: Tabby.exe,
    args: [quickConnect, ssh, "{target}:{port}"] }

# MobaXterm (da adattare alla tua versione)
- { id: mobaxterm, name: MobaXterm, protocol: ssh, os: windows, exe: MobaXterm.exe,
    args: [-newtab, "ssh -p {port} {target}"] }

# Desktop remoto
- { id: mstsc, name: Desktop remoto, protocol: rdp, os: windows, exe: mstsc.exe,
    args: ["/v:{host}:{port}"] }

# Telnet e seriale con PuTTY
- { id: putty-telnet, name: PuTTY (Telnet), protocol: telnet, os: windows, exe: putty.exe,
    args: [-telnet, "{host}", -P, "{port}"] }
- { id: putty-serial, name: PuTTY (seriale), protocol: serial, os: windows, exe: putty.exe,
    args: [-serial, "{host}", -sercfg, "{baud}"] }

# FTP con WinSCP o FileZilla
- { id: winscp, name: WinSCP, protocol: ftp, os: windows, exe: WinSCP.exe,
    args: ["ftp://{user}@{host}:{port}/"] }
- { id: filezilla, name: FileZilla, protocol: ftp, os: windows, exe: filezilla.exe,
    args: ["ftp://{user}@{host}:{port}"] }

# Web nel browser predefinito (o in un browser preciso: exe: chrome.exe, args: ["https://..."])
- { id: browser-https, name: Browser predefinito, protocol: https, os: windows, exe: rundll32.exe,
    args: ["url.dll,FileProtocolHandler", "https://{host}:{port}{path}"] }

# VNC: "host::porta" indica la porta TCP in TigerVNC, RealVNC e UltraVNC
- { id: vncviewer, name: VNC Viewer, protocol: vnc, os: windows, exe: vncviewer.exe,
    args: ["{host}::{port}"] }

# Terminale locale: un solo argomento, che sparisce se la cartella è vuota.
# Per un profilo preciso aggiungi -p, "PowerShell" dopo new-tab
- { id: wt-local, name: Windows Terminal, protocol: local, os: windows, exe: wt.exe,
    args: [-w, "0", new-tab, "--startingDirectory={dir}"] }

# Linux
- { id: gnome-terminal, name: GNOME Terminal, protocol: ssh, os: linux, exe: gnome-terminal,
    args: [--, ssh, -p, "{port}", "{keyArg}", "{target}"] }
- { id: xfreerdp, name: FreeRDP, protocol: rdp, os: linux, exe: xfreerdp,
    args: ["/v:{host}:{port}", "/u:{user}"] }
```

- **Windows Terminal**: per un profilo e una scheda col nome dell'host, `args: [-w, "0", new-tab, -p, "SSH", --title, "{host}", ssh, -p, "{port}", "{keyArg}", "{target}"]`.
- **PuTTY**: se accanto alla chiave esiste `<chiave>.ppk` viene usata quella; altrimenti NetRunner propone la conversione in un nuovo file (su Windows apre PuTTYgen con la chiave caricata, su Linux e macOS converte da solo). Per una sessione salvata: `args: [-load, "NomeSessione"]`.
- **Tabby**: sintassi verificata sul sorgente (`app/lib/cli.ts`): `quickConnect <provider> [user@]host[:port]`. La CLI non accetta una chiave: NetRunner la carica in **ssh-agent** prima di avviarlo (vedi sotto). Per IPv6 usa un altro launcher.
- **MobaXterm** riceve il comando come una sola stringa: host, utente e porta sono validati, quindi resta sicuro, ma non aggiungere testo libero.
- **RDP**: le credenziali le gestisce il client (Gestione credenziali di Windows); NetRunner passa solo host e porta.
- **macOS**: i predefiniti aprono `ssh://` e `telnet://` in Terminal, `rdp://` con Windows App (Microsoft Remote Desktop), `vnc://` con Condivisione schermo, `ftp://` nel Finder (sola lettura) e gli URL web nel browser. Il comando `telnet` non è più incluso in macOS: installalo con `brew install telnet`. Per la seriale non c'è un predefinito, perché nessun client si avvia con gli argomenti senza passare da una shell: aggiungine uno a mano (es. un'app come CoolTerm o Serial).

---

## Link alle note

Ogni server può avere un link (campo `link`) che si apre dall'icona sulla riga: una pagina web (DokuWiki, Confluence…) o il link di un'app, come `obsidian://open?vault=Esempio&file=server%2Fweb-01`, `onenote:` o `notion://`. Gli schemi che eseguono codice o aprono file locali (`javascript:`, `data:`, `file:`, `ms-msdt:`…) sono rifiutati, anche se scritti a mano nello YAML.

## Temi

Dalla tendina in alto, da **Impostazioni → Aspetto** o con `Alt+T`:

| Tema | Stile |
|---|---|
| **Neon** (predefinito) | nero profondo, ciano e magenta |
| **Fosforo** | monitor a fosfori verdi |
| **Ambra** | terminale ambra anni '80 |
| **Classico** | neutro, caratteri di sistema |
| **Netrunner mode** | cyberpunk estremo e animato |

In **Aspetto** si regolano anche densità (compatta o comoda), dimensione del testo e dell'interfaccia, e il **grafo dei server** sullo sfondo: cartelle e server collegati come nell'albero, con il colore del ping, animato e solo decorativo. Queste scelte sono ricordate nel browser, non in `servers.yaml`.

**Netrunner mode** aggiunge, solo mentre è attivo: sequenza di avvio "JACK IN", HUD con mirino, telemetria e radar, testo che si decifra, onde d'urto e glitch quando un server cade, pioggia di codice occasionale, un grafo più fitto e suoni sintetizzati (spenti per default). Gli effetti non intercettano il mouse e si spengono con i movimenti ridotti del sistema.

**Creare un tema**: `web/style.css` contiene solo la struttura, `web/themes/<id>.css` solo i valori (colori, caratteri, forme, icone). Copia un tema, cambia la prima riga `/* @theme Nome | descrizione */` e i valori, e ricompila: compare da solo nell'elenco. Le variabili sono descritte in testa a `web/style.css`.

---

## Chiavi SSH

<img src="docs/chiavi.png" width="420" alt="Pannello Chiavi: stato di ssh-agent e una chiave con impronta, percorsi e installazione sul server">

Il pannello **Chiavi** elenca le chiavi di `~/.ssh` (tipo, fingerprint, data, server che le usano) e permette di:

- **creare** una chiave ed25519, con commento e passphrase facoltativa; i file esistenti non vengono mai sovrascritti;
- copiare la pubblica o il suo percorso, aprire la cartella, rigenerare la `.pub` mancante;
- **installarla su un server**: in automatico con la password, con un comando da incollare (Linux/macOS, Windows utente normale o amministratore) o copiando la pubblica nel pannello del provider.

L'installazione automatica fa quello che farebbe `ssh-copy-id`:

1. chiede la password una sola volta, solo in memoria;
2. mostra il **fingerprint della host key** da confermare se l'host non è in `known_hosts`, poi lo aggiunge; se la chiave dell'host è cambiata, si ferma;
3. crea `~/.ssh` (700) e `authorized_keys` (600) e aggiunge la chiave **solo se manca**;
4. verifica il login con la sola chiave e associa la chiave al server nello YAML.

Richiede un server con shell POSIX; per Windows usa il comando da incollare. "Prova accesso con chiave", nel dettaglio del server, verifica il login senza eseguire nulla.

**ssh-agent.** Per i client che non accettano `-i` (come Tabby), NetRunner carica la chiave nell'agent prima di connettere, chiedendo la passphrase se serve. Se su Windows l'agent non è attivo propone di attivarlo (con conferma UAC). Su Linux e macOS usa `SSH_AUTH_SOCK`.

## Strumenti di rete

![Strumenti di rete: scheda Nmap con il profilo Quick recon e il comando che verrà eseguito](docs/rete-nmap.png)

Il pulsante **Rete** in alto (o "Strumenti di rete" nel dettaglio di un server) apre:

| Scheda | Cosa fa |
|---|---|
| **Porte** | scansione TCP (porte comuni, di gestione o un elenco come `22,80,8000-8100`, max 5000) con riconoscimento di servizio e software, sistema probabile e "+ Server" per creare il server trovato |
| **Verifica porta** | una porta: aperta, chiusa o filtrata, con il tempo di connessione |
| **DNS** | A, AAAA, CNAME, MX, NS, TXT o PTR, con il DNS di sistema o uno indicato |
| **Percorso** | `tracert` su Windows; `mtr`, `traceroute` o `tracepath` su Linux e macOS |
| **Nmap** | cinque profili di `nmap` (va installato a parte), con l'output in diretta; vedi sotto |
| **Certificato TLS** | catena, nomi, scadenza, validità, versione, cifratura e **livello post-quantum** |
| **Ping continuo** | un ping al secondo con grafico e statistiche |
| **Wake-on-LAN** | accende un PC della rete locale; il MAC si salva nel server |
| **Subnet calculator** | IPv4 e IPv6, solo nel browser |

**Nmap**: la destinazione può essere un host, un IP o una rete CIDR (al massimo `/16` in IPv4, `/112` in IPv6). Su un solo host i profili di porte aggiungono `-Pn`, così un firewall che blocca il ping non fa sembrare l'host spento. NetRunner cerca `nmap` nelle cartelle di sistema (`/usr/bin`, `/usr/local/bin`, `/opt/homebrew/bin`…) o, su Windows, in `Program Files\Nmap` e `Program Files (x86)\Nmap`; non nel PATH.

| Profilo | Comando | Cosa fa |
|---|---|---|
| **Host discovery** | `nmap -sn -T4` | quali host di una rete sono accesi, senza toccare le porte |
| **Quick recon** | `nmap -T4 -F -sV --version-light --open` | le 100 porte TCP più comuni, con servizi e versioni (riconoscimento leggero) |
| **Deep enumeration** | `nmap -T4 -p- -sV -sC --open` | tutte le 65535 porte TCP, versioni e script NSE predefiniti; lento |
| **Vulnerability scan** | `nmap -T4 -sV --script vuln` | script NSE della categoria `vuln` sulle 1000 porte comuni; alcuni sono invasivi |
| **UDP scan** | `nmap -sU -T4 --top-ports 100 --open` | le 100 porte UDP più comuni; richiede root/amministratore |

La scansione UDP, e su Windows quelle che usano Npcap, richiedono privilegi elevati: se mancano NetRunner lo dice e suggerisce come fare.

**Post-quantum**: NetRunner distingue lo *scambio di chiavi*, che protegge la riservatezza ("harvest now, decrypt later") e per TLS riconosce gli ibridi ML-KEM, per SSH `mlkem768x25519-sha256` e `sntrup761x25519-sha512`, dal *certificato* (firme ML-DSA), che oggi è quasi sempre classico: è normale.

Gli strumenti, tranne alcuni profili nmap, non richiedono diritti di amministratore e non contattano servizi esterni. **Scansiona solo server tuoi o per cui hai l'autorizzazione.**

---

## Sicurezza

- **Solo localhost**: il server HTTP ascolta su `127.0.0.1` (porta 47800 o una libera).
- **Token**: a ogni avvio un token casuale di 32 byte, scambiato subito con un cookie `HttpOnly; SameSite=Strict`. Senza token o cookie valido: `401`.
- **Origine**: le richieste che modificano dati o avviano processi devono avere un `Origin` locale; `Host` è controllato sempre (contro il DNS rebinding).
- **Niente shell**: i client partono con `exec.Command(eseguibile, argomenti...)`, mai con `cmd /c` o `sh -c`.
- **Validazione**: host (o porta seriale), utente, porta, percorso web e chiave sono validati al salvataggio e prima di ogni lancio; i valori che iniziano con `-` sono rifiutati.
- **Nessuna password su disco**, né nello YAML né nei log.
- **Content-Security-Policy** senza codice inline; i testi entrano nella pagina sempre come testo.
- **Strumenti esterni** (`tracert`, `traceroute`, `nmap`…) avviati solo dalle cartelle di sistema o di installazione; al massimo due scansioni alla volta, nmap compreso; Wake-on-LAN solo verso reti locali.
- **Salvataggio atomico** dello YAML (file temporaneo e rinomina), con la copia `servers.yaml.bak`.
- Il token è anche in `~/.netrunner/instance.json` (per la seconda istanza) e cambia a ogni avvio.

---

## Per sviluppatori

```
main.go               avvio, istanza singola, apertura del browser
ui_console.go         presentazione con console (build predefinita)
ui_tray.go, tray_*.go presentazione con icona nella tray (-tags tray)
ui_desktop.go         finestra desktop HUD (-tags desktop)
gui_*.go              dialoghi d'errore, PATH e log condivisi da tray e desktop
internal/desktop/     finestra HUD con Ebitengine: anelli di pulsanti, animazioni, audio
internal/store/       modello, YAML atomico, validazione, operazioni sull'albero
internal/launcher/    segnaposto, ricerca dell'eseguibile, avvio senza shell, default per OS
internal/ping/        scheduler ICMP con limite di concorrenza
internal/sshkeys/     chiavi: elenco, generazione, installazione remota
internal/sshagent/    ssh-agent e servizio Windows
internal/nettools/    porte e servizi, DNS, traceroute, nmap, TLS, Wake-on-LAN
internal/netutil/     blocchi del firewall locale, conversione dei tempi
internal/pubsub/      eventi per gli stream SSE
internal/server/      HTTP, autenticazione, API JSON, SSE, temi
web/                  index.html, boot.js, fx.js, style.css, themes/*.css (go:embed)
web/app/              interfaccia divisa per area (core, tree, connect, side, ping, keys, settings,
                      shortcuts, net, graph, main): script classici caricati in ordine
tools/winres/         genera icona e risorse Windows (rsrc_windows_*.syso) da web/favicon.svg
scripts/              compilazione al volo per Windows, macOS e Linux
assets/               netrunner.ico, .icns, .png, tray.png (generati)
```

API JSON sotto `/api`, con il cookie di sessione o l'header `X-NetRunner-Token`:

| Percorso | Descrizione |
|---|---|
| `GET /tree` · `POST /reload` · `POST /datafile/reveal` | configurazione · rilettura · apre la cartella del file |
| `POST /servers` · `PUT/DELETE /servers/{id}` · `POST /servers/{id}/duplicate`, `/move` | server |
| `POST /folders` · `PUT/DELETE /folders/{id}` · `POST /folders/{id}/move` | cartelle |
| `PUT /settings` · `POST /launchers/preview` · `GET /launchers/status`, `/launchers/defaults` | impostazioni e launcher |
| `GET /servers/{id}/command` · `POST /servers/{id}/connect`, `/convert-ppk`, `/test-key` | connessione |
| `POST /ping` · `POST /servers/{id}/ping` | ping |
| `GET/POST /keys` · `POST /keys/install` · `POST /keys/{name}/pub`, `/reveal` | chiavi |
| `GET /agent` · `POST /agent/enable`, `/agent/keys` | ssh-agent |
| `POST /net/scan`, `/net/trace`, `/net/nmap` (NDJSON in streaming) · `/net/dns`, `/net/tls`, `/net/ping`, `/net/wol` | strumenti di rete |
| `GET /themes` · `GET /events` (SSE) · `GET /health` · `POST /shutdown` | temi, eventi, uso interno |

Dipendenze: `gopkg.in/yaml.v3`, `github.com/prometheus-community/pro-bing`, `golang.org/x/crypto`, `golang.org/x/sys`; solo nella variante con tray anche `fyne.io/systray` e `github.com/godbus/dbus/v5`.

Prima di pubblicare:

```sh
gofmt -l . && go vet ./... && go vet -tags tray . && go vet -tags desktop . && go test ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
```

## Licenza

MIT: vedi [LICENSE](LICENSE).
