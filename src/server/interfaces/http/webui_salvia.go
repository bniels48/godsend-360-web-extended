package http

import (
	"encoding/json"
	"net"
	stdhttp "net/http"
	"regexp"

	"godsend/app"
)

// GET /webui/salvia/sources: the Minerva sets per Salvia roms folder, with
// each set's cache state.
func (d *Deps) handleWebUISalviaSources(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	type source struct {
		Platform string `json:"platform"`
		Name     string `json:"name"`
		Folder   string `json:"folder"`
		Set      string `json:"set"`
		Disc     bool   `json:"disc"`
		State    string `json:"state"`
		Games    int    `json:"games"`
	}
	out := make([]source, 0, len(app.SalviaSources))
	for _, s := range app.SalviaSources {
		d.App.MinervaGameCacheMu.RLock()
		n := len(d.App.MinervaGameCache[s.Platform])
		d.App.MinervaGameCacheMu.RUnlock()
		st := d.Minerva.GetBuildState(s.Platform)
		d.App.MinervaBuildStatesMu.Lock()
		state := st.State
		d.App.MinervaBuildStatesMu.Unlock()
		out = append(out, source{Platform: s.Platform, Name: s.Name, Folder: s.Folder, Set: s.Group + " / " + s.Set, Disc: s.Disc, State: state, Games: n})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "sources": out})
}

var salviaRootRe = regexp.MustCompile(`^/[A-Za-z0-9]+(/[^/\\]+)+$`)

// POST /webui/salvia/root {ip, path}: where Salvia's roms folder is, so
// Minerva downloads for Salvia know where to go.
func (d *Deps) handleWebUISalviaRoot(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodPost {
		jsonError(w, 405, "POST required")
		return
	}
	var req struct {
		IP   string `json:"ip"`
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || net.ParseIP(req.IP) == nil || !salviaRootRe.MatchString(req.Path) {
		jsonError(w, 400, "ip and an absolute roms folder path are required")
		return
	}
	for _, part := range regexp.MustCompile(`/`).Split(req.Path, -1) {
		if part == "." || part == ".." {
			jsonError(w, 400, "invalid path")
			return
		}
	}
	app.SetSalviaRoot(req.IP, req.Path)
	if _, known := d.loadSalviaIndex(req.IP, req.Path); !known {
		d.enqueueSalviaScan(req.IP, "", 0)
	}
	jsonSuccess(w, map[string]string{"state": "ok"})
}
