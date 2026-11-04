package edb

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// StoredFinding is one row of the findings table. Area is the scan area that
// found it and Path is where (a lock file, an app, an image). JSON is the
// finding as the engine wrote it. The edb package never reads it, because
// the finding package depends on edb (through match) and edb must not depend
// on it.
type StoredFinding struct {
	Key       string
	Area      string
	Path      string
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
// is already stored keeps its first_seen and gets the new area, path and
// JSON, so the first time a problem was seen survives every later scan.
//
// A stored finding that fs does not hold is deleted only when covered says
// the scan covered its key, area and path: then a finding that is gone was
// fixed. The key tells the caller the finding's ecosystem.
// One that the scan did not cover (an area that did not run or failed, a
// folder that was not selected, data that was stale) is kept with its
// first_seen. A nil covered deletes nothing.
func (d *DB) SaveFindings(fs []StoredFinding, covered func(key, area, path string) bool) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if covered != nil {
		keep := make(map[string]bool, len(fs))
		for _, f := range fs {
			keep[f.Key] = true
		}
		rows, err := tx.Query(`SELECT key, area, path FROM findings`)
		if err != nil {
			return err
		}
		var gone []string
		for rows.Next() {
			var key, area, path string
			if err := rows.Scan(&key, &area, &path); err != nil {
				rows.Close()
				return err
			}
			if !keep[key] && covered(key, area, path) {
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
		if _, err := tx.Exec(`INSERT INTO findings (key, area, path, first_seen, json) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET area = excluded.area, path = excluded.path, json = excluded.json`,
			f.Key, f.Area, f.Path, f.FirstSeen.UTC().Format(time.RFC3339Nano), string(f.JSON)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StoredFindingJSONs returns the JSON of every stored finding, including
// those of areas that the last scan did not cover. The caller decodes them;
// this package cannot import finding.
func (d *DB) StoredFindingJSONs() ([][]byte, error) {
	rows, err := d.rd.Query(`SELECT json FROM findings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		out = append(out, []byte(body))
	}
	return out, rows.Err()
}

// FindingJSON returns the stored JSON of one finding key. The bool is false
// when no scan stored the key.
func (d *DB) FindingJSON(key string) ([]byte, bool, error) {
	var body string
	err := d.rd.QueryRow(`SELECT json FROM findings WHERE key = ?`, key).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []byte(body), true, nil
}
