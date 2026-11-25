package finding

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// summaryFindings are two Urgent findings that are not proven threats: a
// critical exposed Chrome finding and a critical runtime code dependency.
// With no sent row each alerts at once (ruling R788), so a test that wants
// them as summary items gives them a row on channel first: the first scan saw
// them, and the first summary lists them.
func summaryFindings() []Finding {
	return []Finding{
		appVuln("Chrome", "CVE-2026-1001", "121.0", feed.SeverityCritical, false),
		repoFinding("/code/app", "CVE-2026-1002", Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}),
	}
}

// rowsOf are the sent rows of findings as one notification on channel ch,
// sent at date, records them.
func rowsOf(fs []Finding, ch string, date time.Time) map[string]Sent {
	out := map[string]Sent{}
	for _, f := range fs {
		out[f.Key] = Sent{VulnID: NotifyID(f), Tier: f.Tier, Facts: f.Facts, Date: date, Channel: ch}
	}
	return out
}

func vulnIDs(ns []Notification) []string {
	out := []string{}
	for _, n := range ns {
		out = append(out, n.VulnID)
	}
	return out
}

func TestASummaryHasEveryDueFindingThatWasNeverTold(t *testing.T) {
	fs := summaryFindings()
	s, _ := BuildSummary(fs, rowsOf(fs, ChannelFirst, now.Add(-time.Hour)), time.Time{}, now)
	want := slices.Sorted(slices.Values([]string{NotifyID(fs[0]), NotifyID(fs[1])}))
	if !slices.Equal(vulnIDs(s.New), want) || !s.Due || s.Weekly || s.Open != 2 {
		t.Errorf("summary = %+v, want new items %v, due, not weekly, 2 open", s, want)
	}
}

func TestAToldFindingIsNotNewAgain(t *testing.T) {
	fs := summaryFindings()
	for _, ch := range []string{ChannelSummary, ChannelAlert} {
		t.Run(ch, func(t *testing.T) {
			s, rec := BuildSummary(fs, rowsOf(fs, ch, now.Add(-24*time.Hour)), now.Add(-24*time.Hour), now)
			if len(s.New) != 0 || len(rec) != 0 || s.Open != 2 {
				t.Errorf("summary = %+v, recorded %v, want no new item and 2 open", s, rec)
			}
		})
	}
}

// TestAFindingThatBecameMoreUrgentIsNewAgain checks the rule of R28 in the
// summary: an Urgent finding with no fix that attackers now use, and a High
// finding that is still High but more severe, are news again.
func TestAFindingThatBecameMoreUrgentIsNewAgain(t *testing.T) {
	urgent := Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode}
	kevNoFix := urgent
	kevNoFix.KEV, kevNoFix.NoFix = true, true
	notSure := Facts{Severity: feed.SeverityHigh, Confidence: match.NotSure, Class: ClassCode}
	notSureCritical := notSure
	notSureCritical.Severity = feed.SeverityCritical
	tests := []struct {
		name        string
		told, cur   Facts
		wantTier    string
		curHasNoFix bool
	}{
		{"an Urgent finding with no fix that is KEV now", urgent, kevNoFix, Notify, true},
		{"a High finding that is critical now and still High", notSure, notSureCritical, Top, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			told := repoFinding("/code/app", "CVE-2026-1002", tc.told)
			cur := repoFinding("/code/app", "CVE-2026-1002", tc.cur)
			if tc.curHasNoFix {
				cur.Fix = match.Fix{NoFix: true}
			}
			if cur.Tier != tc.wantTier {
				t.Fatalf("the current finding has tier %s, want %s", cur.Tier, tc.wantTier)
			}
			s, _ := BuildSummary([]Finding{cur}, rowsOf([]Finding{told}, ChannelSummary, day0), day0, day0.Add(time.Hour))
			if !slices.Equal(vulnIDs(s.New), []string{"CVE-2026-1002"}) {
				t.Errorf("new = %+v, want the finding that became more urgent", s.New)
			}
		})
	}
}

// highFinding is a finding of the High tab (tier top) that is not Urgent: a
// critical flaw of a dev dependency (ruling R668). It has a fix.
func highFinding(vuln string) Finding {
	return repoFinding("/code/tool", vuln, Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode, Dev: true})
}

