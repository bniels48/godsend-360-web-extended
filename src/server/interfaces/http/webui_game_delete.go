package http

import (
	"encoding/json"
	"fmt"
	"net"
	stdhttp "net/http"
	"strings"

	"godsend/infrastructure/transfer"
)

// Delete an installed game from the Xbox Library page.
//
// Removes the game's own folder (the Directory Aurora recorded for it, on the
// drive it actually lives on) plus that title's DLC (00000002) and title
// updates (000B0000) on every drive. Saves are never touched: they live under
// a profile's folder (Content/<profile XUID>/...), not under
// Content/0000000000000000, and this handler never looks there.

const gameDeleteSharedContent = "Content/0000000000000000"

// gameDeleteContentTypes are the per-title folders removed along with a game.
var gameDeleteContentTypes = []string{"00000002", "000B0000"}

type gameDeleteRequest struct {
	IP        string `json:"ip"`
	Drive     string `json:"drive"`
	Directory string `json:"directory"`
	TitleID   string `json:"title_id"`
}

type gameDeleteResult struct {
	OK      bool     `json:"ok"`
	Deleted []string `json:"deleted"`
	Missing []string `json:"missing,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// The FTP calls, swappable in tests.
var (
	gameDeleteList   = func(d *Deps, ip, p string) ([]transfer.DirEntry, error) { return d.FTPMgr.List(ip, p) }
	gameDeleteRemove = func(d *Deps, ip, p string) error { return d.FTPMgr.Delete(ip, p) }
	gameDeleteDrives = func(d *Deps, ip string) ([]string, error) { return d.FTPMgr.ListDrives(ip) }
	gameDeleteRescan = func(d *Deps, ip, drive, titleID string) { d.enqueueXboxIndexScan(ip, drive, titleID, 0) }
)

func cleanDriveName(drive string) (string, bool) {
	name := strings.TrimSuffix(strings.TrimSpace(drive), ":")
	if name == "" {
		return "", false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return "", false
		}
	}
	return name, true
}

// gameDirectoryPath turns Aurora's Directory ("\Content\0000000000000000\
// 4D5307E6\00007000") into an absolute FTP path, refusing anything that
// could reach above the game: drive roots, the shared Content folders
// themselves, a title's whole folder, or any "." / ".." segment.
func gameDirectoryPath(drive, directory, titleID string) (string, error) {
	name, ok := cleanDriveName(drive)
	if !ok {
		return "", fmt.Errorf("the game's drive is unknown")
	}
	var segments []string
	for _, s := range strings.Split(strings.ReplaceAll(directory, "\\", "/"), "/") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if s == "." || s == ".." {
			return "", fmt.Errorf("invalid game folder")
		}
		segments = append(segments, s)
	}
	if len(segments) < 2 {
		return "", fmt.Errorf("refusing to delete a top-level folder")
	}
	joined := strings.ToLower(strings.Join(segments, "/"))
	shared := strings.ToLower(gameDeleteSharedContent)
	if joined == "content" || joined == shared {
		return "", fmt.Errorf("refusing to delete a shared content folder")
	}
	if strings.HasPrefix(joined, shared+"/") {
		// Inside the shared folder the game must be <title>/<type>, and the
		// title must be the one asked for. Deleting just <title> would also
		// take things this button does not promise to remove.
		rest := segments[2:]
		if len(rest) != 2 || !strings.EqualFold(rest[0], titleID) {
			return "", fmt.Errorf("the game's folder does not match its title ID")
		}
	} else if strings.HasPrefix(joined, "content/") {
		// Content/<profile XUID>/... holds saves and profile content.
		return "", fmt.Errorf("refusing to delete inside a profile's content folder")
	}
	return "/" + name + "/" + strings.Join(segments, "/"), nil
}

func findEntry(entries []transfer.DirEntry, name string) (transfer.DirEntry, bool) {
	for _, e := range entries {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return transfer.DirEntry{}, false
}

func (d *Deps) deleteXboxGame(req gameDeleteRequest) gameDeleteResult {
	result := gameDeleteResult{Deleted: []string{}}
	titleID := normalizeTitleID(req.TitleID)
	gamePath, err := gameDirectoryPath(req.Drive, req.Directory, titleID)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	// 1. The game itself. A folder that is already gone is fine: the goal is
	// that it is not there.
	parent, leaf := gamePath[:strings.LastIndex(gamePath, "/")], gamePath[strings.LastIndex(gamePath, "/")+1:]
	entries, err := gameDeleteList(d, req.IP, parent)
	if _, found := findEntry(entries, leaf); err == nil && !found {
		result.Missing = append(result.Missing, gamePath)
	} else {
		if err := gameDeleteRemove(d, req.IP, gamePath); err != nil {
			result.Error = fmt.Sprintf("delete %s: %v", gamePath, err)
			return result
		}
		result.Deleted = append(result.Deleted, gamePath)
	}

	// 2. DLC and title updates for that title, on every drive.
	drives, err := gameDeleteDrives(d, req.IP)
	if err != nil || len(drives) == 0 {
		drives = []string{req.Drive}
	}
	touched := map[string]bool{}
	for _, drive := range drives {
		name, ok := cleanDriveName(drive)
		if !ok {
			continue
		}
		titleDir := "/" + name + "/" + gameDeleteSharedContent + "/" + titleID
		children, err := gameDeleteList(d, req.IP, titleDir)
		if err != nil {
			continue // No folder for this title on this drive.
		}
		removed := 0
		for _, contentType := range gameDeleteContentTypes {
			entry, found := findEntry(children, contentType)
			if !found {
				continue
			}
			target := titleDir + "/" + entry.Name
			if err := gameDeleteRemove(d, req.IP, target); err != nil {
				result.Error = fmt.Sprintf("delete %s: %v", target, err)
				return result
			}
			result.Deleted = append(result.Deleted, target)
			removed++
		}
		touched[name] = true
		// Leave no empty title folder behind. Anything else in it (themes,
		// gamer pictures, the other disc type) keeps it.
		if left, err := gameDeleteList(d, req.IP, titleDir); err == nil {
			empty := true
			for _, e := range left {
				if e.Name != "." && e.Name != ".." {
					empty = false
					break
				}
			}
			if empty && (removed > 0 || strings.HasPrefix(strings.ToLower(gamePath), strings.ToLower(titleDir)+"/")) {
				_ = gameDeleteRemove(d, req.IP, titleDir)
			}
		}
	}

	// 3. The installed-content index for this title is now wrong; rescan.
	for name := range touched {
		gameDeleteRescan(d, req.IP, name+":", titleID)
	}
	result.OK = true
	return result
}

// POST /webui/xbox/game/delete {ip, drive, directory, title_id}
func (d *Deps) handleWebUIXboxGameDelete(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodPost {
		jsonError(w, 405, "POST required")
		return
	}
	var req gameDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, 400, "invalid request")
		return
	}
	req.TitleID = normalizeTitleID(req.TitleID)
	if net.ParseIP(req.IP) == nil || !validTitleID(req.TitleID) {
		jsonError(w, 400, "ip and a valid title_id are required")
		return
	}
	result := d.deleteXboxGame(req)
	w.Header().Set("Content-Type", "application/json")
	if !result.OK {
		w.WriteHeader(502)
	}
	d.App.Logf("XBOX GAME DELETE %s (%s): deleted=%v missing=%v err=%s", req.TitleID, req.Directory, result.Deleted, result.Missing, result.Error)
	_ = json.NewEncoder(w).Encode(result)
}
