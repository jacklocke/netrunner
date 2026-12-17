package launcher

import (
	"path/filepath"
	"testing"

	"github.com/jacklocke/netrunner/internal/store"
)

// I launcher predefiniti e la configurazione d'esempio devono essere validi
// su ogni sistema: altrimenti il primo avvio produrrebbe un file non salvabile.
func TestDefaultsAreValid(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		// Stesso percorso del primo avvio: store.Open scrive l'esempio
		// (riempiendo i default, es. le porte) e lo rilegge.
		st, err := store.Open(filepath.Join(t.TempDir(), "servers.yaml"), func() *store.Config { return ExampleConfig(goos) })
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		cfg, _, _ := st.View()
		if err := store.ValidateConfig(cfg); err != nil {
			t.Errorf("%s: configurazione d'esempio non valida: %v", goos, err)
		}
		sel := defaultSelection(goos)
		for _, p := range store.Protocols {
			if sel[p] == "" && !(p == store.ProtoSerial && goos == "darwin") {
				t.Errorf("%s: manca il predefinito per %s: %v", goos, p, sel)
			}
		}
		for i := range cfg.Launchers {
			l := &cfg.Launchers[i]
			if err := CheckTemplate(l); err != nil {
				t.Errorf("%s: %v", goos, err)
			}
			if l.OS != goos {
				t.Errorf("%s: il launcher %s dichiara os=%q", goos, l.ID, l.OS)
			}
		}
		for proto, id := range defaultSelection(goos) {
			l := cfg.FindLauncher(id)
			if l == nil || l.Protocol != proto {
				t.Errorf("%s: predefinito %s=%s inesistente o di altro protocollo", goos, proto, id)
			}
		}
		// Ogni launcher si espande senza argomenti vuoti su un server tipico.
		for i := range cfg.Launchers {
			l := &cfg.Launchers[i]
			s := &store.Server{Protocol: l.Protocol, Host: "h.lan", Port: store.DefaultPort(l.Protocol)}
			if l.Protocol == store.ProtoLocal {
				s.Host = "~"
			}
			if l.Protocol == store.ProtoSerial {
				s.Host, s.Baud = "COM3", 9600
				if goos != "windows" {
					s.Host = "/dev/ttyUSB0"
				}
			}
			c, err := Build(l, s, Context{GOOS: goos})
			if err != nil {
				t.Errorf("%s/%s: %v", goos, l.ID, err)
				continue
			}
			for _, a := range c.Args {
				if a == "" {
					t.Errorf("%s/%s: argomento vuoto", goos, l.ID)
				}
			}
		}
	}
}