// TestANewHighFindingIsSummaryNews checks ruling R789: the summary announces
// a new finding of the High tab, records it on the summary channel and
// counts it as open.
func TestANewHighFindingIsSummaryNews(t *testing.T) {
	f := highFinding("CVE-2026-2001")
	if f.Tier != Top {
		t.Fatalf("the High finding has tier %s, want top", f.Tier)
	}
	s, rec := BuildSummary([]Finding{f}, nil, day0.Add(-24*time.Hour), day0)
	if !slices.Equal(vulnIDs(s.New), []string{"CVE-2026-2001"}) || !s.Due || s.Weekly || s.Open != 1 || s.NewUrgent != 0 {
		t.Errorf("summary = %+v, want the High finding as news, due, 1 open, no Urgent news", s)
	}
	if r := rec[f.Key]; len(rec) != 1 || r.Channel != ChannelSummary || r.Tier != Top {
		t.Errorf("recorded %v, want the High finding on the summary channel", rec)
	}
}

// TestAnUrgentFindingIsNotSummaryNews checks ruling R789: an Urgent finding
// with a fix is told by its alert, so the summary only counts it as open,
// whether it alerted already or the next scan alerts for it (ruling R75).
func TestAnUrgentFindingIsNotSummaryNews(t *testing.T) {
	high := highFinding("CVE-2026-2001")
	urgent := summaryFindings()[1]
	fs := []Finding{high, urgent}
	tests := []struct {
		name string
		sent map[string]Sent
	}{
		{"it alerted", rowsOf([]Finding{urgent}, ChannelAlert, day0.Add(-48*time.Hour))},
		{"the next scan alerts for it", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, rec := BuildSummary(fs, tc.sent, day0.Add(-24*time.Hour), day0)
			if !slices.Equal(vulnIDs(s.New), []string{"CVE-2026-2001"}) || s.Open != 2 || s.NewUrgent != 0 {
				t.Errorf("summary = %+v, want only the High finding as news and 2 open", s)
			}
			if _, ok := rec[urgent.Key]; ok {
				t.Errorf("recorded %v, want no row for the Urgent finding", rec)
			}
		})
	}
}

// TestATopFindingToldBeforeIsNotNewAgain checks that a High finding that a
// summary or an alert told is no news while it does not become more urgent
// (ruling R28), and still counts as open.
func TestATopFindingToldBeforeIsNotNewAgain(t *testing.T) {
	f := highFinding("CVE-2026-2001")
	for _, ch := range []string{ChannelSummary, ChannelAlert} {
		t.Run(ch, func(t *testing.T) {
			s, rec := BuildSummary([]Finding{f}, rowsOf([]Finding{f}, ch, day0.Add(-48*time.Hour)), day0.Add(-24*time.Hour), day0)
			if len(s.New) != 0 || len(rec) != 0 || s.Due || s.Open != 1 {
				t.Errorf("summary = %+v, recorded %v, want no news, not due and 1 open", s, rec)
			}
		})
	}
}

// TestTheWeeklySummaryCountsHighFindingsAsOpen checks the weekly rule of
// ruling R789: a told High finding that stays open gives the weekly summary,
// which names it.
func TestTheWeeklySummaryCountsHighFindingsAsOpen(t *testing.T) {
	f := highFinding("CVE-2026-2001")
	sent := rowsOf([]Finding{f}, ChannelSummary, day0.Add(-30*24*time.Hour))
	s, _ := BuildSummary([]Finding{f}, sent, day0.Add(-8*24*time.Hour), day0)
	if !s.Due || !s.Weekly || s.Open != 1 || s.Top != "Update lodash to 4.17.21" {
		t.Errorf("summary = %+v, want a weekly summary with 1 open that names the High finding", s)
	}
}

