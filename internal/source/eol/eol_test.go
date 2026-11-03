package eol

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

type fake struct {
	bodies map[string][]byte // by product
	status map[string]int
}

func setup(t *testing.T, products ...string) (*source.Env, *fake) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "nodejs.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{bodies: map[string][]byte{"nodejs": b}, status: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Base(r.URL.Path)
		if s := f.status[p]; s != 0 {
			w.WriteHeader(s)
			return
		}
		body, ok := f.bodies[p]
		if !ok {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &source.Env{Store: st, Fetch: fetch.New(fetch.Options{Retries: -1}),
		Cfg: config.Config{EOLProducts: products, Sources: config.SourceURLs{EOL: srv.URL + "/products"}},
		Log: slog.New(slog.DiscardHandler)}, f
}

func stored(t *testing.T, st *store.Store) map[string]feed.EOLCycle {
	t.Helper()
	out := map[string]feed.EOLCycle{}
	if err := st.All(feed.ShardEOL, func(e feed.Entry) error { out[e.ID] = *e.EOL; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEOLRecords(t *testing.T) {
	env, _ := setup(t, "nodejs")
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	got := stored(t, env.Store)
	if len(got) != 3 || stats.Puts != 3 {
		t.Fatalf("stored %d, puts %d, want 3", len(got), stats.Puts)
	}
	c := got["nodejs:26"]
	want := feed.EOLCycle{Product: "nodejs", Cycle: "26", EOL: false, EOLDate: "2029-04-30", Latest: "26.13.0"}
	wantPurls := []string{"pkg:generic/node", "pkg:docker/circleci/node", "pkg:docker/library/node", "pkg:docker/cimg/node", "pkg:docker/bitnami/node"}
	if !reflect.DeepEqual(c.Purls, wantPurls) {
		t.Fatalf("purls = %v", c.Purls)
	}
	c.Purls = nil
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v, want %+v", c, want)
	}
	if !got["nodejs:25"].EOL {
		t.Fatal("cycle 25 should be EOL")
	}
	// Second run changes nothing.
	stats, err = New().Sync(context.Background(), env)
	if err != nil || stats.Puts != 0 || stats.Deletes != 0 {
		t.Fatalf("rerun: %+v %v", stats, err)
	}
}

func TestEOLFailedOrEmptyProductKeepsCycles(t *testing.T) {
	env, f := setup(t, "nodejs", "python")
	f.bodies["python"] = []byte(`{"result":{"name":"python","identifiers":[],"releases":[{"name":"3.13","isEol":false,"eolFrom":"2029-10-31","latest":{"name":"3.13.1"}}]}}`)
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if n := len(stored(t, env.Store)); n != 4 {
		t.Fatalf("stored %d, want 4", n)
	}
	f.status["nodejs"] = 500
	f.bodies["python"] = []byte(`{"result":{"name":"python","releases":[]}}`)
	var logBuf bytes.Buffer
	env.Log = slog.New(slog.NewTextHandler(&logBuf, nil))
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if l := logBuf.String(); !strings.Contains(l, `product=python error="no releases"`) || strings.Contains(l, "<nil>") {
		t.Fatalf("log = %s", l)
	}
	if stats.Warnings != 2 {
		t.Fatalf("warnings = %d, want 2 (failed and empty)", stats.Warnings)
	}
	if stats.Deletes != 0 {
		t.Fatalf("deletes = %d", stats.Deletes)
	}
	if n := len(stored(t, env.Store)); n != 4 {
		t.Fatalf("stored %d after failures, want 4", n)
	}
	// A product removed from the config is swept.
	env.Cfg.EOLProducts = []string{"nodejs"}
	f.status["nodejs"] = 0
	stats, err = New().Sync(context.Background(), env)
	if err != nil || stats.Deletes != 1 {
		t.Fatalf("stats %+v err %v", stats, err)
	}
}

func TestEOLSweepsRemovedCycle(t *testing.T) {
	env, f := setup(t, "nodejs")
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	f.bodies["nodejs"] = []byte(`{"result":{"name":"nodejs","releases":[{"name":"26","isEol":false,"eolFrom":"2029-04-30","latest":{"name":"26.13.0"}}]}}`)
	stats, err := New().Sync(context.Background(), env)
	if err != nil || stats.Deletes != 2 {
		t.Fatalf("stats %+v err %v", stats, err)
	}
}
