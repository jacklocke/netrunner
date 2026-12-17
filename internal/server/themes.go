package server

import (
	"cmp"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
)

// themeInfo descrive un tema in web/themes/<id>.css.
type themeInfo struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Swatches    map[string]string `json:"swatches"`
}

var (
	themeHeader = regexp.MustCompile(`/\*\s*@theme\s+([^|*]+?)\s*(?:\|\s*([^*]*?))?\s*\*/`)
	themeVar    = regexp.MustCompile(`--(bg|panel|text|accent|accent-2|st-up|st-down):\s*([^;]+);`)
	themeID     = regexp.MustCompile(`^[a-z0-9-]+$`)
)

// themeOrder mette prima i temi proposti, poi gli altri in ordine alfabetico.
var themeOrder = map[string]int{"neon": 0, "fosforo": 1, "ambra": 2, "classico": 3, "netrunner": 4}

// listThemes legge i temi incorporati: un tema nuovo è solo un file in più.
func listThemes(fsys fs.FS) []themeInfo {
	entries, err := fs.ReadDir(fsys, "themes")
	if err != nil {
		return nil
	}
	out := []themeInfo{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".css")
		if !ok || e.IsDir() || !themeID.MatchString(id) {
			continue
		}
		data, err := fs.ReadFile(fsys, path.Join("themes", e.Name()))
		if err != nil {
			continue
		}
		t := themeInfo{ID: id, Name: id, Swatches: map[string]string{}}
		if m := themeHeader.FindSubmatch(data); m != nil {
			t.Name, t.Description = string(m[1]), string(m[2])
		}
		for _, m := range themeVar.FindAllSubmatch(data, -1) {
			if _, seen := t.Swatches[string(m[1])]; !seen {
				t.Swatches[string(m[1])] = strings.TrimSpace(string(m[2]))
			}
		}
		out = append(out, t)
	}
	rank := func(t themeInfo) int {
		if i, ok := themeOrder[t.ID]; ok {
			return i
		}
		return len(themeOrder)
	}
	slices.SortFunc(out, func(a, b themeInfo) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.Name, b.Name))
	})
	return out
}

func (s *Server) handleThemes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, listThemes(s.web))
}
