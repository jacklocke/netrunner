// Package desktop è l'interfaccia desktop di NetRunner: una finestra in stile
// HUD futuristico in cui cartelle e server sono pulsanti circolari disposti ad
// anelli attorno a un nucleo centrale. Aprire una cartella fa rientrare i
// pulsanti nel nucleo e ne fa uscire di nuovi: le cartelle come piccoli
// sistemi orbitali, i server come terminali che si materializzano come
// ologrammi; sullo sfondo scorre codice "fluttuante" alla Jarvis.
//
// La finestra legge la configurazione e lo stato dei ping direttamente dallo
// store e dallo scheduler; per connettersi e copiare i comandi usa le API
// locali, così segue la stessa strada (e gli stessi controlli) dell'interfaccia
// web, che resta disponibile per le modifiche e le impostazioni.
package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"log"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/jacklocke/netrunner/internal/ping"
	"github.com/jacklocke/netrunner/internal/store"
)

// Options collega la finestra al resto dell'applicazione.
type Options struct {
	Store   *store.Store
	Pinger  *ping.Scheduler
	Ctx     context.Context // chiuso quando l'app deve terminare
	BaseURL string          // http://127.0.0.1:PORT
	Token   string
	// OpenWeb apre l'interfaccia web; fragment seleziona la vista
	// ("edit=<id>", "settings", "keys", "net", "net=<id>" oppure vuoto).
	OpenWeb func(fragment string) error
	Icon    []byte // PNG dell'icona della finestra (facoltativo)
	// PrefsPath è il file delle preferenze della finestra (es. l'audio);
	// vuoto = non si salvano.
	PrefsPath string
}

type nodeKind int

const (
	kindFolder nodeKind = iota
	kindServer
)

// node è un pulsante circolare: una cartella o un server.
type node struct {
	kind   nodeKind
	id     string
	name   string
	folder *store.Folder
	server *store.Server
	where  string // percorso della cartella che lo contiene (in ricerca)
	colIdx int    // indice nella tavolozza delle cartelle
	col    rgb

	ang, rad, r float64 // posizione polare di destinazione e raggio
	born        float64 // istante in cui inizia a comparire
	from        float64 // da dove arriva una cartella: 0 = dal nucleo, >1 = da fuori
	arrived     bool
	intro       float64 // avanzamento dell'animazione d'ingresso, 0..1

	// stato animato
	x, y, scale, alpha float64
	flash, hover       float64
}

// ghost è un pulsante che sta uscendo di scena durante una transizione.
type ghost struct {
	node
	start float64
	out   bool // true: vola verso l'esterno (si torna indietro)
	zoom  bool // la cartella appena aperta: vola nel nucleo
}

type wave struct {
	x, y, born, maxR float64
	col              rgb
}

type toast struct {
	text, hint string
	col        rgb
	born       float64
}

// rect è un'area dello schermo in coordinate logiche.
type rect struct{ x, y, w, h float64 }

func (r rect) contains(x, y float64) bool {
	return x >= r.x && x <= r.x+r.w && y >= r.y && y <= r.y+r.h
}

type button struct {
	rect
	action func()
}

type actionResult struct {
	id, text, hint string
	ok             bool
	sound          func()
}

type game struct {
	o     Options
	api   *apiClient
	sfx   *sound
	fonts *fonts

	W, H, s float64 // dimensioni logiche della finestra e scala del monitor
	t       float64

	cfg   *store.Config
	dirty atomic.Bool

	pingMu    sync.Mutex
	pings     map[string]ping.Result
	pingFeed  chan ping.Result
	results   chan actionResult
	servers   []*store.Server // tutti i server (per il codice di sfondo)
	lastSweep float64

	path      []string // id delle cartelle aperte, dalla radice
	query     string
	nodes     []*node
	ghosts    []ghost
	opening   string // id della cartella che si sta aprendo (per l'animazione)
	selID     string
	hover     int // indice in nodes, -1 se nessuno
	focusT    float64
	lastFocus string
	pulse     float64
	coreHover bool

	lastClickID string
	lastClickT  float64

	code    codeField
	waves   []wave
	toasts  []toast
	buttons []button

	win winState

	bg, scan *ebiten.Image
	bgSize   image.Point
}

