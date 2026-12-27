// salvia.go - Minerva and Internet Archive downloads for Salvia, the libretro frontend on the Xbox 360.
package pipeline

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"godsend/app"
	"godsend/infrastructure/helpers"
	"godsend/infrastructure/transfer"
	"godsend/models"
	"godsend/services/cache"
	"godsend/utils"
)

// ProcessMinervaSalvia downloads one game from a Minerva set and puts it in
// Salvia's roms folder for its system. Cartridge games stay zipped, the way
// Salvia's cores read them. Disc games are unpacked into a folder per game.
func (s *Service) ProcessMinervaSalvia(gameName string, entry models.MinervaEntry, platform string) {
	src, ok := app.SalviaSourceByPlatform(platform)
	if !ok {
		s.App.LogStatus(gameName, "Error", "Unknown Salvia system: "+platform)
		return
	}
	s.App.Logf("=== Minerva Salvia: %s (%s) ===", gameName, src.Name)
	safeName := helpers.SanitizeFilename(gameName)
	if safeName == "" {
		s.App.LogStatus(gameName, "Error", "Invalid game name")
		return
	}
	var xboxConn *models.XboxConnection
	if c, ok := s.App.XboxConnections.Load(gameName); ok {
		cc := c.(models.XboxConnection)
		xboxConn = &cc
	}
	if !xboxConn.Pushes() {
		s.App.LogStatus(gameName, "Error", "Salvia games are sent over FTP or xbdm; set an Xbox address first")
		return
	}
	if app.SalviaRoot(xboxConn.IP) == "" {
		s.App.LogStatus(gameName, "Error", salviaNoRoot)
		return
	}

	torrentDir := filepath.Join(s.App.ToolsDir, "Temp", safeName+"_torrent")
	os.MkdirAll(torrentDir, 0755)
	defer os.RemoveAll(torrentDir)
	s.App.LogStatus(gameName, "Processing", "Starting Minerva torrent download...")
	archivePath, err := s.Torrent.DownloadViaTorrent(platform, torrentDir, gameName, entry, s.debridTorrentDownloader(gameName))
	if err != nil {
		s.App.LogStatus(gameName, "Error", fmt.Sprintf("Minerva torrent: %v", err))
		return
	}
	s.keepOriginal(gameName, archivePath, filepath.Base(archivePath))

	folder, _ := app.SalviaFolderByName(src.Folder)
	s.sendToSalvia(gameName, safeName, folder, xboxConn.IP, archivePath, "")
}

const salviaNoRoot = "Salvia's roms folder is not known; open Salvia Management once"

// ProcessIASalvia downloads one game from the Internet Archive links saved for
// a system and puts it in Salvia's roms folder.
func (s *Service) ProcessIASalvia(gameName string, entry cache.SalviaIAEntry, folder app.SalviaFolder) {
	s.App.Logf("=== Internet Archive Salvia: %s (%s) ===", gameName, folder.Name)
	safeName := helpers.SanitizeFilename(gameName)
	if safeName == "" {
		s.App.LogStatus(gameName, "Error", "Invalid game name")
		return
	}
	var xboxConn *models.XboxConnection
	if c, ok := s.App.XboxConnections.Load(gameName); ok {
		cc := c.(models.XboxConnection)
		xboxConn = &cc
	}
	if !xboxConn.Pushes() {
		s.App.LogStatus(gameName, "Error", "Salvia games are sent over FTP or xbdm; set an Xbox address first")
		return
	}
	if app.SalviaRoot(xboxConn.IP) == "" {
		s.App.LogStatus(gameName, "Error", salviaNoRoot)
		return
	}
	dir := filepath.Join(s.App.ToolsDir, "Temp", safeName+"_ia")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		s.App.LogStatus(gameName, "Error", fmt.Sprintf("Download folder: %v", err))
		return
	}
	defer os.RemoveAll(dir)
	files := append([]string{entry.Path}, entry.Extras...)
	if strings.EqualFold(path.Ext(entry.Archive), ".7z") {
		s.App.LogStatus(gameName, "Processing", "Reading the 7z on archive.org...")
		dests := map[string]string{}
		for _, file := range files {
			dests[file] = filepath.Join(dir, path.Base(file))
		}
		if err := s.Download.DownloadFrom7z(entry.ArchiveURL(), dests, gameName, app.IADownloadBase); err != nil {
			s.App.LogStatus(gameName, "Error", fmt.Sprintf("Download: %v", err))
			return
		}
	} else {
		for i, file := range files {
			message := "Downloading from Internet Archive..."
			if len(files) > 1 {
				message = fmt.Sprintf("Downloading from Internet Archive (%d of %d)...", i+1, len(files))
			}
			s.App.LogStatus(gameName, "Processing", message)
			// The sheet names its tracks, so they keep their own names here.
			dest := filepath.Join(dir, path.Base(file))
			var err error
			if entry.Archive != "" {
				// archive.org unpacks this file while sending it, which a debrid
				// service cannot cache.
				err = s.Download.DownloadWithProgress(entry.DownloadURL(file), dest, gameName, app.IADownloadBase)
			} else {
				err = s.downloadIAOrDebrid(entry.DownloadURL(file), dest, gameName, entry.Restricted)
			}
			if err != nil {
				s.App.LogStatus(gameName, "Error", fmt.Sprintf("Download: %v", err))
				return
			}
		}
	}
	var got int64
	for _, file := range files {
		if st, err := os.Stat(filepath.Join(dir, path.Base(file))); err == nil {
			got += st.Size()
		}
	}
	// Files from inside an archive come without a length, so a short one would
	// otherwise pass as complete.
	if entry.Archive != "" && entry.Size > 0 && got != entry.Size {
		s.App.LogStatus(gameName, "Error", fmt.Sprintf("Download: archive.org sent %d of %d bytes; try again", got, entry.Size))
		return
	}
	for _, file := range files {
		s.keepOriginal(gameName, filepath.Join(dir, path.Base(file)), path.Base(file))
	}
	if len(files) > 1 {
		s.sendToSalvia(gameName, safeName, folder, xboxConn.IP, "", dir)
		return
	}
	s.sendToSalvia(gameName, safeName, folder, xboxConn.IP, filepath.Join(dir, path.Base(entry.Path)), "")
}

