package lockfiles

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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
	res, err := Scan(context.Background(), inventory.ResolveFolders(roots), nil)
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
	if filepath.IsAbs(lodash.Dep.LockFile) || filepath.Join(lodash.Location.Repo, lodash.Dep.LockFile) != lodash.Location.Path {
		t.Errorf("LockFile = %q, want the lock file path relative to the repo %q", lodash.Dep.LockFile, lodash.Location.Repo)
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

// TestAnNpmPackageNamesWhoRequiresIt checks the requirers of a package: the
// owner's evidence is minimist 0.0.8, which only mkdirp 0.5.1 can move,
// because mkdirp asks for exactly 0.0.8. A top-level package that the root
// asks for has the root as its requirer.
func TestAnNpmPackageNamesWhoRequiresIt(t *testing.T) {
	res := scanFixture(t, "npm")
	want := map[string][]inventory.Requirer{
		"minimist": {{Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}},
		"lodash":   {{Range: "^4.17.21", Root: true}},
	}
	for name, w := range want {
		if got := find(t, res, name).Dep.Requirers; !reflect.DeepEqual(got, w) {
			t.Errorf("requirers of %s = %+v, want %+v", name, got, w)
		}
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

// The live QA found 298 findings in bun.lock files that the scan passed by
// without a word. A lock file of a known ecosystem whose format Flare does
// not read must still reach the not checked list.
func TestBunLockFilesAreListedAsNotChecked(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"bun.lock", "bun.lockb"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Scan(context.Background(), inventory.ResolveFolders([]string{dir}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.NotChecked) != 2 {
		t.Fatalf("NotChecked = %+v, want both bun files", res.NotChecked)
	}
	for _, nc := range res.NotChecked {
		if nc.Reason != inventory.ReasonFormatNotSupported {
			t.Errorf("%s: reason %q, want %q", nc.Name, nc.Reason, inventory.ReasonFormatNotSupported)
		}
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

type mapCache map[string]inventory.Input

func (m mapCache) Get(path, fp string) (inventory.Input, bool) {
	in, ok := m[path+"\x00"+fp]
	return in, ok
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

	first, err := s.scan(context.Background(), inventory.ResolveFolders(roots), nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(first.Inputs) != 2 {
		t.Fatalf("first scan: %d extractions, %d inputs", calls, len(first.Inputs))
	}

	cache := mapCache{}
	for _, in := range first.Inputs {
		cache[in.Path+"\x00"+in.Fingerprint] = in
	}
	calls = 0
	second, err := s.scan(context.Background(), inventory.ResolveFolders(roots), cache)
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
		res, err := Scan(context.Background(), inventory.ResolveFolders([]string{dir}), nil)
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

func TestDevMeansUnreachableFromRuntimeRoots(t *testing.T) {
	tests := []struct {
		fixture string
		// want maps "name@version" to its Dev flag.
		want map[string]bool
	}{
		{"pnpmshared", map[string]bool{
			"express@4.18.0": false,
			"lodash@4.17.21": false, // dev root, but express needs it at runtime
			"semver@5.7.2":   false, // another version of a dev name, reached at runtime
			"semver@7.5.4":   true,
			"vitest@1.0.0":   true,
		}},
		{"yarnshared", map[string]bool{
			"express@4.18.0": false,
			"lodash@4.17.21": false,
			"semver@5.7.2":   false,
			"semver@7.5.4":   true,
			"vitest@1.0.0":   true,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			res := scanFixture(t, tt.fixture)
			if len(res.Errors) != 0 {
				t.Fatalf("errors: %v", res.Errors)
			}
			got := map[string]bool{}
			for _, c := range res.Components {
				got[c.Name+"@"+c.Version] = c.Dep.Dev
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dev flags = %v, want %v", got, tt.want)
			}
		})
	}
}

func notCheckedByName(res Result) map[string]string {
	out := map[string]string{}
	for _, n := range res.NotChecked {
		out[n.Name] = n.Reason
	}
	return out
}

func componentNames(res Result) []string {
	var out []string
	for _, c := range res.Components {
		out = append(out, c.Name)
	}
	return out
}

func TestNotFromRegistryIsNotChecked(t *testing.T) {
	tests := []struct {
		fixture        string
		wantComponents []string
		wantNotChecked map[string]string
	}{
		{"npmsource", []string{"lodash"}, map[string]string{
			"gitdep": inventory.ReasonNotFromRegistry, "localdep": inventory.ReasonNotFromRegistry}},
		{"uvsource", []string{"requests"}, map[string]string{
			"gitlib": inventory.ReasonNotFromRegistry, "member": inventory.ReasonNotFromRegistry}},
		{"npmworkspace", []string{"leftpad", "lodash"}, map[string]string{"a": inventory.ReasonNotFromRegistry}},
		{"gomodreplace", []string{"example.com/forked", "github.com/google/uuid", "stdlib"}, map[string]string{
			"example.com/local": inventory.ReasonNotFromRegistry}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			res := scanFixture(t, tt.fixture)
			if len(res.Errors) != 0 {
				t.Fatalf("errors: %v", res.Errors)
			}
			got := componentNames(res)
			slices.Sort(got)
			if !reflect.DeepEqual(got, tt.wantComponents) {
				t.Errorf("components = %v, want %v", got, tt.wantComponents)
			}
			if nc := notCheckedByName(res); !reflect.DeepEqual(nc, tt.wantNotChecked) {
				t.Errorf("not checked = %v, want %v", nc, tt.wantNotChecked)
			}
		})
	}
}

// TestPrivateRegistryPackageIsNotChecked checks ruling R43: a package that
// the lock file resolves from a host that is not the public registry is not
// checked, so a private package whose name a public malicious package copies
// (dependency confusion) can never match that record as certain. An entry
// with no resolved URL stays a component. The fixtures have no manifest, so
// the rule cannot depend on one.
func TestPrivateRegistryPackageIsNotChecked(t *testing.T) {
	nfr := inventory.ReasonNotFromRegistry
	tests := []struct {
		fixture        string
		wantComponents []string
		wantNotChecked map[string]string
	}{
		{"privnpm", []string{"leftpad", "lodash", "yarnhosted"}, map[string]string{"acme-utils": nfr}},
		{"privnpm1", []string{"lodash"}, map[string]string{"acme-utils": nfr, "acme-core": nfr}},
		{"privyarn", []string{"leftpad", "lodash"}, map[string]string{"@acme/utils": nfr}},
		{"privpnpm", []string{"left-pad"}, map[string]string{"@acme/utils": nfr}},
		{"privpnpm6", nil, map[string]string{"left-pad": nfr}},
		{"privuv", []string{"requests"}, map[string]string{"acme-utils": nfr}},
		{"privpoetry", []string{"mirrored", "requests"}, map[string]string{"acme-utils": nfr}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			res := scanFixture(t, tt.fixture)
			if len(res.Errors) != 0 {
				t.Fatalf("errors: %v", res.Errors)
			}
			got := componentNames(res)
			slices.Sort(got)
			if !reflect.DeepEqual(got, tt.wantComponents) {
				t.Errorf("components = %v, want %v", got, tt.wantComponents)
			}
			if nc := notCheckedByName(res); !reflect.DeepEqual(nc, tt.wantNotChecked) {
				t.Errorf("not checked = %v, want %v", nc, tt.wantNotChecked)
			}
		})
	}
}

func TestWorkspaceMemberDependencyIsUnknown(t *testing.T) {
	res := scanFixture(t, "npmworkspace")
	if lodash := find(t, res, "lodash"); !lodash.Dep.Direct || !lodash.Dep.DirectKnown {
		t.Errorf("lodash is in the root package.json: %+v", lodash.Dep)
	}
	// leftpad is needed by a workspace member, which the root manifest does not
	// show, so it is unknown and not "transitive".
	if lp := find(t, res, "leftpad"); lp.Dep.DirectKnown {
		t.Errorf("leftpad directness must be unknown: %+v", lp.Dep)
	}
}

func TestGoReplaceKeepsDirectnessOfTheReplacedModule(t *testing.T) {
	res := scanFixture(t, "gomodreplace")
	// The extractor reports the replacement module; it is built in place of the
	// required module, so it is direct like that module.
	forked := find(t, res, "example.com/forked")
	if forked.Version != "1.2.1" || !forked.Dep.Direct || !forked.Dep.DirectKnown {
		t.Errorf("forked = %+v dep %+v", forked, forked.Dep)
	}
	if uuid := find(t, res, "github.com/google/uuid"); !uuid.Dep.Direct || !uuid.Dep.DirectKnown {
		t.Errorf("uuid = %+v", uuid.Dep)
	}
}

func TestCacheHitKeepsNotChecked(t *testing.T) {
	roots := []string{filepath.Join("testdata", "pypi"), filepath.Join("testdata", "npmsource")}
	s, err := newScanner()
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.scan(context.Background(), inventory.ResolveFolders(roots), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.NotChecked) != 3 {
		t.Fatalf("first scan not checked = %+v, want requests, gitdep and localdep", first.NotChecked)
	}
	cache := mapCache{}
	for _, in := range first.Inputs {
		cache[in.Path+"\x00"+in.Fingerprint] = in
	}
	second, err := s.scan(context.Background(), inventory.ResolveFolders(roots), cache)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(notCheckedByName(second), notCheckedByName(first)) || len(second.NotChecked) != len(first.NotChecked) {
		t.Errorf("cached scan not checked = %+v, want %+v", second.NotChecked, first.NotChecked)
	}
}

func TestRepoIsNearestGitFolderAboveRoot(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(top, "sub", "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join("testdata", "gomod", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), mod, 0o600); err != nil {
		t.Fatal(err)
	}
	scan := func() Result {
		res, err := Scan(context.Background(), inventory.ResolveFolders([]string{root}), nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	before := scan()
	if got := before.Components[0].Location.Repo; got != root {
		t.Errorf("without .git the repo is the selected root; got %q", got)
	}
	if err := os.Mkdir(filepath.Join(top, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	after := scan()
	if got := after.Components[0].Location.Repo; got != top {
		t.Errorf("repo = %q, want the parent folder with .git %q", got, top)
	}
	if before.Inputs[0].Fingerprint == after.Inputs[0].Fingerprint {
		t.Error("a new .git changes the stored locations, so the fingerprint must change")
	}
}

// TestALockFileCarriesItsGroupAndANewGroupReadsItAgain checks ruling R436
// in the scan: under the home kept in Git, above the chosen folder, a lock
// file carries the
// group of its project folder and keeps the repo of its finding key. The
// group depends on the chosen folders, which can change while the repo and
// the bytes stay, so the fingerprint covers the group: else the cache would
// bring back the old group.
func TestALockFileCarriesItsGroupAndANewGroupReadsItAgain(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(top, "dev", "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(top, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join("testdata", "gomod", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "go.mod"), mod, 0o600); err != nil {
		t.Fatal(err)
	}
	// top is the home kept in Git.
	scan := func(root string) Result {
		res, err := Scan(context.Background(), inventory.ResolveFolders([]string{root}).SkipHomeData(top), nil)
		if err != nil || len(res.Components) == 0 || len(res.Inputs) != 1 {
			t.Fatalf("scan of %s: %v, %d components, %d inputs", root, err, len(res.Components), len(res.Inputs))
		}
		return res
	}

	dev := scan(filepath.Join(top, "dev"))
	if loc := dev.Components[0].Location; loc.Repo != top || loc.Group != proj {
		t.Errorf("with the chosen folder dev: repo %q, group %q; want %q, %q", loc.Repo, loc.Group, top, proj)
	}
	whole := scan(top)
	if loc := whole.Components[0].Location; loc.Repo != top || loc.Group != "" {
		t.Errorf("with the whole repo chosen: repo %q, group %q; want %q and no group", loc.Repo, loc.Group, top)
	}
	if dev.Inputs[0].Fingerprint == whole.Inputs[0].Fingerprint {
		t.Error("the group changed, so the fingerprint must change")
	}
}

// TestYarnLockSaysWhichYarnWroteIt checks that a yarn.lock component says
// whether Yarn 1 or a later Yarn wrote the file, because the two take other
// commands to update a package (finding.depFix), and only the scan has the
// bytes of the lock file. A lock file of another tool says nothing.
func TestYarnLockSaysWhichYarnWroteIt(t *testing.T) {
	tests := []struct {
		fixture, pkg, want string
	}{
		{"yarnshared", "lodash", inventory.YarnClassic},
		{"yarnberry", "lodash", inventory.YarnBerry},
		{"npm", "lodash", ""},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			if got := find(t, scanFixture(t, tt.fixture), tt.pkg).Dep.Yarn; got != tt.want {
				t.Errorf("yarn = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestNestedCopyOfADirectNameIsNotDirect checks that package.json lists a
// name, not a version: x ^2 is direct, while the x 1.0.0 that a dev tool
// brings in is not. A version that the root lists stays direct when a
// parent has a copy of it too. The review of the fix commands found that the nested
// copy was direct, so its fix set the root entry of x (finding.depFix).
func TestNestedCopyOfADirectNameIsNotDirect(t *testing.T) {
	res := scanFixture(t, "npmnested")
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	got := map[string]inventory.DepInfo{}
	for _, c := range res.Components {
		got[c.Name+"@"+c.Version] = *c.Dep
	}
	root, nested := got["x@2.1.0"], got["x@1.0.0"]
	if !root.Direct || !root.DirectKnown || len(root.Chain) != 0 {
		t.Errorf("x 2.1.0 is the root entry, so direct with no chain: %+v", root)
	}
	if nested.Direct || !nested.DirectKnown || !nested.Dev || !reflect.DeepEqual(nested.Chain, []string{"devtool", "x"}) {
		t.Errorf("x 1.0.0 comes from devtool, so known indirect, dev, chain [devtool x]: %+v", nested)
	}
	// A dependency resolves the way Node finds it: devtool asks for x 1.0.0,
	// which is its own nested copy, so the root alone asks for x 2.1.0. The
	// two copies of y have the root and devtool as requirers together.
	if want := []inventory.Requirer{{Range: "^2.0.0", Root: true}}; !reflect.DeepEqual(root.Requirers, want) {
		t.Errorf("requirers of x 2.1.0 = %+v, want %+v", root.Requirers, want)
	}
	if want := []inventory.Requirer{{Name: "devtool", Version: "1.0.0", Range: "1.0.0"}}; !reflect.DeepEqual(nested.Requirers, want) {
		t.Errorf("requirers of x 1.0.0 = %+v, want %+v", nested.Requirers, want)
	}
	if want := []inventory.Requirer{{Range: "1.0.0", Root: true}, {Name: "devtool", Version: "1.0.0", Range: "1.0.0"}}; !reflect.DeepEqual(got["y@1.0.0"].Requirers, want) {
		t.Errorf("requirers of y 1.0.0 = %+v, want %+v", got["y@1.0.0"].Requirers, want)
	}
	// devtool has its own copy of y 1.0.0, the version the root lists, so
	// y 1.0.0 is still the root entry.
	if y := got["y@1.0.0"]; !y.Direct || !y.DirectKnown {
		t.Errorf("y 1.0.0 is a root entry even with a nested copy: %+v", y)
	}
}

// TestScanRecordsWhatTheFixCommandNeeds checks the two facts that pick a fix
// command and that only the scan can see. A pnpm lock file with more than
// one importer is a workspace, so its fix runs in every member, and a plain
// one is not. A Pipfile name that is only under [dev-packages] is in its dev
// section, even when a runtime package needs it: werkzeug comes with flask,
// so Pipfile.lock has it in "default" and Dev stays false, yet pipenv must
// keep it under [dev-packages].
func TestScanRecordsWhatTheFixCommandNeeds(t *testing.T) {
	tests := []struct {
		fixture, pkg              string
		wantWorkspace, wantDevSec bool
		wantDev                   bool
	}{
		{"pnpmworkspace", "left-pad", true, false, false},
		{"pnpm9", "left-pad", false, false, false},
		// pnpm reads pnpm-workspace.yaml and not the "workspaces" field of
		// package.json, so one importer is no workspace whatever the field says.
		{"pnpmworkspacefield", "left-pad", false, false, false},
		{"pipenvdev", "werkzeug", false, true, false},
		{"pipenvdev", "pytest", false, true, true},
		{"pipenvdev", "flask", false, false, false},
		{"pipenvdev", "requests", false, false, false}, // in both sections
	}
	for _, tt := range tests {
		t.Run(tt.fixture+" "+tt.pkg, func(t *testing.T) {
			res := scanFixture(t, tt.fixture)
			if len(res.Errors) != 0 {
				t.Fatalf("errors: %v", res.Errors)
			}
			d := find(t, res, tt.pkg).Dep
			if d.Workspace != tt.wantWorkspace || d.DevSection != tt.wantDevSec || d.Dev != tt.wantDev {
				t.Errorf("workspace %v, dev section %v, dev %v; want %v, %v, %v",
					d.Workspace, d.DevSection, d.Dev, tt.wantWorkspace, tt.wantDevSec, tt.wantDev)
			}
		})
	}
}

// TestAPnpmImporterMakesItsPackagesDirect checks ruling R435: a pnpm lock
// file lists every importer in full, so a package version that an importer
// lists is direct and known, with the manifest of the first importer (the
// root first, then the others in sorted order), and a version that no
// importer lists is known not direct. The lock file decides even with no
// package.json next to it. A lock file with no importers keeps the names of
// package.json.
func TestAPnpmImporterMakesItsPackagesDirect(t *testing.T) {
	tests := []struct {
		name, fixture, id string
		direct, known     bool
		manifest          string
	}{
		{"a member's package in a workspace", "pnpmworkspace", "left-pad@1.3.0", true, true, "packages/web/package.json"},
		{"another version of a root name that only a parent brings in", "pnpmshared", "semver@5.7.2", false, true, ""},
		{"listed by the root and a member gives the root manifest", "pnpmimporters", "bar@2.0.0", true, true, "package.json"},
		{"listed by two members gives the first in sorted order", "pnpmimporters", "foo@1.0.0", true, true, "packages/a/package.json"},
		{"a version that no importer lists", "pnpmimporters", "foo@2.0.0", false, true, ""},
		{"a version with a peer suffix in the importer", "pnpmimporters", "qux@3.0.0", true, true, "packages/b/package.json"},
		{"a version 5 importer with a peer suffix", "pnpm5workspace", "react-dom@18.0.0", true, true, "packages/app/package.json"},
		{"a version 5 alias names the real package", "pnpm5workspace", "lodash@4.17.21", true, true, "packages/app/package.json"},
		{"an importer outside the lock folder gives no manifest", "pnpmimporters", "zed@1.0.0", true, true, ""},
		{"a lock file with no importers uses package.json", "pnpm5single", "left-pad@1.3.0", true, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := scanFixture(t, tt.fixture)
			if len(res.Errors) != 0 {
				t.Fatalf("errors: %v", res.Errors)
			}
			var got *inventory.DepInfo
			for _, c := range res.Components {
				if c.Name+"@"+c.Version == tt.id {
					got = c.Dep
				}
			}
			if got == nil {
				t.Fatalf("no component %s in %v", tt.id, componentNames(res))
			}
			if got.Direct != tt.direct || got.DirectKnown != tt.known || got.Manifest != tt.manifest {
				t.Errorf("direct %v, known %v, manifest %q; want %v, %v, %q",
					got.Direct, got.DirectKnown, got.Manifest, tt.direct, tt.known, tt.manifest)
			}
		})
	}
}

// TestAPackageKeepsTheFoldersWhereNpmPutsItsCopies checks that the lock file
// keys reach the component when they say more than node_modules/<name>: a
// nested copy lives under its parent, and a version that has two copies lives
// in both. The engine looks at these folders to see whether npm installed a
// malicious package (ruling R177). The usual top-level copy has its key too,
// because an empty list means that the keys are not known.
func TestAPackageKeepsTheFoldersWhereNpmPutsItsCopies(t *testing.T) {
	res := scanFixture(t, "npmnested")
	got := map[string][]string{}
	for _, c := range res.Components {
		got[c.Name+"@"+c.Version] = c.Dep.LockKeys
	}
	want := map[string][]string{
		"x@1.0.0":       {"node_modules/devtool/node_modules/x"},
		"x@2.1.0":       {"node_modules/x"},
		"y@1.0.0":       {"node_modules/devtool/node_modules/y", "node_modules/y"},
		"devtool@1.0.0": {"node_modules/devtool"},
	}
	for id, w := range want {
		if !reflect.DeepEqual(got[id], w) {
			t.Errorf("lock keys of %s = %v, want %v", id, got[id], w)
		}
	}
}

// TestALockFileWithNoPackagesMapGivesNoFolders checks doubt-means-not-sure for
// a lockfileVersion 1 file: its nested copies sit under their parents, so no
// folder can be guessed from the name, and the engine must read an empty list
// as "not known". An unreadable lock file gives the same empty list.
func TestALockFileWithNoPackagesMapGivesNoFolders(t *testing.T) {
	res := scanFixture(t, "privnpm1")
	if len(res.Components) == 0 {
		t.Fatalf("no components from the version 1 lock file: %+v", res.Errors)
	}
	for _, c := range res.Components {
		if len(c.Dep.LockKeys) != 0 {
			t.Errorf("%s has lock keys %v, want none for a lockfileVersion 1 file", c.Name, c.Dep.LockKeys)
		}
	}
	if _, _, keys, _ := npmLockInfo([]byte("{not json")); len(keys) != 0 {
		t.Errorf("keys of an unreadable lock file = %v, want none", keys)
	}
}

// TestTheWatchNamesMatchEveryNameTheScanReads checks that the app, which
// watches the chosen folders for these names, never misses a file that the
// scan reads or lists as not checked, and that a glob matches nothing else
// but a manifest that the scan reads next to a lock file. The globs use only
// `*`, so that Go's path.Match and the fnmatch of macOS agree.
func TestTheWatchNamesMatchEveryNameTheScanReads(t *testing.T) {
	globs := WatchNames()
	for _, g := range globs {
		if strings.ContainsAny(g, `?[]\`) {
			t.Errorf("glob %q holds a character other than `*` that a pattern can mean", g)
		}
	}
	// scanKnows is the scan's own rule: a format that reads the name, or a
	// lock file that it lists as not checked.
	scanKnows := func(name string) bool {
		for _, f := range formatSpecs {
			if f.match(name) {
				return true
			}
		}
		return unsupportedLockFiles[name] || unreadLockFiles[name]
	}
	tests := []struct {
		name     string
		manifest bool // a name that the scan reads next to a lock file
	}{
		{name: "package-lock.json"},
		{name: "npm-shrinkwrap.json"},
		{name: "yarn.lock"},
		{name: "pnpm-lock.yaml"},
		{name: "requirements.txt"},
		{name: "dev-requirements.txt"},
		{name: "requirements-dev.txt"},
		{name: "poetry.lock"},
		{name: "uv.lock"},
		{name: "Pipfile.lock"},
		{name: "go.mod"},
		{name: "Cargo.lock"},
		{name: "Gemfile.lock"},
		{name: "composer.lock"},
		{name: "pom.xml"},
		{name: "gradle.lockfile"},
		{name: "buildscript-gradle.lockfile"},
		{name: "bun.lock"},
		{name: "bun.lockb"},
		{name: "package.json", manifest: true},
		{name: "pyproject.toml", manifest: true},
		{name: "Pipfile", manifest: true},
		{name: "README.md"},
		{name: "go.sum"},
		{name: "main.go"},
		{name: "requirements.md"},
		{name: "package-lock.json.bak"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matched := slices.ContainsFunc(globs, func(g string) bool {
				ok, err := path.Match(g, tt.name)
				if err != nil {
					t.Fatalf("glob %q: %v", g, err)
				}
				return ok
			})
			switch {
			case scanKnows(tt.name) && !matched:
				t.Errorf("the scan reads %q but no glob matches it", tt.name)
			case !scanKnows(tt.name) && matched && !tt.manifest:
				t.Errorf("a glob matches %q, which the scan neither reads nor lists", tt.name)
			case !scanKnows(tt.name) && !matched && tt.manifest:
				t.Errorf("the manifest %q is read next to a lock file but no glob matches it", tt.name)
			}
		})
	}
}

// TestAPnpmPackageNamesWhoRequiresIt checks that a pnpm lock file gives the
// parents of each package from its snapshots, with the peer suffix of the
// parent cut, the importers as the root with their specifier, and no range
// for a parent (the lock file has none, so "" means not known). An alias
// gets a range that no version range reader takes, so the range of the
// real name is never read for it.
func TestAPnpmPackageNamesWhoRequiresIt(t *testing.T) {
	tests := []struct {
		name, id string
		want     []inventory.Requirer
	}{
		{"a package under one parent", "detect-libc@2.0.3", []inventory.Requirer{{Name: "node-gyp", Version: "11.0.0"}}},
		{"a parent with a peer suffix is named without it", "scheduler@0.23.2", []inventory.Requirer{{Name: "react-dom", Version: "18.3.1"}}},
		{"a root entry and a parent", "ms@2.1.3", []inventory.Requirer{{Root: true, Range: "^2.1.3"}, {Name: "cacache", Version: "19.0.1"}}},
		{"an alias has no range of the real name", "strip-ansi@6.0.1", []inventory.Requirer{{Name: "wrap-ansi", Version: "8.1.0", Range: "npm:strip-ansi@6.0.1"}}},
		{"the same name at another version has its own parents", "tar@7.4.3", []inventory.Requirer{{Name: "cacache", Version: "19.0.1"}}},
	}
	res := scanFixture(t, "pnpmparents")
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := depOf(t, res, tt.id).Requirers
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("requirers of %s = %+v, want %+v", tt.id, got, tt.want)
			}
		})
	}
}

// TestAPnpmPackageHasTheChainAndTheNameFactThatItsCommandNeeds checks the
// chain (so the plan can say "via"), that a version that an importer lists has
// none, and NameDirect: a name that any importer lists splits the refresh
// command, also for a copy that only a parent brings in (agent dry run 3, P3).
func TestAPnpmPackageHasTheChainAndTheNameFactThatItsCommandNeeds(t *testing.T) {
	tests := []struct {
		id         string
		chain      []string
		nameDirect bool
		direct     bool
	}{
		{"detect-libc@2.0.3", []string{"node-gyp", "detect-libc"}, false, false},
		{"tar@7.4.3", []string{"node-gyp", "cacache", "tar"}, true, false},
		{"tar@6.2.0", nil, true, true},
		{"ms@2.1.3", nil, true, true},
		{"scheduler@0.23.2", []string{"react-dom", "scheduler"}, false, false},
	}
	res := scanFixture(t, "pnpmparents")
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			d := depOf(t, res, tt.id)
			if !reflect.DeepEqual(d.Chain, tt.chain) || d.NameDirect != tt.nameDirect || d.Direct != tt.direct {
				t.Errorf("chain %v, name direct %v, direct %v; want %v, %v, %v",
					d.Chain, d.NameDirect, d.Direct, tt.chain, tt.nameDirect, tt.direct)
			}
		})
	}
}

// TestAPnpmLockFileOverridesReachTheirPackages checks that the "overrides"
// map of a pnpm lock file (where pnpm records the overrides of
// pnpm-workspace.yaml and of package.json) gives each package the entries
// whose key names it, the ranged keys first and then the plain name, and
// leaves out a parent selector and a value over 256 bytes. Which entry applies
// is decided later, with the installed version and the fix (harness dry run 2,
// P2).
func TestAPnpmLockFileOverridesReachTheirPackages(t *testing.T) {
	res := scanFixture(t, "pnpmoverrides")
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	tests := []struct {
		id   string
		want []inventory.Override
	}{
		{"left-pad@1.3.0", []inventory.Override{{Value: "^1.0.0"}}},
		{"foo@1.5.0", []inventory.Override{{Range: ">=1.0.0 <2", Value: "1.9.0"}}},
		{"bar@2.0.0", []inventory.Override{{Range: ">=3", Value: "3.1.0"}}},
		{"ms@2.1.3", []inventory.Override{{Range: "^1", Value: "1.0.1"}, {Value: "^2.0.0"}}},
		{"zed@1.0.0", nil},
		{"@acme/pkg@2.0.0", []inventory.Override{{Value: "^2.0.0"}}},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if got := depOf(t, res, tt.id).Overrides; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("overrides of %s = %+v, want %+v", tt.id, got, tt.want)
			}
		})
	}
}

// TestAParentSelectorIsNotARange checks that an override key with a parent
// ("a>b") is told from a key whose range holds ">", such as the rows that
// Flare writes in its own override snippet (ruling R460): the first never
// applies to a package by its name, the second does.
func TestAParentSelectorIsNotARange(t *testing.T) {
	tests := []struct {
		key  string
		want bool
	}{
		{"a>b", true},
		{"@scope/a>b", true},
		{"a@1.0.0>b", true},
		{"a>b@>=2", true},
		{"a", false},
		{"@scope/a@^1", false},
		{"a@>=1.0.0 <2", false},
		{"a@>1.0.0", false},
		{"a@<1 || >2", false},
	}
	for _, tt := range tests {
		if got := hasParentSelector(tt.key); got != tt.want {
			t.Errorf("hasParentSelector(%q) = %v, want %v", tt.key, got, tt.want)
		}
	}
}

func depOf(t *testing.T, res Result, id string) inventory.DepInfo {
	t.Helper()
	for _, c := range res.Components {
		if c.Name+"@"+c.Version == id {
			return *c.Dep
		}
	}
	t.Fatalf("no component %s in %v", id, componentNames(res))
	return inventory.DepInfo{}
}
