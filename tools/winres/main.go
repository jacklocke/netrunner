// Comando winres: genera l'icona di NetRunner a partire da web/favicon.svg.
//
// Produce, nella radice del progetto:
//
//	assets/netrunner.ico            icona multi-dimensione (16…256 px)
//	assets/netrunner.png            256×256, utile per Linux (.desktop) o altro
//	assets/netrunner.icns           icona macOS per NetRunner.app (16…1024 px)
//	assets/tray.png                 64×64, icona della tray (macOS e Linux)
//	rsrc_windows_<arch>.syso        risorse Windows (RT_ICON + RT_GROUP_ICON)
//
// I file .syso sono oggetti COFF che "go build" collega da solo quando
// compila per Windows (il suffisso _windows_<arch> li esclude dagli altri
// sistemi): così l'icona compare sull'eseguibile senza strumenti esterni.
// Sono versionati nel repository; dopo aver cambiato favicon.svg si
// rigenerano con:
//
//	go generate .        (oppure: go run ./tools/winres)
//
// Il test di questo pacchetto controlla che i file versionati corrispondano
// alla favicon attuale.
//
// Il disegno è letto da favicon.svg con un parser minimo: sono supportati
// solo elementi <rect> con x, y, width, height, fill (#rrggbb) e rx
// facoltativo, che è tutto ciò che la favicon usa.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// Dimensioni incluse nell'icona: quelle che Esplora file usa nelle varie viste.
var iconSizes = []int{16, 24, 32, 48, 64, 128, 256}

// Architetture Windows per cui generare il .syso, con il tipo di
// rilocazione ADDR32NB (indirizzo relativo all'immagine) di ciascuna.
var arches = []struct {
	name    string
	machine uint16
	reloc   uint16
}{
	{"amd64", 0x8664, 0x0003}, // IMAGE_REL_AMD64_ADDR32NB
	{"386", 0x014c, 0x0007},   // IMAGE_REL_I386_DIR32NB
	{"arm64", 0xaa64, 0x0002}, // IMAGE_REL_ARM64_ADDR32NB
}

func main() {
	root := flag.String("root", ".", "radice del progetto")
	flag.Parse()
	log.SetFlags(0)

	svg, err := os.ReadFile(filepath.Join(*root, "web", "favicon.svg"))
	if err != nil {
		log.Fatal(err)
	}
	files, err := generate(svg)
	if err != nil {
		log.Fatal(err)
	}
	for name, data := range files {
		p := filepath.Join(*root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("scritto", name)
	}
}

// generate restituisce i file da scrivere (percorso relativo → contenuto).
// L'output è deterministico: stessi input, stessi byte.
func generate(svg []byte) (map[string][]byte, error) {
	d, err := parseSVG(svg)
	if err != nil {
		return nil, err
	}
	// Ogni dimensione è disegnata una volta sola e riusata dai vari formati.
	cache := map[int][]byte{}
	pngOf := func(s int) ([]byte, error) {
		if b, ok := cache[s]; ok {
			return b, nil
		}
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, d.render(s)); err != nil {
			return nil, err
		}
		cache[s] = buf.Bytes()
		return cache[s], nil
	}
	pngs := make([][]byte, len(iconSizes))
	for i, s := range iconSizes {
		if pngs[i], err = pngOf(s); err != nil {
			return nil, err
		}
	}
	icns, err := buildICNS(pngOf)
	if err != nil {
		return nil, err
	}
	tray, err := pngOf(64)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{
		"assets/netrunner.ico":  buildICO(iconSizes, pngs),
		"assets/netrunner.png":  pngs[len(pngs)-1],
		"assets/netrunner.icns": icns,
		"assets/tray.png":       tray,
	}
	for _, a := range arches {
		out["rsrc_windows_"+a.name+".syso"] = buildSyso(a.machine, a.reloc, iconSizes, pngs)
	}
	return out, nil
}

// --- Disegno ----------------------------------------------------------------

type rect struct {
	x, y, w, h, rx float64
	c              color.NRGBA
}

type drawing struct {
	size  float64 // lato del viewBox (quadrato)
	rects []rect
}

