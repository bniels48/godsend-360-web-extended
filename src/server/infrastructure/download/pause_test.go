package download

import (
	"bytes"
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
)

// slowServer serves data with ranges, slowly enough to pause in the middle.
func slowServer(data []byte, served *int64, ranges bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ranges {
			r.Header.Del("Range")
		}
		http.ServeContent(slow{w, served, r.Method, ranges}, r, "f.zip", time.Time{}, bytes.NewReader(data))
	}))
}

type slow struct {
	http.ResponseWriter
	served *int64
	method string
	ranges bool
}

func (s slow) WriteHeader(code int) {
	if !s.ranges {
		s.Header().Del("Accept-Ranges")
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s slow) Write(p []byte) (int, error) {
	time.Sleep(2 * time.Millisecond)
	atomic.AddInt64(s.served, int64(len(p)))
	return s.ResponseWriter.Write(p)
}

func testPause(t *testing.T, get func(*Service, string, string, string) error, ranges bool) {
	data := make([]byte, 48<<20)
	rand.Read(data)
	for _, cancel := range []bool{false, true} {
		var served int64
		srv := slowServer(data, &served, ranges)
		a := app.NewApp()
		a.IADownloadMaxParallel = 4
		a.IAHTTPClient = srv.Client()
		s := &Service{App: a}
		dest := filepath.Join(t.TempDir(), "f.zip")
		job := a.BeginJob("g")
		done := make(chan error, 1)
		go func() { done <- get(s, srv.URL+"/f.zip", dest, "g") }()
		for atomic.LoadInt64(&served) < 6<<20 {
			time.Sleep(time.Millisecond)
		}
		if !a.PauseJob("g") {
			t.Fatal("could not pause")
		}
		time.Sleep(150 * time.Millisecond)
		before := atomic.LoadInt64(&served)
		time.Sleep(200 * time.Millisecond)
		if after := atomic.LoadInt64(&served); after != before {
			t.Fatalf("still downloading while paused: %d more bytes", after-before)
		}
		if cancel {
			job.Cancel()
			if err := <-done; !errors.Is(err, app.ErrCanceled) {
				t.Fatalf("err = %v", err)
			}
			if _, err := os.Stat(dest); !os.IsNotExist(err) {
				t.Fatal("a canceled download left its file")
			}
		} else {
			a.ResumeJob("g")
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(dest); !bytes.Equal(got, data) {
				t.Fatal("the file is not intact")
			}
			if ranges && atomic.LoadInt64(&served) > int64(len(data))+40<<20 {
				t.Fatalf("started over: served %d", served)
			}
		}
		a.FinishJob("g", job)
		srv.Close()
	}
}

func TestPauseChunkedDownload(t *testing.T) {
	testPause(t, func(s *Service, url, dest, name string) error { return s.DownloadWithProgress(url, dest, name, "") }, true)
}

func TestPauseSingleDownload(t *testing.T) {
	testPause(t, func(s *Service, url, dest, name string) error { return s.DownloadWithProgress(url, dest, name, "") }, false)
}
