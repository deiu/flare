package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedtrust"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// TestMain lets this test binary stand in for `flare-engine gocall`, in case
// a test reaches the real Go call check (gocall.MainForTests says why).
func TestMain(m *testing.M) {
	// The tests mean the development fallback or a test host, never the URL in
	// the committed trust.json.
	feedtrust.SetURLForTests("")
	buildStamp = func() string { return testBuild }
	os.Exit(gocall.MainForTests(m))
}

// fakeGoCalls replaces the go command, the Go call check and its clock for
// one test. Each check counts as a run, takes took of the fake clock, and
// gives called (by record ID, for the module of the record) or err. dirs
// lists the module folders checked, in order.
type fakeGoCalls struct {
	haveGo bool
	// onlyAt, when set, is the one name the fake lookup finds: the go command
	// is not on PATH but at this path.
	onlyAt string
	// goDir is the go folder that the last check was given for its child.
	goDir string
	goBin string
	// goVersion is the VERSION of the fake go command; "go1.99.0" when empty.
	goVersion string
	runs      int
	dirs      []string
	called    map[string]bool
	err       error
	took      time.Duration
	clock     time.Time
}

func useFakeGoCalls(t *testing.T, f *fakeGoCalls) {
	t.Helper()
	oldCheck, oldLook, oldClock := goCallCheck, goLookPath, goCallClock
	t.Cleanup(func() { goCallCheck, goLookPath, goCallClock = oldCheck, oldLook, oldClock })
	if f.goVersion == "" {
		f.goVersion = "go1.99.0"
	}
	f.goBin = writeFakeGo(t, t.TempDir(), f.goVersion)
	f.clock = testNow
	goLookPath = func(name string) (string, error) {
		if !f.haveGo || f.onlyAt != "" && name != f.onlyAt {
			return "", errors.New("no go command")
		}
		return f.goBin, nil
	}
	goCallClock = func() time.Time { return f.clock }
	goCallCheck = func(_ context.Context, dir string, recs []feed.Record, _, goDir string) (map[gocall.Key]bool, error) {
		f.goDir = goDir
		f.runs++
		f.dirs = append(f.dirs, dir)
		f.clock = f.clock.Add(f.took)
		if f.err != nil {
			return nil, f.err
		}
		out := map[gocall.Key]bool{}
		for _, r := range recs {
			if v, ok := f.called[r.ID]; ok {
				out[gocall.Key{ID: r.ID, Module: r.Affected[0].Package}] = v
			}
		}
		return out, nil
	}
}

// writeGoModule writes a go.mod that requires the modules (example.com/vulnlib
// has two critical GO-2099 records in the frozen feed) at v1.0.0, and
// returns its folder.
func writeGoModule(t *testing.T, requires ...string) string {
	t.Helper()
	dir := resolved(t, t.TempDir())
	body := "module example.com/app\n\ngo 1.23\n\nrequire (\n"
	for _, r := range requires {
		body += "\t" + r + " v1.0.0\n"
	}
	body += ")\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// goTiers returns the tier and the blast go_called of each test finding of
// the go.mod in dir, by the ID in its key: GO-2099-0001, or CVE-2099-0002,
// the CVE alias that GO-2099-0002 shares with its GHSA twin.
func goTiers(out finding.Output, dir string) map[string]string {
	got := map[string]string{}
	for _, f := range out.Findings {
		id := f.Key[strings.LastIndex(f.Key, "|")+1:]
		if !strings.Contains(id, "-2099-") || f.Component.Location.Path != filepath.Join(dir, "go.mod") {
			continue
		}
		called := "nil"
		if f.Blast.GoCalled != nil {
			called = fmt.Sprint(*f.Blast.GoCalled)
		}
		got[id] = f.Tier + " go_called=" + called
	}
	return got
}

func checkTiers(t *testing.T, step string, got, want map[string]string) {
	t.Helper()
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %s = %q, want %q", step, id, got[id], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: findings %v, want %v", step, got, want)
	}
}

