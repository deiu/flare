package feedsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/deiu/flare/internal/edb"
)

// Source reads files of a feed by their path relative to the feed root, for
// example "manifest.json" or "shards/npm/snapshot-1.jsonl.zst". The caller
// closes the reader.
type Source interface {
	Get(ctx context.Context, relPath string) (io.ReadCloser, error)
	// GetManifest reads manifest.json. With validators from an earlier read,
	// an HTTP source asks the host whether it changed; notModified is true on
	// a 304 and body is then nil. A folder source always reads the file.
	GetManifest(ctx context.Context, v edb.Validators) (body []byte, nv edb.Validators, notModified bool, err error)
	// Location names where the feed is read from: the base URL of an HTTP
	// source. The stored validators belong to one location, so Sync sends them
	// only to the location they came from.
	Location() string
}

const userAgent = "flare-engine/0.1"

// Open returns the Source for a feed location: a folder path, a file:// URL
// or an http(s):// base URL.
func Open(feedURL string) (Source, error) {
	switch {
	case strings.HasPrefix(feedURL, "http://"), strings.HasPrefix(feedURL, "https://"):
		base, err := url.Parse(feedURL)
		if err != nil || base.Host == "" {
			return nil, fmt.Errorf("feedsync: bad feed URL %q", feedURL)
		}
		return &httpSource{base: base, client: newHTTPClient(), idle: idleTimeout}, nil
	case strings.HasPrefix(feedURL, "file://"):
		u, err := url.Parse(feedURL)
		// A file URL with another host would name a remote share.
		if err != nil || u.Path == "" || (u.Host != "" && u.Host != "localhost") {
			return nil, fmt.Errorf("feedsync: bad feed URL %q", feedURL)
		}
		return folderSource(u.Path), nil
	case feedURL == "":
		return nil, fmt.Errorf("feedsync: no feed location given")
	default:
		return folderSource(feedURL), nil
	}
}

// checkPath refuses a path that could leave the feed root. The manifest is
// signed, but a reader that trusts a path from a file should still not be able
// to read outside the feed because of one bad entry. The characters that a URL
// reads in a special way are refused too: "%2e%2e" would become ".." at the
// host, and "%" alone would make the URL join drop the path.
func checkPath(rel string) error {
	if rel == "." || !fs.ValidPath(rel) || strings.ContainsAny(rel, "%\\?#") ||
		strings.ContainsFunc(rel, unicode.IsControl) {
		return fmt.Errorf("feedsync: bad feed path %q", rel)
	}
	return nil
}

type folderSource string

func (s folderSource) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	if err := checkPath(rel); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.Open(filepath.Join(string(s), filepath.FromSlash(rel)))
}

func (s folderSource) Location() string { return string(s) }

func (s folderSource) GetManifest(ctx context.Context, _ edb.Validators) ([]byte, edb.Validators, bool, error) {
	rc, err := s.Get(ctx, manifestPath)
	if err != nil {
		return nil, edb.Validators{}, false, err
	}
	defer rc.Close()
	body, err := readManifestBody(rc)
	return body, edb.Validators{}, false, err
}

// readManifestBody reads one byte more than the limit, so a host that sends
// more cannot fill memory and the overrun is told from a manifest of exactly
// the limit.
func readManifestBody(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxManifestSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxManifestSize {
		return nil, errors.New("feedsync: manifest is too large")
	}
	return body, nil
}

// idleTimeout is how long a download may go without receiving a byte. A host
// that stalls after the headers must not keep the engine, and its lock,
// waiting for ever.
const idleTimeout = 60 * time.Second

type httpSource struct {
	base   *url.URL
	client *http.Client
	idle   time.Duration
}

// newHTTPClient sets timeouts for connecting and for the response headers; the
// body has an idle timeout of its own (see idleBody). It refuses a redirect to
// another host or from https to http: the request path names the user's
// ecosystems, and the engine sends requests only to the feed URL of its build or of --feed, or to the address that a manifest signed by a trusted key moves the feed to
// (docs/conventions/inventory-stays-on-the-mac.md).
func newHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   30 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
			MaxIdleConnsPerHost:   maxDownloads,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("feedsync: too many redirects")
			}
			first := via[0].URL
			if req.URL.Host != first.Host || (first.Scheme == "https" && req.URL.Scheme != "https") {
				return fmt.Errorf("feedsync: the feed host redirects to %s, which is refused", req.URL.Host)
			}
			return nil
		},
	}
}

func (s *httpSource) Location() string { return s.base.String() }

func (s *httpSource) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	rc, _, err := s.get(ctx, rel, edb.Validators{})
	return rc, err
}

// GetManifest sends If-None-Match with the stored ETag as it came (a weak one
// too), else If-Modified-Since with the stored Last-Modified. It sends nothing
// else about the Mac.
func (s *httpSource) GetManifest(ctx context.Context, v edb.Validators) ([]byte, edb.Validators, bool, error) {
	rc, h, err := s.get(ctx, manifestPath, v)
	if errors.Is(err, errNotModified) {
		return nil, v, true, nil
	}
	if err != nil {
		return nil, edb.Validators{}, false, err
	}
	defer rc.Close()
	body, err := readManifestBody(rc)
	if err != nil {
		return nil, edb.Validators{}, false, err
	}
	return body, edb.Validators{ETag: h.Get("ETag"), LastModified: h.Get("Last-Modified")}, false, nil
}

// errNotModified is the 304 answer to a conditional request.
var errNotModified = errors.New("feedsync: not modified")

func (s *httpSource) get(ctx context.Context, rel string, v edb.Validators) (io.ReadCloser, http.Header, error) {
	if err := checkPath(rel); err != nil {
		return nil, nil, err
	}
	u := s.base.JoinPath(strings.Split(rel, "/")...)
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	switch {
	case v.ETag != "":
		req.Header.Set("If-None-Match", v.ETag)
	case v.LastModified != "":
		req.Header.Set("If-Modified-Since", v.LastModified)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if resp.StatusCode == http.StatusNotModified && (v.ETag != "" || v.LastModified != "") {
		resp.Body.Close()
		cancel()
		return nil, nil, errNotModified
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, nil, fmt.Errorf("feedsync: get %s: %s", rel, resp.Status)
	}
	b := &idleBody{rc: resp.Body, cancel: cancel, idle: s.idle}
	b.timer = time.AfterFunc(s.idle, b.expire)
	return b, resp.Header, nil
}

// errIdle is the error of a body that stopped sending.
var errIdle = errors.New("feedsync: the feed host stopped sending data")

// idleBody ends a download that receives no byte for the idle time. It does
// so by cancelling the request, which fails the pending read.
type idleBody struct {
	rc       io.ReadCloser
	cancel   context.CancelFunc
	timer    *time.Timer
	idle     time.Duration
	timedOut atomic.Bool
}

func (b *idleBody) expire() {
	b.timedOut.Store(true)
	b.cancel()
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.timer.Reset(b.idle)
	}
	if err != nil && err != io.EOF && b.timedOut.Load() {
		err = errIdle
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.rc.Close()
}
