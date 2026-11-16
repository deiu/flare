package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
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

	c := New(Options{RateLimits: map[string]Limit{u.Host: {Requests: 5, Per: 300 * time.Millisecond}}})
	start := time.Now()
	for i := 0; i < 6; i++ {
		resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if el := time.Since(start); el < 300*time.Millisecond {
		t.Fatalf("6 requests took %v, want >= 300ms", el)
	}
}

func TestRateLimitSlidingWindow(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := New(Options{RateLimits: map[string]Limit{u.Host: {Requests: 5, Per: 300 * time.Millisecond}}})
	for i := 0; i < 12; i++ {
		resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	// Any 6 consecutive starts must span about Per or more (tolerance for server-side jitter).
	for i := 0; i+5 < len(starts); i++ {
		if d := starts[i+5].Sub(starts[i]); d < 280*time.Millisecond {
			t.Fatalf("starts %d..%d span %v, more than 5 in one window", i, i+5, d)
		}
	}
}

func TestRateWaitDoesNotBlockOtherHosts(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer fast.Close()
	su, _ := url.Parse(slow.URL)
	c := New(Options{Concurrency: 8, RateLimits: map[string]Limit{su.Host: {Requests: 1, Per: 2 * time.Second}}})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if resp, err := c.Get(ctx, slow.URL, Conditional{}, nil); err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	resp, err := c.Get(context.Background(), fast.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if el := time.Since(start); el > 200*time.Millisecond {
		t.Fatalf("other host delayed %v", el)
	}
	cancel()
	wg.Wait()
}

func TestBackoffReleasesSlot(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/flaky" && calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	c := New(Options{Concurrency: 1})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if resp, err := c.Get(context.Background(), srv.URL+"/flaky", Conditional{}, nil); err == nil {
			_ = resp.Body.Close()
		}
	}()
	time.Sleep(200 * time.Millisecond) // first attempt failed, now backing off
	start := time.Now()
	resp, err := c.Get(context.Background(), srv.URL+"/other", Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if el := time.Since(start); el > 200*time.Millisecond {
		t.Fatalf("slot held during backoff, waited %v", el)
	}
	<-done
}

func TestInvalidLimitPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	New(Options{RateLimits: map[string]Limit{"x": {Requests: 0, Per: time.Second}}})
}

func TestHostKeyNormalization(t *testing.T) {
	for in, want := range map[string]string{"Example.COM:443": "example.com", "example.com:80": "example.com", "a.b:8080": "a.b:8080"} {
		if got := hostKey(in); got != want {
			t.Errorf("hostKey(%q) = %q, want %q", in, got, want)
		}
	}
	c := New(Options{RateLimits: map[string]Limit{"API.Example.com": {Requests: 1, Per: time.Second}}})
	u, _ := url.Parse("https://api.example.com:443/x")
	if c.limiterFor(u) == nil {
		t.Fatal("limit not matched")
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

// fakeClock is the clock of a Client in a test: sleeping moves the time and
// takes none.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeClock) sleep(_ context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
	return nil
}

func withFakeClock(c *Client) *fakeClock {
	f := &fakeClock{t: time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)}
	c.now, c.sleep = f.now, f.sleep
	return f
}

func getAll(t *testing.T, c *Client, u string) {
	t.Helper()
	resp, err := c.Get(context.Background(), u, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func TestMetricsCountEachAttemptAsARequestAndNoBackoffForA500(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError) // one retry
			return
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	c := New(Options{})
	withFakeClock(c)
	before := c.Metrics()
	getAll(t, c, srv.URL)
	got := c.Metrics().Sub(before)
	if got.Requests != 2 {
		t.Fatalf("metrics = %+v, want 2 requests (the retry counts)", got)
	}
	if got.RateLimitBackoff != 0 || got.LimiterBlocked != 0 {
		t.Fatalf("metrics = %+v, a 500 is no rate limit answer", got)
	}
}

// The count is what came over the socket: a gzip body counts as its
// compressed size, not as the text that Go decodes from it.
func TestMetricsCountTheCompressedBytesOfAGzipBody(t *testing.T) {
	plain := bytes.Repeat([]byte("flare "), 20_000) // 120000 bytes, very compressible
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write(plain)
	_ = zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(packed.Bytes())
	}))
	defer srv.Close()
	c := New(Options{})
	withFakeClock(c)
	resp, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if len(decoded) != len(plain) {
		t.Fatalf("decoded %d bytes, want %d", len(decoded), len(plain))
	}
	got := c.Metrics().Bytes
	// The wire has the compressed body and the headers, never the decoded size.
	if got < int64(packed.Len()) || got >= int64(len(plain))/2 {
		t.Fatalf("Bytes = %d; want the compressed size %d plus headers, far under the decoded %d", got, packed.Len(), len(plain))
	}
}

