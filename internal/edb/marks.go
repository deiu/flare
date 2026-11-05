package edb

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Mark scopes (engine design 4.4): one finding key, or a pattern that covers
// the same vulnerability, component or image in every place.
const (
	ScopeKey       = "key"       // the value is a finding key
	ScopeVuln      = "vuln"      // the value is a primary vulnerability ID
	ScopeComponent = "component" // the value is ecosystem|name
	ScopeImage     = "image"     // the value is an image digest
)

// Who made a mark or a review (engine design 6.2). The agent is the user's
// local agent (engine design 12.5): its irrelevant mark hides a finding like
// the owner's, but it is never a harness review.
const (
	WhoOwner   = "owner"
	WhoBuilder = "builder"
	WhoAgent   = "agent"
)

// Verdicts (engine design 4.4 and 6.2). Only irrelevant is a mark that hides
// a finding; the others are reviews for the harness.
const (
	VerdictIrrelevant = "irrelevant"
	VerdictFlareWrong = "flare_wrong"
	VerdictToolWrong  = "tool_wrong"
	VerdictAccepted   = "accepted"
)

// ErrNoMark means DeleteMark found no mark to delete, so a typo in a key is
// reported and not taken as done.
var ErrNoMark = errors.New("edb: no such mark")

// MarkRecord is one mark or review in the store of engine design 6.2. Tier
// and Facts are those of the finding at the time of the mark, so that a
// later scan can tell whether it became more urgent. Facts is a JSON
// finding.Facts: it stays raw here because the finding package depends on
// edb (through match) and edb must not depend on it.
type MarkRecord struct {
	Scope, Value, Who, Verdict, Reason string
	Date                               time.Time
	Tier                               string
	Facts                              json.RawMessage
}

// AddMark stores a mark. A mark with the same scope, value and who replaces
// the stored one: one person has one verdict on one thing.
func (d *DB) AddMark(m MarkRecord) error {
	facts := string(m.Facts)
	if facts == "" {
		facts = "null"
	}
	_, err := d.db.Exec(`INSERT INTO marks (scope, value, who, verdict, reason, date, tier, facts) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope, value, who) DO UPDATE SET verdict = excluded.verdict, reason = excluded.reason,
		date = excluded.date, tier = excluded.tier, facts = excluded.facts`,
		m.Scope, m.Value, m.Who, m.Verdict, m.Reason, m.Date.UTC().Format(time.RFC3339Nano), m.Tier, facts)
	return err
}

// Marks returns every stored mark and review, in a fixed order so that two
// scans apply them the same way.
func (d *DB) Marks() ([]MarkRecord, error) {
	rows, err := d.rd.Query(`SELECT scope, value, who, verdict, reason, date, tier, facts FROM marks ORDER BY scope, value, who`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MarkRecord
	for rows.Next() {
		var m MarkRecord
		var date, facts string
		if err := rows.Scan(&m.Scope, &m.Value, &m.Who, &m.Verdict, &m.Reason, &date, &m.Tier, &facts); err != nil {
			return nil, err
		}
		if m.Date, err = time.Parse(time.RFC3339Nano, date); err != nil {
			return nil, fmt.Errorf("edb: mark %s %q has a bad date %q: %w", m.Scope, m.Value, date, err)
		}
		m.Facts = json.RawMessage(facts)
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteMark deletes the record of who on scope and value when its verdict
// is verdict. The records of others on the same thing stay: the owner
// removing a mark must not remove the builder's review. The verdict is part
// of the match because one person keeps one record per scope and value, and
// that record may be a harness review: removing an irrelevant mark must not
// remove it. It returns ErrNoMark when there is no such record.
func (d *DB) DeleteMark(scope, value, who, verdict string) error {
	res, err := d.db.Exec(`DELETE FROM marks WHERE scope = ? AND value = ? AND who = ? AND verdict = ?`, scope, value, who, verdict)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: %s %q by %s with verdict %s", ErrNoMark, scope, value, who, verdict)
	}
	return nil
}

// NotifiedRow is one finding that a notification was sent for, with its
// primary vulnerability ID and its tier and facts (a JSON finding.Facts) at
// that time.
type NotifiedRow struct {
	Key    string
	VulnID string
	Tier   string
	Facts  json.RawMessage
	Date   time.Time
	// Channel is which alert rule wrote the row (alert, summary, reminder or
	// first, ruling R69). The finding package names the values; edb only
	// stores them.
	Channel string
}

// Notified returns the notified rows by finding key.
func (d *DB) Notified() (map[string]NotifiedRow, error) {
	rows, err := d.rd.Query(`SELECT key, vuln, tier, facts, date, channel FROM notified`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]NotifiedRow{}
	for rows.Next() {
		var n NotifiedRow
		var facts, date string
		if err := rows.Scan(&n.Key, &n.VulnID, &n.Tier, &facts, &date, &n.Channel); err != nil {
			return nil, err
		}
		if n.Date, err = time.Parse(time.RFC3339Nano, date); err != nil {
			return nil, fmt.Errorf("edb: notified %q has a bad date %q: %w", n.Key, date, err)
		}
		n.Facts = json.RawMessage(facts)
		out[n.Key] = n
	}
	return out, rows.Err()
}

// SaveNotified stores the findings that were notified now, in one
// transaction. A key that is stored already gets the new tier, facts and
// date, which the next "more urgent" check compares with. Only Cleanup
// deletes rows, after 30 days not live (ruling R63).
func (d *DB) SaveNotified(ns []NotifiedRow) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, n := range ns {
		// A caller that names no channel means the old behaviour, an alert.
		channel := n.Channel
		if channel == "" {
			channel = "alert"
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO notified (key, vuln, tier, facts, date, channel) VALUES (?, ?, ?, ?, ?, ?)`,
			n.Key, n.VulnID, n.Tier, string(n.Facts), n.Date.UTC().Format(time.RFC3339Nano), channel); err != nil {
			return err
		}
	}
	return tx.Commit()
}