// vulnlibMoreSymbols changes GO-2099-0001: a later modified time and a
// second vulnerable symbol.
const vulnlibMoreSymbols = `{"op":"put","id":"GO-2099-0001","vuln":{"id":"GO-2099-0001","modified":"2026-02-01T00:00:00Z","kind":"vuln","summary":"Test record: a vulnerable function that the code-go-calls fixture calls","severity":{"level":"critical","source":"osv"},"affected":[{"ecosystem":"Go","package":"example.com/vulnlib","ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}],"imports":[{"path":"example.com/vulnlib/parse","symbols":["Unsafe","Other"]}],"action":{"type":"bump_dependency","fixed_versions":["1.1.0"]}}]}}`

func TestGoCallResultIsReusedUntilSomethingItDependsOnChanges(t *testing.T) {
	f := &fakeGoCalls{haveGo: true, called: map[string]bool{"GO-2099-0001": true, "GO-2099-0002": false}}
	useFakeGoCalls(t, f)
	dir := writeGoModule(t, "example.com/vulnlib")
	o := codeOptions(t, builtFeed(t, "seq1"), dir)
	want := map[string]string{
		"GO-2099-0001":  "notify go_called=true",
		"CVE-2099-0002": "list go_called=false",
	}

	steps := []struct {
		name     string
		change   func(t *testing.T)
		wantRuns int
	}{
		{"the first scan runs the check", func(*testing.T) {}, 1},
		{"a scan with no change uses the stored result", func(*testing.T) {}, 1},
		{"a new engine build uses the stored result", func(t *testing.T) { useBuildStamp(t, "another build") }, 1},
		{"a new slow cache version runs it again", func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(o.DataDir, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`UPDATE cache_meta SET value = ? WHERE key = 'slow_version'`, slowCacheVersion-1); err != nil {
				t.Fatal(err)
			}
		}, 2},
		{"a new go.sum runs it again", func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "go.sum"), []byte("example.com/vulnlib v1.0.0/go.mod h1:x=\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, 3},
		{"a changed record runs it again", func(t *testing.T) {
			o.FeedURL = builtFeed(t, "seq1", seqFolder(t, "go", vulnlibMoreSymbols))
		}, 4},
		{"another go command runs it again", func(t *testing.T) {
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(f.goBin, later, later); err != nil {
				t.Fatal(err)
			}
		}, 5},
		{"a not called answer six days old is used", func(*testing.T) {
			o.Now = func() time.Time { return testNow.Add(6 * 24 * time.Hour) }
		}, 5},
		{"a not called answer eight days old is checked again", func(*testing.T) {
			o.Now = func() time.Time { return testNow.Add(8 * 24 * time.Hour) }
		}, 6},
	}
	for _, s := range steps {
		s.change(t)
		out := mustRun(t, o)
		checkTiers(t, s.name, goTiers(out, dir), want)
		if f.runs != s.wantRuns {
			t.Fatalf("%s: checks run = %d, want %d", s.name, f.runs, s.wantRuns)
		}
	}
}

func TestGoCallWithoutAResultKeepsTheNormalTier(t *testing.T) {
	noData := map[string]string{
		"GO-2099-0001":  "notify go_called=nil",
		"CVE-2099-0002": "notify go_called=nil",
	}
	tests := []struct {
		name   string
		haveGo bool
		err    error
		// wantRuns is the total after a scan, a second scan at the same
		// time, and a scan a day and an hour later.
		wantRuns [3]int
		// wantNotChecked says whether the go.mod is in the not checked list.
		wantNotChecked bool
	}{
		{"a failed analysis is tried again after a day", true, errors.New("build failed"), [3]int{1, 1, 2}, true},
		{"a timeout waits for a change", true, gocall.ErrTimeout, [3]int{1, 1, 1}, true},
		{"a child that is not there stores nothing", true, gocall.ErrChildUnavailable, [3]int{1, 2, 3}, false},
		{"no go command", false, nil, [3]int{0, 0, 0}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGoCalls{haveGo: tc.haveGo, err: tc.err, called: map[string]bool{"GO-2099-0002": false}}
			useFakeGoCalls(t, f)
			dir := writeGoModule(t, "example.com/vulnlib")
			o := codeOptions(t, builtFeed(t, "seq1"), dir)
			for i, at := range []time.Duration{0, 0, 25 * time.Hour} {
				o.Now = func() time.Time { return testNow.Add(at) }
				out := mustRun(t, o)
				checkTiers(t, fmt.Sprintf("scan %d", i+1), goTiers(out, dir), noData)
				if len(out.Errors) > 0 {
					t.Errorf("scan %d: output errors = %q, want none: the check only lowers urgency", i+1, out.Errors)
				}
				gotNC := false
				for _, nc := range out.NotChecked {
					if nc.Reason == inventory.ReasonGoCallCheckFailed && nc.Location == filepath.Join(dir, "go.mod") {
						gotNC = true
					}
				}
				if gotNC != tc.wantNotChecked {
					t.Errorf("scan %d: go.mod in the not checked list = %v, want %v", i+1, gotNC, tc.wantNotChecked)
				}
				if f.runs != tc.wantRuns[i] {
					t.Errorf("scan %d: checks run = %d, want %d", i+1, f.runs, tc.wantRuns[i])
				}
			}
		})
	}
}

