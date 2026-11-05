package finding

// This file builds the daily summary of ruling R69: the due findings that do
// not interrupt the person wait for one summary a day, at a time that the
// person chooses.

import (
	"maps"
	"time"
)

// weeklySummaryAfter is how long the summary stays away while it has nothing
// new and "Today" findings stay open (ruling R69): once a week, so that the
// person does not forget them, and not every day, so that a summary still
// means news.
const weeklySummaryAfter = 7 * 24 * time.Hour

// BuildSummary returns the summary of the active findings at now, and the
// findings that its new items cover, by key, with the tier and facts to
// record as sent on the summary channel.
//
// A finding is a candidate when its tier is notify or when it is the due
// engine finding of a host browser (EngineDue, ruling R66): these are the
// "Today" findings. A candidate is new when its notify ID was never told, or
// when it is more urgent than the merge of what was told (ruling R28). A row
// of any channel tells the person, except a row on channel first: the first
// scan never alerts, so what it saw goes into the first summary. Open counts
// the notify IDs of all candidates, told or not.
//
// A candidate that alerts now (alertDue) is not an item: the alert of the
// next recording scan tells it (ruling R75). It still counts as open.
//
// The summary is due when it has a new item, or, with something still open,
// when the last summary is 7 days old or more or there was none. A zero
// lastSummary means that no summary was ever shown.
//
// The reminder of ruling R67, for the engine of a host browser that looks
// stuck, is a summary item: it is a "not sure" finding without a known
// attack, so ruling R69 keeps it out of the alerts.
func BuildSummary(active []Finding, sent map[string]Sent, lastSummary, now time.Time) (Summary, map[string]Sent) {
	rows := toldRows(sent)
	told := sentByVuln(rows)
	all := sentByVuln(sent)
	due, alerting := map[string][]Finding{}, map[string][]Finding{}
	recorded := map[string]Sent{}
	open := map[string]bool{}
	for _, f := range active {
		if f.Tier != Notify && !EngineDue(f) {
			continue
		}
		id := NotifyID(f)
		open[id] = true
		// Ruling R75: a finding that the next recording scan alerts for is
		// left to that alert. A summary row for it would read as told, so a
		// dry scan and a recorded summary would turn a proven threat into a
		// summary item with no alert. The alert test reads the rows of every
		// channel, as Notifications does.
		if alertDue(f, all, sent) {
			alerting[id] = append(alerting[id], f)
			continue
		}
		if s, ok := told[id]; ok && !MoreUrgent(s.Facts, f.Facts, s.Tier, f.Tier) {
			continue
		}
		due[id] = append(due[id], f)
		recorded[f.Key] = Sent{VulnID: id, Tier: f.Tier, Facts: f.Facts, Date: now, Channel: ChannelSummary}
	}
	// The reminder reads the same rows as the normal pass, so a row on
	// channel first is not a notification there either. A group with a
	// finding that alerts gets no reminder, as a group with a new item gets
	// none: the alert tells the person, and the rows of the reminder would
	// read as told and silence that alert (ruling R75).
	taken := maps.Clone(due)
	for id, fs := range alerting {
		taken[id] = append(taken[id], fs...)
	}
	reminder, engineSince := engineReminders(active, rows, told, taken, now)
	for id, fs := range reminder {
		due[id] = fs
		for _, f := range fs {
			recorded[f.Key] = Sent{VulnID: id, Tier: f.Tier, Facts: f.Facts, Date: now, Channel: ChannelSummary}
		}
	}

	s := Summary{New: buildNotifications(due, active, reminder, engineSince, now), Open: len(open)}
	weekly := len(open) > 0 && (lastSummary.IsZero() || now.Sub(lastSummary) >= weeklySummaryAfter)
	s.Due = len(s.New) > 0 || weekly
	s.Weekly = s.Due && len(s.New) == 0
	return s, recorded
}
