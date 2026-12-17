package desktop

import (
	"path/filepath"
	"testing"
)

func TestPrefsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	if loadPrefs(path).Audio {
		t.Fatal("senza file l'audio deve partire spento")
	}
	if err := savePrefs(path, prefs{Audio: true}); err != nil {
		t.Fatal(err)
	}
	if !loadPrefs(path).Audio {
		t.Fatal("scelta non ricordata")
	}
	if err := savePrefs(path, prefs{Audio: false}); err != nil {
		t.Fatal(err)
	}
	if loadPrefs(path).Audio {
		t.Fatal("spegnimento non ricordato")
	}
}

func TestSoundStartsFromSavedChoice(t *testing.T) {
	for _, tc := range []struct {
		env   string
		saved bool
		muted bool
	}{
		{"", false, true}, // predefinito: spento
		{"", true, false}, // ultima scelta: acceso
		{"1", false, false},
	} {
		t.Setenv("NETRUNNER_AUDIO", tc.env)
		if got := startMuted(tc.saved); got != tc.muted {
			t.Errorf("env=%q salvato=%v: muted=%v, atteso %v", tc.env, tc.saved, got, tc.muted)
		}
	}
}