// TestTheSummaryCountsItsUrgentNews checks NewUrgent, which keeps the word
// "high" out of the title when the news holds an Urgent item: an Urgent
// finding with no fix, which does not alert, or an Urgent finding that the
// first scan saw (ruling R789).
func TestTheSummaryCountsItsUrgentNews(t *testing.T) {
	high := highFinding("CVE-2026-2001")
	noFix := repoFinding("/code/app", "CVE-2026-1004", Facts{Severity: feed.SeverityCritical, Confidence: "certain", Class: ClassCode, KEV: true, NoFix: true})
	seen := summaryFindings()[1]
	tests := []struct {
		name          string
		fs            []Finding
		sent          map[string]Sent
		wantNew       int
		wantNewUrgent int
	}{
		{"only High news", []Finding{high}, nil, 1, 0},
		{"an Urgent finding with no fix", []Finding{high, noFix}, nil, 2, 1},
		{"an Urgent finding with a fix that the first scan saw", []Finding{high, seen}, rowsOf([]Finding{seen}, ChannelFirst, day0.Add(-time.Hour)), 2, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := BuildSummary(tc.fs, tc.sent, time.Time{}, day0)
			if len(s.New) != tc.wantNew || s.NewUrgent != tc.wantNewUrgent {
				t.Errorf("summary = %+v, want %d news with %d Urgent", s, tc.wantNew, tc.wantNewUrgent)
			}
		})
	}
}

// TestAHighMemberOfAGroupThatAlertedIsNotSummaryNews checks the group rule
// of ruling R71 with the High tab in the summary (ruling R789): the alert of
// a group lists its High members too, so a High member that is more urgent
// than the alerting members is no news in the next summary.
func TestAHighMemberOfAGroupThatAlertedIsNotSummaryNews(t *testing.T) {
	urgent := appVuln("Chrome", "CVE-2026-3001", "121.0", feed.SeverityCritical, false)
	member := appVuln("Chrome", "CVE-2026-3002", "121.0", feed.SeverityHigh, true)
	member.Facts.Confidence = match.NotSure
	member.Tier = Tier(member.Facts)
	if urgent.Tier != Notify || member.Tier != Top || NotifyID(urgent) != NotifyID(member) {
		t.Fatalf("tiers %s and %s, IDs %s and %s; want notify and top in one group", urgent.Tier, member.Tier, NotifyID(urgent), NotifyID(member))
	}
	fs := []Finding{urgent, member}
	alerts, sent := Notifications(fs, nil, day0.Add(-time.Hour), false, nil)
	if len(alerts) != 1 {
		t.Fatalf("alerts = %+v, want one group alert", alerts)
	}
	if s, rec := BuildSummary(fs, sent, day0.Add(-24*time.Hour), day0); len(s.New) != 0 || len(rec) != 0 {
		t.Errorf("summary = %+v, recorded %v; want no news after the group alert", s, rec)
	}
}

// TestAHighRowNeverSilencesALaterProvenThreat checks the alert merge of
// ruling R789. A not sure High member in KEV of a group that alerted gets a
// row, from the summary or from the group pass. A later certain KEV flaw
// with a fix of the same group is a proven threat and must still alert,
// although the merge of every row already says KEV.
func TestAHighRowNeverSilencesALaterProvenThreat(t *testing.T) {
	urgent := appVuln("Chrome", "CVE-2026-3001", "121.0", feed.SeverityCritical, false)
	member := appVuln("Chrome", "CVE-2026-3002", "121.0", feed.SeverityHigh, true)
	member.Facts.Confidence = match.NotSure
	member.Tier = Tier(member.Facts)
	threat := appVuln("Chrome", "CVE-2026-3003", "121.0", feed.SeverityCritical, true)
	if member.Tier != Top || !Alerts(threat) || NotifyID(threat) != NotifyID(member) {
		t.Fatalf("member tier %s, threat alerts %v; want a High member and a proven threat in one group", member.Tier, Alerts(threat))
	}
	t0 := day0.Add(-72 * time.Hour)
	recordedBySummary := func() map[string]Sent {
		_, sent := Notifications([]Finding{urgent}, nil, t0, false, nil)
		_, rec := BuildSummary([]Finding{urgent, member}, sent, t0, t0.Add(24*time.Hour))
		if _, ok := rec[member.Key]; !ok {
			t.Fatalf("the summary recorded %v, want the High member that became more urgent", rec)
		}
		maps.Copy(sent, rec)
		return sent
	}
	recordedByTheGroupPass := func() map[string]Sent {
		_, sent := Notifications([]Finding{urgent, member}, nil, t0, false, nil)
		if _, ok := sent[member.Key]; !ok {
			t.Fatalf("the group alert recorded %v, want the High member too", sent)
		}
		return sent
	}
	for name, sent := range map[string]func() map[string]Sent{"by the summary": recordedBySummary, "by the group pass": recordedByTheGroupPass} {
		t.Run(name, func(t *testing.T) {
			got, _ := Notifications([]Finding{urgent, member, threat}, sent(), day0, false, nil)
			if len(got) != 1 || !slices.Contains(got[0].FindingKeys, threat.Key) {
				t.Errorf("alerts = %+v, want one alert for the group with the proven threat", got)
			}
		})
	}
}

