package torrent

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"godsend/app"
	"godsend/models"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

type slowWriter struct {
	http.ResponseWriter
	served *int64
}

func (s slowWriter) Write(p []byte) (int, error) {
	time.Sleep(4 * time.Millisecond)
	atomic.AddInt64(s.served, int64(len(p)))
	return s.ResponseWriter.Write(p)
}

// Runs the real aria2c, so it is skipped where there is none.
func TestPauseAria2(t *testing.T) {
	a := app.NewApp()
	s := &Service{App: a}
	if _, err := s.Aria2cBinary(); err != nil {
		t.Skip("no aria2c")
	}
	data := make([]byte, 64<<20)
	rand.Read(data)
	for _, cancel := range []bool{false, true} {
		var served int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(slowWriter{w, &served}, r, "f.zip", time.Time{}, bytes.NewReader(data))
		}))
		job := a.BeginJob("g")
		dir := t.TempDir()
		done := make(chan error, 1)
		go func() {
			_, err := s.DownloadURL(context.Background(), srv.URL+"/f.zip", dir, "f.zip", "g")
			done <- err
		}()
		for atomic.LoadInt64(&served) < 12<<20 {
			time.Sleep(time.Millisecond)
		}
		if !a.PauseJob("g") {
			t.Fatal("could not pause")
		}
		time.Sleep(3 * time.Second)
		before := atomic.LoadInt64(&served)
		time.Sleep(300 * time.Millisecond)
		if after := atomic.LoadInt64(&served); after != before {
			t.Fatal("still downloading while paused")
		}
		if cancel {
			job.Cancel()
			if err := <-done; !errors.Is(err, app.ErrCanceled) {
				t.Fatalf("err = %v", err)
			}
		} else {
			a.ResumeJob("g")
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(filepath.Join(dir, "f.zip")); !bytes.Equal(got, data) {
				t.Fatal("the file is not intact")
			}
			if total := atomic.LoadInt64(&served); total > 100<<20 {
				t.Fatalf("started over: served %d MB", total>>20)
			}
		}
		a.FinishJob("g", job)
		srv.Close()
	}
}

// The same through a .torrent, with an HTTP seed in place of peers.
func TestPauseTorrent(t *testing.T) {
	a := app.NewApp()
	a.TorrentTempDir = t.TempDir()
	s := &Service{App: a}
	if _, err := s.Aria2cBinary(); err != nil {
		t.Skip("no aria2c")
	}
	data := make([]byte, 64<<20)
	rand.Read(data)
	seed := filepath.Join(t.TempDir(), "Coll")
	os.MkdirAll(seed, 0755)
	os.WriteFile(filepath.Join(seed, "Another.zip"), make([]byte, 3<<20), 0644)
	os.WriteFile(filepath.Join(seed, "Game.zip"), data, 0644)
	info := metainfo.Info{PieceLength: 1 << 20}
	if err := info.BuildFromFilePath(seed); err != nil {
		t.Fatal(err)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var served int64
	var torrent bytes.Buffer
	files := http.FileServer(http.Dir(filepath.Dir(seed)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/x.torrent" {
			w.Write(torrent.Bytes())
			return
		}
		files.ServeHTTP(slowWriter{w, &served}, r)
	}))
	defer srv.Close()
	mi := metainfo.MetaInfo{InfoBytes: infoBytes, UrlList: metainfo.UrlList{srv.URL + "/"}}
	if err := mi.Write(&torrent); err != nil {
		t.Fatal(err)
	}
	app.MinervaTorrentURLs["pausetest"] = srv.URL + "/x.torrent"
	defer delete(app.MinervaTorrentURLs, "pausetest")

	job := a.BeginJob("g")
	defer a.FinishJob("g", job)
	type result struct {
		path string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		path, err := s.DownloadViaTorrent("pausetest", t.TempDir(), "g", models.MinervaEntry{FileName: "Game.zip"}, nil)
		done <- result{path, err}
	}()
	for atomic.LoadInt64(&served) < 12<<20 {
		select {
		case r := <-done:
			t.Fatalf("ended early: %+v", r)
		case <-time.After(time.Millisecond):
		}
	}
	if !a.PauseJob("g") {
		t.Fatal("could not pause")
	}
	time.Sleep(4 * time.Second)
	before := atomic.LoadInt64(&served)
	time.Sleep(300 * time.Millisecond)
	if after := atomic.LoadInt64(&served); after != before {
		t.Fatal("still downloading while paused")
	}
	a.ResumeJob("g")
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	if got, _ := os.ReadFile(r.path); !bytes.Equal(got, data) {
		t.Fatal("the file is not intact")
	}
	if total := atomic.LoadInt64(&served); total > 100<<20 {
		t.Fatalf("started over: served %d MB", total>>20)
	}
	if left, _ := filepath.Glob(filepath.Join(a.TorrentTempDir, "*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}
