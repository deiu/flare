package nvd

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

type fake struct {
	mu      sync.Mutex
	queries []string
	keys    []string
	status  map[string]int // by cveId
	empty   map[string]bool
	body    []byte
}

func setup(t *testing.T, cves ...string) (*source.Env, *fake) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "cve.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{body: b, status: map[string]int{}, empty: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("cveId")
		f.mu.Lock()
		f.queries = append(f.queries, id)
		f.keys = append(f.keys, r.Header.Get("apiKey"))
		f.mu.Unlock()
		if s := f.status[id]; s != 0 {
			w.WriteHeader(s)
			return
		}
		if f.empty[id] {
			_, _ = w.Write([]byte(`{"totalResults":0,"vulnerabilities":[]}`))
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
	kev := map[string]feed.KEVInfo{}
	for _, c := range cves {
		kev[c] = feed.KEVInfo{DateAdded: "2026-01-01"}
	}
	if err := st.ReplaceKEV(kev); err != nil {
		t.Fatal(err)
	}
	// A record names each CVE, as in the feed: NVD skips a CVE that only KEV
	// lists (R522).
	for i, c := range cves {
		id := "GHSA-" + strconv.Itoa(i)
		rec := feed.Record{ID: id, Aliases: []string{c}, Kind: feed.KindVuln}
		if _, err := st.Put("osv", "npm", feed.Entry{Op: feed.OpPut, ID: id, Vuln: &rec}, 1); err != nil {
			t.Fatal(err)
		}
	}
	return &source.Env{Store: st, Fetch: fetch.New(fetch.Options{Retries: -1}),
		Cfg: config.Config{
			Sources: config.SourceURLs{NVD: srv.URL},
			NVD:     config.NVDConfig{Enabled: true, APIKeyEnv: "TEST_NVD_KEY", MaxLookupsPerRun: 10},
		},
		Log: slog.New(slog.DiscardHandler)}, f
}

