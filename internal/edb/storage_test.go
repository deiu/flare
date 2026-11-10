package edb

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

// schemaV1 is schema.sql as it was at schema version 1, before records were
// compressed. The upgrade test builds the owner's old database from it.
//
//go:embed testdata/schema_v1.sql
var schemaV1 string

// schemaV2 is schema.sql as it was at schema version 2, before marks had a
// gone_since column.
//
//go:embed testdata/schema_v2.sql
var schemaV2 string

func pragmaInt(t *testing.T, d *DB, name string) int {
	t.Helper()
	var v int
	if err := d.rd.QueryRow(`PRAGMA ` + name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRecordsAreStoredCompressed(t *testing.T) {
	d := openTemp(t)
	r := rec("A-1", "npm", "lodash", "0", "1")
	r.Summary = strings.Repeat("prototype pollution in merge ", 40)
	apply(t, d, "npm", true, 1, put(r))

	got, err := d.RecordsFor("npm", "lodash")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], r) {
		t.Fatalf("RecordsFor = %+v, want %+v", got, r)
	}
	var stored int
	if err := d.rd.QueryRow(`SELECT length(data) FROM records WHERE id = 'A-1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if plain := len(mustJSON(t, r)); stored >= plain {
		t.Errorf("stored blob is %d bytes, the JSON is %d", stored, plain)
	}
}

func TestANewDatabaseKeepsFreedPagesForIncrementalVacuum(t *testing.T) {
	d := openTemp(t)
	if got := pragmaInt(t, d, "user_version"); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}
	// 2 is INCREMENTAL. Open reaches it with a VACUUM of the empty file,
	// because the pragma before the first table has no effect in WAL mode.
	if got := pragmaInt(t, d, "auto_vacuum"); got != 2 {
		t.Errorf("auto_vacuum = %d, want 2", got)
	}
}

// dumpTable returns every row of a table as text, in key order.
func dumpTable(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	// marks and notified gained a column in schema 3; the upgrade tests
	// compare the columns that older schemas had.
	cols := "*"
	switch table {
	case "marks":
		cols = "scope, value, who, verdict, reason, date, tier, facts"
	case "notified":
		cols = "key, vuln, tier, facts, date"
	case "things":
		// things gained the filters column after schema 6 (ruling R521).
		cols = "id, place, paths, body, seen_at"
	}
	rows, err := db.Query(`SELECT ` + cols + ` FROM ` + table + ` ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprint(vals...))
	}
	return out
}

// keptTables are the tables that the upgrade must never change. They hold
// what cannot be made again: the owner's marks, the notified findings and
// the settings.
var keptTables = []string{"marks", "notified", "settings", "findings", "feed_meta", "last_output", "cache_meta", "eol", "products"}

// oldDatabase makes a schema 1 database with rows in every table.
func oldDatabase(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		schemaV1,
		`INSERT INTO feed_meta VALUES ('pubkey_hash','abc'), ('seq','41'), ('generated','2026-11-04T10:00:00Z')`,
		`INSERT INTO shard_state VALUES ('debian-12', 41), ('signals', 41)`,
		`INSERT INTO records VALUES ('D-1','debian-12','{"id":"D-1"}')`,
		`INSERT INTO affected VALUES ('Debian:12','openssl','debian-12','D-1')`,
		`INSERT INTO signals VALUES ('CVE-1','{"kev":true}')`,
		`INSERT INTO eol VALUES ('node-18','node','{"product":"node"}')`,
		`INSERT INTO products VALUES ('arc','{"id":"arc"}')`,
		`INSERT INTO inputs VALUES ('app','/Applications/A.app','fp','{}')`,
		`INSERT INTO matches VALUES ('c1','mac','/p','Debian:12','openssl','[]')`,
		`INSERT INTO gocalls VALUES ('/m/go.mod','fp','{}')`,
		`INSERT INTO cache_meta VALUES ('version','12')`,
		`INSERT INTO findings VALUES ('k1','mac','/p','2026-10-01','{"id":"x"}')`,
		`INSERT INTO marks VALUES ('vuln','CVE-1','owner','accepted','my reason','2026-10-02','list','{"f":1}'),
			('vuln','CVE-2','harness','false_alarm','r2','2026-10-03','top','{}')`,
		`INSERT INTO notified VALUES ('k1','CVE-1','notify','{}','2026-10-04')`,
		`INSERT INTO settings VALUES ('agent_access','on'), ('folders','/code')`,
		`INSERT INTO last_output VALUES (1,'2026-11-04T10:00:00Z','{"findings":[]}')`,
		`PRAGMA user_version = 1`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	return path
}

