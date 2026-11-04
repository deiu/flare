package feedsync

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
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
		return &httpSource{base: base, client: newHTTPClient()}, nil
	case strings.HasPrefix(feedURL, "file://"):
		u, err := url.Parse(feedURL)
		if err != nil || u.Path == "" {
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
// to read outside the feed because of one bad entry.
func checkPath(rel string) error {
	if rel == "." || !fs.ValidPath(rel) {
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

type httpSource struct {
	base   *url.URL
	client *http.Client
}

// newHTTPClient sets timeouts for connecting and for the response headers,
// but none for the body: a shard can be large, and the context ends a run.
func newHTTPClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConnsPerHost:   maxDownloads,
	}}
}

func (s *httpSource) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	if err := checkPath(rel); err != nil {
		return nil, err
	}
	u := s.base.JoinPath(strings.Split(rel, "/")...)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("feedsync: get %s: %s", rel, resp.Status)
	}
	return resp.Body, nil
}
