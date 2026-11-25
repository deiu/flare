package engine

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

// seedCriticalApp saves a scan output with one critical, exposed Mac app
// finding, which has tier notify but is no proven threat. The output has its
// thing too, as a scan saves it, so that a "Tomorrow" mark can name it. With
// no sent row the finding alerts at the next scan (ruling R788) and is no
// summary item; seedFirstRow makes it an item of the first summary.
func seedCriticalApp(t *testing.T, dir string, now time.Time) finding.Finding {
	t.Helper()
	f := finding.Finding{
		Key:        "app|exposedapp|1.0|CVE-2026-0001",
		Component:  inventory.Component{Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "exposedapp", Version: "1.0"},
		VulnID:     "CVE-2026-0001",
		Kind:       finding.KindVuln,
		Severity:   feed.Severity{Level: feed.SeverityCritical},
		Exposed:    true,
		Confidence: match.Certain,
		FirstSeen:  now,
	}
	f.Facts = finding.FactsOf(f)
	f.Tier = finding.Tier(f.Facts)
	if f.Tier != finding.Notify {
		t.Fatalf("seed tier = %q, want notify", f.Tier)
	}
	out := finding.NewOutput()
	out.Generated = now
	out.Findings = []finding.Finding{f}
	var err error
	if out.Things, err = json.Marshal(things.Build(out.Findings)); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveOutput(body, now); err != nil {
		t.Fatal(err)
	}
	return f
}

// seedFirstRow saves the row that the first scan records for f on
// channel first: the first scan does not alert, so the first summary lists
// what it saw.
func seedFirstRow(t *testing.T, dir string, f finding.Finding, at time.Time) {
	t.Helper()
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	facts, err := json.Marshal(f.Facts)
	if err != nil {
		t.Fatal(err)
	}
	row := edb.NotifiedRow{Key: f.Key, VulnID: finding.NotifyID(f), Tier: f.Tier, Facts: facts, Date: at, Channel: finding.ChannelFirst}
	if err := db.SaveNotified([]edb.NotifiedRow{row}); err != nil {
		t.Fatal(err)
	}
}

func TestSummaryRecordsOnlyWhenDueAndAsked(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	f := seedCriticalApp(t, dir, now.Add(-time.Hour))
	seedFirstRow(t, dir, f, now.Add(-time.Hour))
	o := Options{DataDir: dir}

	// Without record nothing is written, so a second look is the same.
	for range 2 {
		s, err := Summary(o, false, now)
		if err != nil {
			t.Fatal(err)
		}
		if !s.Due || len(s.New) != 1 || len(s.New[0].FindingKeys) != 1 || s.New[0].FindingKeys[0] != f.Key {
			t.Fatalf("summary = %+v, want the finding as new", s)
		}
	}
	if st := readState(t, dir); !st.LastSummary.IsZero() {
		t.Fatalf("LastSummary = %v after a read, want zero", st.LastSummary)
	}

	s, err := Summary(o, true, now)
	if err != nil || !s.Due {
		t.Fatalf("record: %+v, %v", s, err)
	}
	st := readState(t, dir)
	if !st.LastSummary.Equal(now) {
		t.Errorf("LastSummary = %v, want %v", st.LastSummary, now)
	}
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sentRows(db)
	db.Close()
	if err == nil && rows[f.Key].Facts != f.Facts {
		t.Fatalf("recorded facts = %+v, want the facts of the finding %+v", rows[f.Key].Facts, f.Facts)
	}
	if err != nil || rows[f.Key].Channel != finding.ChannelSummary {
		t.Fatalf("rows = %+v, %v; want the finding on the summary channel", rows, err)
	}

	// The same finding is told now. A record that is not due writes nothing,
	// not even the time.
	later := now.Add(time.Hour)
	s, err = Summary(o, true, later)
	if err != nil || s.Due || s.Open != 1 {
		t.Fatalf("second summary = %+v, %v; want not due, 1 open", s, err)
	}
	if st := readState(t, dir); !st.LastSummary.Equal(now) {
		t.Errorf("LastSummary = %v after a summary that was not due, want %v", st.LastSummary, now)
	}
}

