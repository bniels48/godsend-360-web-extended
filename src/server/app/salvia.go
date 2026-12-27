// salvia.go - Minerva Archive sources for the systems Salvia (a libretro
// frontend for the Xbox 360) plays, and where each one goes on the console.
package app

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// SalviaSource is one Minerva collection that feeds one Salvia roms folder.
type SalviaSource struct {
	Platform string // "salvia_" + ID; the Minerva cache and /trigger key
	ID       string
	Name     string // shown in the Salvia Management page
	Folder   string // folder under Salvia's roms folder, "/" separated
	Group    string // Minerva top level: "No-Intro" or "Redump"
	Set      string // collection name under Group, as Minerva spells it
	Disc     bool   // Redump disc set: extract into a folder per game
}

// SalviaSources lists, per Salvia roms folder, the Minerva sets that hold its
// games. Folders follow Salvia's README. Systems Salvia runs from sets that
// Minerva does not publish as a collection torrent (FinalBurn Neo, MAME 2003,
// DOS, ScummVM, engine ports) have no entry.
var SalviaSources = []SalviaSource{
	{ID: "3do", Name: "3DO", Folder: "3do", Group: "Redump", Set: "Panasonic - 3DO Interactive Multiplayer", Disc: true},
	{ID: "amiga", Name: "Amiga", Folder: "amiga500", Group: "No-Intro", Set: "Commodore - Amiga"},
	{ID: "amigacd32", Name: "Amiga CD32", Folder: "amigacd32", Group: "Redump", Set: "Commodore - Amiga CD32", Disc: true},
	{ID: "a2600", Name: "Atari 2600", Folder: "atari2600", Group: "No-Intro", Set: "Atari - Atari 2600"},
	{ID: "a5200", Name: "Atari 5200", Folder: "atari5200", Group: "No-Intro", Set: "Atari - Atari 5200"},
	{ID: "a8bit", Name: "Atari 8-bit", Folder: "atari800", Group: "No-Intro", Set: "Atari - 8-bit Family"},
	{ID: "lynx", Name: "Atari Lynx", Folder: "atarilynx", Group: "No-Intro", Set: "Atari - Atari Lynx (LNX)"},
	{ID: "c64", Name: "Commodore 64", Folder: "c64", Group: "No-Intro", Set: "Commodore - Commodore 64"},
	{ID: "gb", Name: "Game Boy", Folder: "gb", Group: "No-Intro", Set: "Nintendo - Game Boy"},
	{ID: "gbc", Name: "Game Boy Color", Folder: "gb", Group: "No-Intro", Set: "Nintendo - Game Boy Color"},
	{ID: "gba", Name: "Game Boy Advance", Folder: "gba", Group: "No-Intro", Set: "Nintendo - Game Boy Advance"},
	{ID: "gg", Name: "Game Gear", Folder: "gg", Group: "No-Intro", Set: "Sega - Game Gear"},
	{ID: "genesis", Name: "Genesis / Mega Drive", Folder: "genesis", Group: "No-Intro", Set: "Sega - Mega Drive - Genesis"},
	{ID: "sms", Name: "Master System", Folder: "sms", Group: "No-Intro", Set: "Sega - Master System - Mark III"},
	{ID: "sg1000", Name: "SG-1000", Folder: "sms", Group: "No-Intro", Set: "Sega - SG-1000"},
	{ID: "msx", Name: "MSX", Folder: "msx2", Group: "No-Intro", Set: "Microsoft - MSX"},
	{ID: "msx2", Name: "MSX2", Folder: "msx2", Group: "No-Intro", Set: "Microsoft - MSX2"},
	{ID: "neocd", Name: "Neo Geo CD", Folder: "fbneo/neocd", Group: "Redump", Set: "SNK - Neo Geo CD", Disc: true},
	{ID: "ngp", Name: "Neo Geo Pocket", Folder: "ngp-beetle", Group: "No-Intro", Set: "SNK - NeoGeo Pocket"},
	{ID: "ngpc", Name: "Neo Geo Pocket Color", Folder: "ngp-beetle", Group: "No-Intro", Set: "SNK - NeoGeo Pocket Color"},
	{ID: "nes", Name: "NES / Famicom", Folder: "nes", Group: "No-Intro", Set: "Nintendo - Nintendo Entertainment System (Headered)"},
	{ID: "fds", Name: "Famicom Disk System", Folder: "nes", Group: "No-Intro", Set: "Nintendo - Family Computer Disk System (FDS)"},
	{ID: "n64", Name: "Nintendo 64", Folder: "n64", Group: "No-Intro", Set: "Nintendo - Nintendo 64 (BigEndian)"},
	{ID: "pce", Name: "PC Engine / TurboGrafx-16", Folder: "pce", Group: "No-Intro", Set: "NEC - PC Engine - TurboGrafx-16"},
	{ID: "pcecd", Name: "PC Engine CD", Folder: "pcecd", Group: "Redump", Set: "NEC - PC Engine CD & TurboGrafx CD", Disc: true},
	{ID: "sgx", Name: "PC Engine SuperGrafx", Folder: "pcfx", Group: "No-Intro", Set: "NEC - PC Engine SuperGrafx"},
	{ID: "psx", Name: "PlayStation", Folder: "psx", Group: "Redump", Set: "Sony - PlayStation", Disc: true},
	{ID: "saturn", Name: "Saturn", Folder: "saturn", Group: "Redump", Set: "Sega - Saturn", Disc: true},
	{ID: "32x", Name: "Sega 32X", Folder: "sega32x", Group: "No-Intro", Set: "Sega - 32X"},
	{ID: "segacd", Name: "Sega CD", Folder: "megacd", Group: "Redump", Set: "Sega - Mega CD & Sega CD", Disc: true},
	{ID: "snes", Name: "SNES / Super Famicom", Folder: "snes", Group: "No-Intro", Set: "Nintendo - Super Nintendo Entertainment System"},
	{ID: "vb", Name: "Virtual Boy", Folder: "virtualboy", Group: "No-Intro", Set: "Nintendo - Virtual Boy"},
	{ID: "ws", Name: "WonderSwan", Folder: "wonderswan", Group: "No-Intro", Set: "Bandai - WonderSwan"},
	{ID: "wsc", Name: "WonderSwan Color", Folder: "wonderswan", Group: "No-Intro", Set: "Bandai - WonderSwan Color"},
}