// day0 is a fixed time that the summary tests count from.
var day0 = time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)

// TestTheWeeklySummary checks that a summary with no new item comes once a
// week while due findings stay open, and never when none is open.
func TestTheWeeklySummary(t *testing.T) {
	fs := summaryFindings()
	sent := rowsOf(fs, ChannelSummary, day0.Add(-30*24*time.Hour))
	days := func(d int) time.Time { return day0.Add(-time.Duration(d) * 24 * time.Hour) }
	tests := []struct {
		name       string
		fs         []Finding
		last       time.Time
		wantDue    bool
		wantWeekly bool
	}{
		{"8 days after the last summary", fs, days(8), true, true},
		{"7 days after the last summary", fs, days(7), true, true},
		{"6 days after the last summary", fs, days(6), false, false},
		{"no summary yet", fs, time.Time{}, true, true},
		{"nothing open", nil, days(8), false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, rec := BuildSummary(tc.fs, sent, tc.last, day0)
			if s.Due != tc.wantDue || s.Weekly != tc.wantWeekly || len(s.New) != 0 || len(rec) != 0 {
				t.Errorf("summary = %+v, recorded %v, want due %v and weekly %v with nothing new", s, rec, tc.wantDue, tc.wantWeekly)
			}
			if s.New == nil {
				t.Error("new is nil, want an empty list, so the JSON shows []")
			}
		})
	}
}

func TestTheSummaryRecordsItsFindingsOnTheSummaryChannel(t *testing.T) {
	fs := summaryFindings()
	_, rec := BuildSummary(fs, rowsOf(fs, ChannelFirst, day0.Add(-time.Hour)), time.Time{}, day0)
	if got := slices.Sorted(maps.Keys(rec)); !slices.Equal(got, slices.Sorted(slices.Values(keysOf(fs)))) {
		t.Fatalf("recorded %v, want every due finding", got)
	}
	for _, f := range fs {
		r := rec[f.Key]
		if r.Channel != ChannelSummary || !r.Date.Equal(day0) || r.VulnID != NotifyID(f) || r.Tier != f.Tier {
			t.Errorf("recorded %+v for %s, want channel summary, dated now, under its notify ID with its tier", r, f.Key)
		}
	}
}

// TestTheFirstSummaryListsWhatTheFirstScanSaw checks ruling R69: the first
// scan never alerts and its due findings go into the first summary. Its row
// on channel first keeps later scans from alerting, but it does not count as
// told.
func TestTheFirstSummaryListsWhatTheFirstScanSaw(t *testing.T) {
	f := notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)
	sent := rowsOf([]Finding{f}, ChannelFirst, day0.Add(-time.Hour))
	s, rec := BuildSummary([]Finding{f}, sent, time.Time{}, day0)
	if !slices.Equal(vulnIDs(s.New), []string{macGroupID}) || rec[f.Key].Channel != ChannelSummary {
		t.Errorf("summary = %+v, recorded %v, want the macOS group new and recorded on the summary channel", s, rec)
	}
}

