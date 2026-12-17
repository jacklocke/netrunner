package store

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const fileHeader = "# NetRunner - configurazione server.\n" +
	"# Questo file si può modificare a mano: NetRunner lo rilegge quando cambia.\n" +
	"# Le password non vengono mai salvate qui.\n\n"

// ErrFileInvalid indica che il file su disco è stato modificato e non è leggibile:
// in quel caso l'app non sovrascrive il file finché non viene corretto.
var ErrFileInvalid = errors.New("servers.yaml non è valido")

// Store gestisce il file di configurazione con accesso concorrente sicuro.
type Store struct {
	mu       sync.Mutex
	path     string
	cfg      *Config
	modTime  time.Time
	size     int64
	loadErr  error // errore dell'ultima rilettura dal disco (file non valido)
	version  int64 // incrementato a ogni modifica (salvataggio o rilettura)
	onChange []func()
}

// Open carica il file indicato. Se non esiste lo crea con defaults().
func Open(path string, defaults func() *Config) (*Store, error) {
	s := &Store{path: path}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("impossibile creare la cartella dati: %w", err)
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		cfg := defaults()
		cfg.normalize()
		cfg.ensureIDs()
		if err := writeAtomic(path, cfg); err != nil {
			return nil, err
		}
	}
	if err := s.loadLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

// Path restituisce il percorso del file dati.
func (s *Store) Path() string { return s.path }

// OnChange registra una funzione chiamata dopo ogni modifica della configurazione.
func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChange = append(s.onChange, fn)
}

func (s *Store) notify() {
	s.mu.Lock()
	fns := append([]func(){}, s.onChange...)
	s.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// parse decodifica e normalizza il contenuto YAML.
func parse(data []byte) (*Config, error) {
	cfg := &Config{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, err
		}
	}
	cfg.normalize()
	return cfg, nil
}

