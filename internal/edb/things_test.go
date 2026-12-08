package edb

import (
	"database/sql"
	_ "embed"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// schemaV4 is schema.sql as it was at schema version 4, before the things.
//
//go:embed testdata/schema_v4.sql
var schemaV4 string

var thingsNow = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

func thing(id string) ThingRow {
	return ThingRow{ID: id, Place: "today", Paths: map[string][]string{"mac": {"/Applications/A.app"}, "code": {"/r/a", "/r/b"}},
		Body: []byte(`{"id":"` + id + `"}`), SeenAt: thingsNow}
}

func mustSaveThings(t *testing.T, d *DB, put []ThingRow, drop []string, done []DoneRow) {
	t.Helper()
	if err := d.SaveThings(put, drop, done, "1", nil); err != nil {
		t.Fatal(err)
	}
}

func TestThingsRoundTrip(t *testing.T) {
	d := openTemp(t)
	// A time zone other than UTC must come back as the same instant.
	a := thing("a")
	a.SeenAt = thingsNow.In(time.FixedZone("x", 3600)).Add(123 * time.Nanosecond)
	a.Filters = "1"
	mustSaveThings(t, d, []ThingRow{a, thing("b")}, nil, nil)

	got, _, err := d.Things()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("Things = %+v, want 2 rows", got)
	}
	if !reflect.DeepEqual(got["a"].Paths, a.Paths) || string(got["a"].Body) != string(a.Body) || got["a"].Place != "today" || got["a"].Filters != "1" {
		t.Errorf("row a = %+v, want paths, body, place and filter stamp back", got["a"])
	}
	if !got["a"].SeenAt.Equal(a.SeenAt) {
		t.Errorf("SeenAt = %v, want %v", got["a"].SeenAt, a.SeenAt)
	}

	// Saving a stored ID replaces it, its filter stamp too (ruling R521);
	// drop deletes a row.
	a2 := thing("a")
	a2.Place = "later"
	a2.Paths = map[string][]string{"mac": {"/other"}}
	mustSaveThings(t, d, []ThingRow{a2}, []string{"b"}, nil)
	got, _, _ = d.Things()
	if len(got) != 1 || got["a"].Place != "later" || !reflect.DeepEqual(got["a"].Paths, a2.Paths) || got["a"].Filters != "" {
		t.Errorf("Things after replace and drop = %+v, want only a, replaced", got)
	}
}

func TestSaveThingsIsOneTransaction(t *testing.T) {
	d := openTemp(t)
	mustSaveThings(t, d, []ThingRow{thing("a"), thing("b")}, nil, nil)

	// The second done row repeats the key of the first, so its insert fails.
	dup := DoneRow{ID: "x", Body: []byte(`{}`), When: "today", DoneAt: thingsNow}
	changed := thing("a")
	changed.Place = "later"
	err := d.SaveThings([]ThingRow{changed, thing("c")}, []string{"b"}, []DoneRow{dup, dup}, "1", nil)
	if err == nil {
		t.Fatal("SaveThings = nil, want the duplicate done row to fail")
	}
	got, _, _ := d.Things()
	if len(got) != 2 || got["a"].Place != "today" || got["b"].ID != "b" {
		t.Errorf("Things after a failed save = %+v, want a and b unchanged", got)
	}
	if done, _ := d.DoneSince(time.Time{}); len(done) != 0 {
		t.Errorf("done rows after a failed save = %+v, want none", done)
	}
}

func TestDoneSinceReturnsOnlyLaterRows(t *testing.T) {
	d := openTemp(t)
	row := func(id string, at time.Time) DoneRow {
		return DoneRow{ID: id, Body: []byte(`{"id":"` + id + `"}`), When: "this_week", DoneAt: at}
	}
	mustSaveThings(t, d, nil, nil, []DoneRow{
		row("old", thingsNow.Add(-time.Hour)),
		row("same", thingsNow),
		row("new", thingsNow.Add(time.Second)),
		row("newer", thingsNow.Add(time.Second+500*time.Millisecond)),
	})
	got, err := d.DoneSince(thingsNow)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range got {
		ids = append(ids, r.ID)
	}
	if want := []string{"new", "newer"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("DoneSince ids = %v, want %v (a row done at the bound is not later)", ids, want)
	}
	if got[0].When != "this_week" || string(got[0].Body) != `{"id":"new"}` {
		t.Errorf("row = %+v, want When and Body back", got[0])
	}
}

