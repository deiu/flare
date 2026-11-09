//go:build darwin

// This test drives the engine, whose port scan builds only on macOS (it calls
// unix.SysctlRaw), so the test cannot be compiled on the Linux runner of the
// feed workflow.

package pipeline

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedtrust"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/store"
)

// The engine's own test fakes are not exported, so the round trip has its
// own. With them no test reads the process table, the open ports, the Docker
// or the Go installs of the Mac it runs on.
type noProcesses struct{}

func (noProcesses) Running() ([]macapps.Process, error) { return nil, nil }

type noListeners struct{}

func (noListeners) Listening(context.Context) ([]ports.Listener, error) { return nil, nil }

func dockerNotRunning(context.Context, string) (docker.API, error) {
	return nil, docker.ErrNotRunning
}

// runAt runs the pipeline world once with the publish clock fixed at at, so
// the feed does not depend on the time the test runs. A source error fails
// the test, because the engine half would then miss records for a reason
// that has nothing to do with the feed format.
func (w *world) runAt(t *testing.T, at time.Time) Report {
	t.Helper()
	h := testHooks()
	h.now = func() time.Time { return at }
	rep, err := run(context.Background(), w.cfg, Options{}, h)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(rep.Errors) != 0 {
		t.Fatalf("source errors: %v", rep.Errors)
	}
	return rep
}

// writeTree writes files under root, with paths relative to root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// findingFor returns the finding of vulnID whose component passes is.
func findingFor(fs []finding.Finding, vulnID string, is func(inventory.Component) bool) (finding.Finding, bool) {
	for _, f := range fs {
		if f.VulnID == vulnID && is(f.Component) {
			return f, true
		}
	}
	return finding.Finding{}, false
}

func findingKeys(fs []finding.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Key)
	}
	return out
}

func isPkg1(c inventory.Component) bool {
	return c.Ecosystem == "npm" && c.Name == "pkg-GHSA-test-1"
}

func isChrome(c inventory.Component) bool {
	return c.App != nil && c.App.BundleID == "com.google.Chrome"
}

