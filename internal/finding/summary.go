package finding

// This file builds the daily summary of ruling R69: the due findings that do
// not interrupt the person wait for one summary a day, at a time that the
// person chooses.

import "time"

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
	due := map[string][]Finding{}
	recorded := map[string]Sent{}
	open := map[string]bool{}
	for _, f := range active {
		if f.Tier != Notify && !EngineDue(f) {
			continue
		}
		id := NotifyID(f)
		open[id] = true
		if s, ok := told[id]; ok && !MoreUrgent(s.Facts, f.Facts, s.Tier, f.Tier) {
			continue
		}
		due[id] = append(due[id], f)
		recorded[f.Key] = Sent{VulnID: id, Tier: f.Tier, Facts: f.Facts, Date: now, Channel: ChannelSummary}
	}
	// The reminder reads the same rows as the normal pass, so a row on
	// channel first is not a notification there either.
	reminder, engineSince := engineReminders(active, rows, told, due, now)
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