func facts(t *testing.T, st *store.Store) map[string]store.CVEFacts {
	t.Helper()
	out := map[string]store.CVEFacts{}
	if err := st.CVEFacts(func(f store.CVEFacts) error { out[f.CVE] = f; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNVDDisabled(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001")
	env.Cfg.NVD.Enabled = false
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 0 {
		t.Fatalf("%d calls while disabled", len(f.queries))
	}
}

func TestNVDLimitAndHeader(t *testing.T) {
	t.Setenv("TEST_NVD_KEY", "secret")
	env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002", "CVE-2026-1003")
	env.Cfg.NVD.MaxLookupsPerRun = 2
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 2 {
		t.Fatalf("%d calls, want 2", len(f.queries))
	}
	for _, k := range f.keys {
		if k != "secret" {
			t.Fatalf("apiKey header = %q", k)
		}
	}
	got := facts(t, env.Store)["CVE-2026-1001"]
	// Fixture: V31 array wins over V2; Primary entry (9.8) over the secondary.
	if got.NVD.Level != "critical" || got.NVD.Source != "nvd" || got.NVD.Vector != "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H" {
		t.Fatalf("NVD severity = %+v", got.NVD)
	}
	if got.NVDChecked.IsZero() {
		t.Fatal("check time not recorded")
	}
}

func TestNVDNoKeyHeader(t *testing.T) {
	t.Setenv("TEST_NVD_KEY", "")
	env, f := setup(t, "CVE-2026-1001")
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.keys) != 1 || f.keys[0] != "" {
		t.Fatalf("keys = %q", f.keys)
	}
}

func TestNVDSkipsRecentlyChecked(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002", "CVE-2026-1003")
	now := time.Now()
	unk := feed.Severity{Level: "unknown"}
	if err := env.Store.SetNVDSeverity("CVE-2026-1001", unk, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SetNVDSeverity("CVE-2026-1002", unk, now.Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, q := range f.queries {
		got[q] = true
	}
	if got["CVE-2026-1001"] || !got["CVE-2026-1002"] || !got["CVE-2026-1003"] {
		t.Fatalf("queried %v", f.queries)
	}
}

// The live backlog (about 40,000 CVEs) is larger than one week of lookups
// (200 an hour), so CVEs that are due for a recheck must not take the places
// of CVEs that were never checked. Without this order, the CVEs with the
// highest IDs are never checked.
func TestNVDNeverCheckedBeforeRecheck(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002", "CVE-2026-1003", "CVE-2026-1004")
	env.Cfg.NVD.MaxLookupsPerRun = 2
	now := time.Now()
	high := feed.Severity{Level: "high", Source: "nvd"}
	if err := env.Store.SetNVDSeverity("CVE-2026-1001", high, now.Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SetNVDSeverity("CVE-2026-1002", high, now.Add(-9*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 2 || f.queries[0] != "CVE-2026-1003" || f.queries[1] != "CVE-2026-1004" {
		t.Fatalf("queried %v, want the two CVEs that were never checked", f.queries)
	}
	// The next run takes the recheck that waited longest first.
	f.queries = nil
	env.Cfg.NVD.MaxLookupsPerRun = 1
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 1 || f.queries[0] != "CVE-2026-1002" {
		t.Fatalf("queried %v, want CVE-2026-1002 (checked 9 days ago)", f.queries)
	}
}

func TestNVDSkipsKnownSeverity(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001")
	if err := env.Store.SetCVESeverities([]store.CVESeverity{{CVE: "CVE-2026-1001",
		CNA: feed.Severity{Level: "high", Source: "cna"}, ADP: feed.Severity{Level: "unknown"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 0 {
		t.Fatalf("queried %v", f.queries)
	}
}

func TestNVDNotFoundAndEmptyRecordCheck(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002")
	f.status["CVE-2026-1001"] = 404
	f.empty["CVE-2026-1002"] = true
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Warnings != 0 {
		t.Fatalf("warnings = %d", stats.Warnings)
	}
	for id, g := range facts(t, env.Store) {
		if g.NVDChecked.IsZero() || g.NVD.Level != "unknown" {
			t.Fatalf("%s: %+v", id, g)
		}
	}
	// Not asked again.
	n := len(f.queries)
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != n {
		t.Fatal("rechecked within 7 days")
	}
}

func TestNVDHTTPErrorWarnsAndContinues(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002")
	f.status["CVE-2026-1001"] = 500
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Warnings != 1 {
		t.Fatalf("warnings = %d", stats.Warnings)
	}
	if stats.RateLimitStop || stats.Skipped != 0 {
		t.Fatalf("a 500 is no rate limit stop: %+v", stats)
	}
	fa := facts(t, env.Store)
	if !fa["CVE-2026-1001"].NVDChecked.IsZero() {
		t.Fatal("failed lookup was recorded")
	}
	if fa["CVE-2026-1002"].NVD.Level != "critical" {
		t.Fatalf("second CVE not stored: %+v", fa["CVE-2026-1002"].NVD)
	}
}

// A refusal for the rate limit means every later lookup would be refused
// too, so the run stops its NVD work, records nothing for the refused CVE and
// the ones not tried, and does not fail.
func TestNVDRateLimitAnswerStopsLookupsWithoutError(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002", "CVE-2026-1003", "CVE-2026-1004", "CVE-2026-1005")
			f.status["CVE-2026-1003"] = status
			stats, err := New().Sync(context.Background(), env)
			if err != nil {
				t.Fatalf("Sync returned %v, want nil", err)
			}
			if len(f.queries) != 3 {
				t.Fatalf("%d lookups (%v), want 3: two answered and the refused one", len(f.queries), f.queries)
			}
			if stats.Warnings != 1 {
				t.Fatalf("warnings = %d, want 1", stats.Warnings)
			}
			// The refused CVE and the two after it were not looked up.
			if !stats.RateLimitStop || stats.Skipped != 3 {
				t.Fatalf("RateLimitStop = %v, Skipped = %d; want true and 3", stats.RateLimitStop, stats.Skipped)
			}
			fa := facts(t, env.Store)
			for _, id := range []string{"CVE-2026-1001", "CVE-2026-1002"} {
				if fa[id].NVDChecked.IsZero() {
					t.Errorf("%s not recorded", id)
				}
			}
			for _, id := range []string{"CVE-2026-1003", "CVE-2026-1004", "CVE-2026-1005"} {
				if !fa[id].NVDChecked.IsZero() {
					t.Errorf("%s recorded although it was refused or not tried", id)
				}
			}
		})
	}
}

func TestNVDContextCancelStops(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001", "CVE-2026-1002")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New().Sync(ctx, env); err == nil {
		t.Fatal("want error")
	}
	if len(f.queries) != 0 {
		t.Fatalf("queried %v", f.queries)
	}
}

func TestFirstVectorOrder(t *testing.T) {
	cases := map[string]string{
		`{"cvssMetricV2":[{"type":"Primary","cvssData":{"vectorString":"v2"}}],"cvssMetricV30":[{"type":"Primary","cvssData":{"vectorString":"v30"}}]}`:                                                      "v30",
		`{"cvssMetricV40":[{"type":"Secondary","cvssData":{"vectorString":"a"}},{"type":"Secondary","cvssData":{"vectorString":"b"}}],"cvssMetricV31":[{"type":"Primary","cvssData":{"vectorString":"c"}}]}`: "a",
		`{"cvssMetricV2":[{"type":"Secondary","cvssData":{"vectorString":"x"}},{"type":"Primary","cvssData":{"vectorString":"y"}}]}`:                                                                         "y",
		`{}`: "",
	}
	for in, want := range cases {
		var m map[string][]metric
		if err := json.Unmarshal([]byte(in), &m); err != nil {
			t.Fatal(err)
		}
		if got := pickVector(m); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

func TestLimit(t *testing.T) {
	if Host != "services.nvd.nist.gov" {
		t.Fatalf("Host = %q", Host)
	}
	if got := Limit(false); got != (fetch.Limit{Requests: 5, Per: 30 * time.Second}) {
		t.Fatalf("no key: %+v", got)
	}
	if got := Limit(true); got != (fetch.Limit{Requests: 50, Per: 30 * time.Second}) {
		t.Fatalf("key: %+v", got)
	}
}

// A vector that does not parse is recorded with an unknown severity and the
// check time, so it is not asked again for 7 days; it gives one warning.
func TestNVDBadVectorRecordedAsUnknown(t *testing.T) {
	env, f := setup(t, "CVE-2026-1001")
	f.body = []byte(`{"vulnerabilities":[{"cve":{"metrics":{"cvssMetricV31":[{"type":"Primary","cvssData":{"vectorString":"CVSS:3.1/AV:X"}}]}}}]}`)
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Warnings != 1 {
		t.Fatalf("warnings = %d", stats.Warnings)
	}
	g := facts(t, env.Store)["CVE-2026-1001"]
	if g.NVDChecked.IsZero() || g.NVD.Level != "unknown" {
		t.Fatalf("facts = %+v", g)
	}
	n := len(f.queries)
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != n {
		t.Fatal("rechecked within 7 days")
	}
}

func TestNVDSkipsACVEThatNoRecordNames(t *testing.T) {
	env, f := setup(t)
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2026-1001": {DateAdded: "2026-01-01"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := New().Sync(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 0 {
		t.Fatalf("queried %v for a CVE that only KEV names", f.queries)
	}
}
