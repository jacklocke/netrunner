// Package server espone l'interfaccia web e le API JSON di NetRunner.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"runtime"
	"strconv"
	"sync"

	"github.com/jacklocke/netrunner/internal/launcher"
	"github.com/jacklocke/netrunner/internal/ping"
	"github.com/jacklocke/netrunner/internal/pubsub"
	"github.com/jacklocke/netrunner/internal/store"
)

// Server raccoglie le dipendenze delle API.
type Server struct {
	store  *store.Store
	token  string
	port   string
	web    fs.FS
	sshDir string
	mux    *http.ServeMux

	pinger     *ping.Scheduler
	tree       pubsub.Hub[int64] // versioni della configurazione, per gli stream SSE
	shutdown   chan struct{}
	closeOnce  sync.Once
	build      string
	onShutdown func()
	probe      ping.ProbeFunc // ping singolo degli strumenti di rete (nil = ICMP); sostituibile nei test
}

// SetPinger collega lo scheduler dei ping (opzionale, utile nei test).
func (s *Server) SetPinger(p *ping.Scheduler) { s.pinger = p }

// New crea il server. port è la porta su cui si ascolta (per i controlli
// Host/Origin); sshDir è la cartella delle chiavi (~/.ssh).
func New(st *store.Store, token string, port int, web fs.FS, sshDir string) *Server {
	s := &Server{store: st, token: token, port: strconv.Itoa(port), web: web, sshDir: sshDir, mux: http.NewServeMux(), shutdown: make(chan struct{})}
	s.routes()
	return s
}

// Handler restituisce l'handler HTTP con tutti i controlli di sicurezza.
func (s *Server) Handler() http.Handler { return s.guard(s.mux) }

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /auth", s.handleAuth)
	m.Handle("GET /", http.FileServerFS(s.web))

	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/tree", s.handleTree)
	m.HandleFunc("POST /api/reload", s.handleReload)
	m.HandleFunc("POST /api/datafile/reveal", s.handleRevealDataFile)

	m.HandleFunc("POST /api/servers", s.handleCreateServer)
	m.HandleFunc("PUT /api/servers/{id}", s.handleUpdateServer)
	m.HandleFunc("DELETE /api/servers/{id}", s.handleDeleteServer)
	m.HandleFunc("POST /api/servers/{id}/duplicate", s.handleDuplicateServer)
	m.HandleFunc("POST /api/servers/{id}/move", s.handleMove((*store.Config).MoveServer))

	m.HandleFunc("POST /api/folders", s.handleCreateFolder)
	m.HandleFunc("PUT /api/folders/{id}", s.handleRenameFolder)
	m.HandleFunc("DELETE /api/folders/{id}", s.handleDeleteFolder)
	m.HandleFunc("POST /api/folders/{id}/move", s.handleMove((*store.Config).MoveFolder))

	m.HandleFunc("PUT /api/settings", s.handlePutSettings)
	m.HandleFunc("POST /api/launchers/preview", s.handlePreview)
	m.HandleFunc("GET /api/launchers/status", s.handleLauncherStatus)
	m.HandleFunc("GET /api/launchers/defaults", s.handleDefaultLaunchers)
	m.HandleFunc("POST /api/shutdown", s.handleShutdown)
	m.HandleFunc("GET /api/themes", s.handleThemes)
	m.HandleFunc("GET /api/agent", s.handleAgentStatus)
	m.HandleFunc("POST /api/agent/enable", s.handleAgentEnable)
	m.HandleFunc("POST /api/agent/keys", s.handleAgentAdd)

	m.HandleFunc("GET /api/servers/{id}/command", s.handleCommand)
	m.HandleFunc("POST /api/servers/{id}/connect", s.handleConnect)
	m.HandleFunc("POST /api/servers/{id}/convert-ppk", s.handleConvertPPK)

	m.HandleFunc("GET /api/keys", s.handleListKeys)
	m.HandleFunc("POST /api/keys", s.handleCreateKey)
	m.HandleFunc("POST /api/keys/install", s.handleInstallKey)
	m.HandleFunc("POST /api/keys/{name}/pub", s.handleRegeneratePub)
	m.HandleFunc("POST /api/keys/{name}/reveal", s.handleRevealKey)
	m.HandleFunc("POST /api/servers/{id}/test-key", s.handleTestKey)

	m.HandleFunc("POST /api/net/scan", s.handleNetScan)
	m.HandleFunc("POST /api/net/trace", s.handleNetTrace)
	m.HandleFunc("POST /api/net/nmap", s.handleNetNmap)
	m.HandleFunc("POST /api/net/dns", s.handleNetDNS)
	m.HandleFunc("POST /api/net/tls", s.handleNetTLS)
	m.HandleFunc("POST /api/net/ping", s.handleNetPing)
	m.HandleFunc("POST /api/net/wol", s.handleNetWOL)

	m.HandleFunc("GET /api/events", s.handleEvents)
	m.HandleFunc("POST /api/ping", s.handlePingAll)
	m.HandleFunc("POST /api/servers/{id}/ping", s.handlePingOne)
}

