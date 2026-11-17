package engine

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

// npmLockstepMatch is a match of an npm package of /code/app/package-lock.json
// at 4.1.0 whose flaw id is fixed at fix. A held package has vitest as its one
// holder, which asks for exactly its own version of it.
func npmLockstepMatch(name, id, fix string, held bool) match.Match {
	d := &inventory.DepInfo{LockFile: "package-lock.json", Direct: true, DirectKnown: true, Chain: []string{name}}
	if held {
		d = &inventory.DepInfo{LockFile: "package-lock.json", DirectKnown: true, Chain: []string{"vitest", name},
			Requirers: []inventory.Requirer{{Name: "vitest", Version: "4.1.0", Range: "4.1.0"}}}
	}
	return match.Match{
		Component: inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: "4.1.0",
			Location: inventory.Location{Path: "/code/app/package-lock.json", Repo: "/code/app"}, Dep: d,
		},
		Record: feed.Record{ID: id, Kind: feed.KindVuln},
		Affected: feed.Affected{Ecosystem: "npm", Package: name,
			Action: feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{fix}}},
		Version: "4.1.0", Confidence: match.Certain,
	}
}

// npmRecord is a record of one npm package with the interval from introduced
// to fixed.
func npmRecord(id, name, introduced, fixed string) feed.Record {
	return feed.Record{ID: id, Kind: feed.KindVuln, Affected: []feed.Affected{{
		Ecosystem: "npm", Package: name,
		Ranges: []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: introduced}, {Fixed: fixed}}}},
	}}}
}

// lockstepScan builds the findings of vitest (fixed at 4.1.11) and of
// @vitest/mocker (fixed at 4.1.12, held by vitest), and of more held
// packages, runs change on them (a mark or a tier, as a scan sets it before
// the pass), runs the pass with the records of vitest, and builds the
// things, as a scan does.
func lockstepScan(t *testing.T, recs recordSource, change func([]finding.Finding), more ...match.Match) ([]finding.Finding, things.Thing) {
	t.Helper()
	ms := append([]match.Match{
		npmLockstepMatch("vitest", "CVE-2026-1001", "4.1.11", false),
		npmLockstepMatch("@vitest/mocker", "CVE-2026-1002", "4.1.12", true),
	}, more...)
	fs := finding.Build(ms, nil, time.Unix(0, 0))
	if change != nil {
		change(fs)
	}
	applyLockstep(recs, fs)
	list := things.Build(fs)
	if len(list) != 1 || len(list[0].Plan) != 1 {
		t.Fatalf("things = %+v, want one repo thing with one plan folder", list)
	}
	return fs, list[0]
}

// lockstepOf gives the move on the finding of vitest whose own fix is 4.1.11.
func lockstepOf(t *testing.T, fs []finding.Finding) *finding.Lockstep {
	t.Helper()
	for _, f := range fs {
		if f.Component.Name == "vitest" {
			return f.Lockstep
		}
	}
	t.Fatal("no finding of vitest")
	return nil
}

// TestALiftedHolderHasOneTargetInThePlanAndInEveryAction checks dry run 4,
// P3 (ruling R718): vitest asks for exactly its own version of
// @vitest/mocker, so the plan moves vitest to 4.1.12, the fix of the mocker,
// while the own fix of vitest is 4.1.11. The action of the finding, the
// actions of the thing (flare_update, the app) and the action groups of the
// output (flare_actions) must give the command of the plan, not the weaker
// one. The finding keeps its own fix version.
func TestALiftedHolderHasOneTargetInThePlanAndInEveryAction(t *testing.T) {
	recs := recordMap{"vitest": {npmRecord("CVE-2026-1001", "vitest", "0", "4.1.11")}}
	fs, thing := lockstepScan(t, recs, nil)
	const want = "npm install 'vitest@4.1.12'"
	var planCmds []string
	for _, s := range thing.Plan[0].Steps {
		planCmds = append(planCmds, s.Commands...)
	}
	if !slices.Contains(planCmds, want) {
		t.Fatalf("plan commands = %q, want %q", planCmds, want)
	}
	v := actionOf(t, fs, "vitest")
	if v.Command != want || v.Title != "Update vitest to 4.1.12" {
		t.Errorf("action of vitest = %q (%q), want %q, as the plan has it", v.Command, v.Title, want)
	}
	for _, f := range fs {
		if f.Component.Name == "vitest" && f.Fix.Version != "4.1.11" {
			t.Errorf("fix version of vitest = %q, want its own fix 4.1.11", f.Fix.Version)
		}
	}
	readers := map[string][]finding.Action{"thing": thing.Actions}
	for _, g := range actionGroups([]things.Thing{thing}, fs) {
		readers["output"] = append(readers["output"], g.Action)
	}
	for who, actions := range readers {
		for _, a := range actions {
			if strings.HasPrefix(a.Command, "npm install 'vitest@") && a.Command != want {
				t.Errorf("%s action = %q, want %q", who, a.Command, want)
			}
		}
		if !slices.ContainsFunc(actions, func(a finding.Action) bool { return a.Command == want }) {
			t.Errorf("%s actions = %+v, want one with %q", who, actions, want)
		}
	}
	// The action keeps the "Run this in" order and gives the fallback of
	// the plan: the old target and the override.
	if !slices.ContainsFunc(v.Steps, func(s string) bool {
		return strings.Contains(s, "use vitest 4.1.11") && strings.Contains(s, `"overrides" in package.json`)
	}) {
		t.Errorf("steps of vitest = %q, want the fallback to 4.1.11 and the override", v.Steps)
	}
}

