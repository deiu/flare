package cvelist

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
	_ "modernc.org/sqlite"
)

const macShard = "flare-macapp"

// cveJSON builds a minimal CVE JSON 5 record.
func cveJSON(id, state, vendor, product string) []byte {
	if state == "REJECTED" {
		return []byte(fmt.Sprintf(`{"cveMetadata":{"cveId":%q,"state":"REJECTED"}}`, id))
	}
	return []byte(fmt.Sprintf(`{"cveMetadata":{"cveId":%q,"state":"PUBLISHED","dateUpdated":"2026-11-01T00:00:00.000Z"},
"containers":{"cna":{"descriptions":[{"lang":"en","value":"d"}],
"metrics":[{"cvssV3_1":{"vectorString":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}}],
"affected":[{"vendor":%q,"product":%q,"versions":[{"version":"1","status":"affected","lessThan":"2","versionType":"custom"}]}]}}}`,
		id, vendor, product))
}

func chrome(id string) []byte { return cveJSON(id, "PUBLISHED", "Google", "Chrome") }
func other(id string) []byte  { return cveJSON(id, "PUBLISHED", "Acme", "Widget") }

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(files[n])
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// baselineZip is the outer zip that holds the inner zip, as GitHub serves it.
func baselineZip(t *testing.T, date string, cves map[string][]byte) []byte {
	files := map[string][]byte{"cves/delta.json": []byte(`{"new":[]}`)}
	for id, b := range cves {
		files["cves/2026/0xxx/"+id+".json"] = b
	}
	inner := zipOf(t, files)
	return zipOf(t, map[string][]byte{date + "_all_CVEs_at_midnight.zip": inner})
}

func deltaZip(t *testing.T, cves map[string][]byte) []byte {
	files := map[string][]byte{}
	for id, b := range cves {
		files["deltaCves/"+id+".json"] = b
	}
	return zipOf(t, files)
}

type release struct {
	tag         string
	draft       bool
	baseline    []byte // outer zip, optional
	delta       []byte
	deltaState  string // GitHub asset state, e.g. "starter" or "uploaded"
	deltaStatus int    // non-zero returns this HTTP status on delta download
}

type fakeCVE struct {
	*httptest.Server
	mu       sync.Mutex
	releases []release // any order; the API lists newest first
	hits     []string  // download paths in order
	apiURLs  []string
	apiAuth  []string // Authorization header of each releases request
	dlAuth   []string // Authorization header of each download request
	// The GitHub releases of microsoft/vscode, for the release dates.
	ghStatus int // 0 serves the list
	ghRels   []ghRelease
	ghAuth   []string // Authorization header of each release dates request
}

