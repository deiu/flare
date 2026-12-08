package edb

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func TestSaveInputsKeepsKindsApartAndDropsOnlyCoveredInputs(t *testing.T) {
	in := func(kind, path, fp string) inventory.Input {
		return inventory.Input{Kind: kind, Path: path, Fingerprint: fp,
			Components: []inventory.Component{{Kind: inventory.KindFormula, Name: kind}}}
	}
	tests := []struct {
		name    string
		covered func(kind, path string) bool
		wantB   bool // the runtime input of /b, which the second scan did not return, is kept
	}{
		{"a scan that covers nothing keeps the inputs it did not return", nil, true},
		{"a scan drops the inputs it did not return where it covered", func(kind, path string) bool { return true }, false},
		{"a scan keeps the inputs of a kind it did not cover", func(kind, path string) bool { return kind == "homebrew" }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			first := []inventory.Input{in("homebrew", "/a", "1"), in("runtime", "/a", "2"), in("runtime", "/b", "3")}
			if err := d.SaveInputs(first, nil); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveInputs([]inventory.Input{in("homebrew", "/a", "4"), in("runtime", "/a", "2")}, tc.covered); err != nil {
				t.Fatal(err)
			}
			// One path read as two kinds keeps two rows, each with its own
			// fingerprint and components.
			for kind, fp := range map[string]string{"homebrew": "4", "runtime": "2"} {
				got, ok, err := d.Input(kind, "/a")
				if err != nil || !ok || got.Fingerprint != fp || len(got.Components) != 1 || got.Components[0].Name != kind {
					t.Errorf("Input(%s, /a) = %+v, %v, %v, want fingerprint %s with its own component", kind, got, ok, err, fp)
				}
			}
			if _, ok, err := d.Input("runtime", "/b"); err != nil || ok != tc.wantB {
				t.Errorf("Input(runtime, /b) kept = %v (%v), want %v", ok, err, tc.wantB)
			}
		})
	}
}

// TestRecordChangeDropsTheMatchesOfItsPackages checks that every way the
// records of a package change deletes the stored matches of that package and
// keeps the others: a stored match that outlives its record would show a
// fixed problem, or hide a new one.
func TestRecordChangeDropsTheMatchesOfItsPackages(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, d *DB)
		want   map[string]bool // component -> its stored matches are kept
	}{
		{"a put of a record", func(t *testing.T, d *DB) {
			apply(t, d, "npm", false, 2, put(rec("A", "npm", "lodash", "0", "2")))
		}, map[string]bool{"lodash": false, "minimist": true, "requests": true}},
		{"a del of a record", func(t *testing.T, d *DB) {
			apply(t, d, "npm", false, 2, del("A"))
		}, map[string]bool{"lodash": false, "minimist": true, "requests": true}},
		{"a snapshot of the shard", func(t *testing.T, d *DB) {
			apply(t, d, "npm", true, 2, put(rec("A", "npm", "lodash", "0", "1")))
		}, map[string]bool{"lodash": false, "minimist": false, "requests": true}},
		{"a feed reset", func(t *testing.T, d *DB) {
			if err := d.ResetFeed(); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{"lodash": false, "minimist": false, "requests": false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			apply(t, d, "npm", true, 1, put(rec("A", "npm", "lodash", "0", "1")), put(rec("B", "npm", "minimist", "0", "1")))
			apply(t, d, "pypi", true, 1, put(rec("C", "PyPI", "requests", "0", "1")))
			rows := []StoredMatches{
				{Component: "lodash", Area: "code", Ecosystem: "npm", Name: "lodash", JSON: []byte(`[]`)},
				{Component: "minimist", Area: "code", Ecosystem: "npm", Name: "minimist", JSON: []byte(`[]`)},
				{Component: "requests", Area: "code", Ecosystem: "PyPI", Name: "Requests", JSON: []byte(`[]`)},
			}
			if err := d.SaveMatches(rows, nil, nil); err != nil {
				t.Fatal(err)
			}
			tc.change(t, d)
			for comp, want := range tc.want {
				if _, ok, err := d.Matches(comp); err != nil || ok != want {
					t.Errorf("matches of %s kept = %v (%v), want %v", comp, ok, err, want)
				}
			}
		})
	}
}

