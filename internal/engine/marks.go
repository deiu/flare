package engine

// This file holds the marks and the notification state of a scan, and the
// owner's mark command (engine design 6.2 and 6.3, main design 7.2).

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/lock"
)

// ErrNoFinding means a mark names a finding key that no scan stored. A mark
// on it would hide nothing, so a typo is refused and not taken as done.
var ErrNoFinding = errors.New("engine: no stored finding with this key")

// applyMarks splits the findings of a scan into the active and the marked
// list with the stored marks.
func applyMarks(db *edb.DB, fs []finding.Finding) (active, marked []finding.Finding, err error) {
	marks, err := db.Marks()
	if err != nil {
		return nil, nil, err
	}
	active, marked = finding.ApplyMarks(fs, marks)
	return active, marked, nil
}

// notify returns the notifications of the active findings and records them
// as sent at now. With record false (Options.NoNotifyState) it reads the
// state and writes nothing, so a dry run does not use up a notification.
//
// A stored row whose facts cannot be read is left out, as if it was never
// sent; the other rows of its CVE still count. Notifying a second time is a
// smaller error than missing a notify finding.
func notify(db *edb.DB, active []finding.Finding, record bool, now time.Time) ([]finding.Notification, error) {
	rows, err := db.Notified()
	if err != nil {
		return nil, err
	}
	sent := make(map[string]finding.Sent, len(rows))
	for key, r := range rows {
		var f finding.Facts
		if json.Unmarshal(r.Facts, &f) == nil {
			sent[key] = finding.Sent{VulnID: r.VulnID, Tier: r.Tier, Facts: f}
		}
	}
	notes, due := finding.Notifications(active, sent)
	if !record || len(due) == 0 {
		return notes, nil
	}
	save := make([]edb.NotifiedRow, 0, len(due))
	for key, s := range due {
		body, err := json.Marshal(s.Facts)
		if err != nil {
			return nil, err
		}
		save = append(save, edb.NotifiedRow{Key: key, VulnID: s.VulnID, Tier: s.Tier, Facts: body, Date: now})
	}
	return notes, db.SaveNotified(save)
}

// Mark stores the owner's irrelevant mark on one stored finding, with the
// tier and facts that the finding has now: the finding comes back when a
// later scan finds it more urgent than that (engine design 6.3). It takes
// engine.lock, because only one engine process may write the database.
func Mark(o Options, key, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: a mark needs a reason", ErrBadOptions)
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	return withDB(o, func(db *edb.DB) error {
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
		facts, err := json.Marshal(finding.FactsOf(f))
		if err != nil {
			return err
		}
		return db.AddMark(edb.MarkRecord{
			Scope: edb.ScopeKey, Value: key, Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant,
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
