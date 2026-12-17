// Package ping controlla periodicamente i server con ping: true e pubblica i
// risultati agli abbonati (gli stream SSE).
package ping

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"

	probing "github.com/prometheus-community/pro-bing"

	"github.com/jacklocke/netrunner/internal/netutil"
	"github.com/jacklocke/netrunner/internal/pubsub"
	"github.com/jacklocke/netrunner/internal/store"
)

// Stati possibili di un server.
const (
	StateUp      = "up"      // risponde
	StateDown    = "down"    // non risponde
	StateUnknown = "unknown" // non ancora controllato
	StateOff     = "off"     // ping disattivato
)

const (
	defaultConcurrency = 20
	defaultTimeout     = 2 * time.Second
)

// Result è lo stato di un server.
type Result struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	LatencyMs float64   `json:"latencyMs,omitempty"`
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	Error     string    `json:"error,omitempty"`
	host      string
}

// ProbeFunc invia un ping e restituisce la latenza. Sostituibile nei test.
type ProbeFunc func(ctx context.Context, host string, timeout time.Duration) (time.Duration, error)

// ICMPProbe usa pro-bing. Su Windows serve SetPrivileged(true), che non
// richiede diritti di amministratore; su Linux si prova prima il ping
// "non privilegiato" (UDP) e poi quello raw.
func ICMPProbe(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
	try := func(privileged bool) (time.Duration, error) {
		p := probing.New(host)
		p.Count = 1
		p.Timeout = timeout
		p.ResolveTimeout = timeout
		p.SetPrivileged(privileged)
		// pro-bing non restituisce l'errore di invio da Run: lo raccogliamo qui
		// per distinguere "nessuna risposta" da "invio bloccato sul PC".
		var mu sync.Mutex
		var sendErr error
		p.OnSendError = func(_ *probing.Packet, err error) {
			mu.Lock()
			sendErr = err
			mu.Unlock()
		}
		if err := p.RunWithContext(ctx); err != nil {
			return 0, err
		}
		st := p.Statistics()
		if st.PacketsRecv == 0 {
			mu.Lock()
			defer mu.Unlock()
			if sendErr != nil {
				return 0, sendErr
			}
			return 0, errors.New("nessuna risposta")
		}
		return st.AvgRtt, nil
	}
	switch runtime.GOOS {
	case "windows":
		return try(true)
	case "linux":
		d, err := try(false)
		if err != nil && strings.Contains(err.Error(), "permission") {
			return try(true)
		}
		return d, err
	default:
		return try(false)
	}
}

// Scheduler esegue i ping e conserva l'ultimo risultato per ogni server.
type Scheduler struct {
	store       *store.Store
	probe       ProbeFunc
	concurrency int
	timeout     time.Duration

	mu      sync.Mutex
	results map[string]*Result

	trigger chan []string // id da controllare subito (nil = tutti)

	hub pubsub.Hub[Result]
}

// New crea lo scheduler. probe nil = ICMPProbe.
func New(st *store.Store, probe ProbeFunc) *Scheduler {
	if probe == nil {
		probe = ICMPProbe
	}
	return &Scheduler{
		store: st, probe: probe,
		concurrency: defaultConcurrency, timeout: defaultTimeout,
		results: map[string]*Result{},
		trigger: make(chan []string, 16),
	}
}

// Subscribe restituisce un canale con gli aggiornamenti e la funzione per chiuderlo.
// Un abbonato lento perde gli aggiornamenti che non entrano nel buffer.
func (s *Scheduler) Subscribe() (<-chan Result, func()) { return s.hub.Subscribe(256) }

// Results restituisce lo stato corrente di tutti i server.
func (s *Scheduler) Results() []Result {
	cfg, _, _ := s.store.View()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Result{}
	for _, srv := range cfg.AllServers() {
		out = append(out, s.resultLocked(cfg, srv))
	}
	return out
}

func (s *Scheduler) resultLocked(cfg *store.Config, srv *store.Server) Result {
	if !cfg.PingActive(srv) {
		return Result{ID: srv.ID, State: StateOff}
	}
	if r, ok := s.results[srv.ID]; ok && r.host == srv.Host {
		return *r
	}
	return Result{ID: srv.ID, State: StateUnknown}
}

// PingNow chiede un controllo immediato (nessun id = tutti).
func (s *Scheduler) PingNow(ids ...string) {
	select {
	case s.trigger <- ids:
	default:
	}
}

