// Package edb is the engine's local SQLite database of feed data: vulnerability
// records indexed by affected package, signals, end-of-life cycles and the
// product mapping. It is separate from the pipeline store and shares no tables
// with it.
//
// Writes go through one connection. Reads use a second, query-only handle, so
// a read never blocks on the writer in WAL mode.
package edb

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/deiu/flare/internal/feed"
	_ "modernc.org/sqlite" // pure Go SQLite driver
)

//go:embed schema.sql
var schema string

const (
	metaPubKeyHash = "pubkey_hash"
	metaSeq        = "seq"
	metaGenerated  = "generated"
)

// DB is the SQLite-backed engine database.
type DB struct {
	db *sql.DB // writer, one connection
	rd *sql.DB // reader, query only

	// vacuumErr is the error of the VACUUM that makes the file shrink after
	// the upgrade to schema 2. The database is valid without it.
	vacuumErr error
}

// PkgKey identifies a package; Name is normalized with NormalizeName.
type PkgKey struct {
	Ecosystem, Name string
}

// Changes lists what an ApplyShard call touched. ApplyShard itself deletes
// the stored matches of the packages it lists, so the engine does not need
// Changes to know what to match again: a sync in another process, whose
// Changes no scan sees, keeps the stored matches true too.
//
// For a record, both its old and its new affected packages are in Packages.
// A snapshot replaces a whole shard, so it sets All and also lists every
// package it removed or wrote; that tells a consumer which ecosystems the
// snapshot covers. CVEs holds the CVE of each entry of a kev, epss or
// severity shard, and of each row that a snapshot of one of them removes.
type Changes struct {
	Packages map[PkgKey]bool
	CVEs     map[string]bool
	All      bool
}

// ErrNewerSchema means the database was made by a newer Flare (its
// user_version is above schemaVersion). The app and the command line share
// one database, so an older program must not migrate it or write to it: that
// could damage what the newer one stored.
var ErrNewerSchema = errors.New("edb: the database was made by a newer Flare")

// checkNotNewer reads user_version and returns ErrNewerSchema when it is
// above schemaVersion. It writes nothing.
func checkNotNewer(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v > schemaVersion {
		return fmt.Errorf("%w (version %d, this Flare knows %d)", ErrNewerSchema, v, schemaVersion)
	}
	return nil
}

// Open opens or creates the database at path (WAL mode, busy timeout 5000 ms).
//
// A database of a newer Flare is refused with ErrNewerSchema before the
// connection that sets the journal mode is opened, so the file is not
// changed at all.
func Open(path string) (*DB, error) {
	if _, err := os.Stat(path); err == nil {
		if err := checkFileNotNewer(path); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=journal_size_limit(67108864)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("edb: migrate: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("edb: init schema: %w", err)
	}
	for _, col := range []string{"filters", "worktrees"} {
		if err := addThingsColumn(db, col); err != nil {
			db.Close()
			return nil, fmt.Errorf("edb: add things.%s: %w", col, err)
		}
	}
	vacuumErr := settleAutoVacuum(db, filepath.Dir(path))
	rd, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db, rd: rd, vacuumErr: vacuumErr}, nil
}

// VacuumErr returns the error of the VACUUM that the upgrade to schema 2
// needs, or nil. The database works without it and the next Open tries again;
// only the file stays large until then.
func (d *DB) VacuumErr() error { return d.vacuumErr }

// ErrNoDatabase means OpenReadOnly found no database file: no engine
// command has run with this data folder yet.
var ErrNoDatabase = errors.New("edb: no engine database")

// OpenReadOnly opens an existing database for reading only. It runs no
// migration and no schema statement and creates no database file, and every
// write fails. It uses query_only and not mode=ro, so SQLite may still make
// the -wal and -shm files of the database while it reads; it deletes them at
// close, and a process killed with SIGKILL leaves them behind, which does no
// harm. The MCP server opens the database this way (engine design 12.5):
// the agent may read, and nothing it asks for may change the store except
// through the engine's locked write paths. A missing file is ErrNoDatabase.
func OpenReadOnly(path string) (*DB, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoDatabase
	} else if err != nil {
		return nil, err
	}
	rd, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	if err := checkNotNewer(rd); err != nil {
		rd.Close()
		return nil, err
	}
	return &DB{db: rd, rd: rd}, nil
}

