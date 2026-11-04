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
	"strconv"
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
// snapshot covers. CVEs holds the CVE of each signals entry.
type Changes struct {
	Packages map[PkgKey]bool
	CVEs     map[string]bool
	All      bool
}

// Open opens or creates the database at path (WAL mode, busy timeout 5000 ms).
func Open(path string) (*DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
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
	rd, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db, rd: rd}, nil
}

// ErrNoDatabase means OpenReadOnly found no database file: no engine
// command has run with this data folder yet.
var ErrNoDatabase = errors.New("edb: no engine database")

// OpenReadOnly opens an existing database for reading only. It runs no
// migration and no schema statement and creates no file, and every write
// fails. The MCP server opens the database this way (engine design 12.5):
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
	return &DB{db: rd, rd: rd}, nil
}

// schemaVersion is the version of schema.sql that migrate brings a database
// to. It is stored in PRAGMA user_version.
const schemaVersion = 1

// migrate changes the tables of an older database that CREATE TABLE IF NOT
// EXISTS cannot change, before the schema runs. Version 0 had an inputs
// table keyed by path alone, which nothing ever wrote; two scanners can read
// the same path as two kinds of input, so the table is dropped and the
// schema makes it again keyed by kind and path.
func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v >= schemaVersion {
		return nil
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS inputs`); err != nil {
		return err
	}
	_, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion))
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
func (d *DB) ResetFeed() error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range []string{"feed_meta", "shard_state", "records", "affected", "signals", "eol", "products", "matches"} {
		if _, err := tx.Exec(`DELETE FROM ` + t); err != nil {
			return err
		}
	}
	return tx.Commit()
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
// The shard name tells the kind of its entries: signals, eol and mapping are
// fixed names; any other shard holds vulnerability records. Entries are
// handled as they arrive, so a shard never has to fit in memory.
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
	switch shard {
	case feed.ShardSignals:
		rows, err := tx.Query(`SELECT cve FROM signals`)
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
		_, err = tx.Exec(`DELETE FROM signals`)
		return err
	case feed.ShardEOL:
		_, err := tx.Exec(`DELETE FROM eol`)
		return err
	case feed.ShardMapping:
		_, err := tx.Exec(`DELETE FROM products`)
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
	switch shard {
	case feed.ShardSignals:
		ch.CVEs[e.ID] = true
		return applyJSON(tx, put, e.ID, e.Signal, `DELETE FROM signals WHERE cve = ?`,
			`INSERT OR REPLACE INTO signals (cve, json) VALUES (?, ?)`)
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
	}
	return applyRecord(tx, shard, put, e, ch)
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
	var old string
	err := tx.QueryRow(`SELECT json FROM records WHERE shard = ? AND id = ?`, shard, e.ID).Scan(&old)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		var rec feed.Record
		if err := json.Unmarshal([]byte(old), &rec); err != nil {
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
	if _, err := tx.Exec(`INSERT INTO records (id, shard, json) VALUES (?, ?, ?)`, e.ID, shard, string(body)); err != nil {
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

// RecordsFor returns the records that list the package, found through the
// index on ecosystem and normalized name. A record that two shards both hold
// is returned once.
func (d *DB) RecordsFor(ecosystem, name string) ([]feed.Record, error) {
	rows, err := d.rd.Query(`SELECT r.json FROM affected a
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
		var body string
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var rec feed.Record
		if err := json.Unmarshal([]byte(body), &rec); err != nil {
			return nil, err
		}
		if !seen[rec.ID] {
			seen[rec.ID] = true
			out = append(out, rec)
		}
	}
	return out, rows.Err()
}

// Signals returns the stored signals for the given CVEs. A CVE with no signal
// is missing from the map.
func (d *DB) Signals(cves []string) (map[string]feed.Signal, error) {
	out := map[string]feed.Signal{}
	for _, cve := range cves {
		var body string
		err := d.rd.QueryRow(`SELECT json FROM signals WHERE cve = ?`, cve).Scan(&body)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var s feed.Signal
		if err := json.Unmarshal([]byte(body), &s); err != nil {
			return nil, err
		}
		out[cve] = s
	}
	return out, nil
}

// Products returns the product mapping, ordered by ID.
func (d *DB) Products() ([]feed.Product, error) {
	return queryJSON[feed.Product](d.rd, `SELECT json FROM products ORDER BY id`)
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
