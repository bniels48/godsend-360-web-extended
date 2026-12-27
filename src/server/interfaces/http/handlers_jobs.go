// handlers_jobs.go - Aurora registration, /trigger, job status and the queue.
package http

import (
	"encoding/json"
	"fmt"
	"net"
	stdhttp "net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"godsend/app"
	"godsend/infrastructure/helpers"
	"godsend/infrastructure/transfer"
	"godsend/models"
	"godsend/services/local"
	"godsend/services/pipeline"
	"godsend/utils"
)

func (d *Deps) handleRegister(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	gameName := local.NormalizeClientGameName(r.URL.Query().Get("game"))
	xboxIP := r.URL.Query().Get("ip")
	drive := r.URL.Query().Get("drive")
	platform := r.URL.Query().Get("platform")
	mode := r.URL.Query().Get("mode")
	if gameName == "" || xboxIP == "" {
		jsonError(w, 400, "Missing game or ip parameter")
		return
	}
	if net.ParseIP(xboxIP) == nil {
		jsonError(w, 400, "Invalid IP address format")
		return
	}
	if drive == "" {
		drive = "Hdd1:"
	}
	if mode == "" {
		mode = "http"
	}
	if platform == "" {
		platform = "xbox360"
	}
	installType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("install_type")))
	if installType == "" {
		installType = "god"
	}
	if installType != "god" && installType != "content" && installType != "xex" {
		installType = "god"
	}
	d.App.InstallTypeMap.Store(gameName, installType)
	d.App.XboxConnections.Store(gameName, models.XboxConnection{
		IP: xboxIP, Drive: drive, GameName: gameName,
		Platform: platform, Mode: mode, Timestamp: time.Now(),
	})
	d.App.Logf("REGISTER: Xbox %s for %s (mode=%s drive=%s install=%s)", xboxIP, gameName, mode, drive, installType)
	jsonSuccess(w, map[string]string{"status": "registered", "mode": mode, "ip": xboxIP, "drive": drive})
}

