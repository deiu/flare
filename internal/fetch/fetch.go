// Package fetch is the HTTP client every pipeline source downloads through.
// It caps concurrent requests, rate-limits per host, supports conditional
// GET, writes downloads atomically and retries transient errors.
package fetch

import (
	"bytes"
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
	"sync/atomic"
	"time"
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
	// UserAgent names the program in the User-Agent header. Empty means
	// flare-pipeline, so the pipeline and every older caller are unchanged;
	// flare-release sets its own name so that its requests are not mislabelled.
	UserAgent string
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
	// Header holds every header of the answer. Only Send fills it, for the
	// upload, which reads the size and the x-amz-meta-* values of a HEAD.
	Header http.Header
}

// Result describes a Download.
type Result struct {
	NotModified  bool
	ETag         string
	LastModified string
	Size         int64
}

// StatusError is returned when the server answers with an unexpected status.
type StatusError struct {
	URL  string
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("fetch %s: unexpected status %d", e.URL, e.Code)
}

// Metrics counts what a Client did. All fields only grow, so the counts of
// one stretch of work are the difference of two snapshots (Sub).
type Metrics struct {
	Requests int64 // HTTP requests sent, each attempt of a retry counted
	// Bytes is what the client read from its network connections: the bytes on
	// the wire, so a gzip body counts as its compressed size, and the headers
	// and the TLS overhead count too. A connection that stays open (keep-alive)
	// counts as it is read, so the bytes of a response belong to the stretch
	// in which they were read.
	Bytes int64
	// LimiterWait is the time spent waiting in the rate limiter, and
	// LimiterBlocked the number of requests that had to wait at all.
	LimiterWait    time.Duration
	LimiterBlocked int64
	// RateLimitBackoff is the retry backoff after a 429 or 503 answer.
	RateLimitBackoff time.Duration
}

// Sub returns the counts that came after the snapshot o.
func (m Metrics) Sub(o Metrics) Metrics {
	return Metrics{
		Requests:         m.Requests - o.Requests,
		Bytes:            m.Bytes - o.Bytes,
		LimiterWait:      m.LimiterWait - o.LimiterWait,
		LimiterBlocked:   m.LimiterBlocked - o.LimiterBlocked,
		RateLimitBackoff: m.RateLimitBackoff - o.RateLimitBackoff,
	}
}

// Client is safe for concurrent use.
type Client struct {
	http *http.Client
	// noRedirect shares the transport of http but returns a 3xx answer as it
	// is. Send uses it so that a signed request never goes to another host.
	noRedirect *http.Client
	sem        chan struct{}
	limiters   map[string]*window
	retries    int
	baseDelay  time.Duration
	userAgent  string

	// now and sleep are the clock of the limiter, of the backoff and of the
	// wait counts; tests replace them. sleep returns early with the error of
	// ctx when it ends.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error

	requests, bytes, limiterBlocked atomic.Int64
	limiterWait, rateLimitBackoff   atomic.Int64 // nanoseconds
}

// Metrics returns a snapshot of the counters of c.
func (c *Client) Metrics() Metrics {
	return Metrics{
		Requests:         c.requests.Load(),
		Bytes:            c.bytes.Load(),
		LimiterWait:      time.Duration(c.limiterWait.Load()),
		LimiterBlocked:   c.limiterBlocked.Load(),
		RateLimitBackoff: time.Duration(c.rateLimitBackoff.Load()),
	}
}

// realSleep waits d, or until ctx ends.
func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// countingConn adds the bytes that are read from the socket to a counter.
type countingConn struct {
	net.Conn
	n *atomic.Int64
}

