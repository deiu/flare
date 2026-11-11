package lockfiles

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// TestPnpmPeerOnlyNamesThePackagesThatPnpmInstalledAsPeers checks agent dry
// run 2, P13 (ruling R656) on lock files in the form that pnpm 10.16.1 wrote
// for a probe with made-up packages: a package is an auto-installed peer only
// when the setting is on, no importer lists its name, and each snapshot that
// lists it has it as a peer dependency that is not optional. Any other shape
// gives nothing, because an override moves a plain dependency.
func TestPnpmPeerOnlyNamesThePackagesThatPnpmInstalledAsPeers(t *testing.T) {
	lock := func(auto, importer, packages, snapshots string) []byte {
		return []byte("lockfileVersion: '9.0'\n\nsettings:\n  autoInstallPeers: " + auto + "\n\n" +
			"importers:\n  .:\n    dependencies:\n" + importer +
			"\npackages:\n" + packages + "\nsnapshots:\n" + snapshots)
	}
	widget := "      widget:\n        specifier: 1.0.0\n        version: 1.0.0(swiper@11.2.10)\n"
	widgetPkg := "  swiper@11.2.10:\n    resolution: {integrity: x}\n\n  widget@1.0.0:\n    resolution: {integrity: x}\n    peerDependencies:\n      swiper: ^11.0.0\n"
	widgetSnap := "  swiper@11.2.10: {}\n\n  widget@1.0.0(swiper@11.2.10):\n    dependencies:\n      swiper: 11.2.10\n"
	want := map[string][]string{"swiper@11.2.10": {"widget@1.0.0"}}
	tests := []struct {
		name string
		lock []byte
		want map[string][]string
	}{
		{"a peer that only a parent asks for", lock("true", widget, widgetPkg, widgetSnap), want},
		{"the setting is off", lock("false", widget, widgetPkg, widgetSnap), nil},
		{"an importer lists the name", lock("true", widget+"      swiper:\n        specifier: ^11.0.0\n        version: 11.2.10\n", widgetPkg, widgetSnap), nil},
		{"another snapshot lists it as a plain dependency", lock("true", widget,
			widgetPkg+"\n  other@1.0.0:\n    resolution: {integrity: x}\n",
			widgetSnap+"\n  other@1.0.0:\n    dependencies:\n      swiper: 11.2.10\n"), nil},
		{"an optional peer", lock("true", widget,
			widgetPkg+"    peerDependenciesMeta:\n      swiper:\n        optional: true\n", widgetSnap), nil},
		{"an alias", lock("true", widget, widgetPkg,
			strings.Replace(widgetSnap, "swiper: 11.2.10", "swiper: swiper-fork@1.0.0", 1)), nil},
		{"a peer with a peer suffix of its own", lock("true", widget, widgetPkg,
			strings.Replace(widgetSnap, "swiper: 11.2.10", "swiper: 11.2.10(dom@1.0.0)", 1)), want},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, count := pnpmImporters(tt.lock)
			if count != 1 {
				t.Fatalf("the test lock file has %d importers, want 1", count)
			}
			_, _, names := pnpmGraph(tt.lock)
			if got := pnpmPeerOnly(tt.lock, names); !reflect.DeepEqual(got, tt.want) && len(got)+len(tt.want) > 0 {
				t.Errorf("pnpmPeerOnly = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestALinkedWorktreeLockFileCarriesItsBranchAndANewBranchReadsItAgain
// checks agent dry run 2, P6 (ruling R654) in the scan: a lock file in a
// linked worktree has the branch of that worktree in its location, the main
// tree has none, and a checkout of another branch, with the same bytes,
// changes the fingerprint, else the cache would bring back the old branch.
func TestALinkedWorktreeLockFileCarriesItsBranchAndANewBranchReadsItAgain(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	admin := filepath.Join(top, "main", ".git", "worktrees", "wt")
	tree := filepath.Join(top, "trees", "wt")
	for _, d := range []string{admin, tree} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mod, err := os.ReadFile(filepath.Join("testdata", "gomod", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join(top, "main"), tree} {
		if err := os.WriteFile(filepath.Join(d, "go.mod"), mod, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+admin+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scan := func(dir, head string) Result {
		if head != "" {
			if err := os.WriteFile(filepath.Join(admin, "HEAD"), []byte(head), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		res, err := Scan(context.Background(), inventory.ResolveFolders([]string{dir}), nil)
		if err != nil || len(res.Components) == 0 || len(res.Inputs) != 1 {
			t.Fatalf("scan of %s: %v, %d components, %d inputs", dir, err, len(res.Components), len(res.Inputs))
		}
		return res
	}
	a := scan(tree, "ref: refs/heads/feature/a\n")
	if loc := a.Components[0].Location; loc.Branch != "feature/a" || loc.Group != filepath.Join(top, "main") {
		t.Errorf("worktree location: branch %q, group %q", loc.Branch, loc.Group)
	}
	det := scan(tree, "0123456789abcdef0123456789abcdef01234567\n")
	if loc := det.Components[0].Location; loc.Branch != "" || !loc.Detached || det.Inputs[0].Fingerprint == a.Inputs[0].Fingerprint {
		t.Errorf("detached HEAD: branch %q, detached %v, or the fingerprint did not change", loc.Branch, loc.Detached)
	}
	odd := scan(tree, "garbage\n")
	if loc := odd.Components[0].Location; loc.Branch != "" || loc.Detached {
		t.Errorf("unreadable HEAD: branch %q, detached %v; want neither", loc.Branch, loc.Detached)
	}
	b := scan(tree, "ref: refs/heads/feature/b\n")
	if b.Components[0].Location.Branch != "feature/b" || a.Inputs[0].Fingerprint == b.Inputs[0].Fingerprint {
		t.Error("a new branch must give a new branch and a new fingerprint")
	}
	if loc := scan(filepath.Join(top, "main"), "").Components[0].Location; loc.Branch != "" {
		t.Errorf("the main tree has the branch %q", loc.Branch)
	}
}
