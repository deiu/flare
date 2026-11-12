package engine

// This file holds the marks and the notification state of a scan, and the
// owner's mark command (engine design 6.2 and 6.3, main design 7.2).

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/match"
)

// ErrNoFinding means a mark names a finding key that no scan stored. A mark
// on it would hide nothing, so a typo is refused and not taken as done.
var ErrNoFinding = errors.New("engine: no stored finding with this key")

// applyMarks splits the findings of a scan into the active and the marked
// list with the stored marks. The owner's thing marks count as key marks on
// the findings that they cover (R535), so the scan and the summary hide an
// ignored thing by the one rule of every mark.
//
// Before that the thing marks follow a thing whose ID changed (R537): the
// rows of a thing with no finding go, in memory, to the new thing that holds
// only findings that those rows hid. state says what a recording scan or a
// KeepState scan stores: the moves, and for each row the finding keys that it hid in this
// scan; it also holds the rows that could not be read, which hide nothing
// (edb.ThingMarks). applyMarks writes nothing, because a dry scan and the summary call
// it too.
//
// follow is false for the summary: the saved scan holds only the active
// findings of its scan, so every thing that is wholly ignored would look
// like a thing with no finding and give its rows to a thing that the scan
// showed. The scan that saved the findings already followed.
func applyMarks(db *edb.DB, fs []finding.Finding, follow bool) (active, marked []finding.Finding, state thingMarkState, err error) {
	marks, err := db.Marks()
	if err != nil {
		return nil, nil, state, err
	}
	tm, unread, err := db.ThingMarks()
	if err != nil {
		return nil, nil, state, err
	}
	state.unread = unread
	if follow {
		tm, state.carry = followRows(tm, fs)
	}
	byRows := expandThingMarks(tm, fs)
	active, marked = finding.ApplyMarks(fs, append(marks, byRows...))
	state.keys = hiddenKeys(fs, byRows)
	return active, marked, state, nil
}

// notify returns the alerts of the active findings and records them as sent
// at now, each on the channel that finding.Notifications gives (ruling R69).
// It adds the reminders of alerts that stayed open for 3 days, recorded on
// channel reminder. With first true it is the first scan, which never alerts. With record false
// (Options.NoNotifyState, also with KeepState) it reads the state and writes
// nothing, so a dry run does not use up an alert. returning is the keys of the findings whose
// "Tomorrow" mark ended in this scan (finding.Notifications).
func notify(db *edb.DB, active []finding.Finding, record, first bool, now time.Time, returning map[string]bool) ([]finding.Notification, error) {
	sent, err := sentRows(db)
	if err != nil {
		return nil, err
	}
	notes, due := finding.Notifications(active, sent, now, first, returning)
	if !first {
		// The reminders read the rows of this scan too, so an alert that
		// this scan sends is never reminded of in the same scan.
		seen := maps.Clone(sent)
		maps.Copy(seen, due)
		reminders, rows := finding.Reminders(active, seen, now)
		notes = append(notes, reminders...)
		maps.Copy(due, rows)
	}
	if !record || len(due) == 0 {
		return notes, nil
	}
	save := make([]edb.NotifiedRow, 0, len(due))
	for key, s := range due {
		body, err := json.Marshal(s.Facts)
		if err != nil {
			return nil, err
		}
		save = append(save, edb.NotifiedRow{Key: key, VulnID: s.VulnID, Tier: s.Tier, Facts: body, Date: now, Channel: s.Channel})
	}
	return notes, db.SaveNotified(save)
}

// isFirstScan reports whether this scan is the first one, which never alerts
// (rulings R69 and R70): no recording scan has stored its date yet. A dry
// scan never stores it, so a dry scan (an agent's, or one without --notify)
// does not use up the person's first scan. A scan with KeepState does not
// store it either, because it records no row on channel first (R670). A database from before ruling R69
// that has a saved output and a notified row gets the date from its upgrade
// (edb, rulings R70 and R74), because its person was told by the old rule.
func isFirstScan(db *edb.DB) (bool, error) {
	st, err := db.AlertState()
	return err == nil && st.FirstScan.IsZero(), err
}

// recordFirstScan stores now as the end of the first scan when no first scan
// is stored yet, so that the next scan of any kind can alert. It keeps the
// date of the first scan.
func recordFirstScan(db *edb.DB, now time.Time) error {
	st, err := db.AlertState()
	if err != nil || !st.FirstScan.IsZero() {
		return err
	}
	st.FirstScan = now
	return db.SaveAlertState(st)
}

