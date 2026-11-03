package homebrew

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const (
	mediumFile = "BREW-abcde-CPANSA-Mojolicious-2021-02.json"
	highFile   = "BREW-abi3audit-CVE-2024-35195.json"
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

func put(t *testing.T, repo, name string, body []byte) {
	t.Helper()
	p := filepath.Join(repo, "advisories", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, repo string) {
	t.Helper()
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "c")
}

type harness struct {
	repo string
	env  *source.Env
	src  source.Source
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Config{CacheDir: t.TempDir(), Workers: 2, Sources: config.SourceURLs{HomebrewGit: "file://" + repo}}
	return &harness{repo: repo, src: New(), env: &source.Env{Store: st, Cfg: cfg, Log: slog.New(slog.DiscardHandler), Workers: 2}}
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
	err := h.env.Store.All("homebrew", func(e feed.Entry) error {
		out[e.ID] = *e.Vuln
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHomebrewConvert(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	put(t, h.repo, highFile, fixture(t, highFile))
	commit(t, h.repo)
	stats := h.sync(t, false)
	if stats.Puts != 2 || stats.Warnings != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	recs := h.records(t)

	med := recs["BREW-abcde-CPANSA-Mojolicious-2021-02"]
	if !slices.Equal(med.ConfidenceHints, []string{"homebrew_confidence_medium"}) {
		t.Errorf("medium hints = %v", med.ConfidenceHints)
	}
	if len(med.Affected) != 1 || med.Affected[0].Action.Type != feed.ActionRemoveOrMitigate {
		t.Errorf("medium affected = %+v", med.Affected)
	}
	if med.Affected[0].Ecosystem != "Homebrew" || med.Affected[0].Package != "abcde" {
		t.Errorf("medium package = %+v", med.Affected[0])
	}

	high := recs["BREW-abi3audit-CVE-2024-35195"]
	if len(high.ConfidenceHints) != 0 {
		t.Errorf("high hints = %v", high.ConfidenceHints)
	}
	a := high.Affected[0]
	if a.Action.Type != feed.ActionBrewUpgrade || !slices.Equal(a.Action.FixedVersions, []string{"0.0.11"}) {
		t.Errorf("high action = %+v", a.Action)
	}
}

func TestHomebrewHintsAndFixString(t *testing.T) {
	h := newHarness(t)
	body := `{"id":"BREW-x-1","modified":"2026-10-01T00:00:00Z","summary":"s","database_specific":{"confidence":"low"},
	"affected":[
	 {"package":{"ecosystem":"Homebrew","name":"x"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}],"ecosystem_specific":{"fix":"1.2.3","range_state":"unknown"}},
	 {"package":{"ecosystem":"Homebrew","name":"y"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}],"ecosystem_specific":{"fix":null,"range_state":"unknown"}},
	 {"package":{"ecosystem":"Homebrew","name":"z"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.0"}]}],"ecosystem_specific":{"fix":"9.9","range_state":"affected"}},
	 {"package":{"ecosystem":"Homebrew","name":"b"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}],"ecosystem_specific":{"fix":"bump","range_state":"fixed"}},
	 {"package":{"ecosystem":"Homebrew","name":"p"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}],"ecosystem_specific":{"fix":"patch"}}]}`
	put(t, h.repo, "BREW-x-1.json", []byte(body))
	commit(t, h.repo)
	h.sync(t, false)
	rec := h.records(t)["BREW-x-1"]
	if want := []string{"homebrew_confidence_low", "homebrew_range_unknown"}; !slices.Equal(rec.ConfidenceHints, want) {
		t.Errorf("hints = %v, want %v", rec.ConfidenceHints, want)
	}
	x, y, z := rec.Affected[0].Action, rec.Affected[1].Action, rec.Affected[2].Action
	if x.Type != feed.ActionBrewUpgrade || !slices.Equal(x.FixedVersions, []string{"1.2.3"}) {
		t.Errorf("x = %+v", x)
	}
	if y.Type != feed.ActionRemoveOrMitigate {
		t.Errorf("y = %+v", y)
	}
	if !slices.Equal(z.FixedVersions, []string{"2.0"}) {
		t.Errorf("z = %+v", z)
	}
	for i, name := range []string{"bump", "patch"} {
		if a := rec.Affected[3+i].Action; a.Type != feed.ActionRemoveOrMitigate || len(a.FixedVersions) != 0 {
			t.Errorf("fix %q = %+v", name, a)
		}
	}
}

func TestHomebrewDeletedFile(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	put(t, h.repo, highFile, fixture(t, highFile))
	commit(t, h.repo)
	h.sync(t, false)

	if err := os.Remove(filepath.Join(h.repo, "advisories", mediumFile)); err != nil {
		t.Fatal(err)
	}
	commit(t, h.repo)
	stats := h.sync(t, false)
	if stats.Deletes != 1 {
		t.Errorf("stats = %+v", stats)
	}
	recs := h.records(t)
	if _, ok := recs["BREW-abcde-CPANSA-Mojolicious-2021-02"]; ok || len(recs) != 1 {
		t.Errorf("records = %v", recs)
	}
}

func TestHomebrewBadJSONKeepsStoredCopy(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	commit(t, h.repo)
	h.sync(t, false)

	put(t, h.repo, mediumFile, []byte("{not json"))
	commit(t, h.repo)
	if stats := h.sync(t, false); stats.Warnings != 1 || stats.Deletes != 0 {
		t.Errorf("incremental stats = %+v", stats)
	}
	if len(h.records(t)) != 1 {
		t.Fatal("incremental sync dropped the stored copy")
	}
	if stats := h.sync(t, true); stats.Warnings != 1 || stats.Deletes != 0 {
		t.Errorf("full stats = %+v", stats)
	}
	if len(h.records(t)) != 1 {
		t.Fatal("full sync dropped the stored copy")
	}
}

func TestHomebrewFullSweep(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	put(t, h.repo, highFile, fixture(t, highFile))
	commit(t, h.repo)
	h.sync(t, false)
	// A record the repository does not hold is swept by a full sync.
	rec := feed.Record{ID: "BREW-ghost-1"}
	if _, err := h.env.Store.Put("homebrew", "homebrew", feed.Entry{Op: feed.OpPut, ID: rec.ID, Vuln: &rec}, h.env.Seq); err != nil {
		t.Fatal(err)
	}
	stats := h.sync(t, true)
	if stats.Deletes != 1 || len(h.records(t)) != 2 {
		t.Errorf("stats = %+v, records = %d", stats, len(h.records(t)))
	}
}

func TestHomebrewMovedFileKeepsRecord(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	commit(t, h.repo)
	h.sync(t, false)
	if err := os.MkdirAll(filepath.Join(h.repo, "advisories", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, h.repo, "mv", "advisories/"+mediumFile, "advisories/sub/"+mediumFile)
	commit(t, h.repo)
	h.sync(t, false)
	if _, ok := h.records(t)["BREW-abcde-CPANSA-Mojolicious-2021-02"]; !ok || len(h.records(t)) != 1 {
		t.Fatalf("records = %v", h.records(t))
	}
}

func TestHomebrewInterruptedRunForcesFullSync(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	commit(t, h.repo)
	h.sync(t, false)
	rec := feed.Record{ID: "BREW-ghost-1"}
	if _, err := h.env.Store.Put("homebrew", "homebrew", feed.Entry{Op: feed.OpPut, ID: rec.ID, Vuln: &rec}, h.env.Seq); err != nil {
		t.Fatal(err)
	}
	st, _ := h.env.Store.SourceState("homebrew")
	st.Cursor = "applying"
	if err := h.env.Store.SetSourceState("homebrew", st); err != nil {
		t.Fatal(err)
	}
	stats := h.sync(t, false)
	if stats.Deletes != 1 || len(h.records(t)) != 1 {
		t.Errorf("stats = %+v, records = %d", stats, len(h.records(t)))
	}
	if st, _ := h.env.Store.SourceState("homebrew"); st.Cursor != "synced" {
		t.Errorf("cursor = %q", st.Cursor)
	}
}

func TestHomebrewGitErrorLeavesStore(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, mediumFile, fixture(t, mediumFile))
	commit(t, h.repo)
	h.sync(t, false)
	before, _ := h.env.Store.SourceState("homebrew")

	h.env.Cfg.Sources.HomebrewGit = "file://" + filepath.Join(t.TempDir(), "missing")
	h.env.Full = true
	if _, err := h.src.Sync(context.Background(), h.env); err == nil {
		t.Fatal("want error")
	}
	after, _ := h.env.Store.SourceState("homebrew")
	if before != after || len(h.records(t)) != 1 {
		t.Errorf("state changed: %+v -> %+v", before, after)
	}
}

// TestLiveHomebrewSync syncs the real repository. Run with FLARE_LIVE=1.
func TestLiveHomebrewSync(t *testing.T) {
	if os.Getenv("FLARE_LIVE") != "1" {
		t.Skip("set FLARE_LIVE=1 to run")
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg, err := config.Load(filepath.Join("..", "..", "..", "pipeline.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	seq, err := st.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	stats, err := New().Sync(context.Background(), &source.Env{Store: st, Cfg: cfg, Seq: seq, Workers: 4, Log: slog.Default()})
	if err != nil {
		t.Fatal(err)
	}
	n, hinted := 0, 0
	by := map[string]int{}
	err = st.All("homebrew", func(e feed.Entry) error {
		n++
		if len(e.Vuln.ConfidenceHints) > 0 {
			hinted++
		}
		for _, h := range e.Vuln.ConfidenceHints {
			by[h]++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("LIVE records=%d warnings=%d with_hints=%d puts=%d by_hint=%v", n, stats.Warnings, hinted, stats.Puts, by)
}

// The live advisory database has no GIT ranges in Homebrew entries today
// (checked 2026-11-03). If one appears, its commit hash must not count as a
// fixed event: the fix string is used, and osvjson's no_version_range hint is
// kept next to the Homebrew hints.
func TestHomebrewGitRange(t *testing.T) {
	dir := t.TempDir()
	body := `{"id":"BREW-g-1","modified":"2026-10-01T00:00:00Z","database_specific":{"confidence":"low"},
	"affected":[{"package":{"ecosystem":"Homebrew","name":"g"},
	 "ranges":[{"type":"GIT","repo":"https://example.com/g","events":[{"introduced":"0"},{"fixed":"4f3a9c1e2b7d"}]}],
	 "ecosystem_specific":{"fix":"1.4.2"}}]}`
	if err := os.WriteFile(filepath.Join(dir, "BREW-g-1.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := decodeFile(dir, "BREW-g-1.json")
	if err != nil {
		t.Fatal(err)
	}
	rec := res.recs["homebrew"]
	a := rec.Affected[0]
	if len(a.Ranges) != 0 || a.Action.Type != feed.ActionBrewUpgrade || !slices.Equal(a.Action.FixedVersions, []string{"1.4.2"}) {
		t.Fatalf("affected = %+v", a)
	}
	if want := []string{"no_version_range", "homebrew_confidence_low"}; !slices.Equal(rec.ConfidenceHints, want) {
		t.Fatalf("hints = %v, want %v", rec.ConfidenceHints, want)
	}
}

// A full sync of a clone with no advisory files (or no advisories/ folder)
// must fail before the sweep, which would otherwise delete every stored record.
func TestHomebrewFullWithNoFilesFails(t *testing.T) {
	for _, tc := range []struct {
		name, keep, want string
	}{
		{"folder missing", "README.md", "advisories folder is missing"},
		{"folder empty", "advisories/README.md", "no advisory files"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			put(t, h.repo, highFile, fixture(t, highFile))
			commit(t, h.repo)
			h.sync(t, false)
			git(t, h.repo, "rm", "-q", "-r", "advisories")
			p := filepath.Join(h.repo, tc.keep)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			commit(t, h.repo)
			seq, _ := h.env.Store.BeginRun()
			h.env.Seq, h.env.Full = seq, true
			if _, err := h.src.Sync(context.Background(), h.env); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if len(h.records(t)) != 1 {
				t.Fatalf("records = %v", h.records(t))
			}
		})
	}
}

func TestHomebrewIncrementalMissingFolderFails(t *testing.T) {
	h := newHarness(t)
	put(t, h.repo, highFile, fixture(t, highFile))
	commit(t, h.repo)
	h.sync(t, false)
	git(t, h.repo, "rm", "-q", "-r", "advisories")
	if err := os.WriteFile(filepath.Join(h.repo, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	commit(t, h.repo)
	seq, _ := h.env.Store.BeginRun()
	h.env.Seq, h.env.Full = seq, false
	if _, err := h.src.Sync(context.Background(), h.env); err == nil || !strings.Contains(err.Error(), "advisories folder is missing") {
		t.Fatalf("err = %v, want the missing folder error", err)
	}
	if n := len(h.records(t)); n != 1 {
		t.Fatalf("%d records, want 1 (unchanged)", n)
	}
}
