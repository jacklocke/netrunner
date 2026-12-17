// NetRunner: gestore di server personale con interfaccia web locale e,
// nella variante -tags desktop, una finestra HUD.
package main

// Icona dell'eseguibile Windows (rsrc_windows_*.syso) e assets/netrunner.ico,
// generate da web/favicon.svg.
//go:generate go run ./tools/winres

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/jacklocke/netrunner/internal/launcher"
	"github.com/jacklocke/netrunner/internal/ping"
	"github.com/jacklocke/netrunner/internal/server"
	"github.com/jacklocke/netrunner/internal/sshagent"
	"github.com/jacklocke/netrunner/internal/store"
	"github.com/jacklocke/netrunner/web"
)

const defaultPort = 47800

// instanceInfo è scritto in ~/.netrunner/instance.json per l'istanza singola.
type instanceInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	// PID non è usato dal programma: serve a chi apre il file a mano per
	// capire quale processo è in esecuzione.
	PID int `json:"pid"`
}

func main() {
	noBrowser := flag.Bool("no-browser", false, "non aprire il browser all'avvio")
	dataDir := flag.String("data", "", "cartella dati (predefinita: ~/.netrunner)")
	sshDir := flag.String("ssh-dir", "", "cartella delle chiavi SSH (predefinita: ~/.ssh)")
	enableAgent := flag.Bool(sshagent.EnableFlag, false, "uso interno: attiva il servizio ssh-agent (richiede amministratore)")
	flag.Parse()

	// Processo elevato lanciato da NetRunner stesso (conferma UAC): fa solo
	// questo e termina, senza avviare il server web.
	if *enableAgent {
		if err := sshagent.EnableService(); err != nil {
			os.Exit(1)
		}
		return
	}

	err := func() error {
		dirs, err := resolveDirs(*dataDir, *sshDir)
		if err != nil {
			return err
		}
		// L'interfaccia (console, icona nella tray o finestra desktop) dipende
		// dalla build: vedi ui_console.go, ui_tray.go e ui_desktop.go.
		u := newUI(dirs.data)
		a, err := start(dirs, u.notice, !*noBrowser)
		if err != nil || a == nil { // a == nil: ci ha pensato l'istanza già attiva
			return err
		}
		defer a.cleanup()
		return u.run(a, !*noBrowser)
	}()
	if err != nil {
		fail(err)
		os.Exit(1)
	}
}

type dirs struct{ data, ssh string }

func resolveDirs(dataDir, sshDir string) (dirs, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return dirs{}, fmt.Errorf("cartella utente non trovata: %w", err)
	}
	if dataDir == "" {
		dataDir = filepath.Join(home, ".netrunner")
	}
	if sshDir == "" {
		sshDir = filepath.Join(home, ".ssh")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return dirs{}, err
	}
	return dirs{data: dataDir, ssh: sshDir}, nil
}

// ui è il modo in cui NetRunner si presenta: console con banner,
// icona nella tray (-tags tray) o finestra HUD (-tags desktop).
type ui interface {
	// notice mostra un messaggio informativo (console o file di log).
	notice(msg string)
	// run presenta l'app e blocca fino alla sua chiusura.
	run(a *app, openBrowser bool) error
}

// app è un'istanza avviata: il server è pronto ma non serve ancora richieste.
type app struct {
	url      string // URL con il token, da aprire nel browser
	port     int
	dataFile string
	ctx      context.Context // chiuso quando l'app deve terminare
	stop     func()          // chiede la chiusura (menu "Esci", /api/shutdown, segnali)
	serve    func() error    // serve le richieste finché ctx non è chiuso
	cleanup  func()

	// Usati dalla finestra desktop (-tags desktop).
	token  string
	store  *store.Store
	pinger *ping.Scheduler
}

