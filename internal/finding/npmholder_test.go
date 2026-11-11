package finding

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// heldPackage is shortid 1.0.0 in an npm lock file, held by the given
// requirers, with the given chain.
func heldPackage(chain []string, requirers ...inventory.Requirer) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: "shortid", Version: "1.0.0",
		Dep: &inventory.DepInfo{LockFile: "package-lock.json", DirectKnown: true, Chain: chain, Requirers: requirers},
	}
}

// TestAHeldPackageNamesTheRefreshOfItsHolderAsTheFirstThingToRun checks harness
// dry run 2, P4 (ruling R646): when a holder has a name that npm accepts, the
// fix gives its refresh inside its own range as a thing to run first, and the
// note points to that command in place of "Flare cannot see which version
// allows it". The root and an odd name give no such command.
func TestAHeldPackageNamesTheRefreshOfItsHolderAsTheFirstThingToRun(t *testing.T) {
	parent := inventory.Requirer{Name: "framework-core", Version: "2.0.0", Range: "1.0.0"}
	t.Run("a holder with a safe name", func(t *testing.T) {
		p := FixOfDep(heldPackage([]string{"top", "framework-core", "shortid"}, parent), "shortid", "1.0.5")
		if !p.Pinned || p.Command != "" {
			t.Fatalf("fix = %+v, want a held package with no command", p)
		}
		if want := []Holder{{Name: "framework-core", Command: "npm update 'framework-core'"}}; !slices.Equal(p.TryFirst, want) {
			t.Errorf("TryFirst = %+v, want %+v", p.TryFirst, want)
		}
		note := strings.Join(p.Notes, "\n")
		if !strings.Contains(note, "npm update 'framework-core'") || strings.Contains(note, "cannot see which") {
			t.Errorf("note = %q, want the command in place of the words that Flare cannot see", note)
		}
	})
	t.Run("a direct holder is marked direct", func(t *testing.T) {
		p := FixOfDep(heldPackage([]string{"framework-core", "shortid"}, parent), "shortid", "1.0.5")
		if len(p.TryFirst) != 1 || !p.TryFirst[0].Direct {
			t.Errorf("TryFirst = %+v, want one direct holder", p.TryFirst)
		}
	})
	t.Run("the root has no refresh", func(t *testing.T) {
		p := FixOfDep(heldPackage(nil, inventory.Requirer{Range: "1.0.0", Root: true}), "shortid", "1.0.5")
		if !p.Pinned || len(p.TryFirst) != 0 {
			t.Errorf("fix = %+v, want a held package and no holder to refresh", p)
		}
	})
	t.Run("a name that npm does not accept has no command and keeps the words", func(t *testing.T) {
		bad := inventory.Requirer{Name: "x'; rm -rf ~; '", Version: "2.0.0", Range: "1.0.0"}
		p := FixOfDep(heldPackage([]string{"top", "shortid"}, bad), "shortid", "1.0.5")
		if len(p.TryFirst) != 0 || !strings.Contains(strings.Join(p.Notes, "\n"), "Flare cannot see which") {
			t.Errorf("fix = %+v, want no command and the old words", p)
		}
	})
}

// TestALockstepHolderIsFoundOnlyForTheExactPin checks the test of ruling R645
// that the plan builds on: the holder is a direct dependency, and its version
// and its range both equal the installed version of the held package.
func TestALockstepHolderIsFoundOnlyForTheExactPin(t *testing.T) {
	for _, tt := range []struct {
		name  string
		chain []string
		r     inventory.Requirer
		want  bool
	}{
		{"an exact pin to its own version", []string{"framework-core", "shortid"}, inventory.Requirer{Name: "framework-core", Version: "1.0.0", Range: "1.0.0"}, true},
		{"a holder of another version", []string{"framework-core", "shortid"}, inventory.Requirer{Name: "framework-core", Version: "2.0.0", Range: "1.0.0"}, false},
		{"a holder that is not direct", []string{"top", "framework-core", "shortid"}, inventory.Requirer{Name: "framework-core", Version: "1.0.0", Range: "1.0.0"}, false},
		{"a range", []string{"framework-core", "shortid"}, inventory.Requirer{Name: "framework-core", Version: "1.0.0", Range: "^1.0.0"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := FixOfDep(heldPackage(tt.chain, tt.r), "shortid", "1.0.5")
			if tt.name == "a range" {
				// ^1.0.0 allows 1.0.5, so the package is not held at all.
				if p.Pinned {
					t.Fatalf("fix = %+v, want a package that its parent does not hold", p)
				}
				return
			}
			if p.Lockstep != tt.want {
				t.Errorf("Lockstep = %v, want %v", p.Lockstep, tt.want)
			}
		})
	}
}
