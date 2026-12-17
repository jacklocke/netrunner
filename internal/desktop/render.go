package desktop

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/jacklocke/netrunner/internal/ping"
	"github.com/jacklocke/netrunner/internal/store"
)

func (g *game) Draw(screen *ebiten.Image) {
	c := canvas{dst: screen, s: g.s, f: g.fonts}
	g.buttons = g.buttons[:0]
	mx, my := g.mouse()
	cx, cy := g.center()

	g.drawBackground(screen)
	g.code.draw(c, g.t, (mx-cx)/g.W, (my-cy)/g.H)
	g.drawRadar(c)
	g.drawBeams(c)
	for _, gh := range g.ghosts {
		g.drawGhost(c, gh)
	}
	for i, n := range g.nodes {
		g.drawNode(c, n, i)
	}
	g.drawWaves(c)
	g.drawCore(c)
	if h := g.hover; h >= 0 && h < len(g.nodes) {
		g.drawCallout(c, g.nodes[h])
	}
	if len(g.nodes) == 0 {
		msg := "CARTELLA VUOTA"
		if g.query != "" {
			msg = "NESSUN RISULTATO PER «" + g.query + "»"
		}
		c.text(msg, cx, cy+g.coreR()+60, 13, colDim.a(0.9), 1, true)
		c.text("modifica la configurazione dall'interfaccia web (Ctrl+E)", cx, cy+g.coreR()+80, 11, colDim.a(0.6), 1, false)
	}
	g.drawTopBar(c)
	g.drawPanel(c)
	g.drawBottomBar(c)
	g.drawToasts(c)
	g.drawGrip(c)
	g.drawFrameBorder(c)
	g.drawConfirm(c)
	g.drawShutdown(c)
	g.drawScanlines(screen)
}

// ---------------------------------------------------------------- sfondo

// drawBackground disegna fondo, griglia di punti e alone centrale; l'immagine
// è preparata una volta sola per ogni dimensione della finestra.
func (g *game) drawBackground(screen *ebiten.Image) {
	size := screen.Bounds().Size()
	if g.bg == nil || g.bgSize != size {
		g.bgSize = size
		if g.bg != nil {
			g.bg.Deallocate()
			g.scan.Deallocate()
		}
		g.bg = ebiten.NewImage(size.X, size.Y)
		g.scan = ebiten.NewImage(size.X, size.Y)
		c := canvas{dst: g.bg, s: g.s, f: g.fonts}
		c.fillRect(0, 0, g.W, g.H, colBG.a(1))
		cx, cy := g.center()
		for i := 30; i >= 1; i-- {
			c.disc(cx, cy, g.maxR()*1.6*float64(i)/30, hex(0x0A2A40).a(0.035))
		}
		for x := 16.0; x < g.W; x += 28 {
			for y := g.topH() + 10; y < g.H-g.bottomH(); y += 28 {
				c.fillRect(x, y, 1, 1, colHUD.a(0.10))
			}
		}
		// Linee di scansione, sopra tutto: una riga scura ogni 3 pixel fisici.
		for y := 0; y < size.Y; y += 3 {
			g.scan.SubImage(image.Rect(0, y, size.X, y+1)).(*ebiten.Image).Fill(colBG.a(0.22))
		}
	}
	screen.DrawImage(g.bg, nil)
}

func (g *game) drawScanlines(screen *ebiten.Image) {
	if g.scan != nil {
		screen.DrawImage(g.scan, nil)
	}
}

// drawRadar: anelli guida, tacche e il fascio che ruota attorno al nucleo.
func (g *game) drawRadar(c canvas) {
	cx, cy := g.center()
	maxR := g.maxR()
	c.ring(cx, cy, maxR, 1, colHUD.a(0.10))
	for i := 0; i < 72; i++ {
		a := float64(i) * math.Pi / 36
		l := 4.0
		if i%6 == 0 {
			l = 10
		}
		c.line(cx+math.Cos(a)*maxR, cy+math.Sin(a)*maxR, cx+math.Cos(a)*(maxR-l), cy+math.Sin(a)*(maxR-l), 1, colHUD.a(0.18))
	}
	// Anelli su cui stanno i nodi.
	seen := map[int]bool{}
	for _, n := range g.nodes {
		k := int(n.rad)
		if !seen[k] {
			seen[k] = true
			c.ring(cx, cy, n.rad, 1, colHUD.a(0.06))
		}
	}
	sweep := math.Mod(g.t*0.9, 2*math.Pi)
	const steps = 14
	for i := 0; i < steps; i++ {
		a1 := sweep - float64(i)*0.035
		c.wedge(cx, cy, g.coreR()+6, maxR, a1-0.036, a1, colHUD.a(0.05*(1-float64(i)/steps)), true)
	}
	c.line(cx+math.Cos(sweep)*(g.coreR()+6), cy+math.Sin(sweep)*(g.coreR()+6), cx+math.Cos(sweep)*maxR, cy+math.Sin(sweep)*maxR, 1, colHUD.a(0.35))
}