// checkFileNotNewer opens the file for reading only, checks its version and
// closes it again.
func checkFileNotNewer(path string) error {
	rd, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return err
	}
	defer rd.Close()
	return checkNotNewer(rd)
}

// schemaVersion is the version of schema.sql that migrate brings a database
// to. It is stored in PRAGMA user_version. Version 2 stores records as
// compressed blobs and keeps when a shard was last needed. Version 3 adds
// marks.gone_since and notified.gone_since. Version 4 adds notified.channel. Version 5 adds the three tables of the
// things (things, things_done, things_tomorrow). Version 6 drops the legacy
// signals table: the engine reads the kev, epss and severity parts of
// signal_parts (spec 5.7). The app_guides table of the apps shard, the
// thing_marks table, the docker_files table of the stored use of files
// (R557) and the image_flaws_shown table of the first sight of each image
// flaw (R688) came after version 6 without a new version (R509): CREATE TABLE IF
// NOT EXISTS makes them, and an older engine ignores them and keeps reading
// the database, which a new version would stop with ErrNewerSchema.
const schemaVersion = 6

// migrate changes the tables of an older database that CREATE TABLE IF NOT
// EXISTS cannot change, before the schema runs.
//
// Before version 2 (and in version 0, whose inputs table was keyed by path
// alone), the tables below were made with other columns. They hold only data
// that a sync or a scan makes again, so one transaction drops them, and the
// schema makes them again. The next sync downloads the shards again. The
// marks, notified rows, settings, findings and the rest of the feed state are
// not touched: they cannot be made again. Version 3 adds one column to marks
// and one to notified, and version 4 adds one to notified and may store the
// first scan date; neither drops anything. Version 5 only adds tables, which the schema makes,
// so its step has no statement. Version 6 drops the signals table and the
// state row of the signals shard, and nothing else: the stored key hash and
// seq stay, so the next sync sees the same feed and downloads the three new
// signal shards without a reset. A database of version 1 or 0 goes
// through the steps in one transaction, in order. A failure before the
// commit leaves the database as it was.
func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v >= schemaVersion {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if v < 2 {
		for _, t := range []string{"records", "affected", "shard_state", "inputs", "matches", "gocalls"} {
			if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + t); err != nil {
				return err
			}
		}
	}
	// A new database has no such table yet; the schema makes it with the
	// column, and an ALTER would fail on it.
	for _, table := range []string{"marks", "notified"} {
		var has, hasGone int
		if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info(?)`, table).Scan(&has); err != nil {
			return err
		}
		if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = 'gone_since'`, table).Scan(&hasGone); err != nil {
			return err
		}
		if has > 0 && hasGone == 0 {
			if _, err := tx.Exec(`ALTER TABLE ` + table + ` ADD COLUMN gone_since TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	// Version 4: a row written before the channel existed was an alert, which
	// the column default says. The same guard as above applies.
	var hasNotified, hasChannel int
	if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info('notified')`).Scan(&hasNotified); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info('notified') WHERE name = 'channel'`).Scan(&hasChannel); err != nil {
		return err
	}
	if hasNotified > 0 && hasChannel == 0 {
		if _, err := tx.Exec(`ALTER TABLE notified ADD COLUMN channel TEXT NOT NULL DEFAULT 'alert'`); err != nil {
			return err
		}
	}
	// Version 4 (rulings R70 and R74): a database with a saved output and a
	// notified row belongs to an engine that has scanned and told its person
	// under the old rule, so its first scan is over and the next scan may
	// alert. The upgrade stores the first scan date for it. A saved output
	// alone is no proof, because dry scans save one too: a person who never
	// got a notification has not had the first summary, so that database
	// keeps its first scan, as does one with none of the tables yet.
	if v < 4 {
		var tables int
		if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('last_output', 'settings', 'notified')`).Scan(&tables); err != nil {
			return err
		}
		if tables == 3 {
			if _, err := tx.Exec(`INSERT INTO settings (key, value) SELECT ?, ?
				WHERE EXISTS (SELECT 1 FROM last_output) AND EXISTS (SELECT 1 FROM notified)
				ON CONFLICT(key) DO NOTHING`, alertFirstScan, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
				return err
			}
		}
	}
	// Version 6: the rows of the legacy table cannot be joined with the new
	// parts, and a state row without its table would make a sync believe that
	// the shard is applied. A database from before shard_state existed has no
	// row to delete, and a DELETE on a missing table would fail.
	if _, err := tx.Exec(`DROP TABLE IF EXISTS signals`); err != nil {
		return err
	}
	var hasState int
	if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'shard_state'`).Scan(&hasState); err != nil {
		return err
	}
	if hasState > 0 {
		if _, err := tx.Exec(`DELETE FROM shard_state WHERE shard = 'signals'`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// addThingsColumn adds the text column col (filters, ruling R521, or
// worktrees, ruling R661) to a things table made before it. It is no step
// of migrate and no new schema version, as with app_guides (R509): an older engine keeps reading the database, its SELECT
// and INSERT name their columns, and a row that it inserts gets the empty
// stamp, which is the safe side. A table made by schema.sql has the column.
func addThingsColumn(db *sql.DB, col string) error {
	var has int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('things') WHERE name = ?`, col).Scan(&has); err != nil {
		return err
	}
	if has > 0 {
		return nil
	}
	_, err := db.Exec(`ALTER TABLE things ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`)
	return err
}