func (c countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.n.Add(int64(n))
	return n, err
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
	c := &Client{now: time.Now, sleep: realSleep}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	// The conn is counted below the TLS layer, so the count is the wire size.
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return countingConn{conn, &c.bytes}, nil
	}
	tr.TLSHandshakeTimeout = timeout
	tr.ResponseHeaderTimeout = timeout

	limiters := make(map[string]*window, len(o.RateLimits))
	for host, l := range o.RateLimits {
		if l.Requests <= 0 || l.Per <= 0 {
			panic(fmt.Sprintf("fetch: invalid rate limit for %q: Requests and Per must be positive, got %+v", host, l))
		}
		limiters[hostKey(host)] = &window{n: l.Requests, per: l.Per, c: c}
	}
	c.http = &http.Client{Transport: tr}
	c.noRedirect = &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	c.sem = make(chan struct{}, conc)
	c.limiters = limiters
	c.retries = retries
	c.baseDelay = defaultBaseDelay
	c.userAgent = userAgent
	if o.UserAgent != "" {
		c.userAgent = o.UserAgent
	}
	return c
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
// The rate limit is waited for before taking a slot, and the slot is released
// during retry backoff.
func (c *Client) Get(ctx context.Context, rawURL string, cond Conditional, hdr http.Header) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	resp, release, err := c.withRetry(ctx, u, true, func() (*http.Response, error) {
		return c.do(ctx, u, cond, hdr)
	})
	if err != nil {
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

// withRetry runs send until it gets a 2xx answer (or 304, when ok304), or
// fails for good, and returns the response together with the release func for
// the concurrency slot it holds. Get and Send share it so that both retry,
// back off and count in the same way.
func (c *Client) withRetry(ctx context.Context, u *url.URL, ok304 bool, send func() (*http.Response, error)) (*http.Response, func(), error) {
	delay := c.baseDelay
	lim := c.limiterFor(u)
	for attempt := 0; ; attempt++ {
		if lim != nil {
			if err := lim.wait(ctx); err != nil {
				return nil, nil, err
			}
		}
		select {
		case c.sem <- struct{}{}:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		release := func() { <-c.sem }

		resp, err := send()
		var wait time.Duration
		var retryable, rateLimited bool
		switch {
		case err != nil:
			release()
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			err = fmt.Errorf("fetch %s: %w", u, err)
			retryable = true
		case (ok304 && resp.StatusCode == http.StatusNotModified) || (resp.StatusCode >= 200 && resp.StatusCode < 300):
			return resp, release, nil
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			release()
			err = &StatusError{URL: u.String(), Code: resp.StatusCode}
			retryable = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
			rateLimited = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable
			if d, ok := parseRetryAfter(resp.Header.Get("Retry-After"), c.now()); ok {
				wait = d
			}
		}
		if !retryable || attempt >= c.retries {
			return nil, nil, err
		}
		if wait == 0 {
			wait = delay
		}
		delay *= 2
		// The time waited counts also when ctx ends the wait.
		slept := c.now()
		serr := c.sleep(ctx, wait)
		if rateLimited {
			c.rateLimitBackoff.Add(int64(c.now().Sub(slept)))
		}
		if serr != nil {
			return nil, nil, serr
		}
	}
}

// Send sends one request with any method and an optional body, for the
// upload (spec 5.12). It holds a concurrency slot, sets the User-Agent of the
// client (Options.UserAgent, default flare-pipeline), counts the request in Metrics, and retries a 429 or a 5xx
// answer with the same body, as Get does. It never follows a redirect: a 3xx
// answer is a *StatusError, so a signed request never goes to another host
// (R387). A 2xx answer returns its body; any other answer is a *StatusError,
// so a caller tells a 404 of HEAD from a failure with errors.As.
// Metrics.Bytes stays the bytes read; the caller counts the bytes it sends.
func (c *Client) Send(ctx context.Context, method, rawURL string, body []byte, hdr http.Header) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	resp, release, err := c.withRetry(ctx, u, false, func() (*http.Response, error) {
		// A fresh reader for each attempt, so a retry sends the whole body.
		var r io.Reader
		if len(body) > 0 {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
		if err != nil {
			return nil, err
		}
		for k, vs := range hdr {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		req.Header.Set("User-Agent", c.userAgent)
		c.requests.Add(1)
		return c.noRedirect.Do(req)
	})
	if err != nil {
		return nil, err
	}
	return &Response{
		Status:       resp.StatusCode,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		Header:       resp.Header,
		Body:         &slotBody{ReadCloser: resp.Body, release: release},
	}, nil
}

func (c *Client) do(ctx context.Context, u *url.URL, cond Conditional, hdr http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("User-Agent", c.userAgent)
	if cond.ETag != "" {
		req.Header.Set("If-None-Match", cond.ETag)
	}
	if cond.LastModified != "" {
		req.Header.Set("If-Modified-Since", cond.LastModified)
	}
	c.requests.Add(1)
	return c.http.Do(req)
}

func (c *Client) limiterFor(u *url.URL) *window {
	if l, ok := c.limiters[hostKey(u.Host)]; ok {
		return l
	}
	return c.limiters[hostKey(u.Hostname())]
}

// hostKey lowercases a host and drops a default port (:80, :443).
func hostKey(h string) string {
	h = strings.ToLower(h)
	h = strings.TrimSuffix(h, ":443")
	return strings.TrimSuffix(h, ":80")
}

// window is a sliding-window limiter: at most n request starts in any
// interval of length per.
type window struct {
	c      *Client // its clock and its counters
	mu     sync.Mutex
	n      int
	per    time.Duration
	starts []time.Time // oldest first, at most n entries
}

func (w *window) wait(ctx context.Context) error {
	var blockedSince time.Time
	var blocked bool
	// The time that was spent waiting counts also when ctx ends the wait.
	defer func() {
		if blocked {
			w.c.limiterBlocked.Add(1)
			w.c.limiterWait.Add(int64(w.c.now().Sub(blockedSince)))
		}
	}()
	for {
		w.mu.Lock()
		now := w.c.now()
		if len(w.starts) >= w.n && now.Sub(w.starts[0]) >= w.per {
			w.starts = w.starts[1:]
		}
		if len(w.starts) < w.n {
			w.starts = append(w.starts, now)
			w.mu.Unlock()
			return nil
		}
		d := w.starts[0].Add(w.per).Sub(now)
		w.mu.Unlock()
		if !blocked {
			blocked, blockedSince = true, now
		}
		if err := w.c.sleep(ctx, d); err != nil {
			return err
		}
	}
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