// TestThePipelineFeedIsReadByTheEngine checks the contract between the two
// programs. The engine tests read a frozen feed and the pipeline tests read
// the files back with the feed package, so only this test sees the two drift
// apart: the engine must accept the feed that the pipeline signs, find its
// records, and follow its next delta.
func TestThePipelineFeedIsReadByTheEngine(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	w := newWorld(t)
	// The repeated details of the records compress well, so five records give
	// an npm snapshot that is smaller than two one-record deltas, and the
	// second publish then writes a new snapshot. A hundred records keep the
	// snapshot at the first seq, so the change reaches the engine only
	// through the delta.
	w.setNPMCount(100)
	first := w.runAt(t, day.Add(10*time.Hour))

	code := t.TempDir()
	writeTree(t, code, map[string]string{
		"package.json": `{"name":"app","dependencies":{"pkg-GHSA-test-1":"0.9.0"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"pkg-GHSA-test-1":"0.9.0"}},
			"node_modules/pkg-GHSA-test-1":{"version":"0.9.0"}}}`,
	})
	root := t.TempDir()
	// The CVE List fixture that newWorld serves fixes CVE-2024-7971 in
	// Chrome 128.0.6613.84, so this Chrome is affected.
	writeTree(t, root, map[string]string{
		"Applications/Google Chrome.app/Contents/Info.plist": `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
			`<key>CFBundleIdentifier</key><string>com.google.Chrome</string>` +
			`<key>CFBundleShortVersionString</key><string>127.0.6533.100</string></dict></plist>`,
	})

	o := engine.Options{
		DataDir: t.TempDir(),
		FeedURL: w.cfg.OutDir,
		// keygen writes the public key beside the signing key with this
		// name, and newWorld makes its key with the same function, so this
		// is the file the owner gives the engine.
		PubKeyPath:    w.cfg.SigningKey + ".pub",
		Folders:       []string{code},
		Areas:         []string{engine.AreaCode, engine.AreaMac},
		Workers:       1,
		Home:          t.TempDir(),
		Root:          root,
		Now:           func() time.Time { return day.Add(10*time.Hour + 30*time.Minute) },
		NoNotifyState: true,
		Procs:         noProcesses{},
		Ports:         noListeners{},
		Docker:        dockerNotRunning,
		LocalGos:      func() []engine.LocalGo { return nil },
	}
	out, _, err := engine.Run(ctx, o)
	if err != nil {
		t.Fatalf("first scan: %v", err)
	}
	// A shard that the engine cannot read is not an error of Run: it comes
	// back as stale, and its records give no findings.
	if out.FeedSeq != first.Seq || len(out.Stale) != 0 || len(out.Missing) != 0 || len(out.Errors) != 0 {
		t.Fatalf("first scan: feed seq %d (want %d), stale %v, missing %v, errors %q",
			out.FeedSeq, first.Seq, out.Stale, out.Missing, out.Errors)
	}
	pkg, ok := findingFor(out.Findings, "GHSA-test-1", isPkg1)
	if !ok {
		t.Fatalf("first scan: no GHSA-test-1 finding on pkg-GHSA-test-1 in %v", findingKeys(out.Findings))
	}
	if pkg.Confidence != match.Certain || pkg.Fix.Version != "1.0.0" {
		t.Errorf("GHSA-test-1: confidence %s, fix %q; want certain and 1.0.0", pkg.Confidence, pkg.Fix.Version)
	}
	// The Chrome rule may make the match not sure, so any confidence will do.
	if _, ok := findingFor(out.Findings, "CVE-2024-7971", isChrome); !ok {
		t.Errorf("first scan: no CVE-2024-7971 finding on Chrome in %v", findingKeys(out.Findings))
	}

	// The record now gives 0.9.0 as the fix, so the installed 0.9.0 is fixed.
	// Its time is after every record of the first run, or the incremental
	// OSV sync would not take it.
	w.setNPM("GHSA-test-1", t0.Add(24*time.Hour), "0.9.0")
	second := w.runAt(t, day.Add(11*time.Hour))
	// The new record must reach the engine only through the delta. A new
	// snapshot would let this test pass with a broken delta path.
	npm := w.manifest(t).Shards["npm"]
	if npm.Snapshot.Seq != first.Seq || len(npm.Deltas) != 1 || npm.Deltas[0].To != second.Seq {
		t.Fatalf("npm shard: snapshot at seq %d, deltas %+v; want the snapshot at %d and one delta to %d",
			npm.Snapshot.Seq, npm.Deltas, first.Seq, second.Seq)
	}

	o.Now = func() time.Time { return day.Add(11*time.Hour + 30*time.Minute) }
	out, _, err = engine.Run(ctx, o)
	if err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if out.FeedSeq != second.Seq || len(out.Stale) != 0 || len(out.Errors) != 0 {
		t.Errorf("second scan: feed seq %d (want %d), stale %v, errors %q", out.FeedSeq, second.Seq, out.Stale, out.Errors)
	}
	if f, ok := findingFor(out.Findings, "GHSA-test-1", isPkg1); ok {
		t.Errorf("second scan: the fixed GHSA-test-1 is still a finding: %s", f.Key)
	}
	if _, ok := findingFor(out.Findings, "CVE-2024-7971", isChrome); !ok {
		t.Errorf("second scan: the Chrome finding is gone from %v", findingKeys(out.Findings))
	}
}

// nextKeyFile writes the public key of a new key pair and returns its path
// and its base64 text.
func nextKeyFile(t *testing.T) (path, text string) {
	t.Helper()
	dir := t.TempDir()
	path = filepath.Join(dir, "next.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(dir, "next.key"), path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, strings.TrimSpace(string(b))
}

func TestRunSignsTheFeedFields(t *testing.T) {
	w := newWorld(t)
	w.cfg.NextKey, _ = nextKeyFile(t)
	w.cfg.MovedTo = "https://feed.example.test/flare/"
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	w.runAt(t, at)
	m := w.manifest(t)
	b, err := os.ReadFile(w.cfg.NextKey)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Expires.Equal(at.Add(48*time.Hour)) || m.NextKey != strings.TrimSpace(string(b)) || m.MovedTo != w.cfg.MovedTo {
		t.Errorf("manifest fields = %v, %q, %q", m.Expires, m.NextKey, m.MovedTo)
	}
}

func TestRunRefusesABadNextKeyBeforeAnyDownload(t *testing.T) {
	cases := map[string]func(w *world) string{
		"a missing file":                     func(w *world) string { return filepath.Join(t.TempDir(), "none.pub") },
		"the signing key":                    func(w *world) string { return w.cfg.SigningKey + ".pub" },
		"the private key of the signing key": func(w *world) string { return w.cfg.SigningKey },
		// Mode 0644 hides the permission check, so the seed check is the
		// only guard of this row.
		"a readable copy of the signing seed": func(w *world) string {
			b, err := os.ReadFile(w.cfg.SigningKey)
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(t.TempDir(), "copy.pub")
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		},
		"the private file of the next key": func(w *world) string {
			dir := t.TempDir()
			priv := filepath.Join(dir, "next.key")
			if err := feed.GenerateKeyFiles(priv, priv+".pub"); err != nil {
				t.Fatal(err)
			}
			return priv
		},
		// No .pub file sits beside it, so only the permission check can
		// refuse this row.
		"a file that only its owner can read": func(w *world) string {
			dir := t.TempDir()
			priv := filepath.Join(dir, "next.key")
			if err := feed.GenerateKeyFiles(priv, filepath.Join(dir, "other.pub")); err != nil {
				t.Fatal(err)
			}
			return priv
		},
		// Mode 0644 hides the permission check, so only the sibling check
		// can refuse this row.
		"a sibling dot pub file": func(w *world) string {
			dir := t.TempDir()
			priv := filepath.Join(dir, "next.key")
			if err := feed.GenerateKeyFiles(priv, priv+".pub"); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(priv, 0o644); err != nil {
				t.Fatal(err)
			}
			return priv
		},
	}
	for name, path := range cases {
		w := newWorld(t)
		w.cfg.NextKey = path(w)
		_, err := run(context.Background(), w.cfg, Options{}, testHooks())
		if !errors.Is(err, config.ErrFeedField) {
			t.Errorf("%s: err = %v, want ErrFeedField", name, err)
		}
		if n := w.hits.Load(); n != 0 {
			t.Errorf("%s: %d requests before the next key check", name, n)
		}
		if _, err := os.Stat(w.cfg.DBPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: store file: %v, want it not created", name, err)
		}
	}
}

// TestTheEngineSyncsAFeedWithAMoveAndANextKey checks that the new signed
// fields do not break a reader: the engine verifies the signature and syncs.
func TestTheEngineSyncsAFeedWithAMoveAndANextKey(t *testing.T) {
	day := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	w := newWorld(t)
	w.cfg.NextKey, _ = nextKeyFile(t)
	w.cfg.MovedTo = "https://feed.example.test/flare/"
	rep := w.runAt(t, day.Add(10*time.Hour))
	out, _, err := engine.Run(context.Background(), engine.Options{
		DataDir:       t.TempDir(),
		FeedURL:       w.cfg.OutDir,
		PubKeyPath:    w.cfg.SigningKey + ".pub",
		Areas:         []string{engine.AreaMac},
		Workers:       1,
		Home:          t.TempDir(),
		Root:          t.TempDir(),
		Now:           func() time.Time { return day.Add(10*time.Hour + 30*time.Minute) },
		NoNotifyState: true,
		Procs:         noProcesses{},
		Ports:         noListeners{},
		Docker:        dockerNotRunning,
		LocalGos:      func() []engine.LocalGo { return nil },
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if out.FeedSeq != rep.Seq || len(out.Stale) != 0 || len(out.Errors) != 0 {
		t.Errorf("scan: feed seq %d (want %d), stale %v, errors %q", out.FeedSeq, rep.Seq, out.Stale, out.Errors)
	}
}

// TestTheSignalsReachTheEngineThroughTheThreeShards checks the split of the
// signals shard from end to end: one CVE gets a KEV entry, an Apple note, a
// Google note, an EPSS score and a known severity in the pipeline, and the
// engine, which reads only kev, epss and severity, must put all of them on
// the finding. A field that one shard drops, or a join that skips a part,
// shows here and in no unit test of one side.
func TestTheSignalsReachTheEngineThroughTheThreeShards(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	w := newWorld(t)

	// The KEV and EPSS fixtures name kevCVE and no fixture record has that
	// CVE, so an npm record takes it as an alias. The record has no severity
	// of its own, so the finding's level can only come from the severity shard.
	rec := strings.Replace(string(npmRecord("GHSA-test-1", t0, "1.0.0")),
		`"summary"`, `"aliases":["`+kevCVE+`"],"summary"`, 1)
	// The world's server already runs, so the write takes its lock, as
	// setNPM does.
	w.mu.Lock()
	w.npm["GHSA-test-1"] = []byte(rec)
	w.mu.Unlock()

	// The SOFA Safari fixture says Apple saw CVE-2026-112626 exploited. A
	// server of its own says the same of kevCVE, because the source replaces
	// the Apple set on every run, so a fact written into the store would be
	// cleared.
	safari := strings.ReplaceAll(string(fixture(t, "sofa/testdata/safari.json")), "CVE-2026-112626", kevCVE)
	sofa := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(safari))
	}))
	t.Cleanup(sofa.Close)
	w.cfg.Sources.SOFASafari = sofa.URL

	// The world has no Chrome post that names kevCVE and no CVE List record
	// for it, so the Google note and the CNA severity go into the store
	// before the run. Neither source clears them: the Google set only grows,
	// and the CVE List writes the CNA severity only of CVEs it reads. With a
	// CNA level, the NVD source does not look kevCVE up, so the level is the
	// "high" of the store and not the "critical" of the NVD stub.
	st, err := store.Open(w.cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGoogleExploited([]string{kevCVE}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCVESeverities([]store.CVESeverity{{CVE: kevCVE, CNA: feed.Severity{Level: feed.SeverityHigh, Source: "cna"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	rep := w.runAt(t, day.Add(10*time.Hour))
	m := w.manifest(t)
	for _, name := range []string{feed.ShardKEV, feed.ShardEPSS, feed.ShardSeverity, feed.ShardSignals} {
		if _, ok := m.Shards[name]; !ok {
			t.Errorf("the manifest lists no %s shard", name)
		}
	}

	code := t.TempDir()
	writeTree(t, code, map[string]string{
		"package.json": `{"name":"app","dependencies":{"pkg-GHSA-test-1":"0.9.0"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"pkg-GHSA-test-1":"0.9.0"}},
			"node_modules/pkg-GHSA-test-1":{"version":"0.9.0"}}}`,
	})
	out, _, err := engine.Run(ctx, engine.Options{
		DataDir:       t.TempDir(),
		FeedURL:       w.cfg.OutDir,
		PubKeyPath:    w.cfg.SigningKey + ".pub",
		Folders:       []string{code},
		Areas:         []string{engine.AreaCode},
		Workers:       1,
		Home:          t.TempDir(),
		Root:          t.TempDir(),
		Now:           func() time.Time { return day.Add(10*time.Hour + 30*time.Minute) },
		NoNotifyState: true,
		Procs:         noProcesses{},
		Ports:         noListeners{},
		Docker:        dockerNotRunning,
		LocalGos:      func() []engine.LocalGo { return nil },
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if out.FeedSeq != rep.Seq || len(out.Stale) != 0 || len(out.Missing) != 0 || len(out.Errors) != 0 {
		t.Fatalf("scan: feed seq %d (want %d), stale %v, missing %v, errors %q",
			out.FeedSeq, rep.Seq, out.Stale, out.Missing, out.Errors)
	}
	// The finding names the CVE alias as its vulnerability.
	f, ok := findingFor(out.Findings, kevCVE, isPkg1)
	if !ok {
		t.Fatalf("no %s finding in %v", kevCVE, findingKeys(out.Findings))
	}
	if f.KEV == nil || !f.AppleExploited || !f.GoogleExploited {
		t.Errorf("exploitation: kev %v, apple %v, google %v; want all three", f.KEV, f.AppleExploited, f.GoogleExploited)
	}
	// 0.5 and 0.9 are the row that epssFixture adds for kevCVE.
	if f.EPSS != 0.5 || f.Percentile != 0.9 {
		t.Errorf("epss %v, percentile %v; want 0.5 and 0.9", f.EPSS, f.Percentile)
	}
	if f.Severity.Level != feed.SeverityHigh {
		t.Errorf("severity %q, want %q", f.Severity.Level, feed.SeverityHigh)
	}
}

// TestMain keeps every test off the feed URL of the committed trust.json.
func TestMain(m *testing.M) {
	feedtrust.SetURLForTests("")
	os.Exit(m.Run())
}
