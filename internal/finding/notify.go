package finding

// This file applies the marks of the owner and the agent and decides which
// notifications to send (engine design 6.3, main design 7.2).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
)

// MarkCovers reports whether a mark or review applies to a finding. A key
// mark covers one finding; a pattern covers the same vulnerability, the same
// component or the same image in every place (engine design 4.4), so that one
// verdict can answer many differences with one cause. A scope that this
// build does not know covers nothing.
func MarkCovers(m edb.MarkRecord, f Finding) bool {
	switch m.Scope {
	case edb.ScopeKey:
		return m.Value == f.Key
	case edb.ScopeVuln:
		// A review may name any ID of the record (the tool reported the
		// GHSA, the finding is keyed by the CVE), so every ID counts.
		return m.Value == f.VulnID || m.Value == f.RecordID || slices.Contains(f.Aliases, m.Value)
	case edb.ScopeComponent:
		// The engine component of Arc or Zen (ruling R60) is named chrome or
		// firefox, but it is part of the host app: a verdict on Chrome says
		// nothing about the Chromium that Arc ships. So it answers only to a
		// mark on the host. The host and its engine are both mapped apps, so
		// they share the ecosystem.
		if host := hostProduct(f.Component); host != "" {
			return m.Value == f.Component.Ecosystem+"|"+host
		}
		return m.Value == f.Component.Ecosystem+"|"+f.Component.Name
	case edb.ScopeImage:
		return f.Component.Location.ImageDigest != "" && m.Value == f.Component.Location.ImageDigest
	}
	return false
}

// scopeOrder ranks the scopes from the most specific. When several marks
// cover a finding, the most specific is the one the finding shows.
var scopeOrder = map[string]int{edb.ScopeKey: 0, edb.ScopeComponent: 1, edb.ScopeImage: 2, edb.ScopeVuln: 3}

// hides reports whether a mark can take a finding out of the list. Only an
// irrelevant mark of the owner or of the owner's agent does (engine design
// 6.3 and 12.5); a review with another verdict, or by the builder, is an
// answer for the harness and changes nothing that the person sees. The agent
// mark keeps who agent on the finding, so the app can say "marked by your
// agent".
func hides(m edb.MarkRecord) bool {
	return (m.Who == edb.WhoOwner || m.Who == edb.WhoAgent) && m.Verdict == edb.VerdictIrrelevant
}

// ApplyMarks splits the findings into the active list and the marked list.
// An irrelevant mark of the owner or the agent moves a finding to marked,
// until the finding is more urgent than at the time of the mark (engine
// design 6.3); then it is active again and keeps the mark, so the person
// sees why it came back. When the owner and the agent marked it the same
// way, the finding shows the owner's mark: the owner's decision is the one
// the app must name.
//
// MoreUrgent is true for some changes that do not make a finding visible
// (unknown to low severity), so a finding comes back only when it is also
// not hidden: a hidden finding in the main list would be nothing to see.
//
// Mark facts that cannot be read count as no facts, which makes any visible
// finding more urgent: a damaged mark shows the finding again rather than
// hide a problem without proof. The order of the findings is kept.
func ApplyMarks(fs []Finding, marks []edb.MarkRecord) (active, marked []Finding) {
	active, marked = []Finding{}, []Finding{}
	for _, f := range fs {
		var shown *edb.MarkRecord
		hidden := false
		for i := range marks {
			m := &marks[i]
			if !hides(*m) || !MarkCovers(*m, f) {
				continue
			}
			var old Facts
			if json.Unmarshal(m.Facts, &old) != nil {
				old = Facts{}
			}
			holds := !MoreUrgent(old, f.Facts, m.Tier, f.Tier) || f.Tier == Hidden
			// A mark that holds wins over one that does not, then the more
			// specific scope, then the owner's, so the finding shows the mark
			// that decided.
			if shown == nil || holds && !hidden || holds == hidden && ranksBefore(*m, *shown) {
				shown = m
			}
			hidden = hidden || holds
		}
		if shown != nil {
			f.Mark = &Mark{Who: shown.Who, Verdict: shown.Verdict, Reason: shown.Reason, Date: shown.Date}
		}
		if hidden {
			marked = append(marked, f)
		} else {
			active = append(active, f)
		}
	}
	return active, marked
}

