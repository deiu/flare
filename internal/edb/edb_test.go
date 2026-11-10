package edb

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
)

func openTemp(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func rec(id, eco, pkg, introduced, fixed string) feed.Record {
	return feed.Record{
		ID:   id,
		Kind: feed.KindVuln,
		Affected: []feed.Affected{{
			Ecosystem: eco,
			Package:   pkg,
			Ranges:    []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: introduced}, {Fixed: fixed}}}},
		}},
	}
}

func put(r feed.Record) feed.Entry { return feed.Entry{Op: feed.OpPut, ID: r.ID, Vuln: &r} }
func del(id string) feed.Entry     { return feed.Entry{Op: feed.OpDel, ID: id} }

func entriesOf(es ...feed.Entry) func(func(feed.Entry) error) error {
	return func(fn func(feed.Entry) error) error {
		for _, e := range es {
			if err := fn(e); err != nil {
				return err
			}
		}
		return nil
	}
}

func apply(t *testing.T, d *DB, shard string, snapshot bool, seq int64, es ...feed.Entry) Changes {
	t.Helper()
	ch, err := d.ApplyShard(shard, snapshot, seq, entriesOf(es...))
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func ids(rs []feed.Record) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

func TestApplySnapshotThenDelta(t *testing.T) {
	d := openTemp(t)
	a := rec("A", "npm", "lodash", "0", "4.17.21")
	b := rec("B", "PyPI", "Django", "0", "3.0")
	snap := apply(t, d, "mixed", true, 5, put(a), put(b))
	if !snap.All {
		t.Error("a snapshot must set All")
	}
	wantSnap := map[PkgKey]bool{{"npm", "lodash"}: true, {"PyPI", "django"}: true}
	if !reflect.DeepEqual(snap.Packages, wantSnap) {
		t.Errorf("snapshot packages = %v, want %v", snap.Packages, wantSnap)
	}

	b2 := rec("B", "PyPI", "Django", "0", "4.2")
	delta := apply(t, d, "mixed", false, 6, del("A"), put(b2))
	if delta.All {
		t.Error("a delta must not set All")
	}
	if !reflect.DeepEqual(delta.Packages, wantSnap) {
		t.Errorf("delta packages = %v, want %v", delta.Packages, wantSnap)
	}

	got, err := d.RecordsFor("npm", "lodash")
	if err != nil || len(got) != 0 {
		t.Errorf("RecordsFor lodash = %v, %v; want none", got, err)
	}
	got, err = d.RecordsFor("PyPI", "django")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], b2) {
		t.Errorf("RecordsFor django = %+v, want %+v", got, b2)
	}
	seq, ok, err := d.ShardSeq("mixed")
	if err != nil || !ok || seq != 6 {
		t.Errorf("ShardSeq = %d, %v, %v; want 6, true", seq, ok, err)
	}
	if _, ok, _ := d.ShardSeq("other"); ok {
		t.Error("ShardSeq of an unknown shard must report false")
	}
	eco, err := d.Ecosystems()
	if err != nil || !reflect.DeepEqual(eco, map[string]bool{"PyPI": true}) {
		t.Errorf("Ecosystems = %v, %v; want only PyPI", eco, err)
	}
}

// TestACompactRecordReadsBackInFull checks that a record which the feed
// ships in the compact form (R529) is stored as it came and read back with
// the fields that the engine derives, so that no reader of the database sees
// an empty title, severity, action or link. The record ID is a malicious
// one, so the stored row is a real feed shape.
func TestACompactRecordReadsBackInFull(t *testing.T) {
	d := openTemp(t)
	full := feed.Record{
		ID:       "MAL-2024-7",
		Modified: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC),
		Kind:     feed.KindMalicious,
		Summary:  "Malicious code in evil-pkg (npm)",
		Severity: feed.Severity{Level: feed.SeverityUnknown, Source: "osv"},
		Affected: []feed.Affected{{
			Ecosystem: "npm", Package: "evil-pkg",
			Ranges: []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}}}},
			Action: feed.Action{Type: feed.ActionRemovePackage},
		}},
		Refs: []string{feed.OSVLinkPrefix + "MAL-2024-7"},
	}
	compact := feed.CompactRecord(full)
	if !compact.Compact {
		t.Fatalf("the record did not take the compact form: %+v", compact)
	}
	apply(t, d, "npm", true, 1, put(compact))
	got, err := d.RecordsFor("npm", "evil-pkg")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], full) {
		t.Fatalf("RecordsFor = %+v, want %+v", got, full)
	}
}

