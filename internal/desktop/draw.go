package desktop

import (
	"bytes"
	"hash/fnv"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
)

// rgb è un colore senza alfa: l'opacità si sceglie al momento del disegno.
type rgb struct{ r, g, b float64 }

func hex(v uint32) rgb {
	return rgb{float64(v>>16&0xff) / 255, float64(v>>8&0xff) / 255, float64(v&0xff) / 255}
}

// a restituisce il colore con opacità alpha, premoltiplicato come vuole Ebiten.
func (c rgb) a(alpha float64) color.RGBA {
	alpha = clamp(alpha, 0, 1)
	return color.RGBA{
		R: uint8(clamp(c.r*alpha, 0, 1) * 255),
		G: uint8(clamp(c.g*alpha, 0, 1) * 255),
		B: uint8(clamp(c.b*alpha, 0, 1) * 255),
		A: uint8(alpha * 255),
	}
}

// mix interpola linearmente tra due colori.
func (c rgb) mix(o rgb, t float64) rgb {
	return rgb{c.r + (o.r-c.r)*t, c.g + (o.g-c.g)*t, c.b + (o.b-c.b)*t}
}

// Palette. Verde e rosso sono riservati allo stato dei ping (online/offline):
// le cartelle usano blu, oro, viola e magenta, e i colori dei tag evitano
// quelle tonalità.
var (
	folderPalette = []rgb{hex(0x2E9BFF), hex(0xFFD23F), hex(0xA46BFF), hex(0xFF4FD8)}

	colHUD   = hex(0x4FD8FF) // azzurro "Jarvis"
	colDim   = hex(0x5C7A8F)
	colText  = hex(0xD8F3FF)
	colBG    = hex(0x04070C)
	colUp    = hex(0x2BE07A)
	colDown  = hex(0xFF3B5C)
	colUnk   = hex(0x6B7C8A)
	colWarn  = hex(0xFFB020)
	colWhite = hex(0xFFFFFF)
)

// fonts contiene le facce di testo per dimensione (già moltiplicata per la scala).
type fonts struct {
	regular, bold *text.GoTextFaceSource
	cache         map[[2]float64]*text.GoTextFace
}

func loadFonts() (*fonts, error) {
	r, err := text.NewGoTextFaceSource(bytes.NewReader(gomono.TTF))
	if err != nil {
		return nil, err
	}
	b, err := text.NewGoTextFaceSource(bytes.NewReader(gomonobold.TTF))
	if err != nil {
		return nil, err
	}
	return &fonts{regular: r, bold: b, cache: map[[2]float64]*text.GoTextFace{}}, nil
}

// face restituisce il carattere della dimensione più vicina, a passi di mezzo
// pixel: durante le animazioni la dimensione cambia a ogni fotogramma, e senza
// arrotondare la cache crescerebbe finché la finestra resta aperta.
func (f *fonts) face(size float64, bold bool) *text.GoTextFace {
	size = math.Round(size*2) / 2
	k := [2]float64{size, 0}
	src := f.regular
	if bold {
		k[1], src = 1, f.bold
	}
	if fc, ok := f.cache[k]; ok {
		return fc
	}
	fc := &text.GoTextFace{Source: src, Size: size}
	f.cache[k] = fc
	return fc
}

// canvas disegna in coordinate logiche: moltiplica tutto per la scala del
// monitor, così il risultato è nitido anche sugli schermi HiDPI.
type canvas struct {
	dst *ebiten.Image
	s   float64
	f   *fonts
}

func (c canvas) f32(v float64) float32 { return float32(v * c.s) }

func (c canvas) drawOpts(col color.RGBA, glow bool) *vector.DrawPathOptions {
	op := &vector.DrawPathOptions{AntiAlias: true}
	op.ColorScale.ScaleWithColor(col)
	if glow {
		op.Blend = ebiten.BlendLighter
	}
	return op
}

func (c canvas) disc(x, y, r float64, col color.RGBA) {
	if r <= 0 {
		return
	}
	vector.FillCircle(c.dst, c.f32(x), c.f32(y), c.f32(r), col, true)
}

func (c canvas) ring(x, y, r, w float64, col color.RGBA) {
	if r <= 0 {
		return
	}
	vector.StrokeCircle(c.dst, c.f32(x), c.f32(y), c.f32(r), c.f32(w), col, true)
}

func (c canvas) line(x0, y0, x1, y1, w float64, col color.RGBA) {
	vector.StrokeLine(c.dst, c.f32(x0), c.f32(y0), c.f32(x1), c.f32(y1), c.f32(w), col, true)
}

func (c canvas) fillRect(x, y, w, h float64, col color.RGBA) {
	vector.FillRect(c.dst, c.f32(x), c.f32(y), c.f32(w), c.f32(h), col, false)
}

// arc disegna un arco da a0 ad a1 (radianti, senso orario sullo schermo).
func (c canvas) arc(x, y, r, a0, a1, w float64, col color.RGBA, glow bool) {
	if r <= 0 || a1 <= a0 {
		return
	}
	var p vector.Path
	p.Arc(c.f32(x), c.f32(y), c.f32(r), float32(a0), float32(a1), vector.Clockwise)
	vector.StrokePath(c.dst, &p, &vector.StrokeOptions{Width: c.f32(w), LineCap: vector.LineCapRound}, c.drawOpts(col, glow))
}