// TestTheSummaryLeavesWhatAlertsToTheAlert checks ruling R75: a finding that
// the next recording scan alerts for is not a summary item, because a dry
// scan followed by a recorded summary would record a summary row for it and
// so silence its alert. That holds for a finding never told, one that became
// more urgent since a summary told it, and one whose fix came. It still counts
// as open. With a row on channel first it is in the first summary, and a
// finding used by attackers with no fix does not alert, so it waits in the
// summary.
func TestTheSummaryLeavesWhatAlertsToTheAlert(t *testing.T) {
	code := func(facts Facts) Finding {
		facts.Severity, facts.Confidence, facts.Class = feed.SeverityCritical, "certain", ClassCode
		return repoFinding("/code/app", "CVE-2026-1004", facts)
	}
	critical, kev, kevNoFix := code(Facts{}), code(Facts{KEV: true}), code(Facts{KEV: true, NoFix: true})
	told := func(f Finding, ch string) map[string]Sent { return rowsOf([]Finding{f}, ch, day0.Add(-48*time.Hour)) }
	tests := []struct {
		name    string
		f       Finding
		sent    map[string]Sent
		wantNew bool
	}{
		{"an untold KEV flaw with a fix", kev, nil, false},
		{"a critical flaw told in a summary that is now in KEV with a fix", kev, told(critical, ChannelSummary), false},
		{"a KEV flaw told in a summary with no fix whose fix came", kev, told(kevNoFix, ChannelSummary), false},
		{"a KEV flaw with a fix that the first scan saw", kev, told(kev, ChannelFirst), true},
		{"an untold KEV flaw with no fix", kevNoFix, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, rec := BuildSummary([]Finding{tc.f}, tc.sent, day0.Add(-time.Hour), day0)
			if got := len(s.New) == 1; got != tc.wantNew || len(rec) == 1 != tc.wantNew || s.Open != 1 {
				t.Errorf("summary = %+v, recorded %v; want new %v and 1 open", s, rec, tc.wantNew)
			}
		})
	}
}

// TestASummaryItemSaysWhetherItIsMaliciousOrExploited checks the two flags
// that order the items: a malicious package, and a flaw that attackers use by
// KEV or by a vendor note (ruling R69).
func TestASummaryItemSaysWhetherItIsMaliciousOrExploited(t *testing.T) {
	code := func(facts Facts) Finding {
		facts.Severity, facts.Confidence, facts.Class = feed.SeverityCritical, "certain", ClassCode
		f := repoFinding("/code/app", "CVE-2026-1003", facts)
		if facts.Malicious {
			f.Kind = KindMalicious
		}
		f.AppleExploited = facts.VendorExploited
		return f
	}
	tests := []struct {
		name                         string
		f                            Finding
		wantMalicious, wantExploited bool
	}{
		{"a critical flaw", code(Facts{}), false, false},
		{"a KEV flaw", code(Facts{KEV: true}), false, true},
		{"a flaw with a vendor note", code(Facts{VendorExploited: true}), false, true},
		{"a malicious package", code(Facts{Malicious: true}), true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// A row on channel first makes the finding an item of the first
			// summary; with no row it would alert and not be an item (R75).
			first := rowsOf([]Finding{tc.f}, ChannelFirst, day0.Add(-time.Hour))
			s, _ := BuildSummary([]Finding{tc.f}, first, time.Time{}, day0)
			if len(s.New) != 1 || s.New[0].Malicious != tc.wantMalicious || s.New[0].Exploited != tc.wantExploited {
				t.Errorf("new = %+v, want malicious %v and exploited %v", s.New, tc.wantMalicious, tc.wantExploited)
			}
		})
	}
}

