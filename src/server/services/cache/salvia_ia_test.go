package cache

import (
	"strings"
	"testing"

	"godsend/app"
)

func TestParseSalviaIALinks(t *testing.T) {
	got, err := ParseSalviaIALinks("https://archive.org/details/item-one, archive.org/download/item_two/Some%20Folder/,\nitem.three,https://archive.org/details/item-one/,https://archive.org/download/x/Game%20%28USA%29.zip")
	want := []SalviaIALink{{"item-one", ""}, {"item_two", "Some Folder"}, {"item.three", ""}, {"x", "Game (USA).zip"}}
	if err != nil || len(got) != len(want) {
		t.Fatalf("got %+v %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v want %+v", i, got[i], want[i])
		}
	}
	for _, bad := range []string{"https://example.com/details/x", "https://archive.org/search?query=x", "https://archive.org.evil.com/details/x", "https://archive.org/download/x/../y", "https://archive.org/download/x/set.zip/", "https://archive.org/download/x/set.zip/a.nes", "archive.org"} {
		if l, err := ParseSalviaIALinks(bad); err == nil {
			t.Errorf("%s accepted as %+v", bad, l)
		}
	}
	if l, err := ParseSalviaIALinks(" , \n"); err != nil || len(l) != 0 {
		t.Errorf("empty: %v %v", l, err)
	}
}

func files(names ...string) (out []iaFile) {
	for _, n := range names {
		out = append(out, iaFile{Name: n, Source: "original", Size: []byte(`"10"`)})
	}
	return
}

func names(e []SalviaIAEntry) string {
	var out []string
	for _, x := range e {
		out = append(out, x.Name)
	}
	return strings.Join(out, "|")
}

func TestSalviaIAEntries(t *testing.T) {
	psx, _ := app.SalviaFolderByName("psx")
	snes, _ := app.SalviaFolderByName("snes")
	in := files("d/Game.cue", "d/Game (Track 1).bin", "d/Game 2.cue", "d/Game 2.bin", "d/Other.chd", "Zipped.7z", "cover.jpg", "Lonely.cue", "list.m3u")
	in = append(in, iaFile{Name: "x_archive.torrent", Source: "metadata"}, iaFile{Name: "Derived.zip", Source: "derivative"})
	got := salviaIAEntries(psx, SalviaIALink{Item: "i"}, in, true)
	if names(got) != "Zipped|Game 2|Game|Other" {
		t.Fatalf("got %s", names(got))
	}
	for _, e := range got {
		if e.Name == "Game" && (len(e.Extras) != 1 || e.Extras[0] != "d/Game (Track 1).bin" || e.Size != 20 || !e.Restricted) {
			t.Errorf("Game: %+v", e)
		}
	}
	if got := salviaIAEntries(psx, SalviaIALink{"i", "d"}, in, false); names(got) != "Game 2|Game|Other" {
		t.Errorf("folder link: %s", names(got))
	}
	if got := salviaIAEntries(snes, SalviaIALink{Item: "i"}, files("a.sfc", "a.zip", "b.nes", "sub/a.zip"), false); len(got) != 3 {
		t.Errorf("snes: %+v", got)
	} else {
		nameSalviaEntries(got)
		if names(got) != "a [i]|a [sfc]|a [zip]" {
			t.Errorf("same names: %s", names(got))
		}
	}
	if u := (SalviaIAEntry{Item: "i"}).DownloadURL("a b/c#1.zip"); u != "https://archive.org/download/i/a%20b/c%231.zip" {
		t.Error(u)
	}
}