type ghRelease struct {
	Tag        string `json:"tag_name"`
	Created    string `json:"created_at,omitempty"`
	Published  string `json:"published_at"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func newFakeCVE(t *testing.T) *fakeCVE {
	f := &fakeCVE{}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	return f
}

func date(tag string) string { return tag[4:14] }
func hhmm(tag string) string { return tag[15:19] }

func (f *fakeCVE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/repos/microsoft/vscode/releases" {
		f.ghAuth = append(f.ghAuth, r.Header.Get("Authorization"))
		if f.ghStatus != 0 {
			w.WriteHeader(f.ghStatus)
			return
		}
		page, per := 1, 100
		fmt.Sscan(r.URL.Query().Get("page"), &page)
		fmt.Sscan(r.URL.Query().Get("per_page"), &per)
		lo, hi := min((page-1)*per, len(f.ghRels)), min(page*per, len(f.ghRels))
		json.NewEncoder(w).Encode(append([]ghRelease{}, f.ghRels[lo:hi]...))
		return
	}
	if r.URL.Path == "/releases" {
		f.apiURLs = append(f.apiURLs, r.URL.String()+" "+r.Header.Get("Accept"))
		f.apiAuth = append(f.apiAuth, r.Header.Get("Authorization"))
		type asset struct {
			Name  string `json:"name"`
			URL   string `json:"browser_download_url"`
			State string `json:"state,omitempty"`
		}
		type rel struct {
			Tag    string  `json:"tag_name"`
			Draft  bool    `json:"draft,omitempty"`
			Assets []asset `json:"assets"`
		}
		var out []rel
		rels := slices.Clone(f.releases)
		slices.SortFunc(rels, func(a, b release) int { return strings.Compare(b.tag, a.tag) })
		for _, rl := range rels {
			x := rel{Tag: rl.tag, Draft: rl.draft, Assets: []asset{{Name: "release_notes.md", URL: f.URL + "/dl/" + rl.tag + "/release_notes.md"}}}
			if rl.baseline != nil {
				n := date(rl.tag) + "_all_CVEs_at_midnight.zip.zip"
				x.Assets = append(x.Assets, asset{Name: n, URL: f.URL + "/dl/" + rl.tag + "/" + n})
			}
			if rl.delta != nil || rl.deltaState != "" || rl.deltaStatus != 0 {
				n := date(rl.tag) + "_delta_CVEs_at_" + hhmm(rl.tag) + "Z.zip"
				x.Assets = append(x.Assets, asset{Name: n, URL: f.URL + "/dl/" + rl.tag + "/" + n, State: rl.deltaState})
			}
			out = append(out, x)
		}
		json.NewEncoder(w).Encode(out)
		return
	}
	f.dlAuth = append(f.dlAuth, r.Header.Get("Authorization"))
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/dl/"), "/")
	if len(parts) == 2 {
		for _, rl := range f.releases {
			if rl.tag != parts[0] {
				continue
			}
			f.hits = append(f.hits, r.URL.Path)
			switch {
			case strings.Contains(parts[1], "_all_CVEs_"):
				w.Write(rl.baseline)
			case strings.Contains(parts[1], "_delta_CVEs_"):
				if rl.deltaStatus != 0 {
					w.WriteHeader(rl.deltaStatus)
					return
				}
				w.Write(rl.delta)
			}
			return
		}
	}
	http.NotFound(w, r)
}

func (f *fakeCVE) downloads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.hits)
}

func (f *fakeCVE) reset() {
	f.mu.Lock()
	f.hits = nil
	f.mu.Unlock()
}

func (f *fakeCVE) add(r release) {
	f.mu.Lock()
	f.releases = append(f.releases, r)
	f.mu.Unlock()
}

type harness struct {
	t   *testing.T
	f   *fakeCVE
	st  *store.Store
	db  string
	env *source.Env
	src source.Source
}

func newHarness(t *testing.T) *harness {
	f := newFakeCVE(t)
	// One release, so that a test that is not about the release dates gets
	// no warning for an empty list.
	f.ghRels = []ghRelease{vscode1552}
	db := filepath.Join(t.TempDir(), "s.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &harness{t: t, f: f, st: st, db: db, src: New(), env: &source.Env{
		Store: st,
		Fetch: fetch.New(fetch.Options{Retries: -1}),
		Cfg: config.Config{CacheDir: t.TempDir(), HTTPConcurrency: 8, Workers: 2,
			// The test mapping gives vscode a date rule, so every sync
			// asks for its releases: from the fake, never from GitHub.
			Sources: config.SourceURLs{CVEListReleasesAPI: f.URL + "/releases", GitHubAPI: f.URL}},
		Mapping: testMapping(t),
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Workers: 2,
	}}
}

func (f *fakeCVE) setDelta(tag string, delta []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.releases {
		if f.releases[i].tag == tag {
			f.releases[i].delta = delta
			f.releases[i].deltaState = "uploaded"
			f.releases[i].deltaStatus = 0
		}
	}
}

func (h *harness) syncErr() (source.Stats, error) {
	h.t.Helper()
	seq, err := h.st.BeginRun()
	if err != nil {
		h.t.Fatal(err)
	}
	h.env.Seq = seq
	return h.src.Sync(context.Background(), h.env)
}

func (h *harness) sync() source.Stats {
	h.t.Helper()
	s, err := h.syncErr()
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

func (h *harness) ids(shard string) []string {
	h.t.Helper()
	var ids []string
	err := h.st.All(shard, func(e feed.Entry) error {
		ids = append(ids, e.ID)
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
	slices.Sort(ids)
	return ids
}

// severities returns the stored CNA severity of every CVE, also of the ones
// without a record.
func (h *harness) severities() map[string]feed.Severity {
	h.t.Helper()
	db, err := sql.Open("sqlite", "file:"+h.db+"?_pragma=query_only(1)")
	if err != nil {
		h.t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT cve, cna FROM cve_facts`)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]feed.Severity{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			h.t.Fatal(err)
		}
		var sev feed.Severity
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &sev); err != nil {
				h.t.Fatal(err)
			}
		}
		out[id] = sev
	}
	return out
}