func (d *Deps) handleTrigger(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	gameName := local.NormalizeClientGameName(r.URL.Query().Get("game"))
	platform := r.URL.Query().Get("platform")
	source := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source"))) // "minerva", "ia", or ""
	if gameName == "" {
		jsonError(w, 400, "Missing game parameter")
		return
	}
	if platform == "" {
		platform = "xbox360"
	}
	installType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("install_type")))
	if installType == "" {
		installType = "god"
		if platform == "dlxb_rgh" {
			installType = "xex"
		}
	}
	if installType != "god" && installType != "content" && installType != "xex" {
		installType = "god"
	}
	d.App.InstallTypeMap.Store(gameName, installType)
	if v := strings.TrimSpace(r.URL.Query().Get("keep_original")); v == "1" || strings.EqualFold(v, "true") {
		d.App.KeepOriginalMap.Store(gameName, true)
	} else {
		d.App.KeepOriginalMap.Delete(gameName)
	}
	// A job canceled a moment ago may still be winding down. Starting the same
	// one now would have both write the same files.
	if old := d.App.Job(gameName); old != nil && old.Canceled() {
		select {
		case <-old.Done():
		case <-time.After(20 * time.Second):
			jsonError(w, 409, "The canceled job is still stopping. Try again in a minute.")
			return
		}
	}
	d.App.SuppressedJobs.Delete(gameName)

	if status, exists := d.App.JobQueue.Load(gameName); exists {
		gs := status.(models.GameStatus)
		if gs.State == "Ready" {
			jsonSuccess(w, map[string]string{"status": "already_ready"})
			return
		}
		if gs.State == "Processing" || gs.State == "Paused" {
			jsonSuccess(w, map[string]string{"status": "already_processing"})
			return
		}
	}

	launcher := func(fn func()) {
		control := d.App.BeginJob(gameName)
		go func() {
			defer func() {
				if control.Canceled() {
					d.removeJobFiles(gameName)
				}
				d.App.FinishJob(gameName, control)
			}()
			defer func() {
				if rec := recover(); rec != nil {
					d.App.Logf("PANIC processing %s: %v", gameName, rec)
					buf := make([]byte, 4096)
					n := runtime.Stack(buf, false)
					d.App.Logf("STACK: %s", string(buf[:n]))
					d.App.LogStatus(gameName, "Error", "Server crashed during processing")
				}
			}()
			fn()
		}()
	}

	// Local ISO in Transfer folder takes priority for disc-based platforms
	if platform == "xbox360" || platform == "xbox" || platform == "local" {
		if iso := d.Local.FindLocalISO(gameName); iso != "" {
			d.App.Logf("TRIGGER: Local ISO found for '%s'", gameName)
			launcher(func() { d.Pipeline.ProcessLocalISO(gameName, iso) })
			jsonSuccess(w, map[string]string{"status": "triggered", "source": "local"})
			return
		}
		if d.Local.IsGameReadyLocally(gameName) {
			d.App.LogStatus(gameName, "Ready", "Ready to Install")
			jsonSuccess(w, map[string]string{"status": "already_ready"})
			return
		}
		// Local Transfer list (platform=local): never use Internet Archive
		if platform == "local" {
			d.App.Logf("LOCAL UNAVAILABLE: no .iso match for %q in %s (check URL encoding for & + # in filenames)", gameName, d.App.TransferDir)
			d.App.LogStatus(gameName, "Error", "No ISO in Transfer folder for \""+gameName+"\"")
			jsonSuccess(w, map[string]string{
				"status":  "local_unavailable",
				"message": "Add the game ISO to your Transfer folder, then queue again.",
			})
			return
		}
	}

	// dlxbgame.com direct-download source
	if _, ok := app.DlxbPlatforms[platform]; ok {
		if d.Local.IsGameReadyLocally(gameName) {
			d.App.LogStatus(gameName, "Ready", "Ready to Install")
			jsonSuccess(w, map[string]string{"status": "already_ready"})
			return
		}
		entry, ok := d.Dlxb.FindEntry(gameName, platform)
		if !ok {
			if len(d.Dlxb.Games(platform)) == 0 {
				go d.Dlxb.Build()
				d.App.LogStatus(gameName, "Error", "dlxbgame list is still loading - try again in a moment")
			} else {
				d.App.LogStatus(gameName, "Error", "Not found in the dlxbgame list")
			}
			jsonSuccess(w, map[string]string{"status": "dlxb_unavailable", "message": "Game not found in the dlxbgame list."})
			return
		}
		d.App.Logf("TRIGGER: dlxbgame source for '%s' (%s, %d links)", gameName, platform, len(entry.Links))
		launcher(func() { d.Pipeline.ProcessDlxbGame(gameName, entry, platform) })
		jsonSuccess(w, map[string]string{"status": "triggered", "source": "dlxb"})
		return
	}

	// ROM platforms (edgeemu.net)
	if strings.HasPrefix(platform, "rom_") {
		sysid := strings.TrimPrefix(platform, "rom_")
		if _, ok := app.ROMSystems[sysid]; !ok {
			jsonError(w, 400, "Unknown ROM system: "+sysid)
			return
		}
		if d.Local.IsGameReadyLocally(gameName) {
			d.App.LogStatus(gameName, "Ready", "Ready to Install")
			jsonSuccess(w, map[string]string{"status": "already_ready"})
			return
		}
		launcher(func() { d.Pipeline.ProcessROM(gameName, sysid) })
		jsonSuccess(w, map[string]string{"status": "triggered", "source": "edgeemu"})
		return
	}

	// Salvia systems with Internet Archive links the user added.
	if folder, ok := app.SalviaFolderByPlatform(platform); ok {
		entry, found := d.IA.FindSalviaEntry(folder, gameName)
		if !found {
			d.App.LogStatus(gameName, "Error", "Not found in the Internet Archive links for "+folder.Name)
			jsonSuccess(w, map[string]string{"status": "ia_unavailable", "message": "Game not found in the saved Internet Archive links."})
			return
		}
		launcher(func() { d.Pipeline.ProcessIASalvia(gameName, entry, folder) })
		jsonSuccess(w, map[string]string{"status": "triggered", "source": "internet_archive"})
		return
	}

	// Minerva - check before IA (source priority: local → Minerva → Internet Archive)
	// Skipped when source=="ia" (user explicitly chose Internet Archive).
	if source != "ia" {
		if _, hasMinervaPage := app.MinervaPageURLs[platform]; hasMinervaPage {
			if mEntry, ok := d.Minerva.FindEntry(gameName, platform); ok {
				d.App.Logf("TRIGGER: Minerva source for '%s' (%s)", gameName, platform)
				switch {
				case app.IsSalviaPlatform(platform):
					launcher(func() { d.Pipeline.ProcessMinervaSalvia(gameName, mEntry, platform) })
				case platform == "digital" || platform == "xbla" || platform == "dlc" || platform == "xblig":
					launcher(func() { d.Pipeline.ProcessMinervaDigital(gameName, mEntry, platform) })
				case platform == "games":
					launcher(func() { d.Pipeline.ProcessMinervaGenericGame(gameName, mEntry) })
				default: // xbox360, xbox
					launcher(func() { d.Pipeline.ProcessMinervaGame(gameName, mEntry, platform) })
				}
				jsonSuccess(w, map[string]string{"status": "triggered", "source": "minerva"})
				return
			}
			if source == "minerva" {
				d.App.LogStatus(gameName, "Error", "Not found in Minerva Archive")
				jsonSuccess(w, map[string]string{"status": "minerva_unavailable", "message": "Game not found in Minerva Archive."})
				return
			}
		}
	}

	// source=="minerva" but platform has no Minerva page - treat as not found.
	// Salvia systems only come from Minerva.
	if source == "minerva" || app.IsSalviaPlatform(platform) {
		d.App.LogStatus(gameName, "Error", "Not found in Minerva Archive")
		jsonSuccess(w, map[string]string{"status": "minerva_unavailable", "message": "Game not found in Minerva Archive."})
		return
	}

	// Internet Archive - fallback when Minerva has no match, or source=="ia"
	switch platform {
	case "digital", "xbla", "dlc", "xblig":
		launcher(func() { d.Pipeline.ProcessDigital(gameName, platform) })
	case "games":
		launcher(func() { d.Pipeline.ProcessGenericGame(gameName) })
	default: // xbox360, xbox
		launcher(func() { d.Pipeline.ProcessGame(gameName, platform) })
	}
	jsonSuccess(w, map[string]string{"status": "triggered", "source": "internet_archive"})
}