// vacuumMargin is the free disk space that a full VACUUM needs beyond twice
// the size of the database, as in internal/store: a VACUUM in WAL mode writes
// a temp copy and then a WAL of the same size. The check assumes that the
// temp folder of SQLite is on the volume of the database, which is true on a
// default macOS install.
const vacuumMargin = 64 << 20

// freeDiskBytes returns the free disk space that a normal user can use in
// dir. Tests replace it.
var freeDiskBytes = func(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// settleAutoVacuum puts a database that is not yet in incremental auto_vacuum
// mode into it, with one VACUUM. SQLite takes that mode only before the first
// table or with a VACUUM. Setting it before the first table has no effect
// here, because the WAL pragma of the DSN already wrote the file header, so a
// new database is converted by a VACUUM of an empty file, which costs
// nothing. VACUUM cannot run inside a transaction and needs free disk space,
// so this runs after the upgrade commit and its failure is not fatal: the
// database is valid at schema 2 either way. The check is one pragma read, so
// every later Open of a database that is still not converted tries again.
// When the folder of the database has less free disk than twice its size
// plus vacuumMargin, the VACUUM is skipped with no error: on a nearly full
// disk it would only fail, or take the last free space of the Mac, and a
// later Open tries again.
func settleAutoVacuum(db *sql.DB, dir string) error {
	var mode int
	if err := db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		return err
	}
	if mode == 2 {
		return nil
	}
	var pages, pageSize int64
	if err := db.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
		return err
	}
	if err := db.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
		return err
	}
	free, err := freeDiskBytes(dir)
	if err != nil {
		return err
	}
	if free < 2*uint64(pages*pageSize)+vacuumMargin {
		return nil
	}
	if _, err := db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
		return err
	}
	_, err = db.Exec(`VACUUM`)
	return err
}

// Close closes the database.
func (d *DB) Close() error {
	err := d.rd.Close()
	// A read-only database has one handle for both roles.
	if d.db == d.rd {
		return err
	}
	if err2 := d.db.Close(); err == nil {
		err = err2
	}
	return err
}

// FeedState returns the hash of the feed public key and the feed sequence the
// database was last synced to. A fresh database returns "" and 0.
func (d *DB) FeedState() (pubKeyHash string, seq int64, err error) {
	rows, err := d.rd.Query(`SELECT key, value FROM feed_meta`)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return "", 0, err
		}
		switch k {
		case metaPubKeyHash:
			pubKeyHash = v
		case metaSeq:
			if seq, err = strconv.ParseInt(v, 10, 64); err != nil {
				return "", 0, fmt.Errorf("edb: bad stored seq %q: %w", v, err)
			}
		}
	}
	return pubKeyHash, seq, rows.Err()
}