// drawBeams collega il nucleo ai nodi, con un "pacchetto" che viaggia sul fascio.
func (g *game) drawBeams(c canvas) {
	cx, cy := g.center()
	coreR := g.coreR()
	for i, n := range g.nodes {
		if n.alpha <= 0 {
			continue
		}
		d := math.Hypot(n.x-cx, n.y-cy)
		if d < coreR+n.r {
			continue
		}
		ux, uy := (n.x-cx)/d, (n.y-cy)/d
		x0, y0 := cx+ux*(coreR+4), cy+uy*(coreR+4)
		x1, y1 := n.x-ux*n.r*n.scale, n.y-uy*n.r*n.scale
		// Server in arrivo: il raggio parte dal nucleo e lo raggiunge.
		if n.kind == kindServer && n.intro < beamPart {
			k := easeOutCubic(n.intro / beamPart)
			hx, hy := x0+(x1-x0)*k, y0+(y1-y0)*k
			c.line(x0, y0, hx, hy, 1.5, n.col.a(0.7))
			c.disc(hx, hy, 3, n.col.mix(colWhite, 0.6).a(1))
			c.glow(hx, hy, 4, n.col, 0.8)
			continue
		}
		c.line(x0, y0, x1, y1, 1, n.col.a((0.10+0.35*n.hover+0.4*n.flash)*n.alpha))
		f := math.Mod(g.t*0.5+float64(i)*0.137, 1)
		c.disc(x0+(x1-x0)*f, y0+(y1-y0)*f, 1.8, n.col.a(0.6*n.alpha))
	}
}

func (g *game) drawWaves(c canvas) {
	for _, w := range g.waves {
		p := (g.t - w.born) / 0.9
		e := easeOutCubic(p)
		c.ring(w.x, w.y, 10+w.maxR*e, 2*(1-p)+0.5, w.col.a(0.8*(1-p)))
		c.ring(w.x, w.y, 10+w.maxR*0.6*e, 1, w.col.a(0.5*(1-p)))
	}
}

// ---------------------------------------------------------------- nucleo

func (g *game) drawCore(c canvas) {
	cx, cy := g.center()
	R := g.coreR() * (1 + g.pulse*0.12)
	t := g.t
	hv := 0.0
	if g.coreHover && (len(g.path) > 0 || g.query != "") {
		hv = 1
	}
	c.glow(cx, cy, R, colHUD, 0.35+g.pulse*1.2+hv*0.3)
	c.disc(cx, cy, R, colBG.a(0.92))
	c.disc(cx, cy, R, colHUD.a(0.05+0.08*hv+0.2*g.pulse))
	c.ring(cx, cy, R, 2, colHUD.a(0.9))

	// Archi rotanti, in senso opposto, come un reattore.
	for k := 0; k < 3; k++ {
		a := t*0.9 + float64(k)*2*math.Pi/3
		c.arc(cx, cy, R-9, a, a+1.4, 3, colHUD.a(0.65), true)
	}
	for k := 0; k < 4; k++ {
		a := -t*0.5 + float64(k)*math.Pi/2
		c.arc(cx, cy, R+9, a, a+0.9, 1.5, colHUD.a(0.5), false)
	}
	for i := 0; i < 48; i++ {
		a := float64(i)*math.Pi/24 + t*0.15
		l := 3.0
		if i%4 == 0 {
			l = 7
		}
		c.line(cx+math.Cos(a)*(R+16), cy+math.Sin(a)*(R+16), cx+math.Cos(a)*(R+16+l), cy+math.Sin(a)*(R+16+l), 1, colHUD.a(0.35))
	}
	for k := 0; k < 24; k++ {
		a := t*0.25 + float64(k)*math.Pi/12
		c.arc(cx, cy, R+30, a, a+0.14, 1, colHUD.a(0.25), false)
	}
	c.ring(cx, cy, R*0.62, 1, colHUD.a(0.3))

	title, sub := "NETRUNNER", fmt.Sprintf("%d NODI", len(g.nodes))
	switch {
	case g.query != "":
		title = "RICERCA"
		sub = fmt.Sprintf("%d RISULTATI", len(g.nodes))
	case len(g.path) > 0:
		names := g.pathNames(g.path)
		title = names[len(names)-1]
	}
	maxChars := int(R * 1.5 / 9)
	c.text(strings.ToUpper(truncate(title, maxChars)), cx, cy-6, 15, colText.a(1), 1, true)
	c.text(sub, cx, cy+12, 10, colHUD.a(0.8), 1, false)
	if len(g.path) > 0 || g.query != "" {
		c.text("◄ INDIETRO", cx, cy+R*0.62+2, 9, colHUD.a(0.55+0.45*hv), 1, false)
	}
}

// ---------------------------------------------------------------- nodi

// Durate delle animazioni di ingresso e di uscita.
const (
	folderIntro = 0.55 // la cartella esce dal nucleo mentre il contorno si disegna
	peerIntro   = 0.65 // il raggio raggiunge il server, poi l'ologramma si stampa
	beamPart    = 0.35 // frazione di peerIntro occupata dal raggio
	ghostDur    = 0.35
	zoomDur     = 0.5 // la cartella aperta vola nel nucleo
)

// seed restituisce per ogni id un numero stabile in [0, 1), per sfasare le
// animazioni dei nodi tra loro.
func seed(id string) float64 {
	return float64(hash32(id)%10007) / 10007
}

// stateColor è il colore che indica lo stato di un ping.
func stateColor(state string) rgb {
	switch state {
	case ping.StateUp:
		return colUp
	case ping.StateDown:
		return colDown
	default:
		return colUnk
	}
}

// labelChars è quanti caratteri entrano nelle scritte sotto il nodo.
func (n *node) labelChars() int { return max(6, int((n.r*2+40)/7.2)) }

