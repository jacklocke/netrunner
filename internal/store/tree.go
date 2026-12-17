package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Errori delle operazioni sull'albero.
var (
	ErrNotFound = errors.New("elemento non trovato")
	ErrCycle    = errors.New("una cartella non può essere spostata dentro se stessa o in una sua sottocartella")
)

// NotEmptyError indica quanti elementi contiene una cartella da eliminare.
type NotEmptyError struct {
	Servers int
	Folders int
}

func (e *NotEmptyError) Error() string {
	return fmt.Sprintf("la cartella contiene %d server e %d sottocartelle", e.Servers, e.Folders)
}

// newID genera un id casuale con prefisso.
func newID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// FindFolder restituisce la cartella con l'id dato e la sua cartella padre.
// L'id vuoto indica la radice (padre nil).
func (c *Config) FindFolder(id string) (folder, parent *Folder) {
	if id == "" {
		return &c.Folder, nil
	}
	walkUntil(&c.Folder, func(f *Folder) bool {
		for _, sub := range f.Folders {
			if sub.ID == id {
				folder, parent = sub, f
				return true
			}
		}
		return false
	})
	return folder, parent
}

// FindServer restituisce il server, la cartella che lo contiene e la sua posizione.
func (c *Config) FindServer(id string) (srv *Server, folder *Folder, index int) {
	walkUntil(&c.Folder, func(f *Folder) bool {
		for i, s := range f.Servers {
			if s.ID == id {
				srv, folder, index = s, f, i
				return true
			}
		}
		return false
	})
	return srv, folder, index
}

// AllServers restituisce tutti i server dell'albero.
func (c *Config) AllServers() []*Server {
	var out []*Server
	walk(&c.Folder, func(f *Folder) { out = append(out, f.Servers...) })
	return out
}

// CountContents conta ricorsivamente server e cartelle contenute in f.
func CountContents(f *Folder) (servers, folders int) {
	walk(f, func(x *Folder) {
		servers += len(x.Servers)
		if x != f {
			folders++
		}
	})
	return
}

// ensureIDs assegna un id a cartelle e server che non lo hanno (o lo hanno
// duplicato, es. dopo una modifica a mano). Restituisce true se ha cambiato qualcosa.
func (c *Config) ensureIDs() bool {
	changed := false
	seen := map[string]bool{"": true}
	walk(&c.Folder, func(f *Folder) {
		if f != &c.Folder {
			if seen[f.ID] {
				f.ID = newID("f")
				changed = true
			}
			seen[f.ID] = true
		}
		for _, s := range f.Servers {
			if seen[s.ID] {
				s.ID = newID("s")
				changed = true
			}
			seen[s.ID] = true
		}
	})
	return changed
}

func clampIndex(i, n int) int {
	if i < 0 || i > n {
		return n
	}
	return i
}

func insertAt[T any](list []T, i int, v T) []T {
	i = clampIndex(i, len(list))
	list = append(list, v)
	copy(list[i+1:], list[i:])
	list[i] = v
	return list
}

func removeAt[T any](list []T, i int) []T {
	return append(list[:i], list[i+1:]...)
}

// detachFolder toglie f dalle sottocartelle di parent.
func detachFolder(parent, f *Folder) {
	for i, x := range parent.Folders {
		if x == f {
			parent.Folders = removeAt(parent.Folders, i)
			return
		}
	}
}

// folderNameError controlla il nome (già senza spazi ai lati) di una cartella.
func folderNameError(name string) error {
	if name == "" || hasControl(name) {
		return FieldErr("name", "nome cartella non valido")
	}
	return nil
}

// AddServer aggiunge un server (già validato) in fondo alla cartella indicata.
func (c *Config) AddServer(folderID string, s *Server) error {
	f, _ := c.FindFolder(folderID)
	if f == nil {
		return ErrNotFound
	}
	s.ID = newID("s")
	f.Servers = append(f.Servers, s)
	return nil
}