// ---- helper JSON ----

type errorBody struct {
	Error  string             `json:"error"`
	Fields []store.FieldError `json:"fields,omitempty"`
	// Usati per la conferma di eliminazione di una cartella non vuota.
	Servers int `json:"servers,omitempty"`
	Folders int `json:"folders,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

// writeStoreError traduce gli errori del modello in risposte HTTP comprensibili.
func writeStoreError(w http.ResponseWriter, err error) {
	var ve *store.ValidationError
	var ne *store.NotEmptyError
	switch {
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "Controlla i campi evidenziati", Fields: ve.Fields})
	case errors.As(err, &ne):
		writeJSON(w, http.StatusConflict, errorBody{Error: ne.Error(), Servers: ne.Servers, Folders: ne.Folders})
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "Elemento non trovato (forse è stato eliminato o il file è cambiato)")
	case errors.Is(err, store.ErrCycle):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrFileInvalid):
		writeError(w, http.StatusConflict, err.Error())
	default:
		// Il dettaglio va nella console; all'utente arriva un messaggio
		// comprensibile. Gli errori su file (es. servers.yaml bloccato da un
		// altro programma) restano esplicativi perché l'utente può risolverli.
		log.Printf("errore: %v", err)
		msg := "Errore interno: operazione non riuscita (i dettagli sono nella console di NetRunner)"
		var pe *fs.PathError
		if errors.As(err, &pe) {
			msg = "Impossibile accedere a " + pe.Path + ": " + pe.Err.Error()
		}
		writeError(w, http.StatusInternalServerError, msg)
	}
}

// update applica fn alla configurazione con store.Update; in caso di errore
// risponde al client e restituisce false.
func (s *Server) update(w http.ResponseWriter, fn func(c *store.Config) error) bool {
	if err := s.store.Update(fn); err != nil {
		writeStoreError(w, err)
		return false
	}
	return true
}

// readJSON decodifica il corpo della richiesta (al massimo 1 MiB).
//
// Password e passphrase arrivano qui come stringhe Go: non si possono
// cancellare dalla memoria (assegnare "" non sovrascrive i byte), quindi non
// ci si prova. Restano solo per la durata della richiesta e non vengono mai
// salvate né scritte nei log; le copie in []byte passate ad altri pacchetti
// si azzerano con clear.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeJSON(w, r, v, false)
}

// readOptionalJSON è readJSON per le richieste in cui il corpo può mancare: in
// quel caso v resta com'è.
func readOptionalJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeJSON(w, r, v, true)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any, optional bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	err := json.NewDecoder(r.Body).Decode(v)
	if optional && errors.Is(err, io.EOF) { // corpo vuoto
		return true
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "Richiesta non valida: JSON malformato")
		return false
	}
	return true
}

// ---- handler ----

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"app": "netrunner", "build": s.build})
}

type treeResponse struct {
	Config    *store.Config `json:"config"`
	Version   int64         `json:"version"`
	Path      string        `json:"path"`
	GOOS      string        `json:"goos"` // per filtrare i launcher del sistema corrente
	LoadError string        `json:"loadError,omitempty"`
	// Schemi vietati nei link alle note: l'interfaccia non li rende cliccabili.
	BlockedSchemes []string `json:"blockedSchemes"`
}

func (s *Server) handleTree(w http.ResponseWriter, r *http.Request) {
	cfg, ver, lerr := s.store.View()
	resp := treeResponse{Config: cfg, Version: ver, Path: s.store.Path(), GOOS: runtime.GOOS, BlockedSchemes: store.BlockedSchemes()}
	if lerr != nil {
		resp.LoadError = lerr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Reload(); err != nil {
		writeStoreError(w, err)
		return
	}
	s.handleTree(w, r)
}

// handleRevealDataFile apre la cartella di servers.yaml nel file manager.
func (s *Server) handleRevealDataFile(w http.ResponseWriter, r *http.Request) {
	reveal(w, s.store.Path())
}

// prepareServer normalizza e valida un server ricevuto dal client.
func prepareServer(c *store.Config, srv *store.Server) error {
	store.NormalizeServer(srv)
	if err := store.ValidateServer(srv); err != nil {
		return err
	}
	return store.ValidateServerRefs(c, srv)
}

func (s *Server) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderID string       `json:"folderId"`
		Server   store.Server `json:"server"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	srv := req.Server
	if s.update(w, func(c *store.Config) error {
		if err := prepareServer(c, &srv); err != nil {
			return err
		}
		return c.AddServer(req.FolderID, &srv)
	}) {
		writeJSON(w, http.StatusCreated, srv)
	}
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	var srv store.Server
	if !readJSON(w, r, &srv) {
		return
	}
	id := r.PathValue("id")
	if s.update(w, func(c *store.Config) error {
		if err := prepareServer(c, &srv); err != nil {
			return err
		}
		return c.ReplaceServer(id, &srv)
	}) {
		writeJSON(w, http.StatusOK, srv)
	}
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.update(w, func(c *store.Config) error { return c.DeleteServer(id) }) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleDuplicateServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var dup *store.Server
	if s.update(w, func(c *store.Config) (err error) {
		dup, err = c.DuplicateServer(id)
		return err
	}) {
		writeJSON(w, http.StatusCreated, dup)
	}
}