func (h *harness) state() store.State {
	h.t.Helper()
	st, err := h.st.SourceState("cvelist")
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

const day1, day2 = "2026-11-03", "2026-11-04"

func tag(d, hm string) string { return "cve_" + d + "_" + hm + "Z" }

// baseRelease is a release with the baseline and a delta.
func baseRelease(t *testing.T, d, hm string, base, delta map[string][]byte) release {
	return release{tag: tag(d, hm), baseline: baselineZip(t, d, base), delta: deltaZip(t, delta)}
}

func TestCVEListFull(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400",
		map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001"), "CVE-2026-0002": other("CVE-2026-0002")},
		map[string][]byte{"CVE-2026-0003": chrome("CVE-2026-0003")}))
	stats := h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0003"})
	sev := h.severities()
	if len(sev) != 3 || sev["CVE-2026-0002"].Level != feed.SeverityCritical {
		t.Fatalf("severities %+v", sev)
	}
	if stats.Puts != 2 || stats.Warnings != 0 {
		t.Fatalf("stats %+v", stats)
	}
	if st := h.state(); st.Cursor != tag(day1, "1400") || !strings.Contains(st.Extra, `"baseline_date":"2026-11-03"`) ||
		!strings.Contains(st.Extra, `"mapping_hash":"`+h.env.Mapping.Hash()+`"`) {
		t.Fatalf("state %+v", st)
	}
	eq(t, h.f.downloads(), []string{
		"/dl/" + tag(day1, "1400") + "/2026-11-03_all_CVEs_at_midnight.zip.zip",
		"/dl/" + tag(day1, "1400") + "/2026-11-03_delta_CVEs_at_1400Z.zip",
	})
	if _, err := os.Stat(filepath.Join(h.env.Cfg.CacheDir, "cvelist", "baseline.zip")); err != nil {
		t.Fatal("inner baseline not cached:", err)
	}
	if _, err := os.Stat(filepath.Join(h.env.Cfg.CacheDir, "cvelist", "baseline.zip.zip")); err == nil {
		t.Fatal("outer zip not deleted")
	}
	if len(h.f.apiURLs) != 1 || !strings.Contains(h.f.apiURLs[0], "per_page=100") || !strings.HasSuffix(h.f.apiURLs[0], "application/vnd.github+json") {
		t.Fatalf("api calls %v", h.f.apiURLs)
	}
}