// ranksBefore reports whether mark a is shown before mark b when both hold
// or both do not: the more specific scope first, then the owner's mark over
// the agent's.
func ranksBefore(a, b edb.MarkRecord) bool {
	if scopeOrder[a.Scope] != scopeOrder[b.Scope] {
		return scopeOrder[a.Scope] < scopeOrder[b.Scope]
	}
	return a.Who == edb.WhoOwner && b.Who != edb.WhoOwner
}

// The channels of a notified row (ruling R69). An alert interrupted the
// person, a summary row went into a daily or weekly summary, a reminder row
// belongs to the reminder alert of a finding that stayed open, and first marks
// a finding that the first scan saw and did not show: it keeps later scans
// from alerting about it, but it does not count as told.
const (
	ChannelAlert    = "alert"
	ChannelSummary  = "summary"
	ChannelReminder = "reminder"
	ChannelFirst    = "first"
)

// Sent is what a notification recorded about a finding: its primary ID, its
// tier and facts when it was sent, and the date it was sent. A later scan
// notifies that ID again only when a finding of it is more urgent than this,
// or, for the engine of a host browser, when the engine looks stuck (ruling
// R67, in the summary), which the date decides.
type Sent struct {
	VulnID string
	Tier   string
	Facts  Facts
	Date   time.Time
	// Channel is the channel of the stored row (the Channel constants).
	Channel string
}

// engineReminderAfter is how long a host browser's engine group stays quiet
// after a notification before a reminder may come (ruling R67). The owner
// chose at most one reminder in 30 days.
const engineReminderAfter = 30 * 24 * time.Hour