// start prepara un'istanza di NetRunner. Se ne risponde già una della stessa
// versione apre solo il browser su quella e restituisce (nil, nil).
func start(d dirs, notice func(string), openBrowser bool) (*app, error) {
	instPath := filepath.Join(d.data, "instance.json")

	// Istanza singola: se ne risponde già una della stessa versione, apriamo
	// solo il browser. Se è una versione diversa (es. dopo un aggiornamento,
	// o la variante con tray al posto di quella con console), la chiudiamo e
	// prendiamo il suo posto.
	build := buildID()
	if inst, otherBuild, ok := existingInstance(instPath); ok {
		if otherBuild == build {
			notice("NetRunner è già in esecuzione: apro il browser sull'istanza esistente.")
			if !openBrowser {
				return nil, nil
			}
			return nil, launcher.OpenURL(authURL(inst.Port, inst.Token))
		}
		notice("È in esecuzione un'altra versione di NetRunner: la chiudo e avvio questa.")
		stopInstance(inst)
	}

	st, err := store.Open(filepath.Join(d.data, "servers.yaml"), func() *store.Config {
		return launcher.ExampleConfig(runtime.GOOS)
	})
	if err != nil {
		return nil, fmt.Errorf("impossibile leggere la configurazione: %w", err)
	}
	// Configurazioni create prima dei protocolli telnet, ftp, web, vnc,
	// seriale e locale: aggiungiamo i launcher predefiniti che mancano (se non
	// manca nulla Update non riscrive il file). Con il file non valido non si
	// tocca niente: l'interfaccia mostra l'errore.
	if _, _, lerr := st.View(); lerr == nil {
		if err := st.Update(func(c *store.Config) error {
			launcher.AddMissingProtocols(c, runtime.GOOS)
			return nil
		}); err != nil {
			log.Printf("avviso: impossibile aggiungere i launcher dei nuovi protocolli: %v", err)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(defaultPort))
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("impossibile aprire una porta locale: %w", err)
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port

	token, err := server.NewToken()
	if err != nil {
		ln.Close()
		return nil, err
	}
	if err := writeInstance(instPath, instanceInfo{Port: port, Token: token, PID: os.Getpid()}); err != nil {
		log.Printf("avviso: impossibile scrivere %s: %v", instPath, err)
	}

	// Su Windows la chiusura della console arriva come SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	srv := server.New(st, token, port, web.FS, d.ssh)
	pinger := ping.New(st, nil)
	srv.SetPinger(pinger)
	srv.SetShutdown(build, stop)
	st.OnChange(srv.TreeChanged)
	st.OnChange(pinger.ConfigChanged)
	go pinger.Run(ctx)
	go watchFile(ctx, st)
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}

	serve := func() error {
		errc := make(chan error, 1)
		go func() { errc <- httpSrv.Serve(ln) }()
		select {
		case <-ctx.Done():
			srv.Close() // chiude gli stream SSE, altrimenti Shutdown li aspetterebbe
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shutdownCtx)
			return nil
		case err := <-errc:
			stop()
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		}
	}
	return &app{
		url:      authURL(port, token),
		port:     port,
		dataFile: st.Path(),
		ctx:      ctx,
		stop:     stop,
		serve:    serve,
		token:    token,
		store:    st,
		pinger:   pinger,
		cleanup: func() {
			stop()
			removeInstance(instPath, token)
		},
	}, nil
}

// runConsole è la presentazione classica: banner nel terminale, e chiudendo
// il terminale (o con Ctrl+C) si chiude l'app.
func runConsole(a *app, openBrowser bool) error {
	clearScreen()
	fmt.Print(banner)
	fmt.Println("NetRunner in ascolto su http://127.0.0.1:" + strconv.Itoa(a.port))
	fmt.Println("File dati: " + a.dataFile)
	fmt.Println("Se il browser non si apre, visita:\n  " + a.url)
	fmt.Println("Chiudi questa finestra (o premi Ctrl+C) per terminare NetRunner.")
	if openBrowser {
		if err := launcher.OpenURL(a.url); err != nil {
			log.Printf("avviso: impossibile aprire il browser: %v", err)
		}
	}
	return a.serve()
}

// watchFile controlla ogni 10 secondi se servers.yaml è stato modificato da
// fuori; in quel caso lo store lo rilegge e avvisa interfaccia e ping.
func watchFile(ctx context.Context, st *store.Store) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			st.CheckForChanges()
		}
	}
}

func authURL(port int, token string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/auth?token=%s", port, token)
}

func writeInstance(path string, info instanceInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// removeInstance cancella instance.json solo se appartiene ancora a questa
// istanza: una versione nuova potrebbe averlo già riscritto.
func removeInstance(path, token string) {
	var info instanceInfo
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &info) == nil && info.Token == token {
		_ = os.Remove(path)
	}
}

// buildID identifica l'eseguibile in esecuzione (percorso, dimensione e data),
// così una seconda istanza capisce se sta girando una versione diversa.
func buildID() string {
	exe, err := os.Executable()
	if err != nil {
		return "?"
	}
	st, err := os.Stat(exe)
	if err != nil {
		return exe
	}
	return fmt.Sprintf("%s|%d|%d", exe, st.Size(), st.ModTime().Unix())
}

// callInstance invia all'istanza indicata una richiesta autenticata con il
// token nell'header (non serve il cookie del browser).
func callInstance(info instanceInfo, method, path string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", info.Port, path), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(server.TokenHeader, info.Token)
	return (&http.Client{Timeout: timeout}).Do(req)
}

// stopInstance chiede all'istanza indicata di chiudersi e aspetta che liberi la porta.
func stopInstance(info instanceInfo) {
	if resp, err := callInstance(info, http.MethodPost, "/api/shutdown", 2*time.Second); err == nil {
		resp.Body.Close()
	}
	for i := 0; i < 30; i++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", info.Port))
		if err == nil {
			ln.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// existingInstance verifica se l'istanza registrata in instance.json risponde
// davvero e ne restituisce l'identificativo di build.
func existingInstance(path string) (instanceInfo, string, bool) {
	var info instanceInfo
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &info) != nil || info.Port == 0 || info.Token == "" {
		return info, "", false
	}
	resp, err := callInstance(info, http.MethodGet, "/api/health", time.Second)
	if err != nil {
		return info, "", false
	}
	defer resp.Body.Close()
	var body struct {
		App   string `json:"app"`
		Build string `json:"build"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil || body.App != "netrunner" {
		return info, "", false
	}
	return info, body.Build, true
}
