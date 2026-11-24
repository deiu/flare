// Package store is the pipeline's local SQLite state: current records, a change
// log by run sequence, per-source sync state, per-CVE facts and publish state.
//
// Writes go through one connection. Iterators (Changes, All, CVEFacts) read
// through a second connection pool, so their callbacks may call any store
// method, including writes. An iterator sees a snapshot from when it started;
// writes made by its callback are not visible to it.
package store

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	_ "modernc.org/sqlite" // pure Go SQLite driver
)

//go:embed schema.sql
var schema string

// Store is the SQLite-backed pipeline state.
type Store struct {
	db *sql.DB // writer, one connection
	// path is the database file; Compact reads the free disk space of its
	// folder through freeBytes, which tests replace.
	path      string
	freeBytes func(dir string) (uint64, error)
	rd        *sql.DB // readers for iterators
}

// State is the sync state of one source.
type State struct {
	ETag, LastModified, Cursor, Extra string
}

// CVESeverity is the CNA and CISA ADP severity of one CVE.
type CVESeverity struct {
	CVE      string
	CNA, ADP feed.Severity
}

// EPSSRow is one EPSS score.
type EPSSRow struct {
	CVE              string
	EPSS, Percentile float64
}

// CVEFacts is everything known about one CVE.
type CVEFacts struct {
	CVE             string
	CNA, ADP, NVD   feed.Severity
	NVDChecked      time.Time
	KEV             *feed.KEVInfo
	AppleExploited  bool
	GoogleExploited bool
	EPSS            float64
	Percentile      float64
	// Shards are the sorted, distinct record shards whose records name the
	// CVE. It is nil when only KEV names the CVE: the signals source then
	// writes only its kev row and NVD does not look it up (R522).
	Shards []string
}

// PublishState is the publish progress of one shard.
type PublishState struct {
	SnapshotSeq, LastPublishedSeq int64
	Snapshot                      feed.FileRef
	SnapshotCreated               time.Time
	Deltas                        []feed.DeltaRef
}

// Open opens or creates the database at path (WAL mode, busy timeout 5000 ms,
// a WAL file that shrinks back to 64 MiB after a checkpoint). A new database
// is made in incremental auto_vacuum mode.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=journal_size_limit(67108864)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := settleNewDatabase(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: set auto_vacuum: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: init schema: %w", err)
	}
	if err := addMissingColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	rd, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, rd: rd, path: path, freeBytes: freeDiskBytes}, nil
}

// addedColumns lists the columns that a later build added to a table that
// the schema only creates when it is missing.
var addedColumns = []struct{ table, column, definition string }{
	{"cve_facts", "google", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "upload_ms", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "upload_files", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "upload_bytes", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "upload_deleted", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "upload_error", "TEXT NOT NULL DEFAULT ''"},
	{"upload_state", "notice_sha256", "TEXT NOT NULL DEFAULT ''"},
}

// addMissingColumns brings a database made by an older build up to the
// current schema. The schema only creates missing tables, so a column added
// later needs this step; the launchd job opens the owner's old file and must
// not fail on it. The names come from addedColumns, never from input.
func addMissingColumns(db *sql.DB) error {
	for _, c := range addedColumns {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, c.table, c.column).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.column + ` ` + c.definition); err != nil {
			return err
		}
	}
	return nil
}

