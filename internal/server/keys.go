package server

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/jacklocke/netrunner/internal/launcher"
	"github.com/jacklocke/netrunner/internal/sshkeys"
	"github.com/jacklocke/netrunner/internal/store"
)

type keysResponse struct {
	Dir  string            `json:"dir"`
	Keys []sshkeys.KeyInfo `json:"keys"`
}

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := sshkeys.List(s.sshDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Impossibile leggere "+s.sshDir+": "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, keysResponse{Dir: s.sshDir, Keys: keys})
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		Comment    string `json:"comment"`
		Passphrase string `json:"passphrase"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	info, err := sshkeys.Generate(s.sshDir, req.Name, req.Comment, []byte(req.Passphrase))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

// handleInstallKey copia la chiave pubblica sul server (come ssh-copy-id).
// La password arriva nel corpo della richiesta, resta solo in memoria per la
// durata della connessione e non viene mai salvata né scritta nei log.
func (s *Server) handleInstallKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServerID      string `json:"serverId"`
		Key           string `json:"key"`
		Password      string `json:"password"`
		Passphrase    string `json:"passphrase"`
		AcceptHostKey string `json:"acceptHostKey"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	srv, ok := s.sshTarget(w, req.ServerID)
	if !ok {
		return
	}
	if err := store.RequireKeyName(req.Key); err != nil {
		writeError(w, http.StatusBadRequest, "Scegli una chiave valida")
		return
	}

	ir := s.sshRequest(srv, req.Key, req.AcceptHostKey)
	ir.Password, ir.Passphrase = req.Password, req.Passphrase
	res, err := sshkeys.Install(r.Context(), ir)
	if err != nil {
		writeInstallError(w, err)
		return
	}

	// Associa la chiave al server nello YAML.
	associated := true
	if err := s.store.Update(func(c *store.Config) error {
		x, _, _ := c.FindServer(req.ServerID)
		if x == nil {
			return store.ErrNotFound
		}
		x.Key = req.Key
		return nil
	}); err != nil {
		associated = false
		res.Message += " (non è stato possibile associare la chiave al server: " + err.Error() + ")"
	}
	writeJSON(w, http.StatusOK, struct {
		*sshkeys.InstallResult
		Associated bool `json:"associated"`
	}{res, associated})
}

// handleRegeneratePub ricrea la chiave pubblica (.pub) mancante dalla privata.
func (s *Server) handleRegeneratePub(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if !readOptionalJSON(w, r, &req) {
		return
	}
	pass := []byte(req.Passphrase)
	defer clear(pass)
	info, err := sshkeys.RegeneratePub(s.sshDir, r.PathValue("name"), pass)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// handleRevealKey apre il file manager sulla chiave (?pub=true per la pubblica).
func (s *Server) handleRevealKey(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := store.RequireKeyName(name); err != nil {
		writeError(w, http.StatusBadRequest, "Nome chiave non valido")
		return
	}
	path := filepath.Join(s.sshDir, name)
	if r.URL.Query().Get("pub") == "true" {
		path += ".pub"
	}
	reveal(w, path)
}

// reveal apre il file manager sulla cartella di path, con il file selezionato.
func reveal(w http.ResponseWriter, path string) {
	if err := launcher.RevealFile(path); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Impossibile aprire la cartella: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sshTarget restituisce il server SSH indicato, con i dati già controllati.
func (s *Server) sshTarget(w http.ResponseWriter, id string) (*store.Server, bool) {
	_, srv, ok := s.findServer(w, id)
	if !ok {
		return nil, false
	}
	if srv.Protocol != store.ProtoSSH {
		writeError(w, http.StatusBadRequest, "Le chiavi SSH valgono solo per i server SSH")
		return nil, false
	}
	if err := store.ValidateTarget(srv); err != nil {
		writeError(w, http.StatusBadRequest, "Dati del server non validi: "+err.Error())
		return nil, false
	}
	return srv, true
}

// sshRequest prepara la connessione SSH verso srv con la chiave key di ~/.ssh
// e il known_hosts dell'utente.
func (s *Server) sshRequest(srv *store.Server, key, acceptHostKey string) sshkeys.InstallRequest {
	return sshkeys.InstallRequest{
		Host: srv.Host, Port: srv.Port, User: srv.User,
		KeyPath:       filepath.Join(s.sshDir, key),
		KnownHosts:    filepath.Join(s.sshDir, "known_hosts"),
		AcceptHostKey: acceptHostKey,
	}
}

// writeInstallError risponde con un errore di installazione o di accesso
// (409 se serve confermare la host key, così il client la mostra).
func writeInstallError(w http.ResponseWriter, err error) {
	var ie *sshkeys.InstallError
	if errors.As(err, &ie) {
		status := http.StatusUnprocessableEntity
		if ie.Code == sshkeys.CodeHostKeyUnknown {
			status = http.StatusConflict
		}
		writeJSON(w, status, ie)
		return
	}
	writeError(w, http.StatusBadGateway, "Operazione non riuscita: "+err.Error())
}

// handleTestKey prova l'accesso al server con la sua chiave, senza password.
func (s *Server) handleTestKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase    string `json:"passphrase"`
		AcceptHostKey string `json:"acceptHostKey"`
	}
	if !readOptionalJSON(w, r, &req) {
		return
	}
	srv, ok := s.sshTarget(w, r.PathValue("id"))
	if !ok {
		return
	}
	if store.RequireKeyName(srv.Key) != nil {
		writeError(w, http.StatusBadRequest, "Il server non ha una chiave associata: sceglila nella modifica del server")
		return
	}
	tr := s.sshRequest(srv, srv.Key, req.AcceptHostKey)
	tr.Passphrase = req.Passphrase
	res, err := sshkeys.TestLogin(r.Context(), tr)
	if err != nil {
		writeInstallError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
