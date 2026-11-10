package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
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

// ignoreAt ignores a thing at testNow plus h hours.
func ignoreAt(t *testing.T, o Options, h int, id string) {
	t.Helper()
	if err := IgnoreThing(at(o, h), id, ignoreReason); err != nil {
		t.Fatalf("IgnoreThing: %v", err)
	}
}

// thingMarks reads the stored thing marks.
func thingMarks(t *testing.T, o Options) []edb.ThingMark {
	t.Helper()
	var rows []edb.ThingMark
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		rows, err = db.ThingMarks()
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

func TestIgnoreRefusesAThingThatIsNotInTheLastScan(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writePillow(t, repo)
	o := tomorrowOptions(t, repo)
	scanAt(t, o, 1, true)
	if err := IgnoreThing(o, "repo|/nowhere", ignoreReason); !errors.Is(err, ErrBadOptions) {
		t.Errorf("IgnoreThing = %v, want ErrBadOptions", err)
	}
	if rows := thingMarks(t, o); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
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
		if r.FlawID != f.VulnID || r.Place != finding.LockPlace(f.Component) {
			t.Errorf("row %+v, want flaw %s in place %s", r, f.VulnID, finding.LockPlace(f.Component))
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
