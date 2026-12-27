// salvia_names.go - file names the Xbox 360's FATX drive accepts for the games
// sent to Salvia. No-Intro and Redump names often have commas, or run long.
package pipeline

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// fatxNameMax is the longest file or folder name FATX stores.
const fatxNameMax = 42

var (
	salviaTag     = regexp.MustCompile(`\s*(\([^()]*\)|\[[^\[\]]*\])\s*$`)
	salviaPartTag = regexp.MustCompile(`(?i)^\s*[(\[](disc|disk|track|side|tape|part)\b`)
	salviaVolume  = regexp.MustCompile(`\bVolume\b`)
)

// salviaFileName turns name into one FATX accepts: no reserved or non-ASCII
// characters and at most 42 long. A long name gives up its tags first, last
// one first, then the end of its title. Disc and track tags always stay, since
// they tell the files of one game apart. web/src/salviaName.ts does the same.
func salviaFileName(name string) string {
	ext := filepath.Ext(name)
	if len(ext) > 6 || strings.ContainsAny(ext, " ()[]") {
		ext = "" // "Vol. 2 (USA)" has no extension
	}
	stem := strings.TrimSpace(fatxChars(strings.TrimSuffix(name, ext)))
	ext = fatxChars(ext)
	limit := fatxNameMax - len(ext)

	if len(stem) > limit {
		var parts string // the tags that stay
		var tags []string
		for {
			tag := salviaTag.FindString(stem)
			if tag == "" || tag == stem {
				break
			}
			stem = stem[:len(stem)-len(tag)]
			if salviaPartTag.MatchString(tag) {
				parts = " " + strings.TrimSpace(tag) + parts
			} else {
				tags = append([]string{" " + strings.TrimSpace(tag)}, tags...)
			}
		}
		limit -= len(parts)
		if len(stem) > limit {
			stem = salviaVolume.ReplaceAllString(stem, "Vol")
		}
		if limit > 0 && len(stem) > limit {
			stem = stem[:limit]
		}
		for _, tag := range tags {
			if len(stem)+len(tag) > limit {
				break
			}
			stem += tag
		}
		stem = strings.TrimRight(stem, " -") + parts
	}
	stem = strings.TrimRight(stem, " .")
	if stem == "" {
		stem = "game"
	}
	return stem + ext
}

// fatxChars drops what FATX refuses. A slash or colon between words becomes a
// dash; accented letters keep their base letter where that is common.
func fatxChars(s string) string {
	s = fatxReplacer.Replace(s)
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || strings.ContainsRune("\"*+,/:;<=>?\\|`", r) {
			return -1
		}
		return r
	}, s)
}

var fatxReplacer = strings.NewReplacer(": ", " - ", "/", "-", " + ", " & ",
	"é", "e", "è", "e", "ê", "e", "É", "E", "á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a",
	"í", "i", "ï", "i", "î", "i", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ō", "o", "ø", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ū", "u", "ç", "c", "ñ", "n", "ß", "ss", "æ", "ae",
	"’", "'", "–", "-", "—", "-")

// salviaRemoteNames gives every file of a disc game its path on the Xbox, kept
// apart when two shorten to the same name, and rewrites the sheets (.cue,
// .m3u, .gdi) that list the other files by name so they still match.
func salviaRemoteNames(dir string, files []string) (map[string]string, error) {
	remote := make(map[string]string, len(files))
	renamed := map[string]string{} // old base name -> new
	taken := map[string]bool{}
	for _, f := range files {
		rel, err := filepath.Rel(dir, f)
		if err != nil {
			return nil, err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		for i := range parts {
			parts[i] = salviaFileName(parts[i])
		}
		base := parts[len(parts)-1]
		for n := 2; taken[strings.ToLower(strings.Join(parts, "/"))]; n++ {
			ext := filepath.Ext(base)
			mark := fmt.Sprintf("~%d", n)
			stem := strings.TrimSuffix(base, ext)
			if over := len(stem) + len(mark) + len(ext) - fatxNameMax; over > 0 {
				stem = stem[:len(stem)-over]
			}
			parts[len(parts)-1] = stem + mark + ext
		}
		path := strings.Join(parts, "/")
		taken[strings.ToLower(path)] = true
		remote[f] = path
		if old, now := filepath.Base(f), parts[len(parts)-1]; old != now {
			renamed[old] = now
		}
	}
	if len(renamed) == 0 {
		return remote, nil
	}
	for _, f := range files {
		switch strings.ToLower(filepath.Ext(f)) {
		case ".cue", ".m3u", ".gdi":
		default:
			continue
		}
		sheet, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(f, renameInSheet(sheet, renamed), 0644); err != nil {
			return nil, err
		}
	}
	return remote, nil
}

// renameInSheet replaces file names in a sheet, one line at a time: each line
// names at most one file, and one name can be the start of another.
func renameInSheet(sheet []byte, renamed map[string]string) []byte {
	lines := bytes.Split(sheet, []byte("\n"))
	for i, line := range lines {
		best := ""
		for old := range renamed {
			if len(old) > len(best) && bytes.Contains(line, []byte(old)) {
				best = old
			}
		}
		if best != "" {
			lines[i] = bytes.Replace(line, []byte(best), []byte(renamed[best]), 1)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}
