// Package fetch is the HTTP client every pipeline source downloads through.
// It caps concurrent requests, rate-limits per host, supports conditional
// GET, writes downloads atomically and retries transient errors.
package fetch

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	userAgent          = "flare-pipeline/0.1"
	defaultConcurrency = 8
	defaultRetries     = 3
	defaultTimeout     = 60 * time.Second
	defaultBaseDelay   = time.Second
	maxRetryAfter      = 60 * time.Second
)

// Limit allows Requests requests per Per interval (burst = Requests).
type Limit struct {
	Requests int
	Per      time.Duration
}

// Options configures a Client. Retries 0 means the default (3); a negative
// value means no retries. Timeout 0 means 60 s per attempt for connecting and
// reading response headers; body reads are not capped.
type Options struct {
	Concurrency int
	RateLimits  map[string]Limit // keyed by URL host (host:port, or bare hostname)
	Retries     int
	Timeout     time.Duration
}

// Conditional carries validators from an earlier response.
type Conditional struct {
	ETag         string
	LastModified string
}

// Response is a successful (2xx or 304) response. Body is nil for 304.
// The caller must close Body, which also frees the concurrency slot.
type Response struct {
	Status       int
	Body         io.ReadCloser
	ETag         string
	LastModified string
}

// Result describes a Download.
type Result struct {
	NotModified  bool
	ETag         string
	LastModified string
	Size         int64
}

// Client is safe for concurrent use.
type Client struct {
	http      *http.Client
	sem       chan struct{}
	limiters  map[string]*rate.Limiter
	retries   int
	baseDelay time.Duration
}

// New builds a Client.
func New(o Options) *Client {
	conc := o.Concurrency
	if conc <= 0 {
		conc = defaultConcurrency
	}
	retries := o.Retries
	switch {
	case retries == 0:
		retries = defaultRetries
	case retries < 0:
		retries = 0
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = timeout
	tr.ResponseHeaderTimeout = timeout

	limiters := make(map[string]*rate.Limiter, len(o.RateLimits))
	for host, l := range o.RateLimits {
		if l.Requests <= 0 || l.Per <= 0 {
			continue
		}
		limiters[host] = rate.NewLimiter(rate.Limit(float64(l.Requests)/l.Per.Seconds()), l.Requests)
	}
	return &Client{
		http:      &http.Client{Transport: tr},
		sem:       make(chan struct{}, conc),
		limiters:  limiters,
		retries:   retries,
		baseDelay: defaultBaseDelay,
	}
}

// slotBody releases the concurrency slot when the body is closed.
type slotBody struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (b *slotBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return err
}

// Get performs a GET with conditional headers. The concurrency slot is held
// until the caller closes Response.Body (or, for 304 and errors, until return).
func (c *Client) Get(ctx context.Context, rawURL string, cond Conditional, hdr http.Header) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	release := func() { <-c.sem }

	resp, err := c.getWithRetry(ctx, u, cond, hdr)
	if err != nil {
		release()
		return nil, err
	}
	out := &Response{
		Status:       resp.StatusCode,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
	}
	if resp.StatusCode == http.StatusNotModified {
		_ = resp.Body.Close()
		release()
		return out, nil
	}
	out.Body = &slotBody{ReadCloser: resp.Body, release: release}
	return out, nil
}

func (c *Client) getWithRetry(ctx context.Context, u *url.URL, cond Conditional, hdr http.Header) (*http.Response, error) {
	delay := c.baseDelay
	for attempt := 0; ; attempt++ {
		resp, err := c.once(ctx, u, cond, hdr)
		var wait time.Duration
		var retryable bool
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			err = fmt.Errorf("fetch %s: %w", u, err)
			retryable = true
		case resp.StatusCode == http.StatusNotModified || (resp.StatusCode >= 200 && resp.StatusCode < 300):
			return resp, nil
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			err = fmt.Errorf("fetch %s: unexpected status %d", u, resp.StatusCode)
			retryable = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
			if d, ok := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
				wait = d
			}
		}
		if !retryable || attempt >= c.retries {
			return nil, err
		}
		if wait == 0 {
			wait = delay
		}
		delay *= 2
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		}
	}
}

func (c *Client) once(ctx context.Context, u *url.URL, cond Conditional, hdr http.Header) (*http.Response, error) {
	if l := c.limiterFor(u); l != nil {
		if err := l.Wait(ctx); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("User-Agent", userAgent)
	if cond.ETag != "" {
		req.Header.Set("If-None-Match", cond.ETag)
	}
	if cond.LastModified != "" {
		req.Header.Set("If-Modified-Since", cond.LastModified)
	}
	return c.http.Do(req)
}

func (c *Client) limiterFor(u *url.URL) *rate.Limiter {
	if l, ok := c.limiters[u.Host]; ok {
		return l
	}
	return c.limiters[u.Hostname()]
}

// parseRetryAfter reads delta-seconds or an HTTP date, capped at 60 s.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	var d time.Duration
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
		if d < 0 {
			d = 0
		}
	} else {
		return 0, false
	}
	return min(d, maxRetryAfter), true
}

// Download fetches rawURL into dest through dest+".part", renaming on success.
// On 304 the existing dest is left untouched. dest never holds partial data.
func (c *Client) Download(ctx context.Context, rawURL, dest string, cond Conditional) (Result, error) {
	resp, err := c.Get(ctx, rawURL, cond, nil)
	if err != nil {
		return Result{}, err
	}
	if resp.Status == http.StatusNotModified {
		return Result{NotModified: true, ETag: cond.ETag, LastModified: cond.LastModified}, nil
	}
	defer resp.Body.Close() // holds the slot until the file is written

	part := dest + ".part"
	n, err := writeFile(part, resp.Body)
	if err != nil {
		_ = os.Remove(part)
		return Result{}, fmt.Errorf("download %s: %w", rawURL, err)
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return Result{}, fmt.Errorf("download %s: %w", rawURL, err)
	}
	return Result{ETag: resp.ETag, LastModified: resp.LastModified, Size: n}, nil
}

func writeFile(path string, r io.Reader) (int64, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, err
	}
	return n, nil
}
