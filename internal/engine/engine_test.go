package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
)

var testNow = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

// writeLodash writes an npm project with a runtime lodash 4.17.20, which the
// frozen feed has a record for.
func writeLodash(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"package.json": `{"name":"app","dependencies":{"lodash":"4.17.20"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"lodash":"4.17.20"}},
			"node_modules/lodash":{"version":"4.17.20","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.20.tgz","integrity":"sha512-a"}}}`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// resolved returns dir with its symbolic links resolved, as the scanners
// store paths (the macOS temp folder is under a link).
func resolved(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// builtFeed builds the frozen feed from the seq folders and returns its folder.
func builtFeed(t *testing.T, seqDirs ...string) string {
	t.Helper()
	dir := t.TempDir()
	testfeed.Build(t, dir, seqDirs...)
	return dir
}

func codeOptions(t *testing.T, feedDir string, folders ...string) Options {
	t.Helper()
	return Options{
		DataDir:       t.TempDir(),
		FeedURL:       feedDir,
		PubKeyPath:    testfeed.PubKeyPath(),
		Folders:       folders,
		Areas:         []string{AreaCode},
		Workers:       1,
		Home:          t.TempDir(),
		Root:          t.TempDir(),
		Now:           func() time.Time { return testNow },
		NoNotifyState: true,
	}
}

func keysOf(fs []finding.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Key)
	}
	return out
}

func TestRunRefusesOptionsItCannotUse(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Options)
	}{
		{"an empty home folder", func(o *Options) { o.Home = "" }},
		{"an empty data folder", func(o *Options) { o.DataDir = "" }},
		{"an unknown area", func(o *Options) { o.Areas = []string{"phone"} }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, t.TempDir())
			tc.change(&o)
			if _, err := Run(context.Background(), o); !errors.Is(err, ErrBadOptions) {
				t.Errorf("Run error = %v, want ErrBadOptions", err)
			}
		})
	}
}

func TestRunStopsWhenAnotherEngineHoldsTheLock(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := Run(context.Background(), o); !errors.Is(err, lock.ErrLocked) {
		t.Errorf("Run error = %v, want lock.ErrLocked", err)
	}
}

func TestRunRefusesAFeedThatFailsVerification(t *testing.T) {
	repo := t.TempDir()
	writeLodash(t, repo)
	seq1 := builtFeed(t, "seq1")

	other := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), other); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		setup func(t *testing.T, o *Options)
		cause error
	}{
		{"a manifest signed by another key", func(t *testing.T, o *Options) { o.PubKeyPath = other }, feedsync.ErrBadSignature},
		{"a feed older than the stored one", func(t *testing.T, o *Options) {
			newer := *o
			newer.FeedURL = builtFeed(t, "seq1", "seq2")
			if _, err := Run(context.Background(), newer); err != nil {
				t.Fatalf("scan with the newer feed: %v", err)
			}
		}, feedsync.ErrSeqBackward},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, seq1, repo)
			tc.setup(t, &o)
			out, err := Run(context.Background(), o)
			if !errors.Is(err, ErrFeedRefused) || !errors.Is(err, tc.cause) {
				t.Fatalf("Run error = %v, want ErrFeedRefused wrapping %v", err, tc.cause)
			}
			if len(out.Findings) != 0 {
				t.Errorf("a refused feed gave findings %v", keysOf(out.Findings))
			}
		})
	}
}

func TestRunGoesOnWhenAnAreaOrAnInputFails(t *testing.T) {
	good := t.TempDir()
	writeLodash(t, good)
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "package-lock.json"), []byte(`{"lockfileVersion":3,"packages":{`), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		folders  []string
		findings int
	}{
		{"a folder that is gone fails the code area", []string{filepath.Join(t.TempDir(), "gone")}, 0},
		{"a lock file that cannot be parsed leaves the others", []string{broken, good}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Run(context.Background(), codeOptions(t, builtFeed(t, "seq1"), tc.folders...))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(out.Errors) != 1 {
				t.Errorf("Errors = %q, want one line", out.Errors)
			}
			if len(out.Findings) != tc.findings {
				t.Errorf("findings = %v, want %d", keysOf(out.Findings), tc.findings)
			}
			if out.FeedSeq != 1 {
				t.Errorf("FeedSeq = %d, want 1: the run must go on to the sync", out.FeedSeq)
			}
		})
	}
}

