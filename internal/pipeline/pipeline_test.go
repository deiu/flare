package pipeline

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/source/signals"
	"github.com/deiu/flare/internal/store"
	mappingdata "github.com/deiu/flare/mapping"
)

const (
	cveTag     = "cve_2026-11-03_0000Z"
	baseAsset  = "2026-11-03_all_CVEs_at_midnight.zip.zip"
	deltaAsset = "2026-11-03_delta_CVEs_at_0000Z.zip"
	kevCVE     = "CVE-2026-59310" // first entry of the KEV fixture
)

var t0 = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// wantShards are the shards the fixtures must give.
var wantShards = []string{"npm", "flare-macapp", "flare-apple-os", "flare-runtime", "homebrew", "signals", "kev", "epss", "severity", "eol", "mapping"}

// epssFixture is the EPSS fixture with one more row, for kevCVE. The fixture
// names no CVE that a fixture record references, so without the row the
// signals source has no CVE to put in the epss shard, the feed has no such
// shard, and the engine reports it as missing and covers nothing. The record
// GHSA-test-1 names kevCVE (see npmRecord).
func epssFixture(t *testing.T) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(fixture(t, "epss/testdata/epss.csv.gz")))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(zw, "%s,0.5,0.9\n", kevCVE); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "source", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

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
		if _, err := w.Write(files[n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "-C", dir}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// gitRepo makes a local repository with files (path relative to the repo).
func gitRepo(t *testing.T, files map[string][]byte) string {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	for name, body := range files {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "c")
	return repo
}

// npmRecord is an OSV npm record. The details make each record large, so with
// many records the snapshot is larger than a one-record delta.
func npmRecord(id string, modified time.Time, fixed string) []byte {
	// GHSA-test-1 names kevCVE, which the KEV and EPSS fixtures list. Only a
	// CVE that a record names gets an epss or severity row (R522), so without
	// this alias the epss shard would be empty.
	aliases := ""
	if id == "GHSA-test-1" {
		aliases = fmt.Sprintf(`"aliases":[%q],`, kevCVE)
	}
	return []byte(fmt.Sprintf(`{"id":%q,"modified":%q,`+aliases+`"summary":"Issue in pkg-%s",
"details":%q,
"affected":[{"package":{"ecosystem":"npm","name":"pkg-%s"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":%q}]}]}]}`,
		id, modified.Format(time.RFC3339Nano), id, strings.Repeat("Details of "+id+". ", 40), id, fixed))
}

type csvLine struct {
	ts time.Time
	id string
}

// world is one fake upstream: an HTTP server for every HTTP source and local
// Git repositories for Homebrew and Node.js.
type world struct {
	srv *httptest.Server
	cfg config.Config
	pub ed25519.PublicKey

	baseline, delta []byte // CVE List assets

	mu        sync.Mutex
	npm       map[string][]byte
	csv       []csvLine // newest first
	kevStatus int       // 0 serves the fixture
	hits      atomic.Int32
}

func newWorld(t *testing.T) *world {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	saved := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	t.Cleanup(func() { slog.SetDefault(saved) })

	w := &world{}
	w.setNPMCount(5)
	chrome := fixture(t, "cvelist/testdata/CVE-2024-7971.json")
	inner := zipOf(t, map[string][]byte{"cves/2024/7xxx/CVE-2024-7971.json": chrome, "cves/delta.json": []byte(`{"new":[]}`)})
	w.baseline = zipOf(t, map[string][]byte{"2026-11-03_all_CVEs_at_midnight.zip": inner})
	w.delta = zipOf(t, map[string][]byte{"deltaCves/CVE-2024-7971.json": chrome})

	static := map[string][]byte{
		"/epss.csv.gz":       epssFixture(t),
		"/sofa/macos.json":   fixture(t, "sofa/testdata/macos.json"),
		"/sofa/safari.json":  fixture(t, "sofa/testdata/safari.json"),
		"/chromerel.xml":     fixture(t, "chromerel/testdata/wild-march.xml"),
		"/node/index.json":   fixture(t, "nodejs/testdata/index.json"),
		"/eol/nodejs":        fixture(t, "eol/testdata/nodejs.json"),
		"/nvd":               fixture(t, "nvd/testdata/cve.json"),
		"/cve/" + baseAsset:  w.baseline,
		"/cve/" + deltaAsset: w.delta,
	}
	kev := fixture(t, "kev/testdata/kev.json")
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.hits.Add(1)
		if b, ok := static[r.URL.Path]; ok {
			rw.Write(b)
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		switch p := r.URL.Path; {
		case p == "/kev.json":
			if w.kevStatus != 0 {
				rw.WriteHeader(w.kevStatus)
				return
			}
			rw.Write(kev)
		case p == "/cve/releases":
			type asset struct {
				Name string `json:"name"`
				URL  string `json:"browser_download_url"`
			}
			json.NewEncoder(rw).Encode([]map[string]any{{
				"tag_name": cveTag,
				"assets": []asset{
					{baseAsset, w.srv.URL + "/cve/" + baseAsset},
					{deltaAsset, w.srv.URL + "/cve/" + deltaAsset},
				},
			}})
		case p == "/osv/npm/all.zip":
			rw.Write(zipOf(t, prefixed(w.npm)))
		case p == "/osv/npm/modified_id.csv":
			for _, l := range w.csv {
				fmt.Fprintf(rw, "%s,%s\n", l.ts.Format(time.RFC3339Nano), l.id)
			}
		case strings.HasPrefix(p, "/osv/npm/") && strings.HasSuffix(p, ".json"):
			b, ok := w.npm[strings.TrimSuffix(strings.TrimPrefix(p, "/osv/npm/"), ".json")]
			if !ok {
				http.NotFound(rw, r)
				return
			}
			rw.Write(b)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(w.srv.Close)

	brew := gitRepo(t, map[string][]byte{
		"advisories/BREW-abcde-CPANSA-Mojolicious-2021-02.json": fixture(t, "homebrew/testdata/BREW-abcde-CPANSA-Mojolicious-2021-02.json"),
		"advisories/BREW-abi3audit-CVE-2024-35195.json":         fixture(t, "homebrew/testdata/BREW-abi3audit-CVE-2024-35195.json"),
	})
	node := gitRepo(t, map[string][]byte{
		"vuln/core/1.json":  fixture(t, "nodejs/testdata/1.json"),
		"vuln/core/24.json": fixture(t, "nodejs/testdata/24.json"),
	})

	dir := t.TempDir()
	w.cfg = config.Config{
		CacheDir:         filepath.Join(dir, "cache"),
		OutDir:           filepath.Join(dir, "feed"),
		DBPath:           filepath.Join(dir, "pipeline.db"),
		SigningKey:       filepath.Join(dir, "feed.key"),
		OSVEcosystems:    []string{"npm"},
		EOLProducts:      []string{"nodejs"},
		Workers:          2,
		HTTPConcurrency:  4,
		NVD:              config.NVDConfig{Enabled: true, APIKeyEnv: "FLARE_TEST_NVD_KEY_NOT_SET", MaxLookupsPerRun: 50},
		DeltaRetention:   168 * time.Hour,
		ManifestValidFor: 48 * time.Hour,
		LegacySignals:    true, // the shipped default
		Sources: config.SourceURLs{
			OSV:                w.srv.URL + "/osv",
			CVEListReleasesAPI: w.srv.URL + "/cve/releases",
			KEV:                w.srv.URL + "/kev.json",
			EPSS:               w.srv.URL + "/epss.csv.gz",
			SOFAMacOS:          w.srv.URL + "/sofa/macos.json",
			SOFASafari:         w.srv.URL + "/sofa/safari.json",
			HomebrewGit:        "file://" + brew,
			NodeSecurityGit:    "file://" + node,
			NodeDistIndex:      w.srv.URL + "/node/index.json",
			EOL:                w.srv.URL + "/eol",
			NVD:                w.srv.URL + "/nvd",
			ChromeReleases:     w.srv.URL + "/chromerel.xml",
			GitHubAPI:          w.srv.URL + "/github",
		},
	}
	if err := feed.GenerateKeyFiles(w.cfg.SigningKey, w.cfg.SigningKey+".pub"); err != nil {
		t.Fatal(err)
	}
	pub, err := feed.LoadPublicKey(w.cfg.SigningKey + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	w.pub = pub
	return w
}

func prefixed(recs map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(recs))
	for id, b := range recs {
		out[id+".json"] = b
	}
	return out
}

// setNPM changes one npm record and puts its line on top of the CSV.
func (w *world) setNPM(id string, modified time.Time, fixed string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.npm[id] = npmRecord(id, modified, fixed)
	w.csv = append([]csvLine{{modified, id}}, w.csv...)
}

// setNPMCount makes the npm upstream hold exactly the records GHSA-test-1 to
// GHSA-test-n, each modified n minutes after t0 at most, with the CSV to match.
// A record that goes away is removed from the store only by a full sync.
func (w *world) setNPMCount(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.npm = map[string][]byte{}
	w.csv = nil
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("GHSA-test-%d", i)
		ts := t0.Add(time.Duration(i) * time.Minute)
		w.npm[id] = npmRecord(id, ts, "1.0.0")
		w.csv = append([]csvLine{{ts, id}}, w.csv...)
	}
}

func (w *world) setKEVStatus(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.kevStatus = code
}

func testHooks() hooks {
	h := defaultHooks()
	h.retries = -1 // a 500 must fail at once, not after seconds of backoff
	return h
}

func (w *world) run(t *testing.T, o Options) Report {
	t.Helper()
	rep, err := run(context.Background(), w.cfg, o, testHooks())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return rep
}

// manifest reads and verifies the published manifest, and checks that every
// file it lists is on disk with the listed hash.
func (w *world) manifest(t *testing.T) feed.Manifest {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(w.cfg.OutDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := feed.VerifyManifest(b, w.pub)
	if err != nil {
		t.Fatalf("verify manifest: %v", err)
	}
	for name, sh := range m.Shards {
		refs := []feed.FileRef{sh.Snapshot}
		for _, d := range sh.Deltas {
			refs = append(refs, feed.FileRef{Path: d.Path, SHA256: d.SHA256})
		}
		for _, ref := range refs {
			data, err := os.ReadFile(filepath.Join(w.cfg.OutDir, filepath.FromSlash(ref.Path)))
			if err != nil {
				t.Fatalf("shard %s: %v", name, err)
			}
			if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != ref.SHA256 {
				t.Fatalf("shard %s: %s has the wrong hash", name, ref.Path)
			}
		}
	}
	return m
}

func (w *world) entries(t *testing.T, rel string) []feed.Entry {
	t.Helper()
	f, err := os.Open(filepath.Join(w.cfg.OutDir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []feed.Entry
	if err := feed.ReadEntries(f, func(e feed.Entry) error { out = append(out, e); return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func checkShards(t *testing.T, m feed.Manifest) {
	t.Helper()
	for _, s := range wantShards {
		if sh, ok := m.Shards[s]; !ok || sh.Snapshot.Path == "" {
			t.Errorf("shard %s missing from the manifest", s)
		}
	}
}

func TestRunEndToEnd(t *testing.T) {
	w := newWorld(t)
	rep := w.run(t, Options{})
	if len(rep.Errors) != 0 {
		t.Fatalf("errors: %v", rep.Errors)
	}
	m := w.manifest(t)
	if m.Seq != rep.Seq || rep.Manifest.Seq != rep.Seq {
		t.Fatalf("manifest seq %d, report manifest seq %d, report seq %d", m.Seq, rep.Manifest.Seq, rep.Seq)
	}
	checkShards(t, m)
	names, err := Sources(w.cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if _, ok := rep.Stats[n]; !ok {
			t.Errorf("no stats for %s", n)
		}
	}
	if rep.Stats["osv:npm"].Puts != 5 {
		t.Errorf("osv:npm stats = %+v, want 5 puts", rep.Stats["osv:npm"])
	}
	products := 0
	for _, e := range w.entries(t, m.Shards["mapping"].Snapshot.Path) {
		if e.Product != nil {
			products++
		}
	}
	embedded, err := loadMapping("")
	if err != nil {
		t.Fatal(err)
	}
	if products != len(embedded.Products()) {
		t.Errorf("mapping shard has %d products, embedded mapping has %d", products, len(embedded.Products()))
	}

	const changed = "GHSA-test-3"
	w.setNPM(changed, t0.Add(time.Hour), "1.2.0")
	rep2 := w.run(t, Options{})
	if len(rep2.Errors) != 0 {
		t.Fatalf("second run errors: %v", rep2.Errors)
	}
	m2 := w.manifest(t)
	if m2.Seq != m.Seq+1 {
		t.Fatalf("second manifest seq %d, want %d", m2.Seq, m.Seq+1)
	}
	checkShards(t, m2)
	npm := m2.Shards["npm"]
	if len(npm.Deltas) != 1 || npm.Deltas[0].From != m.Seq || npm.Deltas[0].To != m2.Seq {
		t.Fatalf("npm deltas = %+v, want one from %d to %d", npm.Deltas, m.Seq, m2.Seq)
	}
	got := w.entries(t, npm.Deltas[0].Path)
	if len(got) != 1 || got[0].Op != feed.OpPut || got[0].ID != changed {
		t.Fatalf("npm delta entries = %+v, want one put of %s", got, changed)
	}
	for name, sh := range m2.Shards {
		if name != "npm" && name != "signals" && !slices.Contains(feed.SignalShards, name) && len(sh.Deltas) != 0 {
			t.Errorf("shard %s got deltas %+v", name, sh.Deltas)
		}
	}
}

// kevFacts reports whether the store still has KEV data for kevCVE, both as a
// fact and in its signal.
func kevFacts(t *testing.T, dbPath string) (fact, signal bool) {
	t.Helper()
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	err = st.CVEFacts(func(f store.CVEFacts) error {
		if f.CVE == kevCVE && f.KEV != nil {
			fact = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Both the legacy shard and the kev shard must hold the KEV data, so a
	// run that loses it from either one shows.
	signal = true
	for _, shard := range []string{feed.ShardSignals, feed.ShardKEV} {
		found := false
		err = st.All(shard, func(e feed.Entry) error {
			if e.ID == kevCVE && e.Signal != nil && e.Signal.KEV != nil {
				found = true
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		signal = signal && found
	}
	return fact, signal
}

func TestRunPartialFailure(t *testing.T) {
	w := newWorld(t)
	w.run(t, Options{})
	if fact, signal := kevFacts(t, w.cfg.DBPath); !fact || !signal {
		t.Fatalf("after the first run: KEV fact %v, KEV signal %v", fact, signal)
	}

	w.setKEVStatus(http.StatusInternalServerError)
	rep := w.run(t, Options{})
	if rep.Errors["kev"] == nil {
		t.Fatalf("Errors = %v, want an error for kev", rep.Errors)
	}
	if len(rep.Errors) != 1 {
		t.Errorf("Errors = %v, want only kev", rep.Errors)
	}
	m := w.manifest(t)
	if m.Seq != rep.Seq || rep.Manifest.Seq != rep.Seq {
		t.Fatalf("manifest seq %d, report seq %d: the run did not publish", m.Seq, rep.Seq)
	}
	checkShards(t, m)
	if fact, signal := kevFacts(t, w.cfg.DBPath); !fact || !signal {
		t.Fatalf("after the failed KEV run: KEV fact %v, KEV signal %v; want both kept", fact, signal)
	}
}

func TestACompactFailureDoesNotFailAPublishedRun(t *testing.T) {
	w := newWorld(t)
	h := testHooks()
	var gotFull bool
	h.compact = func(_ *store.Store, full bool) (string, error) {
		gotFull = full
		return "", errors.New("disk is full")
	}
	rep, err := run(context.Background(), w.cfg, Options{Full: true}, h)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !gotFull {
		t.Error("compact did not get full = true from run --full")
	}
	if rep.CompactErr == nil {
		t.Error("the compact error is not in the report")
	}
	if len(rep.Errors) != 0 {
		t.Errorf("Errors = %v, a compact error must not count as a source error", rep.Errors)
	}
	if m := w.manifest(t); m.Seq != rep.Seq {
		t.Errorf("manifest seq %d, report seq %d: the run did not publish", m.Seq, rep.Seq)
	}
}

func TestRunMissingKeyFailsFast(t *testing.T) {
	w := newWorld(t)
	if err := os.Remove(w.cfg.SigningKey); err != nil {
		t.Fatal(err)
	}
	if _, err := run(context.Background(), w.cfg, Options{}, testHooks()); err == nil {
		t.Fatal("run without a signing key: err = nil")
	}
	if n := w.hits.Load(); n != 0 {
		t.Errorf("%d requests before the key check", n)
	}
	if _, err := os.Stat(w.cfg.DBPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("store file: %v, want it not created", err)
	}
}

func TestRunOnly(t *testing.T) {
	w := newWorld(t)
	rep := w.run(t, Options{Only: []string{"kev"}})
	var ran []string
	for n := range rep.Stats {
		ran = append(ran, n)
	}
	slices.Sort(ran)
	if !slices.Equal(ran, []string{"kev", "signals"}) {
		t.Fatalf("ran %v, want kev and signals", ran)
	}
	if _, ok := w.manifest(t).Shards["signals"]; !ok {
		t.Fatal("signals shard not published")
	}
}

func TestSources(t *testing.T) {
	cfg := config.Config{OSVEcosystems: []string{"npm", "PyPI"}}
	all, err := Sources(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mapping", "apps", "cvelist", "osv:npm", "osv:PyPI", "homebrew", "nodejs", "sofa", "kev", "epss", "nvd", "eol", "chromerel", "signals"}
	if !slices.Equal(all, want) {
		t.Fatalf("Sources = %v, want %v", all, want)
	}
	only, err := Sources(cfg, []string{"epss", "osv:PyPI"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"osv:PyPI", "epss", "signals"}; !slices.Equal(only, want) {
		t.Fatalf("Sources(only) = %v, want %v", only, want)
	}
	if _, err := Sources(cfg, []string{"osv:Go"}); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("unknown source: err = %v, want ErrUnknownSource", err)
	}
	if _, err := run(context.Background(), cfg, Options{Only: []string{"nope"}}, testHooks()); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("Run with an unknown source: err = %v, want ErrUnknownSource", err)
	}
}

var errBrokenDisk = errors.New("disk I/O error")

// brokenStore closes the store and fails, as a source whose database went away.
type brokenStore struct{}

func (brokenStore) Name() string { return "broken" }

func (brokenStore) Sync(_ context.Context, env *source.Env) (source.Stats, error) {
	env.Store.Close()
	return source.Stats{}, errBrokenDisk
}

func TestRunStoreErrorAborts(t *testing.T) {
	w := newWorld(t)
	h := testHooks()
	h.sources = func(config.Config) []source.Source { return []source.Source{brokenStore{}, signals.New()} }
	rep, err := run(context.Background(), w.cfg, Options{}, h)
	if err == nil {
		t.Fatal("err = nil, want a fatal store error")
	}
	if _, ok := rep.Stats["signals"]; ok {
		t.Error("signals ran after the store error")
	}
	if _, err := os.Stat(filepath.Join(w.cfg.OutDir, "manifest.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("manifest: %v, want none published", err)
	}
}

func TestLoadMapping(t *testing.T) {
	m, err := loadMapping("")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(mappingdata.Products)
	if m.Hash() != hex.EncodeToString(sum[:]) {
		t.Fatal("empty mapping_file did not use the embedded mapping")
	}
	m, err = loadMapping(filepath.Join("..", "source", "cvelist", "testdata", "products.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(m.Products(), func(p feed.Product) bool { return p.ID == "svg-optimizer" }) {
		t.Fatal("a set mapping_file was not loaded")
	}
	if _, err := loadMapping(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing mapping_file: err = nil")
	}
}

func TestLoadApps(t *testing.T) {
	g, err := loadApps("")
	if err != nil {
		t.Fatal(err)
	}
	want, err := appguide.Parse(mappingdata.Apps, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Entries()) == 0 || len(g.Entries()) != len(want.Entries()) {
		t.Fatal("empty apps_file did not use the embedded file")
	}
	path := filepath.Join(t.TempDir(), "apps.yaml")
	body := "apps:\n  - {id: default, name: A, update_steps: [\"Open {name}.\"]}\n  - {id: default-relaunch, name: A, update_steps: [\"Quit {name}.\"]}\n  - {id: only-one, name: One, bundle_ids: [com.example.one], description: One., updates: self, update_steps: [\"Open {name}.\"]}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err = loadApps(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(g.Entries(), func(e feed.AppGuide) bool { return e.ID == "only-one" }) {
		t.Fatal("a set apps_file was not loaded")
	}
	if _, err := loadApps(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing apps_file: err = nil")
	}
}

// ran records that it was synced.
type ran struct{ did *bool }

func (ran) Name() string { return "ran" }

func (r ran) Sync(context.Context, *source.Env) (source.Stats, error) {
	*r.did = true
	return source.Stats{}, nil
}

func TestRunWithABadAppsFileStopsBeforeAnySource(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(t.TempDir(), "apps.yaml")
	body := "apps:\n  - {id: default, name: A, update_steps: [\"Open {name}.\"]}\n  - {id: default-relaunch, name: A, update_steps: [\"Quit {name}.\"]}\n  - {id: bad, name: B, bundle_ids: [com.example.bad], description: Bad., updates: self, update_steps: [\"Open {name}.\"], homepage_url: \"http://example.com\"}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	w.cfg.AppsFile = path
	var did bool
	h := testHooks()
	h.sources = func(config.Config) []source.Source { return []source.Source{ran{&did}, signals.New()} }
	_, err := run(context.Background(), w.cfg, Options{}, h)
	if !errors.Is(err, appguide.ErrInvalid) {
		t.Fatalf("err = %v, want appguide.ErrInvalid", err)
	}
	if did {
		t.Error("a source ran with a bad apps file")
	}
	if _, err := os.Stat(filepath.Join(w.cfg.OutDir, "manifest.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("manifest: %v, want none published", err)
	}
}

// panicky panics in Sync, as a source with a bug.
type panicky struct{}

func (panicky) Name() string { return "panicky" }

func (panicky) Sync(context.Context, *source.Env) (source.Stats, error) {
	var m map[string]int
	m["x"] = 1
	return source.Stats{}, nil
}

// A panic in one source is that source's error, with the stack in the log;
// the other sources run and the feed is published.
func TestRunSourcePanicIsSourceError(t *testing.T) {
	w := newWorld(t)
	var logBuf bytes.Buffer
	h := testHooks()
	h.log = slog.New(slog.NewTextHandler(&logBuf, nil))
	h.sources = func(config.Config) []source.Source { return []source.Source{panicky{}, signals.New()} }
	rep, err := run(context.Background(), w.cfg, Options{}, h)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	var pe *source.PanicError
	if !errors.As(rep.Errors["panicky"], &pe) {
		t.Fatalf("Errors = %v, want a PanicError for panicky", rep.Errors)
	}
	if _, ok := rep.Stats["signals"]; !ok || rep.Manifest.Seq != rep.Seq {
		t.Fatalf("signals did not run or the run did not publish: %+v", rep)
	}
	if l := logBuf.String(); !strings.Contains(l, "assignment to entry in nil map") || !strings.Contains(l, "pipeline_test.go") {
		t.Fatalf("log has no panic stack:\n%s", l)
	}
}

// A store that is behind the feed (pipeline.db deleted, feed kept) fails the
// run before any source runs, with a message that says what to do.
func TestRunFeedAheadOfStoreFails(t *testing.T) {
	w := newWorld(t)
	w.run(t, Options{})
	w.run(t, Options{})
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(w.cfg.DBPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	before := w.hits.Load()
	// More refused runs than the feed seq: a refused run must not use up a
	// seq, or the check would pass after enough hourly runs.
	for i := range 4 {
		_, err := run(context.Background(), w.cfg, Options{}, testHooks())
		if !errors.Is(err, publish.ErrSeqBehindFeed) || !strings.Contains(err.Error(), "pipeline.db") {
			t.Fatalf("run %d: err = %v, want ErrSeqBehindFeed naming pipeline.db", i, err)
		}
	}
	if n := w.hits.Load(); n != before {
		t.Errorf("%d requests after the seq check failed", n-before)
	}
	if m := w.manifest(t); m.Seq != 2 {
		t.Errorf("manifest seq %d, want 2 (unchanged)", m.Seq)
	}
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if last, err := st.LastRunSeq(); err != nil || last != 0 {
		t.Errorf("LastRunSeq = %d, %v; want 0 (refused runs use no seq)", last, err)
	}
}

// An upstream that suddenly serves far fewer records stops the publish: the
// feed keeps its seq until the owner runs again with AcceptDrops (R68).
func TestRunRefusesAPublishWhenAShardLostManyRecords(t *testing.T) {
	w := newWorld(t)
	w.setNPMCount(150)
	first := w.run(t, Options{})
	if got := w.manifest(t).Shards["npm"].Records; got != 150 {
		t.Fatalf("npm records after the first run = %d, want 150", got)
	}

	w.setNPMCount(20)
	// Only a full OSV sync deletes the records that are gone upstream.
	rep, err := run(context.Background(), w.cfg, Options{Full: true}, testHooks())
	if !errors.Is(err, publish.ErrShardDrop) {
		t.Fatalf("second run: err = %v, want ErrShardDrop", err)
	}
	if want := []publish.Drop{{Shard: "npm", Was: 150, Now: 20}}; !slices.Equal(rep.Drops, want) {
		t.Fatalf("drops = %+v, want %+v", rep.Drops, want)
	}
	if m := w.manifest(t); m.Seq != first.Seq {
		t.Fatalf("manifest seq %d after the refused run, want %d", m.Seq, first.Seq)
	}

	third := w.run(t, Options{AcceptDrops: true})
	m := w.manifest(t)
	if m.Seq != third.Seq || m.Shards["npm"].Records != 20 {
		t.Fatalf("third run: manifest seq %d (want %d), npm records %d (want 20)", m.Seq, third.Seq, m.Shards["npm"].Records)
	}
	if len(third.Drops) != 0 {
		t.Errorf("drops of the accepted run = %+v, want none", third.Drops)
	}
}

// steppingClock returns a clock that moves forward by step at every call, so a
// stretch of work that reads the clock twice lasts exactly one step. It never
// sleeps.
func steppingClock(base time.Time, step time.Duration) func() time.Time {
	var mu sync.Mutex
	t := base
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		cur := t
		t = t.Add(step)
		return cur
	}
}

func (w *world) history(t *testing.T) []store.RunRecord {
	t.Helper()
	runs, err := store.ReadRuns(w.cfg.DBPath, 50)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func TestRunRecordsHistoryWithTimingAndDownloadCounts(t *testing.T) {
	w := newWorld(t)
	base := time.Now().UTC().Truncate(time.Second)
	h := testHooks()
	h.now = steppingClock(base, 2*time.Second)
	rep, err := run(context.Background(), w.cfg, Options{Full: true}, h)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Start.Equal(base) || !rep.End.After(rep.Start) {
		t.Fatalf("Start %v End %v; want Start from the clock and End after it", rep.Start, rep.End)
	}
	if rep.PublishDuration != 2*time.Second || rep.CompactDuration != 2*time.Second {
		t.Fatalf("publish %v compact %v, want one clock step (2s) each", rep.PublishDuration, rep.CompactDuration)
	}
	runs := w.history(t)
	if len(runs) != 1 {
		t.Fatalf("%d runs recorded, want 1", len(runs))
	}
	r := runs[0]
	if r.Result != store.ResultPublished || !r.Full || r.Seq != rep.Seq || r.Error != "" {
		t.Fatalf("run = %+v, want published, full, seq %d", r, rep.Seq)
	}
	if !r.Start.Equal(rep.Start) || !r.End.Equal(rep.End) || r.Publish != rep.PublishDuration || r.Compact != rep.CompactDuration {
		t.Fatalf("history %+v does not match the report %+v", r, rep)
	}
	if len(r.Sources) != len(rep.Sources) || len(r.Sources) == 0 {
		t.Fatalf("%d source rows, report has %d", len(r.Sources), len(rep.Sources))
	}
	by := map[string]store.SourceRun{}
	for _, sr := range r.Sources {
		by[sr.Name] = sr
		if sr.Duration != 2*time.Second {
			t.Errorf("%s duration %v, want one clock step (2s)", sr.Name, sr.Duration)
		}
	}
	if kev := by["kev"]; kev.Requests < 1 || kev.Bytes <= 0 {
		t.Errorf("kev counts = %d requests, %d bytes; want its download counted", kev.Requests, kev.Bytes)
	}
	if hb := by["homebrew"]; hb.Requests != store.Unknown || hb.Bytes != store.Unknown {
		t.Errorf("homebrew counts = %d, %d; want unknown (Git does not use the fetch client)", hb.Requests, hb.Bytes)
	}
}

func TestRunRecordsAPartialRun(t *testing.T) {
	w := newWorld(t)
	w.setKEVStatus(http.StatusInternalServerError)
	h := testHooks()
	h.now = steppingClock(time.Now().UTC(), time.Second)
	rep, err := run(context.Background(), w.cfg, Options{}, h)
	if err != nil {
		t.Fatal(err)
	}
	runs := w.history(t)
	if len(runs) != 1 || runs[0].Result != store.ResultPartial || runs[0].Seq != rep.Seq {
		t.Fatalf("runs = %+v, want one partial run of seq %d", runs, rep.Seq)
	}
	var failed []string
	for _, sr := range runs[0].Sources {
		if sr.Error != "" {
			failed = append(failed, sr.Name)
			if sr.Name == "kev" && sr.Duration != time.Second {
				t.Errorf("kev duration %v, want 1s from the clock", sr.Duration)
			}
		}
	}
	if !slices.Equal(failed, []string{"kev"}) {
		t.Fatalf("sources with an error = %v, want only kev", failed)
	}
}

func TestRunRecordsARefusedPublish(t *testing.T) {
	w := newWorld(t)
	w.setNPMCount(150)
	w.run(t, Options{})
	w.setNPMCount(20)
	_, err := run(context.Background(), w.cfg, Options{Full: true}, testHooks())
	if !errors.Is(err, publish.ErrShardDrop) {
		t.Fatalf("err = %v, want ErrShardDrop", err)
	}
	runs := w.history(t)
	if len(runs) != 2 || runs[0].Result != store.ResultRefused || runs[1].Result != store.ResultPublished {
		t.Fatalf("runs = %+v, want a refused run after a published one", runs)
	}
	if runs[0].Error == "" || runs[0].Compact != 0 {
		t.Errorf("refused run = %+v, want its error and no compaction", runs[0])
	}
}

func TestRunRecordsAStoppedRun(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("run deadline passed"))
	_, err := run(ctx, w.cfg, Options{}, testHooks())
	if err == nil {
		t.Fatal("err = nil, want a stopped run")
	}
	runs := w.history(t)
	if len(runs) != 1 || runs[0].Result != store.ResultStopped || runs[0].Error == "" {
		t.Fatalf("runs = %+v, want one stopped run with its error", runs)
	}
	if len(runs[0].Sources) == 0 {
		t.Error("the source that was running when the run stopped is not in the history")
	}
}

func TestRunRecordsAFailedRun(t *testing.T) {
	w := newWorld(t)
	w.run(t, Options{})
	w.run(t, Options{})
	// Delete the store but keep the feed: the run refuses before any source.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(w.cfg.DBPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if _, err := run(context.Background(), w.cfg, Options{}, testHooks()); !errors.Is(err, publish.ErrSeqBehindFeed) {
		t.Fatalf("err = %v, want ErrSeqBehindFeed", err)
	}
	runs := w.history(t)
	if len(runs) != 1 || runs[0].Result != store.ResultFailed || runs[0].Seq != 1 || len(runs[0].Sources) != 0 {
		t.Fatalf("runs = %+v, want one failed run that tried seq 1 and ran no source", runs)
	}
}

// A store that cannot take the record does not change the outcome of the run.
func TestRunHistoryFailureOnlyWarns(t *testing.T) {
	w := newWorld(t)
	h := testHooks()
	var warnings []slog.Level
	h.log = slog.New(&levelRecorder{levels: &warnings})
	h.sources = func(config.Config) []source.Source { return []source.Source{brokenStore{}, signals.New()} }
	_, err := run(context.Background(), w.cfg, Options{}, h)
	if !errors.Is(err, errBrokenDisk) {
		t.Fatalf("err = %v, want the store error of the source, not a history error", err)
	}
	if !slices.Contains(warnings, slog.LevelWarn) {
		t.Errorf("log levels %v: want a warning for the failed record", warnings)
	}
}

// levelRecorder is a log handler that keeps the level of each record.
type levelRecorder struct{ levels *[]slog.Level }

func (levelRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (r levelRecorder) Handle(_ context.Context, rec slog.Record) error {
	*r.levels = append(*r.levels, rec.Level)
	return nil
}
func (r levelRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r levelRecorder) WithGroup(string) slog.Handler      { return r }

// A panic in the publish or compaction step goes on up, and the run is still
// in the history as failed.
func TestRunRecordsAPanicAsAFailedRunAndPanicsAgain(t *testing.T) {
	w := newWorld(t)
	h := testHooks()
	boom := errors.New("compaction bug")
	h.compact = func(*store.Store, bool) (string, error) { panic(boom) }
	func() {
		defer func() {
			if v := recover(); v != boom {
				t.Fatalf("recovered %v, want the original panic value", v)
			}
		}()
		run(context.Background(), w.cfg, Options{}, h)
		t.Fatal("run returned, want a panic")
	}()
	runs := w.history(t)
	if len(runs) != 1 || runs[0].Result != store.ResultFailed || runs[0].Error == "" {
		t.Fatalf("runs = %+v, want one failed run with the panic as its error", runs)
	}
}

func TestRunRecordsRateLimitFieldsOfASource(t *testing.T) {
	w := newWorld(t)
	h := testHooks()
	h.sources = func(config.Config) []source.Source { return []source.Source{limited{}, signals.New()} }
	rep, err := run(context.Background(), w.cfg, Options{}, h)
	if err != nil {
		t.Fatal(err)
	}
	got := rep.Sources["limited"]
	if !got.RateLimitStop || got.Skipped != 7 {
		t.Fatalf("source row = %+v, want RateLimitStop and 7 skipped", got)
	}
	if rows := w.history(t)[0].Sources; !rows[0].RateLimitStop || rows[0].Skipped != 7 {
		t.Fatalf("history rows = %+v", rows)
	}
}

// limited stops early for a rate limit, as the nvd source does.
type limited struct{}

func (limited) Name() string { return "limited" }

func (limited) Sync(context.Context, *source.Env) (source.Stats, error) {
	return source.Stats{Warnings: 1, RateLimitStop: true, Skipped: 7}, nil
}

func TestFeedFieldsRetireTheSignalsShardOnlyWithoutLegacySignals(t *testing.T) {
	rows := []struct {
		name   string
		legacy bool
		want   []string
	}{
		{"legacy_signals true retires nothing", true, nil},
		{"legacy_signals false retires the signals shard", false, []string{feed.ShardSignals}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			cfg := config.Config{ManifestValidFor: time.Hour, LegacySignals: r.legacy}
			if got := retiredShards(cfg); !slices.Equal(got, r.want) {
				t.Errorf("retiredShards = %v, want %v", got, r.want)
			}
			f, err := feedFields(cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.Retired, r.want) {
				t.Errorf("Fields.Retired = %v, want %v", f.Retired, r.want)
			}
			// Every publish carries the filter set of this build, whatever
			// the config says (ruling R521).
			if f.Filters != feed.FilterSet {
				t.Errorf("Fields.Filters = %q, want %q", f.Filters, feed.FilterSet)
			}
		})
	}
}