// TestTheStuckEngineReminderIsInTheSummary checks ruling R67, which R69 moved
// into the summary: a told engine group of a host browser is reminded when
// its installed engine version is 30 days old, the last notification is 30
// days old and a due engine finding came after it; never only because time
// went by, a member was already in a notification, or the group is not an
// engine.
func TestTheStuckEngineReminderIsInTheSummary(t *testing.T) {
	be := match.ReasonBrowserEngine
	t0 := day0
	day := func(d int) time.Time { return t0.Add(time.Duration(d) * 24 * time.Hour) }
	// engine is an Arc engine finding first seen on day d.
	engine := func(vuln, fix, level string, kev bool, d int) Finding {
		f := arcEngine(vuln, fix, level, kev, be)
		f.FirstSeen = day(d)
		return f
	}
	// on155 is a finding of the engine after Arc moved it to a Chromium that
	// is still behind: the key holds the new version, first seen on day d.
	on155 := func(f Finding, d int) Finding {
		f.Component.Version = "155.0.7000.1"
		f.Key = strings.Replace(f.Key, "154.0.8037.98", "155.0.7000.1", 1)
		f.FirstSeen = day(d)
		return f
	}
	withFix := func(f Finding, fix string) Finding {
		f.Fix = match.Fix{Version: fix}
		return f
	}
	// summary is the summary of the day, one day after the last one, so a
	// weekly summary never hides what the test checks.
	summary := func(fs []Finding, sent map[string]Sent, at time.Time) ([]Notification, map[string]Sent) {
		s, rec := BuildSummary(fs, sent, at.Add(-24*time.Hour), at)
		return s.New, rec
	}
	critical := engine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, 0)
	high := engine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, 0)
	// The due engine finding has a fix, so it alerts at once, not sure
	// (ruling R788), and that alert is the last notification of the group.
	// The alert lists the high member, which is in the High tab, so it
	// records it too (ruling R789).
	_, first := Notifications([]Finding{critical, high}, nil, t0, false, nil)
	if len(first) != 2 || !first[critical.Key].Date.Equal(t0) || !first[high.Key].Date.Equal(t0) {
		t.Fatalf("first scan recorded %v, want both members at t0", first)
	}
	new31 := engine("CVE-2026-0003", "157.0.8103.38", feed.SeverityCritical, false, 31)

	// A member first seen on day 10 is in the KEV item of day 20, which
	// records only the KEV finding. The KEV flaw has no fix yet, so it does
	// not alert and the summary lists it (ruling R75).
	member := engine("CVE-2026-0004", "155.0.7800.10", feed.SeverityCritical, false, 10)
	kev20 := engine("CVE-2026-0005", "", feed.SeverityHigh, true, 20)
	afterKEV := maps.Clone(first)
	notes, rec := summary([]Finding{critical, high, member, kev20}, first, day(20))
	if len(notes) != 1 || !slices.Contains(notes[0].FindingKeys, member.Key) || len(rec) != 1 {
		t.Fatalf("day 20 gave %+v and recorded %v, want a KEV item with the member and one row", notes, rec)
	}
	maps.Copy(afterKEV, rec)

	formula := func(vuln string) Finding {
		f := folderTool(inventory.KindFormula, "openssl", "3.6.4", "/opt/homebrew/Cellar/openssl@3/3.6.4_1")
		f.VulnID, f.Key = vuln, f.Key+"|"+vuln
		return f
	}
	_, formulaSent := summary([]Finding{formula("CVE-2026-0010")}, nil, t0)

	tests := []struct {
		name      string
		sent      map[string]Sent
		fs        []Finding
		at        time.Time
		wantTitle string // empty means no new item
		wantRec   []string
	}{
		{"an unchanged engine with a new finding after 31 days gives a reminder", first,
			[]Finding{critical, high, new31}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 3 majors behind Chrome 157.0.8103.38, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"29 days give nothing", first,
			[]Finding{critical, high, engine("CVE-2026-0003", "157.0.8103.38", feed.SeverityCritical, false, 29)}, day(29), "", nil},
		{"an engine moved to 155 on day 5 and still behind is reminded on day 40", first,
			[]Finding{on155(critical, 5), on155(high, 5), on155(new31, 40)}, day(40),
			"arc: Chromium 155.0.7000.1 has not changed in 35 days, 2 majors behind Chrome 157.0.8103.38, 3 vulnerabilities, 2 critical, not sure",
			// The critical finding has a new key on 155, first seen after the
			// notification, so it is new by the rule too.
			slices.Sorted(slices.Values([]string{on155(critical, 5).Key, on155(new31, 40).Key}))},
		{"an engine moved to 155 on day 5 is too young on day 30", first,
			[]Finding{on155(critical, 5), on155(high, 5), on155(new31, 30)}, day(30), "", nil},
		{"a member that was in a KEV item is not new", afterKEV,
			[]Finding{critical, high, member, kev20}, day(50), "", nil},
		{"sent findings that left the list do not silence a reminder", first,
			[]Finding{high, new31}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 3 majors behind Chrome 157.0.8103.38, 2 vulnerabilities, 1 critical, not sure",
			[]string{new31.Key}},
		{"one major behind is singular", first,
			[]Finding{critical, high, withFix(new31, "155.0.7800.20")}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 1 major behind Chrome 155.0.7800.20, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"a fix in the same major says only behind", first,
			[]Finding{withFix(critical, "154.0.8037.100"), withFix(high, "154.0.8037.100"), withFix(new31, "154.0.8037.120")}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, behind Chrome 154.0.8037.120, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"no engine fix leaves the behind part out", first,
			[]Finding{withFix(critical, ""), withFix(high, ""), withFix(new31, "")}, day(31),
			"arc: Chromium 154.0.8037.98 has not changed in 31 days, 3 vulnerabilities, 2 critical, not sure",
			[]string{new31.Key}},
		{"no new due engine finding gives nothing", first, []Finding{critical, high}, day(31), "", nil},
		{"a formula group never gets a reminder", formulaSent, []Finding{formula("CVE-2026-0010"), formula("CVE-2026-0011")}, day(31), "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, rec := summary(tc.fs, tc.sent, tc.at)
			if tc.wantTitle == "" {
				if len(got) != 0 || len(rec) != 0 {
					t.Errorf("new %+v and recorded %v, want nothing", got, rec)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("new = %+v, want one reminder", got)
			}
			n := got[0]
			if !n.Reminder || !n.NotSure || n.Title != tc.wantTitle {
				t.Errorf("item = %+v, want a not sure reminder titled %q", n, tc.wantTitle)
			}
			if n.Action != "Update or relaunch arc. If arc is up to date, the delay comes from arc." {
				t.Errorf("action = %q, want the reminder action", n.Action)
			}
			if want := keysOf(tc.fs); !slices.Equal(n.FindingKeys, slices.Sorted(slices.Values(want))) {
				t.Errorf("keys = %v, want every member %v", n.FindingKeys, want)
			}
			if got := slices.Sorted(maps.Keys(rec)); !slices.Equal(got, tc.wantRec) {
				t.Errorf("recorded %v, want %v", got, tc.wantRec)
			}
			for key, r := range rec {
				if !r.Date.Equal(tc.at) || r.Tier != Top || r.Channel != ChannelSummary {
					t.Errorf("recorded %+v for %s, want tier top on the summary channel dated now", r, key)
				}
			}
		})
	}

	t.Run("a reminder waits 30 days again and needs another new finding", func(t *testing.T) {
		sent := maps.Clone(first)
		_, rec := summary([]Finding{critical, high, new31}, sent, day(31))
		maps.Copy(sent, rec)
		another := engine("CVE-2026-0006", "157.0.8103.38", feed.SeverityCritical, false, 32)
		if got, _ := summary([]Finding{critical, high, new31, another}, sent, day(32)); len(got) != 0 {
			t.Errorf("day 32 gave %+v, want nothing", got)
		}
		got, _ := summary([]Finding{critical, high, new31, another}, sent, day(62))
		if len(got) != 1 || !got[0].Reminder || !strings.Contains(got[0].Title, "has not changed in 62 days") {
			t.Errorf("day 62 gave %+v, want one reminder that counts from the first sight of the engine", got)
		}
	})

	t.Run("a new KEV engine finding with no fix is new on the normal path", func(t *testing.T) {
		// At day 31 a reminder would be due too; the normal path wins.
		for _, d := range []int{10, 31} {
			kev := engine("CVE-2026-0007", "", feed.SeverityHigh, true, d)
			got, _ := summary([]Finding{critical, high, kev}, first, day(d))
			if len(got) != 1 || got[0].Reminder || !got[0].KEV {
				t.Errorf("day %d gave %+v, want one KEV item that is not a reminder", d, got)
			}
		}
	})

	t.Run("a new KEV engine finding with a fix is left to its alert", func(t *testing.T) {
		// It alerts (ruling R69), so it is no item, and its group gets no
		// reminder whose row would silence the alert (ruling R75).
		kev := engine("CVE-2026-0007", "157.0.8103.38", feed.SeverityHigh, true, 31)
		if got, rec := summary([]Finding{critical, high, kev}, first, day(31)); len(got) != 0 || len(rec) != 0 {
			t.Errorf("day 31 gave %+v and recorded %v, want nothing", got, rec)
		}
	})
}