// Run apre la finestra e blocca finché non viene chiusa o finché o.Ctx non
// termina. Va chiamata sul thread principale.
func Run(o Options) error {
	f, err := loadFonts()
	if err != nil {
		return err
	}
	g := &game{
		o: o, api: newAPIClient(o.BaseURL, o.Token), sfx: newSound(loadPrefs(o.PrefsPath).Audio), fonts: f,
		W: 1280, H: 800, s: 1, hover: -1,
		pings: map[string]ping.Result{}, pingFeed: make(chan ping.Result, 256), results: make(chan actionResult, 16),
	}
	o.Store.OnChange(func() { g.dirty.Store(true) })
	if o.Pinger != nil {
		for _, r := range o.Pinger.Results() {
			g.pings[r.ID] = r
		}
		ch, unsub := o.Pinger.Subscribe()
		defer unsub()
		go func() {
			for r := range ch {
				g.pingMu.Lock()
				g.pings[r.ID] = r
				g.pingMu.Unlock()
				select {
				case g.pingFeed <- r:
				default:
				}
			}
		}()
	}
	g.cfg, _, _ = o.Store.View()
	g.servers = g.cfg.AllServers()
	g.rebuild(0)

	ebiten.SetWindowTitle("NetRunner")
	setupWindow()
	ebiten.SetWindowSize(1280, 800)
	ebiten.SetWindowSizeLimits(1024, 640, -1, -1)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetTPS(60)
	if len(o.Icon) > 0 {
		if img, _, err := image.Decode(bytes.NewReader(o.Icon)); err == nil {
			ebiten.SetWindowIcon([]image.Image{img})
		}
	}
	return ebiten.RunGame(g)
}

// ---------------------------------------------------------------- geometria

func (g *game) topH() float64    { return 58 }
func (g *game) bottomH() float64 { return 62 }
func (g *game) panelW() float64  { return clamp(g.W*0.28, 300, 380) }

// center è il centro del nucleo, al centro dell'area a sinistra del pannello.
func (g *game) center() (float64, float64) {
	return (g.W - g.panelW()) / 2, g.topH() + (g.H-g.topH()-g.bottomH())/2
}

func (g *game) maxR() float64 {
	return math.Min((g.W-g.panelW())/2, (g.H-g.topH()-g.bottomH())/2) - 12
}

func (g *game) coreR() float64 { return clamp(g.maxR()*0.19, 46, 76) }

// layout dispone i nodi su anelli concentrici: riempie prima quelli interni
// e rimpicciolisce i pulsanti finché tutto non entra nella finestra.
func (g *game) layout() {
	n := len(g.nodes)
	if n == 0 {
		return
	}
	maxR, coreR := g.maxR(), g.coreR()
	r := clamp(maxR*0.13, 22, 48)
	for {
		R := coreR + r*folderScale + 52
		placed, ring, fits := 0, 0, true
		for placed < n {
			gap := math.Max(2*r+18, 104) // spazio anche per le etichette sotto i pulsanti
			capacity := max(1, int(2*math.Pi*R/gap))
			take := min(capacity, n-placed)
			off := float64(ring%2) * math.Pi / float64(max(take, 1))
			for j := 0; j < take; j++ {
				nd := g.nodes[placed+j]
				nd.ang = -math.Pi/2 + off + 2*math.Pi*float64(j)/float64(take)
				nd.rad = R
				nd.r = r
				if nd.kind == kindFolder {
					nd.r = r * folderScale
				}
			}
			if R+r*folderScale+34 > maxR {
				fits = false
			}
			placed += take
			ring++
			R += 2*r*folderScale + 50 // spazio per le etichette (le cartelle ne hanno due righe)
		}
		if fits || r <= 16 {
			return
		}
		r *= 0.9
	}
}

// ---------------------------------------------------------------- dati

// childFolder restituisce la sottocartella diretta di f con quell'id, o nil.
func childFolder(f *store.Folder, id string) *store.Folder {
	if i := slices.IndexFunc(f.Folders, func(sub *store.Folder) bool { return sub.ID == id }); i >= 0 {
		return f.Folders[i]
	}
	return nil
}

