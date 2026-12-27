package http

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	stdhttp "net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"godsend/app"
	"godsend/infrastructure/transfer"
	"godsend/infrastructure/xboxfs"
)

// Salvia index: what is in Salvia's roms, saves, save states and cheats
// folders, kept on disk so Salvia Management never waits on the console.
//
// It follows the installed-content index (webui_xbox_index.go): reads are
// always answered from disk, one background worker does the scanning, and a
// scan that finds the console busy waits and tries again. On top of that,
// anything the server itself adds, renames or deletes is applied to the index
// at once, then confirmed by rescanning that folder.

const (
	salviaIndexMaxAge = 10 * time.Minute
	salviaRetryEvery  = 30 * time.Second
	// salviaGiveUpAfter stops retrying an Xbox that is off once nobody has
	// asked for a while. The next page visit starts it again.
	salviaGiveUpAfter = 15 * time.Minute
	// salviaListsPerSession is how many folders one console session lists
	// before the slot is given up, so a full scan never holds it for long.
	salviaListsPerSession = 12
	salviaMaxFolders      = 600
)

// salviaNestedRoms are system folders that sit inside another one.
var salviaNestedRoms = []string{"fbneo/neocd", "mame2003/roms"}

var salviaDataKinds = []string{"saves", "states", "cheats"}

type salviaFolder struct {
	ScannedAt int64               `json:"scanned_at"`
	Entries   []transfer.DirEntry `json:"entries"`
}

type salviaIndex struct {
	IP        string `json:"ip"`
	Root      string `json:"root"`
	ScannedAt int64  `json:"scanned_at"` // last complete scan
	Rev       int64  `json:"rev"`        // changes whenever the content does
	// Keyed by lower-case folder relative to Salvia's own folder:
	// "roms/snes", "data/saves", "data/saves/<core>". A folder that is not on
	// the console has no key.
	Folders map[string]salviaFolder `json:"folders"`
}

type salviaWork struct {
	IP     string
	Folder string // "" scans everything
}

var salviaState = struct {
	sync.Mutex
	pending  map[salviaWork]time.Time
	scanning map[salviaWork]bool
	started  bool
	lastErr  map[string]string
	asked    map[string]time.Time
}{pending: map[salviaWork]time.Time{}, scanning: map[salviaWork]bool{}, lastErr: map[string]string{}, asked: map[string]time.Time{}}

// salviaIndexMu guards read-modify-write of the index files.
var salviaIndexMu sync.Mutex

func salviaRomsKey(folder string) string { return "roms/" + strings.ToLower(folder) }

// salviaAbs turns an index key into a console path.
func salviaAbs(root, key string) string {
	if rest, ok := strings.CutPrefix(key, "roms/"); ok {
		return xboxfs.Join(root, rest)
	}
	return xboxfs.Join(path.Dir(root), key)
}

// salviaLocate splits a console path into the index folder it belongs to and
// the entry inside it. deeper is true when the path goes below that entry.
// entry is "" when the path is the folder itself.
func salviaLocate(root, p string) (key, entry string, deeper, ok bool) {
	p = xboxfs.Clean(p)
	root = xboxfs.Clean(root)
	under := func(base string) ([]string, bool) {
		if len(p) <= len(base) || !strings.EqualFold(p[:len(base)], base) || p[len(base)] != '/' {
			return nil, false
		}
		return strings.Split(p[len(base)+1:], "/"), true
	}
	split := func(key string, rest []string) (string, string, bool, bool) {
		if len(rest) == 0 {
			return key, "", false, true
		}
		return key, rest[0], len(rest) > 1, true
	}
	if parts, in := under(root); in {
		for _, nested := range salviaNestedRoms {
			n := strings.Split(nested, "/")
			if len(parts) >= len(n) && strings.EqualFold(strings.Join(parts[:len(n)], "/"), nested) {
				return split(salviaRomsKey(nested), parts[len(n):])
			}
		}
		return split(salviaRomsKey(parts[0]), parts[1:])
	}
	if parts, in := under(xboxfs.Join(path.Dir(root), "data")); in {
		kind := strings.ToLower(parts[0])
		for _, known := range salviaDataKinds {
			if kind != known {
				continue
			}
			if len(parts) == 1 {
				return "data/" + kind, "", false, true
			}
			return split("data/"+kind+"/"+strings.ToLower(parts[1]), parts[2:])
		}
	}
	return "", "", false, false
}

