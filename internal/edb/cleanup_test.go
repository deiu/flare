package edb

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/inventory"
)

var cleanupNow = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

func saveFindings(t *testing.T, d *DB, fs ...StoredFinding) {
	t.Helper()
	if err := d.SaveFindings(fs, nil); err != nil {
		t.Fatal(err)
	}
}

func finding(key, area, path string) StoredFinding {
	return StoredFinding{Key: key, Area: area, Path: path, FirstSeen: cleanupNow, JSON: []byte(`{}`)}
}

// notifying is a stored finding whose notification ID is id. The test JSON
// holds only that ID, and notifyIDOf reads it as the engine reads a finding.
func notifying(key, area, path, id string) StoredFinding {
	f := finding(key, area, path)
	f.JSON = []byte(`{"notify_id":"` + id + `"}`)
	return f
}

func notifyIDOf(body []byte) string {
	var f struct {
		NotifyID string `json:"notify_id"`
	}
	json.Unmarshal(body, &f)
	return f.NotifyID
}

func mustCleanup(t *testing.T, d *DB, now time.Time, folders ...string) CleanupStats {
	t.Helper()
	st, err := d.Cleanup(now, folders, nil, notifyIDOf)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// dropAllFindings deletes every stored finding, as a scan that covered
// everything and found nothing does.
func dropAllFindings(t *testing.T, d *DB) {
	t.Helper()
	if err := d.SaveFindings(nil, func(string, string, string) bool { return true }); err != nil {
		t.Fatal(err)
	}
}

func notifiedKeys(t *testing.T, d *DB) []string {
	t.Helper()
	m, err := d.Notified()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func notifiedRow(key, vuln string, age int) NotifiedRow {
	return NotifiedRow{Key: key, VulnID: vuln, Tier: "notify", Facts: []byte(`{}`), Date: cleanupNow.Add(-days(age))}
}

func TestCleanupDeletesNotifiedRowsThatWereNotLiveFor31Days(t *testing.T) {
	d := openTemp(t)
	saveFindings(t, d, finding("live", "mac", "/p"))
	if err := d.SaveNotified([]NotifiedRow{
		notifiedRow("live", "G-live", 400), // its finding exists: the history stays
		notifiedRow("fixed", "G-fixed", 60),
	}); err != nil {
		t.Fatal(err)
	}
	// The row is 60 days old, but the clock starts at the first cleanup that
	// sees it not live.
	st := mustCleanup(t, d, cleanupNow)
	if got, want := notifiedKeys(t, d), []string{"fixed", "live"}; !slices.Equal(got, want) || st.Notified != 0 {
		t.Fatalf("a row that became not live today: keys %v, stats %d, want %v kept", got, st.Notified, want)
	}
	mustCleanup(t, d, cleanupNow.Add(days(29)))
	if got := notifiedKeys(t, d); len(got) != 2 {
		t.Fatalf("keys after 29 days = %v, want the fixed row kept", got)
	}
	st = mustCleanup(t, d, cleanupNow.Add(days(31)))
	if got, want := notifiedKeys(t, d), []string{"live"}; !slices.Equal(got, want) || st.Notified != 1 {
		t.Errorf("keys after 31 days = %v, stats %d, want %v", got, st.Notified, want)
	}
}

func TestCleanupKeepsANotifiedRowWhoseVulnHasALiveFindingUnderAnotherKey(t *testing.T) {
	d := openTemp(t)
	// The component updated and is still vulnerable: its finding has a new
	// key and wrote no row, so the old row keeps the vuln quiet (R28, R59).
	if err := d.SaveNotified([]NotifiedRow{notifiedRow("old-key", "CVE-1", 60)}); err != nil {
		t.Fatal(err)
	}
	live := notifying("new-key", "mac", "/p", "CVE-1")
	saveFindings(t, d, live)
	mustCleanup(t, d, cleanupNow)
	mustCleanup(t, d, cleanupNow.Add(days(200)))
	if got := notifiedKeys(t, d); !slices.Equal(got, []string{"old-key"}) {
		t.Fatalf("keys = %v, want the row of a live vuln kept", got)
	}
	// The clock runs only while the vuln is not live, and it restarts after.
	dropAllFindings(t, d)
	mustCleanup(t, d, cleanupNow.Add(days(210)))
	saveFindings(t, d, live)
	mustCleanup(t, d, cleanupNow.Add(days(230)))
	dropAllFindings(t, d)
	mustCleanup(t, d, cleanupNow.Add(days(250)))
	mustCleanup(t, d, cleanupNow.Add(days(270)))
	if got := notifiedKeys(t, d); len(got) != 1 {
		t.Errorf("keys = %v, want the row kept: only 20 days passed since it was last not live", got)
	}
}

func TestCleanupDeletesGoCallsOfGoneModules(t *testing.T) {
	d := openTemp(t)
	if err := d.SaveInputs([]inventory.Input{{Kind: "lockfile", Path: "/a/go.mod", Fingerprint: "fp"}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"/a/go.mod", "/gone/go.mod"} {
		if err := d.SaveGoCalls(m, GoCalls{Fingerprint: "fp", CheckedAt: cleanupNow}); err != nil {
			t.Fatal(err)
		}
	}
	st := mustCleanup(t, d, cleanupNow)
	if _, ok, _ := d.GoCalls("/a/go.mod"); !ok {
		t.Error("the result of a module that is still an input was deleted")
	}
	if _, ok, _ := d.GoCalls("/gone/go.mod"); ok {
		t.Error("the result of a module that is no input any more stayed")
	}
	if st.GoCalls != 1 {
		t.Errorf("stats.GoCalls = %d, want 1", st.GoCalls)
	}
}

func goneSince(t *testing.T, d *DB, scope, value, who string) string {
	t.Helper()
	var s string
	if err := d.rd.QueryRow(`SELECT gone_since FROM marks WHERE scope = ? AND value = ? AND who = ?`, scope, value, who).Scan(&s); err != nil {
		t.Fatalf("mark %s %s %s: %v", scope, value, who, err)
	}
	return s
}

func hasMark(t *testing.T, d *DB, scope, value, who string) bool {
	t.Helper()
	ms, err := d.Marks()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Scope == scope && m.Value == value && m.Who == who {
			return true
		}
	}
	return false
}

func addMark(t *testing.T, d *DB, scope, value, who, verdict string, date time.Time) {
	t.Helper()
	if err := d.AddMark(MarkRecord{Scope: scope, Value: value, Who: who, Verdict: verdict, Reason: "r", Date: date, Tier: "list"}); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupKeepsPatternMarksAndMarksOfLiveFindings(t *testing.T) {
	d := openTemp(t)
	saveFindings(t, d, finding("live", "mac", "/p"))
	old := cleanupNow.Add(-days(100))
	// The mark is 100 days old but its finding went away only now: the clock
	// of the 90 days is the fix, not the decision.
	addMark(t, d, ScopeKey, "gone", WhoOwner, VerdictIrrelevant, old)
	addMark(t, d, ScopeKey, "live", WhoOwner, VerdictIrrelevant, old)
	for _, s := range []string{ScopeVuln, ScopeComponent, ScopeImage} {
		addMark(t, d, s, "pattern-"+s, WhoOwner, VerdictIrrelevant, old)
	}

	st := mustCleanup(t, d, cleanupNow)
	if !hasMark(t, d, ScopeKey, "gone", WhoOwner) || st.Marks != 0 {
		t.Fatal("a mark dated 100 days ago was deleted on the day its finding went away")
	}
	if goneSince(t, d, ScopeKey, "gone", WhoOwner) == "" {
		t.Error("gone_since was not set when the finding was first seen missing")
	}
	mustCleanup(t, d, cleanupNow.Add(days(89)))
	if !hasMark(t, d, ScopeKey, "gone", WhoOwner) {
		t.Fatal("the mark was deleted 89 days after the fix")
	}

	// A new decision on the gone finding does not restart the clock.
	addMark(t, d, ScopeKey, "gone", WhoOwner, VerdictIrrelevant, cleanupNow.Add(days(89)))
	st = mustCleanup(t, d, cleanupNow.Add(days(91)))
	if hasMark(t, d, ScopeKey, "gone", WhoOwner) || st.Marks != 1 {
		t.Errorf("mark of a finding gone for 91 days is kept (stats.Marks %d)", st.Marks)
	}
	for _, k := range [][2]string{{ScopeKey, "live"}, {ScopeVuln, "pattern-vuln"}, {ScopeComponent, "pattern-component"}, {ScopeImage, "pattern-image"}} {
		if !hasMark(t, d, k[0], k[1], WhoOwner) {
			t.Errorf("mark %v was deleted, want it kept", k)
		}
	}
}

func TestCleanupClearsTheClockWhenTheFindingComesBack(t *testing.T) {
	d := openTemp(t)
	addMark(t, d, ScopeKey, "flaky", WhoOwner, VerdictIrrelevant, cleanupNow)
	mustCleanup(t, d, cleanupNow)
	if goneSince(t, d, ScopeKey, "flaky", WhoOwner) == "" {
		t.Fatal("gone_since not set")
	}
	saveFindings(t, d, finding("flaky", "mac", "/p"))
	mustCleanup(t, d, cleanupNow.Add(days(60)))
	if s := goneSince(t, d, ScopeKey, "flaky", WhoOwner); s != "" {
		t.Errorf("gone_since = %q after the finding came back, want empty", s)
	}
	if err := d.SaveFindings(nil, func(string, string, string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	// Gone again at day 100: only 40 days since the finding left the second time.
	mustCleanup(t, d, cleanupNow.Add(days(100)))
	mustCleanup(t, d, cleanupNow.Add(days(150)))
	if !hasMark(t, d, ScopeKey, "flaky", WhoOwner) {
		t.Error("the mark was deleted 50 days after the finding left the second time")
	}
}

func TestCleanupNeverDeletesHarnessReviews(t *testing.T) {
	d := openTemp(t)
	// A review of a missed difference has a tool key, never a finding key.
	for _, v := range []string{VerdictAccepted, VerdictToolWrong, VerdictFlareWrong} {
		addMark(t, d, ScopeKey, "tool-key-"+v, WhoBuilder, v, cleanupNow.Add(-days(1000)))
	}
	mustCleanup(t, d, cleanupNow)
	mustCleanup(t, d, cleanupNow.Add(days(1000)))
	for _, v := range []string{VerdictAccepted, VerdictToolWrong, VerdictFlareWrong} {
		if !hasMark(t, d, ScopeKey, "tool-key-"+v, WhoBuilder) {
			t.Errorf("the %s review was deleted", v)
		}
	}
}

func TestCleanupDeletesFindingsOfARemovedCodeFolder(t *testing.T) {
	d := openTemp(t)
	saveFindings(t, d,
		finding("in", "code", "/repo/app/package-lock.json"),
		finding("lookalike", "code", "/repo2/package-lock.json"), // a folder name that only starts the same
		finding("removed", "code", "/old/go.mod"),
		finding("mac", "mac", "/Applications/X.app"),
	)
	st := mustCleanup(t, d, cleanupNow, "/repo/")
	rows, err := d.rd.Query(`SELECT key FROM findings ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		got = append(got, k)
	}
	if want := []string{"in", "mac"}; !slices.Equal(got, want) {
		t.Errorf("findings left = %v, want %v", got, want)
	}
	if st.Findings != 2 {
		t.Errorf("stats.Findings = %d, want 2", st.Findings)
	}
}

func TestCleanupDoesNotKeepANotifiedRowLiveThroughARemovedCodeFolder(t *testing.T) {
	d := openTemp(t)
	// The only finding of CVE-9 is in a code folder that the owner removed.
	saveFindings(t, d, notifying("removed", "code", "/old/go.mod", "CVE-9"))
	if err := d.SaveNotified([]NotifiedRow{notifiedRow("old-key", "CVE-9", 60)}); err != nil {
		t.Fatal(err)
	}
	mustCleanup(t, d, cleanupNow, "/repo")
	st := mustCleanup(t, d, cleanupNow.Add(days(31)), "/repo")
	if got := notifiedKeys(t, d); len(got) != 0 || st.Notified != 1 {
		t.Errorf("keys after 31 days = %v, stats %d, want the row gone: its finding went with the folder", got, st.Notified)
	}
}

func TestCleanupGivesFreedPagesBackToTheDisk(t *testing.T) {
	d := openTemp(t)
	var rows []NotifiedRow
	for i := range 400 {
		rows = append(rows, NotifiedRow{Key: fmt.Sprint("k", i), VulnID: "G", Tier: "list",
			Facts: []byte(`"` + strings.Repeat("x", 4000) + `"`), Date: cleanupNow.Add(-days(60))})
	}
	if err := d.SaveNotified(rows); err != nil {
		t.Fatal(err)
	}
	mustCleanup(t, d, cleanupNow)
	st := mustCleanup(t, d, cleanupNow.Add(days(31)))
	if st.Notified != 400 {
		t.Fatalf("stats.Notified = %d, want 400", st.Notified)
	}
	if free := pragmaInt(t, d, "freelist_count"); free != 0 {
		t.Errorf("freelist_count = %d after a cleanup that freed most of the file, want 0", free)
	}
	if st.FreedBytes <= 0 {
		t.Errorf("FreedBytes = %d, want a positive number", st.FreedBytes)
	}
}