// folderAt restituisce la cartella aperta (la radice se path è vuoto).
func (g *game) folderAt(path []string) (*store.Folder, []string) {
	f := &g.cfg.Folder
	valid := path[:0:0]
	for _, id := range path {
		next := childFolder(f, id)
		if next == nil {
			break
		}
		f = next
		valid = append(valid, id)
	}
	return f, valid
}

// pathTo restituisce gli id delle cartelle dalla radice fino a id (inclusa).
func pathTo(f *store.Folder, id string) ([]string, bool) {
	for _, sub := range f.Folders {
		if sub.ID == id {
			return []string{id}, true
		}
		if p, ok := pathTo(sub, id); ok {
			return append([]string{sub.ID}, p...), true
		}
	}
	return nil, false
}

func (g *game) pathNames(path []string) []string {
	var names []string
	f := &g.cfg.Folder
	for _, id := range path {
		if sub := childFolder(f, id); sub != nil {
			names = append(names, sub.Name)
			f = sub
		}
	}
	return names
}

func serverColor(s *store.Server) rgb {
	if len(s.Tags) > 0 {
		return tagColor(s.Tags[0])
	}
	return colHUD
}

// matches applica la ricerca: ogni parola deve comparire in nome, host,
// utente, note, link o tag (gli stessi campi della ricerca web, serverMatches).
func matches(s *store.Server, words []string) bool {
	hay := strings.ToLower(strings.Join(append([]string{s.Name, s.Host, s.User, s.Notes, s.Link}, s.Tags...), " "))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// rebuild ricrea i nodi della vista corrente. dir indica l'animazione:
// +1 si entra in una cartella (i vecchi rientrano nel nucleo, i nuovi escono),
// -1 si torna indietro (i vecchi volano via, i nuovi arrivano da fuori),
// 0 aggiornamento sul posto (i nodi già presenti non si animano di nuovo).
func (g *game) rebuild(dir int) {
	old := map[string]*node{}
	for _, n := range g.nodes {
		old[n.id] = n
	}
	var nodes []*node
	if q := strings.TrimSpace(strings.ToLower(g.query)); q != "" {
		words := strings.Fields(q)
		var walk func(f *store.Folder, names []string)
		walk = func(f *store.Folder, names []string) {
			for i, sub := range f.Folders {
				if strings.Contains(strings.ToLower(sub.Name), q) {
					nodes = append(nodes, &node{kind: kindFolder, id: sub.ID, name: sub.Name, folder: sub, where: strings.Join(names, " / "), colIdx: i})
				}
			}
			for _, s := range f.Servers {
				if matches(s, words) {
					nodes = append(nodes, &node{kind: kindServer, id: s.ID, name: s.Name, server: s, where: strings.Join(names, " / ")})
				}
			}
			for _, sub := range f.Folders {
				walk(sub, append(slices.Clone(names), sub.Name))
			}
		}
		walk(&g.cfg.Folder, nil)
		if len(nodes) > 60 {
			nodes = nodes[:60]
		}
	} else {
		var f *store.Folder
		f, g.path = g.folderAt(g.path)
		for i, sub := range f.Folders {
			nodes = append(nodes, &node{kind: kindFolder, id: sub.ID, name: sub.Name, folder: sub, colIdx: i})
		}
		for _, s := range f.Servers {
			nodes = append(nodes, &node{kind: kindServer, id: s.ID, name: s.Name, server: s})
		}
	}

	// Transizione: i nodi uscenti diventano fantasmi.
	if dir != 0 {
		for _, n := range g.nodes {
			g.ghosts = append(g.ghosts, ghost{node: *n, start: g.t, out: dir < 0, zoom: dir > 0 && n.id == g.opening})
		}
	}
	delay := 0.0
	switch {
	case dir > 0:
		delay = 0.32 // dopo che la cartella aperta ha raggiunto il nucleo
	case dir < 0:
		delay = 0.22
	}
	for i, n := range nodes {
		if n.kind == kindFolder {
			n.col = folderPalette[n.colIdx%len(folderPalette)]
		} else {
			n.col = serverColor(n.server)
		}
		n.scale = 1
		if o, ok := old[n.id]; ok && dir == 0 {
			n.born, n.from, n.arrived, n.intro = o.born, o.from, o.arrived, o.intro
			n.x, n.y, n.flash, n.hover = o.x, o.y, o.flash, o.hover
			continue
		}
		n.born = g.t + delay + float64(i)*0.055
		if dir < 0 {
			n.from = 1.8
		}
	}
	g.nodes = nodes
	g.hover = -1
	if g.selID != "" && g.indexOf(g.selID) < 0 {
		g.selID = ""
	}
	g.layout()
}

func (g *game) indexOf(id string) int {
	return slices.IndexFunc(g.nodes, func(n *node) bool { return n.id == id })
}

func (g *game) selected() *node {
	if i := g.indexOf(g.selID); i >= 0 {
		return g.nodes[i]
	}
	return nil
}

// focus è il nodo mostrato nel pannello: quello sotto il mouse, altrimenti il selezionato.
func (g *game) focus() *node {
	if g.hover >= 0 && g.hover < len(g.nodes) {
		return g.nodes[g.hover]
	}
	return g.selected()
}

// folderScale: le cartelle sono un po' più grandi dei server.
const folderScale = 1.15

// health conta lo stato dei server di una cartella, sottocartelle comprese:
// online, offline e senza dati (non ancora controllati o con ping spento).
type health struct{ up, down, other int }

func (h health) total() int { return h.up + h.down + h.other }

// add conta un server nello stato indicato dal suo ultimo ping.
func (h *health) add(state string) {
	switch state {
	case ping.StateUp:
		h.up++
	case ping.StateDown:
		h.down++
	default:
		h.other++
	}
}

// healthOf conta lo stato dei server indicati.
func (g *game) healthOf(servers []*store.Server) health {
	var h health
	for _, s := range servers {
		h.add(g.pingOf(s.ID).State)
	}
	return h
}

func (g *game) folderHealth(f *store.Folder) health {
	var h health
	var walk func(f *store.Folder)
	walk = func(f *store.Folder) {
		for _, s := range f.Servers {
			h.add(g.pingOf(s.ID).State)
		}
		for _, sub := range f.Folders {
			walk(sub)
		}
	}
	walk(f)
	return h
}

func (g *game) pingOf(id string) ping.Result {
	g.pingMu.Lock()
	defer g.pingMu.Unlock()
	if r, ok := g.pings[id]; ok {
		return r
	}
	return ping.Result{ID: id, State: ping.StateUnknown}
}

// ---------------------------------------------------------------- navigazione

func (g *game) openFolder(n *node) {
	if g.query != "" {
		p, ok := pathTo(&g.cfg.Folder, n.id)
		if !ok {
			return
		}
		g.query = ""
		g.path = p
	} else {
		g.path = append(slices.Clone(g.path), n.id)
	}
	g.selID = ""
	g.pulse = 1
	g.sfx.open()
	g.opening = n.id
	g.rebuild(1)
	g.opening = ""
	g.burstListing()
}

func (g *game) goBack() {
	switch {
	case g.query != "":
		g.query = ""
	case len(g.path) > 0:
		g.selID = g.path[len(g.path)-1] // al ritorno resta evidenziata la cartella da cui si esce
		g.path = g.path[:len(g.path)-1]
	default:
		g.selID = ""
		return
	}
	g.pulse = 1
	g.sfx.back()
	g.rebuild(-1)
}

func (g *game) goTo(depth int) {
	if g.query == "" && depth >= len(g.path) {
		return
	}
	g.query = ""
	g.path = g.path[:min(depth, len(g.path))]
	g.selID = ""
	g.pulse = 1
	g.sfx.back()
	g.rebuild(-1)
}

// burstListing fa scrivere accanto al nucleo l'elenco della cartella aperta.
func (g *game) burstListing() {
	cx, cy := g.center()
	lines := []string{"$ ls /" + strings.Join(g.pathNames(g.path), "/")}
	for _, n := range g.nodes {
		if len(lines) >= 9 {
			lines = append(lines, fmt.Sprintf("  ... +%d", len(g.nodes)-8))
			break
		}
		if n.kind == kindFolder {
			lines = append(lines, "  drwx  "+n.name+"/")
		} else {
			lines = append(lines, fmt.Sprintf("  %-6s  %s  %s", n.server.Protocol, n.name, store.TargetText(n.server)))
		}
	}
	g.code.burst(g.t, cx+g.coreR()+20, cy-g.maxR()+10, lines, colHUD)
}

// ---------------------------------------------------------------- azioni

func (g *game) toast(text, hint string, col rgb) {
	g.toasts = append(g.toasts, toast{text: text, hint: hint, col: col, born: g.t})
	if len(g.toasts) > 3 {
		g.toasts = g.toasts[len(g.toasts)-3:]
	}
}

func (g *game) async(id string, fn func() actionResult) {
	go func() {
		r := fn()
		r.id = id
		g.results <- r
	}()
}

func errResult(err error) actionResult {
	var ae *apiError
	if errors.As(err, &ae) {
		return actionResult{text: ae.Message, hint: ae.Hint}
	}
	return actionResult{text: err.Error()}
}

func (g *game) connect(n *node) {
	if n == nil || n.kind != kindServer {
		return
	}
	n.flash = 1
	g.waves = append(g.waves, wave{x: n.x, y: n.y, born: g.t, maxR: n.r * 4, col: n.col})
	g.code.burst(g.t, n.x+n.r+14, n.y-n.r, []string{
		"> uplink " + n.name,
		"  target " + store.TargetText(n.server),
		"  handshake ...",
	}, n.col)
	g.async(n.id, func() actionResult {
		name, err := g.api.connect(n.id)
		if err != nil {
			return errResult(err)
		}
		return actionResult{ok: true, text: "LINK STABILITO › " + n.name, hint: "client: " + name, sound: g.sfx.connect}
	})
}

func (g *game) copyCommand(n *node, ssh bool) {
	if n == nil || n.kind != kindServer {
		return
	}
	g.async(n.id, func() actionResult {
		cmd, sshCmd, err := g.api.command(n.id)
		if ssh {
			cmd = sshCmd
			if cmd != "" {
				err = nil // l'errore riguarda il client configurato, non la variante ssh
			}
		}
		if err != nil {
			return errResult(err)
		}
		if cmd == "" {
			return actionResult{text: "Nessun comando disponibile"}
		}
		if err := copyToClipboard(cmd); err != nil {
			return errResult(err)
		}
		return actionResult{ok: true, text: "COPIATO", hint: truncate(cmd, 70), sound: g.sfx.hover}
	})
}

func (g *game) copyValue(label, v string) {
	if v == "" {
		return
	}
	if err := copyToClipboard(v); err != nil {
		g.toast(err.Error(), "", colDown)
		return
	}
	g.toast("COPIATO › "+label, truncate(v, 70), colUp)
}

func (g *game) openWeb(fragment string) {
	if g.o.OpenWeb == nil {
		return
	}
	if err := g.o.OpenWeb(fragment); err != nil {
		g.toast("Impossibile aprire il browser", err.Error(), colDown)
		return
	}
	g.toast("INTERFACCIA WEB APERTA", "modifiche, impostazioni e strumenti di rete sono nel browser", colHUD)
}

// openNet apre gli strumenti di rete nel browser, puntati sul server n se
// ha un indirizzo di rete.
func (g *game) openNet(n *node) {
	if n != nil && n.kind == kindServer && store.IsNetwork(n.server.Protocol) {
		g.openWeb("net=" + url.QueryEscape(n.id))
		return
	}
	g.openWeb("net")
}

func (g *game) pingNow(n *node) {
	if g.o.Pinger == nil {
		return
	}
	if n != nil && n.kind == kindServer {
		if !store.IsNetwork(n.server.Protocol) {
			g.toast("PING NON PREVISTO", "seriale e terminale locale non hanno un indirizzo di rete", colHUD)
			return
		}
		g.o.Pinger.PingNow(n.id)
		g.toast("PING › "+n.name, "", colHUD)
		return
	}
	g.o.Pinger.PingNow()
	g.toast("PING DI TUTTI I SERVER", "", colHUD)
}

// ---------------------------------------------------------------- ciclo

func (g *game) LayoutF(ow, oh float64) (float64, float64) {
	g.s = ebiten.Monitor().DeviceScaleFactor()
	if g.s <= 0 {
		g.s = 1
	}
	if ow != g.W || oh != g.H {
		g.W, g.H = ow, oh
		g.layout()
	}
	return ow * g.s, oh * g.s
}

func (g *game) Layout(ow, oh int) (int, int) { panic("non usato: c'è LayoutF") }

func (g *game) Update() error {
	select {
	case <-g.o.Ctx.Done():
		return ebiten.Termination
	default:
	}
	const dt = 1.0 / 60
	g.t += dt
	if g.win.quitting && g.t-g.win.quitT >= quitDuration {
		return ebiten.Termination
	}

	if g.dirty.Swap(false) {
		g.cfg, _, _ = g.o.Store.View()
		g.servers = g.cfg.AllServers()
		g.rebuild(0)
	}
	g.drainEvents()
	if !g.updateWindow() {
		g.handleInput()
	}
	g.animate(dt)
	return nil
}

func (g *game) drainEvents() {
	for {
		select {
		case r := <-g.pingFeed:
			g.onPing(r)
		case r := <-g.results:
			col := colDown
			if r.ok {
				col = colUp
			}
			g.toast(r.text, r.hint, col)
			if r.sound != nil {
				r.sound()
			} else if !r.ok {
				g.sfx.fail()
			}
		default:
			return
		}
	}
}

// onPing anima il nodo che ha appena risposto (o no) e scrive una riga di log.
func (g *game) onPing(r ping.Result) {
	i := g.indexOf(r.ID)
	if i < 0 || r.State == ping.StateOff || r.State == ping.StateUnknown {
		return
	}
	n := g.nodes[i]
	line, col := fmt.Sprintf("%s  icmp time=%.1fms", n.server.Host, r.LatencyMs), colUp
	if r.State == ping.StateDown {
		line, col = n.server.Host+"  request timeout", colDown
	}
	n.flash = math.Max(n.flash, 0.35)
	g.code.add(&codeLine{text: line, x: n.x + n.r + 8, y: n.y + n.r*0.2, vx: 4, vy: -8, z: 0.8,
		born: g.t, life: 2.6, speed: 90, col: col, bright: 0.5})
}

func (g *game) mouse() (float64, float64) {
	x, y := ebiten.CursorPosition()
	return float64(x) / g.s, float64(y) / g.s
}

func (g *game) handleInput() {
	mx, my := g.mouse()
	cx, cy := g.center()

	// Nodo sotto il mouse.
	prev := g.hover
	g.hover = -1
	for i := len(g.nodes) - 1; i >= 0; i-- {
		n := g.nodes[i]
		if n.alpha > 0.5 && n.intro > 0.6 && math.Hypot(mx-n.x, my-n.y) <= n.r*n.scale+4 {
			g.hover = i
			break
		}
	}
	if g.hover >= 0 && g.hover != prev {
		g.sfx.hover()
	}
	g.coreHover = math.Hypot(mx-cx, my-cy) <= g.coreR()
	if f := g.focus(); f != nil && f.id != g.lastFocus {
		g.lastFocus, g.focusT = f.id, g.t
	} else if f == nil && g.lastFocus != "" {
		g.lastFocus, g.focusT = "", g.t
	}

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		g.click(mx, my)
	}
	if g.win.dragging || g.win.resizing {
		return
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) || inpututil.IsMouseButtonJustPressed(ebiten.MouseButton3) {
		g.goBack()
	}
	g.keyboard()
}

