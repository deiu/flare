package finding

import (
	"testing"
	"time"
)

func TestFlareCannotSee(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	hours := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	const feedTitle = "No new security data for 3 days"
	const action = "Flare can miss new problems."

	steps := []struct {
		name         string
		feed, scan   time.Time
		st           BlindState
		at           time.Time
		wantTitle    string // empty: no alert
		wantSince    time.Time
		wantAlerted  bool
		wantNoAction bool
	}{
		{"a feed of 71 hours is fine", ago(71), now, BlindState{}, now, "", time.Time{}, false, true},
		{"a feed of 73 hours starts the period and waits", ago(73), now, BlindState{}, now, "", now, false, true},
		{"11 hours later it still waits", hours(11).Add(-73 * time.Hour), hours(11), BlindState{Since: now}, hours(11), "", now, false, true},
		{"12 hours later it alerts", hours(12).Add(-73 * time.Hour), hours(12), BlindState{Since: now}, hours(12), feedTitle, now, true, false},
		{"a told period does not alert again", hours(30).Add(-90 * time.Hour), hours(30), BlindState{Since: now, Alerted: true}, hours(30), "", now, true, true},
		{"a fresh feed ends the period", ago(1), now, BlindState{Since: ago(40), Alerted: true}, now, "", time.Time{}, false, true},
		{"an old scan with a fresh feed alerts after 12 hours", ago(1), ago(96), BlindState{Since: ago(12)}, now, "No scan has finished for 4 days", ago(12), true, false},
		{"no known feed leaves the scan age to decide", time.Time{}, ago(96), BlindState{Since: ago(13)}, now, "No scan has finished for 4 days", ago(13), true, false},
		{"no known feed and a fresh scan is fine", time.Time{}, now, BlindState{}, now, "", time.Time{}, false, true},
		{"the older age names the days", ago(100), ago(80), BlindState{Since: ago(12)}, now, "No new security data for 4 days", ago(12), true, false},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			n, got := Blind(s.feed, s.scan, s.st, s.at)
			if (n == nil) != (s.wantTitle == "") {
				t.Fatalf("alert = %+v, want title %q", n, s.wantTitle)
			}
			if n != nil && (n.VulnID != "flare:blind" || n.Title != s.wantTitle || n.Action != action) {
				t.Errorf("alert = %+v", n)
			}
			if !got.Since.Equal(s.wantSince) || got.Alerted != s.wantAlerted {
				t.Errorf("state = %+v, want since %v alerted %v", got, s.wantSince, s.wantAlerted)
			}
		})
	}
}

// The "Flare cannot see" alert names no app and counts days, and its body
// says what the person can lose. The words are the owner's (ruling R703),
// without the sentence that named the Health page, because the Health tab
// left Settings (ruling R820). Its body is the alert's Action, as for every
// alert.
func TestBlindWordsNameNoAppAndCountDays(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	for _, c := range []struct {
		name       string
		feed, scan time.Time
		title      string
	}{
		{"an old scan", ago(1), ago(96), "No scan has finished for 4 days"},
		{"an old feed", ago(100), ago(1), "No new security data for 4 days"},
	} {
		n, _ := Blind(c.feed, c.scan, BlindState{Since: ago(12)}, now)
		if n == nil || n.Title != c.title || n.Action != "Flare can miss new problems." {
			t.Errorf("%s: alert = %+v, want title %q", c.name, n, c.title)
		}
	}
}

// TestAWakingMacDoesNotAlertButAStuckPipelineDoes covers Review Focus 4: the
// first scan after 5 days off syncs a fresh feed and is complete, so the
// caller gives its own time as the last complete scan.
func TestAWakingMacDoesNotAlertButAStuckPipelineDoes(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	n, st := Blind(now.Add(-time.Hour), now, BlindState{Since: now.Add(-5 * 24 * time.Hour), Alerted: true}, now)
	if n != nil || st != (BlindState{}) {
		t.Fatalf("fresh feed: alert %+v state %+v", n, st)
	}
	// The pipeline has not published: the first scan waits, a later one alerts.
	old := now.Add(-5 * 24 * time.Hour)
	n, st = Blind(old, now, BlindState{}, now)
	if n != nil || st.Since != now {
		t.Fatalf("first scan: alert %+v state %+v", n, st)
	}
	later := now.Add(12 * time.Hour)
	if n, _ = Blind(old, later, st, later); n == nil {
		t.Fatal("no alert 12 hours later with the feed still old")
	}
}