func TestApplyRollsBackOnError(t *testing.T) {
	d := openTemp(t)
	apply(t, d, "npm", true, 3, put(rec("A", "npm", "lodash", "0", "1")))

	boom := errors.New("boom")
	_, err := d.ApplyShard("npm", false, 4, func(fn func(feed.Entry) error) error {
		if err := fn(put(rec("C", "npm", "left-pad", "0", "1"))); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if got, _ := d.RecordsFor("npm", "left-pad"); len(got) != 0 {
		t.Errorf("the put before the error stayed: %v", ids(got))
	}
	if got, _ := d.RecordsFor("npm", "lodash"); len(got) != 1 {
		t.Errorf("the old record is gone: %v", ids(got))
	}
	if seq, _, _ := d.ShardSeq("npm"); seq != 3 {
		t.Errorf("seq = %d, want 3", seq)
	}
}

func TestApplySnapshotReplacesTheShard(t *testing.T) {
	d := openTemp(t)
	apply(t, d, "npm", true, 1, put(rec("A", "npm", "lodash", "0", "1")), put(rec("B", "npm", "left-pad", "0", "1")))
	apply(t, d, "pypi", true, 1, put(rec("P", "PyPI", "requests", "0", "1")))

	ch := apply(t, d, "npm", true, 2, put(rec("B", "npm", "left-pad", "0", "2")))
	if !ch.All || !ch.Packages[PkgKey{"npm", "lodash"}] {
		t.Errorf("a package a snapshot drops must be reported: %+v", ch)
	}
	if got, _ := d.RecordsFor("npm", "lodash"); len(got) != 0 {
		t.Errorf("record dropped by the snapshot is still there: %v", ids(got))
	}
	if got, _ := d.RecordsFor("PyPI", "requests"); len(got) != 1 {
		t.Error("a snapshot of one shard must not touch another shard")
	}
}

func TestNormalizeName(t *testing.T) {
	for _, c := range []struct{ eco, in, want string }{
		{"PyPI", "Foo_Bar.baz", "foo-bar-baz"},
		{"PyPI", "a--b__c", "a-b-c"},
		{"Homebrew", "OpenSSL@3", "openssl@3"},
		{"npm", "@Scope/Pkg", "@Scope/Pkg"},
	} {
		if got := NormalizeName(c.eco, c.in); got != c.want {
			t.Errorf("NormalizeName(%q, %q) = %q, want %q", c.eco, c.in, got, c.want)
		}
	}
}

func TestSignalsAndProducts(t *testing.T) {
	d := openTemp(t)
	kev := &feed.KEVInfo{DateAdded: "2024-01-01"}
	want := feed.Signal{CVE: "CVE-2024-1", Severity: feed.Severity{Level: feed.SeverityUnknown}, KEV: kev}
	ch := apply(t, d, feed.ShardKEV, false, 2, partPut("CVE-2024-1", feed.Signal{KEV: kev}))
	if !ch.CVEs["CVE-2024-1"] {
		t.Errorf("a kev entry must add its CVE: %+v", ch)
	}
	got, err := d.Signals([]string{"CVE-2024-1", "CVE-none"})
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got["CVE-2024-1"], want) {
		t.Errorf("Signals = %+v, %v", got, err)
	}
	ch = apply(t, d, feed.ShardKEV, false, 3, del("CVE-2024-1"))
	if got, _ := d.Signals([]string{"CVE-2024-1"}); len(got) != 0 || !ch.CVEs["CVE-2024-1"] {
		t.Errorf("signal not deleted or delete not reported: %v %+v", got, ch)
	}

	p := feed.Product{ID: "firefox", Kind: "macapp", Name: "Firefox", BundleIDs: []string{"org.mozilla.firefox"}}
	apply(t, d, feed.ShardMapping, true, 1, feed.Entry{Op: feed.OpPut, ID: p.ID, Product: &p})
	prods, err := d.Products()
	if err != nil || len(prods) != 1 || !reflect.DeepEqual(prods[0], p) {
		t.Errorf("Products = %+v, %v", prods, err)
	}

	c := feed.EOLCycle{Product: "python", Cycle: "3.8", EOL: true}
	apply(t, d, feed.ShardEOL, true, 1, feed.Entry{Op: feed.OpPut, ID: "python/3.8", EOL: &c})
	cycles, err := d.EOL("python")
	if err != nil || len(cycles) != 1 || !reflect.DeepEqual(cycles[0], c) {
		t.Errorf("EOL = %+v, %v", cycles, err)
	}
	if cycles, _ := d.EOL("node"); len(cycles) != 0 {
		t.Errorf("EOL of another product = %+v", cycles)
	}
}

func TestResetFeedDeletesEverything(t *testing.T) {
	d := openTemp(t)
	apply(t, d, "npm", true, 1, put(rec("A", "npm", "lodash", "0", "1")))
	apply(t, d, feed.ShardKEV, true, 1, partPut("CVE-1", feed.Signal{KEV: &feed.KEVInfo{DateAdded: "2025-01-01"}}))
	apply(t, d, feed.ShardApps, true, 1, appPut("default"))
	if err := d.SetFeed("hash1", 9); err != nil {
		t.Fatal(err)
	}
	if h, s, err := d.FeedState(); err != nil || h != "hash1" || s != 9 {
		t.Fatalf("FeedState = %q, %d, %v", h, s, err)
	}
	if err := d.ResetFeed(); err != nil {
		t.Fatal(err)
	}
	if h, s, _ := d.FeedState(); h != "" || s != 0 {
		t.Errorf("feed state survived a reset: %q, %d", h, s)
	}
	if _, ok, _ := d.ShardSeq("npm"); ok {
		t.Error("shard seq survived a reset")
	}
	if got, _ := d.RecordsFor("npm", "lodash"); len(got) != 0 {
		t.Errorf("records survived a reset: %v", ids(got))
	}
	if eco, _ := d.Ecosystems(); len(eco) != 0 {
		t.Errorf("ecosystems survived a reset: %v", eco)
	}
	if got, _ := d.Signals([]string{"CVE-1"}); len(got) != 0 {
		t.Errorf("signal parts survived a reset: %+v", got)
	}
	if got, _ := d.AppGuides(); len(got) != 0 {
		t.Errorf("app guides survived a reset: %+v", got)
	}
}

func appPut(id string) feed.Entry {
	return feed.Entry{Op: feed.OpPut, ID: id, App: &feed.AppGuide{ID: id, Name: id, UpdateSteps: []string{"Open {name}."}}}
}

func appIDs(t *testing.T, d *DB) []string {
	t.Helper()
	gs, err := d.AppGuides()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, g := range gs {
		out = append(out, g.ID)
	}
	return out
}

// TestTheAppsShardStoresPutsDeletesAndSnapshots checks that the apps shard has
// its own table: an apps entry carries no vuln, so it must not reach the
// records, and a snapshot must replace every guide (spec 5.2).
func TestTheAppsShardStoresPutsDeletesAndSnapshots(t *testing.T) {
	d := openTemp(t)
	apply(t, d, feed.ShardApps, false, 1, appPut("default"), appPut("chrome"))
	gs, err := d.AppGuides()
	if err != nil {
		t.Fatal(err)
	}
	want := *appPut("chrome").App
	if len(gs) != 2 || !reflect.DeepEqual(gs[0], want) {
		t.Errorf("AppGuides after 2 puts = %+v, want chrome first of 2", gs)
	}
	apply(t, d, feed.ShardApps, false, 2, del("chrome"))
	if got := appIDs(t, d); !reflect.DeepEqual(got, []string{"default"}) {
		t.Errorf("AppGuides after a del = %v, want [default]", got)
	}
	apply(t, d, feed.ShardApps, true, 3, appPut("firefox"))
	if got := appIDs(t, d); !reflect.DeepEqual(got, []string{"firefox"}) {
		t.Errorf("AppGuides after a snapshot = %v, want [firefox]", got)
	}
}

func TestPackageNamesListsTheNormalizedNamesOfOneEcosystem(t *testing.T) {
	d := openTemp(t)
	apply(t, d, "homebrew", true, 1,
		put(rec("BREW-1", "Homebrew", "OpenSSL@3", "0", "3.3.1")),
		put(rec("BREW-2", "Homebrew", "wget", "0", "1.24.5")),
	)
	apply(t, d, "npm", true, 1, put(rec("GHSA-1", "npm", "Lodash", "0", "4.17.21")))
	got, err := d.PackageNames("Homebrew")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"openssl@3": true, "wget": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PackageNames(Homebrew) = %v, want %v", got, want)
	}
}

