package desktop

import (
	"encoding/binary"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"

	"github.com/hajimehoshi/ebiten/v2/audio"
)

const sampleRate = 44100

// sound sintetizza i suoni dell'interfaccia: niente file audio da incorporare.
type sound struct {
	ctx   *audio.Context
	muted bool
	mu    sync.Mutex
	cache map[string][]byte
}

// startMuted decide se l'audio parte spento: NETRUNNER_AUDIO=1 lo accende,
// NETRUNNER_AUDIO=0 lo spegne; senza variabile vale l'ultima scelta salvata
// (al primo avvio: spento).
func startMuted(savedOn bool) bool {
	switch os.Getenv("NETRUNNER_AUDIO") {
	case "1":
		return false
	case "0":
		return true
	}
	return !savedOn
}

// newSound prepara l'audio, acceso o spento come dice startMuted; si cambia
// con Ctrl+M o dal pulsante. NETRUNNER_AUDIO=0 lo esclude del tutto. Su Linux
// il dispositivo audio si apre solo con NETRUNNER_AUDIO=1: senza una scheda
// audio Ebiten fermerebbe la finestra.
func newSound(savedOn bool) *sound {
	env := os.Getenv("NETRUNNER_AUDIO")
	s := &sound{cache: map[string][]byte{}, muted: startMuted(savedOn)}
	if env == "0" || runtime.GOOS == "linux" && env != "1" {
		return s
	}
	s.ctx = audio.NewContext(sampleRate)
	return s
}

func (s *sound) available() bool { return s.ctx != nil }

// play suona il campione indicato, generandolo la prima volta.
func (s *sound) play(key string, vol float64, gen func() []float64) {
	if s.ctx == nil || s.muted {
		return
	}
	s.mu.Lock()
	pcm, ok := s.cache[key]
	if !ok {
		pcm = toPCM(gen())
		s.cache[key] = pcm
	}
	s.mu.Unlock()
	p := s.ctx.NewPlayerFromBytes(pcm)
	p.SetVolume(vol)
	p.Play()
}

// folderIn: una cartella è comparsa (un "whoom" basso).
func (s *sound) folderIn() {
	s.play("folderIn", 0.08, func() []float64 { return tone(150, 260, 0.14, 0.3) })
}

// peerIn: un server si è materializzato (un "tic" alto e breve).
func (s *sound) peerIn() {
	s.play("peerIn", 0.07, func() []float64 { return tone(1300, 1700, 0.05, 0.1) })
}

// blip: click su un server.
func (s *sound) blip() {
	s.play("blip", 0.10, func() []float64 { return tone(900, 1200, 0.07, 0.15) })
}

// tick: spostamento della selezione; la nota cambia un poco con la posizione.
func (s *sound) tick(i int) {
	steps := []float64{660, 740, 830, 880}
	f := steps[i%len(steps)]
	s.play("tick"+strconv.Itoa(i%len(steps)), 0.08, func() []float64 { return tone(f, f*1.05, 0.05, 0.1) })
}

func (s *sound) hover() {
	s.play("hover", 0.05, func() []float64 { return tone(1600, 1900, 0.03, 0) })
}

func (s *sound) open() {
	s.play("open", 0.10, func() []float64 { return tone(180, 880, 0.22, 0.1) })
}

func (s *sound) back() {
	s.play("back", 0.10, func() []float64 { return tone(880, 200, 0.2, 0.1) })
}

func (s *sound) connect() {
	s.play("connect", 0.14, func() []float64 {
		var out []float64
		for _, f := range []float64{523.3, 659.3, 784.0, 1046.5} {
			out = append(out, tone(f, f, 0.07, 0.2)...)
		}
		return out
	})
}

func (s *sound) fail() {
	s.play("fail", 0.12, func() []float64 { return tone(120, 90, 0.3, 0.6) })
}

// tone genera una nota da f0 a f1 Hz lunga dur secondi; harsh aggiunge
// armoniche (più "elettronica").
func tone(f0, f1, dur, harsh float64) []float64 {
	n := int(dur * sampleRate)
	out := make([]float64, n)
	phase := 0.0
	for i := range out {
		t := float64(i) / float64(n)
		f := f0 + (f1-f0)*t
		phase += 2 * math.Pi * f / sampleRate
		v := math.Sin(phase) + harsh*0.35*math.Sin(2*phase) + harsh*0.2*math.Sin(3*phase)
		// Attacco rapido e coda esponenziale, per evitare i "click".
		env := math.Min(1, float64(i)/(0.004*sampleRate)) * math.Exp(-3.2*t)
		out[i] = v * env / (1 + harsh*0.55)
	}
	return out
}

// toPCM converte i campioni in PCM 16 bit stereo little-endian.
func toPCM(samples []float64) []byte {
	b := make([]byte, len(samples)*4)
	for i, v := range samples {
		x := int16(clamp(v, -1, 1) * 32000)
		binary.LittleEndian.PutUint16(b[i*4:], uint16(x))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(x))
	}
	return b
}
