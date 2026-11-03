package sofa

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const feedShard = "flare-apple-os"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type feedServer struct {
	body     []byte
	etag     string
	status   int // 0: serve the body; otherwise this status
	requests []string
}

type harness struct {
	env  *source.Env
	mu   sync.Mutex
	feed map[string]*feedServer // by path
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{feed: map[string]*feedServer{
		"/macos.json":  {body: fixture(t, "macos.json"), etag: `"m1"`},
		"/safari.json": {body: fixture(t, "safari.json"), etag: `"s1"`},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		f := h.feed[r.URL.Path]
		inm := r.Header.Get("If-None-Match")
		f.requests = append(f.requests, inm)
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
	cfg := config.Config{CacheDir: t.TempDir(), Workers: 2,
		Sources: config.SourceURLs{SOFAMacOS: srv.URL + "/macos.json", SOFASafari: srv.URL + "/safari.json"}}
	h.env = &source.Env{Store: st, Fetch: fetch.New(fetch.Options{}), Cfg: cfg,
		Log: slog.New(slog.DiscardHandler), Workers: 2}
	return h
}

func (h *harness) set(path string, fn func(*feedServer)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h.feed[path])
}

func (h *harness) syncErr(t *testing.T, full bool) (source.Stats, error) {
	t.Helper()
	seq, err := h.env.Store.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	h.env.Seq, h.env.Full = seq, full
	return New().Sync(context.Background(), h.env)
}

func (h *harness) sync(t *testing.T, full bool) source.Stats {
	t.Helper()
	stats, err := h.syncErr(t, full)
	if err != nil {
		t.Fatal(err)
	}
	return stats
}

func (h *harness) records(t *testing.T) map[string]feed.Record {
	t.Helper()
	out := map[string]feed.Record{}
	err := h.env.Store.All(feedShard, func(e feed.Entry) error {
		out[e.ID] = *e.Vuln
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (h *harness) exploited(t *testing.T) []string {
	t.Helper()
	var got []string
	err := h.env.Store.CVEFacts(func(f store.CVEFacts) error {
		if f.AppleExploited {
			got = append(got, f.CVE)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

func TestSOFAMacOSRecords(t *testing.T) {
	h := newHarness(t)
	stats := h.sync(t, false)
	recs := h.records(t)
	if len(recs) != 6 || stats.Puts != 6 {
		t.Fatalf("records = %d, puts = %d, want 6 and 6", len(recs), stats.Puts)
	}
	r, ok := recs["SOFA-macOS-27.2"]
	if !ok {
		t.Fatalf("no SOFA-macOS-27.2 in %v", recs)
	}
	wantAliases := []string{"CVE-2022-26704", "CVE-2026-112410", "CVE-2026-112413"}
	if !reflect.DeepEqual(r.Aliases, wantAliases) {
		t.Errorf("aliases = %v, want %v", r.Aliases, wantAliases)
	}
	if r.Kind != feed.KindOSRelease || r.Summary != "macOS Golden Gate 27.2" ||
		r.Severity != (feed.Severity{Level: feed.SeverityUnknown, Source: "sofa"}) {
		t.Errorf("record = %+v", r)
	}
	if !reflect.DeepEqual(r.Refs, []string{"https://support.apple.com/en-us/149521"}) {
		t.Errorf("refs = %v", r.Refs)
	}
	if r.Modified.IsZero() || r.Modified.Year() != 2026 {
		t.Errorf("modified = %v", r.Modified)
	}
	wantAff := []feed.Affected{{
		Ecosystem: feed.EcoAppleOS, Package: "macOS",
		Ranges: []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "27.0"}, {Fixed: "27.2"}}}},
		Action: feed.Action{Type: feed.ActionUpdateOS, FixedVersions: []string{"27.2"}},
	}}
	if !reflect.DeepEqual(r.Affected, wantAff) {
		t.Errorf("affected = %+v, want %+v", r.Affected, wantAff)
	}
	if s := recs["SOFA-macOS-27.0.1"]; len(s.Aliases) != 0 {
		t.Errorf("release without CVEs has aliases %v", s.Aliases)
	}
	sf, ok := recs["SOFA-Safari-26.6.1"]
	if !ok || sf.Affected[0].Package != "Safari" || sf.Affected[0].Ranges[0].Events[0].Introduced != "26.0" ||
		sf.Affected[0].Action.Type != feed.ActionUpdateOS {
		t.Errorf("safari record = %+v", sf)
	}
}

func TestSOFAExploited(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	want := []string{"CVE-2026-112626", "CVE-2026-86950"}
	if got := h.exploited(t); !reflect.DeepEqual(got, want) {
		t.Errorf("exploited = %v, want %v", got, want)
	}
}

func TestSOFANotModified(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	stats := h.sync(t, false)
	if stats != (source.Stats{}) {
		t.Errorf("second run stats = %+v, want none", stats)
	}
	for p, f := range h.feed {
		if len(f.requests) != 2 || f.requests[1] == "" {
			t.Errorf("%s requests = %q, want a conditional second request", p, f.requests)
		}
	}
	if len(h.records(t)) != 6 {
		t.Error("records changed on 304")
	}
	// The exploited set is still computed from the cached bodies.
	if got := h.exploited(t); len(got) != 2 {
		t.Errorf("exploited = %v", got)
	}
}

func TestSOFAFullIgnoresValidators(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	h.sync(t, true)
	if r := h.feed["/macos.json"].requests; r[1] != "" {
		t.Errorf("full sync sent validator %q", r[1])
	}
}

func TestSOFASweepsRemovedRelease(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	var f struct {
		OSVersions []map[string]json.RawMessage
	}
	if err := json.Unmarshal(fixture(t, "macos.json"), &f); err != nil {
		t.Fatal(err)
	}
	// Drop the second OS version (one release, 26.7.1).
	body, _ := json.Marshal(map[string]any{"OSVersions": f.OSVersions[:1]})
	h.set("/macos.json", func(s *feedServer) { s.body, s.etag = body, `"m2"` })
	stats := h.sync(t, false)
	if stats.Deletes != 1 {
		t.Errorf("deletes = %d, want 1", stats.Deletes)
	}
	recs := h.records(t)
	if _, ok := recs["SOFA-macOS-26.7.1"]; ok || len(recs) != 5 {
		t.Errorf("records = %d, 26.7.1 still there: %v", len(recs), ok)
	}
	if got := h.exploited(t); !reflect.DeepEqual(got, []string{"CVE-2026-112626"}) {
		t.Errorf("exploited = %v", got)
	}
}

func TestSOFAFeedFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func(*feedServer)
	}{
		{"http error", func(s *feedServer) { s.status = 404 }},
		{"bad json", func(s *feedServer) { s.body = []byte("{nope") }},
		{"no releases", func(s *feedServer) { s.body = []byte(`{"OSVersions":[]}`) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.sync(t, false)
			h.set("/macos.json", func(s *feedServer) { tc.fn(s); s.etag = `"m2"` })
			// Safari changes too, so we can see it is still written.
			h.set("/safari.json", func(s *feedServer) { s.etag = `"s2"` })
			_, err := h.syncErr(t, false)
			if err == nil {
				t.Fatal("no error")
			}
			recs := h.records(t)
			if len(recs) != 6 {
				t.Errorf("records = %d, want 6 (failed feed must not be swept)", len(recs))
			}
			if got := h.exploited(t); len(got) != 2 {
				t.Errorf("exploited = %v, want the old set kept", got)
			}
			// The failed feed's validator was not advanced.
			st, _ := h.env.Store.SourceState("sofa")
			var ex map[string]string
			if err := json.Unmarshal([]byte(st.Extra), &ex); err != nil || ex["macos"] != `"m1"` || ex["safari"] != `"s2"` {
				t.Errorf("state extra = %q (%v)", st.Extra, err)
			}
		})
	}
}

func TestSOFACorruptCacheOn304(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	cache := filepath.Join(h.env.Cfg.CacheDir, "sofa", "macos.json")
	if err := os.WriteFile(cache, []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.sync(t, false)
	reqs := h.feed["/macos.json"].requests
	if len(reqs) != 3 || reqs[1] == "" || reqs[2] != "" {
		t.Errorf("requests = %q, want a conditional one then an unconditional refetch", reqs)
	}
	if len(h.records(t)) != 6 || len(h.exploited(t)) != 2 {
		t.Error("data lost after cache recovery")
	}
	b, _ := os.ReadFile(cache)
	if !json.Valid(b) {
		t.Error("cache not repaired")
	}
}

func TestSOFAMissingCacheOn304State(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	if err := os.RemoveAll(filepath.Join(h.env.Cfg.CacheDir, "sofa")); err != nil {
		t.Fatal(err)
	}
	h.sync(t, false)
	if r := h.feed["/macos.json"].requests; r[1] != "" {
		t.Errorf("sent validator %q without a cached body", r[1])
	}
}

func TestSOFASkipsBadReleases(t *testing.T) {
	h := newHarness(t)
	body := `{"OSVersions":[{"OSVersion":"X","SecurityReleases":[
	 {"UpdateName":"ok","ProductVersion":"15.1","ReleaseDate":"nonsense","CVEs":{"CVE-1":{}}},
	 {"UpdateName":"no version","ProductVersion":"","CVEs":{}},
	 {"UpdateName":"no dot","ProductVersion":"15","CVEs":{}},
	 {"UpdateName":"no major","ProductVersion":".5","CVEs":{}}]}]}`
	h.set("/macos.json", func(s *feedServer) { s.body = []byte(body) })
	stats := h.sync(t, false)
	if stats.Warnings != 4 { // 3 skipped, 1 bad date
		t.Errorf("warnings = %d, want 4", stats.Warnings)
	}
	n := 0
	for id, r := range h.records(t) {
		if strings.HasPrefix(id, "SOFA-macOS") {
			n++
			if id != "SOFA-macOS-15.1" || !r.Modified.IsZero() {
				t.Errorf("record %s modified %v", id, r.Modified)
			}
		}
	}
	if n != 1 {
		t.Errorf("macOS records = %d, want 1", n)
	}
}

func TestSOFAX0Ranges(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	recs := h.records(t)
	ev := func(id string) []feed.Event { return recs[id].Affected[0].Ranges[0].Events }
	if got := ev("SOFA-Safari-27.0"); !reflect.DeepEqual(got, []feed.Event{{Introduced: "26.0"}, {Fixed: "27.0"}}) {
		t.Errorf("Safari 27.0 events = %+v", got)
	}
	if got := ev("SOFA-Safari-26.6.1"); got[0].Introduced != "26.0" {
		t.Errorf("Safari 26.6.1 events = %+v", got)
	}
	h.set("/macos.json", func(s *feedServer) {
		s.body = []byte(`{"OSVersions":[{"SecurityReleases":[{"UpdateName":"m","ProductVersion":"27.0","CVEs":{}}]}]}`)
		s.etag = `"m2"`
	})
	h.sync(t, false)
	if got := h.records(t)["SOFA-macOS-27.0"].Affected[0].Ranges[0].Events; !reflect.DeepEqual(got, []feed.Event{{Introduced: "27.0"}, {Fixed: "27.0"}}) {
		t.Errorf("macOS 27.0 events = %+v", got)
	}
}

func TestSOFAUnwritableCacheDropsETag(t *testing.T) {
	h := newHarness(t)
	// A file where the cache folder should be makes every cache write fail.
	if err := os.WriteFile(filepath.Join(h.env.Cfg.CacheDir, "sofa"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.sync(t, false)
	st, _ := h.env.Store.SourceState("sofa")
	var ex map[string]string
	if err := json.Unmarshal([]byte(st.Extra), &ex); err != nil || ex["macos"] != "" || ex["safari"] != "" {
		t.Fatalf("state extra = %q (%v), want no ETags", st.Extra, err)
	}
	h.sync(t, false) // server body unchanged
	for p, f := range h.feed {
		if len(f.requests) != 2 || f.requests[1] != "" {
			t.Errorf("%s requests = %q, want two unconditional", p, f.requests)
		}
	}
}

func TestSOFAExploitedUsesCachedBodyOfFailedFeed(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	// macOS fails; Safari now lists no exploited CVEs.
	h.set("/macos.json", func(s *feedServer) { s.status = 404 })
	var f map[string]any
	if err := json.Unmarshal(fixture(t, "safari.json"), &f); err != nil {
		t.Fatal(err)
	}
	for _, a := range f["AppVersions"].([]any) {
		for _, r := range a.(map[string]any)["SecurityReleases"].([]any) {
			r.(map[string]any)["ActivelyExploitedCVEs"] = []string{}
		}
	}
	body, _ := json.Marshal(f)
	h.set("/safari.json", func(s *feedServer) { s.body, s.etag = body, `"s2"` })
	if _, err := h.syncErr(t, false); err == nil {
		t.Fatal("no error")
	}
	if got := h.exploited(t); !reflect.DeepEqual(got, []string{"CVE-2026-86950"}) {
		t.Errorf("exploited = %v, want the cached macOS set only", got)
	}
}

func TestSOFAExploitedSkippedWithoutAnyBody(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	if err := os.RemoveAll(filepath.Join(h.env.Cfg.CacheDir, "sofa", "macos.json")); err != nil {
		t.Fatal(err)
	}
	h.set("/macos.json", func(s *feedServer) { s.status = 404 })
	h.set("/safari.json", func(s *feedServer) {
		s.body, s.etag = []byte(`{"AppVersions":[{"SecurityReleases":[{"ProductVersion":"27.1","CVEs":{"CVE-2026-112626":{}}}]}]}`), `"s2"`
	})
	if _, err := h.syncErr(t, false); err == nil {
		t.Fatal("no error")
	}
	if got := h.exploited(t); len(got) != 2 {
		t.Errorf("exploited = %v, want the old set kept", got)
	}
}

func TestSOFAEmptyExploitedKeepsStoredSet(t *testing.T) {
	h := newHarness(t)
	h.sync(t, false)
	body := `{"OSVersions":[{"SecurityReleases":[{"ProductVersion":"27.1","CVEs":{"CVE-2026-86950":{}}}]}]}`
	h.set("/macos.json", func(s *feedServer) { s.body, s.etag = []byte(body), `"m2"` })
	h.set("/safari.json", func(s *feedServer) {
		s.body, s.etag = []byte(`{"AppVersions":[{"SecurityReleases":[{"ProductVersion":"27.1","CVEs":{"CVE-2026-112626":{}}}]}]}`), `"s2"`
	})
	stats := h.sync(t, false)
	if stats.Warnings == 0 {
		t.Error("no warning")
	}
	if got := h.exploited(t); len(got) != 2 {
		t.Errorf("exploited = %v, want the stored set kept", got)
	}
}
