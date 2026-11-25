package finding

// This file builds the daily summary of ruling R69, as ruling R789 changes
// it: the new findings of the High tab, and the Urgent findings that do not
// alert, wait for one summary a day, at a time that the person chooses.

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
)

// weeklySummaryAfter is how long the summary stays away while it has nothing
// new and findings of the Urgent or High tab stay open (rulings R69 and
// R789): once a week, so that the person does not forget them, and not every
// day, so that a summary still means news.
const weeklySummaryAfter = 7 * 24 * time.Hour

// inSummary reports whether the summary reads a finding: its tier is notify
// or top, or it is the due engine finding of a host browser (EngineDue,
// ruling R66). These are the findings of the Urgent and High tabs.
func inSummary(f Finding) bool {
	return f.Tier == Notify || f.Tier == Top || EngineDue(f)
}

// urgentCard reports whether a finding puts its thing in the Urgent tab, as
// the things read it (tier notify, or EngineDue).
func urgentCard(f Finding) bool {
	return f.Tier == Notify || EngineDue(f)
}

// BuildSummary returns the summary of the active findings at now, and the
// findings that its new items cover, by key, with the tier and facts to
// record as sent on the summary channel.
//
// Ruling R789 (owner choice B of 2026-11-25) changes ruling R69 (owner
// decision of 2026-11-05): since ruling R788 every new Urgent finding with a
// fix alerts at once, so the summary announces the new findings of the High
// tab (tier top) and counts the Urgent items that are still open.
//
// A finding is a candidate when inSummary says so. A candidate that alerts
// now (alertDue) is not an item: the alert of the next recording scan tells
// it (ruling R75). Every Urgent finding with a fix does so when it is new, so
// the items are the High findings and the Urgent findings that cannot alert:
// one with no fix (the convention hide-only-on-evidence keeps it quiet) and
// one that only the first scan saw. A candidate is new when its notify ID was
// never told, or when it is more urgent than the merge of what was told
// (ruling R28). A row of any channel tells the person, except a row on
// channel first: the first scan never alerts, so what it saw goes into the
// first summary. NewUrgent counts the items with an Urgent finding (urgentCard).
// Open counts the notify IDs of all candidates, told or not.
//
// The summary is due when it has a new item, or, with something still open,
// when the last summary is 7 days old or more or there was none. A zero
// lastSummary means that no summary was ever shown.
//
// The reminder of ruling R67, for the engine of a host browser that looks
// stuck, is a summary item: it is a "not sure" finding without a known
// attack, and its findings are Urgent (EngineDue).
func BuildSummary(active []Finding, sent map[string]Sent, lastSummary, now time.Time) (Summary, map[string]Sent) {
	rows := toldRows(sent)
	told := sentByVuln(rows)
	alertSent := alertRows(sent)
	all := sentByVuln(alertSent)
	due, alerting := map[string][]Finding{}, map[string][]Finding{}
	recorded := map[string]Sent{}
	open := map[string]bool{}
	openFindings := map[string][]Finding{}
	for _, f := range active {
		if !inSummary(f) {
			continue
		}
		id := NotifyID(f)
		open[id] = true
		openFindings[id] = append(openFindings[id], f)
		// Ruling R75: a finding that the next recording scan alerts for is
		// left to that alert. A summary row for it would read as told, so a
		// dry scan and a recorded summary would turn it into a summary item
		// with no alert. The alert test reads the rows that Notifications
		// reads (alertRows). Under the tier rules of today every finding
		// that can alert is Urgent (tier notify, or EngineDue at tier top),
		// so the test holds back Urgent findings and no High one; it stays
		// so that a later rule that lets a High finding alert keeps R75.
		if alertDue(f, all, alertSent) {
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

	s := Summary{New: buildNotifications(due, active, reminder, engineSince, now), Open: len(open), Top: topOpen(openFindings, active, now)}
	for _, fs := range due {
		if slices.ContainsFunc(fs, urgentCard) {
			s.NewUrgent++
		}
	}
	weekly := len(open) > 0 && (lastSummary.IsZero() || now.Sub(lastSummary) >= weeklySummaryAfter)
	s.Due = len(s.New) > 0 || weekly
	s.Weekly = s.Due && len(s.New) == 0
	return s, recorded
}

// topOpen is the action title of the first open item in the order of
// SummaryRank (ties by notify ID), for the weekly reminder (ruling R703). It
// builds the items of every open candidate, told or not, with the same code
// as the new ones, so the name is the action that a notification would give.
// A closing period goes, because the banner adds its own after the name.
// buildNotifications sorts the slices it reads, so the caller gives it groups
// of their own, apart from the ones that BuildSummary builds the new items from.
func topOpen(open map[string][]Finding, active []Finding, now time.Time) string {
	if len(open) == 0 {
		return ""
	}
	ns := buildNotifications(open, active, nil, nil, now)
	top := ns[0]
	for _, n := range ns[1:] {
		if SummaryRank(n) < SummaryRank(top) {
			top = n
		}
	}
	return strings.TrimSuffix(top.Action, ".")
}

// SummaryRank orders the items of a summary by threat: a malicious package,
// then a flaw that attackers use, then a critical flaw, then the rest. A
// reminder comes after every other item, because news must come before what
// the person was told already. It mirrors alertRank in banner.go, which
// orders the alerts of a scan. The order is a copy and not a call, because
// the two differ on purpose (ruling R185). It is exported because the banner
// of the engine package and Summary.Top both order by it. A
// summary has no "Flare cannot see" item, so it ranks a critical flaw in its
// place. And a reminder is last here, while alertRank puts it before an alert
// with no threat flag: the plain items of a summary are new High findings,
// Urgent findings with no fix or the engine group of a host browser, and a
// reminder only repeats what the person was told. Any other change to one
// order must go to the other.
func SummaryRank(n Notification) int {
	switch {
	case n.Reminder:
		return 4
	case n.Malicious:
		return 0
	case n.Exploited:
		return 1
	case n.Severity == feed.SeverityCritical:
		return 2
	}
	return 3
}
