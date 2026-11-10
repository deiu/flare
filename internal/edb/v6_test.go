package edb

import (
	"database/sql"
	_ "embed"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

// schemaV5 is schema.sql as it was at schema version 5, with the old signals
// table and before the signal_parts table. The upgrade test builds the
// owner's database from it.
//
//go:embed testdata/schema_v5.sql
var schemaV5 string

// makeV5Database makes a schema 5 database with a row in every table that
// the upgrade must keep, and with the legacy signals rows that it must drop.
// It returns the path.
func makeV5Database(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		schemaV5,
		`INSERT INTO feed_meta VALUES ('pubkey_hash','abc'), ('seq','41'), ('generated','2026-11-04T10:00:00Z')`,
		`INSERT INTO shard_state (shard, seq) VALUES ('npm', 41), ('signals', 41), ('eol', 41)`,
		`INSERT INTO signals VALUES ('CVE-1','{"cve":"CVE-1","kev":{"date_added":"2025-01-01"}}')`,
		`INSERT INTO eol VALUES ('node-18','node','{"product":"node"}')`,
		`INSERT INTO inputs VALUES ('app','/Applications/A.app','fp','{}')`,
		`INSERT INTO findings VALUES ('k1','mac','/p','2026-10-01','{"id":"x"}')`,
		`INSERT INTO marks (scope, value, who, verdict, reason, date, tier, facts) VALUES
			('vuln','CVE-1','owner','accepted','my reason','2026-10-02','list','{"f":1}'),
			('vuln','CVE-2','owner','false_alarm','r2','2026-10-03','top','{}')`,
		`INSERT INTO notified (key, vuln, tier, facts, date, channel) VALUES ('k1','CVE-1','notify','{}','2026-10-04','summary')`,
		`INSERT INTO settings VALUES ('agent_access','on'), ('folders','/code'), ('first_scan','2026-10-01T00:00:00Z')`,
		`INSERT INTO last_output VALUES (1,'2026-11-04T10:00:00Z','{"findings":[]}')`,
		`INSERT INTO things VALUES ('t1','mac','{}','{"id":"t1"}','2026-11-04T10:00:00Z')`,
		`PRAGMA user_version = 5`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	return path
}

func TestTheV6UpgradeKeepsMarksAndDropsTheOldSignals(t *testing.T) {
	path := makeV5Database(t)
	kept := []string{"marks", "notified", "settings", "findings", "feed_meta", "last_output", "things", "inputs", "eol"}
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string][]string{}
	for _, tb := range kept {
		before[tb] = dumpTable(t, raw, tb)
		if len(before[tb]) == 0 {
			t.Fatalf("fixture has no row in %s", tb)
		}
	}
	raw.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	for _, tb := range kept {
		if got := dumpTable(t, d.rd, tb); !reflect.DeepEqual(got, before[tb]) {
			t.Errorf("%s changed:\n got %v\nwant %v", tb, got, before[tb])
		}
	}
	var n int
	if err := d.rd.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'signals'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("the signals table is still there (%d, %v)", n, err)
	}
	rows, err := d.rd.Query(`SELECT shard FROM shard_state ORDER BY shard`)
	if err != nil {
		t.Fatal(err)
	}
	var shards []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		shards = append(shards, s)
	}
	rows.Close()
	if !reflect.DeepEqual(shards, []string{"eol", "npm"}) {
		t.Errorf("shard_state rows = %v, want the signals row gone and the others kept", shards)
	}
	if got := pragmaInt(t, d, "user_version"); got != 6 {
		t.Errorf("user_version = %d, want 6", got)
	}
}

// TestAThingsTableWithoutTheFilterColumnReadsAnEmptyStamp is the owner's
// database at schema 6 from before ruling R521: Open adds the column with no
// new schema version, and a stored thing reads with the empty stamp, so its
// first leave after the update counts as a change of the filter set.
func TestAThingsTableWithoutTheFilterColumnReadsAnEmptyStamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE things (id TEXT PRIMARY KEY, place TEXT NOT NULL, paths TEXT NOT NULL, body TEXT NOT NULL, seen_at TEXT NOT NULL) WITHOUT ROWID`,
		`INSERT INTO things VALUES ('t1','mac','{}','{"id":"t1"}','2026-11-04T10:00:00Z')`,
		`PRAGMA user_version = 6`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	rows, bad, err := d.Things()
	if err != nil || len(bad) != 0 || rows["t1"].Filters != "" || rows["t1"].ID != "t1" {
		t.Fatalf("Things = %+v, %v, %v; want t1 with no stamp", rows, bad, err)
	}
	if got := pragmaInt(t, d, "user_version"); got != 6 {
		t.Errorf("user_version = %d, want 6: an older engine must still open the database", got)
	}
}

func TestTheV6UpgradeNeedsNoShardStateTable(t *testing.T) {
	// A database from before shard_state existed must still open: the step
	// that deletes the state row runs only when the table is there.
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`CREATE TABLE signals (cve TEXT PRIMARY KEY, json TEXT NOT NULL)`, `PRAGMA user_version = 5`} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	d.Close()
}

func TestANewDatabaseHasNoLegacySignalsTable(t *testing.T) {
	// The schema file must not bring the table back after the upgrade
	// dropped it, or the engine would have two homes for one signal.
	d := openTemp(t)
	if _, err := d.db.Exec(`INSERT INTO signals VALUES ('CVE-1','{}')`); err == nil {
		t.Error("the signals table exists in a new database")
	}
}

func TestPruneShardsNeverDropsTheThreeSignalShards(t *testing.T) {
	d := openTemp(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	for _, s := range feed.SignalShards {
		apply(t, d, s, true, 1)
	}
	mustMark(t, d, feed.SignalShards, now.AddDate(0, 0, -90))
	gone, err := d.PruneShards(nil, now, 30*24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(gone) != 0 {
		t.Errorf("pruned %v, want nothing", gone)
	}
}