// SetFeed records the feed public key hash and the feed sequence.
func (d *DB) SetFeed(pubKeyHash string, seq int64) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{metaPubKeyHash: pubKeyHash, metaSeq: strconv.FormatInt(seq, 10)} {
		if _, err := tx.Exec(`INSERT INTO feed_meta (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetFeedGenerated records when the pipeline published the synced manifest.
// The agent reads the age of the feed from it (engine design 12.4): a seq
// alone does not say whether the data is days old.
func (d *DB) SetFeedGenerated(t time.Time) error {
	_, err := d.db.Exec(`INSERT INTO feed_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, metaGenerated, t.UTC().Format(time.RFC3339Nano))
	return err
}

// FeedGenerated returns the publish time of the synced manifest. The bool is
// false when no sync recorded one.
func (d *DB) FeedGenerated() (time.Time, bool, error) {
	var v string
	err := d.rd.QueryRow(`SELECT value FROM feed_meta WHERE key = ?`, metaGenerated).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("edb: bad stored feed time %q: %w", v, err)
	}
	return t, true, nil
}

// ResetFeed deletes all feed data, the shard sequences and the stored feed
// state, so the next sync starts from nothing. It is for a feed whose key
// changed: old data from another feed must not mix with the new one. The
// stored matches go too, because they were made from the old records and no
// change list names the records that a reset drops.
//
// The filter stamp of every stored thing is emptied in the same
// transaction: the feed after a reset may be another feed with other
// filters, so a thing that leaves before a scan checks it with the new feed
// gets no done row (ruling R521).
func (d *DB) ResetFeed() error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE things SET filters = ''`); err != nil {
		return err
	}
	for _, t := range []string{"feed_meta", "shard_state", "records", "affected", "signal_parts", "eol", "products", "app_guides", "matches"} {
		if _, err := tx.Exec(`DELETE FROM ` + t); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MarkShardsNeeded records that a scan needed the shards at time at. A shard
// with no stored sequence has no row and is skipped: there is nothing to
// keep, and the next sync that applies it is followed by a new mark.
func (d *DB) MarkShardsNeeded(shards []string, at time.Time) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range shards {
		if _, err := tx.Exec(`UPDATE shard_state SET last_needed = ? WHERE shard = ?`,
			at.UTC().Format(time.RFC3339), s); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// prunable says whether PruneShards may drop a shard: only the package and
// distro shards, the distro signal shards included. The kev, epss and
// severity shards, mapping, eol and the flare-* shards serve every finding,
// so they are never dropped. The apps shard is needed by every scan (R508),
// so it is never dropped either. A distro signal shard serves only the
// images of its distro (R525), so it goes as a distro record shard does.
func prunable(shard string) bool {
	switch shard {
	case feed.ShardKEV, feed.ShardEPSS, feed.ShardSeverity, feed.ShardMapping, feed.ShardEOL, feed.ShardApps:
		return false
	}
	return !strings.HasPrefix(shard, "flare-")
}

// PruneShards drops the records, the affected index, the stored matches of
// its packages and the shard state of each package or distro shard that is
// not in needed and was last needed more than unusedFor before now. A distro
// shard (one whose records list an OS release such as Debian:12) is a
// candidate only when withDistro is true: the caller knows whether it saw
// every image, and without that the need of a distro shard is unknown. A
// distro signal shard (epss-debian and the others) has no records, so its
// name says that it is one (R525). It
// returns the shards it dropped, sorted. A shard whose last_needed is NULL is kept:
// nothing says how long it was unused, and the next sync that needs it marks
// it. Findings are not touched; the next scan removes those whose records
// are gone by the normal rules. Dropping the shard state makes a later sync
// download the shard again. Call IncrementalVacuum afterwards to shrink the
// file.
func (d *DB) PruneShards(needed []string, now time.Time, unusedFor time.Duration, withDistro bool) ([]string, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT shard, last_needed FROM shard_state WHERE last_needed IS NOT NULL ORDER BY shard`)
	if err != nil {
		return nil, err
	}
	var gone []string
	for rows.Next() {
		var shard, last string
		if err := rows.Scan(&shard, &last); err != nil {
			rows.Close()
			return nil, err
		}
		t, err := time.Parse(time.RFC3339, last)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("edb: bad stored last_needed %q of shard %s: %w", last, shard, err)
		}
		if prunable(shard) && !slices.Contains(needed, shard) && now.Sub(t) > unusedFor {
			gone = append(gone, shard)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if !withDistro {
		kept := gone[:0]
		for _, shard := range gone {
			// A distro signal shard stays. It is the only kind of shard
			// with a base that prunable lets through.
			if feed.SignalBase(shard) != "" {
				continue
			}
			var distro int
			err := tx.QueryRow(`SELECT count(*) FROM affected WHERE shard = ? AND ecosystem LIKE '%:%'`, shard).Scan(&distro)
			if err != nil {
				return nil, err
			}
			if distro == 0 {
				kept = append(kept, shard)
			}
		}
		gone = kept
	}
	for _, shard := range gone {
		ch := Changes{Packages: map[PkgKey]bool{}, CVEs: map[string]bool{}}
		if err := clearShard(tx, shard, &ch); err != nil {
			return nil, err
		}
		if err := dropMatches(tx, ch); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM shard_state WHERE shard = ?`, shard); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return gone, nil
}

// IncrementalVacuum gives the free pages of the file back to the disk. It
// does nothing when the database is not in incremental auto_vacuum mode.
func (d *DB) IncrementalVacuum() error {
	_, err := d.db.Exec(`PRAGMA incremental_vacuum`)
	return err
}

// ShardSeq returns the sequence the shard was last synced to. The bool is
// false when the shard was never applied.
func (d *DB) ShardSeq(shard string) (int64, bool, error) {
	var seq int64
	err := d.rd.QueryRow(`SELECT seq FROM shard_state WHERE shard = ?`, shard).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return seq, true, nil
}

// ApplyShard applies the entries of one shard file in one transaction and
// sets the shard sequence to toSeq. A snapshot first deletes the shard's rows.
// A put inserts or replaces, a del removes. If entries or any write fails,
// nothing changes.
//
// The shard name tells the kind of its entries: kev, epss, severity, the
// four distro signal shards (epss-debian and the others), eol, mapping and
// apps are fixed names; any other shard holds vulnerability records.
// Entries are handled as they arrive, so a shard never has to fit in memory.
func (d *DB) ApplyShard(shard string, snapshot bool, toSeq int64, entries func(fn func(feed.Entry) error) error) (Changes, error) {
	ch := Changes{Packages: map[PkgKey]bool{}, CVEs: map[string]bool{}}
	tx, err := d.db.Begin()
	if err != nil {
		return ch, err
	}
	defer tx.Rollback()

	if snapshot {
		ch.All = true
		if err := clearShard(tx, shard, &ch); err != nil {
			return Changes{}, err
		}
	}
	err = entries(func(e feed.Entry) error { return applyEntry(tx, shard, e, &ch) })
	if err != nil {
		return Changes{}, err
	}
	if err := dropMatches(tx, ch); err != nil {
		return Changes{}, err
	}
	if _, err := tx.Exec(`INSERT INTO shard_state (shard, seq) VALUES (?, ?)
		ON CONFLICT(shard) DO UPDATE SET seq = excluded.seq`, shard, toSeq); err != nil {
		return Changes{}, err
	}
	if err := tx.Commit(); err != nil {
		return Changes{}, err
	}
	return ch, nil
}

// clearShard deletes every row of a shard. It first reports the packages and
// CVEs it removes, because a snapshot may drop a package that no entry names.
func clearShard(tx *sql.Tx, shard string, ch *Changes) error {
	// A signal shard has a base: kev, epss, severity and the distro signal
	// shards (R524).
	if feed.SignalBase(shard) != "" {
		// Only the rows of this shard go: the other signal shards keep their
		// parts of the same CVEs (spec 5.7), so a snapshot of epss-debian
		// leaves the epss row of a CVE that both name.
		rows, err := tx.Query(`SELECT cve FROM signal_parts WHERE shard = ?`, shard)
		if err != nil {
			return err
		}
		for rows.Next() {
			var cve string
			if err := rows.Scan(&cve); err != nil {
				rows.Close()
				return err
			}
			ch.CVEs[cve] = true
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM signal_parts WHERE shard = ?`, shard)
		return err
	}
	switch shard {
	case feed.ShardEOL:
		_, err := tx.Exec(`DELETE FROM eol`)
		return err
	case feed.ShardMapping:
		_, err := tx.Exec(`DELETE FROM products`)
		return err
	case feed.ShardApps:
		_, err := tx.Exec(`DELETE FROM app_guides`)
		return err
	}
	rows, err := tx.Query(`SELECT DISTINCT ecosystem, name_norm FROM affected WHERE shard = ?`, shard)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k PkgKey
		if err := rows.Scan(&k.Ecosystem, &k.Name); err != nil {
			rows.Close()
			return err
		}
		ch.Packages[k] = true
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM affected WHERE shard = ?`, shard); err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM records WHERE shard = ?`, shard)
	return err
}

