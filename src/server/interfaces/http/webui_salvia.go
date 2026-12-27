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

// GET /webui/salvia/ia?folder=snes&refresh=1: the games in a system's Internet
// Archive links. state is "none" (no links), "loading" or "ready".
func (d *Deps) handleWebUISalviaIA(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	folder, ok := app.SalviaFolderByName(r.URL.Query().Get("folder"))
	if !ok {
		jsonError(w, 400, "unknown system")
		return
	}
	type game struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	list := d.IA.SalviaList(folder, r.URL.Query().Get("refresh") == "1")
	games := make([]game, 0, len(list.Entries))
	for _, e := range list.Entries {
		games = append(games, game{e.Name, e.Size})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": folder.Platform(), "state": list.State, "disc": folder.Disc, "games": games, "errors": list.Errors})
}

// GET  /webui/salvia/ia/links: saved links by system folder.
// POST /webui/salvia/ia/links {folder, links}: comma-separated archive.org
// links for one system; empty removes them.
func (d *Deps) handleWebUISalviaIALinks(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	switch r.Method {
	case stdhttp.MethodGet:
	case stdhttp.MethodPost:
		var req struct {
			Folder string `json:"folder"`
			Links  string `json:"links"`
		}
		if err := json.NewDecoder(stdhttp.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			jsonError(w, 400, "invalid request")
			return
		}
		folder, ok := app.SalviaFolderByName(req.Folder)
		if !ok {
			jsonError(w, 400, "unknown system")
			return
		}
		if err := d.IA.SetSalviaLinks(folder, req.Links); err != nil {
			jsonError(w, 400, err.Error())
			return
		}
	default:
		jsonError(w, 405, "GET or POST required")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "links": d.IA.SalviaLinks()})
}
