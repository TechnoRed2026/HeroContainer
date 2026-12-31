// Package download fetches files over HTTPS and checks them before they are used.
package download

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/version"
)

const (
	workers  = 12
	tries    = 4
	stall    = 45 * time.Second
	maxReply = 64 << 20 // no list or description is anywhere near this
)

// UserAgent tells the servers who is asking, as Modrinth requires.
const UserAgent = "TechnoRed2026/HeroContainer/" + version.Number + " (github.com/TechnoRed2026/HeroContainer)"

// Client downloads.
type Client struct {
	HTTP *http.Client
	Wait time.Duration // before the second try; it doubles after that
}

// New returns a client for the internet.
func New() *Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	t.MaxIdleConnsPerHost = workers
	return &Client{HTTP: &http.Client{Transport: t, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return secure(r.URL)
	}}, Wait: time.Second}
}

func secure(u *url.URL) error {
	if u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("refusing %q: not a secure address", u.Redacted())
	}
	return nil
}

// StatusError is an answer that is not a success.
type StatusError struct {
	Code int
	Host string
	Body []byte // the beginning of the answer
}

func (e *StatusError) Error() string {
	switch {
	case e.Code == http.StatusTooManyRequests:
		return e.Host + " says there were too many requests; wait a minute and try again"
	case e.Code >= 500:
		return fmt.Sprintf("%s has a problem right now (%d); try again later", e.Host, e.Code)
	}
	return fmt.Sprintf("%s answered %d", e.Host, e.Code)
}

// IsNotFound reports whether the server said there is no such thing.
func IsNotFound(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Code == http.StatusNotFound
}

// Offline reports whether err means that a server could not be reached, rather
// than that it refused.
func Offline(err error) bool {
	var u *url.Error
	return errors.As(err, &u) && !errors.Is(err, context.Canceled)
}

func (c *Client) once(ctx context.Context, method, address string, header http.Header, body []byte, use func(io.Reader) error) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	if err := secure(u); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for k, v := range header {
		r.Header[k] = v
	}
	r.Header.Set("User-Agent", UserAgent)
	res, err := c.HTTP.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		start, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return &StatusError{Code: res.StatusCode, Host: u.Host, Body: start}
	}
	// A connection that goes quiet is given up, instead of waiting forever.
	quiet := time.AfterFunc(stall, cancel)
	defer quiet.Stop()
	return use(&alive{r: res.Body, tick: func() { quiet.Reset(stall) }})
}

type alive struct {
	r    io.Reader
	tick func()
}

func (a *alive) Read(b []byte) (int, error) {
	n, err := a.r.Read(b)
	a.tick()
	return n, err
}

func retry(err error) bool {
	var s *StatusError
	if errors.As(err, &s) {
		return s.Code == http.StatusTooManyRequests || s.Code >= 500
	}
	return true
}