// sentRows reads the notified rows as the finding package uses them, by
// finding key. The alerts and the summary read the same rows, so that what
// one of them told counts for the other (ruling R69).
//
// A stored row whose facts cannot be read is left out, as if it was never
// sent; the other rows of its CVE still count. Notifying a second time is a
// smaller error than missing a notify finding.
func sentRows(db *edb.DB) (map[string]finding.Sent, error) {
	rows, err := db.Notified()
	if err != nil {
		return nil, err
	}
	sent := make(map[string]finding.Sent, len(rows))
	for key, r := range rows {
		var f finding.Facts
		if json.Unmarshal(r.Facts, &f) == nil {
			sent[key] = finding.Sent{VulnID: r.VulnID, Tier: r.Tier, Facts: f, Date: r.Date, Channel: r.Channel}
		}
	}
	return sent, nil
}

// ErrWouldReplaceReview means an owner mark would replace the owner's
// harness review on the same scope and value: the store keeps one record per
// scope, value and who, and the review is an answer that the harness needs.
// It is the mirror of the rule that harness.AddReview has for the mark.
var ErrWouldReplaceReview = errors.New("engine: the owner has a harness review on this key")

// ErrAgentRefused means the agent asked for a change that engine design 12.5
// does not allow it: a mark on a finding that notifies because of KEV, a
// vendor note or a malicious package, or the removal of a mark that the
// owner made.
var ErrAgentRefused = errors.New("engine: the agent may not do this")

// Mark stores the owner's irrelevant mark on one stored finding, with the
// tier and facts that the finding has now: the finding comes back when a
// later scan finds it more urgent than that (engine design 6.3). It takes
// engine.lock, because only one engine process may write the database.
func Mark(o Options, key, reason string) error {
	return markAs(o, edb.WhoOwner, key, reason, nil)
}

// AgentMark stores the agent's irrelevant mark on one stored finding (engine
// design 12.5). It hides the finding like an owner mark and follows the same
// "comes back when more urgent" rule. A certain malicious package, or a
// finding whose tier is notify because attackers use it (KEV, or Apple's or
// Google's note, which count like KEV: ruling R72), is refused with
// ErrAgentRefused: the person must see it, whatever the agent thinks of it.
// A malicious match that is not certain is a top finding (main design 7.2
// and 7.4), and the agent may mark it like any other top finding.
//
// Ruling R44: any other notify finding is refused too while its notification
// was never sent (no notified row under its notification ID, the OS group ID
// for macOS). The agent's scans record no notification, so without this rule
// the agent could hide a finding before the person's next scan ever told
// them about it.
//
// Ruling R66: an engine finding of a host browser that is due (EngineDue)
// notifies from tier top, so the same two refusals apply to it as to a
// notify finding. It counts as told with its own notified row, or with a row
// of its group written at or after its first_seen: a group notification
// lists every member that was there (ruling R59). A group row from before
// the finding does not count, because a reminder (ruling R67) is only about
// the engine findings that came after the last notification.
//
// Ruling R69: a row on channel first does not count as told. The first scan
// never alerts and shows nothing at once, so the person has not seen the
// finding until the first summary or a later alert.
func AgentMark(o Options, key, reason string) error {
	return markAs(o, edb.WhoAgent, key, reason, func(db *edb.DB, f finding.Finding) error {
		switch {
		case f.Kind == finding.KindMalicious && f.Confidence == match.Certain:
			return fmt.Errorf("%w: %s is a malicious package and notifies; only the owner can mark it", ErrAgentRefused, key)
		case f.Tier != finding.Notify && !finding.EngineDue(f):
			return nil
		case finding.Exploited(f.Facts):
			return fmt.Errorf("%w: %s is used by attackers (KEV or a vendor note) and notifies; only the owner can mark it", ErrAgentRefused, key)
		}
		all, err := db.Notified()
		if err != nil {
			return err
		}
		rows := make(map[string]edb.NotifiedRow, len(all))
		for key, r := range all {
			if r.Channel != finding.ChannelFirst {
				rows[key] = r
			}
		}
		if finding.EngineDue(f) {
			// A reminder (ruling R67) tells the person only about engine
			// findings that came after the last notification, so a told
			// group means that this finding was told only when the
			// notification came after the finding was first seen.
			if _, ok := rows[f.Key]; ok {
				return nil
			}
			id := finding.NotifyID(f)
			for _, r := range rows {
				if r.VulnID == id && !r.Date.Before(f.FirstSeen) {
					return nil
				}
			}
			return fmt.Errorf("%w: %s notifies and the person has not been told yet; only the owner can mark it now", ErrAgentRefused, key)
		}
		id := finding.NotifyID(f)
		for _, r := range rows {
			if r.VulnID == id {
				return nil
			}
		}
		return fmt.Errorf("%w: %s notifies and the person has not been told yet; only the owner can mark it now", ErrAgentRefused, key)
	})
}