// TestOpenReplacesTheOldInputsTable opens a database made before inputs were
// keyed by kind. The old table, keyed by path alone, would keep one of two
// inputs that share a path.
func TestOpenReplacesTheOldInputsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE inputs (path TEXT PRIMARY KEY, kind TEXT NOT NULL,
		fingerprint TEXT NOT NULL, json TEXT NOT NULL) WITHOUT ROWID`); err != nil {
		t.Fatal(err)
	}
	// A finding of an earlier scan must survive the migration with its
	// first time.
	if _, err := old.Exec(`CREATE TABLE findings (key TEXT PRIMARY KEY, area TEXT NOT NULL, path TEXT NOT NULL,
		first_seen TEXT NOT NULL, json TEXT NOT NULL) WITHOUT ROWID`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO findings VALUES ('k', 'code', '/a', '2026-11-01T09:00:00Z', '{}')`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	for range 2 {
		d, err := Open(path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		ins := []inventory.Input{{Kind: "homebrew", Path: "/a", Fingerprint: "1"}, {Kind: "runtime", Path: "/a", Fingerprint: "2"}}
		if err := d.SaveInputs(ins, nil); err != nil {
			t.Fatalf("SaveInputs: %v", err)
		}
		for _, in := range ins {
			if _, ok, err := d.Input(in.Kind, in.Path); err != nil || !ok {
				t.Errorf("Input(%s, %s) = %v, %v, want the saved input", in.Kind, in.Path, ok, err)
			}
		}
		if seen, err := d.FindingsFirstSeen(); err != nil || len(seen) != 1 {
			t.Errorf("findings = %v, %v, want the finding of the earlier scan", seen, err)
		}
		d.Close()
	}
}