func TestMetricsCountTheWaitsOfTheRateLimiter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := New(Options{RateLimits: map[string]Limit{u.Host: {Requests: 2, Per: 10 * time.Second}}})
	withFakeClock(c)
	for range 3 {
		getAll(t, c, srv.URL)
	}
	got := c.Metrics()
	if got.LimiterBlocked != 1 || got.LimiterWait != 10*time.Second {
		t.Fatalf("metrics = %+v, want one blocked request that waited 10s", got)
	}
}

func TestMetricsCountTheBackoffAfterA429OrA503Answer(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					w.Header().Set("Retry-After", "7")
					w.WriteHeader(status)
				}
			}))
			defer srv.Close()
			c := New(Options{})
			withFakeClock(c)
			getAll(t, c, srv.URL)
			if got := c.Metrics().RateLimitBackoff; got != 7*time.Second {
				t.Fatalf("RateLimitBackoff = %v, want 7s", got)
			}
		})
	}
}

// A backoff that the context ends early still counts the time that passed.
func TestMetricsCountTheBackoffThatTheContextEndsEarly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := New(Options{})
	f := withFakeClock(c)
	c.sleep = func(ctx context.Context, d time.Duration) error {
		_ = f.sleep(ctx, 3*time.Second) // the context ends 3s into the 7s
		return context.Canceled
	}
	if _, err := c.Get(context.Background(), srv.URL, Conditional{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := c.Metrics().RateLimitBackoff; got != 3*time.Second {
		t.Fatalf("RateLimitBackoff = %v, want 3s", got)
	}
}

func TestSendRetriesWithTheSameBody(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, r.Method+" "+string(b)+" auth="+r.Header.Get("Authorization"))
		n := len(bodies)
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("stored"))
	}))
	defer srv.Close()
	c := New(Options{})
	withFakeClock(c)
	resp, err := c.Send(context.Background(), http.MethodPut, srv.URL+"/a", []byte("payload"), http.Header{"Authorization": {"x"}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if string(got) != "stored" || resp.Status != 200 {
		t.Fatalf("status %d, body %q", resp.Status, got)
	}
	if len(bodies) != 2 || bodies[0] != "PUT payload auth=x" || bodies[1] != "PUT payload auth=x" {
		t.Fatalf("the server saw %q", bodies)
	}
	if m := c.Metrics(); m.Requests != 2 {
		t.Fatalf("requests = %d, want 2", m.Requests)
	}
}

func TestSendDoesNotFollowARedirect(t *testing.T) {
	var second atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		second.Add(1)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c := New(Options{})
	withFakeClock(c)
	_, err := c.Send(context.Background(), http.MethodPut, srv.URL, []byte("x"), nil)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusTemporaryRedirect {
		t.Fatalf("err = %v, want a StatusError with code 307", err)
	}
	if second.Load() != 0 {
		t.Fatal("the redirect target got a request")
	}
}

func TestGetStillFollowsARedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("there"))
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	getAll(t, New(Options{}), srv.URL)
}

func TestSendReturnsTheResponseHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Amz-Meta-Sha256", "abc")
		w.Header().Set("Content-Length", "7")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := New(Options{})
	withFakeClock(c)
	resp, err := c.Send(context.Background(), http.MethodHead, srv.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("X-Amz-Meta-Sha256") != "abc" || resp.Header.Get("Content-Length") != "7" {
		t.Fatalf("headers: %v", resp.Header)
	}
}

func TestSendDoesNotRetryA403(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c := New(Options{})
	withFakeClock(c)
	_, err := c.Send(context.Background(), http.MethodPut, srv.URL, []byte("x"), nil)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("err = %v, want a StatusError with code 403", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestSendCarriesTheUserAgentAndTheHeaders(t *testing.T) {
	var ua, custom, method string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, custom, method = r.Header.Get("User-Agent"), r.Header.Get("X-Test"), r.Method
	}))
	defer srv.Close()
	resp, err := New(Options{}).Send(context.Background(), http.MethodHead, srv.URL, nil, http.Header{"X-Test": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if ua != "flare-pipeline/0.1" || custom != "1" || method != http.MethodHead {
		t.Fatalf("User-Agent %q, X-Test %q, method %q", ua, custom, method)
	}
}

// agentsSeen runs Get and Send against a server and returns the User-Agent
// of each request.
func agentsSeen(t *testing.T, c *Client) (get, send string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			get = r.UserAgent()
		} else {
			send = r.UserAgent()
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	r, err := c.Get(context.Background(), srv.URL, Conditional{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	r, err = c.Send(context.Background(), http.MethodHead, srv.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	return get, send
}

func TestAClientSendsItsOwnUserAgent(t *testing.T) {
	get, send := agentsSeen(t, New(Options{UserAgent: "flare-release"}))
	if get != "flare-release" || send != "flare-release" {
		t.Errorf("Get sent %q and Send sent %q, want flare-release", get, send)
	}
}

func TestTheDefaultUserAgentStaysFlarePipeline(t *testing.T) {
	get, send := agentsSeen(t, New(Options{}))
	if !strings.HasPrefix(get, "flare-pipeline") || !strings.HasPrefix(send, "flare-pipeline") {
		t.Errorf("Get sent %q and Send sent %q, want flare-pipeline", get, send)
	}
}