type moveRequest struct {
	FolderID string `json:"folderId"` // cartella di destinazione ("" = radice)
	Index    *int   `json:"index"`    // posizione nella destinazione; assente = in fondo
}

func (m moveRequest) index() int {
	if m.Index == nil {
		return -1
	}
	return *m.Index
}

// handleMove sposta un server o una cartella: move è Config.MoveServer o
// Config.MoveFolder.
func (s *Server) handleMove(move func(c *store.Config, id, folderID string, index int) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req moveRequest
		if !readJSON(w, r, &req) {
			return
		}
		id := r.PathValue("id")
		if s.update(w, func(c *store.Config) error { return move(c, id, req.FolderID, req.index()) }) {
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ParentID string `json:"parentId"`
		Name     string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	var f *store.Folder
	if s.update(w, func(c *store.Config) (err error) {
		f, err = c.AddFolder(req.ParentID, req.Name)
		return err
	}) {
		writeJSON(w, http.StatusCreated, f)
	}
}

func (s *Server) handleRenameFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	if s.update(w, func(c *store.Config) error { return c.RenameFolder(id, req.Name) }) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	force := r.URL.Query().Get("force") == "true"
	if s.update(w, func(c *store.Config) error { return c.DeleteFolder(id, force) }) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// handlePutSettings salva insieme impostazioni ed elenco dei launcher.
// I server che puntano a un launcher eliminato (o di altro protocollo)
// tornano al predefinito.
func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Settings  store.Settings   `json:"settings"`
		Launchers []store.Launcher `json:"launchers"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Launchers == nil {
		writeError(w, http.StatusBadRequest, "Elenco dei launcher mancante")
		return
	}
	// I campi dei launcher, le impostazioni e gli id duplicati li controlla
	// store.ValidateConfig dentro Update (con nomi "launchers.<i>.<campo>");
	// qui resta solo la sintassi dei segnaposto, che è del pacchetto launcher.
	tmpl := &store.ValidationError{}
	for i := range in.Launchers {
		if err := launcher.CheckTemplate(&in.Launchers[i]); err != nil {
			tmpl.Fields = append(tmpl.Fields, store.FieldError{Field: "launchers." + strconv.Itoa(i) + ".args", Message: err.Error()})
		}
	}
	if len(tmpl.Fields) > 0 {
		writeStoreError(w, tmpl)
		return
	}
	if s.update(w, func(c *store.Config) error {
		c.Launchers = in.Launchers
		c.Settings = in.Settings
		for _, srv := range c.AllServers() {
			if l := c.FindLauncher(srv.Launcher); srv.Launcher != "" && (l == nil || l.Protocol != srv.Protocol) {
				srv.Launcher = ""
			}
		}
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