// wedge riempie uno spicchio di corona circolare (per il fascio del radar).
func (c canvas) wedge(x, y, r0, r1, a0, a1 float64, col color.RGBA, glow bool) {
	var p vector.Path
	p.Arc(c.f32(x), c.f32(y), c.f32(r1), float32(a0), float32(a1), vector.Clockwise)
	p.Arc(c.f32(x), c.f32(y), c.f32(r0), float32(a1), float32(a0), vector.CounterClockwise)
	p.Close()
	vector.FillPath(c.dst, &p, nil, c.drawOpts(col, glow))
}

// glow simula un alone con dischi concentrici in fusione additiva.
func (c canvas) glow(x, y, r float64, col rgb, intensity float64) {
	if intensity <= 0.01 {
		return
	}
	for i := 4; i >= 1; i-- {
		rr := r * (1 + float64(i)*0.22)
		vector.FillCircle(c.dst, c.f32(x), c.f32(y), c.f32(rr), col.a(intensity*0.07), true)
	}
}

// frame disegna un riquadro HUD con gli angoli smussati.
func (c canvas) frame(x, y, w, h, cut float64, stroke, fill color.RGBA) {
	var p vector.Path
	pts := [][2]float64{{x + cut, y}, {x + w, y}, {x + w, y + h - cut}, {x + w - cut, y + h}, {x, y + h}, {x, y + cut}}
	for i, q := range pts {
		if i == 0 {
			p.MoveTo(c.f32(q[0]), c.f32(q[1]))
		} else {
			p.LineTo(c.f32(q[0]), c.f32(q[1]))
		}
	}
	p.Close()
	if fill.A > 0 {
		vector.FillPath(c.dst, &p, nil, c.drawOpts(fill, false))
	}
	vector.StrokePath(c.dst, &p, &vector.StrokeOptions{Width: c.f32(1)}, c.drawOpts(stroke, false))
}

// brackets disegna i quattro angoli "di mira" attorno a un rettangolo.
func (c canvas) brackets(x, y, w, h, l, width float64, col color.RGBA) {
	for _, q := range [][4]float64{{x, y, 1, 1}, {x + w, y, -1, 1}, {x, y + h, 1, -1}, {x + w, y + h, -1, -1}} {
		c.line(q[0], q[1], q[0]+l*q[2], q[1], width, col)
		c.line(q[0], q[1], q[0], q[1]+l*q[3], width, col)
	}
}

// text scrive s con l'angolo in alto a sinistra (align 0), centrato (1) o
// allineato a destra (2) rispetto a x; y è il centro verticale della riga.
func (c canvas) text(s string, x, y, size float64, col color.RGBA, align int, bold bool) {
	if s == "" {
		return
	}
	op := &text.DrawOptions{}
	op.GeoM.Translate(x*c.s, y*c.s)
	op.ColorScale.ScaleWithColor(col)
	op.PrimaryAlign = text.Align(align)
	op.SecondaryAlign = text.AlignCenter
	text.Draw(c.dst, s, c.f.face(size*c.s, bold), op)
}

// textWidth misura s in unità logiche.
func (c canvas) textWidth(s string, size float64, bold bool) float64 {
	return text.AdvanceAt(s, len(s), c.f.face(size*c.s, bold)) / c.s
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func easeOutCubic(t float64) float64 {
	t = 1 - clamp(t, 0, 1)
	return 1 - t*t*t
}

func easeInCubic(t float64) float64 {
	t = clamp(t, 0, 1)
	return t * t * t
}

// approach avvicina v a target in modo esponenziale (animazioni morbide).
func approach(v, target, speed, dt float64) float64 {
	return v + (target-v)*(1-math.Exp(-speed*dt))
}

// truncate accorcia s a n caratteri con i puntini.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// typed restituisce i primi n caratteri di s (effetto macchina da scrivere).
func typed(s string, n int) string {
	r := []rune(s)
	if n >= len(r) {
		return s
	}
	if n < 0 {
		n = 0
	}
	return string(r[:n])
}

// hash32 è l'hash FNV-1a di s: lo stesso testo dà sempre lo stesso numero.
func hash32(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

// tagColor deriva dal nome del tag un colore stabile. La tonalità salta i
// verdi (85°–165°) e i rossi (330°–25°), riservati allo stato dei ping.
func tagColor(tag string) rgb {
	hue := float64(hash32(tag) % 225) // 60° tra arancio e giallo + 165° tra ciano e magenta
	if hue < 60 {
		hue += 25
	} else {
		hue += 165 - 60
	}
	return hsl(hue, 0.85, 0.62)
}

func hsl(h, s, l float64) rgb {
	c := (1 - math.Abs(2*l-1)) * s
	hp := h / 60
	x := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch {
	case hp < 1:
		r, g = c, x
	case hp < 2:
		r, g = x, c
	case hp < 3:
		g, b = c, x
	case hp < 4:
		g, b = x, c
	case hp < 5:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := l - c/2
	return rgb{r + m, g + m, b + m}
}
