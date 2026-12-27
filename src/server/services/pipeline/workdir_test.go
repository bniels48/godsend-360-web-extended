package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"godsend/app"
)

func TestDownloadedNeedsTheMark(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "Game.zip")
	os.WriteFile(archive, []byte("half a download, full size"), 0644)
	if downloaded(archive) {
		t.Fatal("a file with no mark passed as finished")
	}
	markDownloaded(archive)
	if !downloaded(archive) {
		t.Fatal("a marked download was not recognized")
	}
	os.WriteFile(archive, []byte("other"), 0644)
	if downloaded(archive) {
		t.Fatal("a mark for another size was accepted")
	}
	removeArchive(archive)
	if _, err := os.Stat(doneMark(archive)); !os.IsNotExist(err) {
		t.Fatal("the mark outlived the archive")
	}
}

func TestDiskWorkOneAtATime(t *testing.T) {
	s := &Service{App: &app.App{}}
	release, ok := s.startDiskWork("first")
	if !ok {
		t.Fatal("the first game had to wait")
	}
	got := make(chan bool)
	go func() {
		release, ok := s.startDiskWork("second")
		got <- ok
		release()
	}()
	select {
	case <-got:
		t.Fatal("two games at once")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	if !<-got {
		t.Fatal("the second game never got its turn")
	}
}

func TestDiskWorkCancelWhileWaiting(t *testing.T) {
	a := &app.App{}
	s := &Service{App: a}
	release, _ := s.startDiskWork("first")
	defer release()
	job := a.BeginJob("second")
	got := make(chan bool)
	go func() { _, ok := s.startDiskWork("second"); got <- ok }()
	job.Cancel()
	select {
	case ok := <-got:
		if ok {
			t.Fatal("a canceled job started")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a canceled job kept waiting")
	}
}

func TestCleanWorkDirKeepsPendingTransfers(t *testing.T) {
	root := t.TempDir()
	a := &app.App{WorkDir: filepath.Join(root, "work"), PendingFTPDir: filepath.Join(root, "pending")}
	for _, d := range []string{"Old_GOD", "Tom & Jerry_GOD", "Half_extracted", "mine"} {
		os.MkdirAll(filepath.Join(a.WorkDir, d), 0755)
	}
	os.MkdirAll(a.PendingFTPDir, 0755)
	data, _ := json.Marshal(map[string]string{"source_dir": filepath.Join(a.WorkDir, "Tom & Jerry_GOD")})
	os.WriteFile(filepath.Join(a.PendingFTPDir, "1.json"), data, 0644)
	(&Service{App: a}).CleanWorkDir()
	for d, want := range map[string]bool{"Old_GOD": false, "Tom & Jerry_GOD": true, "Half_extracted": false, "mine": true} {
		if _, err := os.Stat(filepath.Join(a.WorkDir, d)); (err == nil) != want {
			t.Errorf("%s: kept %v, want %v", d, err == nil, want)
		}
	}
}

func TestWorkRootFallsBack(t *testing.T) {
	a := &app.App{ToolsDir: "home", WorkDir: filepath.Join(t.TempDir(), "missing")}
	s := &Service{App: a}
	if got := s.workRoot(); got != filepath.Join("home", "Temp") {
		t.Errorf("unreadable work dir: %s", got)
	}
	a.WorkDir = ""
	if got := s.workRoot(); got != filepath.Join("home", "Temp") {
		t.Errorf("no work dir: %s", got)
	}
}
