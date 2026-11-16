package engine

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// ignoreReason is the reason that the app gives for an ignore (spec 4.2).
const ignoreReason = "Ignored in the Flare app on 2026-11-10"

// writeRequirements writes a requirements.txt with the given pins in dir.
func writeRequirements(t *testing.T, dir, pins string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte(pins), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ignoreAt ignores a thing at testNow plus h hours, as a terminal does with
// no seen keys, so it checks none.
func ignoreAt(t *testing.T, o Options, h int, id string) {
	t.Helper()
	if err := IgnoreThing(at(o, h), id, ignoreReason, nil, false); err != nil {
		t.Fatalf("IgnoreThing: %v", err)
	}
}

// thingMarks reads the stored thing marks.
func thingMarks(t *testing.T, o Options) []edb.ThingMark {
	t.Helper()
	var rows []edb.ThingMark
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		rows, _, err = db.ThingMarks()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return rows
}

// hasRepoThing reports whether the output lists a thing of the repo.
func hasRepoThing(t *testing.T, out finding.Output, repo string) bool {
	t.Helper()
	list, _, _ := outThings(t, out)
	return slices.ContainsFunc(list, func(th things.Thing) bool { return th.Kind == things.KindRepo && th.Location == repo })
}

// findingOf returns the finding of the output whose package has the name.
func findingOf(t *testing.T, fs []finding.Finding, name string) finding.Finding {
	t.Helper()
	for _, f := range fs {
		if f.Component.Name == name {
			return f
		}
	}
	t.Fatalf("no finding of %s in %v", name, keysOf(fs))
	return finding.Finding{}
}

// ignoredRepo gives a repo with the pins whose thing the owner ignored after
// one dry scan, and that thing.
func ignoredRepo(t *testing.T, pins string) (Options, string, things.Thing) {
	t.Helper()
	repo := resolved(t, t.TempDir())
	writeRequirements(t, repo, pins)
	o := tomorrowOptions(t, repo)
	th := repoThing(t, scanAt(t, o, 1, true), repo)
	ignoreAt(t, o, 1, th.ID)
	return o, repo, th
}

func TestIgnoreHidesEveryFlawOfTheThing(t *testing.T) {
	o, repo, th := ignoredRepo(t, "pillow==9.5.0\nrequests==2.31.0\n")
	if len(th.FindingKeys) != 2 {
		t.Fatalf("finding keys = %v, want pillow and requests", th.FindingKeys)
	}
	out := scanAt(t, o, 2, false)
	if got := keysOf(out.Marked); !slices.Equal(sorted(got), th.FindingKeys) {
		t.Errorf("marked = %v, want %v", got, th.FindingKeys)
	}
	for _, f := range out.Marked {
		if f.Mark == nil || f.Mark.Who != edb.WhoOwner || f.Mark.Reason != ignoreReason {
			t.Errorf("%s has mark %+v, want the owner's ignore", f.Key, f.Mark)
		}
	}
	if hasRepoThing(t, out, repo) {
		t.Errorf("things list the ignored repo")
	}
	if got := alertKeys(out, th.FindingKeys...); len(got) != 0 {
		t.Errorf("notifications name %v, want none", got)
	}
}

func TestAnIgnoreHoldsWhenTheVersionChanges(t *testing.T) {
	o, repo, th := ignoredRepo(t, "pillow==9.5.0\n")
	writeRequirements(t, repo, "pillow==9.6.0\n")
	out := scanAt(t, o, 2, false)
	pillow := findingOf(t, out.Marked, "pillow")
	if slices.Contains(th.FindingKeys, pillow.Key) {
		t.Fatalf("key %s did not change with the version", pillow.Key)
	}
	if hasRepoThing(t, out, repo) {
		t.Errorf("things list the repo after a version change, want it still ignored")
	}
}

func TestANewFlawBringsTheThingBack(t *testing.T) {
	o, repo, _ := ignoredRepo(t, "pillow==9.5.0\n")
	writeRequirements(t, repo, "pillow==9.5.0\nrequests==2.31.0\n")
	out := scanAt(t, o, 2, false)
	requests := findingOf(t, out.Findings, "requests")
	if got := repoThing(t, out, repo).FindingKeys; !slices.Equal(got, []string{requests.Key}) {
		t.Errorf("finding keys = %v, want only %s", got, requests.Key)
	}
	findingOf(t, out.Marked, "pillow")
}

func TestAMarkedFlawThatBecomesMoreUrgentComesBack(t *testing.T) {
	o, repo, _ := ignoredRepo(t, "pillow==9.5.0\n")
	rows := thingMarks(t, o)
	for i := range rows {
		rows[i].Tier, rows[i].Facts = finding.List, json.RawMessage("{}")
	}
	if err := withDB(o, func(db *edb.DB) error { return db.AddThingMarks(rows) }); err != nil {
		t.Fatal(err)
	}
	out := scanAt(t, o, 2, false)
	pillow := findingOf(t, out.Findings, "pillow")
	if pillow.Mark == nil || pillow.Mark.Reason != ignoreReason {
		t.Errorf("pillow mark = %+v, want the ignore that no longer holds", pillow.Mark)
	}
	if !hasRepoThing(t, out, repo) {
		t.Errorf("things do not list the repo whose flaw got more urgent")
	}
}

func TestTheSummaryLeavesOutAnIgnoredThing(t *testing.T) {
	o, _, th := ignoredRepo(t, "pillow==9.5.0\nrequests==2.31.0\n")
	s, err := Summary(o, false, testNow.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	// Pillow alerts, so it is never an item of its own (ruling R75), but it
	// counts as open and makes the summary due while it is not ignored.
	if s.Due || s.Open != 0 {
		t.Errorf("summary due %v with %d open, want nothing of the ignored thing", s.Due, s.Open)
	}
	for _, n := range s.New {
		for _, k := range n.FindingKeys {
			if slices.Contains(th.FindingKeys, k) {
				t.Errorf("the summary names %s of the ignored thing", k)
			}
		}
	}
}

func TestIgnoreRefusesWhatItCannotMark(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writePillow(t, repo)
	o := tomorrowOptions(t, repo)
	th := repoThing(t, scanAt(t, o, 1, true), repo)
	// A database with no saved scan, and a data folder with no database.
	noScan := o
	noScan.DataDir = t.TempDir()
	if err := withDB(noScan, func(*edb.DB) error { return nil }); err != nil {
		t.Fatal(err)
	}
	noDB := o
	noDB.DataDir = t.TempDir()
	tests := []struct {
		name       string
		o          Options
		id, reason string
		want       error
	}{
		{"a thing that is not in the last scan", o, "repo|/nowhere", ignoreReason, ErrBadOptions},
		{"an empty reason", o, th.ID, " ", ErrBadOptions},
		{"no saved scan", noScan, th.ID, ignoreReason, ErrNoScan},
		{"no database", noDB, th.ID, ignoreReason, ErrNoScan},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := IgnoreThing(tt.o, tt.id, tt.reason, nil, false); !errors.Is(err, tt.want) {
				t.Errorf("IgnoreThing = %v, want %v", err, tt.want)
			}
		})
	}
	if rows := thingMarks(t, o); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
	if _, err := os.Stat(filepath.Join(noDB.DataDir, "engine.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the ignore made a database in an empty data folder: %v", err)
	}
}