func (d *Deps) salviaIndexPath(ip, root string) string {
	sum := sha256.Sum256([]byte(ip + "\x00" + strings.ToLower(root)))
	return filepath.Join(d.App.ToolsDir, "webui-xbox-index", "salvia-"+hex.EncodeToString(sum[:8])+".json")
}

func (d *Deps) loadSalviaIndex(ip, root string) (salviaIndex, bool) {
	if d.App == nil || d.App.ToolsDir == "" || root == "" {
		return salviaIndex{}, false
	}
	raw, err := os.ReadFile(d.salviaIndexPath(ip, root))
	if err != nil {
		return salviaIndex{}, false
	}
	var index salviaIndex
	if json.Unmarshal(raw, &index) != nil || index.Folders == nil || index.ScannedAt == 0 {
		return salviaIndex{}, false
	}
	return index, true
}

func (d *Deps) saveSalviaIndex(index salviaIndex) {
	now := time.Now().UnixMilli()
	if now <= index.Rev {
		now = index.Rev + 1
	}
	index.Rev = now
	target := d.salviaIndexPath(index.IP, index.Root)
	raw, err := json.Marshal(index)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(target), 0755); err == nil {
			err = writeAuroraCacheFile(filepath.Dir(target), target, raw)
		}
	}
	if err != nil {
		d.App.Logf("SALVIA INDEX: could not store it: %v", err)
	}
}

// changeSalviaIndex edits the stored index. fn returns false for "no change".
func (d *Deps) changeSalviaIndex(ip string, fn func(*salviaIndex) bool) {
	root := app.SalviaRoot(ip)
	salviaIndexMu.Lock()
	defer salviaIndexMu.Unlock()
	index, known := d.loadSalviaIndex(ip, root)
	if known && fn(&index) {
		d.saveSalviaIndex(index)
	}
}

// ── Changes the server makes itself ──────────────────────────────────

func salviaEntryAt(entries []transfer.DirEntry, name string) int {
	for i, e := range entries {
		if strings.EqualFold(e.Name, name) {
			return i
		}
	}
	return -1
}

// put records one entry, and the folder that lists the folder it is in.
func (x *salviaIndex) put(key, entry string, dir bool, size int64) {
	folder := x.Folders[key]
	if entry != "" {
		e := transfer.DirEntry{Name: entry, Type: "file", Size: size}
		if dir {
			e.Type, e.Size = "dir", 0
		}
		if i := salviaEntryAt(folder.Entries, entry); i >= 0 {
			folder.Entries[i] = e
		} else {
			folder.Entries = append(folder.Entries, e)
		}
	}
	if folder.Entries == nil {
		folder.Entries = []transfer.DirEntry{}
	}
	x.Folders[key] = folder
}

// putPath is put for a console path, adding a core's folder to its kind.
func (x *salviaIndex) putPath(p string, dir bool, size int64) bool {
	key, entry, deeper, ok := salviaLocate(x.Root, p)
	if !ok {
		return false
	}
	x.put(key, entry, dir || deeper, size)
	if parts := strings.Split(key, "/"); len(parts) == 3 && parts[0] == "data" {
		original := strings.Split(xboxfs.Clean(p), "/")
		core := original[len(strings.Split(xboxfs.Join(path.Dir(x.Root), "data", parts[1]), "/"))]
		kind := "data/" + parts[1]
		if salviaEntryAt(x.Folders[kind].Entries, core) < 0 {
			x.put(kind, core, true, 0)
		}
	}
	return true
}