// TestTheVersionOfALiftedHolderIsCheckedAgainstItsRecords checks dry run 4,
// P5 (ruling R719): the plan said that Flare did not check vitest 4.1.12,
// while the feed holds the records of vitest. With records and none that
// may affect 4.1.12, the move is checked. A record that affects 4.1.12 with
// proof stops the move, and the plan and the action name it. A record that
// may affect it without proof, records that cannot be read, and a lookup
// that gives none keep the move unchecked, with the words of R645.
func TestTheVersionOfALiftedHolderIsCheckedAgainstItsRecords(t *testing.T) {
	old := npmRecord("CVE-2026-1001", "vitest", "0", "4.1.11")
	doubt := npmRecord("CVE-2026-1004", "vitest", "4.1.12", "4.1.14")
	doubt.ConfidenceHints = []string{"version_unclear"}
	for _, c := range []struct {
		name    string
		recs    recordSource
		cmd     string
		checked bool
		has     []string
		note    string // the part of the notes that says the result
	}{
		{"no record affects the new version", recordMap{"vitest": {old}}, "npm install 'vitest@4.1.12'", true, nil, ""},
		{"a record affects the new version", recordMap{"vitest": {old, npmRecord("CVE-2026-1003", "vitest", "4.1.12", "4.1.14")}},
			"npm install 'vitest@4.1.11'", true, []string{"CVE-2026-1003"}, "CVE-2026-1003"},
		{"a record may affect the new version", recordMap{"vitest": {old, doubt}}, "npm install 'vitest@4.1.12'", false, nil, "did not check"},
		{"the records cannot be read", failingRecords{}, "npm install 'vitest@4.1.12'", false, nil, "did not check"},
		{"the lookup gives no record of the holder", noRecords{}, "npm install 'vitest@4.1.12'", false, nil, "did not check"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs, thing := lockstepScan(t, c.recs, nil)
			l := lockstepOf(t, fs)
			if l == nil || l.To != "4.1.12" || l.Checked != c.checked || !slices.Equal(l.Has, c.has) {
				t.Fatalf("lockstep of vitest = %+v, want to 4.1.12, checked %v, has %q", l, c.checked, c.has)
			}
			var cmds, notes []string
			for _, s := range thing.Plan[0].Steps {
				cmds, notes = append(cmds, s.Commands...), append(notes, s.Notes...)
			}
			v := actionOf(t, fs, "vitest")
			if !slices.Contains(cmds, c.cmd) || v.Command != c.cmd {
				t.Errorf("plan commands = %q, action = %q, want %q in both", cmds, v.Command, c.cmd)
			}
			for who, texts := range map[string][]string{"plan": notes, "action": v.Steps} {
				joined := strings.Join(texts, "\n")
				if c.note != "" && !strings.Contains(joined, c.note) || c.note == "" && strings.Contains(joined, "did not check") {
					t.Errorf("%s notes = %q, want the result %q", who, texts, c.note)
				}
			}
		})
	}
}

