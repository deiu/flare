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
	f := criticalApp("exposedapp", "CVE-2026-0001", true, now)
	if f.Tier != finding.Notify {
		t.Fatalf("seed tier = %q, want notify", f.Tier)
	}
	seedOutput(t, dir, now, f)
	return f
}

// criticalApp is a certain critical finding of a Mac app with no fix in the
// data: tier notify when the app is exposed, else top.
func criticalApp(app, vuln string, exposed bool, now time.Time) finding.Finding {
	f := finding.Finding{
		Key: "app|" + app + "|1.0|" + vuln,
		Component: inventory.Component{Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: app, Version: "1.0",
			Location: inventory.Location{Path: "/Applications/" + app + ".app"}},
		VulnID:     vuln,
		Kind:       finding.KindVuln,
		Severity:   feed.Severity{Level: feed.SeverityCritical},
		Exposed:    exposed,
		Confidence: match.Certain,
		FirstSeen:  now,
	}
	f.Facts = finding.FactsOf(f)
	f.Tier = finding.Tier(f.Facts)
	return f
}

// seedOutput saves a scan output of the findings fs with their things, as a
// scan saves it.
func seedOutput(t *testing.T, dir string, now time.Time, fs ...finding.Finding) {
	t.Helper()
	list, err := json.Marshal(things.Build(fs))
	if err != nil {
		t.Fatal(err)
	}
	seedOutputWithThings(t, dir, now, list, fs...)
}

