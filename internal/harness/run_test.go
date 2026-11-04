package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// fakeFetch stands for git and docker: a run in a test never clones a repo
// or pulls an image.
type fakeFetch struct {
	failClone map[string]bool
	pulled    []string
	// present holds the images on the Mac before the run; presentErr makes
	// the check fail for one image. removed lists the images removed.
	present    map[string]bool
	presentErr map[string]bool
	removed    []string
}

func (f *fakeFetch) Clone(_ context.Context, url, _ string, dir string) error {
	if f.failClone[url] {
		return errors.New("clone failed")
	}
	return os.MkdirAll(dir, 0o755)
}

func (f *fakeFetch) Pull(_ context.Context, ref string) error {
	f.pulled = append(f.pulled, ref)
	return nil
}

func (f *fakeFetch) LocalImages(context.Context) ([]string, error) { return nil, nil }

func (f *fakeFetch) ImagePresent(_ context.Context, ref string) (bool, error) {
	if f.presentErr[ref] {
		return false, errors.New("docker image inspect failed")
	}
	return f.present[ref], nil
}

func (f *fakeFetch) RemoveImage(_ context.Context, ref string) error {
	f.removed = append(f.removed, ref)
	return nil
}

// fakeTool reports one fixed finding for every repo target.
type fakeTool struct {
	name      string
	available bool
	found     []ToolFinding
}

func (t fakeTool) Name() string    { return t.name }
func (t fakeTool) Available() bool { return t.available }
func (t fakeTool) Run(_ context.Context, tg Target) ([]ToolFinding, error) {
	if tg.Kind != TargetRepo {
		return nil, nil
	}
	return t.found, nil
}

func codeFinding(repo, name, version, vulnID string) finding.Finding {
	c := inventory.Component{
		Ecosystem: "npm", Name: name, Version: version,
		Location: inventory.Location{Path: filepath.Join(repo, "package-lock.json"), Repo: repo},
		Dep:      &inventory.DepInfo{LockFile: "package-lock.json"},
	}
	return finding.Finding{
		Key: finding.Key(c, finding.KindVuln, vulnID), Component: c, Kind: finding.KindVuln,
		VulnID: vulnID, RecordID: vulnID, Tier: finding.List, Confidence: "certain",
	}
}