func (x *salviaIndex) removePath(p string) (transfer.DirEntry, bool) {
	key, entry, deeper, ok := salviaLocate(x.Root, p)
	if !ok || deeper {
		return transfer.DirEntry{}, false
	}
	if entry == "" { // a whole folder
		for k := range x.Folders {
			if k == key || strings.HasPrefix(k, key+"/") {
				delete(x.Folders, k)
			}
		}
		if parts := strings.Split(key, "/"); len(parts) == 3 && parts[0] == "data" {
			kind := x.Folders["data/"+parts[1]]
			if i := salviaEntryAt(kind.Entries, parts[2]); i >= 0 {
				kind.Entries = append(kind.Entries[:i:i], kind.Entries[i+1:]...)
				x.Folders["data/"+parts[1]] = kind
			}
		}
		return transfer.DirEntry{}, true
	}
	folder, known := x.Folders[key]
	i := salviaEntryAt(folder.Entries, entry)
	if !known || i < 0 {
		return transfer.DirEntry{}, false
	}
	old := folder.Entries[i]
	folder.Entries = append(folder.Entries[:i:i], folder.Entries[i+1:]...)
	x.Folders[key] = folder
	return old, true
}

// confirmSalviaFolder rescans the folder a console path belongs to.
func (d *Deps) confirmSalviaFolder(ip, p string) {
	if key, _, _, ok := salviaLocate(app.SalviaRoot(ip), p); ok {
		d.enqueueSalviaScan(ip, key, 5*time.Second)
	}
}

func (d *Deps) noteSalviaWritten(c app.XboxPathChange) {
	root := app.SalviaRoot(c.IP)
	if root == "" {
		return
	}
	if _, _, _, ok := salviaLocate(root, c.Path); !ok {
		return
	}
	d.changeSalviaIndex(c.IP, func(x *salviaIndex) bool { return x.putPath(c.Path, c.Dir, c.Size) })
	d.confirmSalviaFolder(c.IP, c.Path)
}

func (d *Deps) noteSalviaRemoved(ip, p string) {
	if app.SalviaRoot(ip) == "" {
		return
	}
	d.changeSalviaIndex(ip, func(x *salviaIndex) bool { _, ok := x.removePath(p); return ok })
	d.confirmSalviaFolder(ip, p)
}

func (d *Deps) noteSalviaRenamed(ip, from, to string) {
	if app.SalviaRoot(ip) == "" {
		return
	}
	d.changeSalviaIndex(ip, func(x *salviaIndex) bool {
		old, removed := x.removePath(from)
		if removed && old.Name != "" {
			x.putPath(to, old.Type == "dir", old.Size)
		}
		return removed
	})
	d.confirmSalviaFolder(ip, from)
	d.confirmSalviaFolder(ip, to)
}

func (d *Deps) installSalviaIndexHooks() {
	app.AddXboxPathHook(d.noteSalviaWritten)
	// Have the index ready before the page is first opened.
	for ip, root := range app.SalviaRoots() {
		index, known := d.loadSalviaIndex(ip, root)
		if !known || time.Since(time.Unix(index.ScannedAt, 0)) > salviaIndexMaxAge {
			d.enqueueSalviaScan(ip, "", 15*time.Second)
		}
	}
}

// ── Scanning ─────────────────────────────────────────────────────────

// enqueueSalviaScan never blocks and never touches the console.
func (d *Deps) enqueueSalviaScan(ip, folder string, delay time.Duration) {
	if net.ParseIP(ip) == nil || d.App == nil || d.FTP == nil || d.FTP.Broker == nil {
		return
	}
	salviaState.Lock()
	defer salviaState.Unlock()
	salviaState.asked[ip] = time.Now()
	d.queueSalviaLocked(salviaWork{ip, folder}, delay)
}

func (d *Deps) queueSalviaLocked(work salviaWork, delay time.Duration) {
	due := time.Now().Add(delay)
	if existing, ok := salviaState.pending[work]; !ok || due.Before(existing) {
		salviaState.pending[work] = due
	}
	if !salviaState.started {
		salviaState.started = true
		go d.runSalviaWorker()
	}
}

