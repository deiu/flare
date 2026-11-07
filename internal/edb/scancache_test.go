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

func TestCacheVersionChangeClearsOnlyTheCaches(t *testing.T) {
	tests := []struct {
		name   string
		before int // the version stored before the caches are written; 0 is none
		now    int
		kept   bool
	}{
		{"the same version keeps the caches", 3, 3, true},
		{"another version clears them", 3, 4, false},
		{"no stored version clears them", 0, 3, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			if tc.before != 0 {
				if err := d.UseCacheVersion(tc.before); err != nil {
					t.Fatal(err)
				}
			}
			apply(t, d, "npm", true, 1, put(rec("A", "npm", "lodash", "0", "1")))
			if err := d.SaveInputs([]inventory.Input{{Kind: "lockfile", Path: "/a", Fingerprint: "1"}}, nil); err != nil {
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

			if err := d.UseCacheVersion(tc.now); err != nil {
				t.Fatal(err)
			}
			if _, ok, err := d.Input("lockfile", "/a"); err != nil || ok != tc.kept {
				t.Errorf("input kept = %v (%v), want %v", ok, err, tc.kept)
			}
			if _, ok, err := d.Matches("c"); err != nil || ok != tc.kept {
				t.Errorf("matches kept = %v (%v), want %v", ok, err, tc.kept)
			}
			if _, ok, err := d.GoCalls("/a/go.mod"); err != nil || ok != tc.kept {
				t.Errorf("Go call result kept = %v (%v), want %v", ok, err, tc.kept)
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