// The defect I1 of the final review of the popover redesign: another scan
// saves the thing between the person's look and the press, so the press
// must not mark a flaw that the person never saw (R538). Only a key that
// the person did not see refuses; a key that left the thing does not.
func TestIgnoreRefusesAThingWithAFlawThatWasNotSeen(t *testing.T) {
	const pillow, both = "pillow==9.5.0\n", "pillow==9.5.0\nrequests==2.31.0\n"
	tests := []struct {
		name        string
		look, saved string
		noSeen      bool
		check       bool
		want        error
	}{
		{"a flaw that came after the look is refused", pillow, both, false, true, ErrThingChanged},
		{"a flaw that left after the look is fine", both, pillow, false, true, nil},
		{"the flaws of the look are fine", both, both, false, true, nil},
		{"a check with no seen key is refused", pillow, pillow, true, true, ErrThingChanged},
		{"no check marks the saved thing", pillow, both, true, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := resolved(t, t.TempDir())
			writeRequirements(t, repo, tt.look)
			o := tomorrowOptions(t, repo)
			seen := repoThing(t, scanAt(t, o, 1, true), repo)
			writeRequirements(t, repo, tt.saved)
			saved := repoThing(t, scanAt(t, o, 2, true), repo)
			keys := seen.FindingKeys
			if tt.noSeen {
				keys = nil
			}
			err := IgnoreThing(at(o, 3), seen.ID, ignoreReason, keys, tt.check)
			if !errors.Is(err, tt.want) {
				t.Fatalf("IgnoreThing = %v, want %v", err, tt.want)
			}
			var hid []string
			for _, r := range thingMarks(t, o) {
				hid = append(hid, r.Keys...)
			}
			want := saved.FindingKeys
			if tt.want != nil {
				want = nil
			}
			if !slices.Equal(sorted(hid), sorted(want)) {
				t.Errorf("rows hide %v, want %v", hid, want)
			}
		})
	}
}

