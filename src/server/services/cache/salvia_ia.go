// salvia_ia.go - games for Salvia from Internet Archive links the user adds.
package cache

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"godsend/app"
)

// SalviaIALink is one place on archive.org: an item, or a folder or file in
// it. A link that goes into an archive ("set.zip/" or "set.zip/folder/") has
// the archive in Path and the rest in Inner.
type SalviaIALink struct {
	Item  string
	Path  string // "" for the whole item
	Open  bool   // the link goes into the archive at Path
	Inner string // "" for everything in the archive
}

var iaItemRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ParseSalviaIALinks reads links separated by commas (or spaces and new
// lines). It takes details, download and metadata links and bare item names.
func ParseSalviaIALinks(text string) ([]SalviaIALink, error) {
	var out []SalviaIALink
	seen := map[SalviaIALink]bool{}
	for _, raw := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' }) {
		link, err := parseSalviaIALink(raw)
		if err != nil {
			return nil, err
		}
		if !seen[link] {
			seen[link] = true
			out = append(out, link)
		}
	}
	return out, nil
}

func parseSalviaIALink(raw string) (SalviaIALink, error) {
	bad := func(why string) (SalviaIALink, error) { return SalviaIALink{}, fmt.Errorf("%s: %s", raw, why) }
	if iaItemRe.MatchString(raw) && !strings.EqualFold(raw, "archive.org") {
		return SalviaIALink{Item: raw}, nil
	}
	full := raw
	if !strings.Contains(full, "://") {
		full = "https://" + full
	}
	u, err := url.Parse(full)
	if err != nil {
		return bad("not a link")
	}
	host := strings.ToLower(u.Hostname())
	if host != "archive.org" && host != "www.archive.org" {
		return bad("not an archive.org link")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || (parts[0] != "details" && parts[0] != "download" && parts[0] != "metadata") || !iaItemRe.MatchString(parts[1]) {
		return bad("use a link to an item, like https://archive.org/details/item-name")
	}
	link := SalviaIALink{Item: parts[1]}
	if parts[0] != "metadata" {
		link.Path = strings.Join(parts[2:], "/")
	}
	for _, p := range parts[2:] {
		if p == ".." || p == "." {
			return bad("not a valid path")
		}
	}
	for i, p := range parts[2:] {
		last := i == len(parts)-3
		if parts[0] != "metadata" && archiveExts[strings.ToLower(path.Ext(p))] && (!last || strings.HasSuffix(u.Path, "/")) {
			link.Path, link.Open, link.Inner = strings.Join(parts[2:3+i], "/"), true, strings.Join(parts[3+i:], "/")
			break
		}
	}
	return link, nil
}

// SalviaIAEntry is one game: a file on archive.org, plus the track files a
// .cue or similar sheet needs.
type SalviaIAEntry struct {
	Name       string   `json:"name"`
	Item       string   `json:"item"`
	Archive    string   `json:"archive,omitempty"` // Path and Extras are inside this archive
	Path       string   `json:"path"`
	Extras     []string `json:"extras,omitempty"`
	Size       int64    `json:"size"`
	Restricted bool     `json:"restricted,omitempty"`
}

// DownloadURL is the archive.org address of a file in the entry's item.
func (e SalviaIAEntry) DownloadURL(file string) string {
	if e.Archive != "" {
		// archive.org unpacks single files; their path is one escaped segment.
		return iaFileURL(e.Item, e.Archive) + "/" + iaEscape(file)
	}
	return iaFileURL(e.Item, file)
}

// ArchiveURL is the address of the archive the entry is in.
func (e SalviaIAEntry) ArchiveURL() string { return iaFileURL(e.Item, e.Archive) }

func iaFileURL(item, file string) string {
	parts := strings.Split(file, "/")
	for i := range parts {
		parts[i] = iaEscape(parts[i])
	}
	return app.IADownloadBase + item + "/" + strings.Join(parts, "/")
}

// iaEscape also escapes "&" and "+", which archive.org would otherwise read as
// part of the query it redirects archive contents to.
func iaEscape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

type SalviaIAList struct {
	Links   string          `json:"links"`
	State   string          `json:"state"` // "none", "loading", "ready"
	Entries []SalviaIAEntry `json:"entries"`
	Errors  []string        `json:"errors,omitempty"` // links that gave nothing
	BuiltAt int64           `json:"built_at"`
	Format  int             `json:"format"`
}

// salviaIAFormat goes up when lists hold more than before, so saved ones are
// read again. 2: games inside archives.
const salviaIAFormat = 2

// salviaIAMaxAge is how old a list may be before opening it reads it again.
const salviaIAMaxAge = 7 * 24 * time.Hour

type salviaIAStore struct {
	mu       sync.Mutex
	links    map[string]string // folder -> links as typed
	lists    map[string]*SalviaIAList
	building map[string]bool
}

func (s *IAService) salviaLinksPath() string {
	return filepath.Join(s.App.ToolsDir, "webui-salvia-ia.json")
}

func (s *IAService) salviaListPath(f app.SalviaFolder) string {
	return filepath.Join(s.App.ToolsDir, "cache", f.Platform()+".json")
}

func (s *IAService) loadSalviaLocked() {
	if s.salvia.links != nil {
		return
	}
	s.salvia.links, s.salvia.lists, s.salvia.building = map[string]string{}, map[string]*SalviaIAList{}, map[string]bool{}
	if data, err := os.ReadFile(s.salviaLinksPath()); err == nil {
		_ = json.Unmarshal(data, &s.salvia.links)
	}
	if s.salvia.links == nil {
		s.salvia.links = map[string]string{}
	}
}

// SalviaLinks returns the saved links by folder.
func (s *IAService) SalviaLinks() map[string]string {
	s.salvia.mu.Lock()
	defer s.salvia.mu.Unlock()
	s.loadSalviaLocked()
	out := map[string]string{}
	for k, v := range s.salvia.links {
		out[k] = v
	}
	return out
}

// SetSalviaLinks checks and stores one system's links and starts reading them.
func (s *IAService) SetSalviaLinks(f app.SalviaFolder, text string) error {
	links, err := ParseSalviaIALinks(text)
	if err != nil {
		return err
	}
	if len(links) > 50 {
		return fmt.Errorf("at most 50 links per system")
	}
	s.salvia.mu.Lock()
	defer s.salvia.mu.Unlock()
	s.loadSalviaLocked()
	next := map[string]string{}
	for k, v := range s.salvia.links {
		next[k] = v
	}
	if len(links) == 0 {
		delete(next, f.Folder)
	} else {
		next[f.Folder] = strings.TrimSpace(text)
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.salviaLinksPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.salviaLinksPath()); err != nil {
		return err
	}
	s.salvia.links = next
	if len(links) == 0 {
		delete(s.salvia.lists, f.Folder)
		_ = os.Remove(s.salviaListPath(f))
		return nil
	}
	s.buildSalviaLocked(f)
	return nil
}

// SalviaList returns one system's games. With none read yet, or an old list,
// it starts reading them in the background.
func (s *IAService) SalviaList(f app.SalviaFolder, refresh bool) SalviaIAList {
	s.salvia.mu.Lock()
	defer s.salvia.mu.Unlock()
	s.loadSalviaLocked()
	links := s.salvia.links[f.Folder]
	if links == "" {
		return SalviaIAList{State: "none"}
	}
	list := s.salvia.lists[f.Folder]
	if list == nil {
		var saved SalviaIAList
		if data, err := os.ReadFile(s.salviaListPath(f)); err == nil && json.Unmarshal(data, &saved) == nil && saved.BuiltAt > 0 {
			list = &saved
			s.salvia.lists[f.Folder] = list
			// After a restart, try links that failed last time again.
			refresh = refresh || len(list.Errors) > 0
		}
	}
	usable := list != nil && list.Links == links
	if refresh || !usable || list.Format != salviaIAFormat || time.Since(time.Unix(list.BuiltAt, 0)) > salviaIAMaxAge {
		s.buildSalviaLocked(f)
	}
	if !usable {
		return SalviaIAList{Links: links, State: "loading"}
	}
	out := *list
	out.State = "ready"
	if refresh {
		out.State = "loading"
	}
	return out
}

// FindSalviaEntry looks a game up in a system's list.
func (s *IAService) FindSalviaEntry(f app.SalviaFolder, game string) (SalviaIAEntry, bool) {
	for _, e := range s.SalviaList(f, false).Entries {
		if strings.EqualFold(strings.TrimSpace(e.Name), strings.TrimSpace(game)) {
			return e, true
		}
	}
	return SalviaIAEntry{}, false
}

func (s *IAService) buildSalviaLocked(f app.SalviaFolder) {
	if s.salvia.building[f.Folder] {
		return // it starts over by itself when the links changed meanwhile
	}
	s.salvia.building[f.Folder] = true
	go s.buildSalvia(f)
}

func (s *IAService) buildSalvia(f app.SalviaFolder) {
	for {
		s.salvia.mu.Lock()
		text := s.salvia.links[f.Folder]
		old := s.salvia.lists[f.Folder]
		s.salvia.mu.Unlock()

		list := &SalviaIAList{Links: text, BuiltAt: time.Now().Unix(), Format: salviaIAFormat}
		links, _ := ParseSalviaIALinks(text)
		failed := false
		for _, link := range links {
			entries, err := s.fetchSalviaLink(f, link)
			if err != nil {
				s.App.Logf("SALVIA IA [%s]: %v", f.Folder, err)
				list.Errors = append(list.Errors, err.Error())
				failed = true
				continue
			}
			list.Entries = append(list.Entries, entries...)
		}
		nameSalviaEntries(list.Entries)

		s.salvia.mu.Lock()
		if s.salvia.links[f.Folder] != text {
			s.salvia.mu.Unlock()
			continue
		}
		if text != "" {
			// Keep the games already known when archive.org is unreachable.
			if failed && len(list.Entries) == 0 && old != nil && old.Links == text && len(old.Entries) > 0 {
				list.Entries = old.Entries
			}
			s.salvia.lists[f.Folder] = list
			if data, err := json.Marshal(list); err == nil {
				_ = os.MkdirAll(filepath.Dir(s.salviaListPath(f)), 0755)
				_ = os.WriteFile(s.salviaListPath(f), data, 0o644)
			}
		}
		s.salvia.building[f.Folder] = false
		s.salvia.mu.Unlock()
		s.App.Logf("SALVIA IA [%s]: %d games from %d link(s)", f.Folder, len(list.Entries), len(links))
		return
	}
}

type iaFile struct {
	Name   string          `json:"name"`
	Source string          `json:"source"`
	Size   json.RawMessage `json:"size"`
}

func (f iaFile) bytes() int64 {
	n, _ := strconv.ParseInt(strings.Trim(string(f.Size), `"`), 10, 64)
	return n
}

func (s *IAService) fetchSalviaLink(f app.SalviaFolder, link SalviaIALink) ([]SalviaIAEntry, error) {
	var meta struct {
		Files    []iaFile `json:"files"`
		IsDark   bool     `json:"is_dark"`
		Metadata struct {
			AccessRestricted json.RawMessage `json:"access-restricted-item"`
		} `json:"metadata"`
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(IARetryBackoff[attempt-1])
		}
		if err = s.getSalviaMeta(link.Item, &meta); err == nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %v", link.Item, err)
	}
	if meta.IsDark {
		return nil, fmt.Errorf("%s: archive.org has taken this item down", link.Item)
	}
	if len(meta.Files) == 0 {
		return nil, fmt.Errorf("%s: archive.org has no item with this name", link.Item)
	}
	restricted := isAccessRestricted(meta.Metadata.AccessRestricted)
	if link.Open && !hasFile(meta.Files, link.Path) {
		// A folder that is only named like an archive.
		link.Path, link.Open, link.Inner = strings.Trim(link.Path+"/"+link.Inner, "/"), false, ""
	}
	var entries []SalviaIAEntry
	if link.Open {
		if entries, err = s.salviaArchiveEntries(f, link.Item, link.Path, link.Inner, restricted); err != nil {
			return nil, fmt.Errorf("%s/%s: %v", link.Item, link.Path, err)
		}
	} else {
		entries = s.openSalviaArchives(f, salviaIAEntries(f, link, meta.Files, restricted))
	}
	if len(entries) == 0 {
		where := strings.TrimRight(link.Item+"/"+link.Path+"/"+link.Inner, "/")
		return nil, fmt.Errorf("%s: no files %s can play", where, f.Name)
	}
	return entries, nil
}