func (c *Client) do(ctx context.Context, method, address string, header http.Header, body []byte, use func(io.Reader) error) error {
	wait := c.Wait
	for try := 1; ; try++ {
		err := c.once(ctx, method, address, header, body, use)
		if err == nil || try == tries || ctx.Err() != nil || !retry(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait *= 2
	}
}

// Bytes fetches a small file.
func (c *Client) Bytes(ctx context.Context, address string) ([]byte, error) {
	var out []byte
	err := c.do(ctx, http.MethodGet, address, nil, nil, func(r io.Reader) (err error) {
		out, err = io.ReadAll(io.LimitReader(r, maxReply))
		return err
	})
	return out, err
}

// Stream writes a file to w, which is emptied before another try.
func (c *Client) Stream(ctx context.Context, address string, w *os.File) error {
	return c.do(ctx, http.MethodGet, address, nil, nil, func(r io.Reader) error {
		if _, err := w.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err := w.Truncate(0); err != nil {
			return err
		}
		_, err := io.Copy(w, r)
		return err
	})
}

// JSON fetches a description into v.
func (c *Client) JSON(ctx context.Context, address string, v any) error {
	return c.Send(ctx, http.MethodGet, address, nil, nil, v)
}

// Send makes a request with a body and reads the JSON answer into v.
func (c *Client) Send(ctx context.Context, method, address string, header http.Header, body []byte, v any) error {
	return c.do(ctx, method, address, header, body, func(r io.Reader) error {
		return json.NewDecoder(io.LimitReader(r, maxReply)).Decode(v)
	})
}

// File is one file to have on disk.
type File struct {
	URL    string
	Path   string
	SHA1   string // at least one checksum, unless the server offers none
	SHA512 string
	SHA256 string
	Size   int64 // 0 when unknown
	// Local are files on this PC that may be the same. One is used only when its
	// checksum is right; otherwise the file is downloaded.
	Local []string
}

// Have reports whether the file is already there. Files only get their final
// name after their checksum was right, so the size is enough afterwards.
func (f File) Have() bool {
	info, err := os.Stat(f.Path)
	return err == nil && info.Mode().IsRegular() && (f.Size <= 0 || info.Size() == f.Size)
}

// Progress is called often, from several goroutines but never at once.
type Progress func(done, total int64)

// All downloads the files that are missing.
func (c *Client) All(ctx context.Context, files []File, report Progress) error {
	var todo []File
	seen := map[string]bool{}
	var total, done int64
	for _, f := range files {
		if seen[f.Path] || f.Have() {
			continue
		}
		seen[f.Path] = true
		todo = append(todo, f)
		total += max(f.Size, 1)
	}
	if len(todo) == 0 {
		return nil
	}
	var mu sync.Mutex
	last := time.Time{}
	add := func(n int64) {
		mu.Lock()
		defer mu.Unlock()
		done += n
		if report != nil && (time.Since(last) > 100*time.Millisecond || done >= total) {
			last = time.Now()
			report(min(done, total), total)
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	jobs := make(chan File)
	var wg sync.WaitGroup
	for range min(workers, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if err := c.one(ctx, f, add); err != nil {
					cancel(fmt.Errorf("download %s: %w", filepath.Base(f.Path), err))
				}
			}
		}()
	}
feed:
	for _, f := range todo {
		select {
		case jobs <- f:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	return context.Cause(ctx)
}

func (c *Client) one(ctx context.Context, f File, add func(int64)) error {
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	save := func(r io.Reader) error {
		tmp, err := os.CreateTemp(filepath.Dir(f.Path), ".part-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name()) // gone already after a successful rename
		var got int64
		counted := &counter{r: r, add: func(n int64) {
			got += n
			if f.Size > 0 {
				add(n)
			}
		}}
		err = errors.Join(Check(tmp, counted, f), tmp.Close())
		if err == nil {
			err = os.Rename(tmp.Name(), f.Path)
		}
		if err != nil {
			if f.Size > 0 {
				add(-got) // it will be fetched again
			}
			return err
		}
		if f.Size <= 0 {
			add(1)
		}
		return nil
	}
	for _, name := range f.Local {
		if in, err := os.Open(name); err == nil {
			err = save(in)
			in.Close()
			if err == nil {
				return nil
			}
		}
	}
	return c.do(ctx, http.MethodGet, f.URL, nil, nil, save)
}

type counter struct {
	r   io.Reader
	add func(int64)
}

func (c *counter) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.add(int64(n))
	return n, err
}

// Check copies from to w and compares the size and the checksums.
func Check(w io.Writer, from io.Reader, f File) error {
	type sum struct {
		want string
		h    hash.Hash
	}
	var sums []sum
	out := []io.Writer{w}
	for _, s := range []sum{{f.SHA1, sha1.New()}, {f.SHA512, sha512.New()}, {f.SHA256, sha256.New()}} {
		if s.want != "" {
			sums, out = append(sums, s), append(out, s.h)
		}
	}
	n, err := io.Copy(io.MultiWriter(out...), from)
	if err != nil {
		return err
	}
	if f.Size > 0 && n != f.Size {
		return fmt.Errorf("it is %s bytes long instead of %d", strconv.FormatInt(n, 10), f.Size)
	}
	for _, s := range sums {
		if !strings.EqualFold(hex.EncodeToString(s.h.Sum(nil)), s.want) {
			return errors.New("its checksum is wrong, so it was thrown away")
		}
	}
	return nil
}
