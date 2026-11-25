package finding

import (
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func TestWhichFindingsAlert(t *testing.T) {
	// withFacts builds a finding whose tier comes from its facts, as Build does.
	withFacts := func(facts Facts, fix match.Fix) Finding {
		f := Finding{Facts: facts, Fix: fix}
		f.Tier = Tier(facts)
		return f
	}
	engine := func(facts Facts) Finding {
		f := withFacts(facts, match.Fix{Version: "2"})
		f.Component = inventory.Component{Kind: inventory.KindApp, Name: "Arc", App: &inventory.AppInfo{HostProduct: "chrome"}}
		f.Reasons = []string{match.ReasonBrowserEngine}
		// The engine finding is not sure, so its own tier is not Notify.
		f.Tier = Top
		return f
	}
	hasFix := match.Fix{Version: "2"}
	tests := []struct {
		name string
		f    Finding
		want bool
	}{
		{"certain KEV with a fix", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh}, hasFix), true},
		{"certain KEV without a fix", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh, NoFix: true}, match.Fix{NoFix: true}), false},
		{"certain vendor note with a fix", withFacts(Facts{Confidence: "certain", VendorExploited: true, Class: ClassTool, Severity: feed.SeverityHigh}, hasFix), true},
		{"certain malicious without a fix", withFacts(Facts{Confidence: "certain", Malicious: true, Class: ClassCode, NoFix: true}, match.Fix{NoFix: true}), true},
		{"certain critical exposed, not exploited", withFacts(Facts{Confidence: "certain", Exposed: true, Class: ClassTool, Severity: feed.SeverityCritical}, hasFix), false},
		{"certain critical code runtime dependency", withFacts(Facts{Confidence: "certain", Class: ClassCode, Severity: feed.SeverityCritical}, hasFix), false},
		{"not sure KEV", withFacts(Facts{Confidence: "not_sure", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh}, hasFix), false},
		{"engine finding with KEV and a fix", engine(Facts{Confidence: "not_sure", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh}), true},
		{"engine finding with KEV and an unknown fix", engine(Facts{Confidence: "not_sure", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh, FixUnknown: true}), false},
		{"engine finding critical, not exploited", engine(Facts{Confidence: "not_sure", Class: ClassTool, Severity: feed.SeverityCritical, Exposed: true}), false},
		{"a pulled image that waits never alerts", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassImage, Severity: feed.SeverityHigh, PullWaits: true}, hasFix), false},
		{"hidden finding", withFacts(Facts{Confidence: "certain", KEV: true, Class: ClassTool, Severity: feed.SeverityLow, EOL: false}, hasFix), false},
	}
	// The last row is hidden by its tier, whatever its facts say.
	tests[len(tests)-1].f.Tier = Hidden
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Alerts(tt.f); got != tt.want {
				t.Errorf("Alerts = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAFixThatComesIsSeenOnlyWhenTheOldFactsHadNone(t *testing.T) {
	if !fixCame(Facts{NoFix: true}, Facts{}) {
		t.Error("a fix that came was not seen")
	}
	if fixCame(Facts{}, Facts{}) || fixCame(Facts{NoFix: true}, Facts{NoFix: true}) || fixCame(Facts{}, Facts{NoFix: true}) {
		t.Error("fixCame is true without a change from no fix to a fix")
	}
	if !fixCame(Facts{FixUnknown: true}, Facts{}) {
		t.Error("a fix that came after an unknown fix was not seen")
	}
}

// TestNoFixThatBecomesAnUnknownFixIsNotNews checks M3 of the agent dry run: a
// stored row from before the change says no fix, and the first scan after it
// says the fix is unknown. Neither has a fix to give, so it is not "a fix
// came" and no alert, also through the merge of the rows of one ID.
func TestNoFixThatBecomesAnUnknownFixIsNotNews(t *testing.T) {
	cur := Facts{Confidence: "not_sure", KEV: true, Class: ClassTool, Severity: feed.SeverityHigh, FixUnknown: true}
	old := cur
	old.NoFix, old.FixUnknown = true, false
	if fixCame(old, cur) {
		t.Error("no fix to an unknown fix reads as a fix that came")
	}
	sent := map[string]Sent{
		"a": {VulnID: "CVE-1", Tier: Top, Facts: old},
		"b": {VulnID: "CVE-1", Tier: List, Facts: cur},
	}
	if fixCame(sentByVuln(sent)["CVE-1"].Facts, cur) {
		t.Error("the merge of a no fix row and an unknown fix row reads as a fix")
	}
}

// TestATomorrowMarkEndsOnlyWhenTheFindingGetsWorse checks the end rule of
// the "Tomorrow" mark (things design, section 5): the notify-once rule of
// R28, R69 and R71 with the mark's entries in place of the sent rows, and,
// for a notify ID that the mark never saw, an alert or a higher tier.
func TestATomorrowMarkEndsOnlyWhenTheFindingGetsWorse(t *testing.T) {
	// entries is what a mark keeps of findings: the notify ID, the tier and
	// the facts of each key.
	entries := func(fs ...Finding) map[string]Sent {
		out := map[string]Sent{}
		for _, f := range fs {
			out[f.Key] = Sent{VulnID: NotifyID(f), Tier: f.Tier, Facts: f.Facts}
		}
		return out
	}
	high := Facts{Severity: feed.SeverityHigh, Confidence: "certain", Class: ClassCode}
	code := func(vuln string, change func(*Finding)) Finding {
		f := repoFinding("/code/app", vuln, high)
		f.Tier = Top
		if change != nil {
			change(&f)
		}
		return f
	}
	base := code("CVE-1", nil)
	noFix := code("CVE-1", func(f *Finding) { f.Facts.NoFix = true })
	// A partial macOS update that is still behind: 15.5 to 15.6, with the
	// fix at 15.7, gives a new key in the same group.
	mac155, mac156 := notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true), notifyRelease("SOFA-macOS-15.7", "15.7", "15.6", true)
	// Two flaws of one app are one group; one grows but stays below the
	// critical one.
	low, critical := appVuln("Chrome", "CVE-1", "121.0", feed.SeverityLow, false), appVuln("Chrome", "CVE-2", "121.0", feed.SeverityCritical, false)
	lowToHigh := low
	lowToHigh.Facts.Severity = feed.SeverityHigh
	// One member of the group had no fix at the mark and has one now; the
	// other had one, so the merge already had a fix (ruling R71).
	unfixed := appVuln("Chrome", "CVE-3", "", feed.SeverityHigh, false)
	fixed := appVuln("Chrome", "CVE-3", "122.0", feed.SeverityHigh, false)
	tests := []struct {
		name   string
		stored map[string]Sent
		f      Finding
		want   bool
	}{
		{"the same facts hold the mark", entries(base), base, false},
		{"a higher tier ends it", entries(base), code("CVE-1", func(f *Finding) { f.Tier = Notify }), true},
		{"a new KEV entry ends it", entries(base), code("CVE-1", func(f *Finding) { f.Facts.KEV = true }), true},
		{"a higher severity ends it", entries(base), code("CVE-1", func(f *Finding) { f.Facts.Severity = feed.SeverityCritical }), true},
		{"a newly exposed finding ends it", entries(base), code("CVE-1", func(f *Finding) { f.Facts.Exposed = true }), true},
		{"a fix that came ends it", entries(noFix), base, true},
		{"a lower severity holds it", entries(base), code("CVE-1", func(f *Finding) { f.Facts.Severity = feed.SeverityMedium }), false},
		{"a fix that went holds it", entries(base), noFix, false},
		{"an OS update that is still behind holds it", entries(mac155), mac156, false},
		{"a member that grows below its group holds it", entries(low, critical), lowToHigh, false},
		{"a fix that came for one member of a group ends it", entries(unfixed, critical), fixed, true},
		{"a new flaw at the same tier holds it", entries(base), code("CVE-2", nil), false},
		{"a new flaw at a lower tier holds it", entries(base), code("CVE-2", func(f *Finding) { f.Tier = List }), false},
		{"a new flaw at a higher tier ends it", entries(base), code("CVE-2", func(f *Finding) { f.Tier = Notify }), true},
		{"a new flaw that alerts ends it at the same tier", entries(base), code("CVE-2", func(f *Finding) { f.Facts.KEV = true }), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EndsTomorrow(tt.stored, tt.f); got != tt.want {
				t.Errorf("EndsTomorrow = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestAReturningFindingAlertsAgainOnlyWhenItAlerts checks the returning
// keys of Notifications: a finding whose "Tomorrow" mark ended alerts again
// although its alert was sent, and a told returning finding that is not a
// proven threat stays quiet (ruling R788).
func TestAReturningFindingAlertsAgainOnlyWhenItAlerts(t *testing.T) {
	kev := kevMacOS()
	sent := alertRow(kev, ChannelAlert, now.Add(-time.Hour))
	if got, _ := Notifications([]Finding{kev}, sent, now, false, nil); len(got) != 0 {
		t.Fatalf("alerts = %+v with no returning key, want none", got)
	}
	got, rec := Notifications([]Finding{kev}, sent, now, false, map[string]bool{kev.Key: true})
	if len(got) != 1 || rec[kev.Key].Channel != ChannelAlert || !rec[kev.Key].Date.Equal(now) {
		t.Fatalf("alerts = %+v, recorded %v; want the alert again, recorded now", got, rec)
	}
	critical := appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityCritical, false)
	told := alertRow(critical, ChannelSummary, now.Add(-time.Hour))
	if got, _ := Notifications([]Finding{critical}, told, now, false, map[string]bool{critical.Key: true}); len(got) != 0 {
		t.Fatalf("alerts = %+v for a returning summary item, want none", got)
	}
}

// alertRow is the sent row of an alert about f, made at date.
func alertRow(f Finding, ch string, date time.Time) map[string]Sent {
	return map[string]Sent{f.Key: {VulnID: NotifyID(f), Tier: f.Tier, Facts: f.Facts, Date: date, Channel: ch}}
}

func TestAnOpenAlertGetsOneReminderAfterThreeDays(t *testing.T) {
	f := kevMacOS()
	t.Run("71 hours old", func(t *testing.T) {
		got, rec := Reminders([]Finding{f}, alertRow(f, ChannelAlert, now.Add(-71*time.Hour)), now)
		if len(got) != 0 || len(rec) != 0 {
			t.Errorf("reminders %+v and recorded %v, want none", got, rec)
		}
	})
	sent := alertRow(f, ChannelAlert, now.Add(-72*time.Hour))
	alert, _ := Notifications([]Finding{f}, nil, now, false, nil)
	got, rec := Reminders([]Finding{f}, sent, now)
	if len(got) != 1 || !got[0].Reminder || got[0].Title != "Still to do: "+alert[0].Title || got[0].VulnID != macGroupID {
		t.Fatalf("reminders = %+v, want one reminder titled after the alert %q", got, alert[0].Title)
	}
	row, ok := rec["reminder|"+f.Key]
	if len(rec) != 1 || !ok || row.Channel != ChannelReminder || row.VulnID != macGroupID || !row.Date.Equal(now) {
		t.Fatalf("recorded %v, want one reminder row under the alert's ID", rec)
	}
	both := map[string]Sent{f.Key: sent[f.Key], "reminder|" + f.Key: row}
	if again, _ := Reminders([]Finding{f}, both, now.Add(24*time.Hour)); len(again) != 0 {
		t.Errorf("a second reminder came: %+v", again)
	}
}

func TestAFixedAlertGetsNoReminder(t *testing.T) {
	f := kevMacOS()
	sent := alertRow(f, ChannelAlert, now.Add(-96*time.Hour))
	if got, rec := Reminders(nil, sent, now); len(got) != 0 || len(rec) != 0 {
		t.Errorf("reminders %+v and recorded %v for a finding that is gone, want none", got, rec)
	}
	waiting := appVuln("Chrome", "CVE-2026-0001", "121.0", feed.SeverityHigh, false)
	if got, _ := Reminders([]Finding{waiting}, alertRow(waiting, ChannelAlert, now.Add(-96*time.Hour)), now); len(got) != 0 {
		t.Errorf("a finding that no longer alerts got a reminder: %+v", got)
	}
}

func TestANewerAlertMovesTheReminder(t *testing.T) {
	f := kevMacOS()
	sent := alertRow(f, ChannelAlert, now.Add(-96*time.Hour))
	sent["newer"] = Sent{VulnID: macGroupID, Tier: Notify, Facts: f.Facts, Date: now.Add(-24 * time.Hour), Channel: ChannelAlert}
	if got, _ := Reminders([]Finding{f}, sent, now); len(got) != 0 {
		t.Errorf("a reminder came 1 day after the newer alert: %+v", got)
	}
}

func TestOnlyAnAlertRowStartsTheReminderClock(t *testing.T) {
	f := kevMacOS()
	for _, ch := range []string{ChannelFirst, ChannelSummary} {
		if got, _ := Reminders([]Finding{f}, alertRow(f, ch, now.Add(-96*time.Hour)), now); len(got) != 0 {
			t.Errorf("a row on channel %q gave a reminder: %+v", ch, got)
		}
	}
}

func TestAnUnusedImageNeverAlerts(t *testing.T) {
	build := func(unused bool) Finding {
		facts := Facts{Confidence: certain, KEV: true, Class: ClassImage, Severity: feed.SeverityHigh, ImageUnused: unused}
		return Finding{Facts: facts, Fix: match.Fix{Version: "2"}, Tier: Tier(facts)}
	}
	if !Alerts(build(false)) {
		t.Error("a certain KEV image finding with a fix and no proof of non-use does not alert, want alert")
	}
	if Alerts(build(true)) {
		t.Error("a finding of an unused image alerts, want none (R558)")
	}
}

func TestAMaliciousImagePackageAlertsOnlyInAUsedImage(t *testing.T) {
	build := func(unused bool) Finding {
		facts := Facts{Confidence: certain, Malicious: true, Class: ClassImage, Severity: feed.SeverityCritical, NoFix: true, ImageUnused: unused}
		return Finding{Facts: facts, Fix: match.Fix{NoFix: true}, Tier: Tier(facts)}
	}
	if used := build(false); used.Tier != Notify || !Alerts(used) {
		t.Errorf("used image: tier %s, alerts %v; want notify and an alert", used.Tier, Alerts(used))
	}
	if unused := build(true); unused.Tier != List || Alerts(unused) {
		t.Errorf("unused image: tier %s, alerts %v; want list and no alert", unused.Tier, Alerts(unused))
	}
}

func TestAPulledImageThatWaitsGetsNoReminder(t *testing.T) {
	f := waitingImage(t, "node:22", "22", func(f *Finding) { f.KEV = &feed.KEVInfo{} })
	f.Key = "k1"
	if f.Facts.PullWaits != true {
		t.Fatal("the finding does not wait")
	}
	if got, rec := Reminders([]Finding{f}, alertRow(f, ChannelAlert, now.Add(-96*time.Hour)), now); len(got) != 0 || len(rec) != 0 {
		t.Errorf("reminders %+v and recorded %v, want none", got, rec)
	}
}