func (d *Deps) runSalviaWorker() {
	for {
		salviaState.Lock()
		if len(salviaState.pending) == 0 {
			salviaState.started = false
			salviaState.Unlock()
			return
		}
		now := time.Now()
		var due []salviaWork
		for work, at := range salviaState.pending {
			if !at.After(now) {
				due = append(due, work)
			}
		}
		if len(due) == 0 {
			salviaState.Unlock()
			time.Sleep(500 * time.Millisecond)
			continue
		}
		sort.Slice(due, func(i, j int) bool {
			if due[i].IP != due[j].IP {
				return due[i].IP < due[j].IP
			}
			return due[i].Folder < due[j].Folder
		})
		work := due[0]
		delete(salviaState.pending, work)
		salviaState.scanning[work] = true
		salviaState.Unlock()

		err := d.scanSalvia(work)

		salviaState.Lock()
		delete(salviaState.scanning, work)
		if err == nil {
			delete(salviaState.lastErr, work.IP)
		} else {
			if salviaState.lastErr[work.IP] == "" {
				d.App.Logf("SALVIA INDEX: %s not ready (%v), will keep trying", work.IP, err)
			}
			salviaState.lastErr[work.IP] = err.Error()
			if time.Since(salviaState.asked[work.IP]) < salviaGiveUpAfter {
				d.queueSalviaLocked(work, salviaRetryEvery)
			}
		}
		salviaState.Unlock()
		time.Sleep(300 * time.Millisecond)
	}
}

// salviaLister lists folders, taking a console session for a few at a time.
type salviaLister struct {
	open func() (xboxfs.FS, error)
	fs   xboxfs.FS
	used int
}

func (l *salviaLister) close() {
	if l.fs != nil {
		_ = l.fs.Close()
		l.fs, l.used = nil, 0
	}
}

// list returns ok=false when the folder is not on the console.
func (l *salviaLister) list(p string) (entries []transfer.DirEntry, ok bool, err error) {
	if l.fs != nil && l.used >= salviaListsPerSession {
		l.close()
	}
	if l.fs == nil {
		if l.fs, err = l.open(); err != nil {
			l.fs = nil
			return nil, false, err
		}
	}
	l.used++
	found, err := l.fs.List(p)
	if xboxfs.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		l.close()
		return nil, false, err
	}
	entries = make([]transfer.DirEntry, 0, len(found))
	for _, e := range found {
		kind := "file"
		if e.Dir {
			kind = "dir"
		}
		entries = append(entries, transfer.DirEntry{Name: e.Name, Type: kind, Size: e.Size})
	}
	return entries, true, nil
}

var errSalviaRootMissing = errors.New("the roms folder was not found on the Xbox")

