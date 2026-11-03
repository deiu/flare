package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrencyLimit(t *testing.T) {
	var inflight, maxSeen atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inflight.Add(1)
		for {
			m := maxSeen.Load()
			if n <= m || maxSeen.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		inflight.Add(-1)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := New(Options{Concurrency: 8})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
			if err != nil {
				t.Error(err)
				return
			}
			_ = resp.Body.Close()
		}()
	}
	wg.Wait()
	if got := maxSeen.Load(); got > 8 || got < 2 {
		t.Fatalf("max in flight = %d, want 2..8", got)
	}
}

func TestConcurrencySlotHeldUntilBodyClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := New(Options{Concurrency: 1})
	first, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Get(ctx, srv.URL, Conditional{}, nil); err == nil {
		t.Fatal("second Get succeeded while first body was open")
	}
	_ = first.Body.Close()
	_ = first.Body.Close() // double close must not release twice
	resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func TestRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	// Burst 5, refill one token per 60 ms: requests 6..10 wait, so 10 take >= 300 ms.
	c := New(Options{RateLimits: map[string]Limit{u.Host: {Requests: 5, Per: 300 * time.Millisecond}}})
	start := time.Now()
	for i := 0; i < 10; i++ {
		resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if el := time.Since(start); el < 290*time.Millisecond {
		t.Fatalf("10 requests took %v, want >= 300ms", el)
	}
}

func TestRateLimitRespectsContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := New(Options{RateLimits: map[string]Limit{u.Host: {Requests: 1, Per: time.Hour}}})
	resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Get(ctx, srv.URL, Conditional{}, nil); err == nil {
		t.Fatal("expected context error")
	}
}

func TestConditional304(t *testing.T) {
	var gotINM, gotIMS string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotINM, gotIMS = r.Header.Get("If-None-Match"), r.Header.Get("If-Modified-Since")
		if gotINM == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write([]byte("new"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "f.json")
	if err := os.WriteFile(dest, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(Options{})
	lm := "Mon, 02 Jan 2006 15:04:05 GMT"
	res, err := c.Download(context.Background(), srv.URL, dest, Conditional{ETag: `"v1"`, LastModified: lm})
	if err != nil {
		t.Fatal(err)
	}
	if !res.NotModified {
		t.Fatal("NotModified = false")
	}
	if gotINM != `"v1"` || gotIMS != lm {
		t.Fatalf("conditional headers = %q, %q", gotINM, gotIMS)
	}
	if b, _ := os.ReadFile(dest); string(b) != "old" {
		t.Fatalf("file changed: %q", b)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Fatal(".part left behind")
	}

	resp, err := c.Get(context.Background(), srv.URL, Conditional{ETag: `"v1"`}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 304 || resp.Body != nil {
		t.Fatalf("Get 304: status %d, body nil=%v", resp.Status, resp.Body == nil)
	}
}

func TestDownloadWritesFileAndValidators(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"abc"`)
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "f.json")
	res, err := New(Options{}).Download(context.Background(), srv.URL, dest, Conditional{})
	if err != nil {
		t.Fatal(err)
	}
	if res.NotModified || res.Size != 5 || res.ETag != `"abc"` || res.LastModified == "" {
		t.Fatalf("result = %+v", res)
	}
	if b, _ := os.ReadFile(dest); string(b) != "hello" {
		t.Fatalf("content %q", b)
	}
}

func TestDownloadAtomic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "f.json")
	if _, err := New(Options{Retries: -1}).Download(context.Background(), srv.URL, dest, Conditional{}); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("dest exists after failed download")
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Fatal(".part left behind")
	}
}

func TestUserAgent(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
	}))
	defer srv.Close()
	resp, err := New(Options{}).Get(context.Background(), srv.URL, Conditional{}, http.Header{"X-Test": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if ua != "flare-pipeline/0.1" {
		t.Fatalf("User-Agent = %q", ua)
	}
}

func TestRetry503(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	c := New(Options{})
	c.baseDelay = time.Millisecond
	resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.Status != 200 || calls.Load() != 3 {
		t.Fatalf("status %d, calls %d", resp.Status, calls.Load())
	}
}

func TestRetryExhaustedAndStatusError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := New(Options{})
	c.baseDelay = time.Millisecond
	_, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err == nil || calls.Load() != 4 {
		t.Fatalf("err %v, calls %d, want error and 4 calls", err, calls.Load())
	}
	for _, want := range []string{"500", srv.URL} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
}

func TestNoRetryOn404AndNegativeRetries(t *testing.T) {
	var calls atomic.Int32
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	c := New(Options{})
	c.baseDelay = time.Millisecond
	if _, err := c.Get(context.Background(), srv.URL, Conditional{}, nil); err == nil || calls.Load() != 1 {
		t.Fatalf("404: err %v calls %d", err, calls.Load())
	}
	calls.Store(0)
	status = http.StatusServiceUnavailable
	c = New(Options{Retries: -1})
	if _, err := c.Get(context.Background(), srv.URL, Conditional{}, nil); err == nil || calls.Load() != 1 {
		t.Fatalf("no retries: err %v calls %d", err, calls.Load())
	}
}

func TestRetryAfterHonored(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
	}))
	defer srv.Close()
	c := New(Options{})
	c.baseDelay = time.Millisecond
	start := time.Now()
	resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if el := time.Since(start); el < 900*time.Millisecond {
		t.Fatalf("waited %v, want about 1s", el)
	}
}

func TestRetryAfterParse(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"5":    5 * time.Second,
		"3600": 60 * time.Second,
		now.Add(10 * time.Second).UTC().Format(http.TimeFormat): 10 * time.Second,
		now.Add(time.Hour).UTC().Format(http.TimeFormat):        60 * time.Second,
	}
	for in, want := range cases {
		got, ok := parseRetryAfter(in, now)
		if !ok || got != want {
			t.Errorf("parseRetryAfter(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	if _, ok := parseRetryAfter("junk", now); ok {
		t.Error("junk parsed")
	}
}