// TestAHiddenHeldPackageMovesNoHolder checks that the move follows the plan,
// which reads only the shown findings (R718): with the flaw of
// @vitest/mocker hidden, the plan has no move, and the action of vitest
// keeps its own fix and gets no move.
func TestAHiddenHeldPackageMovesNoHolder(t *testing.T) {
	hide := func(fs []finding.Finding) {
		for i := range fs {
			if fs[i].Component.Name == "@vitest/mocker" {
				fs[i].Tier = finding.Hidden
			}
		}
	}
	fs, thing := lockstepScan(t, recordMap{"vitest": {npmRecord("CVE-2026-1001", "vitest", "0", "4.1.11")}}, hide)
	if l := lockstepOf(t, fs); l != nil {
		t.Errorf("lockstep of vitest = %+v, want none", l)
	}
	const want = "npm install 'vitest@4.1.11'"
	var cmds []string
	for _, s := range thing.Plan[0].Steps {
		cmds = append(cmds, s.Commands...)
	}
	if v := actionOf(t, fs, "vitest"); v.Command != want || !slices.Equal(cmds, []string{want}) {
		t.Errorf("action = %q, plan commands = %q, want %q in both", v.Command, cmds, want)
	}
}

// TestTheActionNamesTheCoveredPackagesInTheOrderOfThePlan checks that a move
// that covers two held packages names them in one order in the action and in
// the plan (R718), whatever the order of the findings.
func TestTheActionNamesTheCoveredPackagesInTheOrderOfThePlan(t *testing.T) {
	spy := npmLockstepMatch("@vitest/spy", "CVE-2026-1005", "4.1.12", true)
	recs := recordMap{"vitest": {npmRecord("CVE-2026-1001", "vitest", "0", "4.1.11")}}
	reverse := func(fs []finding.Finding) { slices.Reverse(fs) }
	for _, change := range []func([]finding.Finding){nil, reverse} {
		fs, thing := lockstepScan(t, recs, change, spy)
		l := lockstepOf(t, fs)
		if l == nil {
			t.Fatal("no move of vitest")
		}
		var covered []string
		for _, s := range thing.Plan[0].Steps {
			for _, p := range s.Packages {
				if p.Name != "vitest" {
					covered = append(covered, p.Name)
				}
			}
		}
		if !slices.Equal(l.Covers, covered) {
			t.Errorf("action covers %q, plan covers %q, want one order", l.Covers, covered)
		}
	}
}

// TestAScanGivesTheLiftedHolderInTheSavedActionsAndThePlan checks dry run 4,
// P3 and P5 through Run, with a real lock file and the records in the engine
// database: the pass runs in the scan, reads the npm records of vitest by
// their ecosystem, and the output that flare_actions, flare_update and
// flare_repo_plan read gives the command of the plan.
// lockstepRun scans a repo with a real lock file of vitest and
// @vitest/mocker, and more files of the repo, with the records of both in the
// engine database and the clock of the tests (testNow): one scan that syncs
// the test feed, then the npm records, then a scan of the frozen feed.
func lockstepRun(t *testing.T, more map[string]string) finding.Output {
	t.Helper()
	out, _ := lockstepScanOf(t, more, feed.SeverityHigh, false)
	return out
}

