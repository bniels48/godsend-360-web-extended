package cache

import (
	"strings"
	"testing"

	"godsend/app"
)

func TestParseSalviaIALinks(t *testing.T) {
	got, err := ParseSalviaIALinks("https://archive.org/details/item-one, archive.org/download/item_two/Some%20Folder/,\nitem.three,https://archive.org/details/item-one/,https://archive.org/download/x/Game%20%28USA%29.zip, https://archive.org/download/x/a/set.7z/, https://archive.org/download/x/set.zip/NES/U/ https://archive.org/download/x/set.zip/NES%2Fa.nes")
	want := []SalviaIALink{
		{Item: "item-one"}, {Item: "item_two", Path: "Some Folder"}, {Item: "item.three"}, {Item: "x", Path: "Game (USA).zip"},
		{Item: "x", Path: "a/set.7z", Open: true}, {Item: "x", Path: "set.zip", Open: true, Inner: "NES/U"}, {Item: "x", Path: "set.zip", Open: true, Inner: "NES/a.nes"},
	}
	if err != nil || len(got) != len(want) {
		t.Fatalf("got %+v %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v want %+v", i, got[i], want[i])
		}
	}
	for _, bad := range []string{"https://example.com/details/x", "https://archive.org/search?query=x", "https://archive.org.evil.com/details/x", "https://archive.org/download/x/../y", "archive.org"} {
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
	if got := salviaIAEntries(psx, SalviaIALink{Item: "i", Path: "d"}, in, false); names(got) != "Game 2|Game|Other" {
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
	if u := (SalviaIAEntry{Item: "i", Archive: "d/s.zip"}).DownloadURL("x/a & b.nes"); u != "https://archive.org/download/i/d/s.zip/x%2Fa%20%26%20b.nes" {
		t.Error(u)
	}
}

func TestParseIAListing(t *testing.T) {
	page := `<table class="archext">
<caption>listing of s.zip</caption>
<tr><th>file<th>as jpg<th>timestamp<th>size</tr>
<tr><td>NES/<td><td>2017-03-15 02:24<td id="size"></tr>
<tr><td><a href="//archive.org/download/i/s.zip/NES%2FA%20%26%20B%20%28USA%29.nes">NES/A &amp; B (USA).nes</a><td><td>2017-03-15 02:24<td id="size">40976</tr>
<tr><td><a href="//archive.org/download/i/s.zip/cover.jpg">cover.jpg</a><td><a href="x">jpg</a><td>2017<td id="size">12</tr>
<tr><td><a href="//archive.org/download/i/s.zip/__MACOSX%2F._a.nes">x</a><td><td>2017<td id="size">1</tr>
</table>`
	got, err := parseIAListing(page)
	if err != nil || len(got) != 2 || got[0].Name != "NES/A & B (USA).nes" || got[0].bytes() != 40976 || got[1].bytes() != 12 {
		t.Errorf("got %+v %v", got, err)
	}
	if _, err := parseIAListing("<html>error</html>"); err == nil {
		t.Error("a page without a listing was accepted")
	}
}

func TestSalviaGameCount(t *testing.T) {
	for want, list := range map[int][]string{
		1: {"Game (Disk 1 of 2)", "Game (Disk 2 of 2)", "Game Disk 3"},
		2: {"Game (USA)", "Game (Japan)"},
		3: {"Mega Man", "Mega Man 2", "Partition 2"},
	} {
		var e []SalviaIAEntry
		for _, n := range list {
			e = append(e, SalviaIAEntry{Name: n})
		}
		if got := salviaGameCount(e); got != want {
			t.Errorf("%v: got %d want %d", list, got, want)
		}
	}
}

func TestFix7zInner(t *testing.T) {
	in := files("My Set/a b.nes", "My Set/c.nes", "Other/x.nes")
	for inner, want := range map[string]string{"Set": "My Set", "Set/a b.nes": "My Set/a b.nes", "Other": "Other", "none": "none"} {
		if got := fix7zInner(in, inner); got != want {
			t.Errorf("%s: got %s want %s", inner, got, want)
		}
	}
}
