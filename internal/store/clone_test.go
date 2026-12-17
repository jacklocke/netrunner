package store

import (
	"reflect"
	"strings"
	"testing"
)

func cloneSample() *Config {
	return &Config{
		Settings:  Settings{DefaultLauncher: map[string]string{"ssh": "a"}, PingIntervalSeconds: 30},
		Launchers: []Launcher{{ID: "a", Name: "A", Protocol: "ssh", Exe: "ssh", Args: []string{"{target}"}}},
		Folder: Folder{
			Folders: []*Folder{{ID: "f1", Name: "F", Folders: []*Folder{}, Servers: []*Server{
				{ID: "s1", Name: "x", Protocol: "ssh", Host: "h", Port: 22, Tags: []string{"t"}},
			}}},
			Servers: []*Server{},
		},
	}
}

// clone deve copiare tutto: modificare la copia non deve toccare l'originale
// (Update lavora sulla copia e la scarta se c'è un errore).
func TestCloneIsDeep(t *testing.T) {
	orig := cloneSample()
	want := cloneSample()
	cp := clone(orig)
	if !reflect.DeepEqual(cp, orig) {
		t.Fatalf("copia diversa dall'originale:\n%+v\n%+v", cp, orig)
	}
	cp.Settings.DefaultLauncher["ssh"] = "b"
	cp.Launchers[0].Args[0] = "x"
	cp.Launchers[0].Name = "B"
	cp.Folders[0].Name = "G"
	cp.Folders[0].Servers[0].Host = "other"
	cp.Folders[0].Servers[0].Tags[0] = "u"
	cp.Folders[0].Folders = append(cp.Folders[0].Folders, &Folder{ID: "f2"})
	cp.Servers = append(cp.Servers, &Server{ID: "s2"})
	if !reflect.DeepEqual(orig, want) {
		t.Fatalf("l'originale è stato modificato attraverso la copia: %+v", orig)
	}
}

func TestValidateConfigLauncherFields(t *testing.T) {
	c := cloneSample()
	c.Launchers = append(c.Launchers, Launcher{ID: "a", Name: "", Protocol: "ssh", Exe: "ssh"})
	err := ValidateConfig(c)
	ve, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("atteso ValidationError, ottenuto %v", err)
	}
	got := map[string]bool{}
	for _, f := range ve.Fields {
		got[f.Field] = true
	}
	for _, f := range []string{"launchers.1.name", "launchers.1.id"} {
		if !got[f] {
			t.Errorf("manca l'errore sul campo %s: %+v", f, ve.Fields)
		}
	}
}

// Il nome di una cartella modificato a mano deve rispettare le stesse regole
// della creazione dall'interfaccia.
func TestValidateConfigFolderName(t *testing.T) {
	for _, name := range []string{"", "  ", "a\x07b"} {
		c := cloneSample()
		c.Folders[0].Name = name
		if err := ValidateConfig(c); err == nil || !strings.Contains(err.Error(), "nome cartella") {
			t.Errorf("nome %q: atteso errore sul nome cartella, ottenuto %v", name, err)
		}
	}
}
