package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

const root = "../.."

var (
	genOnce  sync.Once
	genFiles map[string][]byte
	genErr   error
)

// generated genera i file una volta sola per tutti i test.
func generated(t *testing.T) map[string][]byte {
	t.Helper()
	genOnce.Do(func() {
		var svg []byte
		if svg, genErr = os.ReadFile(filepath.Join(root, "web", "favicon.svg")); genErr == nil {
			genFiles, genErr = generate(svg)
		}
	})
	if genErr != nil {
		t.Fatal(genErr)
	}
	return genFiles
}

func TestICNS(t *testing.T) {
	b := generated(t)["assets/netrunner.icns"]
	be := binary.BigEndian
	if string(b[:4]) != "icns" || int(be.Uint32(b[4:])) != len(b) {
		t.Fatal("intestazione ICNS errata")
	}
	off := 8
	for _, want := range icnsTypes {
		code, n := string(b[off:off+4]), int(be.Uint32(b[off+4:]))
		img, err := png.Decode(bytes.NewReader(b[off+8 : off+n]))
		if code != want.code || err != nil || img.Bounds().Dx() != want.size {
			t.Fatalf("voce %s: codice %s, errore %v", want.code, code, err)
		}
		off += n
	}
	if off != len(b) {
		t.Error("byte in eccesso alla fine dell'ICNS")
	}
}

// I file versionati devono corrispondere alla favicon attuale: se fallisce,
// eseguire "go generate ." nella radice del progetto.
func TestCommittedFilesUpToDate(t *testing.T) {
	for name, want := range generated(t) {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Errorf("%s: %v (eseguire \"go generate .\")", name, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s non è aggiornato rispetto a web/favicon.svg: eseguire \"go generate .\"", name)
		}
	}
}

func TestICO(t *testing.T) {
	ico := generated(t)["assets/netrunner.ico"]
	le := binary.LittleEndian
	if le.Uint16(ico[2:]) != 1 || int(le.Uint16(ico[4:])) != len(iconSizes) {
		t.Fatal("intestazione ICO errata")
	}
	for i, s := range iconSizes {
		e := ico[6+16*i:]
		size, off := le.Uint32(e[8:]), le.Uint32(e[12:])
		img, err := png.Decode(bytes.NewReader(ico[off : off+size]))
		if err != nil {
			t.Fatalf("immagine %d: %v", i, err)
		}
		if img.Bounds().Dx() != s || img.Bounds().Dy() != s {
			t.Errorf("immagine %d: %v, attesi %d px", i, img.Bounds(), s)
		}
		if w := int(e[0]); w != s%256 {
			t.Errorf("immagine %d: larghezza in intestazione %d", i, w)
		}
	}
}

// Il .syso deve essere un oggetto COFF valido, con la sezione .rsrc, una
// rilocazione per ogni voce dati e una directory risorse coerente.
func TestSyso(t *testing.T) {
	for _, a := range arches {
		data := generated(t)["rsrc_windows_"+a.name+".syso"]
		f, err := pe.NewFile(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", a.name, err)
		}
		if f.Machine != a.machine || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
			t.Fatalf("%s: intestazione inattesa", a.name)
		}
		s := f.Sections[0]
		n := len(iconSizes) + 1
		if len(s.Relocs) != n {
			t.Fatalf("%s: %d rilocazioni, attese %d", a.name, len(s.Relocs), n)
		}
		sec, err := s.Data()
		if err != nil {
			t.Fatal(err)
		}
		le := binary.LittleEndian
		for _, r := range s.Relocs {
			if r.Type != a.reloc || r.SymbolTableIndex != 0 {
				t.Errorf("%s: rilocazione %+v", a.name, r)
			}
			off, size := le.Uint32(sec[r.VirtualAddress:]), le.Uint32(sec[r.VirtualAddress+4:])
			if int(off+size) > len(sec) {
				t.Errorf("%s: voce dati fuori dalla sezione", a.name)
			}
		}
		// Radice: due tipi, RT_ICON e RT_GROUP_ICON.
		if le.Uint16(sec[14:]) != 2 || le.Uint32(sec[16:]) != rtIcon || le.Uint32(sec[24:]) != rtGroupIcon {
			t.Errorf("%s: directory radice inattesa", a.name)
		}
		if len(f.Symbols) != 1 || f.Symbols[0].Name != ".rsrc" || f.Symbols[0].SectionNumber != 1 {
			t.Errorf("%s: tabella dei simboli inattesa", a.name)
		}
	}
}
