package http

import (
	"strings"
	"testing"

	"godsend/app"
	"godsend/infrastructure/transfer"
)

func TestGameDirectoryPath(t *testing.T) {
	ok := []struct{ drive, dir, tid, want string }{
		{"Hdd1", `\Content\0000000000000000\4D5307E6\00007000`, "4D5307E6", "/Hdd1/Content/0000000000000000/4D5307E6/00007000"},
		{"Usb0:", `\content\0000000000000000\584111f7\000d0000\`, "584111F7", "/Usb0/content/0000000000000000/584111f7/000d0000"},
		{"Hdd1", `\Games\Halo 3`, "4D5307E6", "/Hdd1/Games/Halo 3"},
	}
	for _, c := range ok {
		got, err := gameDirectoryPath(c.drive, c.dir, c.tid)
		if err != nil || got != c.want {
			t.Errorf("%q: got %q, %v; want %q", c.dir, got, err, c.want)
		}
	}
	bad := []struct{ drive, dir, tid string }{
		{"", `\Content\0000000000000000\4D5307E6\00007000`, "4D5307E6"},
		{"Hdd1", `\Games`, "4D5307E6"},
		{"Hdd1", `\Content`, "4D5307E6"},
		{"Hdd1", `\Content\0000000000000000`, "4D5307E6"},
		{"Hdd1", `\Content\0000000000000000\4D5307E6`, "4D5307E6"},
		{"Hdd1", `\Content\0000000000000000\AAAAAAAA\00007000`, "4D5307E6"},
		{"Hdd1", `\Content\E0002FF78DFBDE7B\4D5307E6\00000001`, "4D5307E6"},
		{"Hdd1", `\Games\..\..`, "4D5307E6"},
		{"Hd/d1", `\Games\X`, "4D5307E6"},
	}
	for _, c := range bad {
		if got, err := gameDirectoryPath(c.drive, c.dir, c.tid); err == nil {
			t.Errorf("%q on %q should be refused, got %q", c.dir, c.drive, got)
		}
	}
}

func TestDeleteXboxGameRemovesGameDLCAndUpdatesOnly(t *testing.T) {
	tree := map[string][]transfer.DirEntry{
		"/Hdd1/Content/0000000000000000":          {{Name: "4D5307E6", Type: "dir"}},
		"/Hdd1/Content/0000000000000000/4D5307E6": {{Name: "00007000", Type: "dir"}, {Name: "00000002", Type: "dir"}, {Name: "000b0000", Type: "dir"}},
		"/Usb0/Content/0000000000000000/4D5307E6": {{Name: "00000002", Type: "dir"}, {Name: "00009000", Type: "dir"}},
	}
	var removed []string
	oldList, oldRemove, oldDrives, oldRescan := gameDeleteList, gameDeleteRemove, gameDeleteDrives, gameDeleteRescan
	defer func() { gameDeleteList, gameDeleteRemove, gameDeleteDrives, gameDeleteRescan = oldList, oldRemove, oldDrives, oldRescan }()
	gameDeleteRescan = func(*Deps, string, string, string) {}
	gameDeleteList = func(_ *Deps, _ string, p string) ([]transfer.DirEntry, error) {
		e, ok := tree[p]
		if !ok {
			return nil, errFake
		}
		return e, nil
	}
	gameDeleteRemove = func(_ *Deps, _ string, p string) error {
		removed = append(removed, p)
		parent, leaf := p[:strings.LastIndex(p, "/")], p[strings.LastIndex(p, "/")+1:]
		var keep []transfer.DirEntry
		for _, e := range tree[parent] {
			if !strings.EqualFold(e.Name, leaf) {
				keep = append(keep, e)
			}
		}
		tree[parent] = keep
		delete(tree, p)
		return nil
	}
	gameDeleteDrives = func(*Deps, string) ([]string, error) { return []string{"Hdd1:", "Usb0:"}, nil }

	d := &Deps{}
	res := d.deleteXboxGame(gameDeleteRequest{IP: "10.0.0.20", Drive: "Hdd1", Directory: `\Content\0000000000000000\4D5307E6\00007000`, TitleID: "4d5307e6"})
	if !res.OK {
		t.Fatalf("not ok: %+v", res)
	}
	want := []string{
		"/Hdd1/Content/0000000000000000/4D5307E6/00007000",
		"/Hdd1/Content/0000000000000000/4D5307E6/00000002",
		"/Hdd1/Content/0000000000000000/4D5307E6/000b0000",
		"/Hdd1/Content/0000000000000000/4D5307E6", // empty now
		"/Usb0/Content/0000000000000000/4D5307E6/00000002",
	}
	if strings.Join(removed, "\n") != strings.Join(want, "\n") {
		t.Fatalf("removed:\n%s\nwant:\n%s", strings.Join(removed, "\n"), strings.Join(want, "\n"))
	}
	if _, still := tree["/Usb0/Content/0000000000000000/4D5307E6"]; !still {
		t.Fatal("Usb0 title folder holds an avatar item and must stay")
	}
}

type fakeErr struct{}

func (fakeErr) Error() string { return "550 no such directory" }

var errFake = fakeErr{}

func TestGameTombstonesClearOnTransfer(t *testing.T) {
	d := &Deps{App: &app.App{ToolsDir: t.TempDir()}}
	d.addGameTombstone(gameTombstone{IP: "10.0.0.20", Drive: "Hdd1", Directory: normalizeGameDirectory(`\Content\0000000000000000\454109F9\00007000`), TitleID: "454109F9", DeletedAt: 10})
	d.addGameTombstone(gameTombstone{IP: "10.0.0.20", Drive: "Hdd1", Directory: "content/0000000000000000/55530888/00007000", TitleID: "55530888", DeletedAt: 11})
	if got := d.readGameTombstones(); len(got) != 2 || got[0].Directory != "content/0000000000000000/454109f9/00007000" {
		t.Fatalf("tombstones: %+v", got)
	}
	d.clearGameTombstones("10.0.0.20", "454109f9")
	if got := d.readGameTombstones(); len(got) != 1 || got[0].TitleID != "55530888" {
		t.Fatalf("after clear: %+v", got)
	}
}
