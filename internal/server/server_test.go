package server

import (
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jacklocke/netrunner/internal/store"
)

const testPort = 47800

func newTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "servers.yaml"), func() *store.Config {
		return &store.Config{
			Settings:  store.Settings{PingIntervalSeconds: 30},
			Launchers: []store.Launcher{{ID: "term", Name: "Term", Protocol: "ssh", Exe: "ssh"}},
			Folder: store.Folder{Folders: []*store.Folder{{ID: "f1", Name: "Uno",
				Servers: []*store.Server{{ID: "s1", Name: "web", Protocol: "ssh", Host: "10.0.0.1", Port: 22}}}}},
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	web := fstest.MapFS{"index.html": {Data: []byte("<html>ok</html>")}}
	return New(st, "secret-token", testPort, web, t.TempDir()), st
}

const origin = "http://127.0.0.1:47800"

func do(t *testing.T, h http.Handler, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:47800"+path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthRequired(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	if rec := do(t, h, "GET", "/api/tree", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("senza token: %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/tree", "", map[string]string{TokenHeader: "wrong"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token errato: %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/tree", "", map[string]string{TokenHeader: "secret-token"}); rec.Code != http.StatusOK {
		t.Fatalf("token corretto: %d", rec.Code)
	}
}

func TestAuthExchangesTokenForCookie(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	rec := do(t, h, "GET", "/auth?token=secret-token", "", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("auth: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie non conforme: %+v", cookies)
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1:47800/api/tree", nil)
	req.AddCookie(cookies[0])
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("con cookie: %d", rec2.Code)
	}

	if rec := do(t, h, "GET", "/auth?token=nope", "", nil); rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("token errato in /auth: %d", rec.Code)
	}
}

func TestHostAndOriginChecks(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	auth := map[string]string{TokenHeader: "secret-token"}

	// Host diverso (DNS rebinding).
	req := httptest.NewRequest("GET", "http://evil.example:47800/api/tree", nil)
	req.Header.Set(TokenHeader, "secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("host estraneo: %d", rec.Code)
	}

	body := `{"parentId":"","name":"X"}`
	// Il browser si autentica con il cookie: è il caso da cui difendersi
	// (un sito esterno può far partire richieste che portano il cookie).
	cookie := "netrunner_47800=secret-token"
	// POST senza Origin.
	if rec := do(t, h, "POST", "/api/folders", body, map[string]string{"Cookie": cookie}); rec.Code != http.StatusForbidden {
		t.Fatalf("POST senza Origin: %d", rec.Code)
	}
	// POST da altra origine.
	evil := map[string]string{"Cookie": cookie, "Origin": "http://evil.example"}
	if rec := do(t, h, "POST", "/api/folders", body, evil); rec.Code != http.StatusForbidden {
		t.Fatalf("POST da altra origine: %d", rec.Code)
	}
	// Porta diversa = origine diversa.
	other := map[string]string{"Cookie": cookie, "Origin": "http://127.0.0.1:9999"}
	if rec := do(t, h, "POST", "/api/folders", body, other); rec.Code != http.StatusForbidden {
		t.Fatalf("POST da altra porta: %d", rec.Code)
	}
	// Origin corretta ma senza token.
	if rec := do(t, h, "POST", "/api/folders", body, map[string]string{"Origin": origin}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST senza token: %d", rec.Code)
	}
	// Un client locale con il token nell'header (es. la seconda istanza) non
	// passa dal browser: l'header personalizzato non è inviabile da altri siti.
	if rec := do(t, h, "POST", "/api/folders", body, auth); rec.Code != http.StatusCreated {
		t.Fatalf("POST con token nell'header: %d", rec.Code)
	}
	// Tutto corretto.
	ok := map[string]string{TokenHeader: "secret-token", "Origin": origin}
	if rec := do(t, h, "POST", "/api/folders", body, ok); rec.Code != http.StatusCreated {
		t.Fatalf("POST valido: %d %s", rec.Code, rec.Body)
	}
}

func TestEventsStream(t *testing.T) {
	s, st := newTestServer(t)
	st.OnChange(s.TreeChanged)
	ts := httptest.NewUnstartedServer(s.Handler())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts.Listener = ln
	ts.Start()
	defer ts.Close()
	// Il server di test ascolta su una porta casuale: allineiamo i controlli Host/Origin.
	s.port = strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	req, _ := http.NewRequest("GET", ts.URL+"/api/events", nil)
	req.Header.Set(TokenHeader, "secret-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type: %s", ct)
	}
	lines := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	waitFor := func(prefix string) string {
		t.Helper()
		timeout := time.After(2 * time.Second)
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					t.Fatalf("stream chiuso aspettando %q", prefix)
				}
				if strings.HasPrefix(l, prefix) {
					return l
				}
			case <-timeout:
				t.Fatalf("timeout aspettando %q", prefix)
			}
		}
	}
	waitFor("event: tree")
	first := waitFor("data: ")

	// Una modifica alla configurazione arriva come evento "tree" con nuova versione.
	if err := st.Update(func(c *store.Config) error { _, err := c.AddFolder("", "Nuova"); return err }); err != nil {
		t.Fatal(err)
	}
	waitFor("event: tree")
	if next := waitFor("data: "); next == first {
		t.Fatalf("versione non cambiata: %s", next)
	}

	// Senza token lo stream è rifiutato.
	resp2, err := http.Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("SSE senza token: %d", resp2.StatusCode)
	}
	s.Close()
}

