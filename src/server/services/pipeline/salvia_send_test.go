package pipeline

import (
	"testing"

	"godsend/app"
)

func TestSalviaPlayableAndFlatten(t *testing.T) {
	doom, _ := app.SalviaFolderByName("prboom")
	got := playable(doom, []string{"/t/set/README.html", "/t/set/a.WAD", "/t/set/b.wad"})
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	names := map[string]string{"1": "set/a.WAD", "2": "set/b.wad"}
	flattenNames(names)
	if names["1"] != "a.WAD" || names["2"] != "b.wad" {
		t.Errorf("got %v", names)
	}
	clash := map[string]string{"1": "x/pak0.pak", "2": "y/PAK0.PAK"}
	flattenNames(clash)
	if clash["1"] != "x/pak0.pak" {
		t.Errorf("clash was flattened: %v", clash)
	}
}
