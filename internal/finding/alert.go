package finding

import (
	"slices"
	"strings"
	"time"
)

// Alerts reports whether a finding is a proven threat (ruling R69): a
// certain malicious package, or a certain finding that attackers use and that
// has a fix. A finding that attackers use and that has no fix, or whose fix
// is unknown (lacksFix), is no proven threat until the fix comes (fixCame).
// The engine finding of a host browser is never certain, so it has its own
// path (ruling R66): it is a proven threat on the same proof, and its text
// says "not sure".
//
// Since ruling R788 every new Urgent finding with a known fix alerts at once
// (UrgentDue), and Alerts no longer decides that alone. A proven threat keeps what is its
// own: the 3-day reminder (Reminders), a new alert when its "Tomorrow" mark
// ends (Notifications) and the order of the banner (alertRank). No
// notification plays a sound (owner, 2026-11-25).
func Alerts(f Finding) bool {
	if f.Tier == Hidden {
		return false
	}
	facts := f.Facts
	// Ruling R558 changes the alert rule of R69 for an image that nothing
	// uses: its flaws cannot do harm now, so none interrupts, a malicious
	// package too. (A flaw with no fix waits by lacksFix; a malicious package
	// in a used image alerts and keeps its tier, R558.) When the image comes into use the facts
	// change and the finding alerts then.
	if facts.ImageUnused {
		return false
	}
	// Ruling R687: a flaw that waits for a rebuilt image never interrupts,
	// because the person can do nothing about it now.
	if facts.PullWaits {
		return false
	}
	if facts.Confidence == certain && (facts.Malicious || Exploited(facts) && !lacksFix(facts)) {
		return true
	}
	return EngineDue(f) && Exploited(facts) && !lacksFix(facts)
}

// fixCame reports whether a fix came for a finding that had none. The fix is
// news, so the finding alerts, although the person was told about it without
// a fix. A change between no fix and an unknown fix is not a fix that
// came.
func fixCame(old, cur Facts) bool {
	return lacksFix(old) && !lacksFix(cur)
}

// EndsTomorrow reports whether finding f ends a "Tomorrow" mark at once,
// because its thing got worse since the mark (things design, section 5).
// stored is what the mark kept: the tier and facts of each finding key of
// the thing, with VulnID the notify ID (NotifyID), as a notified row has it.
//
// The spec takes "more urgent" from the notify-once rule (rulings R28, R69
// and R71), and so does this rule, with the mark's entries in place of the
// sent rows. When the mark saw the notify ID of f, f ends it when it is more
// urgent than the merge of the entries of that ID, or its fix came since the
// merge or since its own entry. A key that the mark did not see under an ID
// that it saw is judged by the merge too: an update that is still behind
// gives a new key (the key holds the installed version), and with the same
// facts it must not end the mark and alert again. A member that grew but
// stays below the merge does not end it either, as it would not notify.
//
// When the mark never saw the notify ID, f ends it when it is a proven
// threat (Alerts), or when its tier is above every tier the mark kept: a new
// flaw that is less urgent than what the person put aside is no reason to
// show the thing early.
func EndsTomorrow(stored map[string]Sent, f Finding) bool {
	if s, ok := sentByVuln(stored)[NotifyID(f)]; ok {
		own, hasOwn := stored[f.Key]
		return MoreUrgent(s.Facts, f.Facts, s.Tier, f.Tier) || fixCame(s.Facts, f.Facts) ||
			hasOwn && fixCame(own.Facts, f.Facts)
	}
	if Alerts(f) {
		return true
	}
	for _, s := range stored {
		if tierRank[f.Tier] <= tierRank[s.Tier] {
			return false
		}
	}
	return true
}

// alertReminderAfter is how long an alert stays alone before its one reminder
// comes (ruling R69): the finding is still open after 3 days.
const alertReminderAfter = 72 * time.Hour

// Reminders returns the reminder alerts to send now, and the rows to record
// for them (ruling R69). An alert gets one reminder, when its newest alert
// row is 72 hours old or more, no reminder row is newer than that row, and an
// active finding of the same notify ID still Alerts. A fixed finding stops
// alerting, so it gets none. Rows of channel first or summary are not alerts
// and never start the clock. A newer alert row of the same ID moves the
// reminder, because it is the newer news.
//
// The reminder row is keyed "reminder|" plus the key of the first alerting
// finding: notified.key is the primary key, so the alert row must stay as it
// is. Its vuln is the notify ID, so cleanup keeps it as long as the alert row.
// A finding whose thing has a "Tomorrow" mark that holds is not in active
// (the engine leaves it out), so it gets no reminder while the mark holds
// (ruling R69, things design section 5).
//
// The title is "Still to do: " plus the title that the alert had, built from
// the same findings. The caller records the rows only when the scan records,
// and does not call this at the first scan, which has no alert row.
func Reminders(active []Finding, sent map[string]Sent, now time.Time) ([]Notification, map[string]Sent) {
	lastAlert, lastReminder := map[string]time.Time{}, map[string]time.Time{}
	for _, s := range sent {
		switch s.Channel {
		case ChannelAlert:
			if s.Date.After(lastAlert[s.VulnID]) {
				lastAlert[s.VulnID] = s.Date
			}
		case ChannelReminder:
			if s.Date.After(lastReminder[s.VulnID]) {
				lastReminder[s.VulnID] = s.Date
			}
		}
	}
	due := map[string][]Finding{}
	for _, f := range active {
		id := NotifyID(f)
		at, ok := lastAlert[id]
		if !ok || now.Sub(at) < alertReminderAfter || !lastReminder[id].Before(at) || !Alerts(f) {
			continue
		}
		due[id] = append(due[id], f)
	}
	recorded := map[string]Sent{}
	for id, fs := range due {
		first := slices.MinFunc(fs, func(a, b Finding) int { return strings.Compare(a.Key, b.Key) })
		recorded["reminder|"+first.Key] = Sent{VulnID: id, Tier: first.Tier, Facts: first.Facts, Date: now, Channel: ChannelReminder}
	}
	notes := buildNotifications(due, active, nil, nil, now)
	for i := range notes {
		notes[i].Title = "Still to do: " + notes[i].Title
		notes[i].Reminder = true
	}
	return notes, recorded
}
