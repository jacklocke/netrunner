package server

import (
	"testing"

	"github.com/jacklocke/netrunner/web"
)

func TestListThemes(t *testing.T) {
	themes := listThemes(web.FS)
	if len(themes) < 4 || themes[0].ID != "neon" {
		t.Fatalf("temi: %+v", themes)
	}
	for _, th := range themes {
		if th.Name == th.ID || th.Description == "" {
			t.Errorf("%s: manca l'intestazione @theme", th.ID)
		}
		for _, k := range []string{"bg", "panel", "text", "accent", "st-up", "st-down"} {
			if th.Swatches[k] == "" {
				t.Errorf("%s: manca --%s", th.ID, k)
			}
		}
	}
}