// Notifications returns the alerts to send now and the findings they cover,
// by key, with the tier, facts and channel to record as sent.
//
// Ruling R788 (owner decision 2026-11-25) changes ruling R69 (owner decision
// 2026-11-05): every new Urgent finding with a known fix alerts at once
// (UrgentDue), not only a proven threat (Alerts). One with no fix waits until
// its fix comes. A proven threat keeps what is its own: the 3-day
// reminder (Reminders), a new alert when its "Tomorrow" mark ends, and the
// sound. A finding below the Urgent tier never alerts; it waits for the
// daily summary (BuildSummary).
//
// Main design 7.2: one CVE in many repos or components is one alert, and it
// alerts again only when it becomes more urgent. Ruling R28: the state is per
// primary ID, not per finding key, because a repeated alarm is the owner's
// worst error; a version bump that is still affected, a rebuilt image with a
// new digest or a repo read for the first time gives a new key for a CVE the
// person was already told about. So a thing that is already in Urgent alerts
// only for a new flaw ID, never again for the flaws it was told.
//
// A finding is due when UrgentDue is true and its notify ID has no sent row,
// or it is more urgent than the merge of the rows of that ID (MoreUrgent), or
// its fix came since then (fixCame): a finding with no fix that the person
// was told about alerts again when its fix comes, because the fix is the
// news. An Urgent finding that stayed quiet for lack of a fix has no row, so
// it alerts at the scan that sees its fix, as a new one. The merge of a group
// has a fix when any member had one, so the finding's own row is read for
// this too (ruling R71); its key holds the installed version, which a new
// fix in the feed does not change. The rows that count here are alertRows:
// the rows of every channel except a summary row below tier notify. A row on
// channel alert, first or reminder, or a summary row at tier notify, told
// the person already or stands for a finding that the first summary lists,
// so it may not make an alert of the same facts. A summary row below tier
// notify is a High finding that the summary told (ruling R789): it is left
// out, because the merge keeps KEV whatever the confidence, and a not sure
// High row must never silence a later proven threat of its group. A row from
// before ruling R69 reads as an alert row (edb), so a finding that the old
// rule told stays quiet.
//
// The first scan never alerts (first true): the person has just installed
// Flare, and the first summary lists all it found. Its due findings are
// recorded on channel first, which keeps the next scans from alerting about
// them. Later due findings are recorded on channel alert.
//
// Ruling R31: the releases of one OS component are one problem for the
// person, who does one update, so they share one ID:
// `update_os:<ecosystem>:<name>:<location>`, without the installed version,
// so that an update that is still behind keeps the state. Ruling R59 does the
// same for the vulnerabilities of one Mac tool. A group alert lists every
// member, so it records every member that the summary would list too
// (inSummary: tier notify or top, or EngineDue; ruling R789 added top), with
// its own facts: else a member that did not alert would be news to the next
// summary, right after the alert.
//
// Ruling R66: an engine finding of a host browser alerts, marked not sure,
// when EngineDue says so, although its tier stays top. The row records that
// real tier, so the host's own certain finding is still more urgent than it.
//
// The due findings of one primary ID make one alert, which takes its title,
// severity, KEV flag and action from the most urgent of them. The alerts are
// sorted by vulnerability ID.
//
// returning holds the keys of the findings of a thing whose "Tomorrow" mark
// ended in this scan (things design, section 5). Such a finding is due when
// Alerts is true, whatever the sent rows say: the owner chose that an alert
// put aside comes again, with the same reason and urgency, which goes past
// the notify-once rule of R28 and R69. Only a proven threat comes again this
// way (ruling R788): an Urgent thing that the person puts aside each day
// must not alert each day. Every caller other than the scan passes nil.
func Notifications(active []Finding, sent map[string]Sent, now time.Time, first bool, returning map[string]bool) ([]Notification, map[string]Sent) {
	channel := ChannelAlert
	if first {
		channel = ChannelFirst
	}
	rows := alertRows(sent)
	told := sentByVuln(rows)
	due := map[string][]Finding{}
	recorded := map[string]Sent{}
	for _, f := range active {
		if !(returning[f.Key] && Alerts(f)) && !alertDue(f, told, rows) {
			continue
		}
		id := NotifyID(f)
		due[id] = append(due[id], f)
		recorded[f.Key] = Sent{VulnID: id, Tier: f.Tier, Facts: f.Facts, Date: now, Channel: channel}
	}
	// The other members of a group that alerts: the alert lists them, so the
	// summary must not show them as new (rulings R59, R31 and R789). A High
	// member goes on channel summary: the summary reads it as told, and the
	// alert merge (alertRows) leaves it out, so it never silences a later
	// alert of the group.
	for _, f := range active {
		id := NotifyID(f)
		if _, ok := recorded[f.Key]; ok || due[id] == nil || !isGrouped(f) || !inSummary(f) {
			continue
		}
		ch := channel
		if !urgentCard(f) {
			ch = ChannelSummary
		}
		recorded[f.Key] = Sent{VulnID: id, Tier: f.Tier, Facts: f.Facts, Date: now, Channel: ch}
	}
	if first {
		return []Notification{}, recorded
	}
	return buildNotifications(due, active, nil, nil, now), recorded
}

// UrgentDue reports whether a finding is of the kind that alerts at once
// when it is new (ruling R788): it is a proven threat (Alerts), or it would
// put its thing in the Urgent tab (tier notify, or EngineDue, as the things
// read it) and has a known fix. An Urgent finding with no fix or an unknown
// fix (lacksFix) does not alert, because the owner-approved convention
// hide-only-on-evidence says that a real flaw with no fix never interrupts
// the person; it alerts when its fix comes. A hidden finding never alerts,
// because the person cannot see it.
func UrgentDue(f Finding) bool {
	if f.Tier == Hidden {
		return false
	}
	return Alerts(f) || (f.Tier == Notify || EngineDue(f)) && !lacksFix(f.Facts)
}