// closeRows closes rows and returns the first iteration or close error. The
// rows must be closed before the next statement on the same transaction.
func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if err2 := rows.Close(); err == nil {
		err = err2
	}
	return err
}

func applyEntry(tx *sql.Tx, shard string, e feed.Entry, ch *Changes) error {
	if e.Op != feed.OpPut && e.Op != feed.OpDel {
		return fmt.Errorf("edb: entry %q has unknown op %q", e.ID, e.Op)
	}
	put := e.Op == feed.OpPut
	// The rows are keyed by CVE and shard, so a CVE that moves from epss to
	// epss-debian (a del in one, a put in the other) keeps its score in
	// either apply order (R524).
	if feed.SignalBase(shard) != "" {
		ch.CVEs[e.ID] = true
		return applySignalPart(tx, shard, put, e)
	}
	switch shard {
	case feed.ShardEOL:
		if put && e.EOL == nil {
			return fmt.Errorf("edb: put %q in shard %s has no eol", e.ID, shard)
		}
		if !put {
			_, err := tx.Exec(`DELETE FROM eol WHERE id = ?`, e.ID)
			return err
		}
		body, err := json.Marshal(e.EOL)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT OR REPLACE INTO eol (id, product, json) VALUES (?, ?, ?)`, e.ID, e.EOL.Product, string(body))
		return err
	case feed.ShardMapping:
		return applyJSON(tx, put, e.ID, e.Product, `DELETE FROM products WHERE id = ?`,
			`INSERT OR REPLACE INTO products (id, json) VALUES (?, ?)`)
	case feed.ShardApps:
		return applyJSON(tx, put, e.ID, e.App, `DELETE FROM app_guides WHERE id = ?`,
			`INSERT OR REPLACE INTO app_guides (id, json) VALUES (?, ?)`)
	}
	return applyRecord(tx, shard, put, e, ch)
}

// applySignalPart stores only the fields that belong in the shard, so a
// pipeline that puts another shard's field into this one cannot change the
// joined signal (spec 5.7, R382).
func applySignalPart(tx *sql.Tx, shard string, put bool, e feed.Entry) error {
	if !put {
		_, err := tx.Exec(`DELETE FROM signal_parts WHERE cve = ? AND shard = ?`, e.ID, shard)
		return err
	}
	if e.Signal == nil {
		return fmt.Errorf("edb: put %q in shard %s has no signal", e.ID, shard)
	}
	// A put with no data for this shard stores no row and removes an old one:
	// an empty part would join to a blank severity level instead of unknown
	// (R382), and a part that lost its data must not leave the old part.
	part, ok := feed.SignalPart(shard, *e.Signal)
	if !ok {
		_, err := tx.Exec(`DELETE FROM signal_parts WHERE cve = ? AND shard = ?`, e.ID, shard)
		return err
	}
	part.CVE = e.ID
	body, err := json.Marshal(part)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT OR REPLACE INTO signal_parts (cve, shard, json) VALUES (?, ?, ?)`, e.ID, shard, string(body))
	return err
}