func TestANewerDatabaseIsRefusedAndLeftAsItIs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	newer := schemaVersion + 1
	if _, err := raw.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, newer)); err != nil {
		t.Fatal(err)
	}
	opens := map[string]func(string) (*DB, error){"Open": Open, "OpenReadOnly": OpenReadOnly}
	for name, open := range opens {
		t.Run(name, func(t *testing.T) {
			if d, err := open(path); !errors.Is(err, ErrNewerSchema) {
				if d != nil {
					d.Close()
				}
				t.Fatalf("err = %v, want ErrNewerSchema", err)
			}
			var v int
			if err := raw.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
				t.Fatal(err)
			}
			if v != newer {
				t.Errorf("user_version = %d, want %d: the refusal changed the database", v, newer)
			}
		})
	}
}

// A distro signal shard is needed only by the images of its distro, so it is
// known to be unused only when the caller saw every image, as for a distro
// record shard (R525). Its drop leaves the parts of the other signal shards.
func TestPruneDropsADistroSignalShardOnlyWithDistro(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	for _, withDistro := range []bool{false, true} {
		t.Run(fmt.Sprintf("withDistro=%v", withDistro), func(t *testing.T) {
			d := openTemp(t)
			apply(t, d, feed.ShardEPSS, true, 1, partPut("CVE-1", feed.Signal{EPSS: 0.1}))
			apply(t, d, feed.ShardSeverityDebian, true, 1, partPut("CVE-1", feed.Signal{Severity: feed.Severity{Level: feed.SeverityHigh}}))
			mustMark(t, d, []string{feed.ShardEPSS, feed.ShardSeverityDebian}, now.Add(-40*24*time.Hour))

			gone, err := d.PruneShards(nil, now, 30*24*time.Hour, withDistro)
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			if withDistro {
				want = []string{feed.ShardSeverityDebian}
			}
			if !slices.Equal(gone, want) {
				t.Fatalf("pruned %v, want %v", gone, want)
			}
			got, err := d.Signals([]string{"CVE-1"})
			if err != nil {
				t.Fatal(err)
			}
			wantLevel := feed.SeverityHigh
			if withDistro {
				wantLevel = feed.SeverityUnknown
			}
			if s := got["CVE-1"]; s.EPSS != 0.1 || s.Severity.Level != wantLevel {
				t.Errorf("CVE-1 = %+v, want EPSS 0.1 and severity %s", s, wantLevel)
			}
		})
	}
}