// clickButton esegue l'azione del pulsante che si trova in quel punto, se c'è.
func (g *game) clickButton(mx, my float64) bool {
	for _, b := range g.buttons {
		if b.contains(mx, my) {
			b.action()
			return true
		}
	}
	return false
}

func (g *game) click(mx, my float64) {
	if g.clickButton(mx, my) || g.windowClick(mx, my) {
		return
	}
	if g.hover >= 0 {
		n := g.nodes[g.hover]
		if n.kind == kindFolder {
			g.openFolder(n)
			return
		}
		double := g.lastClickID == n.id && g.t-g.lastClickT < 0.4
		g.lastClickID, g.lastClickT = n.id, g.t
		g.selID = n.id
		if double {
			g.connect(n)
			return
		}
		n.flash = math.Max(n.flash, 0.7)
		g.waves = append(g.waves, wave{x: n.x, y: n.y, born: g.t, maxR: n.r * 1.6, col: n.col})
		g.sfx.blip()
		return
	}
	if g.coreHover {
		g.goBack()
	}
}

func (g *game) keyboard() {
	mod := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	sel := g.selected()
	just := inpututil.IsKeyJustPressed
	repeat := func(k ebiten.Key) bool {
		d := inpututil.KeyPressDuration(k)
		return d == 1 || d > 20 && d%4 == 0
	}

	switch {
	case nativeFullscreen && ebiten.IsKeyPressed(ebiten.KeyControl) && ebiten.IsKeyPressed(ebiten.KeyMeta) && just(ebiten.KeyF):
		g.toggleMaximize() // ⌃⌘F, la scorciatoia standard di macOS
	case mod && just(ebiten.KeyE):
		if sel != nil && sel.kind == kindServer {
			g.openWeb("edit=" + sel.id)
		} else {
			g.openWeb("")
		}
	case mod && just(ebiten.KeyC):
		g.copyCommand(sel, false)
	case mod && just(ebiten.KeyQ):
		g.askQuit()
	case mod && just(ebiten.KeyM):
		g.toggleAudio()
	case mod && just(ebiten.KeyN):
		g.openNet(sel)
	case mod && just(ebiten.KeyO):
		g.openWeb("")
	case mod && just(ebiten.KeyComma):
		g.openWeb("settings")
	case just(ebiten.KeyF5):
		g.pingNow(sel)
	case just(ebiten.KeyEnter), just(ebiten.KeyKPEnter):
		if sel == nil && len(g.nodes) > 0 {
			sel = g.nodes[0]
		}
		if sel != nil {
			if sel.kind == kindFolder {
				g.openFolder(sel)
			} else {
				g.connect(sel)
			}
		}
	case just(ebiten.KeyEscape):
		g.goBack()
	case repeat(ebiten.KeyBackspace):
		if r := []rune(g.query); len(r) > 0 {
			g.query = string(r[:len(r)-1])
			g.rebuild(0)
		} else if inpututil.KeyPressDuration(ebiten.KeyBackspace) == 1 {
			g.goBack()
		}
	case repeat(ebiten.KeyArrowRight), repeat(ebiten.KeyArrowDown), just(ebiten.KeyTab) && !ebiten.IsKeyPressed(ebiten.KeyShift):
		g.moveSel(1)
	case repeat(ebiten.KeyArrowLeft), repeat(ebiten.KeyArrowUp), just(ebiten.KeyTab):
		g.moveSel(-1)
	}

	if mod {
		return
	}
	if chars := ebiten.AppendInputChars(nil); len(chars) > 0 {
		before := g.query
		for _, r := range chars {
			if r >= ' ' && len([]rune(g.query)) < 40 {
				g.query += string(r)
			}
		}
		if g.query != before {
			if before == "" {
				g.pulse = 1
				g.rebuild(1)
			} else {
				g.rebuild(0)
				// I risultati nuovi compaiono subito, senza attendere la sequenza.
				for i, n := range g.nodes {
					if !n.arrived {
						n.born = g.t + float64(i)*0.02
					}
				}
			}
		}
	}
}

