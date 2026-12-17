package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// prefs sono le preferenze della finestra desktop che restano tra un avvio e
// l'altro (in ~/.netrunner/desktop.json, accanto a servers.yaml).
type prefs struct {
	Audio bool `json:"audio"` // l'utente ha lasciato l'audio acceso
}

// loadPrefs legge le preferenze; se il file manca o è illeggibile valgono
// quelle predefinite (audio spento).
func loadPrefs(path string) prefs {
	var p prefs
	if path == "" {
		return p
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

// savePrefs scrive le preferenze in modo atomico (file temporaneo e rename).
func savePrefs(path string, p prefs) error {
	if path == "" {
		return nil
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".desktop-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op dopo il rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
