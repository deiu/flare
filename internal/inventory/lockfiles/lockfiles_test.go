package lockfiles

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/osv-scalibr/extractor/filesystem"
	scalibrinv "github.com/google/osv-scalibr/inventory"

	"github.com/deiu/flare/internal/inventory"
)

func scanFixture(t *testing.T, names ...string) Result {
	t.Helper()
	var roots []string
	for _, n := range names {
		roots = append(roots, filepath.Join("testdata", n))
	}
	res, err := Scan(context.Background(), roots, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func find(t *testing.T, res Result, name string) inventory.Component {
	t.Helper()
	for _, c := range res.Components {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no component %q in %d components (errors %v)", name, len(res.Components), res.Errors)
	return inventory.Component{}
}

func TestPackageLockDevDirectChain(t *testing.T) {
	res := scanFixture(t, "npm")

	lodash := find(t, res, "lodash")
	if lodash.Ecosystem != "npm" || lodash.Kind != inventory.KindPackage || lodash.Version != "4.17.21" {
		t.Errorf("lodash = %+v", lodash)
	}
	if !lodash.Dep.Direct || !lodash.Dep.DirectKnown || lodash.Dep.Dev {
		t.Errorf("lodash should be a direct runtime dependency: %+v", lodash.Dep)
	}
	if lodash.Dep.LockFile != "package-lock.json" {
		t.Errorf("LockFile = %q, want a path relative to the repo", lodash.Dep.LockFile)
	}

	chalk := find(t, res, "chalk")
	if !chalk.Dep.Dev || !chalk.Dep.Direct {
		t.Errorf("chalk should be a direct dev dependency: %+v", chalk.Dep)
	}

	minimist := find(t, res, "minimist")
	if minimist.Dep.Direct || !minimist.Dep.DirectKnown {
		t.Errorf("minimist should be transitive: %+v", minimist.Dep)
	}
	if want := []string{"mkdirp", "minimist"}; !reflect.DeepEqual(minimist.Dep.Chain, want) {
		t.Errorf("chain = %v, want %v", minimist.Dep.Chain, want)
	}
}

func TestPnpmV9DevFromPackageJSON(t *testing.T) {
	res := scanFixture(t, "pnpm9")
	if vitest := find(t, res, "vitest"); !vitest.Dep.Dev || !vitest.Dep.Direct {
		t.Errorf("vitest should be a direct dev dependency: %+v", vitest.Dep)
	}
	if lp := find(t, res, "left-pad"); lp.Dep.Dev {
		t.Errorf("left-pad is a runtime dependency: %+v", lp.Dep)
	}
}

func TestGoModIndirect(t *testing.T) {
	res := scanFixture(t, "gomod")

	text := find(t, res, "golang.org/x/text")
	if text.Dep.Direct || !text.Dep.DirectKnown {
		t.Errorf("x/text is indirect and known: %+v", text.Dep)
	}
	if uuid := find(t, res, "github.com/google/uuid"); !uuid.Dep.Direct {
		t.Errorf("uuid is direct: %+v", uuid.Dep)
	}
	if std := find(t, res, "stdlib"); std.Ecosystem != "Go" {
		t.Errorf("stdlib ecosystem = %q", std.Ecosystem)
	}
}

func TestRequirementsRangeIsNotChecked(t *testing.T) {
	res := scanFixture(t, "pypi")

	flask := find(t, res, "flask")
	if flask.Ecosystem != "PyPI" || flask.Version != "2.0.1" || !flask.Dep.Direct || !flask.Dep.DirectKnown {
		t.Errorf("flask = %+v dep %+v", flask, flask.Dep)
	}
	for _, c := range res.Components {
		if c.Name == "requests" {
			t.Fatalf("a range is not an installed version, but requests became a component: %+v", c)
		}
	}
	if len(res.NotChecked) != 1 || res.NotChecked[0].Name != "requests" || res.NotChecked[0].Reason != inventory.ReasonUnparsed {
		t.Errorf("NotChecked = %+v, want requests as unparsed", res.NotChecked)
	}
}

func TestUnsupportedLockFile(t *testing.T) {
	res := scanFixture(t, "cargo")
	if len(res.Components) != 0 {
		t.Errorf("components = %+v", res.Components)
	}
	if len(res.NotChecked) != 1 || res.NotChecked[0].Reason != inventory.ReasonEcosystemNotInFeed {
		t.Fatalf("NotChecked = %+v", res.NotChecked)
	}
}

func TestScanMalformedLockFile(t *testing.T) {
	res := scanFixture(t, "malformed", "npm")
	if len(res.Errors) != 1 {
		t.Errorf("Errors = %v, want one entry for the truncated file", res.Errors)
	}
	find(t, res, "lodash")
	for _, in := range res.Inputs {
		if filepath.Base(filepath.Dir(in.Path)) == "malformed" {
			t.Errorf("a file that failed must not be stored as an input: %+v", in)
		}
	}
}

type countingExtractor struct {
	filesystem.Extractor
	calls *int
}

func (c countingExtractor) Extract(ctx context.Context, in *filesystem.ScanInput) (scalibrinv.Inventory, error) {
	*c.calls++
	return c.Extractor.Extract(ctx, in)
}

type mapCache map[string][]inventory.Component

func (m mapCache) Get(path, fp string) ([]inventory.Component, bool) {
	c, ok := m[path+"\x00"+fp]
	return c, ok
}

func TestCacheHitSkipsExtraction(t *testing.T) {
	roots := []string{filepath.Join("testdata", "npm"), filepath.Join("testdata", "gomod")}
	calls := 0
	s, err := newScanner()
	if err != nil {
		t.Fatal(err)
	}
	for i := range s.formats {
		s.formats[i].ex = countingExtractor{s.formats[i].ex, &calls}
	}

	first, err := s.scan(context.Background(), roots, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(first.Inputs) != 2 {
		t.Fatalf("first scan: %d extractions, %d inputs", calls, len(first.Inputs))
	}

	cache := mapCache{}
	for _, in := range first.Inputs {
		cache[in.Path+"\x00"+in.Fingerprint] = in.Components
	}
	calls = 0
	second, err := s.scan(context.Background(), roots, cache)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Errorf("a cached input was read again (%d extractions)", calls)
	}
	if len(second.Components) != len(first.Components) {
		t.Errorf("cached scan gave %d components, want %d", len(second.Components), len(first.Components))
	}
}

func TestChangedManifestChangesFingerprint(t *testing.T) {
	dir := t.TempDir()
	lock, err := os.ReadFile(filepath.Join("testdata", "pnpm9", "pnpm-lock.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), lock, 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(body string) string {
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := Scan(context.Background(), []string{dir}, nil)
		if err != nil || len(res.Inputs) != 1 {
			t.Fatalf("scan: %v, %d inputs", err, len(res.Inputs))
		}
		return res.Inputs[0].Fingerprint
	}
	a := write(`{"devDependencies":{"vitest":"1.0.0"}}   `)
	b := write(`{"dependencies":{"vitest":"1.0.0"},"x":1}`)
	if a == b {
		t.Error("the dev flag depends on package.json, so a change there must change the fingerprint")
	}
}
