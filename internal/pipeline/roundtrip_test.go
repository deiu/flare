package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/macapps"
	"github.com/deiu/flare/internal/inventory/ports"
	"github.com/deiu/flare/internal/match"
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
