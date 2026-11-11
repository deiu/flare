package things

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// TestAHolderThatPinsAPackageToItsOwnVersionIsMovedToTheFixOfThePackage
// checks agent dry run 4, P3 (ruling R645): test-runner asks for exactly its
// own version of test-runner-mock, so a step that moves test-runner to a
// version below the fix of the mock leaves the mock with its flaw. The plan
// raises the target of the holder to the fix of the mock, in the update step
// or in the major step, and the mock needs no step of its own.
func TestAHolderThatPinsAPackageToItsOwnVersionIsMovedToTheFixOfThePackage(t *testing.T) {
	const repo = "/r/app"
	pin := inventory.Requirer{Name: "test-runner", Version: "1.0.0", Range: "1.0.0"}
	mock := func(fix func(*finding.Finding), requirers ...inventory.Requirer) finding.Finding {
		d := via("test-runner", "test-runner-mock")
		d.Requirers = requirers
		return fnd(dep(repo, "package-lock.json", "test-runner-mock", "1.0.0", d), "CVE-2", feed.SeverityHigh, fix)
	}
	runner := func(fix func(*finding.Finding)) finding.Finding {
		return fnd(dep(repo, "package-lock.json", "test-runner", "1.0.0", direct), "CVE-1", feed.SeverityHigh, fix)
	}
	t.Run("the update step moves the holder to the fix of the package", func(t *testing.T) {
		folder := planOf(t, runner(bump("1.0.5")), mock(bump("1.0.6"), pin))[0]
		s := stepOf(t, folder, StepUpdate)
		if want := []string{"npm install 'test-runner@1.0.6'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
		if !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "test-runner-mock") && strings.Contains(n, "1.0.5") }) {
			t.Errorf("notes = %q, want a note about test-runner-mock that names the old target 1.0.5", s.Notes)
		}
		if !slices.ContainsFunc(s.Packages, func(p PlanPackage) bool { return p.Name == "test-runner-mock" && p.To == "1.0.6" && !p.NoCommand }) {
			t.Errorf("packages = %+v, want test-runner-mock at 1.0.6 with no separate command", s.Packages)
		}
		for _, st := range folder.Steps {
			if st.Kind == StepRefresh {
				t.Errorf("plan has a refresh step %+v, want none: the move of the holder fixes the package", st)
			}
		}
	})
	t.Run("the major step moves the holder too", func(t *testing.T) {
		folder := planOf(t, runner(majorBump("2.0.5")), mock(bump("2.0.6"), pin))[0]
		s := stepOf(t, folder, StepMajor)
		if want := []string{"npm install 'test-runner@2.0.6'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("a holder that no step moves keeps its refresh step and its note", func(t *testing.T) {
		s := stepOf(t, planOf(t, mock(bump("1.0.6"), pin))[0], StepRefresh)
		if !s.Packages[0].NoCommand || !strings.Contains(strings.Join(s.Notes, "\n"), "asks for exactly") {
			t.Errorf("step = %+v, want the held package with the note about the exact pin", s)
		}
	})
	t.Run("a holder that already moves to the fix or above is left alone", func(t *testing.T) {
		s := stepOf(t, planOf(t, runner(bump("1.0.9")), mock(bump("1.0.6"), pin))[0], StepUpdate)
		if want := []string{"npm install 'test-runner@1.0.9'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("a second holder stops the move", func(t *testing.T) {
		other := inventory.Requirer{Name: "other", Version: "1.0.0", Range: "1.0.0"}
		s := stepOf(t, planOf(t, runner(bump("1.0.5")), mock(bump("1.0.6"), pin, other))[0], StepUpdate)
		if want := []string{"npm install 'test-runner@1.0.5'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("a fix in another major line than the target is not followed", func(t *testing.T) {
		s := stepOf(t, planOf(t, runner(bump("1.0.5")), mock(majorBump("2.0.0"), pin))[0], StepUpdate)
		if want := []string{"npm install 'test-runner@1.0.5'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("two held packages of one holder go with the highest fix", func(t *testing.T) {
		d := via("test-runner", "test-runner-spy")
		d.Requirers = []inventory.Requirer{pin}
		spy := fnd(dep(repo, "package-lock.json", "test-runner-spy", "1.0.0", d), "CVE-3", feed.SeverityHigh, bump("1.0.7"))
		s := stepOf(t, planOf(t, runner(bump("1.0.5")), mock(bump("1.0.6"), pin), spy)[0], StepUpdate)
		if want := []string{"npm install 'test-runner@1.0.7'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
}

// TestAHeldPackageGetsTheRefreshOfItsHolderAsACommand checks agent dry run 4,
// P4 (ruling R646): a newer holder inside its own range can allow the fix or
// drop the package, so the refresh step runs that update first, as a command.
// The root has no such command, and one command is never given twice.
func TestAHeldPackageGetsTheRefreshOfItsHolderAsACommand(t *testing.T) {
	const repo = "/r/app"
	held := func(lock string, workspace bool, chain []string, requirers ...inventory.Requirer) finding.Finding {
		d := inventory.DepInfo{DirectKnown: true, Workspace: workspace, Chain: chain, Requirers: requirers}
		return fnd(dep(repo, lock, "shortid", "1.0.0", d), "CVE-1", feed.SeverityHigh, bump("1.0.5"))
	}
	parent := inventory.Requirer{Name: "framework-core", Version: "2.0.0", Range: "1.0.0"}
	t.Run("npm gives the update of the holder", func(t *testing.T) {
		s := stepOf(t, planOf(t, held("package-lock.json", false, []string{"top", "framework-core", "shortid"}, parent))[0], StepRefresh)
		if want := []string{"npm update 'framework-core'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
		if !s.Packages[0].NoCommand || s.Override == "" {
			t.Errorf("step = %+v, want the held package still with no command of its own, and the override", s)
		}
	})
	t.Run("pnpm in a workspace keeps -r", func(t *testing.T) {
		s := stepOf(t, planOf(t, held("pnpm-lock.yaml", true, []string{"framework-core", "shortid"}, parent))[0], StepRefresh)
		if want := []string{"pnpm update -r 'framework-core'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("a holder that the step already refreshes is not added twice", func(t *testing.T) {
		d := via("top", "framework-core")
		fs := []finding.Finding{
			held("package-lock.json", false, []string{"top", "framework-core", "shortid"}, parent),
			fnd(dep(repo, "package-lock.json", "framework-core", "2.0.0", d), "CVE-2", feed.SeverityHigh, bump("2.0.4")),
		}
		s := stepOf(t, planOf(t, fs...)[0], StepRefresh)
		if want := []string{"npm update 'framework-core'"}; !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("the root gets no command", func(t *testing.T) {
		s := stepOf(t, planOf(t, held("package-lock.json", false, nil, inventory.Requirer{Range: "1.0.0", Root: true}))[0], StepRefresh)
		if len(s.Commands) != 0 {
			t.Errorf("commands = %q, want none for a range of package.json", s.Commands)
		}
	})
	t.Run("a name that npm does not accept gets no command", func(t *testing.T) {
		bad := inventory.Requirer{Name: "x'; rm -rf ~; '", Version: "2.0.0", Range: "1.0.0"}
		s := stepOf(t, planOf(t, held("package-lock.json", false, []string{"top", "shortid"}, bad))[0], StepRefresh)
		if len(s.Commands) != 0 {
			t.Errorf("commands = %q, want none for a name that is not safe in quotes", s.Commands)
		}
	})
}

// TestAnIndirectPackageFixedInAnotherMajorGetsTheOverrideInTheMajorStep
// checks agent dry run 4, P5 (ruling R647, which changes R619): the parents
// of shortid ask for an older major, so the major step has no command for
// it, but it gives the override row, with a key that covers the installed
// line, and a note that says to check how the parents use the package.
func TestAnIndirectPackageFixedInAnotherMajorGetsTheOverrideInTheMajorStep(t *testing.T) {
	const repo = "/r/app"
	for _, lock := range []string{"package-lock.json", "pnpm-lock.yaml"} {
		t.Run(lock, func(t *testing.T) {
			d := inventory.DepInfo{DirectKnown: true, Chain: []string{"framework-core", "shortid"},
				Requirers: []inventory.Requirer{{Name: "framework-core", Version: "2.0.0", Range: "^9.0.0"}}}
			s := stepOf(t, planOf(t, fnd(dep(repo, lock, "shortid", "9.0.1", d), "CVE-1", feed.SeverityHigh, majorBump("11.1.1")))[0], StepMajor)
			if len(s.Commands) != 0 || !s.Packages[0].NoCommand {
				t.Errorf("step = %+v, want no command for the other major", s)
			}
			if !strings.Contains(s.Override, `"shortid@>=9.0.1 <11.1.1": "11.1.1"`) {
				t.Errorf("override = %q, want the row of shortid with a range key", s.Override)
			}
			if !strings.Contains(strings.Join(s.Notes, "\n"), "older major") {
				t.Errorf("notes = %q, want the note that the parents ask for an older major", s.Notes)
			}
		})
	}
	t.Run("a package with a command has no override in the major step", func(t *testing.T) {
		s := stepOf(t, planOf(t, fnd(dep(repo, "package-lock.json", "left-pad", "1.0.0", direct), "CVE-1", feed.SeverityHigh, majorBump("2.0.0")))[0], StepMajor)
		if s.Override != "" {
			t.Errorf("override = %q, want none", s.Override)
		}
	})
}
