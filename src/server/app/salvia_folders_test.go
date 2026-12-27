package app

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The page and the server each hold the system list; they must agree.
func TestSalviaFoldersMatchThePage(t *testing.T) {
	src, err := os.ReadFile("../../../web/src/salvia.tsx")
	if err != nil {
		t.Skip("web sources not here")
	}
	alias := map[string]string{"amiga": salviaAmiga, "atari8": salviaAtari8}
	seen := 0
	for _, m := range regexp.MustCompile(`\{ folder: '([^']+)', name: '([^']+)', extensions: (?:'([^']+)'|(\w+)) \}`).FindAllStringSubmatch(string(src), -1) {
		seen++
		ext := m[3]
		if ext == "" {
			ext = alias[m[4]]
		}
		f, ok := SalviaFolderByName(m[1])
		if !ok || f.Name != m[2] || f.Extensions != ext {
			t.Errorf("%s: page has %q %q, server has %+v", m[1], m[2], ext, f)
		}
	}
	if seen != len(SalviaFolders) {
		t.Errorf("page lists %d systems, server %d", seen, len(SalviaFolders))
	}
	for _, s := range SalviaSources {
		f, ok := SalviaFolderByName(s.Folder)
		if !ok || f.Disc != s.Disc {
			t.Errorf("Minerva source %s: folder %s disc=%v does not match %+v", s.ID, s.Folder, s.Disc, f)
		}
		if strings.HasPrefix(s.Platform, SalviaIAPrefix) {
			t.Errorf("%s collides with the Internet Archive keys", s.Platform)
		}
	}
}