func (g *game) drawGhost(c canvas, gh ghost) {
	cx, cy := g.center()
	n := gh.node
	n.hover = 0
	n.intro = 1
	switch {
	case gh.zoom:
		// La cartella aperta raggiunge il nucleo e ci si fonde.
		q := clamp((g.t-gh.start)/zoomDur, 0, 1)
		e := easeInCubic(q)
		n.x, n.y = n.x+(cx-n.x)*easeOutCubic(q), n.y+(cy-n.y)*easeOutCubic(q)
		n.scale = 1 + (g.coreR()/n.r-1)*e
		n.alpha = 1 - e
	case gh.out:
		// Si torna indietro: i nodi vengono spinti fuori dalla finestra.
		q := clamp((g.t-gh.start)/ghostDur, 0, 1)
		rad := n.rad * (1 + q*0.7)
		n.x, n.y = cx+math.Cos(n.ang)*rad, cy+math.Sin(n.ang)*rad
		n.scale, n.alpha = 1+q*0.3, (1-q)*0.9
	default:
		// Si entra in una cartella: le altre si dissolvono sul posto.
		q := clamp((g.t-gh.start)/ghostDur, 0, 1)
		n.scale, n.alpha = 1-q*0.35, (1-q)*0.8
	}
	g.drawNode(c, &n, -1)
}

func (g *game) drawNode(c canvas, n *node, idx int) {
	if n.alpha <= 0.01 {
		return
	}
	if n.kind == kindFolder {
		g.drawFolder(c, n)
	} else {
		g.drawPeer(c, n)
	}

	// Mirino su hover e tratteggio sulla selezione, comuni a entrambi.
	x, y, r := n.x, n.y, n.r*n.scale
	a, hv := n.alpha, n.hover
	if hv > 0.02 {
		for k := 0; k < 4; k++ {
			s := g.t*1.6 + float64(k)*math.Pi/2
			c.arc(x, y, r+15, s, s+0.55, 2, colHUD.a(hv*a*0.9), true)
		}
	}
	if n.id == g.selID {
		for k := 0; k < 16; k++ {
			s := -g.t*0.7 + float64(k)*math.Pi/8
			c.arc(x, y, r+21, s, s+0.2, 1, n.col.a(0.7*a), false)
		}
	}
}

// ---------------------------------------------------------------- cartelle

// drawFolder: una cartella è un piccolo sistema orbitale. Al centro il numero
// di elementi, attorno un giroscopio e un satellite per ogni elemento
// contenuto (le sottocartelle nel colore della cartella, i server nel colore
// del loro stato), fuori l'anello con la salute dei server.
func (g *game) drawFolder(c canvas, n *node) {
	x, y, r := n.x, n.y, n.r*n.scale
	a, hv, fl, in := n.alpha, n.hover, n.flash, n.intro
	col := n.col
	h := g.folderHealth(n.folder)

	// Settore con tutti i server offline: alone rosso che pulsa.
	if h.down > 0 && h.up == 0 {
		c.glow(x, y, r, colDown, (0.25+0.2*math.Sin(g.t*3))*a*in)
	}
	c.glow(x, y, r, col, (0.15+0.5*hv+1.2*fl)*a)
	c.disc(x, y, r, colBG.a(0.9*a))
	c.disc(x, y, r, col.a((0.12+0.10*hv+0.6*fl)*a*in))

	// Contorno: durante l'ingresso si disegna da solo, come un'iride.
	top := -math.Pi / 2
	c.arc(x, y, r, top, top+2*math.Pi*in, 2.5, col.a((0.85+0.15*hv)*a), false)
	if in < 1 {
		ex, ey := x+math.Cos(top+2*math.Pi*in)*r, y+math.Sin(top+2*math.Pi*in)*r
		c.disc(ex, ey, 3, col.mix(colWhite, 0.6).a(a))
		return
	}

	// Giroscopio: due archi che girano in senso opposto, più veloci su hover.
	spin := g.t * (0.7 + 1.6*hv)
	for k := 0; k < 2; k++ {
		s := spin + float64(k)*math.Pi
		c.arc(x, y, r-5, s, s+2.1, 1.5, col.a(0.6*a), false)
		s = -spin*0.8 + float64(k)*math.Pi + 0.6
		c.arc(x, y, r*0.56, s, s+1.4, 1, col.a(0.45*a), false)
	}

	// Satelliti: un pallino per elemento (al massimo 8) in orbita.
	const maxSats = 8
	var sats []rgb
	for range min(len(n.folder.Folders), maxSats) {
		sats = append(sats, col)
	}
	for _, s := range n.folder.Servers[:min(len(n.folder.Servers), maxSats-len(sats))] {
		sats = append(sats, stateColor(g.pingOf(s.ID).State))
	}
	orbit := r * 0.76
	for i, sc := range sats {
		ang := spin*0.9 + seed(n.id)*6.28 + float64(i)*2*math.Pi/float64(len(sats))
		sx, sy := x+math.Cos(ang)*orbit, y+math.Sin(ang)*orbit
		c.disc(sx, sy, 2.6, sc.a(a))
		c.glow(sx, sy, 2.6, sc, 0.5*a)
	}

	c.disc(x, y, r*0.4, colBG.a(0.95*a))
	cnt, sub := store.CountContents(n.folder)
	c.text(strconv.Itoa(cnt+sub), x, y, math.Max(10, r*0.34), colText.a(a), 1, true)
	drawHealthRing(c, h, x, y, r, a)

	maxChars := n.labelChars()
	c.text(strings.ToUpper(truncate(n.name, maxChars)), x, y+r+16, 12, col.mix(colWhite, 0.45).a((0.9+0.1*hv)*a), 1, true)
	g.drawHealthLabel(c, h, x, y+r+30, a)
	if n.where != "" {
		c.text(truncate(n.where, maxChars), x, y+r+43, 9, colDim.a(a), 1, false)
	}
}

// ---------------------------------------------------------------- server