// PingOne controlla subito un server e restituisce il risultato.
func (s *Scheduler) PingOne(ctx context.Context, id string) (Result, error) {
	cfg, _, _ := s.store.View()
	srv, _, _ := cfg.FindServer(id)
	if srv == nil {
		return Result{}, store.ErrNotFound
	}
	if !cfg.PingActive(srv) {
		return Result{ID: id, State: StateOff}, nil
	}
	return s.check(ctx, srv), nil
}

// ConfigChanged va chiamata quando la configurazione cambia: pubblica lo
// stato "off" dei server disattivati (anche tutti, se il ping è stato spento
// nelle impostazioni) e controlla subito quelli nuovi, con host cambiato o
// appena riattivati.
func (s *Scheduler) ConfigChanged() {
	cfg, _, _ := s.store.View()
	var toPing []string
	var changed []Result
	s.mu.Lock()
	alive := map[string]bool{}
	for _, srv := range cfg.AllServers() {
		alive[srv.ID] = true
		r, ok := s.results[srv.ID]
		switch {
		case !cfg.PingActive(srv):
			if ok {
				delete(s.results, srv.ID)
				changed = append(changed, Result{ID: srv.ID, State: StateOff})
			}
		case !ok || r.host != srv.Host:
			toPing = append(toPing, srv.ID)
		}
	}
	for id := range s.results {
		if !alive[id] {
			delete(s.results, id)
		}
	}
	s.mu.Unlock()
	for _, r := range changed {
		s.hub.Publish(r)
	}
	if len(toPing) > 0 {
		s.PingNow(toPing...)
	}
}

// Describe traduce l'esito di un ping: la latenza in millisecondi se ha
// risposto, altrimenti il messaggio d'errore da mostrare (con la spiegazione
// se l'invio è bloccato sul PC). Lo usano lo scheduler e gli strumenti di rete.
func Describe(rtt time.Duration, err error) (ms float64, msg string) {
	switch {
	case err == nil:
		return netutil.Millis(rtt), ""
	case netutil.IsLocallyBlocked(err):
		return 0, netutil.BlockedMessage
	default:
		return 0, err.Error()
	}
}

// probeHost pinga un host e restituisce il risultato senza ID.
func (s *Scheduler) probeHost(ctx context.Context, host string) Result {
	rtt, err := s.probe(ctx, host, s.timeout)
	r := Result{CheckedAt: time.Now(), host: host, State: StateUp}
	r.LatencyMs, r.Error = Describe(rtt, err)
	if err != nil {
		r.State = StateDown
	}
	return r
}

// record salva il risultato di un host per il server indicato e lo pubblica.
func (s *Scheduler) record(id string, r Result) Result {
	r.ID = id
	s.mu.Lock()
	s.results[id] = &r
	s.mu.Unlock()
	s.hub.Publish(r)
	return r
}

func (s *Scheduler) check(ctx context.Context, srv *store.Server) Result {
	return s.record(srv.ID, s.probeHost(ctx, srv.Host))
}

// round controlla i server indicati (nil = tutti quelli con ping attivo),
// al massimo s.concurrency host alla volta. I server con lo stesso host (es.
// SSH e VNC sulla stessa macchina) condividono un solo ping.
func (s *Scheduler) round(ctx context.Context, ids []string) {
	cfg, _, _ := s.store.View()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	byHost := map[string][]string{}
	var hosts []string
	for _, srv := range cfg.AllServers() {
		if !cfg.PingActive(srv) || (len(want) > 0 && !want[srv.ID]) {
			continue
		}
		if _, ok := byHost[srv.Host]; !ok {
			hosts = append(hosts, srv.Host)
		}
		byHost[srv.Host] = append(byHost[srv.Host], srv.ID)
	}
	sem := make(chan struct{}, s.concurrency)
	var wg sync.WaitGroup
	for _, host := range hosts {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Go(func() {
			defer func() { <-sem }()
			r := s.probeHost(ctx, host)
			for _, id := range byHost[host] {
				s.record(id, r)
			}
		})
	}
	wg.Wait()
}

func (s *Scheduler) interval() time.Duration {
	cfg, _, _ := s.store.View()
	sec := cfg.Settings.PingIntervalSeconds
	if sec < 5 {
		sec = 30
	}
	return time.Duration(sec) * time.Second
}

// Run esegue i controlli finché ctx non viene annullato.
func (s *Scheduler) Run(ctx context.Context) {
	s.round(ctx, nil)
	timer := time.NewTimer(s.interval())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ids := <-s.trigger:
			s.round(ctx, ids)
			if len(ids) == 0 {
				// Controllo completo manuale: riparte il conto alla rovescia.
				timer.Reset(s.interval())
			}
		case <-timer.C:
			s.round(ctx, nil)
			timer.Reset(s.interval())
		}
	}
}