// sendToSalvia puts a downloaded game in its system's folder. The game is
// either one file, or a folder of files that belong together (gameDir).
//
// A file Salvia plays as it is goes over unchanged, zips of cartridge games
// included. Other archives are unpacked first, disc games into a folder per
// game.
func (s *Service) sendToSalvia(gameName, safeName string, folder app.SalviaFolder, ip, file, gameDir string) {
	dest := path.Join(app.SalviaRoot(ip), folder.Folder)
	var uploads []transfer.Upload
	ext := strings.ToLower(filepath.Ext(file))
	isArchive := ext == ".zip" || ext == ".7z" || ext == ".rar"
	if file != "" && folder.Plays(strings.TrimPrefix(ext, ".")) && !(isArchive && folder.Disc) {
		uploads = []transfer.Upload{{Local: file, Remote: dest + "/" + salviaFileName(filepath.Base(file))}}
	} else {
		// DOS and ScummVM games are a folder of files, like disc games.
		ownFolder := folder.Disc || gameDir != "" || folder.Folder == "dos" || folder.Folder == "scummvm"
		if gameDir == "" {
			s.App.LogStatus(gameName, "Processing", "Extracting...")
			gameDir = filepath.Join(s.App.ToolsDir, "Temp", safeName+"_salvia")
			os.RemoveAll(gameDir)
			defer os.RemoveAll(gameDir)
			if err := utils.ExtractArchive(file, gameDir); err != nil {
				s.App.LogStatus(gameName, "Error", fmt.Sprintf("Extract: %v", err))
				return
			}
		}
		files := findROMFiles(gameDir)
		if len(files) == 0 {
			s.App.LogStatus(gameName, "Error", "No game files found in the archive")
			return
		}
		if !ownFolder {
			if files = playable(folder, files); len(files) == 0 {
				s.App.LogStatus(gameName, "Error", "Nothing in the archive that "+folder.Name+" can play")
				return
			}
		}
		target := dest
		if ownFolder {
			target = dest + "/" + salviaFileName(safeName)
		}
		names, err := salviaRemoteNames(gameDir, files)
		if err != nil {
			s.App.LogStatus(gameName, "Error", fmt.Sprintf("Prepare files: %v", err))
			return
		}
		if !ownFolder {
			flattenNames(names)
		}
		for _, f := range files {
			uploads = append(uploads, transfer.Upload{Local: f, Remote: target + "/" + names[f]})
		}
	}

	s.App.LogStatus(gameName, "Processing", "Sending to Salvia...")
	if err := s.FTP.UploadFiles(ip, uploads, gameName); err != nil {
		s.App.LogStatus(gameName, "Error", fmt.Sprintf("Transfer: %v", err))
		return
	}
	for _, u := range uploads {
		var size int64
		if info, err := os.Stat(u.Local); err == nil {
			size = info.Size()
		}
		app.NotifyXboxPathWritten(ip, u.Remote, false, size)
	}
	s.App.LogStatus(gameName, "Ready", "In Salvia ("+folder.Name+")")
	s.App.Logf("=== Complete (Salvia): %s -> %s ===", gameName, dest)
}

// playable keeps the files Salvia opens for this system.
func playable(folder app.SalviaFolder, files []string) (out []string) {
	for _, f := range files {
		if folder.Plays(strings.TrimPrefix(filepath.Ext(f), ".")) {
			out = append(out, f)
		}
	}
	return out
}

// flattenNames drops the archive's own folders, unless two files would then
// have the same name.
func flattenNames(names map[string]string) {
	seen := map[string]bool{}
	for _, n := range names {
		key := strings.ToLower(path.Base(n))
		if seen[key] {
			return
		}
		seen[key] = true
	}
	for f, n := range names {
		names[f] = path.Base(n)
	}
}
