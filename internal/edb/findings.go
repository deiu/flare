package edb

import (
	"fmt"
	"time"
)

// StoredFinding is one row of the findings table. JSON is the finding as the
// engine wrote it. The edb package never reads it, because the finding
// package depends on edb (through match) and edb must not depend on it.
type StoredFinding struct {
	Key       string
	FirstSeen time.Time
	JSON      []byte
}

// FindingsFirstSeen returns the first time each stored finding key was seen.
func (d *DB) FindingsFirstSeen() (map[string]time.Time, error) {
	rows, err := d.rd.Query(`SELECT key, first_seen FROM findings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var key, seen string
		if err := rows.Scan(&key, &seen); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, seen)
		if err != nil {
			return nil, fmt.Errorf("edb: finding %q has a bad first_seen %q: %w", key, seen, err)
		}
		out[key] = t
	}
	return out, rows.Err()
}

// SaveFindings stores the findings of one scan in one transaction. A key that
// is already stored keeps its first_seen and gets the new JSON, so the first
// time a problem was seen survives every later scan.
//
// With replace, each stored finding that fs does not hold is deleted. The
// engine asks for it only after a scan of every area with no error: then a
// finding that is gone was fixed. After a partial scan, the findings of the
// areas that did not run or that failed are kept, with their first_seen.
func (d *DB) SaveFindings(fs []StoredFinding, replace bool) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if replace {
		keep := make(map[string]bool, len(fs))
		for _, f := range fs {
			keep[f.Key] = true
		}
		rows, err := tx.Query(`SELECT key FROM findings`)
		if err != nil {
			return err
		}
		var gone []string
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				rows.Close()
				return err
			}
			if !keep[key] {
				gone = append(gone, key)
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		for _, key := range gone {
			if _, err := tx.Exec(`DELETE FROM findings WHERE key = ?`, key); err != nil {
				return err
			}
		}
	}
	for _, f := range fs {
		if _, err := tx.Exec(`INSERT INTO findings (key, first_seen, json) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET json = excluded.json`,
			f.Key, f.FirstSeen.UTC().Format(time.RFC3339Nano), string(f.JSON)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