// applyJSON deletes the row of id, or stores v as JSON under id. A put with a
// nil v is an error: the feed promises that a put carries its payload.
func applyJSON[T any](tx *sql.Tx, put bool, id string, v *T, del, ins string) error {
	if !put {
		_, err := tx.Exec(del, id)
		return err
	}
	if v == nil {
		return fmt.Errorf("edb: put %q has no payload", id)
	}
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ins, id, string(body))
	return err
}

// applyRecord handles one vulnerability record. The old record is read first:
// a del carries only an ID, and a replaced record may have dropped a package,
// so the old affected packages are reported as changed too.
func applyRecord(tx *sql.Tx, shard string, put bool, e feed.Entry, ch *Changes) error {
	if put && e.Vuln == nil {
		return fmt.Errorf("edb: put %q in shard %s has no vuln", e.ID, shard)
	}
	var old []byte
	err := tx.QueryRow(`SELECT data FROM records WHERE shard = ? AND id = ?`, shard, e.ID).Scan(&old)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		rec, err := decodeRecord(old)
		if err != nil {
			return fmt.Errorf("edb: stored record %q is damaged: %w", e.ID, err)
		}
		for _, a := range rec.Affected {
			ch.Packages[PkgKey{a.Ecosystem, NormalizeName(a.Ecosystem, a.Package)}] = true
		}
		if _, err := tx.Exec(`DELETE FROM affected WHERE shard = ? AND record_id = ?`, shard, e.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM records WHERE shard = ? AND id = ?`, shard, e.ID); err != nil {
			return err
		}
	}
	if !put {
		return nil
	}
	body, err := json.Marshal(e.Vuln)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO records (id, shard, data) VALUES (?, ?, ?)`, e.ID, shard, feed.CompressBlob(body)); err != nil {
		return err
	}
	for _, a := range e.Vuln.Affected {
		k := PkgKey{a.Ecosystem, NormalizeName(a.Ecosystem, a.Package)}
		ch.Packages[k] = true
		// A record may list one package twice; the key is the same.
		if _, err := tx.Exec(`INSERT OR IGNORE INTO affected (ecosystem, name_norm, shard, record_id) VALUES (?, ?, ?, ?)`,
			k.Ecosystem, k.Name, shard, e.ID); err != nil {
			return err
		}
	}
	return nil
}