func (d *Deps) handleStatus(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	gameName := local.NormalizeClientGameName(r.URL.Query().Get("game"))
	if gameName == "" {
		jsonError(w, 400, "Missing game parameter")
		return
	}
	status := models.GameStatus{State: "Missing", Message: "Not Found"}
	if s, exists := d.App.JobQueue.Load(gameName); exists {
		status = s.(models.GameStatus)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

// handleDiscInfo probes a local ISO in the Transfer folder and returns disc
// metadata along with a compat-table install recommendation.
func (d *Deps) handleDiscInfo(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	gameName := local.NormalizeClientGameName(r.URL.Query().Get("game"))
	if gameName == "" {
		jsonError(w, 400, "Missing game parameter")
		return
	}
	iso := d.Local.FindLocalISO(gameName)
	if iso != "" {
		info, err := utils.ProbeISODiscInfo(iso)
		if err != nil {
			// Some "Install" discs (e.g. GTA V Disc 1) carry no executable at
			// all - same fallback as processContentInstallFromISO. No
			// executable also means GOD is structurally impossible (there's
			// no XEX to pull container metadata from), so the recommendation
			// is unconditionally Content regardless of the compat table.
			info = &utils.TitleExecInfo{TitleID: models.GuessTitleIDFromMultiDiscName(gameName)}
			if probed, perr := utils.ProbeContentPackageTitleID(iso, info); perr == nil && probed != 0 {
				info.TitleID = probed
			} else if info.TitleID == 0 {
				jsonError(w, 500, fmt.Sprintf("Disc probe failed: %v", err))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"disc_number":    1,
				"disc_count":     0,
				"title_id":       fmt.Sprintf("%08X", info.TitleID),
				"recommendation": "content",
				"notes":          "No executable on disc (data-only Install disc) - GOD is not possible; install as Content",
				"probed":         true,
			})
			return
		}
		rec := models.DiscCompat(info.TitleID, info.DiscNumber)
		if named, _, ok := models.DiscFromName(gameName); ok {
			rec = named
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"disc_number":    info.DiscNumber,
			"disc_count":     info.DiscCount,
			"title_id":       fmt.Sprintf("%08X", info.TitleID),
			"recommendation": rec.InstallType,
			"notes":          rec.Notes,
			"probed":         true,
		})
		return
	}
	// No Transfer-folder ISO yet (typical for IA-only installs) - filename-based hint.
	if models.IsNoExecutableInstallDiscName(gameName) {
		tid := models.GuessTitleIDFromMultiDiscName(gameName)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"disc_number":    1,
			"disc_count":     0,
			"title_id":       fmt.Sprintf("%08X", tid),
			"recommendation": "content",
			"notes":          "No executable on disc (data-only Install disc) - GOD is not possible; install as Content (Title ID guessed from game name)",
			"probed":         false,
		})
		return
	}
	// The name says what kind of disc it is: better than a guess by number.
	if rec, number, ok := models.DiscFromName(gameName); ok {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"disc_number":    number,
			"disc_count":     0,
			"title_id":       fmt.Sprintf("%08X", models.GuessTitleIDFromMultiDiscName(gameName)),
			"recommendation": rec.InstallType,
			"notes":          rec.Notes,
			"probed":         false,
		})
		return
	}
	// Filename-based hint for Disc 2+.
	if !models.IsMultiDiscGameName(gameName) {
		jsonError(w, 404, "No local ISO found for this game")
		return
	}
	tid := models.GuessTitleIDFromMultiDiscName(gameName)
	rec := models.DiscCompat(tid, 2)
	note := rec.Notes
	if tid == 0 {
		note = note + " (Title ID unknown from name - optional: copy ISO to PC Transfer for an exact probe)"
	} else {
		note = note + " (Title ID guessed from game name)"
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"disc_number":    2,
		"disc_count":     0,
		"title_id":       fmt.Sprintf("%08X", tid),
		"recommendation": rec.InstallType,
		"notes":          note,
		"probed":         false,
	})
}

