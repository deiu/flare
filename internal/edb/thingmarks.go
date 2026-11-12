package edb

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// ThingFlaw names one row of the thing marks: a flaw in a thing, in one
// place, which finding.MarkPlace gives (R535; for an image package the place
// is the image name, R567).
type ThingFlaw struct{ ThingID, FlawID, Place string }

// ThingMark is the owner's ignore of one flaw in one thing (R534). Tier and
// Facts are those of the most urgent finding of the flaw at the time of the
// ignore; Facts stays raw JSON for the reason that MarkRecord gives. Keys
// are the finding keys that the row hid in the last recording scan or
// KeepState scan (R537, R670).
type ThingMark struct {
	ThingID, FlawID, Place, Reason string
	Date                           time.Time
	Tier                           string
	Facts                          json.RawMessage
	Keys                           []string
}

func encodeKeys(keys []string) (string, error) {
	if keys == nil {
		keys = []string{}
	}
	b, err := json.Marshal(keys)
	return string(b), err
}

// AddThingMarks stores the marks in one transaction. A mark with the same
// thing, flaw and place replaces the stored one.
func (d *DB) AddThingMarks(ms []ThingMark) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, m := range ms {
		facts := string(m.Facts)
		if facts == "" {
			facts = "null"
		}
		keys, err := encodeKeys(m.Keys)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO thing_marks (thing_id, flaw_id, place, reason, date, tier, facts, keys) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			m.ThingID, m.FlawID, m.Place, m.Reason, m.Date.UTC().Format(time.RFC3339Nano), m.Tier, facts, keys); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ThingMarks returns every thing mark that can be read, in a fixed order so
// that two scans apply them the same way, and one error for each row that
// cannot be read (a bad date or bad keys). Such a row is left out, so it
// hides nothing and its thing shows: doubt shows the thing
// (docs/conventions/doubt-means-not-sure.md), and one damaged row must not
// stop every scan. The caller says so in the scan output. Facts that cannot
// be read stay in the row, because finding.ApplyMarks already reads them as
// no facts, which shows the finding. The last return is only for a failed
// read of the table.
func (d *DB) ThingMarks() ([]ThingMark, []error, error) {
	rows, err := d.rd.Query(`SELECT thing_id, flaw_id, place, reason, date, tier, facts, keys FROM thing_marks ORDER BY thing_id, flaw_id, place`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []ThingMark
	var bad []error
	for rows.Next() {
		var m ThingMark
		var date, facts, keys string
		if err := rows.Scan(&m.ThingID, &m.FlawID, &m.Place, &m.Reason, &date, &m.Tier, &facts, &keys); err != nil {
			return nil, nil, err
		}
		if m.Date, err = time.Parse(time.RFC3339Nano, date); err != nil {
			bad = append(bad, fmt.Errorf("edb: thing mark %q %q has a bad date %q: %w", m.ThingID, m.FlawID, date, err))
			continue
		}
		m.Facts = json.RawMessage(facts)
		if err := json.Unmarshal([]byte(keys), &m.Keys); err != nil {
			bad = append(bad, fmt.Errorf("edb: thing mark %q %q has bad keys: %w", m.ThingID, m.FlawID, err))
			continue
		}
		out = append(out, m)
	}
	return out, bad, rows.Err()
}

// DeleteThingMarks removes every mark of one thing and says how many it
// removed. A thing with no marks is no error: the caller decides whether
// that is a typo (the ErrNoMark of AddMark's twin).
func (d *DB) DeleteThingMarks(thingID string) (int64, error) {
	res, err := d.db.Exec(`DELETE FROM thing_marks WHERE thing_id = ?`, thingID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateThingMarks follows the things that got a new ID and refreshes the
// keys of the rows that hid findings (R537), in one transaction, so that a
// stop in the middle leaves no half a move. For each new ID of carry, the
// rows of its old ID are copied under it when the new ID has none, and then
// the rows of every old ID that gave a copy are deleted (one old ID may give
// copies to several new IDs). After that the keys of each named row are set.
func (d *DB) UpdateThingMarks(carry map[string]string, keys map[ThingFlaw][]string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A fixed order, so that two runs agree on which new ID is checked first.
	news := make([]string, 0, len(carry))
	for n := range carry {
		news = append(news, n)
	}
	sort.Strings(news)
	gave := map[string]bool{}
	for _, n := range news {
		old := carry[n]
		var has int
		if err := tx.QueryRow(`SELECT count(*) FROM thing_marks WHERE thing_id = ?`, n).Scan(&has); err != nil {
			return err
		}
		if has > 0 {
			continue
		}
		res, err := tx.Exec(`INSERT INTO thing_marks (thing_id, flaw_id, place, reason, date, tier, facts, keys)
			SELECT ?, flaw_id, place, reason, date, tier, facts, keys FROM thing_marks WHERE thing_id = ?`, n, old)
		if err != nil {
			return err
		}
		if c, err := res.RowsAffected(); err != nil {
			return err
		} else if c > 0 {
			gave[old] = true
		}
	}
	for old := range gave {
		if _, err := tx.Exec(`DELETE FROM thing_marks WHERE thing_id = ?`, old); err != nil {
			return err
		}
	}
	for k, v := range keys {
		enc, err := encodeKeys(v)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE thing_marks SET keys = ? WHERE thing_id = ? AND flaw_id = ? AND place = ?`, enc, k.ThingID, k.FlawID, k.Place); err != nil {
			return err
		}
	}
	return tx.Commit()
}
