// ia_7z.go - the file list of a 7z on archive.org, and single files out of it.
// archive.org's own viewer drops the first word of most names in a 7z and then
// returns nothing for them, so the archive is read here with range requests,
// which fetches only the parts that are needed.
package download

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"

	"godsend/app"
)

const (
	rangeBlockMin = 1 << 20
	rangeBlockMax = 16 << 20
)

// Unpacking a big 7z takes hundreds of MB of memory, so one at a time.
var one7z = make(chan struct{}, 1)

// File7z is one file in a 7z.
type File7z struct {
	Name string
	Size int64
}

// List7z lists the files in the 7z at urlStr.
func List7z(ctx context.Context, a *app.App, urlStr, ref string) ([]File7z, error) {
	_, archive, err := open7z(ctx, a, urlStr, "", ref)
	if err != nil {
		return nil, err
	}
	var out []File7z
	for _, f := range archive.File {
		if !f.FileInfo().IsDir() {
			out = append(out, File7z{slashed(f.Name), int64(f.UncompressedSize)})
		}
	}
	return out, nil
}

func slashed(name string) string { return strings.ReplaceAll(name, "\\", "/") }

func open7z(ctx context.Context, a *app.App, urlStr, name, ref string) (*rangeReader, *sevenzip.Reader, error) {
	remote := &rangeReader{ctx: ctx, app: a, url: urlStr, ref: ref, name: name, start: time.Now()}
	if err := remote.open(); err != nil {
		return nil, nil, err
	}
	archive, err := sevenzip.NewReader(remote, remote.size)
	if err != nil {
		return nil, nil, fmt.Errorf("open 7z: %w", err)
	}
	return remote, archive, nil
}

// DownloadFrom7z writes files from the 7z at urlStr; files maps the path in
// the archive to where it goes on disk.
func (s *Service) DownloadFrom7z(urlStr string, files map[string]string, name, ref string) error {
	defer s.App.Job(name).Downloading()()
	return s.App.Job(name).Run(context.Background(), func(ctx context.Context) error {
		return s.extractRemote7z(ctx, urlStr, files, name, ref)
	})
}

func (s *Service) extractRemote7z(ctx context.Context, urlStr string, files map[string]string, name, ref string) error {
	select {
	case one7z <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-one7z }()
	remote, archive, err := open7z(ctx, s.App, urlStr, name, ref)
	if err != nil {
		return err
	}
	left := len(files)
	// In archive order: files packed together are then unpacked in one pass.
	for _, f := range archive.File {
		dest, ok := files[slashed(f.Name)]
		if !ok || f.FileInfo().IsDir() {
			continue
		}
		if err := write7zFile(f, dest); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("unpack %s: %w", f.Name, err)
		}
		left--
	}
	if left > 0 {
		return fmt.Errorf("%d file(s) not found in the archive", left)
	}
	s.App.Logf("Download [%s]: read %.1f of %.1f MB of the archive", name, float64(remote.fetched)/1048576, float64(remote.size)/1048576)
	return nil
}

func write7zFile(f *sevenzip.File, dest string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && uint64(n) != f.UncompressedSize {
		err = fmt.Errorf("got %d of %d bytes", n, f.UncompressedSize)
	}
	return err
}

// rangeReader is an io.ReaderAt over HTTP. It keeps one block, which grows
// while reads go forward. Not safe for concurrent use.
type rangeReader struct {
	ctx            context.Context
	app            *app.App
	url, ref, name string
	size           int64
	block          []byte
	at             int64
	next           int64 // size of the next block
	fetched        int64
	start, logged  time.Time
}

func (r *rangeReader) open() error {
	r.next = rangeBlockMin
	return r.fetch(0, 32)
}

func (r *rangeReader) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		pos := off + int64(n)
		if pos >= r.size {
			return n, io.EOF
		}
		if pos < r.at || pos >= r.at+int64(len(r.block)) {
			if pos == r.at+int64(len(r.block)) {
				r.next = min(r.next*2, rangeBlockMax)
			} else {
				r.next = rangeBlockMin
			}
			if err := r.fetch(pos, r.next); err != nil {
				return n, err
			}
		}
		n += copy(p[n:], r.block[pos-r.at:])
	}
	return n, nil
}

func (r *rangeReader) fetch(off, length int64) error {
	var err error
	for attempt := 0; attempt <= app.IAChunkRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-r.ctx.Done():
				return r.ctx.Err()
			case <-time.After(time.Duration(attempt) * app.IAChunkRetryBase):
			}
		}
		if err = r.fetchOnce(off, length); err == nil {
			r.progress()
			return nil
		}
		if r.ctx.Err() != nil {
			return r.ctx.Err()
		}
	}
	return err
}

func (r *rangeReader) fetchOnce(off, length int64) error {
	req, err := http.NewRequestWithContext(r.ctx, "GET", r.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+length-1))
	req.Header.Set("Referer", r.ref)
	r.app.ApplyArchiveOrgHeaders(req)
	resp, err := r.app.IAHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("HTTP %d (expected 206 Partial Content)", resp.StatusCode)
	}
	contentRange := resp.Header.Get("Content-Range")
	size, err := strconv.ParseInt(contentRange[strings.LastIndex(contentRange, "/")+1:], 10, 64)
	if err != nil || !strings.HasPrefix(contentRange, fmt.Sprintf("bytes %d-", off)) {
		return fmt.Errorf("bad Content-Range %q", contentRange)
	}
	want := min(length, size-off)
	block := make([]byte, want)
	if _, err := io.ReadFull(resp.Body, block); err != nil {
		return err
	}
	r.size, r.block, r.at = size, block, off
	r.fetched += want
	return nil
}

func (r *rangeReader) progress() {
	now := time.Now()
	if r.name == "" || now.Sub(r.logged) < 500*time.Millisecond {
		return
	}
	r.logged = now
	mb := float64(r.fetched) / 1048576
	r.app.LogStatus(r.name, "Processing", fmt.Sprintf("Reading the 7z on archive.org: %.0f MB @ %.1f MB/s", mb, mb/max(now.Sub(r.start).Seconds(), 0.001)))
}