const minervaTorrentBase = "https://minerva-archive.org/assets/Minerva_Myrient_v0.3/"

// SalviaSourceByPlatform finds a source by its "salvia_" platform key.
func SalviaSourceByPlatform(platform string) (SalviaSource, bool) {
	for _, s := range SalviaSources {
		if s.Platform == platform {
			return s, true
		}
	}
	return SalviaSource{}, false
}

// IsSalviaPlatform reports whether a platform key belongs to Salvia.
func IsSalviaPlatform(platform string) bool { return strings.HasPrefix(platform, "salvia_") }

func init() {
	for i := range SalviaSources {
		s := &SalviaSources[i]
		s.Platform = "salvia_" + s.ID
		MinervaPageURLs[s.Platform] = MinervaBrowseBase + url.PathEscape(s.Group) + "/" + url.PathEscape(s.Set) + "/"
		MinervaTorrentURLs[s.Platform] = minervaTorrentBase + url.PathEscape("Minerva_Myrient - "+s.Group+" - "+s.Set+".torrent")
	}
}

// SalviaRoots remembers, per Xbox IP, the FTP path of Salvia's roms folder
// (e.g. "/Hdd1/Salvia/roms"). The Salvia Management page sets it.
var (
	salviaRootsMu sync.RWMutex
	salviaRoots   = map[string]string{}
	salviaRootsAt string // JSON file the roots persist to
)

// LoadSalviaRoots reads the saved roms folders from dir and keeps saving there.
func LoadSalviaRoots(dir string) {
	salviaRootsMu.Lock()
	defer salviaRootsMu.Unlock()
	salviaRootsAt = filepath.Join(dir, "webui-salvia.json")
	if data, err := os.ReadFile(salviaRootsAt); err == nil {
		_ = json.Unmarshal(data, &salviaRoots)
	}
	if salviaRoots == nil {
		salviaRoots = map[string]string{}
	}
}

func SetSalviaRoot(ip, path string) {
	salviaRootsMu.Lock()
	defer salviaRootsMu.Unlock()
	if salviaRoots[ip] == path {
		return
	}
	salviaRoots[ip] = path
	if salviaRootsAt != "" {
		if data, err := json.MarshalIndent(salviaRoots, "", "  "); err == nil {
			tmp := salviaRootsAt + ".tmp"
			if os.WriteFile(tmp, data, 0o644) == nil {
				_ = os.Rename(tmp, salviaRootsAt)
			}
		}
	}
}

func SalviaRoot(ip string) string {
	salviaRootsMu.RLock()
	defer salviaRootsMu.RUnlock()
	return salviaRoots[ip]
}

// SalviaRoots returns a copy of the known roms folders by Xbox IP.
func SalviaRoots() map[string]string {
	salviaRootsMu.RLock()
	defer salviaRootsMu.RUnlock()
	out := make(map[string]string, len(salviaRoots))
	for ip, root := range salviaRoots {
		out[ip] = root
	}
	return out
}