var (
	reViewBox = regexp.MustCompile(`viewBox="0 0 ([\d.]+) ([\d.]+)"`)
	reRect    = regexp.MustCompile(`<rect\s([^>]*?)/?>`)
	reAttr    = regexp.MustCompile(`([\w-]+)="([^"]*)"`)
)

func parseSVG(svg []byte) (*drawing, error) {
	m := reViewBox.FindSubmatch(svg)
	if m == nil || string(m[1]) != string(m[2]) {
		return nil, errors.New("favicon.svg: serve un viewBox quadrato \"0 0 N N\"")
	}
	size, _ := strconv.ParseFloat(string(m[1]), 64)
	d := &drawing{size: size}
	for _, rm := range reRect.FindAllSubmatch(svg, -1) {
		attrs := map[string]string{}
		for _, am := range reAttr.FindAllSubmatch(rm[1], -1) {
			attrs[string(am[1])] = string(am[2])
		}
		var r rect
		for _, f := range []struct {
			k string
			p *float64
		}{{"x", &r.x}, {"y", &r.y}, {"width", &r.w}, {"height", &r.h}, {"rx", &r.rx}} {
			s, ok := attrs[f.k]
			if !ok {
				continue // assente = 0
			}
			v, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return nil, fmt.Errorf("favicon.svg: attributo %s=%q non valido", f.k, s)
			}
			*f.p = v
		}
		c, err := parseHex(attrs["fill"])
		if err != nil {
			return nil, err
		}
		r.c = c
		d.rects = append(d.rects, r)
	}
	if len(d.rects) == 0 {
		return nil, errors.New("favicon.svg: nessun <rect> trovato")
	}
	return d, nil
}

func parseHex(s string) (color.NRGBA, error) {
	if len(s) != 7 || s[0] != '#' {
		return color.NRGBA{}, fmt.Errorf("favicon.svg: colore %q non supportato (serve #rrggbb)", s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("favicon.svg: colore %q non valido", s)
	}
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
}

// inside dice se il punto (px, py), in coordinate del viewBox, è nel rettangolo.
func (r rect) inside(px, py float64) bool {
	if px < r.x || py < r.y || px >= r.x+r.w || py >= r.y+r.h {
		return false
	}
	if r.rx <= 0 {
		return true
	}
	// Angoli arrotondati: fuori dal quarto di cerchio = fuori.
	cx := math.Max(r.x+r.rx, math.Min(px, r.x+r.w-r.rx))
	cy := math.Max(r.y+r.rx, math.Min(py, r.y+r.h-r.rx))
	dx, dy := px-cx, py-cy
	return dx*dx+dy*dy <= r.rx*r.rx
}

// render disegna l'icona a s×s pixel con più campioni per pixel
// (antialiasing), componendo i rettangoli nell'ordine del file. Le
// dimensioni grandi ne usano meno: i dettagli sono già larghi molti pixel.
func (d *drawing) render(s int) *image.NRGBA {
	ss := 8
	switch {
	case s > 256:
		ss = 2
	case s > 64:
		ss = 4
	}
	img := image.NewNRGBA(image.Rect(0, 0, s, s))
	scale := d.size / float64(s)
	for py := 0; py < s; py++ {
		for px := 0; px < s; px++ {
			var r, g, b, a float64 // premoltiplicati, somma sui campioni
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/float64(ss)) * scale
					y := (float64(py) + (float64(sy)+0.5)/float64(ss)) * scale
					var cr, cg, cb, ca float64
					for _, rc := range d.rects {
						if rc.inside(x, y) { // tutti opachi: l'ultimo vince
							cr, cg, cb, ca = float64(rc.c.R), float64(rc.c.G), float64(rc.c.B), 1
						}
					}
					r, g, b, a = r+cr*ca, g+cg*ca, b+cb*ca, a+ca
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Round(r / a)),
				G: uint8(math.Round(g / a)),
				B: uint8(math.Round(b / a)),
				A: uint8(math.Round(a / float64(ss*ss) * 255)),
			})
		}
	}
	return img
}

// --- ICO --------------------------------------------------------------------