func TestServerCRUDFlow(t *testing.T) {
	s, st := newTestServer(t)
	h := s.Handler()
	hdr := map[string]string{TokenHeader: "secret-token", "Origin": origin, "Content-Type": "application/json"}

	// Creazione con errori di validazione: risposta con i campi.
	rec := do(t, h, "POST", "/api/servers", `{"folderId":"f1","server":{"name":"x","protocol":"ssh","host":"-evil"}}`, hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("validazione: %d", rec.Code)
	}
	var eb errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &eb)
	if len(eb.Fields) == 0 || eb.Fields[0].Field != "host" {
		t.Fatalf("errore di campo atteso su host: %+v", eb)
	}

	// Creazione valida.
	rec = do(t, h, "POST", "/api/servers", `{"folderId":"f1","server":{"name":"db","protocol":"ssh","host":"db.lan","tags":["prod"]}}`, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("creazione: %d %s", rec.Code, rec.Body)
	}
	var created store.Server
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.ID == "" || created.Port != 22 {
		t.Fatalf("server creato: %+v", created)
	}

	// Duplica.
	rec = do(t, h, "POST", "/api/servers/"+created.ID+"/duplicate", "", hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("duplica: %d", rec.Code)
	}

	// Sposta alla radice.
	rec = do(t, h, "POST", "/api/servers/"+created.ID+"/move", `{"folderId":"","index":0}`, hdr)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("sposta: %d %s", rec.Code, rec.Body)
	}

	// Elimina cartella non vuota senza force: 409 con conteggio.
	rec = do(t, h, "DELETE", "/api/folders/f1", "", hdr)
	if rec.Code != http.StatusConflict {
		t.Fatalf("elimina cartella: %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &eb)
	if eb.Servers != 2 {
		t.Fatalf("conteggio server atteso 2: %+v", eb)
	}

	cfg, _, _ := st.View()
	if len(cfg.Servers) != 1 || cfg.Servers[0].ID != created.ID {
		t.Fatalf("radice: %+v", cfg.Servers)
	}
	f, _ := cfg.FindFolder("f1")
	if len(f.Servers) != 2 || f.Servers[1].Name != "db (copia)" {
		t.Fatalf("f1: %+v", f.Servers)
	}
}

func TestSecurityHeaders(t *testing.T) {
	s, _ := newTestServer(t)
	rec := do(t, s.Handler(), "GET", "/api/tree", "", map[string]string{TokenHeader: "secret-token"})
	got := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(got, want) {
			t.Errorf("CSP senza %q: %s", want, got)
		}
	}
	if strings.Contains(got, "unsafe-inline") {
		t.Errorf("CSP dell'interfaccia con unsafe-inline: %s", got)
	}
	if !strings.Contains(rec.Body.String(), `"blockedSchemes":[`) || !strings.Contains(rec.Body.String(), `"ms-msdt"`) {
		t.Errorf("tree senza blockedSchemes")
	}
}

// Il corpo facoltativo può mancare, ma se c'è va letto anche quando la sua
// lunghezza non è dichiarata (ContentLength -1).
func TestReadOptionalJSON(t *testing.T) {
	for _, tc := range []struct {
		body, want string
		ok         bool
	}{{"", "", true}, {`{"launcher":"x"}`, "x", true}, {`{"launcher":`, "", false}} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.ContentLength = -1
		var v struct {
			Launcher string `json:"launcher"`
		}
		if ok := readOptionalJSON(httptest.NewRecorder(), r, &v); ok != tc.ok || v.Launcher != tc.want {
			t.Errorf("%q: ok=%v launcher=%q", tc.body, ok, v.Launcher)
		}
	}
}

func TestPutSettings(t *testing.T) {
	s, st := newTestServer(t)
	body := `{"settings":{"defaultLauncher":{},"pingIntervalSeconds":60},"launchers":[{"id":"term","name":"Term","protocol":"ssh","exe":"ssh"}]}`
	rec := do(t, s.Handler(), "PUT", "/api/settings", body, map[string]string{TokenHeader: "secret-token"})
	if cfg, _, _ := st.View(); rec.Code != http.StatusNoContent || cfg.Settings.PingIntervalSeconds != 60 {
		t.Fatalf("impostazioni: %d %s", rec.Code, rec.Body)
	}
}