func TestCacheStampsClearOnlyTheCachesTheyCover(t *testing.T) {
	// stamps is a slow version and a build stamp. A zero version stores
	// nothing before the caches are written, as in a new database.
	type stamps struct {
		slow  int
		build string
	}
	tests := []struct {
		name        string
		before, now stamps
		legacy      string // the cache version that an engine before the build stamp writes after before
		keepCheap   bool   // the matches and the lock file input
		keepSlow    bool   // the image input and the Go call result
	}{
		{"the same build and version keep everything", stamps{3, "a"}, stamps{3, "a"}, "", true, true},
		{"a new build clears the matches and the inputs that are not images", stamps{3, "a"}, stamps{3, "b"}, "", false, true},
		{"a new slow version clears every cache", stamps{3, "a"}, stamps{4, "a"}, "", false, false},
		{"no stored stamp clears every cache", stamps{}, stamps{3, "a"}, "", false, false},
		{"a database of a build before the build stamp keeps only the slow caches", stamps{}, stamps{34, "a"}, "34", false, true},
		{"an older engine that wrote after this build clears the cheap caches", stamps{34, "a"}, stamps{34, "a"}, "34", false, true},
		{"an older engine of another slow version clears every cache", stamps{34, "a"}, stamps{34, "a"}, "33", false, false},
		{"an unreadable executable clears the cheap caches", stamps{3, ""}, stamps{3, ""}, "", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			if tc.before.slow != 0 {
				if err := d.UseCacheStamps(tc.before.slow, tc.before.build, "image"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.legacy != "" {
				if _, err := d.db.Exec(`INSERT OR REPLACE INTO cache_meta (key, value) VALUES ('version', ?)`, tc.legacy); err != nil {
					t.Fatal(err)
				}
			}
			apply(t, d, "npm", true, 1, put(rec("A", "npm", "lodash", "0", "1")))
			ins := []inventory.Input{{Kind: "lockfile", Path: "/a", Fingerprint: "1"}, {Kind: "image", Path: "sha256:a", Fingerprint: "1"}}
			if err := d.SaveInputs(ins, nil); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveMatches([]StoredMatches{{Component: "c", Area: "code", Ecosystem: "npm", Name: "lodash", JSON: []byte(`[]`)}}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveFindings([]StoredFinding{{Key: "k", Area: "code", Path: "/a", JSON: []byte(`{}`)}}, nil); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveGoCalls("/a/go.mod", GoCalls{Fingerprint: "1", Called: map[string]bool{"GO-1": false}}); err != nil {
				t.Fatal(err)
			}

			if err := d.UseCacheStamps(tc.now.slow, tc.now.build, "image"); err != nil {
				t.Fatal(err)
			}
			if _, ok, err := d.Input("lockfile", "/a"); err != nil || ok != tc.keepCheap {
				t.Errorf("lock file input kept = %v (%v), want %v", ok, err, tc.keepCheap)
			}
			if _, ok, err := d.Matches("c"); err != nil || ok != tc.keepCheap {
				t.Errorf("matches kept = %v (%v), want %v", ok, err, tc.keepCheap)
			}
			if _, ok, err := d.Input("image", "sha256:a"); err != nil || ok != tc.keepSlow {
				t.Errorf("image input kept = %v (%v), want %v", ok, err, tc.keepSlow)
			}
			if _, ok, err := d.GoCalls("/a/go.mod"); err != nil || ok != tc.keepSlow {
				t.Errorf("Go call result kept = %v (%v), want %v", ok, err, tc.keepSlow)
			}
			// Feed data and findings are not caches: they always stay.
			if got, _ := d.RecordsFor("npm", "lodash"); len(got) != 1 {
				t.Errorf("records = %v, want the lodash record", ids(got))
			}
			if seen, _ := d.FindingsFirstSeen(); len(seen) != 1 {
				t.Errorf("findings = %v, want the stored finding", seen)
			}
		})
	}
}

// TestAFailedReadOfTheExecutableLeavesNoBuildStamp checks that a scan whose
// engine could not read its executable leaves no build stamp. Else a later
// build could find the stamp of the build before the failed scan, take the
// caches as its own and keep rows that an unknown build made.
func TestAFailedReadOfTheExecutableLeavesNoBuildStamp(t *testing.T) {
	d := openTemp(t)
	if err := d.UseCacheStamps(3, "a", "image"); err != nil {
		t.Fatal(err)
	}
	if err := d.UseCacheStamps(3, "", "image"); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveMatches([]StoredMatches{{Component: "c", Area: "code", Ecosystem: "npm", Name: "lodash", JSON: []byte(`[]`)}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.UseCacheStamps(3, "a", "image"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := d.Matches("c"); err != nil || ok {
		t.Errorf("matches kept = %v (%v), want them cleared: the build that made them is not known", ok, err)
	}
}

func TestDamagedInputRowIsAMiss(t *testing.T) {
	d := openTemp(t)
	if err := d.SaveInputs([]inventory.Input{{Kind: "lockfile", Path: "/a", Fingerprint: "1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.db.Exec(`UPDATE inputs SET json = '{'`); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := d.Input("lockfile", "/a"); err != nil || ok {
		t.Errorf("Input of a damaged row = %v, %v, want a miss with no error", ok, err)
	}
}

// TestInputEcosystemsSkipsADamagedRow checks that the ecosystems of the
// stored inputs come back once each, and that a row that is not valid JSON
// gives none and does not fail the shard prune that reads them (ruling R294).
func TestInputEcosystemsSkipsADamagedRow(t *testing.T) {
	d := openTemp(t)
	pkg := func(eco string) inventory.Component {
		return inventory.Component{Kind: inventory.KindPackage, Ecosystem: eco, Name: "x"}
	}
	if err := d.SaveInputs([]inventory.Input{
		{Kind: "lockfile", Path: "/a", Fingerprint: "1", Components: []inventory.Component{pkg("npm"), pkg("Maven"), pkg("")}},
		{Kind: "lockfile", Path: "/b", Fingerprint: "2", Components: []inventory.Component{pkg("npm")}},
		{Kind: "lockfile", Path: "/c", Fingerprint: "3", Components: []inventory.Component{pkg("PyPI")}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.db.Exec(`UPDATE inputs SET json = '{' WHERE path = '/c'`); err != nil {
		t.Fatal(err)
	}
	got, err := d.InputEcosystems()
	if err != nil || !slices.Equal(got, []string{"Maven", "npm"}) {
		t.Errorf("InputEcosystems = %v, %v, want [Maven npm]", got, err)
	}
}
