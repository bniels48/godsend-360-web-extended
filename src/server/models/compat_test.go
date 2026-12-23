package models

import "testing"

// GTA V's Disc 1 "Install" disc has no default.xex to read a TitleID from
// (see GODSend-360 issue #4), so the name-based fallback is the only way
// Content install can resolve where to put the extracted files on the Xbox.
func TestGuessTitleIDFromMultiDiscName_GTAV(t *testing.T) {
	cases := []struct {
		name string
		want uint32
	}{
		{"Grand Theft Auto V (World) (Disc 1) (Install)", 0x545408A7},
		{"GTA V (USA) (Disc1)", 0x545408A7},
		{"GTA V [DVD1]", 0x545408A7},
		{"Grand Theft Auto V (World) (Disc 2) (Play)", 0}, // Disc 2 has its own xex
		// Must NOT collide with unrelated GTA titles that share the "V" prefix.
		{"Grand Theft Auto Vice City (USA) (Disc 1)", 0},
		{"Grand Theft Auto Vice City & San Andreas Double Pack (Disc 1)", 0},
	}
	for _, c := range cases {
		if got := GuessTitleIDFromMultiDiscName(c.name); got != c.want {
			t.Errorf("GuessTitleIDFromMultiDiscName(%q) = %08X, want %08X", c.name, got, c.want)
		}
	}
}

func TestIsNoExecutableInstallDiscName(t *testing.T) {
	if !IsNoExecutableInstallDiscName("Grand Theft Auto V (World) (Disc 1) (Install)") {
		t.Error("expected GTA V Disc 1 to match")
	}
	if IsNoExecutableInstallDiscName("Grand Theft Auto Vice City (USA) (Disc 1)") {
		t.Error("Vice City must not match the GTA V pattern")
	}
	if IsNoExecutableInstallDiscName("Grand Theft Auto V (World) (Disc 2) (Play)") {
		t.Error("GTA V Disc 2 has its own executable and must not match")
	}
}

// DiscCompat's disc<=1 shortcut only applies to games whose Disc 1 boots
// normally. GTA V's real Disc 2 ("Play" disc) needs an explicit table row
// or it silently falls back to the generic "content" default, which would
// tell the user to install the bootable disc as Content instead of GOD.
func TestDiscCompat_GTAVDisc2IsGOD(t *testing.T) {
	rec := DiscCompat(0x545408A7, 2)
	if rec.InstallType != "god" {
		t.Errorf("DiscCompat(GTA V, disc 2) = %q, want %q", rec.InstallType, "god")
	}
}

// Names as they appear in the Redump catalog.
func TestDiscFromName(t *testing.T) {
	cases := []struct {
		name, want string
		number     int
	}{
		{"Call of Duty - Advanced Warfare (USA, Europe) (En,Fr,De,Es,It,Pl,Ru) (Install Disc)", "content", 0},
		{"Call of Duty - Advanced Warfare (Japan) (Game Disc) (Jimakuban)", "god", 0},
		{"Call of Duty - Ghosts (USA, Europe) (Disc 1) (Game Disc)", "god", 1},
		{"Forza Motorsport 4 (USA) (Disc 2) (Content Install Disc) (Rev 1)", "content", 2},
		{"Forza Motorsport 4 (USA) (Disc 1) (Play Disc)", "god", 1},
		{"Alien - Isolation (USA, Europe) (Disc 1) (Installation Disc)", "content", 1},
		{"Grand Theft Auto V (Japan) (Disc 1) (Install)", "content", 1},
		{"Grand Theft Auto V (Japan) (Disc 2) (Play)", "god", 2},
		{"Some Game (USA) (Disc 1) (DLC Installer)", "content", 1},
		{"Dragon Age - Origins - Ultimate Edition (Germany) (Disc 2) (Zusaetzliche Inhaltspacks Installations-Disc)", "content", 2},
		{"Borderlands 2 - Add-On Installation Disc (USA)", "content", 0},
		{"Borderlands - Game of the Year Edition (USA) (Add-On Content Disc)", "content", 0},
		{"Borderlands 2 - Game of the Year Edition (USA) (Add-On Disc)", "content", 0},
		{"Battlefield 3 (USA) (Disc 2) (Single-Player Campaign)", "god", 2},
		{"Max Payne 3 (USA) (Disc 2) (Single Player Disc 2)", "god", 2},
		{"Assassin's Creed III (USA) (Disc 2) (Multiplayer)", "god", 2},
		{"Battlefield Hardline (World) (Disc 1) (Install-Multiplayer)", "", 1},
		{"Batman - Arkham City - Game of the Year Edition (USA, Europe) (Disc 2)", "", 2},
		{"Mass Effect (USA) (Bonus Content Disc)", "", 0},
		{"Official Xbox Magazine Game Disc 65 (USA)", "", 0},
		{"Halo 3 (USA)", "", 0},
	}
	for _, c := range cases {
		rec, number, ok := DiscFromName(c.name)
		if rec.InstallType != c.want || number != c.number || ok != (c.want != "") {
			t.Errorf("DiscFromName(%q) = %q %d %v, want %q %d", c.name, rec.InstallType, number, ok, c.want, c.number)
		}
	}
}