func TestTomorrowRoundTripAndDelete(t *testing.T) {
	d := openTemp(t)
	r := TomorrowRow{ThingID: "a", Until: thingsNow.Add(24 * time.Hour), Facts: []byte(`{"kev":false}`), Created: thingsNow}
	if err := d.SetTomorrow(r); err != nil {
		t.Fatal(err)
	}
	got, err := d.Tomorrows()
	if err != nil {
		t.Fatal(err)
	}
	if g := got["a"]; len(got) != 1 || !g.Until.Equal(r.Until) || !g.Created.Equal(r.Created) || string(g.Facts) != `{"kev":false}` {
		t.Fatalf("Tomorrows = %+v, want the stored mark", got)
	}

	// A second mark of the same thing replaces the first.
	r.Until = thingsNow.Add(48 * time.Hour)
	if err := d.SetTomorrow(r); err != nil {
		t.Fatal(err)
	}
	if got, _ = d.Tomorrows(); len(got) != 1 || !got["a"].Until.Equal(r.Until) {
		t.Fatalf("Tomorrows after a second set = %+v, want one mark with the new time", got)
	}

	if err := d.DeleteTomorrow("a"); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteTomorrow("never-set"); err != nil {
		t.Errorf("DeleteTomorrow of an absent mark = %v, want nil", err)
	}
	if got, _ = d.Tomorrows(); len(got) != 0 {
		t.Errorf("Tomorrows after delete = %+v, want none", got)
	}
}

func TestAV4DatabaseMigratesToTheCurrentVersionWithItsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		schemaV4,
		`INSERT INTO notified (key, vuln, tier, facts, date, channel) VALUES ('k1','CVE-1','notify','{}','2026-10-04T00:00:00Z','summary')`,
		`INSERT INTO marks (scope, value, who, verdict, reason, date, tier, facts) VALUES ('key','k2','owner','irrelevant','r','2026-10-04T00:00:00Z','top','null')`,
		`PRAGMA user_version = 4`,
	} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	raw.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := pragmaInt(t, d, "user_version"); v != schemaVersion {
		t.Errorf("user_version = %d, want %d", v, schemaVersion)
	}
	if n, err := d.Notified(); err != nil || len(n) != 1 || n["k1"].Channel != "summary" {
		t.Errorf("Notified = %+v, %v, want k1 kept with its channel", n, err)
	}
	if m, err := d.Marks(); err != nil || len(m) != 1 || m[0].Value != "k2" {
		t.Errorf("Marks = %+v, %v, want k2 kept", m, err)
	}
	// The new tables work.
	mustSaveThings(t, d, []ThingRow{thing("a")}, nil, []DoneRow{{ID: "a", Body: []byte(`{}`), When: "today", DoneAt: thingsNow}})
	if err := d.SetTomorrow(TomorrowRow{ThingID: "a", Until: thingsNow, Facts: []byte(`{}`), Created: thingsNow}); err != nil {
		t.Fatal(err)
	}
	if th, _, _ := d.Things(); len(th) != 1 {
		t.Errorf("Things = %+v, want the saved row", th)
	}
}

func TestCleanupDropsOldDoneAndTomorrowRows(t *testing.T) {
	d := openTemp(t)
	done := func(id string, ago time.Duration) DoneRow {
		return DoneRow{ID: id, Body: []byte(`{}`), When: "today", DoneAt: cleanupNow.Add(-ago)}
	}
	mustSaveThings(t, d, nil, nil, []DoneRow{
		done("old", days(7)+time.Second),
		done("edge", days(7)),
		done("recent", days(1)),
		// The same instant in another zone and fraction must age the same.
		{ID: "old-zone", Body: []byte(`{}`), When: "today", DoneAt: cleanupNow.Add(-days(8)).In(time.FixedZone("x", -7200)).Add(5 * time.Nanosecond)},
	})
	// t-kept is old too, but its thing still has a row: a scan kept it as
	// not checked, so its mark waits for a scan that sees it (R100).
	mustSaveThings(t, d, []ThingRow{thing("t-kept")}, nil, nil)
	for id, ago := range map[string]time.Duration{"t-old": days(7) + time.Second, "t-edge": days(7), "t-future": -days(1), "t-kept": days(8)} {
		if err := d.SetTomorrow(TomorrowRow{ThingID: id, Until: cleanupNow.Add(-ago), Facts: []byte(`{}`), Created: cleanupNow.Add(-days(30))}); err != nil {
			t.Fatal(err)
		}
	}

	st := mustCleanup(t, d, cleanupNow)
	if st.DoneThings != 2 || st.Tomorrows != 1 {
		t.Errorf("stats = %+v, want 2 done things and 1 Tomorrow row deleted", st)
	}
	left, _ := d.DoneSince(time.Time{})
	var ids []string
	for _, r := range left {
		ids = append(ids, r.ID)
	}
	if !reflect.DeepEqual(ids, []string{"edge", "recent"}) {
		t.Errorf("done rows left = %v, want edge and recent (7 days exactly stays)", ids)
	}
	tm, _ := d.Tomorrows()
	if len(tm) != 3 || tm["t-old"].ThingID != "" || tm["t-kept"].ThingID == "" {
		t.Errorf("Tomorrow rows left = %+v, want t-edge, t-future and t-kept", tm)
	}
}

