package edb

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func tm(thing, flaw, place string, keys ...string) ThingMark {
	return ThingMark{ThingID: thing, FlawID: flaw, Place: place, Reason: "Ignored in the Flare app on 10 Nov 2026",
		Date: time.Date(2026, 11, 10, 9, 0, 0, 123, time.UTC), Tier: "top",
		Facts: json.RawMessage(`{"severity":"high"}`), Keys: keys}
}

func TestThingMarksRoundTrip(t *testing.T) {
	d := openTemp(t)
	// Added out of order, with two places of one thing and flaw.
	in := []ThingMark{
		tm("repo|b", "CVE-1", "r:a.lock", "k3"),
		tm("repo|a", "CVE-2", "", "k2"),
		tm("repo|a", "CVE-1", "r:z.lock", "k1b"),
		tm("repo|a", "CVE-1", "r:a.lock", "k1a", "k1c"),
	}
	if err := d.AddThingMarks(in); err != nil {
		t.Fatal(err)
	}
	got, bad, err := d.ThingMarks()
	if err != nil || len(bad) != 0 {
		t.Fatal(err, bad)
	}
	want := []ThingMark{in[3], in[2], in[1], in[0]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ThingMarks = %+v, want %+v (ordered by thing, flaw, place)", got, want)
	}
}

// A row that cannot be read is left out with its own error, and the other
// rows still come back, so one damaged row hides nothing and stops no scan.
func TestAThingMarkThatCannotBeReadIsLeftOut(t *testing.T) {
	tests := []struct{ name, column, value string }{
		{"a bad date", "date", "not a date"},
		{"bad keys", "keys", "{not json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			if err := d.AddThingMarks([]ThingMark{tm("a", "CVE-1", "", "k1"), tm("b", "CVE-2", "", "k2")}); err != nil {
				t.Fatal(err)
			}
			if _, err := d.db.Exec(`UPDATE thing_marks SET `+tc.column+` = ? WHERE thing_id = 'a'`, tc.value); err != nil {
				t.Fatal(err)
			}
			got, bad, err := d.ThingMarks()
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].ThingID != "b" || len(bad) != 1 {
				t.Errorf("ThingMarks = %+v with %d bad, want only b and one bad row", got, len(bad))
			}
		})
	}
}

func TestAddThingMarksReplacesTheSameFlawAndPlace(t *testing.T) {
	d := openTemp(t)
	if err := d.AddThingMarks([]ThingMark{tm("t", "CVE-1", "p", "old"), tm("t", "CVE-1", "q", "other")}); err != nil {
		t.Fatal(err)
	}
	if err := d.AddThingMarks([]ThingMark{tm("t", "CVE-1", "p", "new")}); err != nil {
		t.Fatal(err)
	}
	got, _, _ := d.ThingMarks()
	if len(got) != 2 || !reflect.DeepEqual(got[0].Keys, []string{"new"}) || !reflect.DeepEqual(got[1].Keys, []string{"other"}) {
		t.Fatalf("ThingMarks = %+v, want the p row replaced and the q row kept", got)
	}
}

func TestDeleteThingMarksLeavesOtherThings(t *testing.T) {
	d := openTemp(t)
	if err := d.AddThingMarks([]ThingMark{tm("a", "CVE-1", ""), tm("a", "CVE-2", ""), tm("b", "CVE-1", "")}); err != nil {
		t.Fatal(err)
	}
	n, err := d.DeleteThingMarks("a")
	if err != nil || n != 2 {
		t.Fatalf("DeleteThingMarks = %d, %v; want 2", n, err)
	}
	got, _, _ := d.ThingMarks()
	if len(got) != 1 || got[0].ThingID != "b" {
		t.Fatalf("ThingMarks = %+v, want only b", got)
	}
	if n, err := d.DeleteThingMarks("none"); err != nil || n != 0 {
		t.Fatalf("DeleteThingMarks of a missing thing = %d, %v; want 0 and no error", n, err)
	}
}

func TestUpdateThingMarksMovesAndRefreshesInOneStep(t *testing.T) {
	type row struct{ thing, flaw, place string }
	rowsOf := func(ms []ThingMark) []row {
		var r []row
		for _, m := range ms {
			r = append(r, row{m.ThingID, m.FlawID, m.Place})
		}
		return r
	}
	tests := []struct {
		name  string
		seed  []ThingMark
		carry map[string]string
		keys  map[ThingFlaw][]string
		want  []row
	}{
		{"a carry copies and deletes the old rows",
			[]ThingMark{tm("old", "CVE-1", "p"), tm("old", "CVE-2", "")},
			map[string]string{"new": "old"}, nil,
			[]row{{"new", "CVE-1", "p"}, {"new", "CVE-2", ""}}},
		{"a new ID with rows of its own keeps them and the old rows stay",
			[]ThingMark{tm("old", "CVE-1", ""), tm("new", "CVE-9", "")},
			map[string]string{"new": "old"}, nil,
			[]row{{"new", "CVE-9", ""}, {"old", "CVE-1", ""}}},
		{"two new IDs from one old ID both get copies",
			[]ThingMark{tm("old", "CVE-1", "")},
			map[string]string{"n1": "old", "n2": "old"}, nil,
			[]row{{"n1", "CVE-1", ""}, {"n2", "CVE-1", ""}}},
		{"keys of a named row change and others stay",
			[]ThingMark{tm("a", "CVE-1", "p", "x"), tm("a", "CVE-1", "q", "y")},
			nil, map[ThingFlaw][]string{{"a", "CVE-1", "p"}: {"z1", "z2"}},
			[]row{{"a", "CVE-1", "p"}, {"a", "CVE-1", "q"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			if err := d.AddThingMarks(tc.seed); err != nil {
				t.Fatal(err)
			}
			if err := d.UpdateThingMarks(tc.carry, tc.keys); err != nil {
				t.Fatal(err)
			}
			got, _, _ := d.ThingMarks()
			if !reflect.DeepEqual(rowsOf(got), tc.want) {
				t.Fatalf("rows = %v, want %v", rowsOf(got), tc.want)
			}
			for _, m := range got {
				if k, ok := tc.keys[ThingFlaw{m.ThingID, m.FlawID, m.Place}]; ok && !reflect.DeepEqual(m.Keys, k) {
					t.Errorf("keys of %v = %v, want %v", m, m.Keys, k)
				}
			}
			if tc.name == "keys of a named row change and others stay" && !reflect.DeepEqual(got[1].Keys, []string{"y"}) {
				t.Errorf("the unnamed row has keys %v, want y", got[1].Keys)
			}
			if tc.name == "a carry copies and deletes the old rows" && (!got[0].Date.Equal(tc.seed[0].Date) || got[0].Tier != "top" || string(got[0].Facts) != `{"severity":"high"}`) {
				t.Errorf("the copy lost the date, tier or facts: %+v", got[0])
			}
		})
	}
}

func TestAnOlderDatabaseGetsTheTableWithNoNewVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE things_tomorrow (thing_id TEXT PRIMARY KEY, until TEXT NOT NULL, facts TEXT NOT NULL, created TEXT NOT NULL) WITHOUT ROWID`,
		`PRAGMA user_version = 6`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	if err := d.AddThingMarks([]ThingMark{tm("t", "CVE-1", "")}); err != nil {
		t.Fatalf("the table is missing: %v", err)
	}
	if got := pragmaInt(t, d, "user_version"); got != 6 {
		t.Errorf("user_version = %d, want 6: an older engine must still open the database", got)
	}
}