// loadLocked legge il file dal disco. Va chiamata con il lock preso (o in Open).
func (s *Store) loadLocked() error {
	st, err := os.Stat(s.path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	cfg, err := parse(data)
	s.modTime, s.size = st.ModTime(), st.Size()
	if err != nil {
		s.loadErr = fmt.Errorf("%w: %v", ErrFileInvalid, err)
		if s.cfg == nil {
			return s.loadErr
		}
		return nil
	}
	s.loadErr = nil
	if cfg.ensureIDs() {
		// Il file modificato a mano aveva id mancanti: li scriviamo subito,
		// così restano stabili tra un caricamento e l'altro.
		if err := writeAtomic(s.path, cfg); err == nil {
			s.statLocked()
		}
	}
	s.cfg = cfg
	s.version++
	return nil
}

func (s *Store) statLocked() {
	if st, err := os.Stat(s.path); err == nil {
		s.modTime, s.size = st.ModTime(), st.Size()
	}
}

// refreshLocked rilegge il file se è cambiato sul disco. Restituisce true se ha riletto.
func (s *Store) refreshLocked() bool {
	st, err := os.Stat(s.path)
	if err != nil {
		return false
	}
	if st.ModTime().Equal(s.modTime) && st.Size() == s.size {
		return false
	}
	_ = s.loadLocked()
	return true
}

// View restituisce la configurazione corrente, il numero di versione e
// l'eventuale errore di lettura del file (non fatale: in quel caso la
// configurazione è l'ultima versione valida).
//
// La configurazione è condivisa e va trattata in sola lettura: lo store non la
// modifica mai sul posto (Update e le riletture la sostituiscono per intero),
// quindi resta coerente anche se nel frattempo arriva una modifica. Per
// cambiarla si usa Update.
func (s *Store) View() (*Config, int64, error) {
	s.mu.Lock()
	changed := s.refreshLocked()
	cfg, ver, lerr := s.cfg, s.version, s.loadErr
	s.mu.Unlock()
	if changed {
		s.notify()
	}
	return cfg, ver, lerr
}

// CheckForChanges rilegge il file se è cambiato sul disco (costa solo uno stat
// quando non è cambiato) e in quel caso avvisa gli abbonati di OnChange.
func (s *Store) CheckForChanges() { _, _, _ = s.View() }

// Version restituisce il numero di versione corrente della configurazione.
func (s *Store) Version() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

// Reload forza la rilettura del file dal disco.
func (s *Store) Reload() error {
	s.mu.Lock()
	err := s.loadLocked()
	if err == nil {
		err = s.loadErr
	}
	s.mu.Unlock()
	s.notify()
	return err
}

// Update applica fn a una copia della configurazione; se fn non restituisce
// errori e la configurazione risulta valida, la salva in modo atomico.
// Se fn non cambia nulla il file non viene riscritto: così servers.yaml.bak
// conserva davvero la versione precedente e nessuno viene avvisato.
func (s *Store) Update(fn func(c *Config) error) error {
	changed, err := s.update(fn)
	if changed {
		s.notify()
	}
	return err
}

// update è la parte di Update che gira con il lock preso: gli abbonati si
// avvisano dopo averlo rilasciato. Restituisce true se ha salvato qualcosa.
func (s *Store) update(fn func(c *Config) error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	if s.loadErr != nil {
		return false, fmt.Errorf("%w; correggi il file o ricaricalo prima di salvare", s.loadErr)
	}
	cfg := clone(s.cfg)
	if err := fn(cfg); err != nil {
		return false, err
	}
	cfg.normalize()
	if err := ValidateConfig(cfg); err != nil {
		return false, err
	}
	data, err := encode(cfg)
	if err != nil {
		return false, fmt.Errorf("serializzazione: %w", err)
	}
	if old, err := encode(s.cfg); err == nil && bytes.Equal(old, data) {
		return false, nil
	}
	if err := writeFile(s.path, data); err != nil {
		return false, err
	}
	s.cfg = cfg
	s.version++
	s.statLocked()
	return true, nil
}

// clone restituisce una copia profonda della configurazione (Update lavora
// sulla copia, così un errore lascia intatta quella in uso).
// Se si aggiunge al modello un campo slice, mappa o puntatore va copiato qui:
// TestCloneIsDeep lo verifica.
func clone(c *Config) *Config {
	out := *c
	out.Settings.DefaultLauncher = make(map[string]string, len(c.Settings.DefaultLauncher))
	for k, v := range c.Settings.DefaultLauncher {
		out.Settings.DefaultLauncher[k] = v
	}
	out.Launchers = make([]Launcher, len(c.Launchers))
	for i, l := range c.Launchers {
		l.Args = append([]string{}, l.Args...)
		out.Launchers[i] = l
	}
	out.Folder = *cloneFolder(&c.Folder)
	return &out
}

func cloneFolder(f *Folder) *Folder {
	out := *f
	out.Folders = make([]*Folder, len(f.Folders))
	for i, sub := range f.Folders {
		out.Folders[i] = cloneFolder(sub)
	}
	out.Servers = make([]*Server, len(f.Servers))
	for i, srv := range f.Servers {
		cp := *srv
		cp.Tags = append([]string{}, srv.Tags...)
		out.Servers[i] = &cp
	}
	return &out
}

func encode(c *Config) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(fileHeader)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeAtomic serializza c e lo scrive su path con writeFile.
func writeAtomic(path string, c *Config) error {
	data, err := encode(c)
	if err != nil {
		return fmt.Errorf("serializzazione: %w", err)
	}
	return writeFile(path, data)
}

// writeFile scrive data su path in modo atomico: file temporaneo nella stessa
// cartella, fsync, copia della versione precedente in path.bak, poi rename
// sopra l'originale.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".servers-*.tmp")
	if err != nil {
		return fmt.Errorf("salvataggio: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op dopo il rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("salvataggio: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("salvataggio: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("salvataggio: %w", err)
	}
	_ = os.Chmod(tmpName, 0o600)

	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
			return fmt.Errorf("copia di sicurezza: %w", err)
		}
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("salvataggio: %w", err)
	}
	return nil
}