// TestRunLayerTwoUsesItsOwnEngineFolder checks that a layer 2 run scans only
// what it fetched, in its own engine folder, without using up a
// notification, and that a finding outside the targets (a repo or image of
// the owner that the engine also saw) takes no part in the comparison.
func TestRunLayerTwoUsesItsOwnEngineFolder(t *testing.T) {
	dir := t.TempDir()
	targets := filepath.Join(dir, "targets.yaml")
	reviews := filepath.Join(dir, "reviews.json")
	writeFile(t, targets, `repos:
  - name: goat
    url: https://example.com/goat.git
    commit: c5cb68a7084e4ae7dcc60e6a98768720a81841e8
    ecosystem: npm
  - name: broken
    url: https://example.com/broken.git
    commit: a1d8f89fac2e57093189853c6527c2b01fc1d9c1
    ecosystem: PyPI
images:
  - ref: debian:11.0
    digest: sha256:b6a47ddbc1de53e0024d19908f5ef7b3d870686f1234fdb2d19770e097db1575
`)
	writeFile(t, reviews, "[]\n")
	cache := filepath.Join(dir, "cache")
	goat := filepath.Join(cache, "goat")

	inTarget := codeFinding(goat, "lodash", "4.17.4", "CVE-2021-23337")
	agreed := codeFinding(goat, "minimist", "0.0.8", "CVE-2021-44906")
	private := codeFinding(filepath.Join(dir, "private-repo"), "secret-lib", "1.0.0", "CVE-2020-9")
	var got engine.Options
	calls := 0
	fetch := &fakeFetch{failClone: map[string]bool{"https://example.com/broken.git": true}}
	o := RunOptions{
		Engine:      engine.Options{Home: dir, FeedURL: "feed", PubKeyPath: "key"},
		DataDir:     filepath.Join(dir, "engine"),
		CacheDir:    cache,
		RunsDir:     filepath.Join(dir, "runs"),
		TargetsPath: targets,
		ReviewsPath: reviews,
		Fetch:       fetch,
		Tools: []Tool{
			fakeTool{name: "npm-audit", available: true, found: []ToolFinding{{
				Tool: "npm-audit", Ecosystem: "npm", Package: "minimist", Version: "0.0.8",
				Location: filepath.Join(goat, "package-lock.json"), IDs: []string{"CVE-2021-44906"},
			}}},
			fakeTool{name: "govulncheck", available: false},
		},
		RunEngine: func(_ context.Context, eo engine.Options) (finding.Output, engine.Stats, error) {
			got = eo
			calls++
			out := finding.NewOutput()
			out.Findings = []finding.Finding{inTarget, agreed, private}
			return out, engine.Stats{}, nil
		},
		Now: func() time.Time { return reportDate },
	}

	r, err := RunLayer(context.Background(), 2, o)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || got.DataDir != o.DataDir || !got.NoNotifyState {
		t.Errorf("engine ran %d times with data %q, NoNotifyState %v", calls, got.DataDir, got.NoNotifyState)
	}
	if !slices.Equal(got.Folders, []string{goat}) || !slices.Equal(got.Areas, []string{engine.AreaCode, engine.AreaDocker}) {
		t.Errorf("engine folders %v, areas %v", got.Folders, got.Areas)
	}
	if !slices.Equal(fetch.pulled, []string{"debian:11.0@sha256:b6a47ddbc1de53e0024d19908f5ef7b3d870686f1234fdb2d19770e097db1575"}) {
		t.Errorf("pulled %v", fetch.pulled)
	}
	// The failed clone and the missing tool are both said.
	if len(r.Skipped) != 2 {
		t.Errorf("Skipped = %v, want the broken clone and govulncheck", r.Skipped)
	}
	if len(r.Unreviewed) != 1 || r.Unreviewed[0].Key != inTarget.Key || r.Pass {
		t.Errorf("Unreviewed = %+v, pass %v; want only the target's unmatched finding, and a fail", r.Unreviewed, r.Pass)
	}

	runs, err := os.ReadDir(o.RunsDir)
	if err != nil || len(runs) != 1 {
		t.Fatalf("run folders %v, err %v", runs, err)
	}
	body, err := os.ReadFile(filepath.Join(o.RunsDir, runs[0].Name(), "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored Report
	if err := json.Unmarshal(body, &stored); err != nil || stored.Layer != 2 || len(stored.Unreviewed) != 1 {
		t.Errorf("report.json = %s, err %v", body, err)
	}
	md, err := LastReport(o.RunsDir)
	if err != nil || len(md) == 0 {
		t.Errorf("LastReport = %d bytes, err %v", len(md), err)
	}
}

// imageTool records, for each image target it runs on, whether the harness
// had already removed an image: the tools must scan the images first.
type imageTool struct {
	fetch   *fakeFetch
	early   *bool
	scanned *[]string
}

func (t imageTool) Name() string    { return "scout" }
func (t imageTool) Available() bool { return true }
func (t imageTool) Run(_ context.Context, tg Target) ([]ToolFinding, error) {
	if tg.Kind == TargetImage {
		*t.scanned = append(*t.scanned, tg.ImageRef)
		*t.early = *t.early || len(t.fetch.removed) > 0
	}
	return nil, nil
}

// TestRunLayerTwoRemovesOnlyTheImagesItPulled checks that a layer 2 run
// leaves no test image behind (the owner's next scan with Docker running
// would alarm on it), removes them only after the tools scanned them, says
// which it removed, and never removes an image that was there before the
// run or whose presence it could not check. The images go also when the
// engine fails.
func TestRunLayerTwoRemovesOnlyTheImagesItPulled(t *testing.T) {
	const (
		had   = "debian:11.0@sha256:b6a47ddbc1de53e0024d19908f5ef7b3d870686f1234fdb2d19770e097db1575"
		fresh = "alpine:3.13@sha256:a75afd8b57e7f34e4dad8d65e2c7ea2b0e8d0b2f6e5e1e6f8f6e4f7d4c3b2a19"
		blind = "node:16@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	)
	for _, engineFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("engine fails %v", engineFails), func(t *testing.T) {
			dir := t.TempDir()
			targets := filepath.Join(dir, "targets.yaml")
			reviews := filepath.Join(dir, "reviews.json")
			var body strings.Builder
			body.WriteString("images:\n")
			for _, ref := range []string{had, fresh, blind} {
				name, digest, _ := strings.Cut(ref, "@")
				fmt.Fprintf(&body, "  - ref: %s\n    digest: %s\n", name, digest)
			}
			writeFile(t, targets, body.String())
			writeFile(t, reviews, "[]\n")
			fetch := &fakeFetch{present: map[string]bool{had: true}, presentErr: map[string]bool{blind: true}}
			var early bool
			var scanned []string
			o := RunOptions{
				DataDir: filepath.Join(dir, "engine"), CacheDir: filepath.Join(dir, "cache"), RunsDir: filepath.Join(dir, "runs"),
				TargetsPath: targets, ReviewsPath: reviews, Fetch: fetch,
				Tools: []Tool{imageTool{fetch: fetch, early: &early, scanned: &scanned}},
				RunEngine: func(context.Context, engine.Options) (finding.Output, engine.Stats, error) {
					if engineFails {
						return finding.Output{}, engine.Stats{}, errors.New("engine broke")
					}
					return finding.NewOutput(), engine.Stats{}, nil
				},
				Now: func() time.Time { return reportDate },
			}
			r, err := RunLayer(context.Background(), 2, o)
			if engineFails != (err != nil) {
				t.Fatalf("RunLayer error = %v, want an error: %v", err, engineFails)
			}
			if !slices.Equal(fetch.removed, []string{fresh}) {
				t.Errorf("removed %v, want only the image the run pulled, %s", fetch.removed, fresh)
			}
			if engineFails {
				return
			}
			if early || len(scanned) != 3 {
				t.Errorf("tools scanned %v, an image removed before a tool ran: %v", scanned, early)
			}
			if !slices.Equal(r.Removed, []string{fresh}) {
				t.Errorf("report Removed = %v, want %s", r.Removed, fresh)
			}
		})
	}
}

// TestCommittedLayer2FilesAreValid checks the layer 2 files in Git: the
// targets load with every pin, cover the minimum of engine design 4.1, and
// the review file reads.
func TestCommittedLayer2FilesAreValid(t *testing.T) {
	root := filepath.Join("..", "..", "harness", "layer2")
	tg, err := LoadTargets(filepath.Join(root, "targets.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ecos := map[string]bool{}
	for _, r := range tg.Repos {
		ecos[r.Ecosystem] = true
	}
	images := map[string]bool{}
	for _, i := range tg.Images {
		name, _, _ := strings.Cut(i.Ref, ":")
		images[name] = true
	}
	if !ecos["npm"] || !ecos["PyPI"] || !ecos["Go"] || !images["debian"] || !images["alpine"] {
		t.Errorf("targets cover ecosystems %v and images %v; want npm, PyPI, Go, debian and alpine", ecos, images)
	}
	if _, err := readReviewFile(filepath.Join(root, "reviews.json"), "/cache"); err != nil {
		t.Error(err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeFileIn is writeFile for a path whose folders may not exist yet.
func writeFileIn(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, body)
}

func TestHarnessKeepsTheTenNewestRuns(t *testing.T) {
	dir := t.TempDir()
	targets := filepath.Join(dir, "targets.yaml")
	reviews := filepath.Join(dir, "reviews.json")
	writeFile(t, targets, "repos: []\nimages: []\n")
	writeFile(t, reviews, "[]\n")
	runs := filepath.Join(dir, "runs")
	// Twelve old runs, the oldest first; the new run makes the 13th.
	var old []string
	for day := 1; day <= 12; day++ {
		name := fmt.Sprintf("202601%02dT120000Z", day)
		old = append(old, name)
		writeFileIn(t, filepath.Join(runs, name, "report.json"), "{}\n")
	}
	// What is not a run folder stays: a folder with another name, a file
	// with a run name, and a link with a run name that points outside.
	writeFileIn(t, filepath.Join(runs, "notes", "keep.txt"), "x\n")
	writeFileIn(t, filepath.Join(runs, "20250101T000000Z.txt"), "x\n")
	outside := filepath.Join(dir, "outside")
	writeFileIn(t, filepath.Join(outside, "keep.txt"), "x\n")
	if err := os.Symlink(outside, filepath.Join(runs, "20240101T000000Z")); err != nil {
		t.Fatal(err)
	}
	o := RunOptions{
		Engine:      engine.Options{Home: dir, FeedURL: "feed", PubKeyPath: "key"},
		DataDir:     filepath.Join(dir, "engine"),
		CacheDir:    filepath.Join(dir, "cache"),
		RunsDir:     runs,
		TargetsPath: targets,
		ReviewsPath: reviews,
		Fetch:       &fakeFetch{},
		RunEngine: func(context.Context, engine.Options) (finding.Output, engine.Stats, error) {
			return finding.NewOutput(), engine.Stats{}, nil
		},
		Now: func() time.Time { return time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC) },
	}
	if _, err := RunLayer(context.Background(), 2, o); err != nil {
		t.Fatal(err)
	}
	for i, name := range old {
		_, err := os.Stat(filepath.Join(runs, name))
		kept := err == nil
		// The 9 newest old runs stay beside the new one.
		if want := i >= 3; kept != want {
			t.Errorf("run %s kept = %v, want %v", name, kept, want)
		}
	}
	if _, err := os.Stat(filepath.Join(runs, "20260201T120000Z", "report.json")); err != nil {
		t.Errorf("the new run is gone: %v", err)
	}
	for _, p := range []string{
		filepath.Join(runs, "notes", "keep.txt"),
		filepath.Join(runs, "20250101T000000Z.txt"),
		filepath.Join(runs, "20240101T000000Z"),
		filepath.Join(outside, "keep.txt"),
	} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
}