// ReplaceServer sostituisce i dati del server mantenendone id e posizione.
func (c *Config) ReplaceServer(id string, s *Server) error {
	_, f, i := c.FindServer(id)
	if f == nil {
		return ErrNotFound
	}
	s.ID = id
	f.Servers[i] = s
	return nil
}

// DeleteServer elimina un server.
func (c *Config) DeleteServer(id string) error {
	_, f, i := c.FindServer(id)
	if f == nil {
		return ErrNotFound
	}
	f.Servers = removeAt(f.Servers, i)
	return nil
}

// DuplicateServer crea "<nome> (copia)" subito sotto l'originale.
func (c *Config) DuplicateServer(id string) (*Server, error) {
	s, f, i := c.FindServer(id)
	if s == nil {
		return nil, ErrNotFound
	}
	cp := *s
	cp.Tags = append([]string{}, s.Tags...)
	cp.ID = newID("s")
	cp.Name = s.Name + " (copia)"
	f.Servers = insertAt(f.Servers, i+1, &cp)
	return &cp, nil
}

// MoveServer sposta un server nella cartella indicata, alla posizione index
// (calcolata sulla lista di destinazione dopo aver tolto il server; -1 = in fondo).
func (c *Config) MoveServer(id, folderID string, index int) error {
	s, from, i := c.FindServer(id)
	if s == nil {
		return ErrNotFound
	}
	to, _ := c.FindFolder(folderID)
	if to == nil {
		return ErrNotFound
	}
	from.Servers = removeAt(from.Servers, i)
	to.Servers = insertAt(to.Servers, index, s)
	return nil
}

// AddFolder crea una cartella in fondo al padre indicato.
func (c *Config) AddFolder(parentID, name string) (*Folder, error) {
	name = strings.TrimSpace(name)
	if err := folderNameError(name); err != nil {
		return nil, err
	}
	p, _ := c.FindFolder(parentID)
	if p == nil {
		return nil, ErrNotFound
	}
	f := &Folder{ID: newID("f"), Name: name, Folders: []*Folder{}, Servers: []*Server{}}
	p.Folders = append(p.Folders, f)
	return f, nil
}

// RenameFolder rinomina una cartella.
func (c *Config) RenameFolder(id, name string) error {
	name = strings.TrimSpace(name)
	if err := folderNameError(name); err != nil {
		return err
	}
	if id == "" {
		return ErrNotFound
	}
	f, _ := c.FindFolder(id)
	if f == nil {
		return ErrNotFound
	}
	f.Name = name
	return nil
}

// DeleteFolder elimina una cartella. Se non è vuota serve force, altrimenti
// restituisce *NotEmptyError con il conteggio del contenuto.
func (c *Config) DeleteFolder(id string, force bool) error {
	if id == "" {
		return ErrNotFound
	}
	f, p := c.FindFolder(id)
	if f == nil {
		return ErrNotFound
	}
	if srv, sub := CountContents(f); (srv > 0 || sub > 0) && !force {
		return &NotEmptyError{Servers: srv, Folders: sub}
	}
	detachFolder(p, f)
	return nil
}

// isInside riporta se target è f oppure una sua discendente.
func isInside(f *Folder, targetID string) bool {
	return walkUntil(f, func(x *Folder) bool { return x.ID == targetID })
}

// MoveFolder sposta una cartella dentro parentID alla posizione index
// (calcolata dopo averla tolta; -1 = in fondo). Rifiuta i cicli.
func (c *Config) MoveFolder(id, parentID string, index int) error {
	if id == "" {
		return ErrNotFound
	}
	f, from := c.FindFolder(id)
	if f == nil {
		return ErrNotFound
	}
	if parentID != "" && isInside(f, parentID) {
		return ErrCycle
	}
	to, _ := c.FindFolder(parentID)
	if to == nil {
		return ErrNotFound
	}
	detachFolder(from, f)
	to.Folders = insertAt(to.Folders, index, f)
	return nil
}
