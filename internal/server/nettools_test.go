package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jacklocke/netrunner/internal/store"
)

func TestNetScanStream(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n"))
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	auth := map[string]string{TokenHeader: "secret-token"}
	rec := do(t, h, "POST", "/api/net/scan", `{"host":"127.0.0.1","ports":"`+strconv.Itoa(port)+`"}`, auth)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body)
	}
	var types []string
	var found bool
	sc := bufio.NewScanner(rec.Body)
	for sc.Scan() {
		var ev struct {
			Type string `json:"type"`
			Port *struct {
				Service string `json:"service"`
			} `json:"port"`
		}
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatalf("riga non JSON: %s", sc.Bytes())
		}
		types = append(types, ev.Type)
		if ev.Type == "port" && ev.Port.Service == "ssh" {
			found = true
		}
	}
	if !found || types[0] != "start" || types[len(types)-1] != "done" {
		t.Fatalf("eventi: %v (ssh trovato: %v)", types, found)
	}

	// Input non validi: errore 400 prima di iniziare lo stream.
	for _, body := range []string{`{"host":"-oProxy","ports":"22"}`, `{"host":"127.0.0.1","ports":"1-99999"}`, `{"host":"","ports":"22"}`} {
		if rec := do(t, h, "POST", "/api/net/scan", body, auth); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}

func TestNetPingAndWOL(t *testing.T) {
	s, st := newTestServer(t)
	s.probe = func(_ context.Context, host string, _ time.Duration) (time.Duration, error) {
		if host == "10.0.0.9" {
			return 0, errors.New("timeout")
		}
		return 12 * time.Millisecond, nil
	}
	h := s.Handler()
	auth := map[string]string{TokenHeader: "secret-token"}
	rec := do(t, h, "POST", "/api/net/ping", `{"host":"10.0.0.1"}`, auth)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ms":12`) {
		t.Fatalf("ping: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, h, "POST", "/api/net/ping", `{"host":"10.0.0.9"}`, auth)
	if !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("ping fallito: %s", rec.Body)
	}

	if rec := do(t, h, "POST", "/api/net/wol", `{"mac":"zz"}`, auth); rec.Code != http.StatusBadRequest {
		t.Fatalf("MAC non valido: %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/net/wol", `{"serverId":"s1"}`, auth); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "MAC") {
		t.Fatalf("server senza MAC: %d %s", rec.Code, rec.Body)
	}
	// Un MAC non valido salvato sul server viene rifiutato dalla validazione.
	err := st.Update(func(c *store.Config) error {
		srv, _, _ := c.FindServer("s1")
		srv.MAC = "nonmac"
		return nil
	})
	if err == nil {
		t.Fatal("MAC non valido salvato")
	}
}

func TestNetDNSValidation(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	auth := map[string]string{TokenHeader: "secret-token"}
	if rec := do(t, h, "POST", "/api/net/dns", `{"name":"example.com","server":"dns.google"}`, auth); rec.Code != http.StatusBadRequest {
		t.Fatalf("server DNS per nome accettato: %d", rec.Code)
	}
	// Ricerca inversa del loopback: non serve la rete.
	rec := do(t, h, "POST", "/api/net/dns", `{"name":"localhost"}`, auth)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"type":"A"`) {
		t.Fatalf("localhost: %d %s", rec.Code, rec.Body)
	}
}
