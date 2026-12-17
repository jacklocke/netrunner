package desktop

import (
	"fmt"
	"math"
	"testing"

	"github.com/jacklocke/netrunner/internal/ping"
	"github.com/jacklocke/netrunner/internal/store"
)

func testGame(cfg *store.Config) *game {
	return &game{W: 1280, H: 800, s: 1, hover: -1, cfg: cfg, sfx: &sound{}}
}

func sampleConfig(n int) *store.Config {
	cfg := &store.Config{}
	sub := &store.Folder{ID: "f1", Name: "Clienti", Folders: []*store.Folder{{ID: "f2", Name: "Acme"}}}
	sub.Folders[0].Servers = []*store.Server{{ID: "a1", Name: "web-01", Host: "10.0.0.1", Protocol: "ssh", Port: 22, Tags: []string{"prod", "web"}}}
	cfg.Folders = []*store.Folder{sub}
	for i := 0; i < n; i++ {
		cfg.Servers = append(cfg.Servers, &store.Server{ID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("srv-%d", i), Host: "127.0.0.1", Protocol: "ssh", Port: 22})
	}
	return cfg
}

// Con pochi o tanti elementi i pulsanti restano dentro l'area e non si sovrappongono.
func TestLayoutFitsAndNoOverlap(t *testing.T) {
	for _, n := range []int{1, 4, 12, 30} {
		g := testGame(sampleConfig(n))
		g.rebuild(0)
		cx, cy := g.center()
		for i, a := range g.nodes {
			if a.rad+a.r > g.maxR()+1 {
				t.Errorf("n=%d: nodo %d fuori dall'area (%.0f > %.0f)", n, i, a.rad+a.r, g.maxR())
			}
			ax, ay := cx+math.Cos(a.ang)*a.rad, cy+math.Sin(a.ang)*a.rad
			for _, b := range g.nodes[i+1:] {
				bx, by := cx+math.Cos(b.ang)*b.rad, cy+math.Sin(b.ang)*b.rad
				if math.Hypot(ax-bx, ay-by) < a.r+b.r {
					t.Errorf("n=%d: nodi sovrapposti", n)
				}
			}
		}
	}
}

func TestNavigation(t *testing.T) {
	g := testGame(sampleConfig(2))
	g.rebuild(0)
	if len(g.nodes) != 3 || g.nodes[0].kind != kindFolder {
		t.Fatalf("radice: attesi 1 cartella + 2 server, trovati %d", len(g.nodes))
	}
	g.openFolder(g.nodes[0])
	g.openFolder(g.nodes[0])
	if len(g.path) != 2 || len(g.nodes) != 1 || g.nodes[0].id != "a1" {
		t.Fatalf("dentro Acme: path %v, nodi %d", g.path, len(g.nodes))
	}
	if len(g.ghosts) == 0 {
		t.Error("la transizione dovrebbe lasciare i nodi uscenti come fantasmi")
	}
	g.goBack()
	if len(g.path) != 1 || g.selID != "f2" {
		t.Fatalf("indietro: path %v, selezionato %q", g.path, g.selID)
	}
	g.goTo(0)
	if len(g.path) != 0 {
		t.Fatalf("goTo(0): path %v", g.path)
	}
}

func TestSearchAndOpenFolderFromResults(t *testing.T) {
	g := testGame(sampleConfig(3))
	g.query = "prod web"
	g.rebuild(0)
	if len(g.nodes) != 1 || g.nodes[0].id != "a1" || g.nodes[0].where != "Clienti / Acme" {
		t.Fatalf("ricerca: %+v", g.nodes)
	}
	g.query = "acme"
	g.rebuild(0)
	if len(g.nodes) != 1 || g.nodes[0].kind != kindFolder {
		t.Fatalf("ricerca cartella: %d nodi", len(g.nodes))
	}
	g.openFolder(g.nodes[0])
	if g.query != "" || len(g.path) != 2 || g.path[1] != "f2" {
		t.Fatalf("apertura dai risultati: query %q path %v", g.query, g.path)
	}
}

// Se la cartella aperta sparisce (modifica da fuori) si risale alla più vicina esistente.
func TestRebuildKeepsValidPath(t *testing.T) {
	g := testGame(sampleConfig(1))
	g.path = []string{"f1", "f2"}
	g.rebuild(0)
	g.cfg = sampleConfig(1)
	g.cfg.Folders[0].Folders = nil
	g.rebuild(0)
	if len(g.path) != 1 || g.path[0] != "f1" {
		t.Fatalf("path %v", g.path)
	}
}

func TestWrap(t *testing.T) {
	got := wrap("uno due tre quattro cinque sei sette", 10, 2)
	if len(got) != 2 {
		t.Fatalf("%q", got)
	}
	for _, l := range got {
		if len([]rune(l)) > 10 {
			t.Errorf("riga troppo lunga: %q", l)
		}
	}
}

// hue restituisce la tonalità (0–360°) di un colore.
func hue(c rgb) float64 {
	mx, mn := math.Max(c.r, math.Max(c.g, c.b)), math.Min(c.r, math.Min(c.g, c.b))
	d := mx - mn
	if d == 0 {
		return 0
	}
	var h float64
	switch mx {
	case c.r:
		h = math.Mod((c.g-c.b)/d, 6)
	case c.g:
		h = (c.b-c.r)/d + 2
	default:
		h = (c.r-c.g)/d + 4
	}
	return math.Mod(h*60+360, 360)
}

// Verde e rosso sono riservati allo stato dei ping: né le cartelle né i tag
// devono usarli, altrimenti una cartella "verde" sembrerebbe online.
func TestStatusColorsAreReserved(t *testing.T) {
	isStatusHue := func(h float64) bool { return h > 87 && h < 163 || h > 332 || h < 23 }
	for i, c := range folderPalette {
		if isStatusHue(hue(c)) {
			t.Errorf("colore cartella %d ha tonalità di stato: %.0f°", i, hue(c))
		}
	}
	for i := 0; i < 2000; i++ {
		tag := fmt.Sprintf("tag-%d", i)
		if h := hue(tagColor(tag)); isStatusHue(h) {
			t.Fatalf("il tag %q ha tonalità di stato: %.0f°", tag, h)
		}
	}
}

func TestFolderHealth(t *testing.T) {
	cfg := sampleConfig(0)
	g := testGame(cfg)
	g.pings = map[string]ping.Result{"a1": {ID: "a1", State: ping.StateDown}}
	h := g.folderHealth(cfg.Folders[0]) // conta anche le sottocartelle
	if h.up != 0 || h.down != 1 || h.other != 0 {
		t.Fatalf("salute: %+v", h)
	}
}

// Aprendo una cartella, solo quella cliccata vola nel nucleo; le altre si dissolvono.
func TestOpenFolderZoomsOnlyTheOpenedOne(t *testing.T) {
	g := testGame(sampleConfig(2))
	g.rebuild(0)
	g.openFolder(g.nodes[0])
	zoom := 0
	for _, gh := range g.ghosts {
		if gh.zoom {
			zoom++
			if gh.id != "f1" {
				t.Errorf("vola nel nucleo %q invece della cartella aperta", gh.id)
			}
		}
	}
	if zoom != 1 || len(g.ghosts) != 3 {
		t.Fatalf("fantasmi: %d, di cui in volo verso il nucleo: %d", len(g.ghosts), zoom)
	}
	if g.opening != "" {
		t.Error("opening va azzerato dopo la ricostruzione")
	}
}