// settleNewDatabase puts a database that has no table yet into incremental
// auto_vacuum mode. SQLite takes that mode only before the first table or
// with a VACUUM, and the WAL pragma of the DSN has already written the file
// header, so the pragma alone has no effect; a VACUUM of the empty file
// applies it and costs nothing. A database with tables is left as it is:
// Compact converts it.
func settleNewDatabase(db *sql.DB) error {
	var tables int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master`).Scan(&tables); err != nil {
		return err
	}
	if tables > 0 {
		return nil
	}
	if _, err := db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
		return err
	}
	_, err := db.Exec(`VACUUM`)
	return err
}

// Close closes the database.
func (s *Store) Close() error {
	err := s.rd.Close()
	if err2 := s.db.Close(); err == nil {
		err = err2
	}
	return err
}

// Ping runs a cheap query on the writer connection. An error means the store
// can no longer be written.
func (s *Store) Ping() error {
	_, err := s.db.Exec(`SELECT count(*) FROM run_seq`)
	return err
}

// LastRunSeq returns the sequence number of the last run (0 on a fresh
// database). It does not change it.
func (s *Store) LastRunSeq() (int64, error) {
	var seq int64
	err := s.db.QueryRow(`SELECT seq FROM run_seq WHERE id = 1`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

// BeginRun returns the next global sequence number (1 on a fresh database).
func (s *Store) BeginRun() (int64, error) {
	var seq int64
	err := s.db.QueryRow(`INSERT INTO run_seq (id, seq) VALUES (1, 1)
		ON CONFLICT(id) DO UPDATE SET seq = seq + 1 RETURNING seq`).Scan(&seq)
	return seq, err
}

// ErrStoreHasRuns means StartAfter found a seq that a run already used.
var ErrStoreHasRuns = errors.New("store: the store has runs, so its seq cannot move")

// StartAfter makes the next BeginRun return seq+1 when the store has no run
// yet. It refuses a store that has used a seq, because a seq that went out must
// never be used again (spec 5.11, R392).
func (s *Store) StartAfter(seq int64) error {
	return s.tx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM run_seq`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrStoreHasRuns
		}
		// seq 0 needs no row: BeginRun starts at 1 by itself.
		if seq <= 0 {
			return nil
		}
		_, err := tx.Exec(`INSERT INTO run_seq (id, seq) VALUES (1, ?)`, seq)
		return err
	})
}