// drawPeer: un server è un terminale con un mirino. Compare "stampato" come
// un ologramma dopo che il raggio dal nucleo lo ha raggiunto; poi, se è
// online emette onde sonar, se è offline ogni tanto ha un glitch.
func (g *game) drawPeer(c canvas, n *node) {
	x, y, r := n.x, n.y, n.r*n.scale
	a, hv, fl := n.alpha, n.hover, n.flash
	col := n.col
	res := g.pingOf(n.id)
	ph := seed(n.id)

	// Materializzazione: m va da 0 a 1 dopo che il raggio è arrivato.
	m := clamp((n.intro-beamPart)/(1-beamPart), 0, 1)
	if m <= 0 {
		return
	}

	// Glitch degli offline: per un istante ogni pochi secondi il nodo trema
	// e si sdoppia in rosso.
	glitch := 0.0
	if res.State == ping.StateDown && math.Mod(g.t*0.45+ph*7, 1) < 0.06 {
		glitch = math.Sin(g.t*95) * 3.5
	}
	x += glitch

	// Onda sonar degli online, sfasata per ogni server.
	if res.State == ping.StateUp && m >= 1 {
		q := math.Mod(g.t/2.4+ph, 1)
		c.ring(x, y, r*(1+0.9*q), 1.5*(1-q)+0.3, colUp.a(0.55*(1-q)*a))
	}

	c.glow(x, y, r, col, (0.08+0.45*hv+1.2*fl)*a*m)
	c.disc(x, y, r, colBG.a(0.9*a*m))
	c.disc(x, y, r, col.a((0.05+0.10*hv+0.6*fl)*a*m))
	c.ring(x, y, r, 1.5, col.a((0.65+0.35*hv)*a*m))
	if glitch != 0 {
		c.ring(x+3, y, r, 1.5, colDown.a(0.6*a))
	}

	// Mirino: quattro tacche che ruotano piano quando il mouse è sopra.
	rot := g.t * 1.2 * hv
	for k := 0; k < 4; k++ {
		ang := rot + float64(k)*math.Pi/2
		c.line(x+math.Cos(ang)*(r+4), y+math.Sin(ang)*(r+4), x+math.Cos(ang)*(r+9), y+math.Sin(ang)*(r+9), 1.5, col.a(0.7*a*m))
	}

	// Stato del ping.
	switch res.State {
	case ping.StateUp:
		c.ring(x, y, r+2.5, 1, colUp.a(0.7*a*m))
	case ping.StateDown:
		c.ring(x, y, r+2.5, 1.5, colDown.a((0.5+0.4*math.Abs(math.Sin(g.t*3)))*a*m))
	case ping.StateUnknown:
		for k := 0; k < 12; k++ {
			s := float64(k)*math.Pi/6 + g.t*0.3
			c.arc(x, y, r+2.5, s, s+0.25, 1, colUnk.a(0.6*a*m), false)
		}
	}

	// Scansione: finché si materializza, linee orizzontali e una barra che
	// scende "stampano" il nodo dall'alto in basso.
	if m < 1 {
		bar := y - r + 2*r*m
		for k := 0; k <= 6; k++ {
			ly := y - r + 2*r*float64(k)/6
			if ly > bar {
				break
			}
			hw := math.Sqrt(math.Max(0, r*r-(ly-y)*(ly-y)))
			c.line(x-hw, ly, x+hw, ly, 1, col.a(0.5*(1-m)*a))
		}
		hw := math.Sqrt(math.Max(0, r*r-(bar-y)*(bar-y)))
		c.line(x-hw-4, bar, x+hw+4, bar, 2, col.mix(colWhite, 0.6).a((1-m)*a))
	}

	// Contenuto: protocollo, latenza o "OFF".
	ta := a * m
	c.text(strings.ToUpper(n.server.Protocol), x, y-2, math.Max(9, r*0.3), colText.a(ta), 1, true)
	switch res.State {
	case ping.StateUp:
		c.text(fmt.Sprintf("%.0fms", res.LatencyMs), x, y+r*0.38, math.Max(8, r*0.22), colUp.a(0.9*ta), 1, false)
	case ping.StateDown:
		c.text("OFF", x, y+r*0.38, math.Max(8, r*0.22), colDown.a(0.9*ta), 1, false)
	case ping.StateOff:
		c.disc(x, y+r*0.42, 2, colUnk.a(0.6*ta))
	}

	maxChars := n.labelChars()
	c.text(typed(truncate(n.name, maxChars), int(m*40)), x, y+r+17, 12, colText.a((0.85+0.15*hv)*ta), 1, true)
	c.text(typed(truncate(n.server.Host, maxChars), int(m*40)), x, y+r+31, 10, colDim.a(ta), 1, false)
}

// drawHealthLabel scrive "3 SRV · 1 ON · 2 OFF" centrato, con i numeri colorati.
func (g *game) drawHealthLabel(c canvas, h health, x, y, a float64) {
	type part struct {
		s   string
		col rgb
	}
	parts := []part{{fmt.Sprintf("%d SRV", h.total()), colDim}}
	if h.up > 0 {
		parts = append(parts, part{" · ", colDim}, part{fmt.Sprintf("%d ON", h.up), colUp})
	}
	if h.down > 0 {
		parts = append(parts, part{" · ", colDim}, part{fmt.Sprintf("%d OFF", h.down), colDown})
	}
	w := 0.0
	for _, p := range parts {
		w += c.textWidth(p.s, 10, true)
	}
	px := x - w/2
	for _, p := range parts {
		c.text(p.s, px, y, 10, p.col.a(a), 0, true)
		px += c.textWidth(p.s, 10, true)
	}
}

