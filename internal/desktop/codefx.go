package desktop

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/jacklocke/netrunner/internal/store"
)

// codeLine è una riga di "codice" che fluttua sullo sfondo, alla Jarvis:
// compare scrivendosi carattere per carattere, deriva lentamente e svanisce.
type codeLine struct {
	text   string
	x, y   float64
	vx, vy float64
	z      float64 // profondità 0..1: più vicina = più grande, chiara e veloce
	born   float64
	life   float64
	speed  float64 // caratteri al secondo
	col    rgb
	bright float64 // opacità massima
}

// codeField gestisce le righe fluttuanti.
type codeField struct {
	lines []*codeLine
	next  float64 // tempo della prossima riga spontanea
}

const maxCodeLines = 70

func (f *codeField) add(l *codeLine) {
	if len(f.lines) >= maxCodeLines {
		f.lines = f.lines[1:]
	}
	f.lines = append(f.lines, l)
}

// update fa avanzare le righe e ne genera di nuove sparse per la finestra.
func (f *codeField) update(t, dt, w, h float64, servers []*store.Server) {
	kept := f.lines[:0]
	for _, l := range f.lines {
		if t-l.born < l.life {
			l.x += l.vx * dt
			l.y += l.vy * dt
			kept = append(kept, l)
		}
	}
	f.lines = kept
	if t >= f.next {
		f.next = t + 0.18 + rand.Float64()*0.25
		z := rand.Float64()
		f.add(&codeLine{
			text:   ambientLine(servers),
			x:      rand.Float64() * w * 0.95,
			y:      60 + rand.Float64()*(h-120),
			vx:     (rand.Float64() - 0.5) * 6,
			vy:     -(4 + z*10),
			z:      z,
			born:   t,
			life:   5 + rand.Float64()*5,
			speed:  30 + rand.Float64()*50,
			col:    colHUD,
			bright: 0.10 + z*0.16,
		})
	}
}

// burst scrive un blocco di righe che parte da (x, y): ad esempio l'elenco
// di una cartella appena aperta.
func (f *codeField) burst(t, x, y float64, lines []string, col rgb) {
	for i, s := range lines {
		f.add(&codeLine{
			text: s, x: x, y: y + float64(i)*15,
			vx: 2, vy: -6, z: 0.9,
			born: t + float64(i)*0.06, life: 3.2 + float64(i)*0.06,
			speed: 140, col: col, bright: 0.55,
		})
	}
}

// draw disegna le righe; mx, my spostano leggermente i piani (parallasse).
func (f *codeField) draw(c canvas, t, mx, my float64) {
	for _, l := range f.lines {
		age := t - l.born
		if age < 0 {
			continue
		}
		n := int(age * l.speed)
		alpha := l.bright
		if rem := l.life - age; rem < 1.2 {
			alpha *= rem / 1.2
		}
		size := 9 + l.z*4
		px := l.x + mx*(l.z-0.5)*18
		py := l.y + my*(l.z-0.5)*18
		s := typed(l.text, n)
		c.text(s, px, py, size, l.col.a(alpha), 0, false)
		// Cursore lampeggiante finché la riga si sta ancora scrivendo.
		if n < len([]rune(l.text)) && math.Mod(t*6, 1) < 0.6 {
			cx := px + c.textWidth(s, size, false)
			c.fillRect(cx+1, py-size*0.45, size*0.55, size*0.9, l.col.a(alpha*1.6))
		}
	}
}

var snippets = []string{
	"func (n *Node) Handshake(ctx context.Context) error {",
	"if err := tunnel.Open(host, port); err != nil {",
	"for _, s := range matrix.Servers() {",
	"sig := ed25519.Sign(key, nonce)",
	"select { case <-uplink: sync(); case <-ctx.Done(): return }",
	"conn.SetDeadline(time.Now().Add(2 * time.Second))",
	"defer session.Close()",
	"kex: curve25519-sha256 cipher: chacha20-poly1305",
	"route -> 0.0.0.0/0 via gw metric 100",
	"auth.publickey OK",
	"TLS 1.3 handshake complete",
	"heap: 4.2MB  goroutines: 37  gc: 0.4ms",
	"watchdog: all systems nominal",
	"scan: matrix integrity 100%",
	"SYN -> SYN/ACK -> ACK",
	"return &Session{id: uuid.New(), alive: true}",
}

// ambientLine genera una riga di sfondo, spesso con i dati veri dei server.
func ambientLine(servers []*store.Server) string {
	if len(servers) > 0 && rand.IntN(3) > 0 {
		s := servers[rand.IntN(len(servers))]
		switch rand.IntN(6) {
		case 0:
			switch {
			case s.Protocol == store.ProtoRDP:
				return fmt.Sprintf("mstsc /v:%s:%d", s.Host, s.Port)
			case s.Protocol != store.ProtoSSH:
				return "open " + s.Protocol + " " + store.TargetText(s)
			}
			if s.User != "" {
				return fmt.Sprintf("ssh -p %d %s@%s", s.Port, s.User, s.Host)
			}
			return fmt.Sprintf("ssh -p %d %s", s.Port, s.Host)
		case 1:
			return fmt.Sprintf("PING %s (%s): icmp_seq=%d ttl=64", s.Name, s.Host, rand.IntN(900))
		case 2:
			return fmt.Sprintf("resolve %s ... ok", s.Host)
		case 3:
			if len(s.Tags) > 0 {
				return fmt.Sprintf("node[%s] tags=%s", s.Name, strings.Join(s.Tags, ","))
			}
			return fmt.Sprintf("node[%s] proto=%s port=%d", s.Name, s.Protocol, s.Port)
		case 4:
			return fmt.Sprintf("TRACE hop %d -> %s %.1fms", 1+rand.IntN(12), s.Host, rand.Float64()*40)
		default:
			return fmt.Sprintf("session.open(%q)", s.Name)
		}
	}
	if rand.IntN(3) == 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "0x%04X ", rand.IntN(0xFFFF))
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&b, " %02X", rand.IntN(256))
		}
		return b.String()
	}
	return snippets[rand.IntN(len(snippets))]
}
