package desktop

import (
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/sfnt"
)

// Le dimensioni animate non devono riempire la cache dei caratteri.
func TestFontCacheBounded(t *testing.T) {
	f, err := loadFonts()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10_000 {
		f.face(9+4*float64(i)/10_000, true)
	}
	if n := len(f.cache); n > 9 {
		t.Fatalf("%d caratteri in cache per dimensioni tra 9 e 13", n)
	}
}

// I simboli usati nei testi della finestra devono esistere nei caratteri
// incorporati: quelli mancanti verrebbero disegnati come quadratini vuoti.
func TestGlyphsInFonts(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("sorgenti non trovati", err)
	}
	for name, ttf := range map[string][]byte{"regular": gomono.TTF, "bold": gomonobold.TTF} {
		font, err := sfnt.Parse(ttf)
		if err != nil {
			t.Fatal(err)
		}
		var buf sfnt.Buffer
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fset := token.NewFileSet()
			var sc scanner.Scanner
			sc.Init(fset.AddFile(path, -1, len(src)), src, nil, 0)
			for {
				pos, tok, lit := sc.Scan()
				if tok == token.EOF {
					break
				}
				if tok != token.STRING {
					continue
				}
				s, err := strconv.Unquote(lit)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range s {
					if r < ' ' {
						continue
					}
					if i, err := font.GlyphIndex(&buf, r); err != nil || i == 0 {
						t.Errorf("%s: %q non esiste nel carattere %s", fset.Position(pos), r, name)
					}
				}
			}
		}
	}
}