// drawHealthRing: anello a segmenti attorno alla cartella, con la proporzione
// di server online (verde), offline (rosso) e senza dati (grigio).
func drawHealthRing(c canvas, h health, x, y, r, a float64) {
	rr := r + 6
	total := h.total()
	if total == 0 {
		for k := 0; k < 16; k++ {
			s := float64(k) * math.Pi / 8
			c.arc(x, y, rr, s, s+0.12, 1, colUnk.a(0.45*a), false)
		}
		return
	}
	const gap = 0.06
	start := -math.Pi / 2
	for _, seg := range []struct {
		n   int
		col rgb
	}{{h.up, colUp}, {h.down, colDown}, {h.other, colUnk}} {
		if seg.n == 0 {
			continue
		}
		span := 2 * math.Pi * float64(seg.n) / float64(total)
		end := start + span
		if span > 2*gap {
			c.arc(x, y, rr, start+gap, end-gap, 3, seg.col.a(0.9*a), seg.col != colUnk)
		}
		start = end
	}
}

// drawCallout: un'etichetta di dati "fluttuante" agganciata al nodo sotto il mouse.
func (g *game) drawCallout(c canvas, n *node) {
	if n.alpha < 0.9 {
		return
	}
	cx, _ := g.center()
	dir := 1.0
	if n.x < cx {
		dir = -1
	}
	x0, y0 := n.x+dir*n.r*0.75, n.y-n.r*0.75
	x1, y1 := x0+dir*26, y0-26
	x2 := x1 + dir*150
	k := clamp(g.sinceFocus()*5, 0, 1)
	c.line(x0, y0, x0+(x1-x0)*k, y0+(y1-y0)*k, 1, colHUD.a(0.8))
	if k < 1 {
		return
	}
	c.line(x1, y1, x2, y1, 1, colHUD.a(0.8))
	c.disc(x0, y0, 2.5, colHUD.a(1))
	var lines []string
	if n.kind == kindServer {
		s := n.server
		lines = []string{store.TargetText(s)}
		res := g.pingOf(n.id)
		switch res.State {
		case ping.StateUp:
			lines = append(lines, fmt.Sprintf("LINK OK  %.1f ms", res.LatencyMs))
		case ping.StateDown:
			lines = append(lines, "NESSUNA RISPOSTA")
		default:
			lines = append(lines, "DOPPIO CLICK › CONNETTI")
		}
	} else {
		s, f := store.CountContents(n.folder)
		lines = []string{fmt.Sprintf("%d SERVER  %d CARTELLE", s, f), "CLICK › APRI"}
	}
	align, tx := 0, x1+4
	if dir < 0 {
		align, tx = 2, x1-4
	}
	chars := int((g.sinceFocus() - 0.2) * 70)
	for i, l := range lines {
		c.text(typed(l, chars-i*10), tx, y1-10-float64(len(lines)-1-i)*14, 11, colText.a(0.95), align, i == 0)
	}
}

// ---------------------------------------------------------------- barre

func (g *game) drawTopBar(c canvas) {
	h := g.topH()
	c.fillRect(0, 0, g.W, h, colBG.a(0.85))
	c.line(0, h, g.W, h, 1, colHUD.a(0.35))
	for x := 0.0; x < g.W; x += 40 {
		c.line(x, h, x, h-4, 1, colHUD.a(0.3))
	}
	c.glow(36, h/2, 10, colHUD, 0.5+0.3*math.Sin(g.t*2))
	c.ring(36, h/2, 10, 2, colHUD.a(0.9))
	c.arc(36, h/2, 5, g.t*3, g.t*3+4, 2, colHUD.a(0.9), false)
	c.text("NETRUNNER", 56, h/2-6, 18, colHUD.a(1), 0, true)
	c.text("SERVER MATRIX // DESKTOP HUD", 56, h/2+12, 9, colDim.a(1), 0, false)

	// Stato generale dei ping.
	hl := g.healthOf(g.servers)
	up, down, unk := hl.up, hl.down, hl.other
	// Con la finestra stretta i contatori perdono le etichette, per lasciare
	// spazio ai pulsanti sulla destra.
	compact := g.W < 1280
	x, gap := 290.0, 30.0
	if compact {
		x, gap = 232, 14
	}
	for _, it := range []struct {
		n   int
		lbl string
		col rgb
	}{{up, "ONLINE", colUp}, {down, "OFFLINE", colDown}, {unk, "N/D", colUnk}} {
		c.disc(x, h/2, 4, it.col.a(1))
		s := fmt.Sprintf("%d %s", it.n, it.lbl)
		if compact {
			s = strconv.Itoa(it.n)
		}
		c.text(s, x+10, h/2, 11, colText.a(0.9), 0, true)
		x += c.textWidth(s, 11, true) + 10 + gap
	}

	// Controlli della finestra, orologio e pulsanti.
	now := time.Now()
	right := g.drawWindowControls(c)
	c.text(now.Format("15:04:05"), right, h/2-6, 15, colText.a(1), 2, true)
	c.text(strings.ToUpper(now.Format("Mon 02 Jan 2006")), right, h/2+12, 9, colDim.a(1), 2, false)
	bx := right - 100
	audio := "AUDIO ON"
	if g.sfx.muted || !g.sfx.available() {
		audio = "AUDIO OFF"
	}
	for _, b := range []struct {
		lbl  string
		fn   func()
		icon bool
	}{
		{audio, g.toggleAudio, false},
		{"RETE", func() { g.openNet(nil) }, false},
		{"CHIAVI", func() { g.openWeb("keys") }, false},
		{"IMPOSTAZIONI", func() { g.openWeb("settings") }, false},
		{"WEB", func() { g.openWeb("") }, true},
		{"PING", func() { g.pingNow(nil) }, false},
	} {
		w := c.textWidth(b.lbl, 10, true) + 24
		if b.icon {
			w += 20
		}
		bx -= w + 8
		if b.icon {
			g.launchButton(c, bx, h/2-13, w, 26, b.lbl, b.fn)
		} else {
			g.button(c, bx, h/2-13, w, 26, b.lbl, colHUD, b.fn)
		}
	}
}

