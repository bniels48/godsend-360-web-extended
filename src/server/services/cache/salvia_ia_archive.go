// salvia_ia_archive.go - games inside archives on archive.org, which lists an
// archive's contents and serves single files from it.
package cache

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"godsend/app"
	"godsend/infrastructure/download"
)

const (
	// Items with more archives than this have one per game, so they are not
	// opened. A link to an archive opens it whatever the item holds.
	salviaMaxOpen     = 20
	iaListingTimeout  = 3 * time.Minute
	iaListingMaxBytes = 128 << 20
)

// Systems whose games are folders of files: only archives inside an archive
// are games of their own.
var salviaFolderGames = map[string]bool{"dos": true, "scummvm": true, "quake": true, "cannonball": true}

func hasFile(files []iaFile, name string) bool {
	for _, f := range files {
		if f.Name == name {
			return true
		}
	}
	return false
}

// openSalviaArchives replaces archives that hold several games by those games.
func (s *IAService) openSalviaArchives(f app.SalviaFolder, entries []SalviaIAEntry) []SalviaIAEntry {
	var archives []int
	for i, e := range entries {
		if archiveExts["."+extOf(e.Path)] {
			archives = append(archives, i)
		}
	}
	if len(archives) == 0 || len(archives) > salviaMaxOpen {
		return entries
	}
	inside := make([][]SalviaIAEntry, len(entries))
	var wg sync.WaitGroup
	for _, i := range archives {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := entries[i]
			games, err := s.salviaArchiveEntries(f, e.Item, e.Path, "", e.Restricted)
			if err != nil {
				s.App.Logf("SALVIA IA [%s]: %s/%s not opened: %v", f.Folder, e.Item, e.Path, err)
				return
			}
			if salviaGameCount(games) > 1 {
				inside[i] = games
			}
		}(i)
	}
	wg.Wait()
	var out []SalviaIAEntry
	for i, e := range entries {
		if inside[i] != nil {
			out = append(out, inside[i]...)
		} else {
			out = append(out, e)
		}
	}
	return out
}

var diskTagRe = regexp.MustCompile(`(?i)[\s_-]*[(\[]?\b(disk|disc|side|cd|tape|part)[\s_-]*([0-9]+|[a-d])\b(\s*of\s*[0-9]+)?[)\]]?`)

// salviaGameCount counts titles; the disks of one game are one title.
func salviaGameCount(entries []SalviaIAEntry) int {
	titles := map[string]bool{}
	for _, e := range entries {
		titles[strings.TrimSpace(diskTagRe.ReplaceAllString(strings.ToLower(e.Name), ""))] = true
	}
	return len(titles)
}

// salviaArchiveEntries lists the games in one archive, or in a folder of it.
func (s *IAService) salviaArchiveEntries(f app.SalviaFolder, item, archive, inner string, restricted bool) ([]SalviaIAEntry, error) {
	files, err := s.listIAArchive(item, archive)
	if err != nil {
		return nil, err
	}
	if inner != "" && strings.EqualFold(path.Ext(archive), ".7z") {
		inner = fix7zInner(files, inner)
	}
	var out []SalviaIAEntry
	for _, e := range salviaIAEntries(f, SalviaIALink{Item: item, Path: inner}, files, restricted) {
		if salviaFolderGames[f.Folder] && inner == "" && !archiveExts["."+extOf(e.Path)] && !strings.EqualFold(extOf(e.Path), "dosz") {
			continue
		}
		// On disc systems a lone .bin is more often game data than a disc.
		if ext := extOf(e.Path); f.Disc && inner == "" && ext != "iso" && salviaTracks[ext] {
			continue
		}
		e.Archive = archive
		out = append(out, e)
	}
	return out, nil
}

func (s *IAService) listIAArchive(item, archive string) ([]iaFile, error) {
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(IARetryBackoff[0])
		}
		var files []iaFile
		if files, err = s.listIAArchiveOnce(item, archive); err == nil {
			return files, nil
		}
	}
	return nil, err
}

func (s *IAService) listIAArchiveOnce(item, archive string) ([]iaFile, error) {
	IAFetchSem <- struct{}{}
	defer func() { <-IAFetchSem }()
	ctx, cancel := context.WithTimeout(context.Background(), iaListingTimeout)
	defer cancel()
	if strings.EqualFold(path.Ext(archive), ".7z") {
		list, err := download.List7z(ctx, s.App, iaFileURL(item, archive), app.IADownloadBase)
		if err != nil {
			return nil, err
		}
		var out []iaFile
		for _, f := range list {
			if !junkFile(f.Name) {
				out = append(out, iaFile{Name: f.Name, Source: "original", Size: []byte(strconv.FormatInt(f.Size, 10))})
			}
		}
		return out, nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", iaFileURL(item, archive)+"/", nil)
	if err != nil {
		return nil, err
	}
	s.App.ApplyArchiveOrgHeaders(req)
	resp, err := s.App.IAHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("archive.org could not list it (HTTP %d)", resp.StatusCode)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, iaListingMaxBytes))
	if err != nil {
		return nil, err
	}
	return parseIAListing(string(page))
}

// junkFile matches what macOS adds to archives.
func junkFile(name string) bool {
	return strings.HasPrefix(path.Base(name), "._") || strings.HasPrefix(name, "__MACOSX/")
}

// fix7zInner puts back the first word that archive.org's own pages drop from
// the names in a 7z, for links copied from there.
func fix7zInner(files []iaFile, inner string) string {
	fixed := ""
	for _, f := range files {
		if f.Name == inner || strings.HasPrefix(f.Name, inner+"/") {
			return inner
		}
		if _, rest, ok := strings.Cut(f.Name, " "); ok && fixed == "" && (rest == inner || strings.HasPrefix(rest, inner+"/")) {
			fixed = f.Name[:len(f.Name)-len(rest)] + inner
		}
	}
	if fixed != "" {
		return fixed
	}
	return inner
}

var iaListingRowRe = regexp.MustCompile(`<tr><td><a href="([^"]+)">[^\n]*?<td id="size">([0-9]*)`)

// parseIAListing reads the file table of archive.org's archive viewer. Each
// row links to the file, with its path inside the archive as the last segment.
func parseIAListing(page string) ([]iaFile, error) {
	start := strings.Index(page, `<table class="archext">`)
	if start < 0 || !strings.Contains(page[start:], "</table>") {
		return nil, fmt.Errorf("archive.org could not list it")
	}
	var out []iaFile
	for _, m := range iaListingRowRe.FindAllStringSubmatch(page[start:], -1) {
		href := html.UnescapeString(m[1])
		name, err := url.PathUnescape(href[strings.LastIndex(href, "/")+1:])
		if err != nil || name == "" || strings.HasSuffix(name, "/") || junkFile(name) {
			continue
		}
		out = append(out, iaFile{Name: name, Source: "original", Size: []byte(m[2])})
	}
	return out, nil
}
