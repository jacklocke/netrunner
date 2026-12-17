package store

import (
	"errors"
	"testing"
)

// testTree:
//
//	root
//	├─ A (a)
//	│  ├─ B (b)
//	│  │  └─ C (c)
//	│  └─ servers: s1, s2
//	└─ D (d)
//	   └─ servers: s3
func testTree() *Config {
	c := &Config{Folder: Folder{Folders: []*Folder{
		{ID: "a", Name: "A",
			Folders: []*Folder{{ID: "b", Name: "B", Folders: []*Folder{{ID: "c", Name: "C"}}}},
			Servers: []*Server{{ID: "s1", Name: "one"}, {ID: "s2", Name: "two"}}},
		{ID: "d", Name: "D", Servers: []*Server{{ID: "s3", Name: "three"}}},
	}}}
	c.normalize()
	return c
}

func serverIDs(f *Folder) []string {
	var ids []string
	for _, s := range f.Servers {
		ids = append(ids, s.ID)
	}
	return ids
}

func folderIDs(f *Folder) []string {
	var ids []string
	for _, x := range f.Folders {
		ids = append(ids, x.ID)
	}
	return ids
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestMoveFolderRejectsCycles(t *testing.T) {
	c := testTree()
	for _, target := range []string{"a", "b", "c"} {
		if err := c.MoveFolder("a", target, -1); !errors.Is(err, ErrCycle) {
			t.Errorf("spostare a dentro %s: atteso ErrCycle, ottenuto %v", target, err)
		}
	}
	// La struttura non deve essere cambiata.
	if !eq(folderIDs(&c.Folder), []string{"a", "d"}) {
		t.Fatalf("albero modificato dopo un rifiuto: %v", folderIDs(&c.Folder))
	}
}

func TestMoveFolder(t *testing.T) {
	c := testTree()
	if err := c.MoveFolder("c", "", 0); err != nil {
		t.Fatal(err)
	}
	if !eq(folderIDs(&c.Folder), []string{"c", "a", "d"}) {
		t.Fatalf("radice = %v", folderIDs(&c.Folder))
	}
	b, _ := c.FindFolder("b")
	if len(b.Folders) != 0 {
		t.Fatal("c non è stata tolta da b")
	}
	// Riordino nella stessa cartella: d in prima posizione.
	if err := c.MoveFolder("d", "", 0); err != nil {
		t.Fatal(err)
	}
	if !eq(folderIDs(&c.Folder), []string{"d", "c", "a"}) {
		t.Fatalf("radice = %v", folderIDs(&c.Folder))
	}
	// Spostamento in una cartella sorella (non è un ciclo).
	if err := c.MoveFolder("a", "d", -1); err != nil {
		t.Fatal(err)
	}
	if _, p := c.FindFolder("a"); p.ID != "d" {
		t.Fatalf("padre di a = %q", p.ID)
	}
	if err := c.MoveFolder("zzz", "", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("atteso ErrNotFound, ottenuto %v", err)
	}
	if err := c.MoveFolder("a", "zzz", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("atteso ErrNotFound, ottenuto %v", err)
	}
}

func TestMoveServer(t *testing.T) {
	c := testTree()
	// Riordino: s2 prima di s1.
	if err := c.MoveServer("s2", "a", 0); err != nil {
		t.Fatal(err)
	}
	a, _ := c.FindFolder("a")
	if !eq(serverIDs(a), []string{"s2", "s1"}) {
		t.Fatalf("a = %v", serverIDs(a))
	}
	// Spostamento in un'altra cartella, in mezzo.
	if err := c.MoveServer("s1", "d", 0); err != nil {
		t.Fatal(err)
	}
	d, _ := c.FindFolder("d")
	if !eq(serverIDs(d), []string{"s1", "s3"}) || !eq(serverIDs(a), []string{"s2"}) {
		t.Fatalf("a = %v, d = %v", serverIDs(a), serverIDs(d))
	}
	// Verso la radice, indice fuori range = in fondo.
	if err := c.MoveServer("s3", "", 99); err != nil {
		t.Fatal(err)
	}
	if !eq(serverIDs(&c.Folder), []string{"s3"}) {
		t.Fatalf("radice = %v", serverIDs(&c.Folder))
	}
}

func TestDuplicateServer(t *testing.T) {
	c := testTree()
	c.Folder.Folders[0].Servers[0].Tags = []string{"x"}
	dup, err := c.DuplicateServer("s1")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := c.FindFolder("a")
	if !eq(serverIDs(a), []string{"s1", dup.ID, "s2"}) {
		t.Fatalf("la copia non è subito sotto l'originale: %v", serverIDs(a))
	}
	if dup.Name != "one (copia)" || dup.ID == "s1" {
		t.Fatalf("copia errata: %+v", dup)
	}
	dup.Tags[0] = "changed"
	if a.Servers[0].Tags[0] != "x" {
		t.Fatal("i tag della copia condividono memoria con l'originale")
	}
}

func TestDeleteFolder(t *testing.T) {
	c := testTree()
	err := c.DeleteFolder("a", false)
	var ne *NotEmptyError
	if !errors.As(err, &ne) || ne.Servers != 2 || ne.Folders != 2 {
		t.Fatalf("atteso NotEmptyError{2,2}, ottenuto %v", err)
	}
	if err := c.DeleteFolder("c", false); err != nil {
		t.Fatalf("cartella vuota: %v", err)
	}
	if err := c.DeleteFolder("a", true); err != nil {
		t.Fatal(err)
	}
	if !eq(folderIDs(&c.Folder), []string{"d"}) {
		t.Fatalf("radice = %v", folderIDs(&c.Folder))
	}
	if c.DeleteFolder("", true) == nil {
		t.Fatal("la radice non deve essere eliminabile")
	}
}

func TestEnsureIDs(t *testing.T) {
	c := &Config{Folder: Folder{
		Folders: []*Folder{{Name: "x"}, {ID: "dup", Name: "y"}},
		Servers: []*Server{{Name: "a"}, {ID: "dup", Name: "b"}},
	}}
	if !c.ensureIDs() {
		t.Fatal("ensureIDs non ha segnalato modifiche")
	}
	seen := map[string]bool{}
	walk(&c.Folder, func(f *Folder) {
		if f != &c.Folder {
			if f.ID == "" || seen[f.ID] {
				t.Errorf("id cartella non valido o duplicato: %q", f.ID)
			}
			seen[f.ID] = true
		}
		for _, s := range f.Servers {
			if s.ID == "" || seen[s.ID] {
				t.Errorf("id server non valido o duplicato: %q", s.ID)
			}
			seen[s.ID] = true
		}
	})
}