func (s *Store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// contentHash hashes the entry JSON with Vuln.Modified zeroed, without mutating e.
func contentHash(e feed.Entry) (string, error) {
	if e.Vuln != nil {
		v := *e.Vuln
		v.Modified = time.Time{}
		e.Vuln = &v
	}
	b, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// ErrIDTaken means another source already stores a record with the same ID
// in the shard. IDs must be unique per shard: the change log and the
// published files key records by ID only.
var ErrIDTaken = errors.New("store: ID already stored by another source")

// Put stores e for (source, shard, e.ID). It reports false when only
// Vuln.Modified differs from the stored entry. It returns an error that wraps
// ErrIDTaken when another source stores e.ID in shard.
func (s *Store) Put(source, shard string, e feed.Entry, seq int64) (bool, error) {
	e.Op = feed.OpPut
	hash, err := contentHash(e)
	if err != nil {
		return false, err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return false, err
	}
	changed := false
	err = s.tx(func(tx *sql.Tx) error {
		// One query reads the rows of every source for (shard, id), another
		// source first, so the uniqueness check costs no extra query.
		var owner, old string
		switch err := tx.QueryRow(`SELECT source, hash FROM records WHERE shard=? AND id=? ORDER BY source=? LIMIT 1`,
			shard, e.ID, source).Scan(&owner, &old); {
		case err == nil && owner != source:
			return fmt.Errorf("%w: %s in shard %s is stored by %s, not %s", ErrIDTaken, e.ID, shard, owner, source)
		case err == nil && old == hash:
			return nil
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if _, err := tx.Exec(`INSERT INTO records (source, shard, id, hash, body) VALUES (?,?,?,?,?)
			ON CONFLICT(source, shard, id) DO UPDATE SET hash=excluded.hash, body=excluded.body`,
			source, shard, e.ID, hash, string(body)); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO changes (seq, source, shard, id, op, body) VALUES (?,?,?,?,?,?)`,
			seq, source, shard, e.ID, feed.OpPut, string(body)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM aliases WHERE source=? AND shard=? AND id=?`, source, shard, e.ID); err != nil {
			return err
		}
		// A record that comes back is no longer withdrawn, so the drop check
		// must not subtract it (R785).
		if _, err := tx.Exec(`DELETE FROM withdrawals WHERE source=? AND shard=? AND id=?`, source, shard, e.ID); err != nil {
			return err
		}
		for _, cve := range cveIDs(e) {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO aliases (cve, source, shard, id) VALUES (?,?,?,?)`,
				cve, source, shard, e.ID); err != nil {
				return err
			}
		}
		changed = true
		return nil
	})
	return changed, err
}

func cveIDs(e feed.Entry) []string {
	if e.Vuln == nil {
		return nil
	}
	var out []string
	for _, id := range append([]string{e.Vuln.ID}, e.Vuln.Aliases...) {
		if strings.HasPrefix(id, "CVE-") {
			out = append(out, id)
		}
	}
	return out
}

func deleteRecord(tx *sql.Tx, source, shard, id string, seq int64) (bool, error) {
	res, err := tx.Exec(`DELETE FROM records WHERE source=? AND shard=? AND id=?`, source, shard, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if _, err := tx.Exec(`DELETE FROM aliases WHERE source=? AND shard=? AND id=?`, source, shard, id); err != nil {
		return false, err
	}
	_, err = tx.Exec(`INSERT INTO changes (seq, source, shard, id, op, body) VALUES (?,?,?,?,?,NULL)`,
		seq, source, shard, id, feed.OpDel)
	return err == nil, err
}

// Delete removes a record and logs a del change. It reports false if absent.
func (s *Store) Delete(source, shard, id string, seq int64) (bool, error) {
	var ok bool
	err := s.tx(func(tx *sql.Tx) (err error) {
		ok, err = deleteRecord(tx, source, shard, id, seq)
		return err
	})
	return ok, err
}

// Withdraw is Delete for a record that its source marks as withdrawn (OSV's
// withdrawn field). The feed gets an ordinary del change, and the store keeps
// a withdrawals row, so the drop check can tell this loss from a format break
// upstream (R785). It reports false, and writes no row, when the record is
// absent.
func (s *Store) Withdraw(source, shard, id string, seq int64) (bool, error) {
	var ok bool
	err := s.tx(func(tx *sql.Tx) (err error) {
		if ok, err = deleteRecord(tx, source, shard, id, seq); err != nil || !ok {
			return err
		}
		_, err = tx.Exec(`INSERT INTO withdrawals (source, shard, id, seq) VALUES (?,?,?,?)
			ON CONFLICT(source, shard, id) DO UPDATE SET seq=excluded.seq`, source, shard, id, seq)
		return err
	})
	return ok, err
}

// WithdrawnBetween counts, per shard, the records that are still withdrawn
// and were withdrawn in a run with after < seq <= upTo. The drop check
// compares a manifest of seq after with the feed of seq upTo; the upper
// bound keeps out the withdrawals of a later run that the feed of upTo does
// not hold. A shard with none is not in the map.
func (s *Store) WithdrawnBetween(after, upTo int64) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT shard, count(*) FROM withdrawals WHERE seq>? AND seq<=? GROUP BY shard`, after, upTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var shard string
		var n int64
		if err := rows.Scan(&shard, &n); err != nil {
			return nil, err
		}
		out[shard] = n
	}
	return out, rows.Err()
}

// PruneWithdrawals deletes the withdrawals rows with seq <= upTo. The upload
// passes the seq that it put in the bucket, and a run with the upload off
// passes the seq that it published: no later drop check compares with an
// older manifest.
func (s *Store) PruneWithdrawals(upTo int64) error {
	_, err := s.db.Exec(`DELETE FROM withdrawals WHERE seq<=?`, upTo)
	return err
}

// DeleteMissing deletes records of source and shard whose ID is not in seen.
func (s *Store) DeleteMissing(source, shard string, seen map[string]struct{}, seq int64) (int, error) {
	n := 0
	err := s.tx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT id FROM records WHERE source=? AND shard=?`, source, shard)
		if err != nil {
			return err
		}
		var gone []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			if _, ok := seen[id]; !ok {
				gone = append(gone, id)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, id := range gone {
			if _, err := deleteRecord(tx, source, shard, id, seq); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) strings(query string, args ...any) ([]string, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ShardsOf lists the shards a source has records or pending changes in.
func (s *Store) ShardsOf(source string) ([]string, error) {
	return s.strings(`SELECT shard FROM records WHERE source=? UNION SELECT shard FROM changes WHERE source=? ORDER BY 1`,
		source, source)
}

// Shards lists all shards.
func (s *Store) Shards() ([]string, error) {
	return s.strings(`SELECT shard FROM records UNION SELECT shard FROM changes ORDER BY 1`)
}

// ShardCounts returns the number of records each shard holds now. A shard
// with no records is not in the map.
func (s *Store) ShardCounts() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT shard, count(*) FROM records GROUP BY shard`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var shard string
		var n int64
		if err := rows.Scan(&shard, &n); err != nil {
			return nil, err
		}
		out[shard] = n
	}
	return out, rows.Err()
}

func (s *Store) each(query string, args []any, fn func(feed.Entry) error) error {
	rows, err := s.rd.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, op string
		var body sql.NullString
		if err := rows.Scan(&id, &op, &body); err != nil {
			return err
		}
		e := feed.Entry{Op: feed.OpDel, ID: id}
		if op == feed.OpPut {
			if err := json.Unmarshal([]byte(body.String), &e); err != nil {
				return fmt.Errorf("store: decode %s: %w", id, err)
			}
		}
		if err := fn(e); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Changes calls fn with the state at the last change of each ID changed in (after, upTo].
func (s *Store) Changes(shard string, after, upTo int64, fn func(feed.Entry) error) error {
	return s.each(`SELECT id, op, body FROM changes WHERE n IN (
			SELECT MAX(n) FROM changes WHERE shard=? AND seq>? AND seq<=? GROUP BY id) ORDER BY id`,
		[]any{shard, after, upTo}, fn)
}

// PruneChanges deletes change rows with seq <= upTo. The publisher passes the
// run seq after a successful publish, when every change up to it is in a
// published snapshot or delta.
func (s *Store) PruneChanges(upTo int64) error {
	_, err := s.db.Exec(`DELETE FROM changes WHERE seq<=?`, upTo)
	return err
}

// DropShard deletes every records, aliases and changes row of shard and its
// publish_state row, in one transaction, with no change log: the shard is
// retired, so no reader gets its deletes (spec 5.7, R383). A shard with no
// rows is a no-op.
//
// A retired shard stays retired, so Publish calls this on every run. The
// aliases table has no index on shard, and its delete would scan the whole
// table each hour. The check below uses the indexes of the other three tables
// (aliases only has rows for a shard that has records), so a shard that is
// already gone costs three index lookups. A crash before the drop leaves the
// rows or the publish state, so the next call still finds something to drop.
// The withdrawals table needs no check of its own: a shard with a withdrawals
// row also has a change row or, after a publish, a publish state.
func (s *Store) DropShard(shard string) error {
	var any int
	err := s.db.QueryRow(`SELECT 1 FROM (
		SELECT 1 FROM records WHERE shard=?1
		UNION ALL SELECT 1 FROM changes WHERE shard=?1
		UNION ALL SELECT 1 FROM publish_state WHERE shard=?1) LIMIT 1`, shard).Scan(&any)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM records WHERE shard=?`,
			`DELETE FROM aliases WHERE shard=?`,
			`DELETE FROM changes WHERE shard=?`,
			`DELETE FROM publish_state WHERE shard=?`,
			`DELETE FROM withdrawals WHERE shard=?`,
		} {
			if _, err := tx.Exec(q, shard); err != nil {
				return err
			}
		}
		return nil
	})
}

// All calls fn with every current record of the shard, ordered by ID.
func (s *Store) All(shard string, fn func(feed.Entry) error) error {
	return s.each(`SELECT id, 'put', body FROM records WHERE shard=? ORDER BY id`, []any{shard}, fn)
}

func (s *Store) getJSON(table, key string, v any) error {
	var raw string
	err := s.db.QueryRow(`SELECT state FROM `+table+` WHERE `+keyCol(table)+`=?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), v)
}

func (s *Store) setJSON(table, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO `+table+` (`+keyCol(table)+`, state) VALUES (?,?)
		ON CONFLICT(`+keyCol(table)+`) DO UPDATE SET state=excluded.state`, key, string(b))
	return err
}

func keyCol(table string) string {
	if table == "source_state" {
		return "name"
	}
	return "shard"
}

// SourceState returns the sync state of a source (zero value if none).
func (s *Store) SourceState(name string) (State, error) {
	var st State
	err := s.getJSON("source_state", name, &st)
	return st, err
}

// SetSourceState saves the sync state of a source.
func (s *Store) SetSourceState(name string, st State) error {
	return s.setJSON("source_state", name, st)
}

// PublishState returns the publish state of a shard (zero value if none).
func (s *Store) PublishState(shard string) (PublishState, error) {
	var p PublishState
	err := s.getJSON("publish_state", shard, &p)
	return p, err
}

// PublishedShards lists the shards that have a saved publish state.
func (s *Store) PublishedShards() ([]string, error) {
	return s.strings(`SELECT shard FROM publish_state ORDER BY 1`)
}

// SetPublishState saves the publish state of a shard.
func (s *Store) SetPublishState(shard string, p PublishState) error {
	return s.setJSON("publish_state", shard, p)
}

func encSeverity(v feed.Severity) (string, error) {
	if v.Level == "" {
		return "", nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func decSeverity(raw string) (feed.Severity, error) {
	if raw == "" {
		return feed.Severity{Level: feed.SeverityUnknown}, nil
	}
	var v feed.Severity
	err := json.Unmarshal([]byte(raw), &v)
	return v, err
}

// SetCVESeverities upserts CNA and ADP severities in one transaction.
func (s *Store) SetCVESeverities(rows []CVESeverity) error {
	return s.tx(func(tx *sql.Tx) error {
		st, err := tx.Prepare(`INSERT INTO cve_facts (cve, cna, adp) VALUES (?,?,?)
			ON CONFLICT(cve) DO UPDATE SET cna=excluded.cna, adp=excluded.adp`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, r := range rows {
			cna, err := encSeverity(r.CNA)
			if err != nil {
				return err
			}
			adp, err := encSeverity(r.ADP)
			if err != nil {
				return err
			}
			if _, err := st.Exec(r.CVE, cna, adp); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetNVDSeverity records the NVD severity of a CVE and when it was checked.
func (s *Store) SetNVDSeverity(cve string, sev feed.Severity, checked time.Time) error {
	nvd, err := encSeverity(sev)
	if err != nil {
		return err
	}
	var ts int64
	if !checked.IsZero() {
		ts = checked.Unix()
	}
	_, err = s.db.Exec(`INSERT INTO cve_facts (cve, nvd, nvd_checked) VALUES (?,?,?)
		ON CONFLICT(cve) DO UPDATE SET nvd=excluded.nvd, nvd_checked=excluded.nvd_checked`, cve, nvd, ts)
	return err
}

// ReplaceKEV replaces the whole KEV set.
func (s *Store) ReplaceKEV(kev map[string]feed.KEVInfo) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE cve_facts SET kev=NULL WHERE kev IS NOT NULL`); err != nil {
			return err
		}
		st, err := tx.Prepare(`INSERT INTO cve_facts (cve, kev) VALUES (?,?)
			ON CONFLICT(cve) DO UPDATE SET kev=excluded.kev`)
		if err != nil {
			return err
		}
		defer st.Close()
		for cve, info := range kev {
			b, err := json.Marshal(info)
			if err != nil {
				return err
			}
			if _, err := st.Exec(cve, string(b)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReplaceAppleExploited replaces the set of CVEs Apple reports as exploited.
func (s *Store) ReplaceAppleExploited(cves []string) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE cve_facts SET apple=0 WHERE apple<>0`); err != nil {
			return err
		}
		st, err := tx.Prepare(`INSERT INTO cve_facts (cve, apple) VALUES (?,1)
			ON CONFLICT(cve) DO UPDATE SET apple=1`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, cve := range cves {
			if _, err := st.Exec(cve); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReplaceEPSS replaces all EPSS scores in one transaction.
func (s *Store) ReplaceEPSS(rows []EPSSRow) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE cve_facts SET epss=0, percentile=0 WHERE epss<>0 OR percentile<>0`); err != nil {
			return err
		}
		st, err := tx.Prepare(`INSERT INTO cve_facts (cve, epss, percentile) VALUES (?,?,?)
			ON CONFLICT(cve) DO UPDATE SET epss=excluded.epss, percentile=excluded.percentile`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, r := range rows {
			if _, err := st.Exec(r.CVE, r.EPSS, r.Percentile); err != nil {
				return err
			}
		}
		return nil
	})
}

// AddGoogleExploited marks CVEs that Google says have an exploit in the wild.
// It never clears a mark: the blog feed lists only recent posts, so a CVE of
// an older post must stay marked after its post leaves the feed.
func (s *Store) AddGoogleExploited(cves []string) error {
	if len(cves) == 0 {
		return nil
	}
	return s.tx(func(tx *sql.Tx) error {
		st, err := tx.Prepare(`INSERT INTO cve_facts (cve, google) VALUES (?,1)
			ON CONFLICT(cve) DO UPDATE SET google=1`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, cve := range cves {
			if _, err := st.Exec(cve); err != nil {
				return err
			}
		}
		return nil
	})
}

// CVEFacts calls fn for each CVE that a record references or that is in KEV.
func (s *Store) CVEFacts(fn func(CVEFacts) error) error {
	rows, err := s.rd.Query(`SELECT cve, cna, adp, nvd, nvd_checked, kev, apple, google, epss, percentile,
		(SELECT group_concat(DISTINCT shard) FROM aliases a WHERE a.cve = f.cve)
		FROM cve_facts f WHERE kev IS NOT NULL OR EXISTS (SELECT 1 FROM aliases a WHERE a.cve=f.cve)
		ORDER BY cve`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var f CVEFacts
		var cna, adp, nvd string
		var checked, apple, google int64
		var kev, shards sql.NullString
		if err := rows.Scan(&f.CVE, &cna, &adp, &nvd, &checked, &kev, &apple, &google, &f.EPSS, &f.Percentile, &shards); err != nil {
			return err
		}
		if shards.Valid && shards.String != "" {
			// Shard names hold no comma.
			f.Shards = strings.Split(shards.String, ",")
			slices.Sort(f.Shards)
		}
		for _, p := range []struct {
			raw string
			dst *feed.Severity
		}{{cna, &f.CNA}, {adp, &f.ADP}, {nvd, &f.NVD}} {
			if *p.dst, err = decSeverity(p.raw); err != nil {
				return fmt.Errorf("store: decode severity of %s: %w", f.CVE, err)
			}
		}
		if checked != 0 {
			f.NVDChecked = time.Unix(checked, 0).UTC()
		}
		if kev.Valid {
			var k feed.KEVInfo
			if err := json.Unmarshal([]byte(kev.String), &k); err != nil {
				return fmt.Errorf("store: decode kev of %s: %w", f.CVE, err)
			}
			f.KEV = &k
		}
		f.AppleExploited = apple != 0
		f.GoogleExploited = google != 0
		if err := fn(f); err != nil {
			return err
		}
	}
	return rows.Err()
}