// TestSummaryLeavesOutAFindingMarkedAfterTheScan checks that the summary
// applies the marks of now to the saved scan: a finding that the person
// marked after the last scan is no longer open and is not news.
func TestSummaryLeavesOutAFindingMarkedAfterTheScan(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	f := seedCriticalApp(t, dir, now.Add(-2*time.Hour))
	facts, err := json.Marshal(f.Facts)
	if err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	err = db.AddMark(edb.MarkRecord{
		Scope: edb.ScopeKey, Value: f.Key, Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant,
		Reason: "not used", Date: now.Add(-time.Hour), Tier: f.Tier, Facts: facts,
	})
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	s, err := Summary(Options{DataDir: dir}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Due || len(s.New) != 0 || s.Open != 0 {
		t.Fatalf("summary = %+v, want nothing new and nothing open", s)
	}
}

// TestARecordedSummaryAfterADryScanDoesNotSilenceAnAlert checks ruling R75
// in a run. Pillow was told in a summary when it was only critical. Then KEV
// lists it, and it has a fix, so it alerts. A dry scan saves it, and a
// recorded summary must leave it out, so that the next recording scan still
// alerts.
func TestARecordedSummaryAfterADryScanDoesNotSilenceAnAlert(t *testing.T) {
	pypi := resolved(t, t.TempDir())
	writePillow(t, pypi)
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = nil
	runFirstScan(t, o)
	if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: []string{pypi}}) }); err != nil {
		t.Fatal(err)
	}

	// The dry whole scan saves the output that the summary reads.
	out := mustRun(t, o)
	var pillow finding.Finding
	for _, f := range out.Findings {
		if f.VulnID == "CVE-2023-4863" {
			pillow = f
		}
	}
	if !finding.Alerts(pillow) {
		t.Fatalf("findings = %v, want the pillow finding that alerts", keysOf(out.Findings))
	}
	id := finding.NotifyID(pillow)
	before := pillow.Facts
	before.KEV, before.VendorExploited = false, false
	facts, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	if err := withDB(o, func(db *edb.DB) error {
		return db.SaveNotified([]edb.NotifiedRow{{Key: pillow.Key, VulnID: id, Tier: pillow.Tier, Facts: facts,
			Date: testNow.Add(-48 * time.Hour), Channel: finding.ChannelSummary}})
	}); err != nil {
		t.Fatal(err)
	}

	s, err := Summary(o, true, testNow.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range s.New {
		if n.VulnID == id {
			t.Fatalf("the summary listed the finding that alerts: %+v", n)
		}
	}
	o.NoNotifyState = false
	o.Now = func() time.Time { return testNow.Add(2 * time.Hour) }
	got := mustRun(t, o).Notifications
	if len(got) != 1 || got[0].VulnID != id || !got[0].Exploited {
		t.Errorf("notifications = %+v, want the alert for pillow", got)
	}
}

