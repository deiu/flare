package edb

import (
	"database/sql"
	"path/filepath"
	"strings"
	"time"
)

// How long a row that nothing needs stays before Cleanup deletes it, counted
// from the first cleanup that saw it not needed (gone_since). A notified row
// stays for a month so that a finding which comes back soon does not notify
// twice; a mark stays for 90 days after the fix so that a regression keeps
// the owner's decision.
const (
	notifiedGoneFor = 30 * 24 * time.Hour
	markGoneFor     = 90 * 24 * time.Hour
)

// How long a done thing and an old "Tomorrow" mark stay before Cleanup
// deletes them: 7 days, which is the plan's ruling for the things.
const thingsKeptFor = 7 * 24 * time.Hour

// CleanupStats counts what Cleanup deleted, and how many bytes of the file
// it gave back to the disk.
type CleanupStats struct {
	Notified, GoCalls, Marks, Findings int
	Inputs                             int
	DoneThings, Tomorrows              int
	FreedBytes                         int64
}

// Cleanup deletes, in one transaction, the rows that nothing needs any more:
//
//   - notified rows that are not live for 30 days. A row is live when its
//     key is a stored finding or its vuln (the notification ID) is the
//     notification ID of a stored finding, because a component that updates
//     and stays vulnerable
//     gets a new key, and the old row is then the only thing that keeps its
//     vuln or group quiet (rulings R28, R59, R61). notified.gone_since is set
//     when a cleanup first sees the row not live and cleared when it is live
//     again; the date of the notification is not used;
//   - inputs of codeKinds (the kinds that the walk of the code folders
//     finds) whose path is under none of codeFolders. SaveInputs deletes
//     an input only where the scan covered it, so without this the input of
//     a folder that the person removed would stay, and keep its shards
//     (ruling R294);
//   - gocalls rows of a module that is no stored input, after the inputs
//     above are gone;
//   - irrelevant marks of scope key whose finding has been gone for 90 days
//     (marks.gone_since: set when a cleanup first sees the key without a
//     finding, cleared when the finding is back);
//   - done things done more than 7 days ago;
//   - "Tomorrow" marks whose until time is more than 7 days ago and whose
//     thing has no stored row. A thing that the scans keep as not checked
//     (Docker off for a week) keeps its row and so its mark: the mark ends
//     only when a scan sees the thing, and the alert put aside then comes
//     again (things design, section 5; ruling R100). A thing that left
//     with no done row (marked, hidden, its folder removed) has no row, so
//     its mark goes;
//   - findings of area code whose path is under none of codeFolders.
//
// Nothing else is deleted. In particular a harness review (accepted,
// tool_wrong, flare_wrong) stays, because it often answers a missed
// difference whose key is a tool key and never a finding key, and the marks
// of scope vuln, component and image are patterns that stay for good.
//
// notifyIDOf gives the notification ID of one stored finding JSON, or ""
// when it cannot tell; edb cannot read the JSON itself (see StoredFinding).
// The IDs are read after the code findings outside codeFolders are deleted,
// so a removed folder does not keep notified rows live, and one row at a
// time, so that a long list of findings is never in memory at once.
//
// Only a scan of the whole Mac may call this: a scan of one area or of
// other folders would make a finding that it did not cover look fixed. A
// folder that the scan did not read is no reason to skip it, because the
// scan keeps the stored findings, inputs and things there, and those stand
// for what it did not read. The caller skips it only when the path of a
// chosen folder may be wrong (a chosen folder that is gone or unreadable,
// ruling R294), because the rule of codeFolders would then delete the rows
// of that folder. codeFolders should list each folder as it was given and
// with links resolved, because the scanner stores resolved paths. When the
// free pages are then more than 10% of the file, it runs an incremental
// vacuum.
func (d *DB) Cleanup(now time.Time, codeFolders, codeKinds []string, notifyIDOf func(findingJSON []byte) string) (CleanupStats, error) {
	var st CleanupStats
	tx, err := d.db.Begin()
	if err != nil {
		return st, err
	}
	defer tx.Rollback()

	if st.Findings, err = deleteFindingsOutside(tx, codeFolders); err != nil {
		return st, err
	}
	live, err := liveNotifyIDs(tx, notifyIDOf)
	if err != nil {
		return st, err
	}
	if st.Notified, err = expireNotified(tx, now, live); err != nil {
		return st, err
	}
	if st.Inputs, err = deleteInputsOutside(tx, codeKinds, codeFolders); err != nil {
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
	if st.DoneThings, err = expireTimed(tx, `things_done`, `done_at`, `id, done_at`, ``, now); err != nil {
		return st, err
	}
	if st.Tomorrows, err = expireTimed(tx, `things_tomorrow`, `until`, `thing_id`, `thing_id NOT IN (SELECT id FROM things)`, now); err != nil {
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

// deleteInputsOutside deletes the inputs of the kinds whose path is under
// none of the folders, by the rule of deleteFindingsOutside.
func deleteInputsOutside(tx *sql.Tx, kinds, folders []string) (int, error) {
	type key struct{ kind, path string }
	var drop []key
	for _, kind := range kinds {
		rows, err := tx.Query(`SELECT path FROM inputs WHERE kind = ?`, kind)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				rows.Close()
				return 0, err
			}
			if !underAny(path, folders) {
				drop = append(drop, key{kind, path})
			}
		}
		if err := closeRows(rows); err != nil {
			return 0, err
		}
	}
	for _, k := range drop {
		if _, err := tx.Exec(`DELETE FROM inputs WHERE kind = ? AND path = ?`, k.kind, k.path); err != nil {
			return 0, err
		}
	}
	return len(drop), nil
}

// liveNotifyIDs returns the notification IDs of the stored findings. The
// table holds this scan's findings, marked ones too, and also those of an
// area that the scan did not cover (images while Docker is stopped); their
// rows must stay, or the alert would come again when Docker answers.
func liveNotifyIDs(tx *sql.Tx, notifyIDOf func([]byte) string) (map[string]bool, error) {
	rows, err := tx.Query(`SELECT json FROM findings`)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			rows.Close()
			return nil, err
		}
		if id := notifyIDOf(body); id != "" {
			live[id] = true
		}
	}
	return live, closeRows(rows)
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