// markAs stores the irrelevant mark of who on one stored finding. refuse, when
// set, may turn the finding down before anything is written; it reads the
// database in the same lock, so no scan can change the state it judged.
func markAs(o Options, who, key, reason string, refuse func(*edb.DB, finding.Finding) error) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: a mark needs a reason", ErrBadOptions)
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	return withDB(o, func(db *edb.DB) error {
		marks, err := db.Marks()
		if err != nil {
			return err
		}
		for _, m := range marks {
			if m.Scope == edb.ScopeKey && m.Value == key && m.Who == who && m.Verdict != edb.VerdictIrrelevant {
				return fmt.Errorf("%w: %s gave %q a %s review; a mark would replace it, so the review stays",
					ErrWouldReplaceReview, who, key, m.Verdict)
			}
		}
		body, ok, err := db.FindingJSON(key)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %q", ErrNoFinding, key)
		}
		var f finding.Finding
		if err := json.Unmarshal(body, &f); err != nil {
			return fmt.Errorf("engine: stored finding %q cannot be read: %w", key, err)
		}
		// The stored JSON has no facts; FactsOf gives the ones Build gave.
		// The refusal reads them (EngineDue), and so does the mark.
		f.Facts = finding.FactsOf(f)
		if refuse != nil {
			if err := refuse(db, f); err != nil {
				return err
			}
		}
		facts, err := json.Marshal(f.Facts)
		if err != nil {
			return err
		}
		return db.AddMark(edb.MarkRecord{
			Scope: edb.ScopeKey, Value: key, Who: who, Verdict: edb.VerdictIrrelevant,
			Reason: reason, Date: now(), Tier: f.Tier, Facts: facts,
		})
	})
}

// Unmark removes the owner's irrelevant mark on one finding key. A review on
// the same key stays, the builder's and the owner's harness review alike. It
// returns edb.ErrNoMark when the owner has no irrelevant mark there.
func Unmark(o Options, key string) error {
	return withDB(o, func(db *edb.DB) error {
		return db.DeleteMark(edb.ScopeKey, key, edb.WhoOwner, edb.VerdictIrrelevant)
	})
}

// AgentUnmark removes the agent's irrelevant mark on one finding key. The
// agent cannot remove a mark that the owner made (engine design 12.5): when
// only the owner has a mark there, the answer is ErrAgentRefused, so the agent
// learns why and does not take it as "no mark".
func AgentUnmark(o Options, key string) error {
	return withDB(o, func(db *edb.DB) error {
		err := db.DeleteMark(edb.ScopeKey, key, edb.WhoAgent, edb.VerdictIrrelevant)
		if !errors.Is(err, edb.ErrNoMark) {
			return err
		}
		marks, merr := db.Marks()
		if merr != nil {
			return merr
		}
		for _, m := range marks {
			if m.Scope == edb.ScopeKey && m.Value == key && m.Who == edb.WhoOwner && m.Verdict == edb.VerdictIrrelevant {
				return fmt.Errorf("%w: the owner marked %s; only the owner can remove that mark", ErrAgentRefused, key)
			}
		}
		return err
	})
}

// withDB runs fn with engine.lock held and the engine database open.
func withDB(o Options, fn func(db *edb.DB) error) error {
	if o.DataDir == "" {
		return fmt.Errorf("%w: the data folder must be set", ErrBadOptions)
	}
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		return err
	}
	defer release()
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db)
}

// checkBlind runs the alert "Flare cannot see" (ruling R69) for a scan that
// saves its state. complete says that the scan reached its end with
// no area that failed as a whole and no stale shard (ruling R73). An error
// line about one input does not count against it, unlike in the agent's
// complete flag: a broken file that stays would else make Flare alert that it
// cannot see while every scan runs. A complete scan sets the last complete
// scan to now.
// While none is stored, the age counts from the first scan, and from now
// when that is not stored either, so a new engine does not alert at once.
// The state is read and written in one step, so the fields that other code
// sets (the first scan, the last summary) are kept. The alert is returned
// only when the state was stored, so that a failed write cannot alert twice.
//
// With tell false (a scan that keeps its state without telling, R670) it
// stores the last complete scan and the start or end of a blind period, but
// never the alert: the person did not see it, so the alert stays due and the
// first recording scan of the same period gives it.
func checkBlind(db *edb.DB, complete bool, now time.Time, tell bool) (*finding.Notification, error) {
	st, err := db.AlertState()
	if err != nil {
		return nil, err
	}
	if complete {
		st.LastComplete = now
	}
	lastComplete := st.LastComplete
	if lastComplete.IsZero() {
		lastComplete = st.FirstScan
	}
	if lastComplete.IsZero() {
		lastComplete = now
	}
	// No stored feed time means that the feed age is unknown, so only the
	// scan age decides.
	feed, _, err := db.FeedGenerated()
	if err != nil {
		return nil, err
	}
	n, bs := finding.Blind(feed, lastComplete, finding.BlindState{Since: st.BlindSince, Alerted: st.BlindAlerted}, now)
	if !tell && n != nil {
		n, bs.Alerted = nil, st.BlindAlerted
	}
	st.BlindSince, st.BlindAlerted = bs.Since, bs.Alerted
	if err := db.SaveAlertState(st); err != nil {
		return nil, err
	}
	return n, nil
}