// withoutFirstScan drops the first_scan row from a dump of settings: the
// upgrade adds it to a database with a saved output and a notified row
// (rulings R70 and R74), and it is the only change it may make there.
func withoutFirstScan(tb string, rows []string) []string {
	if tb != "settings" {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r string) bool { return strings.HasPrefix(r, alertFirstScan) })
}

func TestUpgradeToCompressedRecordsKeepsMarksNotifiedAndSettings(t *testing.T) {
	path := oldDatabase(t)
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string][]string{}
	for _, tb := range keptTables {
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
	if d.VacuumErr() != nil {
		t.Fatalf("VacuumErr = %v", d.VacuumErr())
	}
	for _, tb := range keptTables {
		if got := withoutFirstScan(tb, dumpTable(t, d.rd, tb)); !reflect.DeepEqual(got, before[tb]) {
			t.Errorf("%s changed:\n got %v\nwant %v", tb, got, before[tb])
		}
	}
	for _, tb := range []string{"records", "affected", "shard_state", "inputs", "matches", "gocalls"} {
		if got := dumpTable(t, d.rd, tb); len(got) != 0 {
			t.Errorf("%s kept rows after the upgrade: %v", tb, got)
		}
	}
	if got := pragmaInt(t, d, "user_version"); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}
	if got := pragmaInt(t, d, "auto_vacuum"); got != 2 {
		t.Errorf("auto_vacuum = %d, want 2 (VACUUM must have run)", got)
	}

	// The new records table works, and a second Open leaves it alone.
	apply(t, d, "npm", true, 1, put(rec("A-1", "npm", "lodash", "0", "1")))
	d.Close()
	d2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	got, err := d2.RecordsFor("npm", "lodash")
	if err != nil || len(got) != 1 {
		t.Fatalf("a second Open lost the records: %v, %v", got, err)
	}
	for _, tb := range keptTables {
		if got := withoutFirstScan(tb, dumpTable(t, d2.rd, tb)); !reflect.DeepEqual(got, before[tb]) {
			t.Errorf("%s changed at the second Open", tb)
		}
	}
}