// decodeRecord reads a record from its stored compressed blob. The database
// keeps a record in the form that the feed shipped, so a compact malicious
// record stays small here too, and this is the one place that writes back
// its derived fields (feed.ExpandRecord, R529): every reader of the
// database, and the match cache that stores what they read, sees the full
// record.
func decodeRecord(blob []byte) (feed.Record, error) {
	var rec feed.Record
	body, err := feed.DecompressBlob(blob)
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(body, &rec); err != nil {
		return rec, err
	}
	return feed.ExpandRecord(rec), nil
}

// RecordsFor returns the records that list the package, found through the
// index on ecosystem and normalized name. A record that two shards both hold
// is returned once.
func (d *DB) RecordsFor(ecosystem, name string) ([]feed.Record, error) {
	rows, err := d.rd.Query(`SELECT r.data FROM affected a
		JOIN records r ON r.shard = a.shard AND r.id = a.record_id
		WHERE a.ecosystem = ? AND a.name_norm = ?
		ORDER BY r.id, r.shard`, ecosystem, NormalizeName(ecosystem, name))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []feed.Record
	seen := map[string]bool{}
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		rec, err := decodeRecord(body)
		if err != nil {
			return nil, err
		}
		if !seen[rec.ID] {
			seen[rec.ID] = true
			out = append(out, rec)
		}
	}
	return out, rows.Err()
}

// Signals returns the stored signals for the given CVEs, each joined from its
// signal parts. A CVE with parts and no severity part has the level unknown.
// A CVE with no part is missing from the map.
func (d *DB) Signals(cves []string) (map[string]feed.Signal, error) {
	out := map[string]feed.Signal{}
	for _, cve := range cves {
		s, ok, err := d.joinedSignal(cve)
		if err != nil {
			return nil, err
		}
		if ok {
			out[cve] = s
		}
	}
	return out, nil
}

