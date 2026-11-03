package kev

import (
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

func setup(t *testing.T) (*source.Env, *fake) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "kev.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{body: b, etag: `"k1"`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inm := r.Header.Get("If-None-Match")
		f.gotINM = append(f.gotINM, inm)
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		w.Header().Set("ETag", f.etag)
		if inm == f.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(f.body)
	}))
	t.Cleanup(srv.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &source.Env{Store: st, Fetch: fetch.New(fetch.Options{Retries: -1}),
		Cfg: config.Config{Sources: config.SourceURLs{KEV: srv.URL}},
		Log: slog.New(slog.DiscardHandler)}, f
}

func kevSet(t *testing.T, st *store.Store) map[string]feed.KEVInfo {
	t.Helper()
	out := map[string]feed.KEVInfo{}
	// KEV-only CVEs are listed by CVEFacts.
	if err := st.CVEFacts(func(f store.CVEFacts) error {
		if f.KEV != nil {
			out[f.CVE] = *f.KEV
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestKEVParse(t *testing.T) {
	env, _ := setup(t)
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	got := kevSet(t, env.Store)
	if len(got) != 3 {
		t.Fatalf("stored %d entries, want 3", len(got))
	}
	ransom := 0
	for id, k := range got {
		if k.DateAdded == "" || k.RequiredAction == "" {
			t.Errorf("%s: empty fields %+v", id, k)
		}
		if k.Ransomware {
			ransom++
			if id != "CVE-2026-59310" {
				t.Errorf("ransomware flag on %s", id)
			}
		}
	}
	if ransom != 1 {
		t.Fatalf("ransomware flags = %d, want 1", ransom)
	}
}

func TestKEVNotModifiedAndErrorsKeepData(t *testing.T) {
	env, f := setup(t)
	ctx := context.Background()
	if _, err := New().Sync(ctx, env); err != nil {
		t.Fatal(err)
	}
	if _, err := New().Sync(ctx, env); err != nil {
		t.Fatal(err)
	}
	if f.gotINM[1] != `"k1"` {
		t.Fatalf("second request If-None-Match = %q", f.gotINM[1])
	}
	for label, mut := range map[string]func(){
		"http error": func() { f.status = 500; f.etag = `"k2"` },
		"bad json":   func() { f.status = 0; f.body = []byte("{nope"); f.etag = `"k2"` },
		"empty":      func() { f.status = 0; f.body = []byte(`{"vulnerabilities":[]}`); f.etag = `"k2"` },
	} {
		mut()
		if _, err := New().Sync(ctx, env); err == nil {
			t.Fatalf("%s: want error", label)
		}
		if n := len(kevSet(t, env.Store)); n != 3 {
			t.Fatalf("%s: store has %d entries, want 3", label, n)
		}
		if st, _ := env.Store.SourceState(name); st.ETag != `"k1"` {
			t.Fatalf("%s: ETag changed to %q", label, st.ETag)
		}
	}
}
