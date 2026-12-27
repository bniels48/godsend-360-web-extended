package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSalviaFileName(t *testing.T) {
	// web/src/salviaName.ts must give the same answers.
	for in, want := range map[string]string{
		"Paper Mario (USA).zip":                                     "Paper Mario (USA).zip",
		"Yoshi's Story (USA) (En,Ja).zip":                           "Yoshi's Story (USA) (EnJa).zip",
		"Midway's Greatest Arcade Hits - Volume 1 (USA).zip":        "Midway's Greatest Arcade Hits - Vol 1.zip",
		"Turok - Dinosaur Hunter (USA) (Rev 2).zip":                 "Turok - Dinosaur Hunter (USA) (Rev 2).zip",
		"Legend of Zelda, The - Majora's Mask (USA) (Rev 1).zip":    "Legend of Zelda The - Majora's Mask.zip",
		"Command & Conquer - Red Alert (USA) (Disc 1) (Allies).cue": "Command & Conquer - Red Alert (Disc 1).cue",
		"Final Fantasy VII (USA) (Disc 2)":                          "Final Fantasy VII (USA) (Disc 2)",
		"Twisted Metal 4 (USA) (Track 01).bin":                      "Twisted Metal 4 (USA) (Track 01).bin",
		"Dr. Mario 64 (USA)":                                        "Dr. Mario 64 (USA)",
		"Pokémon: What?.gb":                                         "Pokemon - What.gb",
		"Super Mario Bros. + Duck Hunt (USA).nes":                   "Super Mario Bros. & Duck Hunt (USA).nes",
		"???.zip": "game.zip",
		"Oddworld - Abe's Oddysee and More (USA) (Track 12).bin": "Oddworld - Abe's Oddysee an (Track 12).bin",
	} {
		got := salviaFileName(in)
		if got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
		if len(got) > fatxNameMax || strings.ContainsAny(got, "\"*+,/:;<=>?\\|") {
			t.Errorf("%q is not a FATX name", got)
		}
		if again := salviaFileName(got); again != got {
			t.Errorf("%q changes again to %q", got, again)
		}
	}
}

func TestSalviaRemoteNamesKeepsCueInStep(t *testing.T) {
	dir := t.TempDir()
	game := "Some Very Long PlayStation Game, The - Extra Subtitle (USA) (En,Fr)"
	var cue strings.Builder
	files := []string{filepath.Join(dir, game+".cue")}
	for _, n := range []string{"1", "2", "10"} {
		bin := game + " (Track " + n + ").bin"
		files = append(files, filepath.Join(dir, bin))
		if err := os.WriteFile(filepath.Join(dir, bin), []byte(n), 0644); err != nil {
			t.Fatal(err)
		}
		cue.WriteString("FILE \"" + bin + "\" BINARY\r\n  TRACK 01 AUDIO\r\n")
	}
	if err := os.WriteFile(files[0], []byte(cue.String()), 0644); err != nil {
		t.Fatal(err)
	}
	remote, err := salviaRemoteNames(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	sheet, _ := os.ReadFile(files[0])
	seen := map[string]bool{}
	for _, f := range files {
		name := remote[f]
		if len(name) > fatxNameMax || seen[name] {
			t.Errorf("bad or repeated name %q", name)
		}
		seen[name] = true
		if strings.HasSuffix(name, ".bin") && !strings.Contains(string(sheet), "FILE \""+name+"\" BINARY\r\n") {
			t.Errorf("the cue does not name %q:\n%s", name, sheet)
		}
	}
}

func TestSalviaRemoteNamesKeepsClashesApart(t *testing.T) {
	dir := t.TempDir()
	a := strings.Repeat("Long Title ", 5)
	remote, err := salviaRemoteNames(dir, []string{filepath.Join(dir, a+"One.bin"), filepath.Join(dir, a+"Two.bin")})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, name := range remote {
		if seen[name] || len(name) > fatxNameMax {
			t.Errorf("bad or repeated name %q", name)
		}
		seen[name] = true
	}
}