// TestANewPackageWithTheSameFlawBringsTheThingBack checks the place of a
// thing mark on findings built by hand, because the test feed has no two
// packages of one thing that share a flaw ID (R535, widened to hold the package).
func TestANewPackageWithTheSameFlawBringsTheThingBack(t *testing.T) {
	const repo = "/code/app"
	formula := func(name, version string) inventory.Component {
		return inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: name, Version: version,
			Location: inventory.Location{Path: "/opt/homebrew/Cellar/" + name + "/" + version}}
	}
	runtime := func(formula, version string) inventory.Component {
		return inventory.Component{Kind: inventory.KindRuntime, Ecosystem: "CPython", Name: "python", Version: version,
			Runtime:  &inventory.RuntimeInfo{Manager: "homebrew"},
			Location: inventory.Location{Path: "/opt/homebrew/Cellar/" + formula + "/" + version}}
	}
	npm := func(name, version, lock string) inventory.Component {
		return inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: version,
			Location: inventory.Location{Path: repo + "/" + lock, Repo: repo}, Dep: &inventory.DepInfo{LockFile: lock}}
	}
	// base is the base image of the first stage of a Dockerfile, with its
	// FROM line as written.
	base := func(ref, dockerfile string) inventory.Component {
		name, tag, _ := strings.Cut(strings.SplitN(ref, "@", 2)[0], ":")
		return inventory.Component{Kind: inventory.KindBaseImage, Name: name, Version: tag,
			Location:  inventory.Location{Path: repo + "/" + dockerfile, Repo: repo},
			BaseImage: &inventory.BaseImageInfo{Product: "nodejs", Cycle: "18", Ref: ref, StageName: "0"}}
	}
	find := func(c inventory.Component, kind, id string) finding.Finding {
		return finding.Finding{Key: finding.Key(c, kind, id), Component: c, Kind: kind, VulnID: id, Tier: finding.List}
	}
	const cve, ghsa, eol = "CVE-2024-0001", "GHSA-aaaa-bbbb-cccc", "eol:nodejs:18"
	tests := []struct {
		name          string
		ignored, seen finding.Finding
		hidden        bool
	}{
		{"a new version of the formula stays hidden", find(formula("python@3.12", "3.12.1"), finding.KindVuln, cve),
			find(formula("python@3.12", "3.12.2"), finding.KindVuln, cve), true},
		{"another formula with the same flaw shows", find(formula("python@3.12", "3.12.1"), finding.KindVuln, cve),
			find(formula("python@3.13", "3.13.0"), finding.KindVuln, cve), false},
		{"the Homebrew runtime of the ignored formula stays hidden", find(formula("python@3.12", "3.12.2"), finding.KindVuln, cve),
			find(runtime("python@3.12", "3.12.2"), finding.KindVuln, cve), true},
		{"a new version in the same lock file stays hidden", find(npm("left", "1.0.0", "package-lock.json"), finding.KindVuln, ghsa),
			find(npm("left", "1.0.1", "package-lock.json"), finding.KindVuln, ghsa), true},
		{"another package of the lock file with the same flaw shows", find(npm("left", "1.0.0", "package-lock.json"), finding.KindVuln, ghsa),
			find(npm("right", "1.0.0", "package-lock.json"), finding.KindVuln, ghsa), false},
		// The entry of a FROM line holds no tag and no digest in its ID, so
		// its ignore holds when the line moves to a new version.
		{"a new tag of the base image in the same Dockerfile stays hidden", find(base("node:18.1", "Dockerfile"), finding.KindEOL, eol),
			find(base("node:18.2", "Dockerfile"), finding.KindEOL, eol), true},
		{"a new digest of the base image in the same Dockerfile stays hidden", find(base("node:18@sha256:aaa", "Dockerfile"), finding.KindEOL, eol),
			find(base("node:18@sha256:bbb", "Dockerfile"), finding.KindEOL, eol), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, _, _ := things.ID(tt.ignored.Component)
			if seen, _, _ := things.ID(tt.seen.Component); seen != id {
				t.Fatalf("thing %s, want the ignored thing %s", seen, id)
			}
			rows := []edb.ThingMark{{ThingID: id, FlawID: tt.ignored.VulnID, Place: finding.MarkPlace(tt.ignored),
				Reason: ignoreReason, Tier: finding.List, Facts: json.RawMessage("{}")}}
			got := expandThingMarks(rows, []finding.Finding{tt.seen})
			if hidden := len(got) == 1 && got[0].Value == tt.seen.Key; hidden != tt.hidden || len(got) > 1 {
				t.Errorf("marks %+v, want hidden %v", got, tt.hidden)
			}
		})
	}
}

func TestIgnoreStoresOneRowForEachFlawAndLockFile(t *testing.T) {
	repo := resolved(t, t.TempDir())
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeRequirements(t, filepath.Join(repo, "a"), "pillow==9.5.0\nrequests==2.31.0\n")
	writeRequirements(t, filepath.Join(repo, "b"), "pillow==9.5.0\n")
	o := tomorrowOptions(t, repo)
	out := scanAt(t, o, 1, true)
	th := repoThing(t, out, repo)
	ignoreAt(t, o, 1, th.ID)

	byKey := map[string]finding.Finding{}
	for _, f := range out.Findings {
		byKey[f.Key] = f
	}
	rows := thingMarks(t, o)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v, want pillow in each lock file and requests", rows)
	}
	places := map[string]bool{}
	for _, r := range rows {
		if r.ThingID != th.ID || len(r.Keys) != 1 {
			t.Errorf("row %+v, want one key of thing %s", r, th.ID)
			continue
		}
		f, ok := byKey[r.Keys[0]]
		if !ok {
			t.Errorf("row %+v names a key of no finding", r)
			continue
		}
		if r.FlawID != f.VulnID || r.Place != finding.MarkPlace(f) {
			t.Errorf("row %+v, want flaw %s in place %s", r, f.VulnID, finding.MarkPlace(f))
		}
		var facts finding.Facts
		if err := json.Unmarshal(r.Facts, &facts); err != nil || r.Tier != f.Tier || !reflect.DeepEqual(facts, finding.FactsOf(f)) {
			t.Errorf("row %+v has tier %s and facts %+v, want those of %s", r, r.Tier, facts, f.Key)
		}
		if f.Component.Name == "pillow" {
			places[r.Place] = true
		}
	}
	if len(places) != 2 {
		t.Errorf("pillow rows are in places %v, want one for each lock file", places)
	}
}

func TestANewLockFileBringsAnIgnoredRepoBack(t *testing.T) {
	repo := resolved(t, t.TempDir())
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeRequirements(t, filepath.Join(repo, "a"), "pillow==9.5.0\n")
	o := tomorrowOptions(t, repo)
	th := repoThing(t, scanAt(t, o, 1, true), repo)
	ignoreAt(t, o, 1, th.ID)

	writeRequirements(t, filepath.Join(repo, "b"), "pillow==9.5.0\n")
	out := scanAt(t, o, 2, false)
	if got := sorted(keysOf(out.Marked)); !slices.Equal(got, th.FindingKeys) {
		t.Errorf("marked = %v, want the old finding %v", got, th.FindingKeys)
	}
	got := repoThing(t, out, repo).FindingKeys
	if len(got) != 1 || slices.Contains(th.FindingKeys, got[0]) {
		t.Errorf("finding keys = %v, want only the finding of the new lock file", got)
	}
}