// alertDue reports whether a finding alerts now: UrgentDue is true (ruling
// R788), and its notify ID has no sent row, or it is more urgent than the
// merge of the rows of that ID, or its fix came since the merge or since its
// own row (ruling R71). sent is alertRows of the stored rows, which leaves
// out a summary row below tier notify (a High finding that the summary told,
// ruling R789), so that a not sure High row never silences a later proven
// threat; told is sentByVuln of sent. Notifications sends what it says, and BuildSummary leaves it out
// (ruling R75), so that a summary never records a row that silences an
// alert. Only a proven threat (Alerts) has the reminder, the return of a
// "Tomorrow" mark and the sound; this test is the same for every Urgent
// finding.
func alertDue(f Finding, told, sent map[string]Sent) bool {
	if !UrgentDue(f) {
		return false
	}
	s, ok := told[NotifyID(f)]
	if !ok {
		return true
	}
	own, hasOwn := sent[f.Key]
	return MoreUrgent(s.Facts, f.Facts, s.Tier, f.Tier) || fixCame(s.Facts, f.Facts) ||
		hasOwn && fixCame(own.Facts, f.Facts)
}

// buildNotifications makes one notification of the due findings of each
// notify ID. Alerts and the summary both use it, so that an alert and a
// summary item of the same findings have the same title, counts and action.
// The groups of ruling R59 come from active, because the keys, the counts and
// the fix of a group notification cover every member, not only the due ones.
// A notify ID in reminder is the reminder of ruling R67, whose title counts
// the days from its engineSince.
func buildNotifications(due map[string][]Finding, active []Finding, reminder map[string][]Finding, engineSince map[string]time.Time, now time.Time) []Notification {
	// The findings of each group, for the keys, the counts and the fix of
	// its notification.
	group := map[string][]Finding{}
	for _, f := range active {
		if f.Tier != Hidden && isGrouped(f) {
			id := NotifyID(f)
			group[id] = append(group[id], f)
		}
	}
	out := make([]Notification, 0, len(due))
	for id, fs := range due {
		sort.Slice(fs, func(i, j int) bool { return moreUrgentFinding(fs[i], fs[j]) })
		top := fs[0]
		title := top.Summary
		if title == "" {
			title = id + " in " + top.Component.Name
		}
		keys := make([]string, 0, len(fs))
		for _, f := range fs {
			keys = append(keys, f.Key)
		}
		action, key := top.Action.Title, top.Key
		severity, kev := top.Severity.Level, top.KEV != nil
		// Only a certain finding proves the problem. With none, the
		// notification is there only for the engine of a host browser
		// (R66), and the person must see that it is not sure.
		notSure := !slices.ContainsFunc(fs, func(f Finding) bool { return f.Facts.Confidence == certain })
		if isGrouped(top) {
			// One update covers every member, so the notification names the
			// highest fix and the keys are all the members of the group.
			// The fix is the highest of the whole group, as Group shows it,
			// and not only of the due findings: a member at a lower tier can
			// have the higher fix. A member with no fix never gives the
			// action; when no member has one, the top finding's own action
			// stays.
			members := group[id]
			sort.Slice(members, func(i, j int) bool { return members[i].Key < members[j].Key })
			var high *Finding
			keys = keys[:0]
			// The counts, the severity and the KEV flag come from the same
			// members, so the payload never disagrees with its title. A
			// vulnerability counts once, however many findings it has.
			seen, seenCritical := map[string]bool{}, map[string]bool{}
			for _, f := range members {
				keys = append(keys, f.Key)
				seen[f.VulnID] = true
				if f.Severity.Level == feed.SeverityCritical {
					seenCritical[f.VulnID] = true
				}
				kev = kev || f.KEV != nil
				if rankOf(f.Severity.Level) > rankOf(severity) {
					severity = f.Severity.Level
				}
				if fixesBy(f, top) && (high == nil || higherFix(f, *high)) {
					high = &f
				}
			}
			if top.Component.Kind == inventory.KindOS {
				if high != nil {
					title = osTitle(osProduct(top.Component.Name), high.Fix.Version)
					action, key = title, high.Key
				}
			} else {
				title = appTitle(groupName(top.Component), len(seen), len(seenCritical), kev)
				if notSure && hostProduct(top.Component) != "" {
					title = engineTitle(top.Component, high, len(seen), len(seenCritical), kev)
				}
				if high != nil {
					action, key = high.Action.Title, high.Key
				}
				if reminder[id] != nil {
					days := int(now.Sub(engineSince[id]) / (24 * time.Hour))
					title = reminderTitle(top.Component, high, days, len(seen), len(seenCritical), kev)
					host := groupName(top.Component)
					action = "Update or relaunch " + host + ". If " + host + " is up to date, the delay comes from " + host + "."
				}
			}
		}
		sort.Strings(keys)
		out = append(out, Notification{
			VulnID: id, Title: title, Severity: severity, KEV: kev,
			Action: action, FindingKeys: keys, Key: key, NotSure: notSure,
			Reminder:  reminder[id] != nil,
			Malicious: slices.ContainsFunc(fs, func(f Finding) bool { return f.Facts.Malicious }),
			Exploited: slices.ContainsFunc(fs, func(f Finding) bool { return Exploited(f.Facts) }),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VulnID < out[j].VulnID })
	return out
}

// EngineDue reports whether an engine finding of a host browser is due
// although it is not sure (ruling R66): Flare knows that the engine is behind
// an upstream release that fixes the vulnerability, and only whether the
// host carries its own fix is in doubt. Any second reason (no version range,
// a version that cannot be compared, a mapping that is not exact) means the
// engine is not known to be behind, so it never notifies. A hidden finding
// is never due, because the group of ruling R59 leaves it out: the
// notification would show no member of it. The tier is the one the finding
// would have if it were certain, from Tier itself, so the KEV, critical and
// exposure rules stay in one place. AgentMark uses it too, so the agent
// cannot hide such a finding before the person is told (ruling R44).
func EngineDue(f Finding) bool {
	if f.Tier == Hidden || hostProduct(f.Component) == "" || !slices.Equal(f.Reasons, []string{match.ReasonBrowserEngine}) {
		return false
	}
	facts := f.Facts
	facts.Confidence = certain
	return Tier(facts) == Notify
}

// engineReminders returns, by group ID, the due findings of the reminders of
// ruling R67, which are summary items (ruling R69). A group with a new item
// from the normal pass of the summary gets none, because that item already
// tells the person.
//
// The engine age of a group is the oldest FirstSeen of its active engine
// findings: a key holds the engine version (R30), so the engine has had this
// version for at least that long, whether it is the version that was
// notified or a later one that is still behind. It must be 30 days or more,
// as must the last notification of the group. A finding is new only when its
// key was never sent and it was first seen after that last notification: a
// member that was in an earlier notification without its own row (a
// notification of the rule before R69 recorded only its due findings) is not
// news. Only the new findings are the reminder's due findings.
//
// It also returns the engine age of each group, which the title counts from.
func engineReminders(active []Finding, sent map[string]Sent, told map[string]Sent, due map[string][]Finding, now time.Time) (map[string][]Finding, map[string]time.Time) {
	since := map[string]time.Time{}
	candidates := map[string][]Finding{}
	for _, f := range active {
		if hostProduct(f.Component) == "" {
			continue
		}
		id := NotifyID(f)
		if s, ok := since[id]; !ok || f.FirstSeen.Before(s) {
			since[id] = f.FirstSeen
		}
		if _, wasSent := sent[f.Key]; !wasSent && EngineDue(f) {
			candidates[id] = append(candidates[id], f)
		}
	}
	out := map[string][]Finding{}
	for id, fs := range candidates {
		last, ok := told[id]
		if len(due[id]) > 0 || !ok || now.Sub(last.Date) < engineReminderAfter || now.Sub(since[id]) < engineReminderAfter {
			continue
		}
		var fresh []Finding
		for _, f := range fs {
			if f.FirstSeen.After(last.Date) {
				fresh = append(fresh, f)
			}
		}
		if len(fresh) > 0 {
			out[id] = fresh
		}
	}
	return out, since
}

// reminderTitle is the title of a reminder of ruling R67. It says how long
// the engine has not changed and, when both majors can be read, how many
// majors it is behind the upstream fix, because that is what shows a stuck
// engine. As in engineTitle, a fix of the host's own findings is not an
// engine fix, so the behind part is left out with no engine fix.
func reminderTitle(c inventory.Component, high *Finding, days, total, critical int, kev bool) string {
	e, ok := engines[c.Name]
	if !ok {
		e.engine, e.upstream = c.Name, c.Name
	}
	title := fmt.Sprintf("%s: %s %s has not changed in %d days", groupName(c), e.engine, c.Version, days)
	if high != nil && hostProduct(high.Component) != "" {
		behind := "behind"
		if k, ok := majorsBetween(c.Version, high.Fix.Version); ok {
			noun := "majors"
			if k == 1 {
				noun = "major"
			}
			behind = fmt.Sprintf("%d %s behind", k, noun)
		}
		title += fmt.Sprintf(", %s %s %s", behind, e.upstream, high.Fix.Version)
	}
	return title + ", " + countText(total, critical, kev) + ", not sure"
}

// majorsBetween returns how many majors fix is above installed, and false
// when either major cannot be read or fix is not above. Chrome and Firefox
// versions start with their major. version.Major gives nothing for a Mac app
// on purpose (ruling R26: a Mac app has no major line for the fix choice), so
// the first number is read here, only for this title.
func majorsBetween(installed, fix string) (int, bool) {
	a, errA := strconv.Atoi(strings.SplitN(installed, ".", 2)[0])
	b, errB := strconv.Atoi(strings.SplitN(fix, ".", 2)[0])
	if errA != nil || errB != nil || b <= a {
		return 0, false
	}
	return b - a, true
}

// engines names the engine of an engine component and the upstream browser
// whose releases carry its fixes, by component name (ruling R60).
var engines = map[string]struct{ engine, upstream string }{
	"chrome":  {"Chromium", "Chrome"},
	"firefox": {"Gecko", "Firefox"},
}

// engineTitle is the title of a notification that exists only for the engine
// of a host browser (ruling R66). It names the engine version and the
// upstream fix, so that the person can check the host's own release notes,
// and it ends with "not sure". The fix is left out when the group has no
// engine fix: a fix of the host's own findings is an app version, and the
// engine is not behind it. A name that has no entry in engines falls back to
// the app title, with "not sure" still at the end.
func engineTitle(c inventory.Component, high *Finding, total, critical int, kev bool) string {
	e, ok := engines[c.Name]
	if !ok {
		return appTitle(groupName(c), total, critical, kev) + ", not sure"
	}
	head := fmt.Sprintf("%s: %s %s", groupName(c), e.engine, c.Version)
	if high != nil && hostProduct(high.Component) != "" {
		head += fmt.Sprintf(" is behind %s %s", e.upstream, high.Fix.Version)
	}
	return head + ", " + countText(total, critical, kev) + ", not sure"
}

// isGrouped reports whether the notification of a finding is one for a whole
// update. The releases of an OS component are one (ruling R31), and so are
// the vulnerabilities of one Mac tool (ruling R59): the person does one
// update for all of them. An end-of-life finding has no update to wait for,
// and a malicious package is its own alarm, because a group that was sent
// stays quiet unless it grows more urgent. Code and image findings stay one
// notification per vulnerability.
func isGrouped(f Finding) bool {
	if f.Component.Kind == inventory.KindOS {
		return true
	}
	return ClassOf(f.Component.Kind) == ClassTool && f.Kind != KindEOL && f.Kind != KindMalicious
}

// fixesBy reports whether f can give the action of its group: an OS group
// takes only an update_os release with a fix, a tool group any member with
// a fix. A member with no fix never gives the action.
func fixesBy(f, top Finding) bool {
	if f.Fix.Version == "" {
		return false
	}
	return top.Component.Kind != inventory.KindOS || f.Action.Type == ActionUpdateOS
}

// appTitle is the title of the notification of one app update.
func appTitle(name string, total, critical int, kev bool) string {
	return name + ": " + countText(total, critical, kev)
}

// countText is the count part of an app title, which the engine title shares
// so that both count the same way.
func countText(total, critical int, kev bool) string {
	noun := "vulnerabilities"
	if total == 1 {
		noun = "vulnerability"
	}
	text := fmt.Sprintf("%d %s, %d critical", total, noun, critical)
	if kev {
		text += ", KEV"
	}
	return text
}

// NotifyID is the ID that the notify-once state is kept under: the primary ID
// of a finding, or the group of a finding of a Mac tool. A notified row
// stores it as its VulnID, so a reader can tell whether a finding's
// notification was sent. The group is by component and not by action: a
// release with no fixed version (remove_or_mitigate) is still a problem of
// the same OS or app, and with its own ID it would alarm the person again.
// The group has no installed version in its ID, so that an update that is
// still behind keeps the state: a folder that holds the version (a Homebrew
// Cellar or Caskroom version folder, a runtime folder such as v20.1.0) is
// replaced by its parent. A runtime keeps its release line in the ID.
func NotifyID(f Finding) string {
	switch {
	case f.Component.Kind == inventory.KindOS:
		return "update_os:" + f.Component.Ecosystem + ":" + f.Component.Name + ":" + locationOf(f.Component)
	case isGrouped(f):
		return "app|" + f.Component.Ecosystem + "|" + groupName(f.Component) + "|" + groupPath(f.Component) + groupLine(f.Component)
	}
	return f.VulnID
}

// groupLine is "#" and the release line of a runtime (node 22, python 3.12,
// go 1.25), else "". nvm, pyenv and asdf keep every installed line in one
// parent folder, so without the line node 18 and node 22 would share one
// group, and a new critical finding of the second line would stay quiet
// behind a notification about the first. The line is the one that ChooseFix
// uses (ruling R52). A version whose line cannot be read adds nothing.
func groupLine(c inventory.Component) string {
	if c.Kind != inventory.KindRuntime {
		return ""
	}
	line, err := version.Major(fixEcosystem(c), c.Version)
	if err != nil || line == "" {
		return ""
	}
	return "#" + line
}

// groupName is the name of the tool that a group is for. The engine of an app
// is the app's own update, so it takes the name of its host and joins the
// group of the findings of the app.
func groupName(c inventory.Component) string {
	if host := hostProduct(c); host != "" {
		return host
	}
	return c.Name
}

// groupPath is the location of a tool without its version: when the last
// folder of the path is the version of the component, as written or with a
// leading "v", the parent folder stands for it. A Homebrew version folder
// carries a revision (3.6.4_1) that the version of a formula mapped to an
// upstream product does not, so the folder is compared with the revision
// dropped as well.
func groupPath(c inventory.Component) string {
	p := c.Location.Path
	if c.Version == "" {
		return p
	}
	want := strings.TrimPrefix(c.Version, "v")
	base := strings.TrimPrefix(filepath.Base(p), "v")
	if base == want || version.TrimHomebrewRevision(base) == want {
		return filepath.Dir(p)
	}
	return p
}

// toldRows returns the sent rows that told the person something. A row on
// channel first (ruling R69) is left out: the first scan saw its finding and
// did not show it, so the first summary must still list it.
func toldRows(sent map[string]Sent) map[string]Sent {
	out := make(map[string]Sent, len(sent))
	for key, s := range sent {
		if s.Channel != ChannelFirst {
			out[key] = s
		}
	}
	return out
}

// alertRows returns the sent rows that the alert test (alertDue) reads: every
// row except a row on channel summary below tier notify, which is a High
// finding that the summary told (ruling R789). Such a row says nothing about
// what an alert told. The merge (sentByVuln) keeps KEV from any row whatever
// its confidence, so a not sure High finding in KEV would make a later
// certain KEV flaw of its group (a proven threat) no more urgent than the
// merge, and that flaw would never alert. Rows of channels alert, first and
// reminder, and summary rows at tier notify (an Urgent finding with no fix,
// whose fix can come later, fixCame), still count. The summary's own told
// test reads every row, so a High finding is not news twice.
func alertRows(sent map[string]Sent) map[string]Sent {
	out := make(map[string]Sent, len(sent))
	for key, s := range sent {
		if s.Channel == ChannelSummary && tierRank[s.Tier] < tierRank[Notify] {
			continue
		}
		out[key] = s
	}
	return out
}

// sentByVuln merges the sent rows of each primary ID into the most urgent
// state the person was told: the highest tier and severity, and KEV, a vendor
// note or exposed when any row had it, and no fix only when every row had none
// (no fix or an unknown fix, lacksFix). These are the fields that MoreUrgent
// and fixCame read.
// It also keeps the newest date, which the reminder of ruling R67 counts
// from.
// A merge, and not one chosen row, keeps the result free of the row order:
// a CVE told once as KEV and once as exposed is not news when it is both.
func sentByVuln(sent map[string]Sent) map[string]Sent {
	out := map[string]Sent{}
	for _, s := range sent {
		m, ok := out[s.VulnID]
		if !ok {
			out[s.VulnID] = Sent{VulnID: s.VulnID, Tier: s.Tier, Facts: Facts{
				Severity: s.Facts.Severity, KEV: s.Facts.KEV, Exposed: s.Facts.Exposed,
				VendorExploited: s.Facts.VendorExploited, NoFix: lacksFix(s.Facts),
			}, Date: s.Date}
			continue
		}
		if s.Date.After(m.Date) {
			m.Date = s.Date
		}
		if tierRank[s.Tier] > tierRank[m.Tier] {
			m.Tier = s.Tier
		}
		if rankOf(s.Facts.Severity) > rankOf(m.Facts.Severity) {
			m.Facts.Severity = s.Facts.Severity
		}
		m.Facts.KEV = m.Facts.KEV || s.Facts.KEV
		m.Facts.Exposed = m.Facts.Exposed || s.Facts.Exposed
		m.Facts.VendorExploited = m.Facts.VendorExploited || s.Facts.VendorExploited
		// One row with a fix means that a fix is not new. The merge folds an
		// unknown fix into NoFix: two flags merged apart would read a row of no
		// fix and a row of an unknown fix as a fix that was known.
		m.Facts.NoFix = m.Facts.NoFix && lacksFix(s.Facts)
		out[s.VulnID] = m
	}
	return out
}

// moreUrgentFinding orders findings as the list does (main design 7.3): KEV
// or a vendor note first (ruling R69), then exposed, then severity, then EPSS, and the key last so that the
// order never depends on the scan.
func moreUrgentFinding(a, b Finding) bool {
	switch {
	case Exploited(FactsOf(a)) != Exploited(FactsOf(b)):
		return Exploited(FactsOf(a))
	case a.Exposed != b.Exposed:
		return a.Exposed
	case rankOf(a.Severity.Level) != rankOf(b.Severity.Level):
		return rankOf(a.Severity.Level) > rankOf(b.Severity.Level)
	case a.EPSS != b.EPSS:
		return a.EPSS > b.EPSS
	}
	return a.Key < b.Key
}