// TestChildStoppedByTheMemoryLimitGivesNoCallData: a check that passed its
// memory limit gives no call data (the findings keep their normal tier), is
// listed as not checked with its own reason, and is not run again while the
// fingerprint stays the same, even a day later: the same module would use the
// same memory.
func TestChildStoppedByTheMemoryLimitGivesNoCallData(t *testing.T) {
	f := &fakeGoCalls{haveGo: true, err: gocall.ErrMemoryLimit, called: map[string]bool{"GO-2099-0002": false}}
	useFakeGoCalls(t, f)
	dir := writeGoModule(t, "example.com/vulnlib")
	o := codeOptions(t, builtFeed(t, "seq1"), dir)
	noData := map[string]string{"GO-2099-0001": "notify go_called=nil", "CVE-2099-0002": "notify go_called=nil"}
	for i, at := range []time.Duration{0, 0, 25 * time.Hour} {
		o.Now = func() time.Time { return testNow.Add(at) }
		out := mustRun(t, o)
		checkTiers(t, fmt.Sprintf("scan %d", i+1), goTiers(out, dir), noData)
		var reasons []string
		for _, nc := range out.NotChecked {
			if nc.Location == filepath.Join(dir, "go.mod") {
				reasons = append(reasons, nc.Reason)
			}
		}
		if len(reasons) != 1 || reasons[0] != inventory.ReasonGoCallMemoryLimit {
			t.Errorf("scan %d: not checked reasons = %q, want [%s]", i+1, reasons, inventory.ReasonGoCallMemoryLimit)
		}
		if f.runs != 1 {
			t.Errorf("scan %d: checks run = %d, want 1", i+1, f.runs)
		}
	}
}

// otherCritical is a critical record with import paths for
// example.com/other, so that a module that also requires it has the most
// lowerable findings.
const otherCritical = `{"op":"put","id":"GO-2099-0009","vuln":{"id":"GO-2099-0009","modified":"2026-01-02T00:00:00Z","kind":"vuln","summary":"Test record for example.com/other","severity":{"level":"critical","source":"osv"},"affected":[{"ecosystem":"Go","package":"example.com/other","ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}],"imports":[{"path":"example.com/other","symbols":["F"]}],"action":{"type":"bump_dependency","fixed_versions":["1.1.0"]}}]}}`

func TestGoCallBudgetChecksTheModulesWithMostFindingsFirst(t *testing.T) {
	tests := []struct {
		name       string
		background bool
		// wantChecked are the modules that the first scan checks, in order.
		wantChecked []string
	}{
		{"a user scan spends four minutes", false, []string{"most", "first"}},
		{"a background scan spends two minutes", true, []string{"most"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Each check takes three minutes. The folders are made in path
			// order, so "most", made last, would be checked last by path.
			f := &fakeGoCalls{haveGo: true, took: 3 * time.Minute, called: map[string]bool{"GO-2099-0002": false}}
			useFakeGoCalls(t, f)
			dirs := map[string]string{
				"first":  writeGoModule(t, "example.com/vulnlib"),
				"second": writeGoModule(t, "example.com/vulnlib"),
				"most":   writeGoModule(t, "example.com/vulnlib", "example.com/other"),
			}
			name := map[string]string{}
			for n, d := range dirs {
				name[d] = n
			}
			o := codeOptions(t, builtFeed(t, "seq1", seqFolder(t, "go", otherCritical)), dirs["first"], dirs["second"], dirs["most"])
			o.Background = tc.background
			out := mustRun(t, o)
			var got []string
			for _, d := range f.dirs {
				got = append(got, name[d])
			}
			if strings.Join(got, ",") != strings.Join(tc.wantChecked, ",") {
				t.Errorf("checked %v, want %v", got, tc.wantChecked)
			}
			// A module that the budget did not reach keeps no call data, and
			// nothing is stored for it, so the next scan checks it.
			if tiers := goTiers(out, dirs["second"]); tiers["CVE-2099-0002"] != "notify go_called=nil" {
				t.Errorf("module not reached: CVE-2099-0002 = %q, want notify with no call data", tiers["CVE-2099-0002"])
			}
			before := f.runs
			mustRun(t, o)
			if f.runs == before {
				t.Error("the next scan did not check the modules the budget did not reach")
			}
		})
	}
}

