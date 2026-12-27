// salvia.go - Minerva downloads for Salvia, the libretro frontend on the Xbox 360.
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
	root := app.SalviaRoot(xboxConn.IP)
	if root == "" {
		s.App.LogStatus(gameName, "Error", "Salvia's roms folder is not known; open Salvia Management once")
		return
	}
	dest := path.Join(root, src.Folder)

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

	var uploads []transfer.Upload
	if !src.Disc && strings.EqualFold(filepath.Ext(archivePath), ".zip") {
		uploads = []transfer.Upload{{Local: archivePath, Remote: dest + "/" + salviaFileName(filepath.Base(archivePath))}}
	} else {
		s.App.LogStatus(gameName, "Processing", "Extracting...")
		extDir := filepath.Join(s.App.ToolsDir, "Temp", safeName+"_salvia")
		os.RemoveAll(extDir)
		defer os.RemoveAll(extDir)
		if err := utils.ExtractArchive(archivePath, extDir); err != nil {
			s.App.LogStatus(gameName, "Error", fmt.Sprintf("Extract: %v", err))
			return
		}
		files := findROMFiles(extDir)
		if len(files) == 0 {
			s.App.LogStatus(gameName, "Error", "No game files found in the Minerva archive")
			return
		}
		target := dest
		if src.Disc {
			target = dest + "/" + salviaFileName(safeName)
		}
		names, err := salviaRemoteNames(extDir, files)
		if err != nil {
			s.App.LogStatus(gameName, "Error", fmt.Sprintf("Prepare files: %v", err))
			return
		}
		for _, f := range files {
			uploads = append(uploads, transfer.Upload{Local: f, Remote: target + "/" + names[f]})
		}
	}

	s.App.LogStatus(gameName, "Processing", "Sending to Salvia...")
	if err := s.FTP.UploadFiles(xboxConn.IP, uploads, gameName); err != nil {
		s.App.LogStatus(gameName, "Error", fmt.Sprintf("Transfer: %v", err))
		return
	}
	for _, u := range uploads {
		var size int64
		if info, err := os.Stat(u.Local); err == nil {
			size = info.Size()
		}
		app.NotifyXboxPathWritten(xboxConn.IP, u.Remote, false, size)
	}
	s.App.LogStatus(gameName, "Ready", "In Salvia ("+src.Name+")")
	s.App.Logf("=== Complete (Minerva Salvia): %s -> %s ===", gameName, dest)
}
