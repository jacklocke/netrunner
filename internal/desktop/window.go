package desktop

import (
	"math"
	"runtime"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// La finestra non ha bordi né barra del titolo di sistema: la barra superiore
// dell'HUD fa da maniglia (trascinarla sposta la finestra, il doppio click la
// ingrandisce), in alto a destra ci sono riduci/ingrandisci/esci e nell'angolo
// in basso a destra una maniglia per ridimensionarla. L'uscita, anche da
// tastiera o dal sistema (Cmd+Q, Alt+F4), chiede sempre conferma.
//
// Su macOS "ingrandisci" (pulsante, doppio click sulla barra o ⌃⌘F) usa il
// tutto schermo di sistema: uno Space dedicato, con barra dei menu e Dock
// nascosti. Sugli altri sistemi la finestra si ingrandisce fino allo schermo.

const gripSize = 18 // lato della maniglia di ridimensionamento

// nativeFullscreen: su macOS "ingrandisci" è il tutto schermo di sistema.
var nativeFullscreen = runtime.GOOS == "darwin"

// expanded riporta se la finestra occupa tutto lo schermo (ingrandita o a
// tutto schermo): niente trascinamento né maniglia di ridimensionamento.
func expanded() bool { return ebiten.IsFullscreen() || ebiten.IsWindowMaximized() }

// winState tiene trascinamento, ridimensionamento e conferma d'uscita.
type winState struct {
	dragging, resizing bool
	grabX, grabY       float64 // punto afferrato, relativo alla finestra
	startW, startH     int     // dimensioni all'inizio del ridimensionamento
	lastBarClick       float64

	confirm  bool    // dialogo "Uscire?" aperto
	confirmT float64 // quando si è aperto
	quitting bool    // uscita confermata: animazione di chiusura in corso
	quitT    float64
}

func setupWindow() {
	ebiten.SetWindowDecorated(false)
	// La chiusura dal sistema arriva come richiesta: la gestiamo noi, con la conferma.
	ebiten.SetWindowClosingHandled(true)
}

func (g *game) askQuit() {
	if g.win.confirm || g.win.quitting {
		return
	}
	g.win.confirm, g.win.confirmT = true, g.t
	g.sfx.back()
}

func (g *game) confirmQuit() {
	g.win.confirm = false
	g.win.quitting, g.win.quitT = true, g.t
	g.pulse = 1
	g.sfx.back()
}

// updateWindow gestisce conferma, trascinamento e ridimensionamento.
// Restituisce true se l'input di questo frame è già stato consumato.
func (g *game) updateWindow() bool {
	if ebiten.IsWindowBeingClosed() {
		g.askQuit()
	}
	if g.win.quitting {
		return true
	}
	if g.win.confirm {
		switch {
		case inpututil.IsKeyJustPressed(ebiten.KeyEnter), inpututil.IsKeyJustPressed(ebiten.KeyKPEnter), inpututil.IsKeyJustPressed(ebiten.KeyY), inpututil.IsKeyJustPressed(ebiten.KeyS):
			g.confirmQuit()
		case inpututil.IsKeyJustPressed(ebiten.KeyEscape), inpututil.IsKeyJustPressed(ebiten.KeyN):
			g.win.confirm = false
		case inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft):
			mx, my := g.mouse()
			g.clickButton(mx, my) // con il dialogo aperto ci sono solo i suoi pulsanti
		}
		ebiten.SetCursorShape(ebiten.CursorShapeDefault)
		return true
	}

	mx, my := g.mouse()
	switch {
	case g.win.dragging:
		if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
			g.win.dragging = false
			break
		}
		// Il punto afferrato resta sotto il cursore.
		wx, wy := ebiten.WindowPosition()
		dx, dy := mx-g.win.grabX, my-g.win.grabY
		if dx != 0 || dy != 0 {
			ebiten.SetWindowPosition(wx+int(math.Round(dx)), wy+int(math.Round(dy)))
		}
		return true
	case g.win.resizing:
		if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
			g.win.resizing = false
			break
		}
		minW, minH, _, _ := ebiten.WindowSizeLimits()
		w := max(minW, g.win.startW+int(math.Round(mx-g.win.grabX)))
		h := max(minH, g.win.startH+int(math.Round(my-g.win.grabY)))
		if cw, ch := ebiten.WindowSize(); cw != w || ch != h {
			ebiten.SetWindowSize(w, h)
		}
		ebiten.SetCursorShape(ebiten.CursorShapeNWSEResize)
		return true
	}

	if g.onGrip(mx, my) {
		ebiten.SetCursorShape(ebiten.CursorShapeNWSEResize)
	} else {
		ebiten.SetCursorShape(ebiten.CursorShapeDefault)
	}
	return false
}

func (g *game) onGrip(mx, my float64) bool {
	return !expanded() && mx >= g.W-gripSize && my >= g.H-gripSize
}

// windowClick gestisce un click su barra superiore o maniglia; true se consumato.
func (g *game) windowClick(mx, my float64) bool {
	if g.onGrip(mx, my) {
		g.win.resizing = true
		g.win.grabX, g.win.grabY = mx, my
		g.win.startW, g.win.startH = ebiten.WindowSize()
		return true
	}
	if my > g.topH() {
		return false
	}
	if g.t-g.win.lastBarClick < 0.4 {
		g.win.lastBarClick = 0
		g.toggleMaximize()
		return true
	}
	g.win.lastBarClick = g.t
	if !expanded() {
		g.win.dragging = true
		g.win.grabX, g.win.grabY = mx, my
	}
	return true
}