func (d *Deps) handleQueue(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	type JobEntry struct {
		Game    string `json:"game"`
		State   string `json:"state"`
		Message string `json:"message"`
		// Pausable is true while the job is downloading.
		Pausable bool `json:"pausable,omitempty"`
	}
	var jobs []JobEntry
	d.App.JobQueue.Range(func(k, v interface{}) bool {
		gs := v.(models.GameStatus)
		jobs = append(jobs, JobEntry{
			Game:    k.(string),
			State:   gs.State,
			Message: gs.Message,

			Pausable: d.App.Job(k.(string)).Pausable(),
		})
		return true
	})
	// Sort: Processing first, then Ready, then Error, then others
	sort.Slice(jobs, func(i, j int) bool {
		order := map[string]int{"Processing": 0, "Paused": 0, "Ready": 1, "Error": 2}
		oi, iok := order[jobs[i].State]
		oj, jok := order[jobs[j].State]
		if !iok {
			oi = 3
		}
		if !jok {
			oj = 3
		}
		if oi != oj {
			return oi < oj
		}
		return jobs[i].Game < jobs[j].Game
	})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(jobs)
}

// removeJobFiles deletes what a canceled job left in the working folders.
func (d *Deps) removeJobFiles(game string) {
	safe := helpers.SanitizeFilename(game)
	if safe == "" {
		return
	}
	os.RemoveAll(filepath.Join(d.App.ToolsDir, "Ready", safe))
	temp := filepath.Join(d.App.ToolsDir, "Temp")
	entries, _ := os.ReadDir(temp)
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), safe)
		if !ok {
			continue
		}
		switch strings.ToLower(rest) {
		case ".zip", ".7z", ".rar", ".iso", ".zip.done", ".7z.done", ".rar.done", ".iso.done", ".zip.aria2", "_torrent", "_ia", "_salvia", "_ext", "_content", "_dlxb", "_rom.zip", "_rom_ext":
			os.RemoveAll(filepath.Join(temp, e.Name()))
		}
	}
	if d.App.WorkDir != "" {
		for _, suffix := range pipeline.WorkFolders {
			os.RemoveAll(filepath.Join(d.App.WorkDir, safe+suffix))
		}
	}
}