// expireNotified starts the clock of a notified row that is not live, stops
// it when the row is live again and deletes the rows whose clock is older
// than 30 days.
func expireNotified(tx *sql.Tx, now time.Time, liveIDs map[string]bool) (int, error) {
	rows, err := tx.Query(`SELECT key, vuln, gone_since, key IN (SELECT key FROM findings) FROM notified`)
	if err != nil {
		return 0, err
	}
	type update struct{ key, since string }
	var set, drop []update
	for rows.Next() {
		var key, vuln, since string
		var inFindings bool
		if err := rows.Scan(&key, &vuln, &since, &inFindings); err != nil {
			rows.Close()
			return 0, err
		}
		live := inFindings || liveIDs[vuln]
		switch {
		case live && since != "":
			set = append(set, update{key, ""})
		case !live && since == "":
			set = append(set, update{key, now.UTC().Format(time.RFC3339)})
		case !live:
			// A clock that cannot be read is left alone: the row is history
			// that cannot be made again.
			if t, err := time.Parse(time.RFC3339, since); err == nil && now.Sub(t) > notifiedGoneFor {
				drop = append(drop, update{key, since})
			}
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	for _, u := range set {
		if _, err := tx.Exec(`UPDATE notified SET gone_since = ? WHERE key = ?`, u.since, u.key); err != nil {
			return 0, err
		}
	}
	for _, u := range drop {
		if _, err := tx.Exec(`DELETE FROM notified WHERE key = ?`, u.key); err != nil {
			return 0, err
		}
	}
	return len(drop), nil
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

// expireTimed deletes the rows of table whose time column is more than 7 days
// before now. The stored times are RFC 3339 with a varying fraction, so they
// are parsed and not compared as text. A time that cannot be read is left
// alone: the row is history that cannot be made again. key lists the columns
// that identify a row; all are text. where, when not empty, is an SQL
// condition that a row must also meet to be deleted.
func expireTimed(tx *sql.Tx, table, timeCol, key, where string, now time.Time) (int, error) {
	q := `SELECT ` + key + `, ` + timeCol + ` FROM ` + table
	if where != "" {
		q += ` WHERE ` + where
	}
	rows, err := tx.Query(q)
	if err != nil {
		return 0, err
	}
	n := len(strings.Split(key, ","))
	var drop [][]any
	for rows.Next() {
		vals := make([]string, n+1)
		dest := make([]any, n+1)
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			return 0, err
		}
		if t, err := time.Parse(time.RFC3339Nano, vals[n]); err == nil && now.Sub(t) > thingsKeptFor {
			args := make([]any, n)
			for i := range args {
				args[i] = vals[i]
			}
			drop = append(drop, args)
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	var match []string
	for _, col := range strings.Split(key, ",") {
		match = append(match, strings.TrimSpace(col)+" = ?")
	}
	del := `DELETE FROM ` + table + ` WHERE ` + strings.Join(match, " AND ")
	for _, args := range drop {
		if _, err := tx.Exec(del, args...); err != nil {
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