func TestUpgradeSkipsTheVacuumWhenTheDiskIsLowAndTriesAgainAtTheNextOpen(t *testing.T) {
	path := oldDatabase(t)
	old := freeDiskBytes
	t.Cleanup(func() { freeDiskBytes = old })
	freeDiskBytes = func(string) (uint64, error) { return 1 << 20, nil }

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if d.VacuumErr() != nil {
		t.Errorf("VacuumErr = %v, want none: a low disk is no error", d.VacuumErr())
	}
	if got := pragmaInt(t, d, "auto_vacuum"); got == 2 {
		t.Errorf("auto_vacuum = 2, want the VACUUM skipped on a disk with 1 MB free")
	}
	if got := pragmaInt(t, d, "user_version"); got != schemaVersion {
		t.Errorf("user_version = %d, want %d: the upgrade does not wait for the disk", got, schemaVersion)
	}
	d.Close()

	freeDiskBytes = func(string) (uint64, error) { return 1 << 40, nil }
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if got := pragmaInt(t, d, "auto_vacuum"); got != 2 {
		t.Errorf("auto_vacuum = %d at the next Open with free disk, want 2", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPruneShardsDropsOnlyShardsUnusedForTheGivenTime(t *testing.T) {
	d := openTemp(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	apply(t, d, "debian-12", true, 1, put(rec("D-1", "Debian:12", "openssl", "0", "1")))
	apply(t, d, "alpine-v3.20", true, 1, put(rec("A-1", "Alpine:v3.20", "musl", "0", "1")))
	mustMark(t, d, []string{"debian-12"}, now.Add(-31*24*time.Hour))
	mustMark(t, d, []string{"alpine-v3.20"}, now.Add(-2*24*time.Hour))

	gone, err := d.PruneShards(nil, now, 30*24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gone, []string{"debian-12"}) {
		t.Fatalf("pruned %v, want [debian-12]", gone)
	}
	if got, _ := d.RecordsFor("Debian:12", "openssl"); len(got) != 0 {
		t.Errorf("records of the pruned shard stay: %v", ids(got))
	}
	if _, ok, _ := d.ShardSeq("debian-12"); ok {
		t.Error("the pruned shard still has a sequence, so a sync would skip it")
	}
	if got, _ := d.RecordsFor("Alpine:v3.20", "musl"); len(got) != 1 {
		t.Errorf("a shard needed 2 days ago was pruned")
	}
}

func TestPruneShardsKeepsNeededShardsCoreShardsAndShardsNeverMarkedNeeded(t *testing.T) {
	d := openTemp(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	old := now.Add(-90 * 24 * time.Hour)
	apply(t, d, "debian-12", true, 1, put(rec("D-1", "Debian:12", "openssl", "0", "1")))
	apply(t, d, "npm", true, 1, put(rec("N-1", "npm", "lodash", "0", "1")))
	apply(t, d, "flare-macapp", true, 1, put(rec("F-1", "Flare:macapp", "chrome", "0", "1")))
	apply(t, d, "pypi", true, 1, put(rec("P-1", "PyPI", "django", "0", "1")))
	for _, s := range feed.SignalShards {
		apply(t, d, s, true, 1)
	}
	apply(t, d, feed.ShardEOL, true, 1)
	apply(t, d, feed.ShardMapping, true, 1)
	apply(t, d, feed.ShardApps, true, 1)
	// pypi was never marked: its last_needed is NULL.
	mustMark(t, d, slices.Concat([]string{"debian-12", "npm", "flare-macapp", feed.ShardEOL, feed.ShardMapping, feed.ShardApps}, feed.SignalShards), old)

	gone, err := d.PruneShards([]string{"debian-12"}, now, 30*24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gone, []string{"npm"}) {
		t.Errorf("pruned %v, want only [npm]", gone)
	}
	for _, s := range slices.Concat([]string{"debian-12", "pypi", "flare-macapp", feed.ShardEOL, feed.ShardMapping, feed.ShardApps}, feed.SignalShards) {
		if _, ok, _ := d.ShardSeq(s); !ok {
			t.Errorf("shard %s was pruned", s)
		}
	}
}

func TestPruneShardsDropsTheMatchesOfThePrunedShard(t *testing.T) {
	d := openTemp(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	apply(t, d, "debian-12", true, 1, put(rec("D-1", "Debian:12", "openssl", "0", "1")))
	apply(t, d, "npm", true, 1, put(rec("N-1", "npm", "lodash", "0", "1")))
	mustMark(t, d, []string{"debian-12", "npm"}, now.Add(-40*24*time.Hour))
	for _, s := range []string{
		`INSERT INTO matches VALUES ('c1','docker','img','Debian:12','openssl','[]')`,
		`INSERT INTO matches VALUES ('c2','code','/p','npm','lodash','[]')`,
	} {
		if _, err := d.db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.PruneShards([]string{"npm"}, now, 30*24*time.Hour, true); err != nil {
		t.Fatal(err)
	}
	got := dumpTable(t, d.rd, "matches")
	if len(got) != 1 || !strings.HasPrefix(got[0], "c2") {
		t.Errorf("matches after the prune = %v, want only the npm match", got)
	}
}

func mustMark(t *testing.T, d *DB, shards []string, at time.Time) {
	t.Helper()
	if err := d.MarkShardsNeeded(shards, at); err != nil {
		t.Fatal(err)
	}
}

func TestPruneShardsKeepsADistroShardWhenTheCallerDidNotSeeEveryImage(t *testing.T) {
	d := openTemp(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	apply(t, d, "debian-12", true, 1, put(rec("D-1", "Debian:12", "openssl", "0", "1")))
	apply(t, d, "npm", true, 1, put(rec("N-1", "npm", "lodash", "0", "1")))
	mustMark(t, d, []string{"debian-12", "npm"}, now.Add(-40*24*time.Hour))

	gone, err := d.PruneShards(nil, now, 30*24*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gone, []string{"npm"}) {
		t.Errorf("pruned %v, want only the package shard [npm]", gone)
	}
}

func TestUpgradeToGoneSinceKeepsEveryMarkNotifiedRowAndRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		schemaV2,
		`INSERT INTO records VALUES ('D-1','debian-12', x'0102')`,
		`INSERT INTO marks VALUES ('key','k1','owner','irrelevant','mine','2026-10-02','list','{"f":1}'),
			('key','tool-key','builder','accepted','r2','2026-10-03','top','{}')`,
		`INSERT INTO notified VALUES ('k1','CVE-1','notify','{}','2026-10-04')`,
		`PRAGMA user_version = 2`,
	} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	marksBefore, recordsBefore, notifiedBefore := dumpTable(t, raw, "marks"), dumpTable(t, raw, "records"), dumpTable(t, raw, "notified")
	raw.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if got := dumpTable(t, d.rd, "marks"); !reflect.DeepEqual(got, marksBefore) || len(got) != 2 {
		t.Errorf("marks after the upgrade = %v, want %v", got, marksBefore)
	}
	if got := dumpTable(t, d.rd, "records"); !reflect.DeepEqual(got, recordsBefore) {
		t.Errorf("records after the upgrade = %v, want %v (schema 2 to 3 must not drop them)", got, recordsBefore)
	}
	if got := dumpTable(t, d.rd, "notified"); !reflect.DeepEqual(got, notifiedBefore) || len(got) != 1 {
		t.Errorf("notified after the upgrade = %v, want %v", got, notifiedBefore)
	}
	for _, q := range []string{`SELECT gone_since FROM marks WHERE value = 'k1'`, `SELECT gone_since FROM notified WHERE key = 'k1'`} {
		var since string
		if err := d.rd.QueryRow(q).Scan(&since); err != nil || since != "" {
			t.Errorf("%s = %q, %v, want empty", q, since, err)
		}
	}
	if got := pragmaInt(t, d, "user_version"); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}
}

// schemaV3 is schema.sql as it was at schema version 3, before notified rows
// had a channel.
//
//go:embed testdata/schema_v3.sql
var schemaV3 string

func TestAVersion3DatabaseKeepsItsNotifiedRowsAsAlerts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		schemaV3,
		`INSERT INTO notified (key, vuln, tier, facts, date) VALUES ('k1','CVE-1','notify','{}','2026-10-04T00:00:00Z')`,
		`PRAGMA user_version = 3`,
	} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	raw.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got, err := d.Notified()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["k1"].Channel != "alert" || got["k1"].VulnID != "CVE-1" {
		t.Errorf("Notified after the upgrade = %+v, want k1 on channel alert", got)
	}
	if v := pragmaInt(t, d, "user_version"); v != schemaVersion {
		t.Errorf("user_version = %d, want %d", v, schemaVersion)
	}
}

func TestTheChannelOfANotifiedRowIsStored(t *testing.T) {
	d := openTemp(t)
	date := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	want := map[string]string{"a": "alert", "s": "summary", "reminder|a": "reminder", "f": "first"}
	var rows []NotifiedRow
	for key, ch := range want {
		rows = append(rows, NotifiedRow{Key: key, VulnID: "CVE-" + key, Tier: "notify", Facts: json.RawMessage(`{}`), Date: date, Channel: ch})
	}
	if err := d.SaveNotified(rows); err != nil {
		t.Fatal(err)
	}
	got, err := d.Notified()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("Notified = %+v, want %d rows", got, len(want))
	}
	for key, ch := range want {
		if got[key].Channel != ch {
			t.Errorf("row %q channel = %q, want %q", key, got[key].Channel, ch)
		}
	}
}

// TestAnUpgradedDatabaseWithASavedOutputAndANotifiedRowHasHadItsFirstScan checks rulings
// R70 and R74: the version 4 upgrade stores a first scan date only for a
// database that has a saved output and a notified row, because only then did
// the old rule tell the person something. A saved output alone can come from
// dry scans, so that database keeps its first scan, and so does one with
// neither.
func TestAnUpgradedDatabaseWithASavedOutputAndANotifiedRowHasHadItsFirstScan(t *testing.T) {
	for _, tc := range []struct {
		name            string
		saved, notified bool
	}{
		{"with a saved output and a notified row", true, true},
		{"with a saved output and no notified row", true, false},
		{"with a notified row and no saved output", false, true},
		{"with neither", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.db")
			raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
			if err != nil {
				t.Fatal(err)
			}
			stmts := []string{schemaV3, `PRAGMA user_version = 3`}
			if tc.saved {
				stmts = append(stmts, `INSERT INTO last_output (id, generated, json) VALUES (1, '2026-10-04T00:00:00Z', '{}')`)
			}
			if tc.notified {
				stmts = append(stmts, `INSERT INTO notified (key, vuln, tier, facts, date) VALUES ('k1','CVE-1','notify','{}','2026-10-04T00:00:00Z')`)
			}
			for _, s := range stmts {
				if _, err := raw.Exec(s); err != nil {
					t.Fatalf("%.60s: %v", s, err)
				}
			}
			raw.Close()

			d, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			st, err := d.AlertState()
			if err != nil {
				t.Fatal(err)
			}
			if want := tc.saved && tc.notified; st.FirstScan.IsZero() == want {
				t.Errorf("FirstScan = %v, want a date: %v", st.FirstScan, want)
			}
		})
	}
}