// handleQueuePause pauses or resumes one download (POST /queue/pause?game=name,
// /queue/resume?game=name).
func (d *Deps) handleQueuePause(resume bool) stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		// GET too: Aurora's script cannot POST.
		if r.Method != stdhttp.MethodPost && r.Method != stdhttp.MethodGet {
			jsonError(w, 405, "Use GET or POST")
			return
		}
		game := local.NormalizeClientGameName(r.URL.Query().Get("game"))
		if game == "" {
			jsonError(w, 400, "Missing game parameter")
			return
		}
		if resume {
			if !d.App.ResumeJob(game) {
				jsonError(w, 409, "This job is not paused.")
				return
			}
			jsonSuccess(w, map[string]string{"status": "resumed", "game": game})
			return
		}
		if !d.App.PauseJob(game) {
			jsonError(w, 409, "Only a running download can be paused.")
			return
		}
		jsonSuccess(w, map[string]string{"status": "paused", "game": game})
	}
}

// handleQueueRemove cancels one job or the whole queue (POST /queue/remove?game=name or no game = all).
func (d *Deps) handleQueueRemove(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodPost && r.Method != stdhttp.MethodGet {
		jsonError(w, 405, "Use GET or POST /queue/remove?game=GameName (omit game to clear all)")
		return
	}
	game := local.NormalizeClientGameName(r.URL.Query().Get("game"))
	if game == "" {
		var keys []string
		d.App.JobQueue.Range(func(k, _ interface{}) bool {
			keys = append(keys, k.(string))
			return true
		})
		for _, k := range keys {
			d.App.JobQueue.Delete(k)
			d.App.SuppressedJobs.Store(k, struct{}{})
			d.App.Job(k).Cancel()
		}
		d.App.Logf("QUEUE: cleared %d job(s)", len(keys))
		jsonSuccess(w, map[string]string{"status": "cleared", "count": fmt.Sprintf("%d", len(keys))})
		return
	}
	d.App.JobQueue.Delete(game)
	d.App.SuppressedJobs.Store(game, struct{}{})
	d.App.Job(game).Cancel()
	// Also cancel any pending FTP job for this game
	for _, job := range d.FTP.LoadAllPendingFTPJobs() {
		if job.GameName == game {
			d.FTP.DeletePendingFTPJob(job.ID)
			go func(j transfer.PendingFTPJob) {
				time.Sleep(3 * time.Second)
				os.RemoveAll(j.SourceDir)
				if j.GameDir != "" {
					os.RemoveAll(j.GameDir)
				}
			}(job)
		}
	}
	d.App.Logf("QUEUE: removed job %q", game)
	jsonSuccess(w, map[string]string{"status": "removed", "game": game})
}
