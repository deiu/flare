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
)

// Source reads files of a feed by their path relative to the feed root, for
// example "manifest.json" or "shards/npm/snapshot-1.jsonl.zst". The caller
// closes the reader.
type Source interface {
	Get(ctx context.Context, relPath string) (io.ReadCloser, error)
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
// ecosystems, and the engine sends requests only to the configured feed URL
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

func (s *httpSource) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	if err := checkPath(rel); err != nil {
		return nil, err
	}
	u := s.base.JoinPath(strings.Split(rel, "/")...)
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("feedsync: get %s: %s", rel, resp.Status)
	}
	b := &idleBody{rc: resp.Body, cancel: cancel, idle: s.idle}
	b.timer = time.AfterFunc(s.idle, b.expire)
	return b, nil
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
