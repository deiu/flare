package epss

import (
	"bytes"
	"compress/gzip"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

type fake struct {
	body   []byte
	status int
	etag   string
	gotINM []string
}

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// setup serves the fixture behind a redirect, like the real URL.
func setup(t *testing.T) (*source.Env, *fake) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "epss.csv.gz"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{body: b, etag: `"e1"`}
	mux := http.NewServeMux()
	mux.HandleFunc("/current", func(w http.ResponseWriter, r *http.Request) {
		f.gotINM = append(f.gotINM, r.Header.Get("If-None-Match"))
		http.Redirect(w, r, "/epss_scores-2026-11-03.csv.gz", http.StatusFound)
	})
	mux.HandleFunc("/epss_scores-2026-11-03.csv.gz", func(w http.ResponseWriter, r *http.Request) {
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		w.Header().Set("ETag", f.etag)
		if r.Header.Get("If-None-Match") == f.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(f.body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &source.Env{Store: st, Fetch: fetch.New(fetch.Options{Retries: -1}),
		Cfg: config.Config{Sources: config.SourceURLs{EPSS: srv.URL + "/current"}},
		Log: slog.New(slog.DiscardHandler)}, f
}

type score struct{ e, p float64 }

func TestEPSSParse(t *testing.T) {
	env, _ := setup(t)
	cves := []string{"CVE-1999-0001", "CVE-1999-0002", "CVE-1999-0003", "CVE-1999-0004", "CVE-1999-0005"}
	// Make the five CVEs visible to CVEFacts through KEV rows.
	if err := env.Store.ReplaceKEV(kevOf(cves)); err != nil {
		t.Fatal(err)
	}
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Warnings != 0 {
		t.Fatalf("warnings = %d", stats.Warnings)
	}
	got := map[string]score{}
	if err := env.Store.CVEFacts(func(f store.CVEFacts) error {
		got[f.CVE] = score{f.EPSS, f.Percentile}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]score{
		"CVE-1999-0001": {0.048, 0.919},
		"CVE-1999-0002": {0.123, 0.5},
		"CVE-1999-0003": {0.001, 0}, // 0.0005 rounds half away from zero
		"CVE-1999-0004": {1, 1},
		"CVE-1999-0005": {0, 0},
	}
	if len(got) != 5 {
		t.Fatalf("got %d rows, want 5: %v", len(got), got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
}

func TestEPSSBadRowsAreOneWarning(t *testing.T) {
	env, f := setup(t)
	f.body = gz(t, "#model_version:v1\ncve,epss,percentile\nCVE-1-1,0.5,0.5\nCVE-1-2,abc,0.5\nCVE-1-3,0.5\nCVE-1-4,2,0.5\nXX,0.1,0.1\nCVE-1-5,0.2,0.2\n")
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Warnings != 1 {
		t.Fatalf("warnings = %d, want 1 summary warning", stats.Warnings)
	}
}

func TestEPSSNotModifiedAndErrorsKeepData(t *testing.T) {
	env, f := setup(t)
	ctx := context.Background()
	if _, err := New().Sync(ctx, env); err != nil {
		t.Fatal(err)
	}
	if _, err := New().Sync(ctx, env); err != nil {
		t.Fatal(err)
	}
	if f.gotINM[1] != `"e1"` {
		t.Fatalf("second request If-None-Match = %q", f.gotINM[1])
	}
	truncated := gz(t, "cve,epss,percentile\nCVE-1-1,0.5,0.5\n")
	truncated = truncated[:len(truncated)-12]
	for label, mut := range map[string]func(){
		"http error": func() { f.status = 500; f.etag = `"e2"` },
		"not gzip":   func() { f.status = 0; f.body = []byte("cve,epss\n"); f.etag = `"e2"` },
		"truncated":  func() { f.status = 0; f.body = truncated; f.etag = `"e2"` },
		"no rows":    func() { f.status = 0; f.body = gz(t, "#m\ncve,epss,percentile\n"); f.etag = `"e2"` },
	} {
		mut()
		if _, err := New().Sync(ctx, env); err == nil {
			t.Fatalf("%s: want error", label)
		}
		if st, _ := env.Store.SourceState(New().Name()); st.ETag != `"e1"` {
			t.Fatalf("%s: ETag changed to %q", label, st.ETag)
		}
	}
}

func kevOf(cves []string) map[string]feed.KEVInfo {
	m := map[string]feed.KEVInfo{}
	for _, c := range cves {
		m[c] = feed.KEVInfo{DateAdded: "2026-01-01"}
	}
	return m
}