// launchButton è un pulsante con l'icona "apri nel browser" a sinistra del testo.
func (g *game) launchButton(c canvas, x, y, w, h float64, label string, action func()) {
	area := rect{x, y, w, h}
	hot := area.contains(g.mouse())
	fill := colHUD.a(0.10)
	if hot {
		fill = colHUD.a(0.26)
	}
	c.frame(x, y, w, h, math.Min(6, h/3), colHUD.a(0.95), fill)
	if hot {
		c.glow(x+w/2, y+h/2, w/2, colHUD, 0.25)
	}
	drawLaunchIcon(c, x+16, y+h/2, colHUD.mix(colWhite, 0.35), hot, g.t)
	tw := c.textWidth(label, 10, true)
	c.text(label, x+28+(w-28-tw)/2, y+h/2, 10, colText.a(0.95), 0, true)
	g.buttons = append(g.buttons, button{area, action})
}

// drawLaunchIcon disegna una finestra del browser da cui esce una freccia;
// con il mouse sopra la freccia "spinge" verso l'esterno.
func drawLaunchIcon(c canvas, cx, cy float64, col rgb, hot bool, t float64) {
	a := col.a(1)
	// Finestra con la barra del titolo, aperta nell'angolo in alto a destra.
	x0, y0, x1, y1 := cx-7, cy-6, cx+5, cy+6
	c.line(x0, y0, cx-1, y0, 1.5, a)
	c.line(x0, y0, x0, y1, 1.5, a)
	c.line(x0, y1, x1, y1, 1.5, a)
	c.line(x1, y1, x1, cy+1, 1.5, a)
	c.line(x0, y0+3, cx-2, y0+3, 1, col.a(0.6))
	// Freccia verso l'alto a destra.
	d := 0.0
	if hot {
		d = 1.5 + 1.5*math.Sin(t*8)
	}
	tx, ty := cx+7+d, cy-8-d
	c.line(cx-2, cy+3, tx, ty, 1.5, a)
	c.line(tx, ty, tx-5, ty, 1.5, a)
	c.line(tx, ty, tx, ty+5, 1.5, a)
}

func (g *game) drawBottomBar(c canvas) {
	h := g.bottomH()
	y0 := g.H - h
	c.fillRect(0, y0, g.W, h, colBG.a(0.85))
	c.line(0, y0, g.W, y0, 1, colHUD.a(0.35))

	// Percorso cliccabile.
	x, y := 16.0, y0+20
	segs := append([]string{"ROOT"}, g.pathNames(g.path)...)
	for i, s := range segs {
		s = strings.ToUpper(truncate(s, 18))
		w := c.textWidth(s, 11, true) + 12
		depth := i
		col := colDim
		if i == len(segs)-1 && g.query == "" {
			col = colHUD
		}
		g.button(c, x, y-10, w, 20, s, col, func() { g.goTo(depth) })
		x += w + 4
		if i < len(segs)-1 {
			c.text("›", x+2, y, 12, colDim.a(1), 0, true)
			x += 14
		}
	}

	// Campo di ricerca: si scrive direttamente, senza dover cliccare.
	sy := y0 + 44
	label := "CERCA ›"
	c.text(label, 16, sy, 11, colHUD.a(0.9), 0, true)
	qx := 16 + c.textWidth(label, 11, true) + 8
	q := g.query
	if q == "" {
		// Il suggerimento sta a destra del cursore, che altrimenti ne coprirebbe l'inizio.
		c.text("digita per cercare in nome, host, utente, tag, note", qx+14, sy, 11, colDim.a(0.7), 0, false)
	} else {
		c.text(q, qx, sy, 12, colText.a(1), 0, true)
		qx += c.textWidth(q, 12, true)
	}
	if math.Mod(g.t*2, 1) < 0.6 {
		c.fillRect(qx+2, sy-6, 7, 12, colHUD.a(0.8))
	}

	hints := "INVIO APRI/CONNETTI   ←→ SCORRI   ESC INDIETRO   ^E MODIFICA   ^C COPIA   F5 PING   ^O WEB   ^M AUDIO   ^Q ESCI"
	c.text(hints, g.W-16, sy, 9, colDim.a(0.9), 2, false)
}

// button disegna un pulsante HUD e lo registra per il click.
func (g *game) button(c canvas, x, y, w, h float64, label string, col rgb, action func()) {
	area := rect{x, y, w, h}
	hot := area.contains(g.mouse())
	fill := col.a(0.06)
	if hot {
		fill = col.a(0.22)
	}
	c.frame(x, y, w, h, math.Min(6, h/3), col.a(0.8), fill)
	tc := colText.a(0.95)
	if !hot {
		tc = col.mix(colText, 0.5).a(0.95)
	}
	c.text(label, x+w/2, y+h/2, 10, tc, 1, true)
	g.buttons = append(g.buttons, button{area, action})
}

