package match

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// lodashRecord is a record of an npm package with one range per pair of
// introduced and fixed versions.
func lodashRecord(id string, pairs ...[2]string) feed.Record {
	var events []feed.Event
	var fixes []string
	for _, p := range pairs {
		events = append(events, intro(p[0]))
		if p[1] != "" {
			events = append(events, fixed(p[1]))
			fixes = append(fixes, p[1])
		}
	}
	return feed.Record{ID: id, Kind: feed.KindVuln, Affected: []feed.Affected{{
		Ecosystem: "npm", Package: "lodash",
		Ranges: []feed.Range{rng("SEMVER", events...)},
		Action: feed.Action{Type: feed.ActionBumpDependency, FixedVersions: fixes},
	}}}
}

// targetOf stores the records in a test database, matches lodash at the
// installed version and gives the match of the record named id.
func targetOf(t *testing.T, installed, id string, recs ...feed.Record) Match {
	t.Helper()
	db, err := edb.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var es []feed.Entry
	for i := range recs {
		es = append(es, feed.Entry{Op: feed.OpPut, ID: recs[i].ID, Vuln: &recs[i]})
	}
	if _, err := db.ApplyShard("npm", true, 1, func(fn func(feed.Entry) error) error {
		for _, e := range es {
			if err := fn(e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ms, err := MatchAll(db, []inventory.Component{pkg("npm", "lodash", installed)})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Record.ID == id {
			return m
		}
	}
	t.Fatalf("no match for %s in %v", id, outcomes(ms))
	return Match{}
}

func TestTheFixTargetMovesPastAVersionWithAFlawOfItsOwn(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	b := lodashRecord("B", [2]string{"4.17.23", "4.18.1"})
	m := targetOf(t, "4.17.21", "A", a, b)
	if m.Target == nil || m.Target.From != "4.18.0" || m.Target.Version != "4.18.1" || len(m.Target.StillHas) != 0 {
		t.Fatalf("target = %+v, want 4.18.0 moved to 4.18.1", m.Target)
	}
	if want := []TargetHit{{Version: "4.18.0", IDs: []string{"B"}}}; !slices.EqualFunc(m.Target.Passed, want, func(x, y TargetHit) bool { return x.Version == y.Version && slices.Equal(x.IDs, y.IDs) }) {
		t.Errorf("passed = %+v, want %+v", m.Target.Passed, want)
	}
	fix := ChooseFix("npm", m.Version, m.Affected.Action.FixedVersions).WithTarget(m.Target)
	if fix.Version != "4.18.1" || fix.Lowest != "4.18.0" || fix.OwnVersion() != "4.18.0" {
		t.Errorf("fix = %+v, want version 4.18.1 and lowest 4.18.0", fix)
	}
	// A copy that B affects has its fix at 4.18.1 and needs no move.
	if mb := targetOf(t, "4.17.24", "B", a, b); mb.Target != nil {
		t.Errorf("target of B = %+v, want none", mb.Target)
	}
}

func TestTheFixTargetFollowsAChainOfTwoMoves(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	b := lodashRecord("B", [2]string{"4.17.23", "4.18.1"})
	c := lodashRecord("C", [2]string{"4.18.1", "4.18.2"})
	m := targetOf(t, "4.17.21", "A", a, b, c)
	if m.Target == nil || m.Target.Version != "4.18.2" || len(m.Target.Passed) != 2 {
		t.Fatalf("target = %+v, want 4.18.2 after two moves", m.Target)
	}
}

func TestTheFixTargetStaysAtTheFixWhenTheWalkGetsStuckAndNamesWhatItHas(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	b := lodashRecord("B", [2]string{"4.17.23", "4.18.1"})
	// C has no fix at all, and a fix of D lies in the next major only.
	c := lodashRecord("C", [2]string{"4.18.1", ""})
	d := lodashRecord("D", [2]string{"4.18.1", "5.0.0"})
	m := targetOf(t, "4.17.21", "A", a, b, c, d)
	// 4.18.1 has a flaw with no fix, 4.18.0 has one with a fix: the walk
	// does not trade the second for the first.
	if m.Target == nil || m.Target.Version != "4.18.0" || !slices.Equal(m.Target.StillHas, []string{"B"}) {
		t.Fatalf("target = %+v, want 4.18.0 that still has B", m.Target)
	}
	if m.Target.Blocked == nil || m.Target.Blocked.Version != "4.18.1" || !slices.Equal(m.Target.Blocked.IDs, []string{"C", "D"}) {
		t.Errorf("blocked = %+v, want 4.18.1 with C and D", m.Target.Blocked)
	}
	fix := ChooseFix("npm", m.Version, m.Affected.Action.FixedVersions).WithTarget(m.Target)
	if fix.Version != "4.18.0" || fix.Lowest != "" || !slices.Equal(fix.StillHas, []string{"B"}) {
		t.Errorf("fix = %+v", fix)
	}
	// With the first target already stuck, the version stays the fix of the record.
	e := lodashRecord("E", [2]string{"4.18.0", ""})
	m = targetOf(t, "4.17.21", "A", a, e)
	if m.Target == nil || m.Target.Version != "4.18.0" || !slices.Equal(m.Target.StillHas, []string{"E"}) {
		t.Errorf("target = %+v, want 4.18.0 that still has E", m.Target)
	}
}

func TestTheFixTargetNeverMovesToAVersionThatAMaliciousRecordHits(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	b := lodashRecord("B", [2]string{"4.17.23", "4.18.1"})
	mal := feed.Record{ID: "MAL-1", Kind: feed.KindMalicious, Affected: []feed.Affected{{
		Ecosystem: "npm", Package: "lodash", Versions: []string{"4.18.1"},
	}}}
	m := targetOf(t, "4.17.21", "A", a, b, mal)
	if m.Target == nil || m.Target.Version != "4.18.0" || !slices.Equal(m.Target.StillHas, []string{"B"}) {
		t.Fatalf("target = %+v, want 4.18.0 that still has B, never 4.18.1", m.Target)
	}
	if len(m.Target.Passed) != 0 {
		t.Errorf("passed = %+v, want none: the walk did not leave 4.18.0", m.Target.Passed)
	}
}

func TestADoubtfulRecordDoesNotMoveTheFixTarget(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	hint := lodashRecord("H", [2]string{"4.17.23", "4.18.1"})
	hint.ConfidenceHints = []string{hintMappingNotExact}
	inverted := lodashRecord("I", [2]string{"4.17.23", "4.18.1"})
	inverted.Affected[0].Ranges = []feed.Range{rng("SEMVER", intro("4.20"), fixed("4.18.1"))}
	noRange := lodashRecord("N")
	noRange.Affected[0].Ranges = nil
	for name, other := range map[string]feed.Record{"a hint": hint, "an inverted range": inverted, "no range": noRange} {
		t.Run(name, func(t *testing.T) {
			if m := targetOf(t, "4.17.21", "A", a, other); m.Target != nil {
				t.Errorf("target = %+v, want none: %s proves nothing about 4.18.0", m.Target, name)
			}
		})
	}
}

func TestTheFixTargetStaysInTheLineOfTheFix(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	// B affects 4.18.0 and is fixed only in 5.0.0.
	b := lodashRecord("B", [2]string{"4.17.23", "5.0.0"})
	m := targetOf(t, "4.17.21", "A", a, b)
	if m.Target == nil || m.Target.Version != "4.18.0" || !slices.Equal(m.Target.StillHas, []string{"B"}) {
		t.Errorf("target = %+v, want 4.18.0 that still has B", m.Target)
	}
}

func TestTheFixTargetStopsAtTheLimitOfMoves(t *testing.T) {
	recs := []feed.Record{lodashRecord("A", [2]string{"0", "4.18.0"})}
	for i := 0; i < maxTargetMoves+2; i++ {
		recs = append(recs, lodashRecord("R"+string(rune('a'+i)), [2]string{"4.18." + itoa(i), "4.18." + itoa(i+1)}))
	}
	m := targetOf(t, "4.17.21", "A", recs...)
	if m.Target == nil || len(m.Target.Passed) != maxTargetMoves || len(m.Target.StillHas) == 0 {
		t.Fatalf("target = %+v, want %d moves and a record that is still there", m.Target, maxTargetMoves)
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestTheFixTargetIsLeftAloneWhereTheWalkDoesNotApply(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	b := lodashRecord("B", [2]string{"4.17.23", "4.18.1"})
	// A malicious record, an unknown fix and a formula keep what ChooseFix says.
	mal := a
	mal.ID, mal.Kind = "M", feed.KindMalicious
	c := pkg("npm", "lodash", "4.17.21")
	for name, tc := range map[string]struct {
		comp inventory.Component
		m    Match
	}{
		"a malicious record": {c, Match{Component: c, Record: mal, Affected: mal.Affected[0], Version: "4.17.21"}},
		"a formula": {inventory.Component{Kind: inventory.KindFormula, Ecosystem: "npm", Name: "lodash", Version: "4.17.21"},
			Match{Record: a, Affected: a.Affected[0], Version: "4.17.21"}},
		"no fix above the version": {c, Match{Component: c, Record: a, Affected: a.Affected[0], Version: "4.18.5"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := targetFor(tc.comp, tc.m, []feed.Record{a, b, mal}); got != nil {
				t.Errorf("target = %+v, want none", got)
			}
		})
	}
}

// TestDoubtAtSaysWhenARecordMayAffectAVersionWithoutProof checks each branch
// of DoubtAt (ruling R719): a record that ProvenAt leaves out because of a
// doubt must still keep the words "Flare did not check", and a record that
// does not affect the version gives no doubt.
func TestDoubtAtSaysWhenARecordMayAffectAVersionWithoutProof(t *testing.T) {
	c := inventory.Component{Ecosystem: "npm", Name: "lodash", Version: "4.17.20"}
	hinted := lodashRecord("H-1", [2]string{"4.17.0", "4.17.30"})
	hinted.ConfidenceHints = []string{"version_unclear"}
	hintedMiss := lodashRecord("H-2", [2]string{"4.17.0", "4.17.21"})
	hintedMiss.ConfidenceHints = []string{"version_unclear"}
	noRange := feed.Record{ID: "N-1", Kind: feed.KindVuln, Affected: []feed.Affected{{Ecosystem: "npm", Package: "lodash"}}}
	notComparable := feed.Record{ID: "C-1", Kind: feed.KindVuln, Affected: []feed.Affected{{Ecosystem: "npm", Package: "lodash",
		Ranges: []feed.Range{rng("SEMVER", intro("0"), fixed("not-a-version"))}}}}
	inverted := feed.Record{ID: "I-1", Kind: feed.KindVuln, Affected: []feed.Affected{{Ecosystem: "npm", Package: "lodash",
		Ranges: []feed.Range{rng("SEMVER", intro("4.17.30"), fixed("4.17.10"))}}}}
	gitName := lodashRecord("G-1", [2]string{"4.17.0", "4.17.21"})
	gitName.Affected[0].Versions = []string{"ciflow/slow/a837609"}
	tests := []struct {
		name string
		rec  feed.Record
		want bool
	}{
		{"a record with a confidence hint that affects the version", hinted, true},
		{"a listed Git name beside a range that misses is no doubt", gitName, false},
		{"a record with a confidence hint that does not affect the version", hintedMiss, false},
		{"an entry with no range and no versions", noRange, true},
		{"a range that cannot compare the version", notComparable, true},
		{"an inverted range", inverted, true},
		{"a proven record is no doubt", lodashRecord("P-1", [2]string{"4.17.0", "4.17.30"}), false},
		{"a record that does not affect the version", lodashRecord("M-1", [2]string{"4.17.0", "4.17.21"}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DoubtAt(c, []feed.Record{tt.rec}, "4.17.25"); got != tt.want {
				t.Errorf("DoubtAt = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTheFixTargetWalkReadsAnESRFixedValue(t *testing.T) {
	a := lodashRecord("A", [2]string{"0", "4.18.0"})
	b := lodashRecord("B", [2]string{"4.17.23", "ESR4.18.1"})
	m := targetOf(t, "4.17.21", "A", a, b)
	if m.Target == nil || m.Target.Version != "4.18.1" || len(m.Target.StillHas) != 0 {
		t.Fatalf("target = %+v, want 4.18.0 moved to 4.18.1", m.Target)
	}
}
