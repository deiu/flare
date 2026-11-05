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
		{"engine finding critical, not exploited", engine(Facts{Confidence: "not_sure", Class: ClassTool, Severity: feed.SeverityCritical, Exposed: true}), false},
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
}

// TestATomorrowMarkEndsOnlyWhenTheFindingGetsWorse checks the end rule of
// the "Tomorrow" mark (things design, section 5): the mark ends at once when
// a finding of the thing is more urgent than at the mark, or its fix came.
func TestATomorrowMarkEndsOnlyWhenTheFindingGetsWorse(t *testing.T) {
	at := Sent{Tier: Top, Facts: Facts{Confidence: "certain", Class: ClassTool, Severity: feed.SeverityHigh}}
	with := func(change func(*Sent)) Sent {
		s := at
		change(&s)
		return s
	}
	tests := []struct {
		name     string
		old, cur Sent
		want     bool
	}{
		{"the same facts hold the mark", at, at, false},
		{"a higher tier ends it", at, with(func(s *Sent) { s.Tier = Notify }), true},
		{"a new KEV entry ends it", at, with(func(s *Sent) { s.Facts.KEV = true }), true},
		{"a higher severity ends it", at, with(func(s *Sent) { s.Facts.Severity = feed.SeverityCritical }), true},
		{"a newly exposed finding ends it", at, with(func(s *Sent) { s.Facts.Exposed = true }), true},
		{"a fix that came ends it", with(func(s *Sent) { s.Facts.NoFix = true }), at, true},
		{"a lower severity holds it", at, with(func(s *Sent) { s.Facts.Severity = feed.SeverityMedium }), false},
		{"a fix that went holds it", at, with(func(s *Sent) { s.Facts.NoFix = true }), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EndsTomorrow(tt.old, tt.cur); got != tt.want {
				t.Errorf("EndsTomorrow = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestAReturningFindingAlertsAgainOnlyWhenItAlerts checks the returning
// keys of Notifications: a finding whose "Tomorrow" mark ended alerts again
// although its alert was sent, and a returning finding that is no alert
// stays with the summary.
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
	if got, _ := Notifications([]Finding{critical}, nil, now, false, map[string]bool{critical.Key: true}); len(got) != 0 {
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