// scanSalviaAll reads every folder the page shows.
func scanSalviaAll(l *salviaLister, root string) (map[string]salviaFolder, error) {
	folders := map[string]salviaFolder{}
	add := func(key, p string) ([]transfer.DirEntry, error) {
		if len(folders) >= salviaMaxFolders {
			return nil, nil
		}
		entries, ok, err := l.list(p)
		if err != nil || !ok {
			return nil, err
		}
		folders[key] = salviaFolder{ScannedAt: time.Now().Unix(), Entries: entries}
		return entries, nil
	}
	systems, ok, err := l.list(root)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errSalviaRootMissing
	}
	for _, system := range systems {
		if system.Type != "dir" {
			continue
		}
		p := xboxfs.Join(root, system.Name)
		entries, err := add(salviaRomsKey(system.Name), p)
		if err != nil {
			return nil, err
		}
		for _, nested := range salviaNestedRoms {
			parent, leaf, _ := strings.Cut(nested, "/")
			if !strings.EqualFold(parent, system.Name) {
				continue
			}
			if i := salviaEntryAt(entries, leaf); i >= 0 {
				if _, err := add(salviaRomsKey(nested), xboxfs.Join(p, entries[i].Name)); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, kind := range salviaDataKinds {
		key := "data/" + kind
		p := salviaAbs(root, key)
		cores, err := add(key, p)
		if err != nil {
			return nil, err
		}
		for _, core := range cores {
			if core.Type != "dir" {
				continue
			}
			if _, err := add(key+"/"+strings.ToLower(core.Name), xboxfs.Join(p, core.Name)); err != nil {
				return nil, err
			}
		}
	}
	return folders, nil
}

func (d *Deps) scanSalvia(work salviaWork) error {
	root := app.SalviaRoot(work.IP)
	if root == "" {
		return nil
	}
	lister := &salviaLister{open: func() (xboxfs.FS, error) {
		return d.FTP.Broker.Open(work.IP, xboxfs.Background, xboxIndexProbeWait)
	}}
	defer lister.close()

	if work.Folder != "" {
		entries, ok, err := lister.list(salviaAbs(root, work.Folder))
		if err != nil {
			return err
		}
		d.changeSalviaIndex(work.IP, func(x *salviaIndex) bool {
			if !strings.EqualFold(x.Root, root) {
				return false
			}
			if ok {
				x.Folders[work.Folder] = salviaFolder{ScannedAt: time.Now().Unix(), Entries: entries}
			} else {
				delete(x.Folders, work.Folder)
			}
			return true
		})
		return nil
	}

	folders, err := scanSalviaAll(lister, root)
	if err != nil {
		return err
	}
	salviaIndexMu.Lock()
	defer salviaIndexMu.Unlock()
	old, _ := d.loadSalviaIndex(work.IP, root)
	d.saveSalviaIndex(salviaIndex{IP: work.IP, Root: root, ScannedAt: time.Now().Unix(), Rev: old.Rev, Folders: folders})
	d.App.Logf("SALVIA INDEX: %d folders read from %s", len(folders), work.IP)
	return nil
}

// ── Route ────────────────────────────────────────────────────────────

type salviaIndexResponse struct {
	OK         bool                    `json:"ok"`
	Root       string                  `json:"root"`
	Known      bool                    `json:"known"`
	ScannedAt  int64                   `json:"scanned_at"`
	AgeSeconds int64                   `json:"age_seconds"`
	Stale      bool                    `json:"stale"`
	Queued     bool                    `json:"queued"`
	Scanning   bool                    `json:"scanning"`
	Error      string                  `json:"error,omitempty"` // why the last scan did not finish
	Rev        int64                   `json:"rev"`
	Folders    map[string]salviaFolder `json:"folders,omitempty"` // left out when rev matches
}

// GET /webui/salvia/index?ip=&rev=&refresh=1&folder=roms/snes&max_age=<seconds>
//
// Answers from disk, never from the console. refresh=1 queues a scan of one
// folder, or of everything without one.
func (d *Deps) handleWebUISalviaIndex(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		jsonError(w, 405, "GET required")
		return
	}
	query := r.URL.Query()
	ip := strings.TrimSpace(query.Get("ip"))
	if net.ParseIP(ip) == nil {
		jsonError(w, 400, "valid ip required")
		return
	}
	maxAge := salviaIndexMaxAge
	if seconds, err := strconv.Atoi(query.Get("max_age")); err == nil && seconds >= 0 {
		maxAge = time.Duration(seconds) * time.Second
	}
	root := app.SalviaRoot(ip)
	response := salviaIndexResponse{OK: true, Root: root}
	if root != "" {
		index, known := d.loadSalviaIndex(ip, root)
		response.Known = known
		if known {
			age := time.Since(time.Unix(index.ScannedAt, 0))
			response.ScannedAt, response.AgeSeconds, response.Stale = index.ScannedAt, int64(age.Seconds()), age > maxAge
			response.Rev = index.Rev
			if query.Get("rev") != strconv.FormatInt(index.Rev, 10) {
				response.Folders = index.Folders
			}
		}
		full := salviaWork{IP: ip}
		salviaState.Lock()
		salviaState.asked[ip] = time.Now()
		_, waiting := salviaState.pending[full]
		waiting = waiting || salviaState.scanning[full]
		salviaState.Unlock()
		if query.Get("refresh") == "1" {
			folder := strings.ToLower(strings.Trim(query.Get("folder"), "/"))
			if folder != "" {
				if key, entry, _, ok := salviaLocate(root, salviaAbs(root, folder)); !ok || entry != "" || key != folder {
					jsonError(w, 400, "unknown folder")
					return
				}
			}
			if !known {
				folder = ""
			}
			d.enqueueSalviaScan(ip, folder, 0)
		} else if (!known || response.Stale) && !waiting {
			d.enqueueSalviaScan(ip, "", 0)
		}
		salviaState.Lock()
		for work := range salviaState.pending {
			response.Queued = response.Queued || work.IP == ip
		}
		for work := range salviaState.scanning {
			response.Scanning = response.Scanning || work.IP == ip
		}
		response.Error = salviaState.lastErr[ip]
		salviaState.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}
