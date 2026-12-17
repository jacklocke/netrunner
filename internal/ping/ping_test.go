package ping

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jacklocke/netrunner/internal/store"
)

func openStore(t *testing.T, servers ...*store.Server) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "servers.yaml"), func() *store.Config {
		return &store.Config{
			Settings: store.Settings{PingIntervalSeconds: 30},
			Folder:   store.Folder{Servers: servers},
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// fakeProbe: gli host che iniziano con "up" rispondono, gli altri no.
func fakeProbe(ctx context.Context, host string, _ time.Duration) (time.Duration, error) {
	if host[:2] == "up" {
		return 12500 * time.Microsecond, nil
	}
	return 0, errors.New("timeout")
}

func TestRoundStates(t *testing.T) {
	st := openStore(t,
		&store.Server{ID: "a", Name: "a", Protocol: "ssh", Host: "up1", Port: 22, Ping: true},
		&store.Server{ID: "b", Name: "b", Protocol: "ssh", Host: "down1", Port: 22, Ping: true},
		&store.Server{ID: "c", Name: "c", Protocol: "ssh", Host: "up2", Port: 22, Ping: false},
	)
	s := New(st, fakeProbe)
	before := map[string]string{}
	for _, r := range s.Results() {
		before[r.ID] = r.State
	}
	if before["a"] != StateUnknown || before["c"] != StateOff {
		t.Fatalf("stati iniziali: %v", before)
	}
	s.round(context.Background(), nil)
	got := map[string]Result{}
	for _, r := range s.Results() {
		got[r.ID] = r
	}
	if got["a"].State != StateUp || got["a"].LatencyMs != 12.5 {
		t.Errorf("a = %+v", got["a"])
	}
	if got["b"].State != StateDown || got["b"].Error == "" {
		t.Errorf("b = %+v", got["b"])
	}
	if got["c"].State != StateOff {
		t.Errorf("c (ping disattivato) = %+v", got["c"])
	}
}

func TestConcurrencyLimit(t *testing.T) {
	var servers []*store.Server
	for i := 0; i < 60; i++ {
		servers = append(servers, &store.Server{ID: fmt.Sprintf("s%d", i), Name: "x", Protocol: "ssh", Host: fmt.Sprintf("h%d.lan", i), Port: 22, Ping: true})
	}
	st := openStore(t, servers...)
	var inFlight, peak, total int32
	probe := func(ctx context.Context, host string, _ time.Duration) (time.Duration, error) {
		n := atomic.AddInt32(&inFlight, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		atomic.AddInt32(&total, 1)
		return time.Millisecond, nil
	}
	s := New(st, probe)
	s.round(context.Background(), nil)
	if total != 60 {
		t.Fatalf("ping eseguiti: %d", total)
	}
	if peak > defaultConcurrency {
		t.Fatalf("superato il limite di concorrenza: %d", peak)
	}
	if peak < 2 {
		t.Fatalf("i ping non sono concorrenti (picco %d)", peak)
	}
}

func TestSubscribeAndConfigChanged(t *testing.T) {
	st := openStore(t, &store.Server{ID: "a", Name: "a", Protocol: "ssh", Host: "up1", Port: 22, Ping: true})
	s := New(st, fakeProbe)
	ch, unsub := s.Subscribe()
	defer unsub()

	if _, err := s.PingOne(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-ch:
		if r.ID != "a" || r.State != StateUp {
			t.Fatalf("evento: %+v", r)
		}
	case <-time.After(time.Second):
		t.Fatal("nessun evento ricevuto")
	}

	// Disattivare il ping pubblica lo stato "off".
	err := st.Update(func(c *store.Config) error {
		srv, _, _ := c.FindServer("a")
		srv.Ping = false
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.ConfigChanged()
	select {
	case r := <-ch:
		if r.State != StateOff {
			t.Fatalf("atteso off: %+v", r)
		}
	case <-time.After(time.Second):
		t.Fatal("nessun evento off")
	}

	// Riattivarlo con un host diverso chiede un controllo immediato.
	_ = st.Update(func(c *store.Config) error {
		srv, _, _ := c.FindServer("a")
		srv.Ping, srv.Host = true, "up-new"
		return nil
	})
	s.ConfigChanged()
	select {
	case ids := <-s.trigger:
		if len(ids) != 1 || ids[0] != "a" {
			t.Fatalf("trigger: %v", ids)
		}
	default:
		t.Fatal("nessun controllo immediato richiesto")
	}
}

// Il ping spento nelle impostazioni vale per tutti i server, anche per "Aggiorna ora".
func TestGlobalPingDisabled(t *testing.T) {
	st := openStore(t, &store.Server{ID: "a", Name: "a", Protocol: "ssh", Host: "up1", Port: 22, Ping: true})
	s := New(st, fakeProbe)
	if _, err := s.PingOne(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	ch, unsub := s.Subscribe()
	defer unsub()
	_ = st.Update(func(c *store.Config) error { c.Settings.PingDisabled = true; return nil })
	s.ConfigChanged()
	select {
	case r := <-ch:
		if r.ID != "a" || r.State != StateOff {
			t.Fatalf("atteso off: %+v", r)
		}
	case <-time.After(time.Second):
		t.Fatal("nessun evento off")
	}
	if r, _ := s.PingOne(context.Background(), "a"); r.State != StateOff {
		t.Fatalf("PingOne con ping spento: %+v", r)
	}
	s.round(context.Background(), nil)
	if r := s.Results()[0]; r.State != StateOff {
		t.Fatalf("round con ping spento: %+v", r)
	}

	// Riacceso: controllo immediato del server.
	_ = st.Update(func(c *store.Config) error { c.Settings.PingDisabled = false; return nil })
	s.ConfigChanged()
	select {
	case ids := <-s.trigger:
		if len(ids) != 1 || ids[0] != "a" {
			t.Fatalf("trigger: %v", ids)
		}
	default:
		t.Fatal("nessun controllo alla riaccensione")
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	st := openStore(t, &store.Server{ID: "a", Name: "a", Protocol: "ssh", Host: "up1", Port: 22, Ping: true})
	s := New(st, fakeProbe)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); s.Run(ctx) }()
	s.PingNow()
	time.Sleep(50 * time.Millisecond)
	cancel()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run non termina dopo la cancellazione")
	}
}

// Server diversi sullo stesso host (es. SSH e VNC della stessa macchina)
// condividono un solo ping per giro, e ognuno riceve il risultato.
func TestSameHostPingedOnce(t *testing.T) {
	st := openStore(t,
		&store.Server{ID: "ssh", Name: "a", Protocol: "ssh", Host: "pc.lan", Port: 22, Ping: true},
		&store.Server{ID: "vnc", Name: "b", Protocol: "vnc", Host: "pc.lan", Port: 5900, Ping: true},
		&store.Server{ID: "other", Name: "c", Protocol: "ssh", Host: "nas.lan", Port: 22, Ping: true},
	)
	var calls sync.Map
	var total int32
	probe := func(ctx context.Context, host string, _ time.Duration) (time.Duration, error) {
		atomic.AddInt32(&total, 1)
		calls.Store(host, true)
		return 3 * time.Millisecond, nil
	}
	s := New(st, probe)
	s.round(context.Background(), nil)
	if total != 2 {
		t.Fatalf("ping eseguiti: %d, attesi 2 (uno per host)", total)
	}
	for _, r := range s.Results() {
		if r.State != StateUp || r.LatencyMs != 3 {
			t.Errorf("%s = %+v", r.ID, r)
		}
	}
}