func (g *game) drawToasts(c canvas) {
	cx, _ := g.center()
	y := g.H - g.bottomH() - 16
	for i := len(g.toasts) - 1; i >= 0; i-- {
		t := g.toasts[i]
		age := g.t - t.born
		a := clamp(age*6, 0, 1) * clamp((4.5-age)/0.6, 0, 1)
		w := math.Max(c.textWidth(t.text, 13, true), c.textWidth(t.hint, 10, false)) + 40
		h := 30.0
		if t.hint != "" {
			h = 44
		}
		y -= h
		x := cx - w/2
		c.frame(x, y, w, h, 8, t.col.a(0.9*a), colBG.a(0.9*a))
		c.fillRect(x, y+4, 3, h-8, t.col.a(a))
		c.text(t.text, cx, y+15, 13, t.col.mix(colWhite, 0.3).a(a), 1, true)
		if t.hint != "" {
			c.text(t.hint, cx, y+31, 10, colText.a(0.75*a), 1, false)
		}
		y -= 8
	}
}

// ---------------------------------------------------------------- pannello

func (g *game) drawPanel(c canvas) {
	pw := g.panelW()
	x, y := g.W-pw+8, g.topH()+10
	w, h := pw-18, g.H-g.topH()-g.bottomH()-20
	c.frame(x, y, w, h, 16, colHUD.a(0.45), colBG.a(0.78))
	c.brackets(x-3, y-3, w+6, h+6, 14, 2, colHUD.a(0.7))

	n := g.focus()
	tt := g.sinceFocus()
	px := x + 18
	cy := y + 22
	switch {
	case n == nil:
		c.text("■ STATO SISTEMA", px, cy, 10, colDim.a(1), 0, true)
		g.drawSystemPanel(c, px, cy+30, w-36, tt)
	case n.kind == kindFolder:
		c.text("■ ANALISI SETTORE", px, cy, 10, colDim.a(1), 0, true)
		g.drawFolderPanel(c, n, px, cy+30, w-36, tt)
	default:
		c.text("■ ANALISI BERSAGLIO", px, cy, 10, colDim.a(1), 0, true)
		g.drawServerPanel(c, n, px, cy+30, w-36, tt)
	}
	// Riga di scansione che percorre il pannello.
	sy := y + math.Mod(g.t*60, h)
	c.line(x+2, sy, x+w-2, sy, 1, colHUD.a(0.08))
}

// row disegna "ETICHETTA  valore"; cliccandola si copia il valore.
func (g *game) row(c canvas, label, value string, x, y, w, tt float64, i int, col rgb) {
	chars := int((tt - 0.05*float64(i)) * 90)
	if chars <= 0 {
		return
	}
	area := rect{x - 6, y - 10, w + 6, 20}
	if value != "" && area.contains(g.mouse()) {
		c.fillRect(area.x, area.y, area.w, area.h, colHUD.a(0.10))
		c.text("COPIA", x+w-2, y, 9, colHUD.a(0.9), 2, true)
	}
	c.text(label, x, y, 10, colDim.a(1), 0, false)
	v := value
	if v == "" {
		v = "—"
	}
	c.text(typed(truncate(v, int((w-120)/7.4)), chars), x+82, y, 12, col.a(1), 0, false)
	if value != "" {
		g.buttons = append(g.buttons, button{area, func() { g.copyValue(label, value) }})
	}
}

func (g *game) panelTitle(c canvas, title string, col rgb, x, y, w, tt float64) {
	c.text(typed(strings.ToUpper(truncate(title, int(w/11))), int(tt*60)), x, y, 19, col.mix(colWhite, 0.25).a(1), 0, true)
	k := clamp(tt*3, 0, 1)
	c.line(x, y+18, x+w*k, y+18, 1, col.a(0.7))
	c.fillRect(x, y+16, 40*k, 4, col.a(0.9))
}

func (g *game) drawServerPanel(c canvas, n *node, x, y, w, tt float64) {
	s := n.server
	g.panelTitle(c, s.Name, n.col, x, y, w, tt)
	y += 46
	res := g.pingOf(n.id)
	state, scol := "N/D", stateColor(res.State)
	switch res.State {
	case ping.StateUp:
		state = fmt.Sprintf("ONLINE · %.1f ms", res.LatencyMs)
	case ping.StateDown:
		state = "OFFLINE"
	case ping.StateOff:
		state = "PING DISATTIVATO"
	}
	launcher := "predefinito"
	if s.Launcher != "" {
		launcher = s.Launcher
		if l := g.cfg.FindLauncher(s.Launcher); l != nil {
			launcher = l.Name
		}
	}
	var rows [][2]string
	switch s.Protocol {
	case store.ProtoSerial:
		rows = [][2]string{{"PORTA COM", s.Host}, {"BAUD", strconv.Itoa(s.Baud)}}
	case store.ProtoLocal:
		rows = [][2]string{{"DIR LAVORO", store.TargetText(s)}}
	default:
		rows = [][2]string{{"HOST", s.Host}, {"PORTA", strconv.Itoa(s.Port)}, {"UTENTE", s.User}}
		if store.IsWeb(s.Protocol) && s.Path != "" {
			rows = append(rows, [2]string{"PERCORSO", s.Path})
		}
	}
	rows = append(rows, [2]string{"PROTOCOLLO", strings.ToUpper(s.Protocol)})
	if s.Protocol == store.ProtoSSH {
		rows = append(rows, [2]string{"CHIAVE", s.Key})
	}
	rows = append(rows, [2]string{"CLIENT", launcher})
	if n.where != "" {
		rows = append(rows, [2]string{"CARTELLA", n.where})
	}
	for i, r := range rows {
		g.row(c, r[0], r[1], x, y, w, tt, i, colText)
		y += 22
	}
	if tt > 0.05*float64(len(rows)) {
		c.text("STATO", x, y, 10, colDim.a(1), 0, false)
	}
	c.text(typed(state, int((tt-0.4)*90)), x+82, y, 12, scol.a(1), 0, true)
	y += 26

	// Tag come chip colorate.
	if len(s.Tags) > 0 {
		tx := x
		for _, tag := range s.Tags {
			tw := c.textWidth(tag, 10, true) + 16
			if tx+tw > x+w {
				tx = x
				y += 24
			}
			tc := tagColor(tag)
			c.frame(tx, y-9, tw, 18, 5, tc.a(0.9), tc.a(0.15))
			c.text(tag, tx+tw/2, y, 10, tc.mix(colWhite, 0.4).a(1), 1, true)
			tx += tw + 6
		}
		y += 28
	}
	if s.Notes != "" {
		c.text("NOTE", x, y, 10, colDim.a(1), 0, false)
		y += 16
		for i, l := range wrap(s.Notes, int(w/7.2), 4) {
			c.text(typed(l, int((tt-0.5)*120)-i*40), x, y, 11, colText.a(0.85), 0, false)
			y += 15
		}
		y += 8
	}

	// Comandi.
	bw := (w - 8) / 2
	y += 6
	g.button(c, x, y, w, 34, "► CONNETTI", n.col, func() { g.connect(n) })
	y += 42
	g.button(c, x, y, bw, 28, "COPIA COMANDO", colHUD, func() { g.copyCommand(n, false) })
	if s.Protocol == store.ProtoSSH {
		g.button(c, x+bw+8, y, bw, 28, "COPIA SSH", colHUD, func() { g.copyCommand(n, true) })
	}
	y += 36
	g.button(c, x, y, bw, 28, "MODIFICA", colHUD, func() { g.openWeb("edit=" + n.id) })
	if store.IsNetwork(s.Protocol) {
		g.button(c, x+bw+8, y, bw, 28, "PING ORA", colHUD, func() { g.pingNow(n) })
		y += 36
		g.button(c, x, y, w, 28, "STRUMENTI RETE", colHUD, func() { g.openNet(n) })
	}
}

