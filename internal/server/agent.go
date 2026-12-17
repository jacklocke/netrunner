package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/jacklocke/netrunner/internal/sshagent"
	"github.com/jacklocke/netrunner/internal/store"
)

// Codici di errore legati a ssh-agent (per il frontend).
const (
	codeAgentRequired   = "agent_required"   // agent spento: si può attivare
	codeAgentPassphrase = "agent_passphrase" // serve la passphrase per caricare la chiave
	codeAgentWrongPass  = "agent_wrong_passphrase"
)

type agentError struct {
	Code      string `json:"code"`
	Message   string `json:"error"`
	Hint      string `json:"hint,omitempty"`
	Key       string `json:"key,omitempty"`
	CanEnable bool   `json:"canEnable,omitempty"`
}

func (s *Server) handleAgentStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, sshagent.GetStatus())
}

// handleAgentEnable attiva il servizio ssh-agent (Windows chiede conferma UAC).
func (s *Server) handleAgentEnable(w http.ResponseWriter, r *http.Request) {
	err := sshagent.RequestEnable(30 * time.Second)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, sshagent.GetStatus())
	case errors.Is(err, sshagent.ErrCancelled):
		writeError(w, http.StatusConflict, "Attivazione annullata: la richiesta di amministratore è stata rifiutata")
	case errors.Is(err, sshagent.ErrNotSupported):
		writeError(w, http.StatusUnprocessableEntity, "Su questo sistema ssh-agent va avviato dalla sessione utente (SSH_AUTH_SOCK)")
	default:
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	}
}

// handleAgentAdd carica una chiave di ~/.ssh nell'agent. Corpo: {key, passphrase}.
// La passphrase resta solo in memoria per la durata della richiesta.
func (s *Server) handleAgentAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key        string `json:"key"`
		Passphrase string `json:"passphrase"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	pass := []byte(req.Passphrase)
	defer clear(pass)
	res, err := s.loadKeyIntoAgent(req.Key, pass)
	if err != nil {
		s.writeAgentError(w, req.Key, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) loadKeyIntoAgent(key string, pass []byte) (sshagent.AddResult, error) {
	if err := store.RequireKeyName(key); err != nil {
		return sshagent.AddResult{}, errInvalidKey{err.Error()}
	}
	return sshagent.AddKey(filepath.Join(s.sshDir, key), pass)
}

func (s *Server) writeAgentError(w http.ResponseWriter, key string, err error) {
	ae := agentError{Key: key, Message: err.Error()}
	switch {
	case errors.Is(err, sshagent.ErrNotRunning):
		st := sshagent.GetStatus()
		ae.Code, ae.CanEnable, ae.Hint = codeAgentRequired, st.CanEnable, st.Hint
	case errors.Is(err, sshagent.ErrPassphraseRequired):
		ae.Code = codeAgentPassphrase
	case errors.Is(err, sshagent.ErrWrongPassphrase):
		ae.Code = codeAgentWrongPass
	default:
		var ik errInvalidKey
		if errors.As(err, &ik) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		ae.Code = "agent_error"
	}
	writeJSON(w, http.StatusUnprocessableEntity, ae)
}

type errInvalidKey struct{ msg string }

func (e errInvalidKey) Error() string { return e.msg }