func TestCVEListIncrementalAllReleases(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	h.f.reset()
	h.f.add(release{tag: tag(day1, "2300"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0010": chrome("CVE-2026-0010")})})
	h.f.add(release{tag: tag(day2, "0200"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0012": chrome("CVE-2026-0012")})})
	h.f.add(release{tag: tag(day2, "0100"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0011": chrome("CVE-2026-0011")})})
	h.sync()
	eq(t, h.f.downloads(), []string{
		"/dl/" + tag(day1, "2300") + "/2026-11-03_delta_CVEs_at_2300Z.zip",
		"/dl/" + tag(day2, "0100") + "/2026-11-04_delta_CVEs_at_0100Z.zip",
		"/dl/" + tag(day2, "0200") + "/2026-11-04_delta_CVEs_at_0200Z.zip",
	})
	eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0010", "CVE-2026-0011", "CVE-2026-0012"})
	if got := h.state().Cursor; got != tag(day2, "0200") {
		t.Fatalf("cursor %s", got)
	}
	// Nothing new: no download.
	h.f.reset()
	h.sync()
	eq(t, h.f.downloads(), nil)
}

func TestCVEListProductRemoved(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0001"})
	h.f.add(release{tag: tag(day1, "1500"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0001": other("CVE-2026-0001")})})
	stats := h.sync()
	eq(t, h.ids(macShard), nil)
	if stats.Deletes != 1 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestCVEListRejectedDeletes(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001"), "CVE-2026-0002": chrome("CVE-2026-0002")}, nil))
	h.sync()
	h.f.add(release{tag: tag(day1, "1500"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0001": cveJSON("CVE-2026-0001", "REJECTED", "", "")})})
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0002"})
}

func TestCVEListMappingChangeForcesFull(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001"), "CVE-2026-0002": other("CVE-2026-0002")}, nil))
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0001"})
	// Another mapping: Acme Widget is now a product, Chrome is gone.
	path := filepath.Join(t.TempDir(), "products.yaml")
	yaml := `products:
  - id: widget
    kind: macapp
    name: Widget
    cve_products:
      - {vendor: "Acme", product: "Widget"}
    version_scheme: dotted
    exact: true
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := mapping.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h.env.Mapping = m
	h.f.reset()
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0002"})
	// The cached baseline is from the date of the newest release: no new download.
	eq(t, h.f.downloads(), []string{"/dl/" + tag(day1, "1400") + "/2026-11-03_delta_CVEs_at_1400Z.zip"})
	if !strings.Contains(h.state().Extra, m.Hash()) {
		t.Fatalf("state %+v", h.state())
	}
}

// TestCVEListConverterVersionChangeForcesFull covers ruling R427: a state
// written by a converter of another version makes the next run convert every
// record again, from the cached baseline, so a converter fix reaches the feed
// with no --full.
func TestCVEListConverterVersionChangeForcesFull(t *testing.T) {
	cases := []struct {
		name     string
		stored   string // the converter_version member of the stored state, or ""
		wantFull bool
	}{
		{"an older build wrote no version", "", true},
		{"the current version", fmt.Sprintf(`,"converter_version":%d`, converterVersion), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
			h.sync()
			st := h.state()
			st.Extra = `{"baseline_date":"` + day1 + `","mapping_hash":"` + h.env.Mapping.Hash() + `"` + c.stored + `}`
			if err := h.st.SetSourceState("cvelist", st); err != nil {
				t.Fatal(err)
			}
			h.f.reset()
			h.sync()
			// A full run reads the cached baseline again and downloads the
			// delta of its day; an incremental run with no new release
			// downloads nothing.
			var want []string
			if c.wantFull {
				want = []string{"/dl/" + tag(day1, "1400") + "/2026-11-03_delta_CVEs_at_1400Z.zip"}
			}
			eq(t, h.f.downloads(), want)
			var got extra
			if err := json.Unmarshal([]byte(h.state().Extra), &got); err != nil {
				t.Fatal(err)
			}
			if got.ConverterVersion != converterVersion {
				t.Fatalf("stored converter version %d, want %d", got.ConverterVersion, converterVersion)
			}
		})
	}
}

func TestCVEListMappingChangeNewDayDownloadsAgain(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	path := filepath.Join(t.TempDir(), "products.yaml")
	os.WriteFile(path, []byte("products:\n  - {id: w, kind: macapp, name: W, cve_products: [{vendor: Acme, product: Widget}], version_scheme: dotted}\n"), 0o644)
	m, err := mapping.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h.env.Mapping = m
	h.f.reset()
	h.f.releases = []release{baseRelease(t, day2, "0100", map[string][]byte{"CVE-2026-0002": other("CVE-2026-0002")}, nil)}
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0002"})
	eq(t, h.f.downloads(), []string{
		"/dl/" + tag(day2, "0100") + "/2026-11-04_all_CVEs_at_midnight.zip.zip",
		"/dl/" + tag(day2, "0100") + "/2026-11-04_delta_CVEs_at_0100Z.zip",
	})
}

func TestCVEListCursorTooOldForcesFull(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	h.f.reset()
	// The API no longer lists the cursor release or anything before it.
	h.f.releases = []release{baseRelease(t, day2, "0100", map[string][]byte{"CVE-2026-0005": chrome("CVE-2026-0005")}, nil)}
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0005"}) // swept: 0001 is not in the new baseline
	if len(h.f.downloads()) != 2 {
		t.Fatalf("downloads %v", h.f.downloads())
	}
}

func TestCVEListBadRecordKeepsStoredCopy(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	// A full run whose baseline holds a broken copy of the record keeps the stored one.
	h.env.Full = true
	h.f.releases = []release{baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": []byte("{not json")}, nil)}
	stats := h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0001"})
	if stats.Warnings != 1 || stats.Deletes != 0 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestCVEListCorruptDeltaFailsKeepsStateAndRecords(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	before := h.state()
	// Next incremental delta is damaged.
	h.f.add(release{tag: tag(day1, "1500"), delta: []byte("not a zip")})
	if _, err := h.syncErr(); err == nil {
		t.Fatal("want error")
	}
	if h.state() != before {
		t.Fatal("state changed after a failed sync")
	}
	eq(t, h.ids(macShard), []string{"CVE-2026-0001"})
}

func TestCandidates(t *testing.T) {
	dir := t.TempDir()
	inner := zipOf(t, map[string][]byte{
		"cves/delta.json":           []byte(`{}`),
		"cves/2026/0xxx/CVE-1.json": chrome("CVE-1"),
		"cves/2026/0xxx/CVE-2.json": chrome("CVE-2"),
		"cves/2026/0xxx/CVE-3.json": cveJSON("CVE-3", "PUBLISHED", "Google", "Chrome OS"),
		"cves/2026/0xxx/CVE-4.json": other("CVE-4"),
		"cves/2026/0xxx/CVE-5.json": []byte("{bad"),
		"cves/2026/0xxx/CVE-6.json": cveJSON("CVE-6", "REJECTED", "", ""),
	})
	path := filepath.Join(dir, "baseline.zip")
	os.WriteFile(path, inner, 0o644)
	var out bytes.Buffer
	if err := Candidates(path, "CHROME", &out); err != nil {
		t.Fatal(err)
	}
	want := "Google\tChrome\t2\nGoogle\tChrome OS\t1\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
	if err := Candidates(filepath.Join(dir, "missing.zip"), "x", &out); err == nil {
		t.Fatal("want error for missing baseline")
	}
}

func TestCVEListMissingDeltaStopsAndResumes(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	h.f.add(release{tag: tag(day1, "1500"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0010": chrome("CVE-2026-0010")})})
	h.f.add(release{tag: tag(day1, "1600")}) // created, assets not attached yet
	h.f.add(release{tag: tag(day1, "1700"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0012": chrome("CVE-2026-0012")})})
	h.f.reset()
	stats := h.sync()
	if stats.Warnings != 1 {
		t.Fatalf("stats %+v", stats)
	}
	eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0010"})
	if got := h.state().Cursor; got != tag(day1, "1500") {
		t.Fatalf("cursor %s", got)
	}
	eq(t, h.f.downloads(), []string{"/dl/" + tag(day1, "1500") + "/2026-11-03_delta_CVEs_at_1500Z.zip"})
	// The asset arrives; the next run continues at that release.
	h.f.setDelta(tag(day1, "1600"), deltaZip(t, map[string][]byte{"CVE-2026-0011": chrome("CVE-2026-0011")}))
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0010", "CVE-2026-0011", "CVE-2026-0012"})
	if got := h.state().Cursor; got != tag(day1, "1700") {
		t.Fatalf("cursor %s", got)
	}
}

// GitHub can list a brand-new release as a draft, expose its delta asset with
// state "starter" while uploading, or answer 404 on the newest delta before
// the download URL is ready. Those wait for the next run instead of failing
// the source, while a 404 on an older release or a 500 still fails loudly.
func TestCVEListUnreadyDeltaWaitsForTheNextRun(t *testing.T) {
	delta15 := deltaZip(t, map[string][]byte{"CVE-2026-0010": chrome("CVE-2026-0010")})
	delta16 := deltaZip(t, map[string][]byte{"CVE-2026-0011": chrome("CVE-2026-0011")})
	delta17 := deltaZip(t, map[string][]byte{"CVE-2026-0012": chrome("CVE-2026-0012")})
	cases := []struct {
		name          string
		extra         []release
		wantErr       bool
		wantWarnings  int
		wantCursor    string
		wantIDs       []string
		wantDownloads []string
		wantResumes   bool // making 1600 ready lets the next run pick it up
	}{
		{
			name:          "draft newest release is skipped",
			extra:         []release{{tag: tag(day1, "1500"), delta: delta15}, {tag: tag(day1, "1600"), draft: true, deltaStatus: http.StatusNotFound}},
			wantWarnings:  0,
			wantCursor:    tag(day1, "1500"),
			wantIDs:       []string{"CVE-2026-0001", "CVE-2026-0010"},
			wantDownloads: []string{"/dl/" + tag(day1, "1500") + "/2026-11-03_delta_CVEs_at_1500Z.zip"},
		},
		{
			name:          "asset still uploading waits without downloading",
			extra:         []release{{tag: tag(day1, "1500"), delta: delta15}, {tag: tag(day1, "1600"), deltaState: "starter", deltaStatus: http.StatusNotFound}},
			wantWarnings:  1,
			wantCursor:    tag(day1, "1500"),
			wantIDs:       []string{"CVE-2026-0001", "CVE-2026-0010"},
			wantDownloads: []string{"/dl/" + tag(day1, "1500") + "/2026-11-03_delta_CVEs_at_1500Z.zip"},
			wantResumes:   true,
		},
		{
			name:         "newest release delta 404 waits and resumes on the next run",
			extra:        []release{{tag: tag(day1, "1500"), delta: delta15}, {tag: tag(day1, "1600"), deltaState: "uploaded", deltaStatus: http.StatusNotFound}},
			wantWarnings: 1,
			wantCursor:   tag(day1, "1500"),
			wantIDs:      []string{"CVE-2026-0001", "CVE-2026-0010"},
			wantResumes:  true,
		},
		{
			name: "older release delta 404 fails the sync",
			extra: []release{
				{tag: tag(day1, "1500"), delta: delta15},
				{tag: tag(day1, "1600"), deltaState: "uploaded", deltaStatus: http.StatusNotFound},
				{tag: tag(day1, "1700"), delta: delta17},
			},
			wantErr:    true,
			wantCursor: tag(day1, "1400"),
		},
		{
			name:       "newest release delta 500 fails the sync",
			extra:      []release{{tag: tag(day1, "1500"), delta: delta15}, {tag: tag(day1, "1600"), deltaState: "uploaded", deltaStatus: http.StatusInternalServerError}},
			wantErr:    true,
			wantCursor: tag(day1, "1400"),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
			h.sync()
			for _, rl := range c.extra {
				h.f.add(rl)
			}
			h.f.reset()
			stats, err := h.syncErr()
			if c.wantErr {
				if err == nil {
					t.Fatal("got nil error, want failure")
				}
				if got := h.state().Cursor; got != c.wantCursor {
					t.Fatalf("cursor after error = %s, want %s", got, c.wantCursor)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if stats.Warnings != c.wantWarnings {
				t.Fatalf("warnings = %d, want %d", stats.Warnings, c.wantWarnings)
			}
			if got := h.state().Cursor; got != c.wantCursor {
				t.Fatalf("cursor = %s, want %s", got, c.wantCursor)
			}
			eq(t, h.ids(macShard), c.wantIDs)
			if c.wantDownloads != nil {
				eq(t, h.f.downloads(), c.wantDownloads)
			}
			if c.wantResumes {
				h.f.setDelta(tag(day1, "1600"), delta16)
				h.sync()
				eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0010", "CVE-2026-0011"})
				if got := h.state().Cursor; got != tag(day1, "1600") {
					t.Fatalf("resumed cursor = %s, want %s", got, tag(day1, "1600"))
				}
			}
		})
	}
}

func TestCVEListFullMissingDeltaKeepsCursorBefore(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")},
		map[string][]byte{"CVE-2026-0002": chrome("CVE-2026-0002")}))
	h.f.add(release{tag: tag(day1, "1500"), baseline: baselineZip(t, day1, map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")})})
	stats := h.sync()
	if stats.Warnings != 1 {
		t.Fatalf("stats %+v", stats)
	}
	eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0002"})
	if got := h.state().Cursor; got != tag(day1, "1400") {
		t.Fatalf("cursor %s", got)
	}
}

func TestCVEListFullAppliesSameDayDeltasOnly(t *testing.T) {
	h := newHarness(t)
	h.f.add(release{tag: tag(day1, "2300"), delta: deltaZip(t, map[string][]byte{"CVE-2026-0099": chrome("CVE-2026-0099")})})
	base := baselineZip(t, day2, map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")})
	h.f.add(release{tag: tag(day2, "0100"), baseline: base,
		delta: deltaZip(t, map[string][]byte{"CVE-2026-0002": chrome("CVE-2026-0002")})})
	h.f.add(release{tag: tag(day2, "0200"), baseline: base, delta: deltaZip(t, map[string][]byte{"CVE-2026-0003": chrome("CVE-2026-0003")})})
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0001", "CVE-2026-0002", "CVE-2026-0003"})
	eq(t, h.f.downloads(), []string{
		"/dl/" + tag(day2, "0200") + "/2026-11-04_all_CVEs_at_midnight.zip.zip",
		"/dl/" + tag(day2, "0100") + "/2026-11-04_delta_CVEs_at_0100Z.zip",
		"/dl/" + tag(day2, "0200") + "/2026-11-04_delta_CVEs_at_0200Z.zip",
	})
	if got := h.state().Cursor; got != tag(day2, "0200") {
		t.Fatalf("cursor %s", got)
	}
}

func TestCVEListFullDeltaRejectsBaselineRecord(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400",
		map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001"), "CVE-2026-0002": chrome("CVE-2026-0002")},
		map[string][]byte{"CVE-2026-0001": cveJSON("CVE-2026-0001", "REJECTED", "", "")}))
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0002"})
}

// storedZip is zipOf without compression, so a payload byte can be damaged.
func storedZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, b := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		w.Write(b)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCVEListFullCorruptBaselineEntryFails(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	before := h.state()
	inner := storedZip(t, map[string][]byte{
		"cves/2026/0xxx/CVE-2026-0001.json": chrome("CVE-2026-0001"),
		"cves/2026/0xxx/CVE-2026-0002.json": chrome("CVE-2026-0002"),
	})
	i := bytes.Index(inner, []byte("CVE-2026-0002\",\"state"))
	if i < 0 {
		t.Fatal("marker not found")
	}
	inner[i+len("CVE-2026-0002\",\"state")-3] ^= 0xff // damage a payload byte, the CRC no longer matches
	h.f.releases = []release{{tag: tag(day2, "0100"),
		baseline: zipOf(t, map[string][]byte{"2026-11-04_all_CVEs_at_midnight.zip": inner}),
		delta:    deltaZip(t, nil)}}
	if _, err := h.syncErr(); err == nil {
		t.Fatal("want error")
	}
	if h.state() != before {
		t.Fatal("state changed")
	}
	eq(t, h.ids(macShard), []string{"CVE-2026-0001"}) // nothing swept
}

func TestCVEListEmptyBaselineFailsBeforeSweep(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	h.sync()
	before := h.state()
	h.f.releases = []release{{tag: tag(day2, "0100"), baseline: baselineZip(t, day2, nil), delta: deltaZip(t, nil)}}
	if _, err := h.syncErr(); err == nil || !strings.Contains(err.Error(), "no CVE records") {
		t.Fatalf("err %v", err)
	}
	if h.state() != before {
		t.Fatal("state changed")
	}
	eq(t, h.ids(macShard), []string{"CVE-2026-0001"})
}

// A cached baseline that does not open as a zip (for example after a power
// loss) is deleted and downloaded again once.
func TestCVEListDamagedCachedBaselineDownloadsAgain(t *testing.T) {
	h := newHarness(t)
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001"), "CVE-2026-0002": other("CVE-2026-0002")}, nil))
	h.sync()
	cached := filepath.Join(h.env.Cfg.CacheDir, "cvelist", "baseline.zip")
	if err := os.WriteFile(cached, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "products.yaml")
	os.WriteFile(path, []byte("products:\n  - {id: w, kind: macapp, name: W, cve_products: [{vendor: Acme, product: Widget}], version_scheme: dotted}\n"), 0o644)
	m, err := mapping.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h.env.Mapping = m // a mapping change makes the next run full and reuse the cached baseline
	h.f.reset()
	h.sync()
	eq(t, h.ids(macShard), []string{"CVE-2026-0002"})
	eq(t, h.f.downloads(), []string{
		"/dl/" + tag(day1, "1400") + "/2026-11-03_all_CVEs_at_midnight.zip.zip",
		"/dl/" + tag(day1, "1400") + "/2026-11-03_delta_CVEs_at_1400Z.zip",
	})
}

// tokenHarness is a harness with one release that has a baseline, so a sync
// makes one releases request and at least one download request.
func tokenHarness(t *testing.T, token string) *harness {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", token)
	h := newHarness(t)
	h.f.add(baseRelease(t, "2026-11-03", "1500", map[string][]byte{"CVE-2026-0001": chrome("CVE-2026-0001")}, nil))
	return h
}

// pointAPIHostAt makes the fake server count as api.github.com.
func pointAPIHostAt(t *testing.T, h *harness) {
	t.Helper()
	old := githubAPIHost
	githubAPIHost = strings.TrimPrefix(h.f.URL, "http://")
	t.Cleanup(func() { githubAPIHost = old })
}

func TestCVEListSendsTheGitHubTokenOnlyToTheGitHubAPI(t *testing.T) {
	h := tokenHarness(t, "tok")
	pointAPIHostAt(t, h)
	h.sync()
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	if len(h.f.apiAuth) == 0 || h.f.apiAuth[0] != "Bearer tok" {
		t.Errorf("releases request Authorization = %q, want the bearer token", h.f.apiAuth)
	}
	if len(h.f.dlAuth) == 0 {
		t.Fatal("no download request was made, so the check proves nothing")
	}
	for _, a := range h.f.dlAuth {
		if a != "" {
			t.Errorf("a download request carried Authorization %q, want none", a)
		}
	}
}

func TestCVEListSendsNoTokenToAnotherHost(t *testing.T) {
	h := tokenHarness(t, "tok")
	h.sync()
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	if len(h.f.apiAuth) == 0 {
		t.Fatal("no releases request was made, so the check proves nothing")
	}
	for _, a := range h.f.apiAuth {
		if a != "" {
			t.Errorf("releases request to another host carried Authorization %q, want none", a)
		}
	}
}

func TestCVEListSendsNoTokenWhenNoneIsSet(t *testing.T) {
	h := tokenHarness(t, "")
	pointAPIHostAt(t, h)
	h.sync()
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	if len(h.f.apiAuth) == 0 {
		t.Fatal("no releases request was made, so the check proves nothing")
	}
	for _, a := range h.f.apiAuth {
		if a != "" {
			t.Errorf("releases request carried Authorization %q with no token set, want none", a)
		}
	}
}

// vscodePublication is a Microsoft record for vscode with lessThan
// "publication", published on 2021-04-13 (the shape of CVE-2021-28477).
func vscodePublication(id string) []byte {
	return []byte(fmt.Sprintf(`{"cveMetadata":{"cveId":%q,"state":"PUBLISHED","assignerShortName":"microsoft",
"datePublished":"2021-04-13T19:33:45.000Z","dateUpdated":"2026-11-01T00:00:00.000Z"},
"containers":{"cna":{"descriptions":[{"lang":"en","value":"Visual Studio Code Remote Code Execution Vulnerability"}],
"affected":[{"vendor":"Microsoft","product":"Visual Studio Code","versions":[{"version":"1.0.0","lessThan":"publication","versionType":"custom","status":"affected"}]}]}}}`, id))
}

// fixedOf returns the fixed versions of the stored macapp record id.
func (h *harness) fixedOf(id string) []string {
	h.t.Helper()
	var fixed []string
	found := false
	err := h.st.All(macShard, func(e feed.Entry) error {
		if e.ID != id || e.Vuln == nil {
			return nil
		}
		found = true
		for _, a := range e.Vuln.Affected {
			for _, r := range a.Ranges {
				for _, ev := range r.Events {
					if ev.Fixed != "" {
						fixed = append(fixed, ev.Fixed)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
	if !found {
		h.t.Fatalf("no stored record %s", id)
	}
	return fixed
}

func (h *harness) storedExtra() extra {
	h.t.Helper()
	var ex extra
	if err := json.Unmarshal([]byte(h.state().Extra), &ex); err != nil {
		h.t.Fatal(err)
	}
	return ex
}

const vscodeCVE = "CVE-2021-28477"

var (
	vscode1551 = ghRelease{Tag: "1.55.1", Published: "2021-04-08T18:25:24Z"}
	vscode1552 = ghRelease{Tag: "1.55.2", Published: "2021-04-13T17:06:06Z"}
)

func TestReleaseDatesFetchFailureKeepsTheStoredList(t *testing.T) {
	h := newHarness(t)
	h.f.ghRels = []ghRelease{vscode1551, vscode1552}
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{vscodeCVE: vscodePublication(vscodeCVE)}, nil))
	h.sync()
	eq(t, h.fixedOf(vscodeCVE), []string{"1.55.2"})

	// GitHub fails, and a new delta converts the record again: it must
	// keep its bound from the stored list, not fall back to "not sure".
	h.f.mu.Lock()
	h.f.ghStatus = http.StatusInternalServerError
	h.f.mu.Unlock()
	h.f.add(release{tag: tag(day1, "1500"), delta: deltaZip(t, map[string][]byte{vscodeCVE: vscodePublication(vscodeCVE)})})
	stats := h.sync()
	if stats.Warnings == 0 {
		t.Error("a failed release dates fetch gave no warning")
	}
	eq(t, h.fixedOf(vscodeCVE), []string{"1.55.2"})
	if got := h.storedExtra().ReleaseDates["vscode"]; len(got) != 2 {
		t.Fatalf("stored vscode releases %v, want the 2 of the first run", got)
	}
}

func TestAWaitingRecordGetsItsBoundWhenANewReleaseComes(t *testing.T) {
	h := newHarness(t)
	h.f.ghRels = []ghRelease{vscode1551}
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{vscodeCVE: vscodePublication(vscodeCVE)}, nil))
	h.sync()
	eq(t, h.fixedOf(vscodeCVE), nil)
	if _, ok := h.storedExtra().Waiting[vscodeCVE]; !ok {
		t.Fatalf("%s is not waiting after a run with no release after its date", vscodeCVE)
	}

	// No new CVE List release, so the run is incremental with no delta;
	// the new VS Code release alone must reach the record.
	h.f.mu.Lock()
	h.f.ghRels = append(h.f.ghRels, vscode1552)
	h.f.mu.Unlock()
	h.f.reset()
	h.sync()
	eq(t, h.f.downloads(), nil)
	eq(t, h.fixedOf(vscodeCVE), []string{"1.55.2"})
	if _, ok := h.storedExtra().Waiting[vscodeCVE]; ok {
		t.Fatalf("%s still waits after it got its bound", vscodeCVE)
	}
}

// TestAReleaseIsDatedByItsCommitNotByItsLatePublication: GitHub published the
// releases 1.39.0 to 1.39.2 of VS Code on 2019-10-24, up to 16 days after
// they came out. A date that is too late moves a release that shipped before
// the advisory, without the fix, to after it, where it can become the bound
// and look fixed. The date of the release's commit is never later than the
// release, so the bound can only be too high, never too low.
func TestAReleaseIsDatedByItsCommitNotByItsLatePublication(t *testing.T) {
	h := newHarness(t)
	h.f.ghRels = []ghRelease{
		vscode1551,
		// Its commit is from before the advisory day of vscodeCVE
		// (2021-04-13), its publication from that day.
		{Tag: "1.55.2", Created: "2021-04-12T21:00:00Z", Published: "2021-04-13T17:06:06Z"},
		{Tag: "1.56.0", Created: "2021-05-05T20:00:00Z", Published: "2021-05-06T08:00:00Z"},
	}
	h.f.add(baseRelease(t, day1, "1400", map[string][]byte{vscodeCVE: vscodePublication(vscodeCVE)}, nil))
	h.sync()
	eq(t, h.fixedOf(vscodeCVE), []string{"1.56.0"})
}

func TestTheGitHubTokenGoesOnlyToTheGitHubAPIForReleaseDates(t *testing.T) {
	cases := []struct {
		name    string
		apiHost bool // the release dates host counts as api.github.com
		want    string
	}{
		{name: "the GitHub API gets the token", apiHost: true, want: "Bearer tok"},
		{name: "another host gets no token", apiHost: false, want: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := tokenHarness(t, "tok")
			if c.apiHost {
				pointAPIHostAt(t, h)
			}
			h.f.ghRels = []ghRelease{vscode1552}
			h.sync()
			h.f.mu.Lock()
			defer h.f.mu.Unlock()
			if len(h.f.ghAuth) == 0 {
				t.Fatal("no release dates request was made, so the check proves nothing")
			}
			for _, a := range h.f.ghAuth {
				if a != c.want {
					t.Errorf("release dates request Authorization = %q, want %q", a, c.want)
				}
			}
		})
	}
}
