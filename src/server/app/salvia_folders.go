// salvia_folders.go - the systems Salvia plays, for links the user adds.
package app

import "strings"

// SalviaIAPrefix starts the platform key of a system's Internet Archive list:
// "salvia_ia_" plus its folder with "/" as "-".
const SalviaIAPrefix = "salvia_ia_"

// SalviaFolder is one system folder under Salvia's roms folder.
type SalviaFolder struct {
	Folder     string
	Name       string
	Extensions string // what Salvia plays there; same as web/src/salvia.tsx
	Disc       bool   // archives are unpacked into a folder per game
}

const (
	salviaAmiga  = "adf adz dms fdi raw ipf hdf hdz lha slave info cue ccd nrg mds iso chd uae m3u zip 7z"
	salviaAtari8 = "xfd atr dcm cas bin a52 zip atx car rom com xex m3u"
)

var SalviaFolders = []SalviaFolder{
	{"3do", "3DO", "iso bin cue chd", true},
	{"amiga500", "Amiga 500", salviaAmiga, false},
	{"amiga1200", "Amiga 1200", salviaAmiga, false},
	{"amigacd32", "Amiga CD32", salviaAmiga, true},
	{"fbneo", "Arcade (FBNeo)", "zip 7z cue ccd chd", false},
	{"mame2003/roms", "Arcade (MAME 2003 Plus)", "zip chd", false},
	{"atari2600", "Atari 2600", "a26 bin mvz zip", false},
	{"atari5200", "Atari 5200", salviaAtari8, false},
	{"atari800", "Atari 8-bit", salviaAtari8, false},
	{"atarilynx", "Atari Lynx", "lnx lyx bll o zip", false},
	{"c64", "Commodore 64", "d64 t64 x64 p00 lnx lyx zip prg m3u", false},
	{"prboom", "Doom", "wad", false},
	{"gb", "Game Boy / Color", "zip gb gbc dmg", false},
	{"gba", "Game Boy Advance", "gba zip", false},
	{"gg", "Game Gear", "gg zip", false},
	{"genesis", "Genesis / Mega Drive", "m3u mdx md smd gen sgd 68k bin zip", false},
	{"sms", "Master System / SG-1000", "sms bms sg zip", false},
	{"dos", "MS-DOS", "zip dosz exe com bat iso chd cue ins img ima vhd jrc m3u m3u8 conf", false},
	{"msx", "MSX (FBNeo)", "zip", false},
	{"msx2", "MSX / MSX2 (blueMSX)", "zip rom ri mx1 mx2 dsk col sg sc sf cas m3u", false},
	{"fbneo/neocd", "Neo Geo CD", "cue ccd chd bin iso", true},
	{"ngp", "Neo Geo Pocket (FBNeo)", "zip", false},
	{"ngp-beetle", "Neo Geo Pocket (Beetle)", "zip ngp ngc ngpc npc", false},
	{"nes", "NES / Famicom", "nes fds unf unif zip", false},
	{"n64", "Nintendo 64", "zip n64 z64", false},
	{"cannonball", "OutRun (Cannonball)", "game", false},
	{"pce", "PC Engine / TurboGrafx-16", "zip pce", false},
	{"pcecd", "PC Engine CD", "zip pce chd cue ccd toc m3u bin iso", true},
	{"pcfx", "PC-FX / SuperGrafx", "zip pce sgx", false},
	{"psx", "PlayStation", "iso chd bin cue m3u img mdf pbp cbn", true},
	{"quake", "Quake", "pak", false},
	{"scummvm", "ScummVM", "scummvm svm", false},
	{"saturn", "Saturn", "iso bin cue m3u chd", true},
	{"sega32x", "Sega 32X", "32x zip", false},
	{"megacd", "Sega CD", "m3u bin cue iso chd zip", true},
	{"x68000", "Sharp X68000", "dim img d88 88d hdm dup 2hd xdf hdf cmd m3u", false},
	{"snes", "SNES / Super Famicom", "zip sfc smc fig gd3 gd7 dx2 bsx swc", false},
	{"virtualboy", "Virtual Boy", "zip vb vboy bin", false},
	{"wonderswan", "WonderSwan", "zip ws wsc", false},
	{"spectrum", "ZX Spectrum (FBNeo)", "zip", false},
}

// Platform is the folder's Internet Archive platform key.
func (f SalviaFolder) Platform() string {
	return SalviaIAPrefix + strings.ReplaceAll(f.Folder, "/", "-")
}

// Plays reports whether Salvia opens files with this extension (no dot).
func (f SalviaFolder) Plays(ext string) bool {
	for _, e := range strings.Fields(f.Extensions) {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

func SalviaFolderByName(folder string) (SalviaFolder, bool) {
	for _, f := range SalviaFolders {
		if strings.EqualFold(f.Folder, folder) {
			return f, true
		}
	}
	return SalviaFolder{}, false
}

func SalviaFolderByPlatform(platform string) (SalviaFolder, bool) {
	for _, f := range SalviaFolders {
		if f.Platform() == platform {
			return f, true
		}
	}
	return SalviaFolder{}, false
}