// seedOutputWithThings saves a scan output of the findings fs with the
// things JSON list, which a test may give in a form that cannot be read.
func seedOutputWithThings(t *testing.T, dir string, now time.Time, list json.RawMessage, fs ...finding.Finding) {
	t.Helper()
	out := finding.NewOutput()
	out.Generated = now
	out.Findings = fs
	out.Things = list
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
		{"three new items group under the malicious one",
			finding.Summary{Due: true, New: []finding.Notification{critical, exploited, malicious}, Open: 3},
			&finding.Banner{Title: "3 new high items", Body: malicious.Title + ", and 2 more.", Count: 3}},
		{"a reminder comes after a critical item",
			finding.Summary{Due: true, New: []finding.Notification{reminder, plain}, Open: 2},
			&finding.Banner{Title: "2 new high items", Body: plain.Title + ", and 1 more.", Count: 2}},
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

// TestOpenUrgentCountsCardsAfterTheTomorrowHold checks Summary.OpenUrgent
// (ruling R789): it counts the cards of the Urgent tab, so the two flaws of
// one app are one, a High card does not count, and a thing put aside with
// "Tomorrow" does not count while its mark holds.
func TestOpenUrgentCountsCardsAfterTheTomorrowHold(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	scan := now.Add(-time.Hour)
	held := criticalApp("heldapp", "CVE-2026-0003", true, scan)
	high := criticalApp("quietapp", "CVE-2026-0004", false, scan)
	if high.Tier != finding.Top {
		t.Fatalf("the High finding has tier %s, want top", high.Tier)
	}
	// An Urgent finding with a fix counts as one with no fix does.
	fixed := criticalApp("fixedapp", "CVE-2026-0005", true, scan)
	fixed.Fix = match.Fix{Version: "2.0"}
	fixed.Facts = finding.FactsOf(fixed)
	if !finding.UrgentDue(fixed) || fixed.Tier != finding.Notify {
		t.Fatalf("the finding with a fix has tier %s, want an Urgent finding with a fix", fixed.Tier)
	}
	seedOutput(t, dir, scan,
		criticalApp("openapp", "CVE-2026-0001", true, scan), criticalApp("openapp", "CVE-2026-0002", true, scan), held, high, fixed)
	o := Options{DataDir: dir, Now: func() time.Time { return now }}

	s, err := Summary(o, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if s.OpenUrgent != 3 {
		t.Fatalf("open urgent = %d before the mark, want 3 cards", s.OpenUrgent)
	}
	id, _, _ := things.ID(held.Component)
	if err := Tomorrow(o, id, now.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if s, err = Summary(o, false, now); err != nil {
		t.Fatal(err)
	}
	if s.OpenUrgent != 2 {
		t.Errorf("open urgent = %d while the mark holds, want 2 cards", s.OpenUrgent)
	}
}

// TestOpenUrgentCountsEachFindingWhenTheThingsCannotBeRead checks that a
// things list that cannot be read does not fail the summary: each Urgent
// finding is then a card of its own, as in the banner of a scan (ruling
// R789).
func TestOpenUrgentCountsEachFindingWhenTheThingsCannotBeRead(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	scan := now.Add(-time.Hour)
	seedOutputWithThings(t, dir, scan, json.RawMessage(`{"not":"a list"}`),
		criticalApp("openapp", "CVE-2026-0001", true, scan), criticalApp("openapp", "CVE-2026-0002", true, scan),
		criticalApp("quietapp", "CVE-2026-0004", false, scan))
	s, err := Summary(Options{DataDir: dir}, false, now)
	if err != nil {
		t.Fatalf("summary failed: %v, want the summary with each Urgent finding as a card", err)
	}
	if s.OpenUrgent != 2 {
		t.Errorf("open urgent = %d, want 2, one card for each Urgent finding", s.OpenUrgent)
	}
}

// TestTheSummaryBannerNamesNewHighItemsAndOpenUrgentItems checks the words of
// a summary with news (ruling R789): the title counts the new High items, or
// the new items when one of them is Urgent, and the body ends with the
// Urgent items that are still open.
func TestTheSummaryBannerNamesNewHighItemsAndOpenUrgentItems(t *testing.T) {
	foo := finding.Notification{VulnID: "CVE-2026-0001", Title: "A critical flaw in Foo", Action: "Update Foo.", Severity: feed.SeverityCritical}
	bar := finding.Notification{VulnID: "CVE-2026-0002", Title: "A high flaw in Bar", Action: "Update Bar.", Severity: feed.SeverityHigh}
	cases := []struct {
		name string
		in   finding.Summary
		want finding.Banner
	}{
		{"two High items and three open Urgent items",
			finding.Summary{Due: true, New: []finding.Notification{bar, foo}, Open: 5, OpenUrgent: 3},
			finding.Banner{Title: "2 new high items", Body: "A critical flaw in Foo, and 1 more. 3 urgent items are still open.", Count: 2}},
		{"one High item and one open Urgent item",
			finding.Summary{Due: true, New: []finding.Notification{bar}, Open: 2, OpenUrgent: 1},
			finding.Banner{Title: "1 new high item", Body: "A high flaw in Bar\nUpdate Bar.\n1 urgent item is still open.", Count: 1}},
		{"news with an Urgent item",
			finding.Summary{Due: true, New: []finding.Notification{bar, foo}, NewUrgent: 1, Open: 2, OpenUrgent: 2},
			finding.Banner{Title: "2 new items", Body: "A critical flaw in Foo, and 1 more. 2 urgent items are still open.", Count: 2}},
		{"one Urgent item",
			finding.Summary{Due: true, New: []finding.Notification{foo}, NewUrgent: 1, Open: 1, OpenUrgent: 1},
			finding.Banner{Title: "1 new item", Body: "A critical flaw in Foo\nUpdate Foo.\n1 urgent item is still open.", Count: 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SummaryBanner(c.in); got == nil || *got != c.want {
				t.Errorf("banner = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestTheSummaryBannerLeavesOutTheOpenSentenceWithNoUrgentItem checks that
// the last sentence of ruling R789 is left out when no Urgent item is open.
func TestTheSummaryBannerLeavesOutTheOpenSentenceWithNoUrgentItem(t *testing.T) {
	foo := finding.Notification{VulnID: "CVE-2026-0001", Title: "A critical flaw in Foo", Action: "Update Foo.", Severity: feed.SeverityCritical}
	bar := finding.Notification{VulnID: "CVE-2026-0002", Title: "A high flaw in Bar", Action: "Update Bar.", Severity: feed.SeverityHigh}
	cases := []struct {
		name string
		in   finding.Summary
		want finding.Banner
	}{
		{"two items", finding.Summary{Due: true, New: []finding.Notification{foo, bar}, Open: 2},
			finding.Banner{Title: "2 new high items", Body: "A critical flaw in Foo, and 1 more.", Count: 2}},
		{"one item", finding.Summary{Due: true, New: []finding.Notification{foo}, Open: 1},
			finding.Banner{Title: "1 new high item", Body: "A critical flaw in Foo\nUpdate Foo.", Count: 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SummaryBanner(c.in); got == nil || *got != c.want {
				t.Errorf("banner = %+v, want %+v", got, c.want)
			}
		})
	}
}