// TestRunFirstSeen runs three scans. The finding is in the first and the
// third; the middle scan sees it or not, and covers some areas or all.
func TestRunFirstSeen(t *testing.T) {
	t1, t2, t3 := testNow, testNow.Add(time.Hour), testNow.Add(2*time.Hour)
	tests := []struct {
		name       string
		middleSees bool
		middleAll  bool
		want       time.Time
	}{
		{"a finding seen again keeps its first time", true, false, t1},
		{"a scan of some areas keeps a finding it did not see", false, false, t1},
		{"after a complete scan without it, a finding that comes back is new", false, true, t3},
	}
	feedDir := builtFeed(t, "seq1")
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := resolved(t, t.TempDir())
			writeLodash(t, repo)
			o := codeOptions(t, feedDir, repo)
			scan := func(at time.Time, areas []string) finding.Output {
				t.Helper()
				o.Now = func() time.Time { return at }
				o.Areas = areas
				out, err := Run(context.Background(), o)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}

			scan(t1, []string{AreaCode})
			if !tc.middleSees {
				if err := os.Remove(filepath.Join(repo, "package-lock.json")); err != nil {
					t.Fatal(err)
				}
			}
			middle := []string{AreaCode}
			if tc.middleAll {
				middle = nil // all areas
			}
			scan(t2, middle)
			writeLodash(t, repo)
			out := scan(t3, []string{AreaCode})

			if len(out.Findings) != 1 {
				t.Fatalf("findings = %v, want the lodash finding", keysOf(out.Findings))
			}
			if got := out.Findings[0].FirstSeen; !got.Equal(tc.want) {
				t.Errorf("FirstSeen = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRunShardWithNoDataGoesToNotChecked checks the two ways a needed shard
// can have no data: the feed does not list it, or its file cannot be read.
// The components of its ecosystem are not checked, never silently clean.
func TestRunShardWithNoDataGoesToNotChecked(t *testing.T) {
	tests := []struct {
		name      string
		feed      func(t *testing.T) string
		wantStale bool
	}{
		{"a shard that the feed does not list", func(t *testing.T) string {
			// The seq folder has every seq1 shard but npm.
			src := filepath.Join(testfeed.Root(), "seq1")
			dir := t.TempDir()
			entries, err := os.ReadDir(src)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.Name() == "npm.jsonl" {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(src, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, e.Name()), raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return builtFeed(t, dir)
		}, false},
		{"a shard whose file is gone", func(t *testing.T) string {
			dir := t.TempDir()
			m := testfeed.Build(t, dir, "seq1")
			if err := os.Remove(filepath.Join(dir, m.Shards["npm"].Snapshot.Path)); err != nil {
				t.Fatal(err)
			}
			return dir
		}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			writeLodash(t, repo)
			out, err := Run(context.Background(), codeOptions(t, tc.feed(t), repo))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(out.Findings) != 0 {
				t.Errorf("findings = %v, want none", keysOf(out.Findings))
			}
			if _, ok := out.Stale["npm"]; ok != tc.wantStale {
				t.Errorf("Stale = %v, want npm stale: %v", out.Stale, tc.wantStale)
			}
			found := false
			for _, nc := range out.NotChecked {
				if nc.Name == "lodash" && nc.Reason == inventory.ReasonEcosystemNotInFeed {
					found = true
				}
			}
			if !found {
				t.Errorf("NotChecked = %+v, want lodash with %s", out.NotChecked, inventory.ReasonEcosystemNotInFeed)
			}
		})
	}
}
