package nodejs

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "-C", dir}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

type harness struct {
	repo string
	env  *source.Env
	src  source.Source

	mu       sync.Mutex
	index    []byte // body served for index.json
	etag     string
	requests []string // If-None-Match value of each request
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h := &harness{repo: t.TempDir(), index: fixture(t, "index.json"), etag: `"v1"`}
	git(t, h.repo, "init", "-q")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		inm := r.Header.Get("If-None-Match")
		h.requests = append(h.requests, inm)
		w.Header().Set("ETag", h.etag)
		if inm == h.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(h.index)
	}))
	t.Cleanup(srv.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Config{CacheDir: t.TempDir(), Workers: 2,
		Sources: config.SourceURLs{NodeSecurityGit: "file://" + h.repo, NodeDistIndex: srv.URL + "/index.json"}}
	h.env = &source.Env{Store: st, Fetch: fetch.New(fetch.Options{}), Cfg: cfg,
		Log: slog.New(slog.DiscardHandler), Workers: 2}
	h.src = New()
	return h
}

func (h *harness) put(t *testing.T, name string, body []byte) {
	t.Helper()
	p := filepath.Join(h.repo, "vuln", "core", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) commit(t *testing.T) {
	t.Helper()
	git(t, h.repo, "add", "-A")
	git(t, h.repo, "commit", "-q", "-m", "c")
}

func (h *harness) setIndex(body, etag string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.index, h.etag = []byte(body), etag
}

func (h *harness) sync(t *testing.T, full bool) source.Stats {
	t.Helper()
	seq, err := h.env.Store.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	h.env.Seq, h.env.Full = seq, full
	stats, err := h.src.Sync(context.Background(), h.env)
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

// indexOf builds an index.json body with the given versions.
func indexOf(versions ...string) string {
	s := "["
	for i, v := range versions {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprintf(`{"version":%q,"date":"2017-07-11"}`, v)
	}
	return s + "]"
}

func TestNodeAffectedVersions(t *testing.T) {
	h := newHarness(t)
	h.setIndex(indexOf("v8.1.3", "v8.1.4", "v7.10.0", "v7.10.1"), `"a"`)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	stats := h.sync(t, false)
	if stats.Puts != 1 || stats.Warnings != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	rec, ok := h.records(t)["NODE-1"]
	if !ok {
		t.Fatalf("records = %v", h.records(t))
	}
	if len(rec.Affected) != 1 {
		t.Fatalf("affected = %+v", rec.Affected)
	}
	a := rec.Affected[0]
	if a.Ecosystem != feed.EcoRuntime || a.Package != "node" {
		t.Errorf("package = %s/%s", a.Ecosystem, a.Package)
	}
	if !slices.Equal(a.Versions, []string{"7.10.0", "8.1.3"}) {
		t.Errorf("versions = %v", a.Versions)
	}
	if a.Action.Type != feed.ActionUpdateApp || !slices.Equal(a.Action.FixedVersions, []string{"8.1.4", "7.10.1"}) {
		t.Errorf("action = %+v", a.Action)
	}
	if !slices.Equal(rec.Aliases, []string{"CVE-2017-1000381"}) || rec.Kind != feed.KindVuln ||
		rec.Summary != "memory overread when parsing invalid NAPTR responses" ||
		!slices.Equal(rec.Refs, []string{"https://nodejs.org/en/blog/vulnerability/july-2017-security-releases/"}) {
		t.Errorf("record = %+v", rec)
	}
	if rec.Severity.Level != feed.SeverityHigh || rec.Severity.Source != "nodejs" {
		t.Errorf("severity = %+v", rec.Severity)
	}
}

func TestNodeFullFixtureMajors(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.put(t, "24.json", fixture(t, "24.json")) // ">=6.0.0 <6.2.0 || 5.x || 4.x"
	h.put(t, "6.json", fixture(t, "6.json"))
	h.put(t, "index.json", []byte(`{"not":"a vulnerability"}`)) // the directory's own index is not a record
	h.commit(t)
	if stats := h.sync(t, false); stats.Puts != 3 || stats.Warnings != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	recs := h.records(t)
	if len(recs) != 3 {
		t.Fatalf("records = %v", recs)
	}
	one := recs["NODE-1"].Affected[0]
	if !slices.Equal(one.Action.FixedVersions, []string{"8.1.4", "7.10.1", "6.11.1", "4.8.4"}) {
		t.Errorf("NODE-1 fixed = %v", one.Action.FixedVersions)
	}
	if got := one.Versions; got[0] != "4.0.0" || got[len(got)-1] != "8.1.3" || slices.Contains(got, "9.0.0-rc.1") {
		t.Errorf("NODE-1 versions = %v", got)
	}
	// Major 6 is affected up to 6.1.0 but ^4.4.6 || ^5.12.0 does not patch it.
	two := recs["NODE-24"].Affected[0]
	if !slices.Equal(two.Versions, []string{"4.0.0", "4.4.5", "5.0.0", "6.0.0", "6.1.0"}) ||
		!slices.Equal(two.Action.FixedVersions, []string{"5.12.0", "4.4.6"}) {
		t.Errorf("NODE-24 = %+v", two)
	}
	six := recs["NODE-6"]
	if !slices.Equal(six.Affected[0].Versions, []string{"7.1.0"}) ||
		!slices.Equal(six.Affected[0].Action.FixedVersions, []string{"7.2.0"}) {
		t.Errorf("NODE-6 = %+v", six.Affected[0])
	}
	if six.Severity.Level != feed.SeverityUnknown || six.Severity.Source != "nodejs" {
		t.Errorf("NODE-6 severity = %+v", six.Severity)
	}
}

func TestNodeNoSeverityField(t *testing.T) {
	h := newHarness(t)
	h.put(t, "9.json", []byte(`{"cve":[],"vulnerable":"8.x","patched":"^8.1.4"}`))
	h.commit(t)
	h.sync(t, false)
	rec := h.records(t)["NODE-9"]
	if rec.Severity.Level != feed.SeverityUnknown || rec.Severity.Source != "nodejs" || len(rec.Refs) != 0 {
		t.Errorf("record = %+v", rec)
	}
}

func TestNodeSummaryIsTheFeedCutOfTheDescription(t *testing.T) {
	h := newHarness(t)
	long := ""
	for range 300 {
		long += "é"
	}
	h.put(t, "9.json", []byte(`{"vulnerable":"8.x","patched":"^8.1.4","description":"`+long+`"}`))
	h.commit(t)
	h.sync(t, false)
	if got := h.records(t)["NODE-9"].Summary; got != feed.CutSummary(long) {
		t.Errorf("summary %q is not the feed cut of the description", got)
	}
}

func TestNodeBadConstraint(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.put(t, "50.json", []byte(`{"vulnerable":"not a version","patched":"^8.1.4"}`))
	h.put(t, "51.json", []byte(`{"vulnerable":"8.x","patched":"???"}`))
	h.put(t, "52.json", []byte(`{broken`))
	h.commit(t)
	stats := h.sync(t, false)
	if stats.Puts != 1 || stats.Warnings != 3 {
		t.Fatalf("stats = %+v", stats)
	}
	if recs := h.records(t); len(recs) != 1 || recs["NODE-1"].ID == "" {
		t.Fatalf("records = %v", recs)
	}
}

func TestNodeBadFileKeepsStoredCopy(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	h.sync(t, false)
	h.put(t, "1.json", []byte(`{"vulnerable":"garbage here","patched":""}`))
	h.commit(t)
	if stats := h.sync(t, false); stats.Warnings != 1 || stats.Deletes != 0 {
		t.Fatalf("incremental stats = %+v", stats)
	}
	if _, ok := h.records(t)["NODE-1"]; !ok {
		t.Fatal("incremental sync dropped the stored copy")
	}
	if stats := h.sync(t, true); stats.Warnings != 1 || stats.Deletes != 0 {
		t.Fatalf("full stats = %+v", stats)
	}
	if _, ok := h.records(t)["NODE-1"]; !ok {
		t.Fatal("full sync dropped the stored copy")
	}
}

func TestNodeEmptyAffectedDeletesRecord(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.put(t, "2.json", []byte(`{"vulnerable":"3.x","patched":"^3.1.0"}`)) // no released v3 in the index
	h.commit(t)
	if stats := h.sync(t, false); stats.Puts != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if _, ok := h.records(t)["NODE-2"]; ok {
		t.Fatal("a file with no affected version produced a record")
	}
	// Now NODE-1 loses all its affected versions: patched covers everything.
	h.put(t, "1.json", []byte(`{"vulnerable":"8.x","patched":"*"}`))
	h.commit(t)
	if stats := h.sync(t, false); stats.Deletes != 1 || len(h.records(t)) != 0 {
		t.Fatalf("stats = %+v records = %v", stats, h.records(t))
	}
}

func TestNodeIndexChangeReprocesses(t *testing.T) {
	h := newHarness(t)
	h.setIndex(indexOf("v8.1.3", "v8.1.4", "v7.10.0", "v7.10.1"), `"a"`)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.put(t, "6.json", fixture(t, "6.json"))
	h.commit(t)
	h.sync(t, false)
	if got := h.records(t)["NODE-1"].Affected[0].Versions; !slices.Equal(got, []string{"7.10.0", "8.1.3"}) {
		t.Fatalf("versions = %v", got)
	}

	// Nothing changed upstream: the index is asked with its ETag and answers 304.
	if stats := h.sync(t, false); stats.Puts != 0 || stats.Deletes != 0 {
		t.Fatalf("no-op stats = %+v", stats)
	}
	if h.requests[len(h.requests)-1] != `"a"` {
		t.Errorf("requests = %q", h.requests)
	}

	// A new release in the index, no Git change: every file is recomputed.
	h.setIndex(indexOf("v8.1.3", "v8.1.4", "v7.10.0", "v7.10.1", "v7.1.1", "v8.0.0"), `"b"`)
	stats := h.sync(t, false)
	if stats.Puts != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	recs := h.records(t)
	if got := recs["NODE-1"].Affected[0].Versions; !slices.Equal(got, []string{"7.1.1", "7.10.0", "8.0.0", "8.1.3"}) {
		t.Errorf("NODE-1 versions = %v", got)
	}
	if got := recs["NODE-6"].Affected[0].Versions; !slices.Equal(got, []string{"7.1.1"}) {
		t.Errorf("NODE-6 versions = %v", got)
	}
	st, _ := h.env.Store.SourceState("nodejs")
	if st.ETag != `"b"` || st.Cursor != "synced" {
		t.Errorf("state = %+v", st)
	}
}

func TestNodeIncrementalUsesCachedIndex(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	h.sync(t, false)
	h.put(t, "6.json", fixture(t, "6.json")) // new file; index answers 304
	h.commit(t)
	if stats := h.sync(t, false); stats.Puts != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if got := h.records(t)["NODE-6"].Affected[0].Versions; !slices.Equal(got, []string{"7.1.0"}) {
		t.Errorf("versions = %v", got)
	}
}

func TestNodeDeletedFile(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.put(t, "6.json", fixture(t, "6.json"))
	h.commit(t)
	h.sync(t, false)
	git(t, h.repo, "rm", "-q", "vuln/core/6.json")
	h.commit(t)
	if stats := h.sync(t, false); stats.Deletes != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if recs := h.records(t); len(recs) != 1 {
		t.Fatalf("records = %v", recs)
	}
}

func TestNodeFullSweepsStaleRecords(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	h.sync(t, false)
	if _, err := h.env.Store.Put("nodejs", feedShard, feed.Entry{ID: "NODE-999", Vuln: &feed.Record{ID: "NODE-999"}}, 1); err != nil {
		t.Fatal(err)
	}
	if stats := h.sync(t, true); stats.Deletes != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if _, ok := h.records(t)["NODE-999"]; ok {
		t.Fatal("stale record kept")
	}
}

func TestNodeIndexErrorLeavesState(t *testing.T) {
	h := newHarness(t)
	h.env.Cfg.Sources.NodeDistIndex = "http://127.0.0.1:1/index.json"
	h.env.Fetch = fetch.New(fetch.Options{Retries: -1})
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	seq, _ := h.env.Store.BeginRun()
	h.env.Seq = seq
	if _, err := h.src.Sync(context.Background(), h.env); err == nil {
		t.Fatal("want error")
	}
	if st, _ := h.env.Store.SourceState("nodejs"); st.Cursor != "" || st.ETag != "" {
		t.Errorf("state = %+v", st)
	}
}

func TestParseConstraint(t *testing.T) {
	for _, s := range []string{"*", "8.x || 7.x", "^8.1.4 || ^7.10.1", "~4.2.0", ">= 4.0.0 < 4.8.4", ">=4.0.0 <4.8.4 || 5.x",
		"  >=  6.0.0   <6.2.0 ", "0.10.x || 0.12.x", "4.4.2", "1.0.0 - 2.0.0", "<=4.8.3"} {
		if _, err := parseConstraint(s); err != nil {
			t.Errorf("parseConstraint(%q): %v", s, err)
		}
	}
	for _, s := range []string{"", "garbage", "???", ">= < 4"} {
		if _, err := parseConstraint(s); err == nil {
			t.Errorf("parseConstraint(%q) succeeded", s)
		}
	}
	c, err := parseConstraint(">= 4.0.0 < 4.8.4")
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]bool{"4.0.0": true, "4.8.3": true, "4.8.4": false, "3.9.0": false} {
		if got := c.Check(mustVersion(t, v)); got != want {
			t.Errorf("%s: got %v", v, got)
		}
	}
}

func TestNodeCorruptCachedIndexIsRefetched(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	h.sync(t, false)
	cache := filepath.Join(h.env.Cfg.CacheDir, distCache)
	if err := os.WriteFile(cache, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.requests = nil
	stats := h.sync(t, false) // the server answers 304 to the stored ETag
	if stats.Warnings != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if !slices.Equal(h.requests, []string{`"v1"`, ""}) {
		t.Errorf("requests = %q", h.requests)
	}
	if b, _ := os.ReadFile(cache); string(b) == "{not json" {
		t.Error("cache not repaired")
	}
	if _, ok := h.records(t)["NODE-1"]; !ok {
		t.Error("record lost")
	}
}

func TestNodeUnparsableIndexVersionsWarn(t *testing.T) {
	h := newHarness(t)
	h.setIndex(indexOf("v8.1.3", "v8.1.4", "vfoo", "v7.x.y"), `"a"`)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	if stats := h.sync(t, false); stats.Warnings != 1 || stats.Puts != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestNodeIndexAlways304IsBounded(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()
	h.env.Cfg.Sources.NodeDistIndex = srv.URL
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	seq, _ := h.env.Store.BeginRun()
	h.env.Seq = seq

	// No cache and no ETag: one request, an error.
	if _, err := h.src.Sync(context.Background(), h.env); err == nil {
		t.Fatal("want error")
	}
	// Stored ETag and a corrupt cache: at most one refetch.
	if err := h.env.Store.SetSourceState("nodejs", store.State{ETag: `"x"`, Cursor: "synced"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.env.Cfg.CacheDir, distCache), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.src.Sync(context.Background(), h.env); err == nil {
		t.Fatal("want error")
	}
	mu.Lock()
	defer mu.Unlock()
	if n != 3 { // 1 for the first run, 2 for the second
		t.Errorf("requests = %d", n)
	}
}

// A full pass over a clone with no vulnerability files must fail before the
// sweep, which would otherwise delete every stored record.
func TestNodeFullWithNoFilesFails(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	h.sync(t, false)
	git(t, h.repo, "rm", "-q", "vuln/core/1.json")
	h.put(t, "index.json", []byte("{}"))
	h.commit(t)
	seq, _ := h.env.Store.BeginRun()
	h.env.Seq, h.env.Full = seq, true
	if _, err := h.src.Sync(context.Background(), h.env); err == nil || !strings.Contains(err.Error(), "no vulnerability files") {
		t.Fatalf("err = %v", err)
	}
	if len(h.records(t)) != 1 {
		t.Fatalf("records = %v", h.records(t))
	}
}

func TestNodeIncrementalMissingFolderFails(t *testing.T) {
	h := newHarness(t)
	h.put(t, "1.json", fixture(t, "1.json"))
	h.commit(t)
	h.sync(t, false)
	git(t, h.repo, "rm", "-q", "-r", "vuln")
	if err := os.WriteFile(filepath.Join(h.repo, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.commit(t)
	seq, _ := h.env.Store.BeginRun()
	h.env.Seq, h.env.Full = seq, false
	if _, err := h.src.Sync(context.Background(), h.env); err == nil || !strings.Contains(err.Error(), "folder is missing") {
		t.Fatalf("err = %v, want the missing folder error", err)
	}
	if n := len(h.records(t)); n != 1 {
		t.Fatalf("%d records, want 1 (unchanged)", n)
	}
}