func (g *game) toggleMaximize() {
	g.win.dragging, g.win.resizing = false, false
	if nativeFullscreen {
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
		return
	}
	if ebiten.IsWindowMaximized() {
		ebiten.RestoreWindow()
	} else {
		ebiten.MaximizeWindow()
	}
}

// ---------------------------------------------------------------- disegno

// drawWindowControls disegna riduci/ingrandisci/esci a partire dal bordo
// destro e restituisce la x a cui si fermano.
func (g *game) drawWindowControls(c canvas) float64 {
	const w, h, gap = 34.0, 26.0, 6.0
	y := g.topH()/2 - h/2
	x := g.W - 12 - w
	cx, cy := x+w/2, y+h/2

	g.button(c, x, y, w, h, "", colDown, g.askQuit)
	c.line(cx-5, cy-5, cx+5, cy+5, 2, colDown.mix(colWhite, 0.3).a(1))
	c.line(cx-5, cy+5, cx+5, cy-5, 2, colDown.mix(colWhite, 0.3).a(1))

	x -= w + gap
	cx = x + w/2
	g.button(c, x, y, w, h, "", colHUD, g.toggleMaximize)
	if expanded() {
		c.frame(cx-3, cy-7, 9, 9, 0, colText.a(0.9), colBG.a(0))
		c.frame(cx-6, cy-3, 9, 9, 0, colText.a(0.9), colBG.a(1))
	} else {
		c.frame(cx-6, cy-6, 12, 12, 3, colText.a(0.9), colBG.a(0))
	}

	x -= w + gap
	cx = x + w/2
	g.button(c, x, y, w, h, "", colHUD, ebiten.MinimizeWindow)
	c.line(cx-6, cy+4, cx+6, cy+4, 2, colText.a(0.9))

	return x - 14
}

// drawGrip disegna la maniglia di ridimensionamento nell'angolo in basso a destra.
func (g *game) drawGrip(c canvas) {
	if expanded() {
		return
	}
	mx, my := g.mouse()
	a := 0.35
	if g.onGrip(mx, my) || g.win.resizing {
		a = 0.9
	}
	for i := 1.0; i <= 3; i++ {
		d := i * 5
		c.line(g.W-3-d, g.H-3, g.W-3, g.H-3-d, 1, colHUD.a(a))
	}
}

// drawFrameBorder: senza la cornice di sistema, un filo sottile delimita la finestra.
func (g *game) drawFrameBorder(c canvas) {
	c.frame(0.5, 0.5, g.W-1, g.H-1, 0, colHUD.a(0.35), colBG.a(0))
}

// drawConfirm disegna il dialogo di conferma d'uscita (sopra a tutto).
func (g *game) drawConfirm(c canvas) {
	if !g.win.confirm {
		return
	}
	g.buttons = g.buttons[:0] // solo i pulsanti del dialogo sono attivi
	k := easeOutCubic((g.t - g.win.confirmT) / 0.25)
	c.fillRect(0, 0, g.W, g.H, colBG.a(0.72*k))

	w, h := 460.0, 190.0
	x, y := g.W/2-w/2, g.H/2-h/2+(1-k)*20
	c.frame(x, y, w, h, 18, colDown.a(0.9*k), colBG.a(0.96*k))
	c.brackets(x-4, y-4, w+8, h+8, 16, 2, colDown.a(k))

	// Icona d'allarme: anelli che ruotano attorno a un punto esclamativo.
	ix, iy := x+52, y+62
	c.glow(ix, iy, 22, colDown, 0.5+0.3*math.Sin(g.t*5))
	c.ring(ix, iy, 22, 2, colDown.a(k))
	for i := 0; i < 3; i++ {
		s := g.t*2 + float64(i)*2*math.Pi/3
		c.arc(ix, iy, 30, s, s+1.2, 2, colDown.a(0.8*k), true)
	}
	c.text("!", ix, iy, 24, colDown.mix(colWhite, 0.4).a(k), 1, true)

	tt := g.t - g.win.confirmT
	tx := x + 100
	c.text(typed("TERMINARE NETRUNNER?", int(tt*50)), tx, y+48, 18, colText.a(k), 0, true)
	c.text(typed("Si chiudono la finestra e l'interfaccia web.", int((tt-0.3)*90)), tx, y+76, 11, colDim.mix(colText, 0.4).a(k), 0, false)
	c.text(typed("Le connessioni già aperte restano attive.", int((tt-0.6)*90)), tx, y+93, 11, colDim.mix(colText, 0.4).a(k), 0, false)

	bw, bh := 170.0, 34.0
	by := y + h - bh - 22
	g.button(c, x+w/2-bw-8, by, bw, bh, "ESCI  [INVIO]", colDown, g.confirmQuit)
	g.button(c, x+w/2+8, by, bw, bh, "ANNULLA  [ESC]", colHUD, func() { g.win.confirm = false })
}

// drawShutdown: dissolvenza finale dopo la conferma.
func (g *game) drawShutdown(c canvas) {
	if !g.win.quitting {
		return
	}
	p := clamp((g.t-g.win.quitT)/quitDuration, 0, 1)
	c.fillRect(0, 0, g.W, g.H, colBG.a(easeInCubic(p)*0.6+p*0.4))
	cx, cy := g.W/2, g.H/2
	c.line(cx-g.W/2*(1-p), cy, cx+g.W/2*(1-p), cy, 2, colHUD.a(1-p))
	c.text("SESSIONE TERMINATA", cx, cy-22, 14, colHUD.a(1-p*0.5), 1, true)
}

const quitDuration = 0.5
