package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jacklocke/netrunner/internal/ping"
)

// TreeChanged va collegato a store.OnChange: avvisa gli stream SSE.
func (s *Server) TreeChanged() { s.tree.Publish(s.store.Version()) }

func writeEvent(w http.ResponseWriter, event string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	return err
}

// handleEvents è lo stream Server-Sent Events:
//
//	event: ping  -> {id, state, latencyMs, checkedAt}
//	event: tree  -> {version}   la configurazione è cambiata: ricaricare /api/tree
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming non supportato")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")

	var pings <-chan ping.Result
	if s.pinger != nil {
		ch, unsub := s.pinger.Subscribe()
		defer unsub()
		pings = ch
	}
	trees, unsubTree := s.tree.Subscribe(8)
	defer unsubTree()

	// Il client riceve subito lo stato completo, così non perde nulla tra il
	// caricamento della pagina e l'apertura dello stream.
	_, _ = fmt.Fprint(w, "retry: 2000\n\n")
	_ = writeEvent(w, "tree", map[string]int64{"version": s.store.Version()})
	if s.pinger != nil {
		for _, res := range s.pinger.Results() {
			_ = writeEvent(w, "ping", res)
		}
	}
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	ctx := r.Context()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-s.shutdown:
			return
		case res := <-pings:
			err = writeEvent(w, "ping", res)
		case v := <-trees:
			err = writeEvent(w, "tree", map[string]int64{"version": v})
		case <-heartbeat.C:
			_, err = fmt.Fprint(w, ": keepalive\n\n")
		}
		if err != nil {
			return
		}
		flusher.Flush()
	}
}

// Close chiude gli stream SSE aperti (da chiamare prima di http.Server.Shutdown).
func (s *Server) Close() {
	s.closeOnce.Do(func() { close(s.shutdown) })
}

// SetShutdown registra la funzione che termina l'applicazione e
// l'identificativo della build (usato dalla seconda istanza per capire se
// sta girando una versione diversa).
func (s *Server) SetShutdown(build string, fn func()) {
	s.build = build
	s.onShutdown = fn
}

// handleShutdown chiude l'istanza: serve quando si avvia una versione diversa
// dell'eseguibile. Accettato solo con il token nell'header (non dal browser).
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if !s.tokenOK(r.Header.Get(TokenHeader)) || s.onShutdown == nil {
		writeError(w, http.StatusForbidden, "non consentito")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "chiusura"})
	go s.onShutdown()
}

// pingReady risponde 503 se lo scheduler dei ping non è collegato.
func (s *Server) pingReady(w http.ResponseWriter) bool {
	if s.pinger == nil {
		writeError(w, http.StatusServiceUnavailable, "ping non disponibile")
		return false
	}
	return true
}

func (s *Server) handlePingAll(w http.ResponseWriter, r *http.Request) {
	if !s.pingReady(w) {
		return
	}
	s.pinger.PingNow()
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handlePingOne(w http.ResponseWriter, r *http.Request) {
	if !s.pingReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res, err := s.pinger.PingOne(ctx, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