func (g *game) drawFolderPanel(c canvas, n *node, x, y, w, tt float64) {
	g.panelTitle(c, n.name, n.col, x, y, w, tt)
	y += 46
	srv, fold := store.CountContents(n.folder)
	hl := g.folderHealth(n.folder)
	up, down := hl.up, hl.down
	rows := [][2]string{{"SERVER", strconv.Itoa(srv)}, {"CARTELLE", strconv.Itoa(fold)}, {"ONLINE", strconv.Itoa(up)}, {"OFFLINE", strconv.Itoa(down)}}
	if n.where != "" {
		rows = append(rows, [2]string{"PERCORSO", n.where})
	}
	for i, r := range rows {
		col := colText
		if r[0] == "ONLINE" && up > 0 {
			col = colUp
		} else if r[0] == "OFFLINE" && down > 0 {
			col = colDown
		}
		g.row(c, r[0], r[1], x, y, w, tt, i, col)
		y += 22
	}
	// Barra di salute del settore.
	y += 10
	if srv > 0 {
		c.fillRect(x, y, w, 6, colUnk.a(0.3))
		c.fillRect(x, y, w*float64(up)/float64(srv)*clamp(tt*2, 0, 1), 6, colUp.a(0.9))
		c.fillRect(x+w*float64(up)/float64(srv), y, w*float64(down)/float64(srv)*clamp(tt*2, 0, 1), 6, colDown.a(0.9))
		y += 24
	}
	g.button(c, x, y, w, 34, "► APRI SETTORE", n.col, func() { g.openFolder(n) })
}

func (g *game) drawSystemPanel(c canvas, x, y, w, tt float64) {
	g.panelTitle(c, "Matrice server", colHUD, x, y, w, tt)
	y += 46
	hl := g.healthOf(g.servers)
	up, down := hl.up, hl.down
	rows := [][2]string{
		{"SERVER", strconv.Itoa(len(g.servers))}, {"ONLINE", strconv.Itoa(up)}, {"OFFLINE", strconv.Itoa(down)},
		{"PING OGNI", fmt.Sprintf("%d s", g.cfg.Settings.PingIntervalSeconds)},
		{"FILE DATI", g.o.Store.Path()},
	}
	for i, r := range rows {
		g.row(c, r[0], r[1], x, y, w, tt, i, colText)
		y += 22
	}
	y += 14
	help := []string{
		"Click su una cartella per aprirla,",
		"click su un server per selezionarlo,",
		"doppio click per connettersi.",
		"Click sul nucleo o tasto destro",
		"per tornare indietro.",
		"",
		"Modifiche e impostazioni si fanno",
		"nell'interfaccia web (Ctrl+E).",
	}
	for i, l := range help {
		c.text(typed(l, int((tt-0.3)*140)-i*30), x, y, 11, colDim.a(1), 0, false)
		y += 16
	}
	y += 14
	bw := (w - 8) / 2
	g.launchButton(c, x, y, bw, 30, "APRI WEB", func() { g.openWeb("") })
	g.button(c, x+bw+8, y, bw, 30, "PING TUTTI", colHUD, func() { g.pingNow(nil) })
}

// wrap spezza s in righe di al massimo n caratteri (max righe, con puntini).
func wrap(s string, n, maxLines int) []string {
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		cur := ""
		for _, w := range strings.Fields(para) {
			if cur != "" && len([]rune(cur))+1+len([]rune(w)) > n {
				lines = append(lines, cur)
				cur = ""
			}
			if cur != "" {
				cur += " "
			}
			cur += w
		}
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = truncate(lines[maxLines-1]+" …", n)
	}
	for i := range lines {
		lines[i] = truncate(lines[i], n)
	}
	return lines
}