func (g *game) moveSel(d int) {
	if len(g.nodes) == 0 {
		return
	}
	i := g.indexOf(g.selID)
	if i < 0 {
		i = 0
		if d < 0 {
			i = len(g.nodes) - 1
		}
	} else {
		i = (i + d + len(g.nodes)) % len(g.nodes)
	}
	g.selID = g.nodes[i].id
	g.nodes[i].flash = math.Max(g.nodes[i].flash, 0.6)
	g.sfx.tick(i)
}

func (g *game) toggleAudio() {
	if !g.sfx.available() {
		g.toast("AUDIO NON DISPONIBILE", "su Linux si attiva con NETRUNNER_AUDIO=1", colWarn)
		return
	}
	g.sfx.muted = !g.sfx.muted
	// L'ultima scelta vale anche al prossimo avvio.
	if err := savePrefs(g.o.PrefsPath, prefs{Audio: !g.sfx.muted}); err != nil {
		log.Printf("avviso: impossibile salvare la preferenza dell'audio: %v", err)
	}
	if g.sfx.muted {
		g.toast("AUDIO DISATTIVATO", "", colDim)
	} else {
		g.toast("AUDIO ATTIVO", "", colHUD)
		g.sfx.tick(0)
	}
}

// animate aggiorna posizioni, lampi, onde e codice di sfondo.
func (g *game) animate(dt float64) {
	cx, cy := g.center()
	g.pulse = approach(g.pulse, 0, 3, dt)

	// Il radar accende appena i nodi che attraversa.
	sweep := math.Mod(g.t*0.9, 2*math.Pi)
	prevSweep := g.lastSweep
	g.lastSweep = sweep

	arrivals := 0
	for i, n := range g.nodes {
		var p float64
		if n.kind == kindFolder {
			// Cartella: esce dal nucleo (o rientra da fuori) in linea retta
			// mentre il contorno si disegna.
			p = (g.t - n.born) / folderIntro
			rad := n.rad * (n.from + (1-n.from)*easeOutCubic(p))
			n.x, n.y = cx+math.Cos(n.ang)*rad, cy+math.Sin(n.ang)*rad
			n.alpha = clamp(p*3, 0, 1)
		} else {
			// Server: resta al suo posto; prima arriva il raggio, poi si materializza.
			p = (g.t - n.born) / peerIntro
			n.x, n.y = cx+math.Cos(n.ang)*n.rad, cy+math.Sin(n.ang)*n.rad
			n.alpha = 0
			if p > 0 {
				n.alpha = 1
			}
		}
		n.intro = clamp(p, 0, 1)
		if p >= 1 && !n.arrived {
			n.arrived = true
			if arrivals < 8 { // non troppi suoni insieme
				if n.kind == kindFolder {
					n.flash = 0.8
					g.sfx.folderIn()
				} else {
					n.flash = 0.6
					g.waves = append(g.waves, wave{x: n.x, y: n.y, born: g.t, maxR: n.r * 1.4, col: n.col})
					g.sfx.peerIn()
				}
				arrivals++
			}
		}
		target := 1.0
		if i == g.hover {
			target = 1.1
		}
		n.scale = approach(n.scale, target, 14, dt)
		if n.kind == kindFolder {
			n.scale *= clamp(0.4+p, 0, 1)
		}
		hv := 0.0
		if i == g.hover || n.id == g.selID {
			hv = 1
		}
		n.hover = approach(n.hover, hv, 12, dt)
		n.flash = approach(n.flash, 0, 4, dt)
		a := math.Mod(math.Mod(n.ang, 2*math.Pi)+2*math.Pi, 2*math.Pi)
		if n.arrived && prevSweep <= sweep && a > prevSweep && a <= sweep {
			n.flash = math.Max(n.flash, 0.22)
		}
	}

	g.ghosts = slices.DeleteFunc(g.ghosts, func(gh ghost) bool { return g.t-gh.start >= zoomDur })
	g.waves = slices.DeleteFunc(g.waves, func(w wave) bool { return g.t-w.born >= 0.9 })
	g.toasts = slices.DeleteFunc(g.toasts, func(t toast) bool { return g.t-t.born >= 4.5 })

	g.code.update(g.t, dt, g.W-g.panelW(), g.H, g.servers)
}

// sinceFocus è il tempo trascorso da quando il pannello mostra il nodo attuale.
func (g *game) sinceFocus() float64 { return g.t - g.focusT }