func TestUnignoreRemovesTheAgentsMarksOnlyWhenAsked(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeRequirements(t, repo, "pillow==9.5.0\nrequests==2.31.0\n")
	o := tomorrowOptions(t, repo)
	// A recording scan tells the person, so that the agent may mark.
	out := scanAt(t, o, 1, false)
	th := repoThing(t, out, repo)
	ignoreAt(t, o, 1, th.ID)
	pillow, requests := findingOf(t, out.Findings, "pillow"), findingOf(t, out.Findings, "requests")
	if err := AgentMark(o, requests.Key, "not used"); err != nil {
		t.Fatalf("AgentMark: %v", err)
	}
	if err := Mark(o, pillow.Key, "not used"); err != nil {
		t.Fatalf("Mark: %v", err)
	}
	// The next scan puts the thing in marked, where Unignore must find its
	// keys too. The scan before it recorded the thing, so an ignore that
	// counted as a fix would give a done row here.
	if _, done, p := outThings(t, scanAt(t, o, 2, false)); len(done) != 0 || p[things.PlaceCode].Done != 0 {
		t.Errorf("done = %+v, progress = %+v, want the ignored repo not counted as fixed", done, p)
	}

	keyMarks := func() map[string]string {
		got := map[string]string{}
		if err := withDB(o, func(db *edb.DB) error {
			ms, err := db.Marks()
			for _, m := range ms {
				if m.Scope == edb.ScopeKey {
					got[m.Value] = m.Who
				}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if err := UnignoreThing(o, th.ID, false); err != nil {
		t.Fatalf("UnignoreThing: %v", err)
	}
	if rows := thingMarks(t, o); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
	if got := keyMarks(); len(got) != 1 || got[requests.Key] != edb.WhoAgent {
		t.Errorf("key marks = %v, want only the agent's on %s", got, requests.Key)
	}
	if err := UnignoreThing(o, th.ID, true); err != nil {
		t.Fatalf("UnignoreThing with the agent: %v", err)
	}
	if got := keyMarks(); len(got) != 0 {
		t.Errorf("key marks = %v, want none", got)
	}
	if err := UnignoreThing(o, th.ID, true); err != nil {
		t.Errorf("UnignoreThing with nothing to remove = %v, want nil", err)
	}
}

// sorted returns a sorted copy.
func sorted(s []string) []string {
	return slices.Sorted(slices.Values(s))
}

func TestFollowThingMarks(t *testing.T) {
	cases := []struct {
		name    string
		orphans map[string][]string
		found   map[string][]string
		want    map[string]string
	}{
		{
			name:    "a new ID whose keys are all in the orphan takes it",
			orphans: map[string][]string{"repo|/old": {"k1", "k2"}},
			found:   map[string][]string{"repo|/new": {"k1"}},
			want:    map[string]string{"repo|/new": "repo|/old"},
		},
		{
			name:    "one key outside the orphan takes nothing",
			orphans: map[string][]string{"repo|/old": {"k1"}},
			found:   map[string][]string{"repo|/new": {"k1", "k3"}},
			want:    map[string]string{},
		},
		{
			name:    "a split of one orphan gives both new IDs",
			orphans: map[string][]string{"repo|/old": {"k1", "k2"}},
			found:   map[string][]string{"repo|/a": {"k1"}, "repo|/b": {"k2"}},
			want:    map[string]string{"repo|/a": "repo|/old", "repo|/b": "repo|/old"},
		},
		{
			name:    "a new ID with no keys takes nothing",
			orphans: map[string][]string{"repo|/old": {"k1"}},
			found:   map[string][]string{"repo|/new": nil},
			want:    map[string]string{},
		},
		{
			name:    "two orphans that hold the keys give the smaller old ID",
			orphans: map[string][]string{"repo|/z": {"k1"}, "repo|/m": {"k1", "k2"}},
			found:   map[string][]string{"repo|/new": {"k1"}},
			want:    map[string]string{"repo|/new": "repo|/m"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := followThingMarks(c.orphans, c.found); !maps.Equal(got, c.want) {
				t.Errorf("followThingMarks = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAThingWithRowsOfItsOwnKeepsThem(t *testing.T) {
	app := func(key string) finding.Finding {
		return finding.Finding{
			Key: key, VulnID: "CVE-1", Tier: finding.List,
			Component: inventory.Component{Kind: inventory.KindApp, Name: "Kept", Location: inventory.Location{Path: "/Applications/Kept.app"}},
		}
	}
	f := app("k1")
	own := edb.ThingMark{ThingID: thingFlawOf(f).ThingID, FlawID: "CVE-1", Place: finding.MarkPlace(f), Tier: finding.List, Keys: []string{"k1"}}
	// The orphan holds every key of the thing, so only the rule that a
	// thing with rows of its own takes no copy keeps the thing's own rows.
	orphan := edb.ThingMark{ThingID: "app|/Applications/Gone.app", FlawID: "CVE-1", Place: finding.MarkPlace(f), Tier: finding.Notify, Keys: []string{"k1", "k2"}}
	rows, carry := followRows([]edb.ThingMark{own, orphan}, []finding.Finding{f})
	if len(carry) != 0 {
		t.Errorf("carry = %v, want none", carry)
	}
	if !reflect.DeepEqual(rows, []edb.ThingMark{own, orphan}) {
		t.Errorf("rows = %+v, want the thing's own row and the orphan unchanged", rows)
	}
}

// renameThingMarks stores the thing marks of from under the ID to, as if
// the ignore was made while the thing had the ID to.
func renameThingMarks(t *testing.T, o Options, from, to string) {
	t.Helper()
	if err := withDB(o, func(db *edb.DB) error {
		rows, _, err := db.ThingMarks()
		if err != nil {
			return err
		}
		if _, err := db.DeleteThingMarks(from); err != nil {
			return err
		}
		for i := range rows {
			rows[i].ThingID = to
		}
		return db.AddThingMarks(rows)
	}); err != nil {
		t.Fatal(err)
	}
}

// thingIDsOf gives the thing IDs of the rows, sorted, with no duplicate.
func thingIDsOf(rows []edb.ThingMark) []string {
	var ids []string
	for _, r := range rows {
		if !slices.Contains(ids, r.ThingID) {
			ids = append(ids, r.ThingID)
		}
	}
	return sorted(ids)
}

// TestAnIgnoreFollowsItsThingToANewID checks R537: a dry scan follows the
// rows in memory only, and a scan that saves stores the follow. A scan that
// keeps its state while notifications are off saves it too (R670).
func TestAnIgnoreFollowsItsThingToANewID(t *testing.T) {
	for _, tc := range []struct {
		name      string
		keepState bool
	}{
		{"a recording scan", false},
		{"a scan that keeps its state", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, repo, th := ignoredRepo(t, "pillow==9.5.0\n")
			const oldID = "repo|/old/place"
			renameThingMarks(t, o, th.ID, oldID)

			out := scanAt(t, o, 2, true)
			findingOf(t, out.Marked, "pillow")
			if hasRepoThing(t, out, repo) {
				t.Errorf("a dry scan lists the repo, want the ignore followed in memory")
			}
			if got := thingIDsOf(thingMarks(t, o)); !slices.Equal(got, []string{oldID}) {
				t.Errorf("after a dry scan the rows have IDs %v, want only %s", got, oldID)
			}

			saving := at(o, 3)
			saving.NoNotifyState, saving.KeepState = tc.keepState, tc.keepState
			out = mustRun(t, saving)
			findingOf(t, out.Marked, "pillow")
			if hasRepoThing(t, out, repo) {
				t.Errorf("the scan lists the repo, want it still ignored")
			}
			rows := thingMarks(t, o)
			if got := thingIDsOf(rows); !slices.Equal(got, []string{th.ID}) {
				t.Fatalf("after the scan the rows have IDs %v, want only %s", got, th.ID)
			}
			// The carried row keeps what the ignore stored, and its keys name
			// the finding that it hid under the new ID.
			pillow := findingOf(t, out.Marked, "pillow")
			r := rows[0]
			if len(rows) != 1 || r.FlawID != pillow.VulnID || r.Place != finding.MarkPlace(pillow) || r.Reason != ignoreReason ||
				!r.Date.Equal(testNow.Add(time.Hour)) || r.Tier != pillow.Tier || !slices.Equal(r.Keys, []string{pillow.Key}) {
				t.Errorf("carried rows = %+v, want one row of %s with the ignore's reason, date and tier and the key %s", rows, pillow.VulnID, pillow.Key)
			}
			var facts finding.Facts
			if err := json.Unmarshal(r.Facts, &facts); err != nil || !reflect.DeepEqual(facts, finding.FactsOf(pillow)) {
				t.Errorf("carried row facts = %s, want those of %s", r.Facts, pillow.Key)
			}
		})
	}
}

// TestShowAgainRemovesTheRowsThatADryScanFollowed is the defect I2 of the
// final review of the popover redesign: after a dry scan followed the rows
// of an old thing ID in memory (R537), Show again named the new ID, removed
// no row, and the next dry scan hid the thing again. With notifications off
// every scan of the app is dry (R180), so the thing never came back.
func TestShowAgainRemovesTheRowsThatADryScanFollowed(t *testing.T) {
	o, repo, th := ignoredRepo(t, "pillow==9.5.0\n")
	const oldID = "repo|/old/place"
	renameThingMarks(t, o, th.ID, oldID)
	out := scanAt(t, o, 2, true)
	if hasRepoThing(t, out, repo) {
		t.Fatal("the dry scan lists the repo, want it hidden by the followed rows")
	}
	if !strings.Contains(string(out.Ignored), th.ID) {
		t.Fatalf("ignored = %s, want %s", out.Ignored, th.ID)
	}
	if err := UnignoreThing(at(o, 3), th.ID, true); err != nil {
		t.Fatal(err)
	}
	out = scanAt(t, o, 4, true)
	if !hasRepoThing(t, out, repo) {
		t.Errorf("after Show again the dry scan still hides the repo; rows %v", thingIDsOf(thingMarks(t, o)))
	}
}

// A thing mark row that cannot be read hides nothing: the thing shows
// (doubt shows the thing) and the scan says so in an error line, in place
// of failing every scan.
func TestAThingMarkThatCannotBeReadShowsTheThing(t *testing.T) {
	o, repo, _ := ignoredRepo(t, "pillow==9.5.0\n")
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE thing_marks SET keys = '{not json'`); err != nil {
		t.Fatal(err)
	}
	clean := scanAt(t, o, 2, true)
	if !hasRepoThing(t, clean, repo) {
		t.Errorf("things do not list the repo whose ignore cannot be read")
	}
	if len(clean.Errors) == 0 {
		t.Errorf("errors = %v, want a line about the row", clean.Errors)
	}
}

func TestARecordingScanRefreshesTheKeysOfAThingMark(t *testing.T) {
	o, repo, th := ignoredRepo(t, "pillow==9.5.0\n")
	writeRequirements(t, repo, "pillow==9.6.0\n")

	scanAt(t, o, 2, true)
	rows := thingMarks(t, o)
	if len(rows) != 1 || !slices.Equal(rows[0].Keys, th.FindingKeys) {
		t.Fatalf("after a dry scan rows = %+v, want one row with the old keys %v", rows, th.FindingKeys)
	}

	out := scanAt(t, o, 3, false)
	pillow := findingOf(t, out.Marked, "pillow")
	rows = thingMarks(t, o)
	if len(rows) != 1 || !slices.Equal(rows[0].Keys, []string{pillow.Key}) {
		t.Errorf("after a recording scan rows = %+v, want one row with only the new key %s", rows, pillow.Key)
	}
}

func TestTheSummaryCountsAFindingThatLeftAnIgnoredThing(t *testing.T) {
	a, b := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writeRequirements(t, a, "requests==2.31.0\n")
	writeRequirements(t, b, "pillow==9.5.0\n")
	o := tomorrowOptions(t, a, b)
	out := scanAt(t, o, 1, true)
	ignored := repoThing(t, out, a)
	ignoreAt(t, o, 1, ignored.ID)
	// A row of the ignored repo for the pillow finding, as if pillow was in
	// that repo at the ignore and then moved to another thing ID with the
	// same key (R458 keeps the keys when the group changes). The ignored
	// repo keeps its requests finding, so it is no orphan in the scan.
	pillow := findingOf(t, out.Findings, "pillow")
	facts, err := json.Marshal(finding.FactsOf(pillow))
	if err != nil {
		t.Fatal(err)
	}
	if err := withDB(o, func(db *edb.DB) error {
		return db.AddThingMarks([]edb.ThingMark{{
			ThingID: ignored.ID, FlawID: pillow.VulnID, Place: finding.MarkPlace(pillow), Reason: ignoreReason,
			Date: testNow, Tier: pillow.Tier, Facts: facts, Keys: []string{pillow.Key},
		}})
	}); err != nil {
		t.Fatal(err)
	}

	out = scanAt(t, o, 2, false)
	if !slices.Contains(repoThing(t, out, b).FindingKeys, pillow.Key) {
		t.Fatalf("the scan does not show %s in its own repo", pillow.Key)
	}
	// Pillow alerted in that scan, so it is no new item (ruling R75); it
	// still counts as open while the scan shows it.
	s, err := Summary(o, false, testNow.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if s.Open != 1 {
		t.Errorf("summary has %d open, want the pillow finding that the scan shows", s.Open)
	}
}

// outIgnored reads the ignored things of an output.
func outIgnored(t *testing.T, out finding.Output) []things.Ignored {
	t.Helper()
	var ignored []things.Ignored
	if err := json.Unmarshal(out.Ignored, &ignored); err != nil {
		t.Fatal(err)
	}
	return ignored
}

func TestTheOutputListsTheIgnoredThing(t *testing.T) {
	o, repo, th := ignoredRepo(t, "pillow==9.5.0\n")
	ignored := outIgnored(t, scanAt(t, o, 2, false))
	if len(ignored) != 1 {
		t.Fatalf("ignored = %+v, want the one repo", ignored)
	}
	got := ignored[0]
	if got.ID != th.ID || got.Kind != things.KindRepo || got.Location != repo || got.When != th.When || got.ByAgent {
		t.Errorf("ignored = %+v, want the repo thing %+v", got, th)
	}
	if want := at(o, 1).Now(); !got.IgnoredAt.Equal(want) {
		t.Errorf("ignored_at = %v, want the ignore time %v", got.IgnoredAt, want)
	}
	// A new flaw brings the thing back, so it leaves the ignored list.
	writeRequirements(t, repo, "pillow==9.5.0\nrequests==2.31.0\n")
	if got := outIgnored(t, scanAt(t, o, 3, false)); len(got) != 0 {
		t.Errorf("ignored = %+v, want none after a new flaw", got)
	}
}

// oldThingMarks writes, as a build before the Docker group did, one thing
// mark row under thingID for each finding: its flaw, the place that place
// gives and its key.
func oldThingMarks(t *testing.T, o Options, thingID string, fs []finding.Finding, place func(finding.Finding) string) {
	t.Helper()
	var rows []edb.ThingMark
	for _, f := range fs {
		facts, err := json.Marshal(finding.FactsOf(f))
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, edb.ThingMark{
			ThingID: thingID, FlawID: f.VulnID, Place: place(f), Reason: ignoreReason,
			Date: testNow, Tier: f.Tier, Facts: facts, Keys: []string{f.Key},
		})
	}
	if err := withDB(o, func(db *edb.DB) error { return db.AddThingMarks(rows) }); err != nil {
		t.Fatal(err)
	}
}

// ignoredIDs gives the IDs and kinds of the ignored things of an output.
func ignoredIDs(t *testing.T, out finding.Output) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, ig := range outIgnored(t, out) {
		got[ig.ID] = ig.Kind
	}
	return got
}

func TestIgnoreActsOnOneEntryAndRefusesTheGroup(t *testing.T) {
	o, _, _ := groupMac(t)
	list, _, _ := outThings(t, scanAt(t, o, 1, true))
	web := entryWithID(t, list, "docker|containers|web:1")
	unused := entryWithID(t, list, "docker|unused")
	if len(unused.FindingKeys) < 2 {
		t.Fatalf("unused keys = %v, want two", unused.FindingKeys)
	}

	until := testNow.Add(3 * time.Hour)
	for name, err := range map[string]error{
		"ignore":    IgnoreThing(at(o, 1), things.GroupID, ignoreReason, nil, false),
		"show":      UnignoreThing(at(o, 1), things.GroupID, false),
		"tomorrow":  Tomorrow(at(o, 1), things.GroupID, until),
		"changed":   IgnoreThing(at(o, 1), unused.ID, ignoreReason, unused.FindingKeys[1:], true),
		"an entry":  IgnoreThing(at(o, 1), web.ID, ignoreReason, web.FindingKeys, true),
		"put aside": Tomorrow(at(o, 1), unused.ID, until),
	} {
		want := map[string]error{"ignore": ErrBadOptions, "show": ErrBadOptions, "tomorrow": ErrBadOptions, "changed": ErrThingChanged}[name]
		if !errors.Is(err, want) || want == nil && err != nil {
			t.Errorf("%s: err = %v, want %v", name, err, want)
		}
	}
	if rows := thingMarks(t, o); slices.ContainsFunc(rows, func(m edb.ThingMark) bool { return m.ThingID != web.ID }) {
		t.Errorf("thing marks = %+v, want rows of %s only", rows, web.ID)
	}

	out := scanAt(t, o, 2, true)
	if got := ignoredIDs(t, out); got[web.ID] != things.KindDockerEntry {
		t.Errorf("ignored = %v, want %s as a docker_entry", got, web.ID)
	}
	all, group := outGroup(t, out)
	if group == nil {
		t.Fatalf("things = %v, want the group with its other entries", thingIDs(all))
	}
	flat := thingIDs(things.Flatten(all))
	if slices.Contains(flat, web.ID) || !slices.Contains(flat, unused.ID) || len(flat) != len(list)-1 {
		t.Errorf("entries = %v, want every entry of %v but %s", flat, thingIDs(list), web.ID)
	}
	if kept := entryWithID(t, things.Flatten(all), unused.ID); kept.TomorrowUntil == nil {
		t.Errorf("entry %s = %+v, want it put aside until tomorrow", unused.ID, kept)
	}
}

// TestIgnoreHidesOnlyTheFlawsOfOneEntry is Review Focus 4: an ignore of the
// pull entry of an image that has a flaw with a fix and a flaw with no fix
// hides only the fixed flaw; the no-fix entry stays, and the same fixed flaw
// in a new image shows.
func TestIgnoreHidesOnlyTheFlawsOfOneEntry(t *testing.T) {
	root := resolved(t, t.TempDir())
	repo := filepath.Join(root, "app")
	writeFile(t, filepath.Join(repo, "Dockerfile"), "FROM base:1\n")
	base, baseDir := dockerImage("base:1", filepath.Join(root, "base"))
	writeDebianPackages(t, baseDir, true)
	d := &fakeDocker{images: []docker.Image{base}, fs: map[string]string{base.ID: baseDir}}
	o := tomorrowOptions(t, repo)
	o.Docker = d.connect

	list, _, _ := outThings(t, scanAt(t, o, 1, true))
	pull := entryWithID(t, list, "docker|from|"+filepath.Join(repo, "Dockerfile")+"|0|base|pull")
	noFix := entryWithID(t, list, "docker|no_fix|Debian|glibc")
	if err := IgnoreThing(at(o, 1), pull.ID, ignoreReason, pull.FindingKeys, true); err != nil {
		t.Fatal(err)
	}

	other, otherDir := dockerImage("other:1", filepath.Join(root, "other"))
	writeDebianPackages(t, otherDir, false)
	d.images = append(d.images, other)
	d.fs[other.ID] = otherDir
	d.containers = []docker.Container{{Name: "other", State: "running", ImageRef: "other:1", ImageID: other.ID}}
	out := scanAt(t, o, 2, true)
	flat, _, _ := outThings(t, out)
	if got := thingIDs(flat); slices.Contains(got, pull.ID) || !slices.Contains(got, noFix.ID) {
		t.Errorf("entries = %v, want %s hidden and %s shown", got, pull.ID, noFix.ID)
	}
	if got := entryWithID(t, flat, noFix.ID).FindingKeys; !slices.Equal(got, noFix.FindingKeys) {
		t.Errorf("no fix keys = %v, want %v", got, noFix.FindingKeys)
	}
	shown := entryWithID(t, flat, "docker|containers|other:1")
	var flaws []string
	for _, fl := range shown.FlawList {
		flaws = append(flaws, fl.ID)
	}
	for _, fl := range pull.FlawList {
		if !slices.Contains(flaws, fl.ID) {
			t.Errorf("flaws of the new image = %v, want %s shown there too", flaws, fl.ID)
		}
	}
	if got := keysOf(out.Marked); !slices.Equal(sorted(got), pull.FindingKeys) {
		t.Errorf("marked = %v, want only the keys of the pull entry %v", got, pull.FindingKeys)
	}
}

// TestAnOldImageIgnoreShowsTheImageAgainOnce checks R566 and R567: the
// thing marks of an image thing of an older build have a place with no image
// name, so after the update they hide nothing and the image's entries show.
func TestAnOldImageIgnoreShowsTheImageAgainOnce(t *testing.T) {
	d := workerDocker(alpineImage(t), docker.Container{Name: "worker", State: "running", ImageRef: "worker:1", ImageID: "sha256:w"})
	o := tomorrowOptions(t)
	o.Docker = d.connect
	first := scanAt(t, o, 1, true)
	musl := muslFinding(t, first)
	oldPlace := func(f finding.Finding) string {
		return strings.Join([]string{f.Kind, f.Component.Ecosystem, f.Component.Name}, "|")
	}
	oldThingMarks(t, o, "image|worker:1", []finding.Finding{musl}, oldPlace)

	out := scanAt(t, o, 2, false)
	if len(out.Marked) != 0 {
		t.Errorf("marked = %v, want none: the old rows hold no image name", keysOf(out.Marked))
	}
	flat, _, _ := outThings(t, out)
	if e := entryWithID(t, flat, "docker|containers|worker:1"); !slices.Contains(e.FindingKeys, musl.Key) {
		t.Errorf("entry = %+v, want it with the musl finding", e)
	}
}

// TestADockerfileOnlyRepoIgnoreFollowsToItsTagEntries checks R566: the rows
// of an ignored repo whose only findings were base images follow to each
// tag entry whose keys they hold, and still hide its flaw.
func TestADockerfileOnlyRepoIgnoreFollowsToItsTagEntries(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeFile(t, filepath.Join(repo, "Dockerfile"), "FROM node:16\n")
	writeFile(t, filepath.Join(repo, "api", "Dockerfile"), "FROM debian:10\n")
	o := tomorrowOptions(t, repo)
	first := scanAt(t, o, 1, true)
	var bases []finding.Finding
	for _, f := range first.Findings {
		if f.Component.Kind == inventory.KindBaseImage {
			bases = append(bases, f)
		}
	}
	if len(bases) != 2 {
		t.Fatalf("base image findings = %v, want two", keysOf(bases))
	}
	oldThingMarks(t, o, "repo|"+repo, bases, finding.MarkPlace)

	out := scanAt(t, o, 2, false)
	if got := sorted(keysOf(out.Marked)); !slices.Equal(got, sorted(keysOf(bases))) {
		t.Errorf("marked = %v, want both base image findings", got)
	}
	ignored := ignoredIDs(t, out)
	var want []string
	for _, f := range bases {
		id, _, _ := things.IDOf(f)
		want = append(want, id)
		if ignored[id] != things.KindDockerEntry {
			t.Errorf("ignored = %v, want the tag entry %s", ignored, id)
		}
	}
	var rowIDs []string
	for _, m := range thingMarks(t, o) {
		rowIDs = append(rowIDs, m.ThingID)
	}
	// Each entry gets a copy of every row of the repo (R537); a row whose
	// place is the other Dockerfile hides nothing there.
	if got := slices.Compact(sorted(rowIDs)); !slices.Equal(got, sorted(want)) {
		t.Errorf("rows are under %v, want the tag entries %v", got, want)
	}
}

// TestARepoIgnoreStaysOnItsCodeFlaws checks R566: a repo that keeps code
// findings is no orphan, so its rows stay on it and hide its code flaws,
// while its old Dockerfile flaw shows again in the group.
func TestARepoIgnoreStaysOnItsCodeFlaws(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeRequirements(t, repo, "pillow==9.5.0\n")
	writeFile(t, filepath.Join(repo, "Dockerfile"), "FROM node:16\n")
	o := tomorrowOptions(t, repo)
	first := scanAt(t, o, 1, true)
	pillow := findingOf(t, first.Findings, "pillow")
	base := findingOf(t, first.Findings, "node")
	oldThingMarks(t, o, "repo|"+repo, []finding.Finding{pillow, base}, finding.MarkPlace)

	out := scanAt(t, o, 2, false)
	if got := keysOf(out.Marked); !slices.Equal(got, []string{pillow.Key}) {
		t.Errorf("marked = %v, want only the code flaw %s", got, pillow.Key)
	}
	_, group := outGroup(t, out)
	if group == nil || !slices.Contains(group.FindingKeys, base.Key) {
		t.Errorf("group = %+v, want it with the Dockerfile flaw", group)
	}
	for _, m := range thingMarks(t, o) {
		if m.ThingID != "repo|"+repo {
			t.Errorf("row %+v moved, want every row on the repo", m)
		}
	}
}

// TestShowAgainOfATagEntryRemovesTheRowsThatADryScanFollowed checks R577 for
// an entry: with notifications off every scan is dry and leaves the rows of
// the old repo thing in place, so Show again of the tag entry must remove
// them too, or the next scan would follow them again and hide the entry.
func TestShowAgainOfATagEntryRemovesTheRowsThatADryScanFollowed(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeFile(t, filepath.Join(repo, "Dockerfile"), "FROM node:16\n")
	o := tomorrowOptions(t, repo)
	base := findingOf(t, scanAt(t, o, 1, true).Findings, "node")
	oldThingMarks(t, o, "repo|"+repo, []finding.Finding{base}, finding.MarkPlace)
	if got := keysOf(scanAt(t, o, 2, true).Marked); !slices.Equal(got, []string{base.Key}) {
		t.Fatalf("marked = %v, want the base image finding hidden by the followed rows", got)
	}
	id, _, _ := things.IDOf(base)
	if err := UnignoreThing(at(o, 2), id, false); err != nil {
		t.Fatal(err)
	}
	out := scanAt(t, o, 3, true)
	if len(out.Marked) != 0 {
		t.Errorf("marked = %v, want none after Show again", keysOf(out.Marked))
	}
	flat, _, _ := outThings(t, out)
	entryWithID(t, flat, id)
}

// TestIgnoreAfterACheckComparesTheKeysOfTheCheck checks why a check merges
// into the saved scan (spec 6): Ignore compares the keys that the person saw
// with the saved scan (R538), and after a check the person saw the thing as
// the check found it.
func TestIgnoreAfterACheckComparesTheKeysOfTheCheck(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeRequirements(t, repo, "pillow==9.5.0\n")
	o := tomorrowOptions(t, repo)
	whole := repoThing(t, scanAt(t, o, 1, false), repo)
	writeRequirements(t, repo, "pillow==9.5.0\nrequests==2.31.0\n")
	checked := repoThing(t, checkArea(t, o, 2, AreaCode), repo)
	if len(checked.FindingKeys) != len(whole.FindingKeys)+1 {
		t.Fatalf("finding keys after the check = %v, want the one of the whole scan %v and one more", checked.FindingKeys, whole.FindingKeys)
	}

	if err := IgnoreThing(at(o, 3), whole.ID, ignoreReason, whole.FindingKeys, true); !errors.Is(err, ErrThingChanged) {
		t.Fatalf("IgnoreThing with the keys of the whole scan = %v, want ErrThingChanged", err)
	}
	if rows := thingMarks(t, o); len(rows) != 0 {
		t.Fatalf("a refused ignore wrote the rows %+v", rows)
	}
	if err := IgnoreThing(at(o, 3), checked.ID, ignoreReason, checked.FindingKeys, true); err != nil {
		t.Fatalf("IgnoreThing with the keys of the check = %v, want no error", err)
	}
	var hid []string
	for _, r := range thingMarks(t, o) {
		hid = append(hid, r.Keys...)
	}
	if !slices.Equal(sorted(hid), sorted(checked.FindingKeys)) {
		t.Errorf("rows hide %v, want the keys of the check %v", hid, checked.FindingKeys)
	}
}
