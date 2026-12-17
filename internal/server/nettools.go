package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jacklocke/netrunner/internal/nettools"
	"github.com/jacklocke/netrunner/internal/netutil"
	"github.com/jacklocke/netrunner/internal/ping"
	"github.com/jacklocke/netrunner/internal/store"
)

// stream invia oggetti JSON uno per riga (NDJSON), mandandoli subito al client.
// Il client interrompe chiudendo la richiesta, che annulla il contesto.
type stream struct {
	w   http.ResponseWriter
	f   http.Flusher
	enc *json.Encoder
}

func newStream(w http.ResponseWriter) (*stream, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming non supportato")
		return nil, false
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	return &stream{w: w, f: f, enc: json.NewEncoder(w)}, true
}

func (s *stream) send(v any) {
	_ = s.enc.Encode(v)
	s.f.Flush()
}

// streamLines esegue run e invia al client ogni riga di testo che produce, poi
// l'esito: {type: "line", text}, infine {type: "done"} o {type: "error", error}.
func streamLines(w http.ResponseWriter, run func(line func(string)) error) {
	st, ok := newStream(w)
	if !ok {
		return
	}
	type event struct {
		Type  string `json:"type"`
		Text  string `json:"text,omitempty"`
		Error string `json:"error,omitempty"`
	}
	if err := run(func(t string) { st.send(event{Type: "line", Text: t}) }); err != nil {
		st.send(event{Type: "error", Error: err.Error()})
		return
	}
	st.send(event{Type: "done"})
}

// writeFieldError risponde 400 con l'errore di un campo. A differenza di
// writeStoreError il messaggio generale è quello del campo: il pannello di rete
// non evidenzia i campi, mostra solo il messaggio.
func writeFieldError(w http.ResponseWriter, field string, err error) {
	writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error(), Fields: []store.FieldError{{Field: field, Message: err.Error()}}})
}

// validTarget controlla un host o IP di destinazione e risponde 400 se non va bene.
func validTarget(w http.ResponseWriter, host string) bool {
	if err := store.ValidateHost(host); err != nil {
		writeFieldError(w, "host", fmt.Errorf("destinazione non valida: %w", err))
		return false
	}
	return true
}

// handleNetScan: scansione delle porte con riconoscimento dei servizi.
// Corpo: {host, ports: "common" | "admin" | "22,80,8000-8100", all}.
func (s *Server) handleNetScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host  string `json:"host"`
		Ports string `json:"ports"`
		All   bool   `json:"all"`
	}
	if !readJSON(w, r, &req) || !validTarget(w, req.Host) {
		return
	}
	ports, err := nettools.ParsePorts(req.Ports)
	if err != nil {
		writeFieldError(w, "ports", err)
		return
	}
	st, ok := newStream(w)
	if !ok {
		return
	}
	err = nettools.Scan(r.Context(), nettools.ScanOptions{Host: req.Host, Ports: ports, All: req.All, Identify: true},
		func(ev nettools.ScanEvent) { st.send(ev) })
	if err != nil {
		st.send(nettools.ScanEvent{Type: "error", Error: err.Error()})
	}
}

// handleNetTrace: percorso verso l'host con tracert / traceroute / mtr.
func (s *Server) handleNetTrace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host    string `json:"host"`
		Resolve bool   `json:"resolve"`
	}
	if !readJSON(w, r, &req) || !validTarget(w, req.Host) {
		return
	}
	streamLines(w, func(line func(string)) error {
		return nettools.Trace(r.Context(), req.Host, req.Resolve, line)
	})
}

// handleNetNmap: scansione nmap con uno dei profili fissi.
// Corpo: {host, profile}; host può essere anche una rete CIDR (es. 192.168.1.0/24).
func (s *Server) handleNetNmap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host    string `json:"host"`
		Profile string `json:"profile"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	profile, ok := nettools.NmapProfileByID(req.Profile)
	if !ok {
		writeFieldError(w, "profile", errors.New("profilo nmap sconosciuto"))
		return
	}
	network, err := nettools.ValidateNmapTarget(req.Host)
	if err != nil {
		writeFieldError(w, "host", fmt.Errorf("destinazione non valida: %w", err))
		return
	}
	streamLines(w, func(line func(string)) error {
		return nettools.Nmap(r.Context(), profile, req.Host, network, line)
	})
}

// handleNetDNS: record DNS di un nome (o PTR di un IP), con server DNS facoltativo.
func (s *Server) handleNetDNS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Server string `json:"server"`
	}
	if !readJSON(w, r, &req) || !validTarget(w, req.Name) {
		return
	}
	if req.Server != "" {
		if _, err := nettools.ParseDNSServer(req.Server); err != nil {
			writeFieldError(w, "server", err)
			return
		}
	}
	res, err := nettools.LookupAll(r.Context(), req.Name, req.Server)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleNetTLS: certificato e parametri TLS di host:port, con il livello post-quantum.
func (s *Server) handleNetTLS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if !readJSON(w, r, &req) || !validTarget(w, req.Host) {
		return
	}
	if req.Port == 0 {
		req.Port = 443
	}
	if err := store.ValidatePort(req.Port); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rep, err := nettools.InspectTLS(ctx, req.Host, req.Port)
	if err != nil {
		if netutil.IsLocallyBlocked(err) {
			writeError(w, http.StatusUnprocessableEntity, "Connessione "+netutil.BlockedMessage)
			return
		}
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// handleNetPing: un singolo ping ICMP (il grafico del ping continuo lo chiama una volta al secondo).
func (s *Server) handleNetPing(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host string `json:"host"`
	}
	if !readJSON(w, r, &req) || !validTarget(w, req.Host) {
		return
	}
	probe := s.probe
	if probe == nil {
		probe = ping.ICMPProbe
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rtt, err := probe(ctx, req.Host, 2*time.Second)
	ms, msg := ping.Describe(rtt, err)
	out := map[string]any{"ok": err == nil}
	if err == nil {
		out["ms"] = ms
	} else {
		out["error"] = msg
	}
	writeJSON(w, http.StatusOK, out)
}

// handleNetWOL: Wake-on-LAN. Corpo: {mac, broadcast} oppure {serverId}.
func (s *Server) handleNetWOL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MAC       string `json:"mac"`
		Broadcast string `json:"broadcast"`
		ServerID  string `json:"serverId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.ServerID != "" {
		_, srv, ok := s.findServer(w, req.ServerID)
		if !ok {
			return
		}
		if srv.MAC == "" {
			writeError(w, http.StatusBadRequest, "Il server non ha un indirizzo MAC: aggiungilo nella modifica del server")
			return
		}
		req.MAC = srv.MAC
	}
	mac, err := store.ParseMAC(req.MAC)
	if err != nil {
		writeFieldError(w, "mac", err)
		return
	}
	sent, err := nettools.WakeOnLAN(mac, req.Broadcast)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mac": mac.String(), "sentTo": sent})
}