// TestDamagedThingRowsDoNotStopTheRead checks ruling R103: a row that cannot
// be read is reported or skipped, and the other rows still come back.
func TestDamagedThingRowsDoNotStopTheRead(t *testing.T) {
	d := openTemp(t)
	mustSaveThings(t, d, []ThingRow{thing("good")}, nil, []DoneRow{{ID: "done", Body: []byte(`{}`), When: "today", DoneAt: thingsNow}})
	if err := d.SetTomorrow(TomorrowRow{ThingID: "good", Until: thingsNow, Facts: []byte(`{}`), Created: thingsNow}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO things (id, place, paths, body, seen_at) VALUES ('bad-paths', 'mac', '{', '{}', '2026-11-05T12:00:00Z')`,
		`INSERT INTO things (id, place, paths, body, seen_at) VALUES ('bad-time', 'mac', '{}', '{}', 'yesterday')`,
		`INSERT INTO things_done (id, body, "when", done_at) VALUES ('bad-done', '{}', 'today', 'yesterday')`,
		`INSERT INTO things_tomorrow (thing_id, until, facts, created) VALUES ('bad-until', 'soon', '{}', 'yesterday')`,
	} {
		if _, err := d.db.Exec(q); err != nil {
			t.Fatalf("%.50s: %v", q, err)
		}
	}

	rows, bad, err := d.Things()
	if err != nil || len(rows) != 1 || rows["good"].ID != "good" || !reflect.DeepEqual(bad, []string{"bad-paths", "bad-time"}) {
		t.Errorf("Things = %v, %v, %v; want the good row and the two bad IDs", rows, bad, err)
	}
	done, err := d.DoneSince(time.Time{})
	if err != nil || len(done) != 1 || done[0].ID != "done" {
		t.Errorf("DoneSince = %+v, %v; want only the readable row", done, err)
	}
	marks, err := d.Tomorrows()
	if err != nil || len(marks) != 2 || !marks["bad-until"].Until.IsZero() || !marks["good"].Until.Equal(thingsNow) {
		t.Errorf("Tomorrows = %+v, %v; want both marks, the damaged one with the zero end time", marks, err)
	}
}

// TestAThingsTableOfAnOlderBuildGetsTheWorktreesColumn checks ruling R661:
// the row stamp of the setting "scan worktrees" is a column that Open adds to
// a table made before it, with no schema version. An old row reads as "",
// which no scan's setting equals, and a new row keeps its stamp.
func TestAThingsTableOfAnOlderBuildGetsTheWorktreesColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustSaveThings(t, d, []ThingRow{thing("old")}, nil, nil)
	d.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`ALTER TABLE things DROP COLUMN worktrees`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got, _, err := d.Things()
	if err != nil {
		t.Fatal(err)
	}
	if got["old"].Worktrees != "" {
		t.Errorf("stamp of the old row = %q, want empty", got["old"].Worktrees)
	}
	fresh := thing("new")
	fresh.Worktrees = "on"
	mustSaveThings(t, d, []ThingRow{fresh}, nil, nil)
	if got, _, _ = d.Things(); got["new"].Worktrees != "on" {
		t.Errorf("stamp of the new row = %q, want on", got["new"].Worktrees)
	}
	fresh.Worktrees = "off"
	mustSaveThings(t, d, []ThingRow{fresh}, nil, nil)
	if got, _, _ = d.Things(); got["new"].Worktrees != "off" {
		t.Errorf("stamp of the row after a second save = %q, want off", got["new"].Worktrees)
	}
}