// buildICO compone un .ico con le immagini PNG (supportate da Windows Vista
// in poi a ogni dimensione).
func buildICO(sizes []int, pngs [][]byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	w16 := func(v uint16) { _ = binary.Write(&b, le, v) }
	w32 := func(v uint32) { _ = binary.Write(&b, le, v) }
	w16(0)
	w16(1) // tipo: icona
	w16(uint16(len(pngs)))
	off := 6 + 16*len(pngs)
	for i, p := range pngs {
		b.WriteByte(dim8(sizes[i]))
		b.WriteByte(dim8(sizes[i]))
		b.WriteByte(0) // colori in palette
		b.WriteByte(0)
		w16(1)  // piani
		w16(32) // bit per pixel
		w32(uint32(len(p)))
		w32(uint32(off))
		off += len(p)
	}
	for _, p := range pngs {
		b.Write(p)
	}
	return b.Bytes()
}

// dim8: nelle intestazioni ICO 256 si scrive 0.
func dim8(s int) byte {
	if s >= 256 {
		return 0
	}
	return byte(s)
}

// --- ICNS -------------------------------------------------------------------

// Voci dell'.icns, tutte in PNG (supportato da macOS 10.7 in poi).
var icnsTypes = []struct {
	code string
	size int
}{
	{"icp4", 16}, {"icp5", 32}, {"icp6", 64}, {"ic07", 128},
	{"ic08", 256}, {"ic09", 512}, {"ic10", 1024},
}

// buildICNS compone un .icns: "icns" + lunghezza totale, poi per ogni voce
// codice a 4 lettere + lunghezza (intestazione inclusa) + dati. Big-endian.
func buildICNS(pngOf func(int) ([]byte, error)) ([]byte, error) {
	var body bytes.Buffer
	for _, t := range icnsTypes {
		p, err := pngOf(t.size)
		if err != nil {
			return nil, err
		}
		body.WriteString(t.code)
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(p)))
		body.Write(p)
	}
	var b bytes.Buffer
	b.WriteString("icns")
	_ = binary.Write(&b, binary.BigEndian, uint32(8+body.Len()))
	b.Write(body.Bytes())
	return b.Bytes(), nil
}

// --- COFF (.syso) -----------------------------------------------------------

const (
	rtIcon      = 3
	rtGroupIcon = 14
	langNeutral = 0
)

type resource struct {
	typ, id uint16
	data    []byte
}

