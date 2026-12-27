package http

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"godsend/app"
	"godsend/infrastructure/transfer"
	"godsend/infrastructure/xboxfs"
)

type fakeSalviaFS struct {
	xboxfs.FS
	tree   map[string][]xboxfs.Entry
	fail   string
	closed *int
}

func (f fakeSalviaFS) List(p string) ([]xboxfs.Entry, error) {
	if p == f.fail {
		return nil, errors.New("LIST timed out")
	}
	e, ok := f.tree[p]
	if !ok {
		return nil, xboxfs.ErrNotExist
	}
	return e, nil
}
func (f fakeSalviaFS) Close() error { *f.closed++; return nil }

const testSalviaRoot = "/Hdd1/Emulators/Salvia/roms"

func TestSalviaLocate(t *testing.T) {
	cases := []struct {
		p, key, entry string
		deeper, ok    bool
	}{
		{testSalviaRoot + "/snes/Mario.zip", "roms/snes", "Mario.zip", false, true},
		{"/hdd1/emulators/salvia/ROMS/SNES", "roms/snes", "", false, true},
		{testSalviaRoot + "/psx/Game/disc.bin", "roms/psx", "Game", true, true},
		{testSalviaRoot + "/fbneo/neocd/Game/x.cue", "roms/fbneo/neocd", "Game", true, true},
		{testSalviaRoot + "/fbneo/sf2.zip", "roms/fbneo", "sf2.zip", false, true},
		{"/Hdd1/Emulators/Salvia/data/saves/Snes9x/Mario.srm", "data/saves/snes9x", "Mario.srm", false, true},
		{"/Hdd1/Emulators/Salvia/data/cheats", "data/cheats", "", false, true},
		{"/Hdd1/Emulators/Salvia/data/config/x.cfg", "", "", false, false},
		{"/Hdd1/Emulators/Salvia/romsold/x", "", "", false, false},
		{"/Usb0" + testSalviaRoot[5:] + "/snes/a.zip", "", "", false, false},
	}
	for _, c := range cases {
		key, entry, deeper, ok := salviaLocate(testSalviaRoot, c.p)
		if key != c.key || entry != c.entry || deeper != c.deeper || ok != c.ok {
			t.Errorf("%s: got %q %q %v %v", c.p, key, entry, deeper, ok)
		}
	}
}

func TestScanSalviaAll(t *testing.T) {
	dir := func(names ...string) (out []xboxfs.Entry) {
		for _, n := range names {
			out = append(out, xboxfs.Entry{Name: strings.TrimSuffix(n, "/"), Dir: strings.HasSuffix(n, "/"), Size: 5})
		}
		return
	}
	app := "/Hdd1/Emulators/Salvia"
	tree := map[string][]xboxfs.Entry{
		testSalviaRoot:                  dir("SNES/", "fbneo/", "nes/", "notes.txt"),
		testSalviaRoot + "/SNES":        dir("a.zip", "b.zip"),
		testSalviaRoot + "/nes":         {},
		testSalviaRoot + "/fbneo":       dir("sf2.zip", "neocd/"),
		testSalviaRoot + "/fbneo/neocd": dir("Game/"),
		app + "/data/saves":             dir("Snes9x/"),
		app + "/data/saves/Snes9x":      dir("a.srm"),
	}
	opened, closed := 0, 0
	fail := ""
	l := func() *salviaLister {
		return &salviaLister{open: func() (xboxfs.FS, error) { opened++; return fakeSalviaFS{tree: tree, fail: fail, closed: &closed}, nil }}
	}
	lister := l()
	got, err := scanSalviaAll(lister, testSalviaRoot)
	lister.close()
	if err != nil {
		t.Fatal(err)
	}
	for key, n := range map[string]int{"roms/snes": 2, "roms/nes": 0, "roms/fbneo": 2, "roms/fbneo/neocd": 1, "data/saves": 1, "data/saves/snes9x": 1} {
		if f, ok := got[key]; !ok || len(f.Entries) != n || f.Entries == nil {
			t.Errorf("%s: %v %+v", key, ok, f)
		}
	}
	if _, ok := got["data/states"]; ok || len(got) != 6 {
		t.Errorf("unexpected folders: %d", len(got))
	}
	if opened != closed {
		t.Errorf("sessions opened %d closed %d", opened, closed)
	}
	// A failed listing must not come back as an empty folder.
	fail = testSalviaRoot + "/SNES"
	if _, err := scanSalviaAll(l(), testSalviaRoot); err == nil {
		t.Error("a failed listing was accepted")
	}
	if _, err := scanSalviaAll(l(), "/Hdd1/Nope/roms"); !errors.Is(err, errSalviaRootMissing) {
		t.Errorf("missing root: %v", err)
	}
}