// TestASummaryItemOfAnEngineWithNoFixNamesNoFix checks the engine title of
// ruling R66 in the summary, where an engine group with no fix now goes
// (ruling R69): it names the engine and no upstream fix.
func TestASummaryItemOfAnEngineWithNoFixNamesNoFix(t *testing.T) {
	f := arcEngine("CVE-2026-0001", "", feed.SeverityCritical, false, match.ReasonBrowserEngine)
	f.Action = Action{Type: ActionRemoveOrMitigate, Title: "No fix exists: remove arc or limit its use"}
	s, _ := BuildSummary([]Finding{f}, nil, time.Time{}, now)
	if len(s.New) != 1 || s.New[0].Title != "arc: Chromium 154.0.8037.98, 1 vulnerability, 1 critical, not sure" || !s.New[0].NotSure {
		t.Errorf("summary items = %+v, want the engine title with no fix, not sure", s.New)
	}
}

func TestAPulledImageThatWaitsIsNotInTheSummary(t *testing.T) {
	mk := func(rule2 bool) Finding {
		f := pullFinding("node:22", nodeRelease("22", "", "node:22"), time.Time{})
		f.Severity, f.Exposed, f.Key = feed.Severity{Level: feed.SeverityCritical}, true, "k1"
		f.Facts, f.Tier = FactsOf(f), Tier(FactsOf(f))
		if rule2 {
			f = waitingImage(t, "node:22", "22", func(f *Finding) { f.Exposed, f.Key = true, "k1" })
		}
		return f
	}
	if f := mk(false); f.Tier != Notify {
		t.Fatalf("the control finding has tier %s, want notify", f.Tier)
	}
	// The control needs the first scan's row: with none it would alert
	// (ruling R788) and not be an item.
	control := mk(false)
	if s, _ := BuildSummary([]Finding{control}, rowsOf([]Finding{control}, ChannelFirst, now.Add(-time.Hour)), time.Time{}, now); len(s.New) != 1 {
		t.Fatalf("the control finding is not in the summary: %+v", s)
	}
	if s, rec := BuildSummary([]Finding{mk(true)}, nil, time.Time{}, now); len(s.New) != 0 || len(rec) != 0 {
		t.Errorf("summary = %+v, recorded %v; want no item for a finding that waits", s, rec)
	}
}

