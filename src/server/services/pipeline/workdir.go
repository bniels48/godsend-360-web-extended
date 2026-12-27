// workdir.go - where games are unpacked and converted, and how many at once.
//
// Unpacking and converting each read and write a whole disc. Several games at
// once on one hard drive, or a network share, make it seek so much that all of
// them crawl, so only one game does it at a time. With GODSEND_WORK_DIR on a
// fast local disk, the slow drive only has to read the download.
package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// workDirNeeds is the free space a game must find in WorkDir: a full disc
// image and its GOD copy.
const workDirNeeds = 18 << 30

var diskWork = make(chan struct{}, 1)

// startDiskWork waits for this game's turn to unpack and convert. It returns
// false if the job was canceled while waiting; else call release when done. It
// may be called twice, so also defer it: a job that panics must not keep the
// turn.
func (s *Service) startDiskWork(gameName string) (release func(), ok bool) {
	var once sync.Once
	release = func() { once.Do(func() { <-diskWork }) }
	select {
	case diskWork <- struct{}{}:
		return release, true
	default:
	}
	s.App.LogStatus(gameName, "Processing", "Waiting to unpack (one game at a time)...")
	job := s.App.Job(gameName)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case diskWork <- struct{}{}:
			if job.Canceled() {
				<-diskWork
				return nil, false
			}
			return release, true
		case <-tick.C:
			if job.Canceled() {
				return nil, false
			}
		}
	}
}

// workRoot is the folder to unpack and convert in: WorkDir when it is set and
// has room, else GODSEND_HOME/Temp. Call it after startDiskWork.
func (s *Service) workRoot() string {
	temp := filepath.Join(s.App.ToolsDir, "Temp")
	if s.App.WorkDir == "" {
		return temp
	}
	free, err := freeBytes(s.App.WorkDir)
	if err != nil || free < workDirNeeds {
		s.App.Logf("WORK DIR: %s has %.1f GB free (%v), using %s", s.App.WorkDir, float64(free)/(1<<30), err, temp)
		return temp
	}
	return s.App.WorkDir
}

// removeISO deletes an unpacked image with the folder made for it.
func removeISO(isoPath string) {
	os.Remove(isoPath)
	if dir := filepath.Dir(isoPath); strings.HasSuffix(dir, "_extracted") {
		os.RemoveAll(dir)
	}
}

// ── finished downloads that outlive a restart ───────────────────────────────

func doneMark(archive string) string { return archive + ".done" }

// markDownloaded records that archive is complete. A chunked download has its
// full size from the start, so the size alone does not say so.
func markDownloaded(archive string) {
	if i, err := os.Stat(archive); err == nil {
		os.WriteFile(doneMark(archive), []byte(strconv.FormatInt(i.Size(), 10)), 0644)
	}
}

// downloaded reports whether an earlier run finished archive.
func downloaded(archive string) bool {
	mark, err := os.ReadFile(doneMark(archive))
	if err != nil {
		return false
	}
	i, err := os.Stat(archive)
	return err == nil && i.Size() > 0 && strings.TrimSpace(string(mark)) == strconv.FormatInt(i.Size(), 10)
}

func removeArchive(archive string) {
	os.Remove(archive)
	os.Remove(doneMark(archive))
}

// ── leftovers ───────────────────────────────────────────────────────────────

// CleanWorkDir removes what a stopped server left in WorkDir, except folders a
// pending transfer still needs. Call it once, before any job starts.
func (s *Service) CleanWorkDir() {
	if s.App.WorkDir == "" {
		return
	}
	keep := map[string]bool{}
	jobs, _ := filepath.Glob(filepath.Join(s.App.PendingFTPDir, "*.json"))
	for _, path := range jobs {
		data, err := os.ReadFile(path)
		var job struct {
			SourceDir string `json:"source_dir"`
		}
		if err != nil || json.Unmarshal(data, &job) != nil {
			s.App.Logf("WORK DIR: cannot read %s, leaving %s as it is", path, s.App.WorkDir)
			return
		}
		keep[filepath.Clean(job.SourceDir)] = true
	}
	entries, _ := os.ReadDir(s.App.WorkDir)
	for _, e := range entries {
		path := filepath.Join(s.App.WorkDir, e.Name())
		if e.IsDir() && isWorkFolder(e.Name()) && !keep[path] {
			if err := os.RemoveAll(path); err != nil {
				s.App.Logf("WORK DIR: %v", err)
			}
		}
	}
}

func isWorkFolder(name string) bool {
	for _, suffix := range WorkFolders {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// WorkFolders are the endings of the folders jobs make in WorkDir.
var WorkFolders = []string{"_extracted", "_GOD", "_MGOD"}

func errFree(path string, err error) error { return fmt.Errorf("free space of %s: %w", path, err) }