func readState(t *testing.T, dir string) edb.AlertState {
	t.Helper()
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st, err := db.AlertState()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSummaryWithNoSavedScanIsErrNoScan(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	empty := t.TempDir()
	withDatabase := t.TempDir()
	db, err := edb.Open(filepath.Join(withDatabase, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for name, dir := range map[string]string{
		"no data folder": filepath.Join(empty, "gone"), "no database": empty, "no saved output": withDatabase,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Summary(Options{DataDir: dir}, true, now); !errors.Is(err, ErrNoScan) {
				t.Fatalf("err = %v, want ErrNoScan", err)
			}
		})
	}
	if st := readState(t, withDatabase); !st.LastSummary.IsZero() {
		t.Errorf("LastSummary = %v, want nothing recorded", st.LastSummary)
	}
}

func TestSummaryTakesTheEngineLock(t *testing.T) {
	dir := t.TempDir()
	seedCriticalApp(t, dir, time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC))
	release, err := lock.Acquire(filepath.Join(dir, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := Summary(Options{DataDir: dir}, false, time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)); !errors.Is(err, lock.ErrLocked) {
		t.Fatalf("err = %v, want lock.ErrLocked", err)
	}
}

func TestTheSummaryBanner(t *testing.T) {
	critical := finding.Notification{VulnID: "CVE-2026-0001", Title: "A critical flaw in Foo.", Action: "Update Foo.", Severity: feed.SeverityCritical}
	exploited := finding.Notification{VulnID: "CVE-2026-0002", Title: "Attackers use a flaw in Bar.", Action: "Update Bar.", Severity: feed.SeverityHigh, Exploited: true}
	malicious := finding.Notification{VulnID: "MAL-9", Title: "A malicious package is installed.", Action: "Remove it.", Malicious: true}
	// A reminder repeats an earlier item, so it has a threat flag and a
	// VulnID that sorts first, and must still come after the critical item.
	reminder := finding.Notification{VulnID: "A", Title: "The engine of Chrome looks stuck.", Action: "Relaunch Chrome.", Severity: feed.SeverityCritical, Exploited: true, Reminder: true}
	plain := finding.Notification{VulnID: "Z", Title: "A critical flaw in Baz.", Action: "Update Baz.", Severity: feed.SeverityCritical}

	cases := []struct {
		name string
		in   finding.Summary
		want *finding.Banner
	}{
		{"a summary that is not due gives no banner",
			finding.Summary{Due: false, New: []finding.Notification{critical}, Open: 1}, nil},
		{"a weekly summary with one open problem",
			finding.Summary{Due: true, Weekly: true, Open: 1},
			&finding.Banner{Title: "Weekly reminder: 1 problem is still open", Body: "", Count: 1}},
		{"a weekly summary with three open problems",
			finding.Summary{Due: true, Weekly: true, Open: 3},
			&finding.Banner{Title: "Weekly reminder: 3 problems are still open", Body: "", Count: 3}},
		// The weekly reminder names the most urgent open item, so that its
		// banner says what to do (the owner's words, ruling R703). With no
		// name it has no body.
		{"a weekly summary names the most urgent item",
			finding.Summary{Due: true, Weekly: true, Open: 12, Top: "Update macOS to 15.8.3"},
			&finding.Banner{Title: "Weekly reminder: 12 problems are still open", Body: "The most urgent: Update macOS to 15.8.3.", Count: 12}},
		{"a weekly summary with one open problem names it",
			finding.Summary{Due: true, Weekly: true, Open: 1, Top: "Update Foo to 2.0"},
			&finding.Banner{Title: "Weekly reminder: 1 problem is still open", Body: "The most urgent: Update Foo to 2.0.", Count: 1}},
		{"one new item gives its title and action",
			finding.Summary{Due: true, New: []finding.Notification{critical}, Open: 2},
			&finding.Banner{Title: "Daily summary: 1 new problem", Body: critical.Title + "\n" + critical.Action, Count: 1}},
		{"three new items group under the malicious one",
			finding.Summary{Due: true, New: []finding.Notification{critical, exploited, malicious}, Open: 3},
			&finding.Banner{Title: "Daily summary: 3 new problems", Body: malicious.Title + ", and 2 more.", Count: 3}},
		{"a reminder comes after a critical item",
			finding.Summary{Due: true, New: []finding.Notification{reminder, plain}, Open: 2},
			&finding.Banner{Title: "Daily summary: 2 new problems", Body: plain.Title + ", and 1 more.", Count: 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := SummaryBanner(c.in)
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Fatalf("banner = %+v, want %+v", got, c.want)
			}
		})
	}

	// The command writes New next to the banner, so the banner must not
	// change the order that the app reads.
	in := []finding.Notification{critical, exploited, malicious}
	SummaryBanner(finding.Summary{Due: true, New: in, Open: 3})
	if in[0].VulnID != critical.VulnID || in[2].VulnID != malicious.VulnID {
		t.Fatal("SummaryBanner sorted the new items of the summary")
	}
}