// TestTheSummaryNamesTheMostUrgentOpenItem checks Summary.Top, which the
// weekly reminder shows (ruling R703): the action of the first open due item
// in the order of a summary, told or not, so a weekly summary with nothing
// new still has one. The exploited Safari item has the highest notify ID of
// the three, so only the rank puts it first, and it alerts, so only the open
// list holds it.
func TestTheSummaryNamesTheMostUrgentOpenItem(t *testing.T) {
	safari := appVuln("Safari", "CVE-2026-9000", "18.0", feed.SeverityCritical, true)
	fs := append(summaryFindings(), safari)
	told := rowsOf(fs, ChannelSummary, day0.Add(-30*24*time.Hour))
	cases := []struct {
		name string
		fs   []Finding
		sent map[string]Sent
		last time.Time
		want string
	}{
		{"the exploited item outranks the two critical ones", fs, nil, time.Time{}, "Update Safari to 18.0"},
		{"a weekly summary with nothing new", fs, told, day0.Add(-8 * 24 * time.Hour), "Update Safari to 18.0"},
		{"the critical items alone, first by notify ID", summaryFindings(), nil, time.Time{}, "Update lodash to 4.17.21"},
		{"nothing open", nil, nil, time.Time{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if s, _ := BuildSummary(c.fs, c.sent, c.last, day0); s.Top != c.want {
				t.Errorf("Top = %q, want %q (summary %+v)", s.Top, c.want, s)
			}
		})
	}
}