// lockstepScanOf is lockstepRun with the severity of both records, and, with
// record, a first recording scan of an empty folder before the records (so
// that the next scan can alert) and a recording last scan (the --notify
// path). It also gives the options of the scan.
func lockstepScanOf(t *testing.T, more map[string]string, level string, record bool) (finding.Output, Options) {
	t.Helper()
	repo := resolved(t, t.TempDir())
	files := map[string]string{
		"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"vitest": "4.1.0"}}`,
		"package-lock.json": `{"name": "app", "version": "1.0.0", "lockfileVersion": 3, "requires": true, "packages": {
  "": {"name": "app", "version": "1.0.0", "dependencies": {"vitest": "4.1.0"}},
  "node_modules/vitest": {"version": "4.1.0", "dependencies": {"@vitest/mocker": "4.1.0"}},
  "node_modules/@vitest/mocker": {"version": "4.1.0"}
}}`,
	}
	maps.Copy(files, more)
	for name, body := range files {
		path := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	if record {
		// Only a scan of the whole Mac (every area, the owner's folders)
		// saves the output that the summary reads.
		o.Areas = nil
		runFirstScan(t, o)
		if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: []string{repo}}) }); err != nil {
			t.Fatal(err)
		}
		o.Folders = nil
	} else {
		mustRun(t, o)
	}
	entry := func(id, name, fixed string) feed.Entry {
		r := npmRecord(id, name, "0", fixed)
		r.Severity = feed.Severity{Level: level}
		r.Affected[0].Action = feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{fixed}}
		return feed.Entry{Op: feed.OpPut, ID: id, Vuln: &r}
	}
	entries := []feed.Entry{entry("CVE-2026-1001", "vitest", "4.1.11"), entry("CVE-2026-1002", "@vitest/mocker", "4.1.12")}
	if err := withDB(o, func(db *edb.DB) error {
		_, err := db.ApplyShard("npm", true, 1, func(fn func(feed.Entry) error) error {
			for _, e := range entries {
				if err := fn(e); err != nil {
					return err
				}
			}
			return nil
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	o.FrozenFeed = true
	o.NoNotifyState = !record
	return mustRun(t, o), o
}

// TestTheAlertsOfALiftedHolderNameTheVersionOfThePlan checks that what tells
// the person or the agent about an urgent flaw of vitest names the version
// of the plan (R718): the saved finding that flare_finding reads, the
// notifications and the banner of a recording scan, and the items and the
// banner of the daily summary, which read the saved scan. A critical flaw
// makes both packages urgent; R69 sends such a flaw to the daily summary.
func TestTheAlertsOfALiftedHolderNameTheVersionOfThePlan(t *testing.T) {
	out, o := lockstepScanOf(t, nil, feed.SeverityCritical, true)
	const want = "Update vitest to 4.1.12"
	var vitestKey string
	for _, f := range out.Findings {
		if f.Component.Name == "vitest" {
			vitestKey = f.Key
			if f.Action.Title != want {
				t.Errorf("saved finding of vitest: action %q, want %q", f.Action.Title, want)
			}
		}
	}
	sum, err := Summary(o, false, testNow.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	for _, n := range slices.Concat(out.Notifications, sum.New) {
		if slices.Contains(n.FindingKeys, vitestKey) {
			told++
			if n.Action != want {
				t.Errorf("item of vitest: action %q, want %q", n.Action, want)
			}
		}
	}
	if told == 0 {
		t.Fatalf("notifications %+v and summary items %+v, want one of vitest", out.Notifications, sum.New)
	}
	for _, b := range []*finding.Banner{out.Banner, SummaryBanner(sum)} {
		if b != nil && strings.Contains(b.Body, "Update vitest to 4.1.11") {
			t.Errorf("banner %q names the own fix of vitest, want %q", b.Body, want)
		}
	}
}

// TestAScanGivesTheCooldownCommandsWithTheDateOfTheScan checks ruling R728
// through Run: with a Dependabot cooldown of 14 days next to the lock file,
// the saved plan gives each command of the npm update step again with
// --before set to the UTC date of the scan (the clock of the scan, testNow)
// minus 14 days.
func TestAScanGivesTheCooldownCommandsWithTheDateOfTheScan(t *testing.T) {
	out := lockstepRun(t, map[string]string{
		".github/dependabot.yml": "version: 2\nupdates:\n  - package-ecosystem: npm\n    directory: /\n    cooldown:\n      default-days: 14\n",
	})
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	date := testNow.UTC().AddDate(0, 0, -14).Format("2006-01-02")
	found := false
	for _, th := range list {
		for _, f := range th.Plan {
			for _, s := range f.Steps {
				if len(s.Commands) == 0 {
					continue
				}
				var want []string
				for _, c := range s.Commands {
					want = append(want, c+" --before="+date)
				}
				if !slices.Equal(s.CooldownCommands, want) || s.CooldownDays != 14 {
					t.Errorf("%s step: cooldown commands %q (%d days), want %q", s.Kind, s.CooldownCommands, s.CooldownDays, want)
				}
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("things = %+v, want a plan step with commands", list)
	}
}

func TestAScanGivesTheLiftedHolderInTheSavedActionsAndThePlan(t *testing.T) {
	out := lockstepRun(t, nil)

	const want = "npm install 'vitest@4.1.12'"
	var cmds []string
	for _, g := range out.Actions {
		cmds = append(cmds, g.Action.Command)
	}
	if !slices.Contains(cmds, want) || slices.Contains(cmds, "npm install 'vitest@4.1.11'") {
		t.Errorf("output actions = %q, want %q and not the own fix of vitest", cmds, want)
	}
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		t.Fatal(err)
	}
	var plan, notes []string
	for _, th := range list {
		for _, f := range th.Plan {
			for _, s := range f.Steps {
				plan, notes = append(plan, s.Commands...), append(notes, s.Notes...)
			}
		}
	}
	if !slices.Contains(plan, want) {
		t.Errorf("plan commands = %q, want %q", plan, want)
	}
	if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "The feed has no known flaw of vitest 4.1.12.") }) {
		t.Errorf("plan notes = %q, want the check of the records of vitest", notes)
	}
}