func TestGoCallChecksOnlyMatchesItCouldLower(t *testing.T) {
	lowerable := match.Match{
		Component: inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "example.com/vulnlib", Version: "1.0.0",
			Location: inventory.Location{Path: "/code/app/go.mod"}, Dep: &inventory.DepInfo{LockFile: "go.mod"},
		},
		Record: feed.Record{ID: "GO-2099-0001", Aliases: []string{"CVE-2099-0001"}, Kind: feed.KindVuln,
			Severity: feed.Severity{Level: feed.SeverityCritical}},
		Affected:   feed.Affected{Ecosystem: "Go", Package: "example.com/vulnlib", Imports: []feed.GoImport{{Path: "example.com/vulnlib/parse"}}},
		Confidence: match.Certain,
	}
	tests := []struct {
		name   string
		change func(m *match.Match, sig map[string]feed.Signal)
		want   bool
	}{
		{"a certain critical runtime dependency in a go.mod", func(*match.Match, map[string]feed.Signal) {}, true},
		{"a Go component outside a go.mod", func(m *match.Match, _ map[string]feed.Signal) {
			m.Component.Location.Path = "/code/app/bin/tool"
		}, false},
		{"the standard library", func(m *match.Match, _ map[string]feed.Signal) { m.Component.Name = "stdlib" }, false},
		{"an affected entry with no import paths", func(m *match.Match, _ map[string]feed.Signal) { m.Affected.Imports = nil }, false},
		{"a development dependency", func(m *match.Match, _ map[string]feed.Signal) {
			m.Component.Dep = &inventory.DepInfo{Dev: true}
		}, false},
		{"a KEV alias", func(_ *match.Match, sig map[string]feed.Signal) {
			sig["CVE-2099-0001"] = feed.Signal{KEV: &feed.KEVInfo{DateAdded: "2026-11-01"}}
		}, false},
		{"high severity", func(m *match.Match, _ map[string]feed.Signal) { m.Record.Severity.Level = feed.SeverityHigh }, false},
		{"a match that is not sure", func(m *match.Match, _ map[string]feed.Signal) { m.Confidence = "not_sure" }, false},
		{"a malicious package", func(m *match.Match, _ map[string]feed.Signal) { m.Record.Kind = feed.KindMalicious }, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := lowerable
			sig := map[string]feed.Signal{}
			tc.change(&m, sig)
			if got := goCallCheckable(m) && goCallLowerable(m, sig); got != tc.want {
				t.Errorf("checked = %v, want %v", got, tc.want)
			}
		})
	}
}

// twinRecord is a Go record for example.com/twin with import paths and one
// CVE alias, so that records with the same alias are twins.
func twinRecord(id, alias, level string) string {
	return `{"op":"put","id":"` + id + `","vuln":{"id":"` + id + `","aliases":["` + alias + `"],"modified":"2026-01-02T00:00:00Z","kind":"vuln",` +
		`"summary":"Test twin record","severity":{"level":"` + level + `","source":"osv"},"affected":[{"ecosystem":"Go","package":"example.com/twin",` +
		`"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}],"imports":[{"path":"example.com/twin","symbols":["F"]}],` +
		`"action":{"type":"bump_dependency","fixed_versions":["1.1.0"]}}]}}`
}