func (s *IAService) getSalviaMeta(item string, into any) error {
	IAFetchSem <- struct{}{}
	defer func() { <-IAFetchSem }()
	req, err := http.NewRequest("GET", "https://archive.org/metadata/"+item, nil)
	if err != nil {
		return err
	}
	s.App.ApplyArchiveOrgHeaders(req)
	resp, err := (&http.Client{Timeout: IABaseTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// Files that are part of a game rather than one, so they get no row.
var salviaIASkip = map[string]bool{"m3u": true, "m3u8": true, "info": true, "slave": true, "conf": true, "exe": true, "com": true, "bat": true, "ins": true, "cmd": true, "uae": true, "o": true}

var (
	salviaSheets = map[string]bool{"cue": true, "ccd": true, "toc": true, "mds": true}
	salviaTracks = map[string]bool{"bin": true, "img": true, "sub": true, "iso": true, "wav": true, "raw": true, "mdf": true}
)

func extOf(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

// salviaIAEntries picks the games out of an item's files.
func salviaIAEntries(f app.SalviaFolder, link SalviaIALink, files []iaFile, restricted bool) []SalviaIAEntry {
	var in []iaFile
	for _, file := range files {
		if file.Source != "original" {
			continue
		}
		if link.Path != "" && file.Name != link.Path && !strings.HasPrefix(file.Name, link.Path+"/") {
			continue
		}
		in = append(in, file)
	}
	sort.Slice(in, func(i, j int) bool { return in[i].Name < in[j].Name })

	// A sheet and its tracks are one game. Several sheets can fit a track
	// ("Game" and "Game 2"), so the longest name wins.
	owner := map[string]string{}
	for _, track := range in {
		if !salviaTracks[extOf(track.Name)] {
			continue
		}
		stem := strings.TrimSuffix(track.Name, path.Ext(track.Name))
		best := ""
		for _, sheet := range in {
			if !salviaSheets[extOf(sheet.Name)] || !f.Plays(extOf(sheet.Name)) || path.Dir(sheet.Name) != path.Dir(track.Name) {
				continue
			}
			name := strings.TrimSuffix(sheet.Name, path.Ext(sheet.Name))
			if strings.HasPrefix(stem, name) && len(name) > len(strings.TrimSuffix(best, path.Ext(best))) {
				best = sheet.Name
			}
		}
		if best != "" {
			owner[track.Name] = best
		}
	}

	var out []SalviaIAEntry
	for _, file := range in {
		ext := extOf(file.Name)
		if owner[file.Name] != "" || salviaIASkip[ext] || !(f.Plays(ext) || archiveExts["."+ext]) {
			continue
		}
		e := SalviaIAEntry{Name: strings.TrimSuffix(path.Base(file.Name), path.Ext(file.Name)), Item: link.Item, Path: file.Name, Size: file.bytes(), Restricted: restricted}
		if salviaSheets[ext] {
			for _, track := range in {
				if owner[track.Name] == file.Name {
					e.Extras = append(e.Extras, track.Name)
					e.Size += track.bytes()
				}
			}
			if len(e.Extras) == 0 {
				continue // a sheet with nothing to play
			}
		}
		out = append(out, e)
	}
	return out
}

// nameSalviaEntries sorts by name and tells games with the same name apart,
// since the queue goes by name.
func nameSalviaEntries(entries []SalviaIAEntry) {
	count := map[string]int{}
	for _, e := range entries {
		count[strings.ToLower(e.Name)]++
	}
	taken := map[string]bool{}
	for i := range entries {
		e := &entries[i]
		if count[strings.ToLower(e.Name)] > 1 {
			base := e.Name + " [" + extOf(e.Path) + "]"
			if taken[strings.ToLower(base)] {
				base = e.Name + " [" + e.Item + "]"
			}
			name := base
			for n := 2; taken[strings.ToLower(name)]; n++ {
				name = fmt.Sprintf("%s (%d)", base, n)
			}
			e.Name = name
		}
		taken[strings.ToLower(e.Name)] = true
	}
	sort.SliceStable(entries, func(i, j int) bool { return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name) })
}