func TestSalviaIndexTracksChanges(t *testing.T) {
	ip := "10.9.9.9"
	app.SetSalviaRoot(ip, testSalviaRoot)
	d := &Deps{App: &app.App{ToolsDir: t.TempDir()}}
	d.saveSalviaIndex(salviaIndex{IP: ip, Root: testSalviaRoot, ScannedAt: 1, Folders: map[string]salviaFolder{
		"roms/snes": {Entries: []transfer.DirEntry{{Name: "a.zip", Type: "file", Size: 1}, {Name: "b.zip", Type: "file", Size: 2}}},
	}})
	names := func(key string) string {
		x, _ := d.loadSalviaIndex(ip, testSalviaRoot)
		f, ok := x.Folders[key]
		if !ok {
			return "-"
		}
		var out []string
		for _, e := range f.Entries {
			out = append(out, e.Name+":"+e.Type)
		}
		return strings.Join(out, ",")
	}
	expect := func(key, want string) {
		t.Helper()
		if got := names(key); got != want {
			t.Errorf("%s: got %q want %q", key, got, want)
		}
	}
	salvia := "/Hdd1/Emulators/Salvia"
	d.noteSalviaRemoved(ip, testSalviaRoot+"/snes/A.zip")
	expect("roms/snes", "b.zip:file")
	d.noteSalviaRenamed(ip, testSalviaRoot+"/snes/b.zip", testSalviaRoot+"/snes/c.zip")
	expect("roms/snes", "c.zip:file")
	d.noteSalviaWritten(app.XboxPathChange{IP: ip, Path: testSalviaRoot + "/psx/Game/1.bin", Size: 9})
	d.noteSalviaWritten(app.XboxPathChange{IP: ip, Path: testSalviaRoot + "/psx/Game/1.cue", Size: 9})
	expect("roms/psx", "Game:dir")
	d.noteSalviaRemoved(ip, testSalviaRoot+"/psx/Game/1.cue")
	expect("roms/psx", "Game:dir")
	d.noteSalviaWritten(app.XboxPathChange{IP: ip, Path: salvia + "/data/cheats/Snes9x/a.cht", Size: 9})
	expect("data/cheats", "Snes9x:dir")
	expect("data/cheats/snes9x", "a.cht:file")
	d.noteSalviaRemoved(ip, salvia+"/data/cheats/Snes9x")
	expect("data/cheats", "")
	expect("data/cheats/snes9x", "-")

	// The route leaves the folders out when the caller already has them.
	get := func(q string) (r salviaIndexResponse) {
		w := httptest.NewRecorder()
		d.handleWebUISalviaIndex(w, httptest.NewRequest("GET", "/webui/salvia/index?ip="+ip+q, nil))
		_ = json.Unmarshal(w.Body.Bytes(), &r)
		return
	}
	first := get("")
	if !first.Known || !first.Stale || len(first.Folders) == 0 {
		t.Fatalf("first read: %+v", first)
	}
	raw, _ := json.Marshal(first.Rev)
	if again := get("&rev=" + string(raw)); again.Folders != nil || again.Rev != first.Rev {
		t.Errorf("unchanged read sent the folders again")
	}
	if bad := get("&refresh=1&folder=../../x"); bad.OK {
		t.Error("bad folder accepted")
	}
}