// TestGoCallTwinsShareOneValue covers records that share a CVE alias for the
// same component and version: Build merges them into one finding and keeps
// the lowest record ID, so the value must be that of the whole group.
func TestGoCallTwinsShareOneValue(t *testing.T) {
	tests := []struct {
		name    string
		records []string
		called  map[string]bool
		want    string // the merged finding CVE-2099-0020
	}{
		{"one twin called and one not called is called",
			[]string{twinRecord("GO-2099-0021", "CVE-2099-0020", "critical"), twinRecord("GO-2099-0022", "CVE-2099-0020", "critical")},
			map[string]bool{"GO-2099-0021": false, "GO-2099-0022": true}, "notify go_called=true"},
		// GO-2099-0032 names import paths but is not checked (high severity
		// is never lowered), so its function may be called.
		{"a not called twin and an unchecked twin with import paths have no call data",
			[]string{twinRecord("GO-2099-0021", "CVE-2099-0020", "critical"), twinRecord("GO-2099-0032", "CVE-2099-0020", "high")},
			map[string]bool{"GO-2099-0021": false}, "notify go_called=nil"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGoCalls{haveGo: true, called: tc.called}
			useFakeGoCalls(t, f)
			dir := writeGoModule(t, "example.com/twin")
			o := codeOptions(t, builtFeed(t, "seq1", seqFolder(t, "go", strings.Join(tc.records, "\n"))), dir)
			checkTiers(t, "scan", goTiers(mustRun(t, o), dir), map[string]string{"CVE-2099-0020": tc.want})
		})
	}
}

// TestGoCallFindsGoOutsideThePath checks ruling R45: launchd and the app
// start the engine with a minimal PATH, so the go command is also looked up
// in the usual install places before the check gives up.
func TestGoCallFindsGoOutsideThePath(t *testing.T) {
	home := t.TempDir()
	tests := []struct {
		name     string
		at       string
		wantRuns int
	}{
		{"the official installer", "/usr/local/go/bin/go", 1},
		{"Homebrew on Apple silicon", "/opt/homebrew/bin/go", 1},
		{"Homebrew on Intel", "/usr/local/bin/go", 1},
		{"go install in the home folder", filepath.Join(home, "go", "bin", "go"), 1},
		{"a place Flare does not know", "/somewhere/else/go", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGoCalls{haveGo: true, onlyAt: tt.at, called: map[string]bool{"GO-2099-0001": true}}
			useFakeGoCalls(t, f)
			o := codeOptions(t, builtFeed(t, "seq1"), writeGoModule(t, "example.com/vulnlib"))
			o.Home = home
			mustRun(t, o)
			if f.runs != tt.wantRuns {
				t.Errorf("checks run = %d, want %d", f.runs, tt.wantRuns)
			}
			if f.runs > 0 && f.goDir != filepath.Dir(f.goBin) {
				t.Errorf("the child got go folder %q, want the folder of the go found, %q", f.goDir, filepath.Dir(f.goBin))
			}
		})
	}
}

// TestMissingModulesGiveTheDownloadReason: a check that failed because the
// modules are not on the Mac is listed with a reason that tells the person
// what to run, and the reason stays on the later scans that reuse the stored
// failure.
func TestMissingModulesGiveTheDownloadReason(t *testing.T) {
	f := &fakeGoCalls{haveGo: true, err: fmt.Errorf("%w: exit status 1: main.go:3:8: module lookup disabled by GOPROXY=off", gocall.ErrModulesNotDownloaded)}
	useFakeGoCalls(t, f)
	dir := writeGoModule(t, "example.com/vulnlib")
	o := codeOptions(t, builtFeed(t, "seq1"), dir)
	for i := 0; i < 2; i++ {
		out := mustRun(t, o)
		var reasons []string
		for _, nc := range out.NotChecked {
			if nc.Location == filepath.Join(dir, "go.mod") {
				reasons = append(reasons, nc.Reason)
			}
		}
		if len(reasons) != 1 || reasons[0] != inventory.ReasonGoModulesNotDownloaded {
			t.Errorf("scan %d: not checked reasons = %q, want [%s]", i+1, reasons, inventory.ReasonGoModulesNotDownloaded)
		}
		if f.runs != 1 {
			t.Errorf("scan %d: checks run = %d, want 1", i+1, f.runs)
		}
	}
}
