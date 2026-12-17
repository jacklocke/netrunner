package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleConfig() *Config {
	return &Config{
		Settings:  Settings{DefaultLauncher: map[string]string{"ssh": "term"}, PingIntervalSeconds: 30},
		Launchers: []Launcher{{ID: "term", Name: "Term", Protocol: "ssh", Exe: "ssh", Args: []string{"{target}"}}},
		Folder: Folder{Folders: []*Folder{{ID: "f1", Name: "Uno",
			Servers: []*Server{{ID: "s1", Name: "web", Protocol: "ssh", Host: "10.0.0.1", Port: 22, Tags: []string{"prod"}}}}}},
	}
}

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "servers.yaml")
	st, err := Open(path, sampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	return st, path
}

func TestOpenCreatesFile(t *testing.T) {
	st, path := openTemp(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "name: web") || !strings.Contains(string(data), "tags: [prod]") {
		t.Fatalf("contenuto inatteso:\n%s", data)
	}
	cfg, _, _ := st.View()
	if s, _, _ := cfg.FindServer("s1"); s == nil || s.Host != "10.0.0.1" {
		t.Fatal("server di esempio non caricato")
	}
}

func TestAtomicSaveAndBackup(t *testing.T) {
	st, path := openTemp(t)
	before, _ := os.ReadFile(path)

	err := st.Update(func(c *Config) error {
		_, err := c.AddFolder("", "Nuova")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !strings.Contains(string(after), "name: Nuova") {
		t.Fatal("modifica non salvata")
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatal("manca il file .bak")
	}
	if string(bak) != string(before) {
		t.Fatal(".bak non contiene la versione precedente")
	}
	// Nessun file temporaneo rimasto.
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("file temporaneo rimasto: %s", e.Name())
		}
	}
}

func TestUpdateRejectsInvalidAndKeepsFile(t *testing.T) {
	st, path := openTemp(t)
	before, _ := os.ReadFile(path)
	err := st.Update(func(c *Config) error {
		s, _, _ := c.FindServer("s1")
		s.Host = "-oProxyCommand=calc"
		return nil
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("atteso ValidationError, ottenuto %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("il file è stato modificato nonostante l'errore")
	}
	cfg, _, _ := st.View()
	if s, _, _ := cfg.FindServer("s1"); s.Host != "10.0.0.1" {
		t.Fatal("lo stato in memoria è stato modificato nonostante l'errore")
	}
}

// touchLater scrive data e forza una data di modifica diversa (alcuni
// filesystem hanno una risoluzione grossolana).
func touchLater(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(path, future, future)
}

func TestExternalEditIsReloaded(t *testing.T) {
	st, path := openTemp(t)
	changed := 0
	st.OnChange(func() { changed++ })

	touchLater(t, path, `
settings: {ping_interval_seconds: 10}
launchers: []
servers:
  - name: manuale
    protocol: ssh
    host: example.com
`)
	cfg, _, lerr := st.View()
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "manuale" || cfg.Servers[0].Port != 22 {
		t.Fatalf("modifica esterna non riletta: %+v", cfg.Servers)
	}
	if cfg.Servers[0].ID == "" {
		t.Fatal("id non assegnato al server aggiunto a mano")
	}
	if changed == 0 {
		t.Fatal("OnChange non chiamato")
	}
	// L'id assegnato è stato scritto sul file e resta stabile.
	cfg2, _, _ := st.View()
	if cfg2.Servers[0].ID != cfg.Servers[0].ID {
		t.Fatal("id non stabile tra due letture")
	}
}

func TestInvalidExternalEditBlocksWrites(t *testing.T) {
	st, path := openTemp(t)
	touchLater(t, path, "settings: [this is: not valid")

	cfg, _, lerr := st.View()
	if !errors.Is(lerr, ErrFileInvalid) {
		t.Fatalf("atteso ErrFileInvalid, ottenuto %v", lerr)
	}
	if s, _, _ := cfg.FindServer("s1"); s == nil {
		t.Fatal("dovrebbe restare l'ultima configurazione valida")
	}
	err := st.Update(func(c *Config) error { return nil })
	if !errors.Is(err, ErrFileInvalid) {
		t.Fatalf("il salvataggio deve essere bloccato, ottenuto %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "settings: [this is: not valid" {
		t.Fatal("il file modificato a mano è stato sovrascritto")
	}
}

// Un Update che non cambia nulla non riscrive il file: il .bak deve restare
// la versione precedente vera, non una copia del file attuale.
func TestUpdateWithoutChangesKeepsBackup(t *testing.T) {
	st, path := openTemp(t)
	original, _ := os.ReadFile(path)
	if err := st.Update(func(c *Config) error {
		_, err := c.AddFolder("", "Nuova")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(path)
	ver := st.Version()
	notified := 0
	st.OnChange(func() { notified++ })

	if err := st.Update(func(c *Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(path); string(now) != string(saved) {
		t.Fatal("file riscritto senza modifiche")
	}
	if bak, _ := os.ReadFile(path + ".bak"); string(bak) != string(original) {
		t.Fatal(".bak sovrascritto da un salvataggio senza modifiche")
	}
	if st.Version() != ver || notified != 0 {
		t.Fatalf("versione %d→%d, notifiche %d: non doveva cambiare nulla", ver, st.Version(), notified)
	}
}