// joinedPartsQuery reads the parts of one CVE with the distro signal shards
// first and the general shards last, so that MergeSignalPart lets a general
// part win when both hold a field of one CVE. A distro shard stops syncing
// when the Mac has no image of that distro any more, and its rows stay until
// a prune that saw every image (R525), while every sync keeps the general
// shards current. A frozen distro part must not override a current part: it
// could lower a severity or an EPSS score (doubt-means-not-sure). Among the
// distro parts the one whose shard was applied at the lowest seq comes first,
// so the freshest distro part wins; the shard name only breaks a tie. The
// list comes from feed.DistroSignalShards, so a new distro shard is ordered
// with no change here.
var joinedPartsQuery = `SELECT p.shard, p.json FROM signal_parts p
	LEFT JOIN shard_state s ON s.shard = p.shard WHERE p.cve = ?
	ORDER BY CASE WHEN p.shard IN (?` + strings.Repeat(", ?", len(feed.DistroSignalShards)-1) + `) THEN 0 ELSE 1 END,
	COALESCE(s.seq, 0), p.shard`

// joinedSignal joins the stored parts of one CVE. The bool is false when the
// CVE has no part.
func (d *DB) joinedSignal(cve string) (feed.Signal, bool, error) {
	args := []any{cve}
	for _, s := range feed.DistroSignalShards {
		args = append(args, s)
	}
	rows, err := d.rd.Query(joinedPartsQuery, args...)
	if err != nil {
		return feed.Signal{}, false, err
	}
	s := feed.Signal{CVE: cve, Severity: feed.Severity{Level: feed.SeverityUnknown}}
	found := false
	for rows.Next() {
		var shard, body string
		if err := rows.Scan(&shard, &body); err != nil {
			rows.Close()
			return feed.Signal{}, false, err
		}
		var part feed.Signal
		if err := json.Unmarshal([]byte(body), &part); err != nil {
			rows.Close()
			return feed.Signal{}, false, err
		}
		feed.MergeSignalPart(&s, shard, part)
		found = true
	}
	if err := closeRows(rows); err != nil {
		return feed.Signal{}, false, err
	}
	return s, found, nil
}

// Products returns the product mapping, ordered by ID.
func (d *DB) Products() ([]feed.Product, error) {
	return queryJSON[feed.Product](d.rd, `SELECT json FROM products ORDER BY id`)
}

// AppGuides returns the app update guidance of the apps shard, ordered by
// entry ID. A database with no apps shard (an older feed, or a sync that
// failed) gives nil and no error: finding.NewAppGuides then takes the two
// defaults from finding.BuiltInAppDefaults, so every app update still has
// steps. A row that cannot be decoded is an error; the engine then uses the
// same defaults and names the error in the scan's errors.
func (d *DB) AppGuides() ([]feed.AppGuide, error) {
	return queryJSON[feed.AppGuide](d.rd, `SELECT json FROM app_guides ORDER BY id`)
}

// EOL returns the end-of-life cycles of one product, ordered by cycle entry ID.
func (d *DB) EOL(product string) ([]feed.EOLCycle, error) {
	return queryJSON[feed.EOLCycle](d.rd, `SELECT json FROM eol WHERE product = ? ORDER BY id`, product)
}

// Ecosystems returns the ecosystems that at least one stored record lists
// (for example npm, Debian:12 or Flare:macapp). A consumer uses it to know
// which ecosystems the feed covers.
func (d *DB) Ecosystems() (map[string]bool, error) {
	rows, err := d.rd.Query(`SELECT DISTINCT ecosystem FROM affected`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var eco string
		if err := rows.Scan(&eco); err != nil {
			return nil, err
		}
		out[eco] = true
	}
	return out, rows.Err()
}

// PackageNames returns the normalized names of the packages that at least one
// stored record lists in the ecosystem. The engine uses it to know which
// Homebrew formulas the Homebrew advisories already cover.
func (d *DB) PackageNames(ecosystem string) (map[string]bool, error) {
	rows, err := d.rd.Query(`SELECT DISTINCT name_norm FROM affected WHERE ecosystem = ?`, ecosystem)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

func queryJSON[T any](db *sql.DB, query string, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var v T
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