// buildSyso scrive un oggetto COFF con una sezione .rsrc contenente le
// icone (RT_ICON 1…n) e il gruppo che le elenca (RT_GROUP_ICON 1, che
// Esplora file usa come icona dell'eseguibile).
//
// Nella sezione, i campi OffsetToData delle voci dati contengono l'offset
// rispetto all'inizio della sezione; una rilocazione ADDR32NB sul simbolo
// della sezione fa sì che il linker li trasformi in RVA.
func buildSyso(machine, relocType uint16, sizes []int, pngs [][]byte) []byte {
	var res []resource
	for i, p := range pngs {
		res = append(res, resource{rtIcon, uint16(i + 1), p})
	}
	res = append(res, resource{rtGroupIcon, 1, groupIcon(sizes, pngs)})

	// Tipi in ordine crescente di ID, come vuole il formato.
	types := []uint16{rtIcon, rtGroupIcon}
	byType := map[uint16][]resource{}
	for _, r := range res {
		byType[r.typ] = append(byType[r.typ], r)
	}

	// Disposizione: radice, directory dei nomi (una per tipo), directory
	// delle lingue (una per risorsa), voci dati, dati.
	dirSize := func(n int) int { return 16 + 8*n }
	rootOff := 0
	off := dirSize(len(types))
	nameDirOff := map[uint16]int{}
	for _, t := range types {
		nameDirOff[t] = off
		off += dirSize(len(byType[t]))
	}
	langDirOff := make([]int, 0, len(res))
	ordered := make([]resource, 0, len(res))
	for _, t := range types {
		for _, r := range byType[t] {
			langDirOff = append(langDirOff, off)
			ordered = append(ordered, r)
			off += dirSize(1)
		}
	}
	dataEntryOff := make([]int, len(ordered))
	for i := range ordered {
		dataEntryOff[i] = off
		off += 16
	}
	dataOff := make([]int, len(ordered))
	for i, r := range ordered {
		off = align(off, 8)
		dataOff[i] = off
		off += len(r.data)
	}
	secLen := align(off, 8)

	sec := make([]byte, secLen)
	le := binary.LittleEndian
	putDir := func(at, nIDs int) {
		// Characteristics, TimeDateStamp, Major/MinorVersion a zero.
		le.PutUint16(sec[at+12:], 0)            // voci con nome
		le.PutUint16(sec[at+14:], uint16(nIDs)) // voci con ID
	}
	putEntry := func(at int, id uint32, target int, isDir bool) {
		le.PutUint32(sec[at:], id)
		v := uint32(target)
		if isDir {
			v |= 0x80000000
		}
		le.PutUint32(sec[at+4:], v)
	}

	putDir(rootOff, len(types))
	for i, t := range types {
		putEntry(rootOff+16+8*i, uint32(t), nameDirOff[t], true)
	}
	k := 0
	for _, t := range types {
		putDir(nameDirOff[t], len(byType[t]))
		for i, r := range byType[t] {
			putEntry(nameDirOff[t]+16+8*i, uint32(r.id), langDirOff[k], true)
			k++
		}
	}
	for i, r := range ordered {
		putDir(langDirOff[i], 1)
		putEntry(langDirOff[i]+16, langNeutral, dataEntryOff[i], false)
		le.PutUint32(sec[dataEntryOff[i]:], uint32(dataOff[i])) // + RVA sezione (rilocazione)
		le.PutUint32(sec[dataEntryOff[i]+4:], uint32(len(r.data)))
		copy(sec[dataOff[i]:], r.data)
	}

	const (
		fileHdr = 20
		secHdr  = 40
		relSize = 10
	)
	rawPtr := fileHdr + secHdr
	relPtr := rawPtr + secLen
	symPtr := relPtr + relSize*len(ordered)

	var b bytes.Buffer
	w16 := func(v uint16) { _ = binary.Write(&b, le, v) }
	w32 := func(v uint32) { _ = binary.Write(&b, le, v) }

	// Intestazione del file COFF.
	w16(machine)
	w16(1) // sezioni
	w32(0) // data: zero, per un output riproducibile
	w32(uint32(symPtr))
	w32(1) // simboli
	w16(0) // intestazione opzionale
	w16(0) // caratteristiche

	// Intestazione della sezione .rsrc.
	b.WriteString(".rsrc\x00\x00\x00")
	w32(0) // VirtualSize
	w32(0) // VirtualAddress
	w32(uint32(secLen))
	w32(uint32(rawPtr))
	w32(uint32(relPtr))
	w32(0) // numeri di riga
	w16(uint16(len(ordered)))
	w16(0)
	w32(0x40000040) // IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ

	b.Write(sec)

	// Rilocazioni: una per ogni OffsetToData, sul simbolo 0 (.rsrc).
	for _, at := range dataEntryOff {
		w32(uint32(at))
		w32(0)
		w16(relocType)
	}

	// Tabella dei simboli: il solo simbolo della sezione.
	b.WriteString(".rsrc\x00\x00\x00")
	w32(0)         // valore
	w16(1)         // numero di sezione
	w16(0)         // tipo
	b.WriteByte(3) // IMAGE_SYM_CLASS_STATIC
	b.WriteByte(0) // simboli ausiliari

	// Tabella delle stringhe, vuota (contiene solo la propria lunghezza).
	w32(4)
	return b.Bytes()
}

// groupIcon compone GRPICONDIR: come l'intestazione .ico, ma ogni voce
// indica l'ID della risorsa RT_ICON invece dell'offset nel file.
func groupIcon(sizes []int, pngs [][]byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	w16 := func(v uint16) { _ = binary.Write(&b, le, v) }
	w32 := func(v uint32) { _ = binary.Write(&b, le, v) }
	w16(0)
	w16(1)
	w16(uint16(len(pngs)))
	for i, p := range pngs {
		b.WriteByte(dim8(sizes[i]))
		b.WriteByte(dim8(sizes[i]))
		b.WriteByte(0)
		b.WriteByte(0)
		w16(1)
		w16(32)
		w32(uint32(len(p)))
		w16(uint16(i + 1))
	}
	return b.Bytes()
}

func align(n, a int) int { return (n + a - 1) / a * a }
