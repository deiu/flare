package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// writeParent writes the package.json of the parent that pnpm keeps under
// node_modules/.pnpm of folder, in the folder named dir.
func writeParent(t *testing.T, folder, dir, name, body string) {
	t.Helper()
	p := filepath.Join(folder, "node_modules", ".pnpm", dir, "node_modules", filepath.FromSlash(name))
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "package.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func pnpmMatch(folder, name string, parent inventory.Requirer) match.Match {
	return match.Match{Component: inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: "1.2.0",
		Location: inventory.Location{Path: filepath.Join(folder, "pnpm-lock.yaml")},
		Dep: &inventory.DepInfo{LockFile: "pnpm-lock.yaml", DirectKnown: true,
			Requirers: []inventory.Requirer{{Root: true, Range: "^1"}, parent}},
	}}
}

// TestTheRangeOfAPnpmParentIsReadFromItsPackageJSON checks that the engine
// fills the range of a parent from the package.json that pnpm keeps on disk,
// for the folder names pnpm makes (a scoped name with "+", a peer suffix), and
// leaves it unknown when the file is missing, too big, or lacks the child, so
// that the refresh command stays (doubt-means-not-sure). The range must come
// from the disk on every scan and never change the DepInfo that the scan
// cache shares.
func TestTheRangeOfAPnpmParentIsReadFromItsPackageJSON(t *testing.T) {
	deps := func(child, rng string) string { return `{"dependencies":{"` + child + `":"` + rng + `"}}` }
	tests := []struct {
		name   string
		setup  func(t *testing.T, folder string)
		parent inventory.Requirer
		want   string
	}{
		{"an exact pin", func(t *testing.T, f string) { writeParent(t, f, "mkdirp@0.5.1", "mkdirp", deps("minimist", "0.0.8")) },
			inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, "0.0.8"},
		{"a scoped parent", func(t *testing.T, f string) {
			writeParent(t, f, "@vitest+mocker@4.0.9", "@vitest/mocker", deps("minimist", "^1.2.0"))
		}, inventory.Requirer{Name: "@vitest/mocker", Version: "4.0.9"}, "^1.2.0"},
		{"a parent with a peer suffix in its folder", func(t *testing.T, f string) {
			writeParent(t, f, "mkdirp@0.5.1_react@18.3.1", "mkdirp", deps("minimist", "~0.0.8"))
		}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, "~0.0.8"},
		{"an optional dependency", func(t *testing.T, f string) {
			writeParent(t, f, "mkdirp@0.5.1", "mkdirp", `{"optionalDependencies":{"minimist":"0.0.8"}}`)
		}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, "0.0.8"},
		{"an empty range means any version", func(t *testing.T, f string) { writeParent(t, f, "mkdirp@0.5.1", "mkdirp", deps("minimist", "")) },
			inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, "*"},
		{"no node_modules", func(t *testing.T, f string) {}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, ""},
		{"a parent that does not list the child", func(t *testing.T, f string) {
			writeParent(t, f, "mkdirp@0.5.1", "mkdirp", deps("other", "1.0.0"))
		}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, ""},
		{"a package.json that is too big", func(t *testing.T, f string) {
			writeParent(t, f, "mkdirp@0.5.1", "mkdirp", `{"description":"`+strings.Repeat("x", maxParentManifest)+`","dependencies":{"minimist":"0.0.8"}}`)
		}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, ""},
		{"a range with a control character", func(t *testing.T, f string) {
			writeParent(t, f, "mkdirp@0.5.1", "mkdirp", `{"dependencies":{"minimist":"0.0.8\u0007"}}`)
		}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}, ""},
		{"a parent name that leaves the folder", func(t *testing.T, f string) {
			// The path of this parent, joined as it stands, ends at ".pnpm/x".
			p := filepath.Join(f, "node_modules", ".pnpm", "x")
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(p, "package.json"), []byte(deps("minimist", "0.0.8")), 0o600); err != nil {
				t.Fatal(err)
			}
		}, inventory.Requirer{Name: "../../x", Version: "1.0.0"}, ""},
		{"a range that the lock file wrote for an alias is kept", func(t *testing.T, f string) {
			writeParent(t, f, "mkdirp@0.5.1", "mkdirp", deps("minimist", "0.0.8"))
		}, inventory.Requirer{Name: "mkdirp", Version: "0.5.1", Range: "npm:minimist@1.2.0"}, "npm:minimist@1.2.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			folder := t.TempDir()
			tt.setup(t, folder)
			m := pnpmMatch(folder, "minimist", tt.parent)
			shared := m.Component.Dep
			ms := []match.Match{m}
			applyParentRanges(ms)
			if got := ms[0].Component.Dep.Requirers[1].Range; got != tt.want {
				t.Errorf("range = %q, want %q", got, tt.want)
			}
			if shared.Requirers[1].Range != tt.parent.Range {
				t.Errorf("the DepInfo of the scan cache was changed: %+v", shared.Requirers)
			}
			if got := ms[0].Component.Dep.Requirers[0]; !got.Root || got.Range != "^1" {
				t.Errorf("the root entry changed: %+v", got)
			}
		})
	}
}

// TestADirectPnpmPackageAndANonPnpmPackageReadNoParentFile checks that only
// an indirect pnpm package looks at node_modules: a direct one has its range
// in package.json already, and the other lock files have their own rules.
func TestADirectPnpmPackageAndANonPnpmPackageReadNoParentFile(t *testing.T) {
	folder := t.TempDir()
	writeParent(t, folder, "mkdirp@0.5.1", "mkdirp", `{"dependencies":{"minimist":"0.0.8"}}`)
	parent := inventory.Requirer{Name: "mkdirp", Version: "0.5.1"}
	direct := pnpmMatch(folder, "minimist", parent)
	direct.Component.Dep.Direct = true
	npm := pnpmMatch(folder, "minimist", parent)
	npm.Component.Dep.LockFile = "package-lock.json"
	npm.Component.Location.Path = filepath.Join(folder, "package-lock.json")
	ms := []match.Match{direct, npm}
	applyParentRanges(ms)
	for i, m := range ms {
		if got := m.Component.Dep.Requirers[1].Range; got != "" {
			t.Errorf("match %d got the range %q, want none", i, got)
		}
	}
}
