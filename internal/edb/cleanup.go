package edb

import (
	"database/sql"
	"path/filepath"
	"strings"
	"time"
)

// How long a row that has no live finding stays before Cleanup deletes it.
// A notified row stays for a month so that a finding which comes back soon
// does not notify twice; a mark stays for 90 days after the fix so that a
// regression keeps the owner's decision.
const (
	notifiedGoneFor = 30 * 24 * time.Hour
	markGoneFor     = 90 * 24 * time.Hour
)

// CleanupStats counts what Cleanup deleted, and how many bytes of the file
// it gave back to the disk.
type CleanupStats struct {
	Notified, GoCalls, Marks, Findings int
	FreedBytes                         int64
}

// Cleanup deletes, in one transaction, the rows that nothing needs any more:
//
//   - notified rows whose key is no stored finding and whose date is older
//     than 30 days;
//   - gocalls rows of a module that is no stored input;
//   - irrelevant marks of scope key whose finding has been gone for 90 days
//     (marks.gone_since: set when a cleanup first sees the key without a
//     finding, cleared when the finding is back);
//   - findings of area code whose path is under none of codeFolders.
//
// Nothing else is deleted. In particular a harness review (accepted,
// tool_wrong, flare_wrong) stays, because it often answers a missed
// difference whose key is a tool key and never a finding key, and the marks
// of scope vuln, component and image are patterns that stay for good.
//
// The caller must pass a complete findings list: a scan that did not see the
// whole Mac must not call this, because a finding it did not cover would look
// fixed. codeFolders should list each folder as it was given and with links
// resolved, because the scanner stores resolved paths. When the free pages
// are then more than 10% of the file, it runs an incremental vacuum.
func (d *DB) Cleanup(now time.Time, codeFolders []string) (CleanupStats, error) {
	var st CleanupStats
	tx, err := d.db.Begin()
	if err != nil {
		return st, err
	}
	defer tx.Rollback()

	if st.Findings, err = deleteFindingsOutside(tx, codeFolders); err != nil {
		return st, err
	}
	if st.Notified, err = deleteOldNotified(tx, now); err != nil {
		return st, err
	}
	res, err := tx.Exec(`DELETE FROM gocalls WHERE module NOT IN (SELECT path FROM inputs)`)
	if err != nil {
		return st, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return st, err
	}
	st.GoCalls = int(n)
	if st.Marks, err = expireMarks(tx, now); err != nil {
		return st, err
	}
	if err := tx.Commit(); err != nil {
		return st, err
	}

	freed, err := d.vacuumIfSparse()
	st.FreedBytes = freed
	return st, err
}

// deleteFindingsOutside deletes the code findings whose path is under none
// of the folders. A folder is matched as a path prefix with a separator, so
// /repo does not cover /repo2.
func deleteFindingsOutside(tx *sql.Tx, folders []string) (int, error) {
	rows, err := tx.Query(`SELECT key, path FROM findings WHERE area = 'code'`)
	if err != nil {
		return 0, err
	}
	var drop []string
	for rows.Next() {
		var key, path string
		if err := rows.Scan(&key, &path); err != nil {
			rows.Close()
			return 0, err
		}
		if !underAny(path, folders) {
			drop = append(drop, key)
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	for _, key := range drop {
		if _, err := tx.Exec(`DELETE FROM findings WHERE key = ?`, key); err != nil {
			return 0, err
		}
	}
	return len(drop), nil
}

func underAny(path string, folders []string) bool {
	for _, f := range folders {
		f = filepath.Clean(f)
		if path == f || strings.HasPrefix(path, strings.TrimSuffix(f, "/")+"/") {
			return true
		}
	}
	return false
}

// deleteOldNotified deletes the notified rows of keys that have no stored
// finding and are older than 30 days. A row whose date cannot be read is
// kept: it is history that cannot be made again, and a bad date is no
// reason to lose it.
func deleteOldNotified(tx *sql.Tx, now time.Time) (int, error) {
	rows, err := tx.Query(`SELECT key, date FROM notified WHERE key NOT IN (SELECT key FROM findings)`)
	if err != nil {
		return 0, err
	}
	var drop []string
	for rows.Next() {
		var key, date string
		if err := rows.Scan(&key, &date); err != nil {
			rows.Close()
			return 0, err
		}
		if t, err := parseStoredTime(date); err == nil && now.Sub(t) > notifiedGoneFor {
			drop = append(drop, key)
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	for _, key := range drop {
		if _, err := tx.Exec(`DELETE FROM notified WHERE key = ?`, key); err != nil {
			return 0, err
		}
	}
	return len(drop), nil
}

// parseStoredTime reads a date that this package stored: RFC 3339, or the
// plain day of an older row.
func parseStoredTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02", s)
}

// expireMarks starts the clock of an irrelevant key mark whose finding is
// gone, stops it when the finding is back and deletes the marks whose clock
// is older than 90 days. Only irrelevant marks of scope key take part.
func expireMarks(tx *sql.Tx, now time.Time) (int, error) {
	const mine = `scope = 'key' AND verdict = 'irrelevant'`
	if _, err := tx.Exec(`UPDATE marks SET gone_since = '' WHERE ` + mine + ` AND gone_since != ''
		AND value IN (SELECT key FROM findings)`); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE marks SET gone_since = ? WHERE `+mine+` AND gone_since = ''
		AND value NOT IN (SELECT key FROM findings)`, now.UTC().Format(time.RFC3339)); err != nil {
		return 0, err
	}
	rows, err := tx.Query(`SELECT scope, value, who, gone_since FROM marks WHERE ` + mine + ` AND gone_since != ''`)
	if err != nil {
		return 0, err
	}
	type id struct{ scope, value, who string }
	var drop []id
	for rows.Next() {
		var m id
		var since string
		if err := rows.Scan(&m.scope, &m.value, &m.who, &since); err != nil {
			rows.Close()
			return 0, err
		}
		if t, err := time.Parse(time.RFC3339, since); err == nil && now.Sub(t) > markGoneFor {
			drop = append(drop, m)
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	for _, m := range drop {
		if _, err := tx.Exec(`DELETE FROM marks WHERE scope = ? AND value = ? AND who = ?`, m.scope, m.value, m.who); err != nil {
			return 0, err
		}
	}
	return len(drop), nil
}

// vacuumIfSparse gives the free pages back when they are more than 10% of
// the file, and returns the bytes freed. Small free lists are left alone: an
// incremental vacuum rewrites pages and a few free ones are reused soon.
func (d *DB) vacuumIfSparse() (int64, error) {
	var pages, free, size int64
	if err := d.db.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
		return 0, err
	}
	if err := d.db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil {
		return 0, err
	}
	if err := d.db.QueryRow(`PRAGMA page_size`).Scan(&size); err != nil {
		return 0, err
	}
	if pages == 0 || free*10 <= pages {
		return 0, nil
	}
	if err := d.IncrementalVacuum(); err != nil {
		return 0, err
	}
	return free * size, nil
}
