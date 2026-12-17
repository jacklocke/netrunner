package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"runtime"

	"github.com/jacklocke/netrunner/internal/launcher"
	"github.com/jacklocke/netrunner/internal/store"
)

func (s *Server) launchCtx(lenient bool) launcher.Context {
	return launcher.Context{SSHDir: s.sshDir, GOOS: runtime.GOOS, Lenient: lenient}
}

// writeLaunchError risponde con il codice e il suggerimento del launcher.
func writeLaunchError(w http.ResponseWriter, err error) {
	var le *launcher.Error
	if errors.As(err, &le) {
		writeJSON(w, http.StatusUnprocessableEntity, le)
		return
	}
	writeStoreError(w, err)
}

// findServer restituisce la configurazione (sola lettura) e il server indicato;
// se non esiste risponde 404.
func (s *Server) findServer(w http.ResponseWriter, id string) (*store.Config, *store.Server, bool) {
	cfg, _, _ := s.store.View()
	srv, _, _ := cfg.FindServer(id)
	if srv == nil {
		writeStoreError(w, store.ErrNotFound)
		return nil, nil, false
	}
	return cfg, srv, true
}

type commandInfo struct {
	LauncherID   string `json:"launcherId"`
	LauncherName string `json:"launcherName"`
	Command      string `json:"command"`
	Error        string `json:"error,omitempty"`
	SSHCommand   string `json:"sshCommand,omitempty"`
}

// handleCommand restituisce la riga di comando che verrebbe usata (per copiarla).
func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	cfg, srv, ok := s.findServer(w, r.PathValue("id"))
	if !ok {
		return
	}
	info := commandInfo{}
	if l, err := launcher.Pick(cfg, srv); err != nil {
		info.Error = err.Error()
	} else {
		info.LauncherID, info.LauncherName = l.ID, l.Name
		if c, err := launcher.Build(l, srv, s.launchCtx(true)); err != nil {
			info.Error = err.Error()
		} else {
			info.Command = launcher.CommandLine(c.Exe, c.Args, runtime.GOOS)
		}
	}
	if srv.Protocol == store.ProtoSSH {
		if c, err := launcher.SSHVariant(srv, s.launchCtx(true)); err == nil {
			info.SSHCommand = launcher.CommandLine(c.Exe, c.Args, runtime.GOOS)
		}
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	cfg, srv, ok := s.findServer(w, r.PathValue("id"))
	if !ok {
		return
	}
	// Corpo facoltativo: {"launcher": "<id>"} per usare un launcher diverso
	// da quello salvato, solo per questa connessione ("Connetti con…").
	var req struct {
		Launcher string `json:"launcher"`
	}
	if !readOptionalJSON(w, r, &req) {
		return
	}
	choice := *srv
	if req.Launcher != "" {
		choice.Launcher = req.Launcher
	}
	l, err := launcher.Pick(cfg, &choice)
	if err != nil {
		writeLaunchError(w, err)
		return
	}
	// Launcher che non ricevono la chiave da riga di comando (es. Tabby): la
	// carichiamo in ssh-agent, come farebbe "ssh-add", prima di lanciarli.
	if srv.Protocol == store.ProtoSSH && srv.Key != "" && !launcher.UsesKeyArgs(l) {
		if _, err := s.loadKeyIntoAgent(srv.Key, nil); err != nil {
			s.writeAgentError(w, srv.Key, err)
			return
		}
	}
	c, err := launcher.Build(l, srv, s.launchCtx(false))
	if err != nil {
		var le *launcher.Error
		if errors.As(err, &le) && le.Code == launcher.CodePPKRequired {
			_, canConvert := launcher.FindPuttygen(runtime.GOOS)
			writeJSON(w, http.StatusUnprocessableEntity, struct {
				*launcher.Error
				CanConvert bool `json:"canConvert"`
			}{le, canConvert})
			return
		}
		writeLaunchError(w, err)
		return
	}
	if err := launcher.Launch(c, runtime.GOOS); err != nil {
		writeLaunchError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"launcher": l.Name})
}

func (s *Server) handleConvertPPK(w http.ResponseWriter, r *http.Request) {
	_, srv, ok := s.findServer(w, r.PathValue("id"))
	if !ok {
		return
	}
	if srv.Key == "" {
		writeError(w, http.StatusBadRequest, "Il server non ha una chiave associata")
		return
	}
	if err := store.ValidateKeyName(srv.Key); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := launcher.ConvertToPPK(filepath.Join(s.sshDir, srv.Key), runtime.GOOS)
	if err != nil {
		writeLaunchError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// launcherStatus indica se l'eseguibile di un launcher è presente su questo PC.
type launcherStatus struct {
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	Error     string `json:"error,omitempty"`
}

func statusOf(l *store.Launcher) launcherStatus {
	st := launcherStatus{ID: l.ID}
	if l.OS != "" && l.OS != runtime.GOOS {
		st.Error = "per " + l.OS
	} else if p, err := launcher.ResolveExe(l.Exe, runtime.GOOS); err != nil {
		st.Error = err.Error()
	} else {
		st.Installed, st.Path = true, p
	}
	return st
}

// handleLauncherStatus controlla quali launcher salvati sono installati (per
// il menu "Connetti con…" e la modifica del server).
func (s *Server) handleLauncherStatus(w http.ResponseWriter, r *http.Request) {
	cfg, _, _ := s.store.View()
	out := make([]launcherStatus, 0, len(cfg.Launchers))
	for i := range cfg.Launchers {
		out = append(out, statusOf(&cfg.Launchers[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDefaultLaunchers restituisce i launcher predefiniti di questo sistema
// (per aggiungere quelli mancanti a una configurazione esistente).
func (s *Server) handleDefaultLaunchers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, launcher.Defaults(runtime.GOOS))
}

// sampleServer è usato per l'anteprima dei launcher nelle impostazioni.
var sampleServer = store.Server{Name: "esempio", Host: "server.example.com", Port: 22, User: "admin", Key: "id_ed25519"}

type previewResponse struct {
	Command string         `json:"command,omitempty"`
	Error   string         `json:"error,omitempty"`
	Status  launcherStatus `json:"status"` // l'eseguibile è presente su questo PC?
}

// handlePreview mostra il comando risultante di un launcher (anche non ancora
// salvato) su un server di esempio, e se il suo eseguibile è installato.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var l store.Launcher
	if !readJSON(w, r, &l) {
		return
	}
	srv := sampleServer
	srv.Protocol = l.Protocol
	srv.Port = store.DefaultPort(l.Protocol)
	if l.Protocol != store.ProtoSSH {
		srv.Key = ""
	}
	switch {
	case l.Protocol == store.ProtoSerial:
		srv.Host, srv.User, srv.Baud = "COM3", "", store.DefaultBaud
		if runtime.GOOS != "windows" && l.OS != "windows" {
			srv.Host = "/dev/ttyUSB0"
		}
	case l.Protocol == store.ProtoLocal:
		srv.Host, srv.User = "~", ""
	case store.IsWeb(l.Protocol):
		srv.Path = "/"
	}
	ctx := s.launchCtx(true)
	ctx.GOOS = "" // anteprima anche per launcher di altri sistemi
	resp := previewResponse{Status: statusOf(&l)}
	if c, err := launcher.Build(&l, &srv, ctx); err != nil {
		resp.Error = err.Error()
	} else {
		goos := runtime.GOOS
		if l.OS != "" {
			goos = l.OS
		}
		resp.Command = launcher.CommandLine(c.Exe, c.Args, goos)
	}
	writeJSON(w, http.StatusOK, resp)
}
