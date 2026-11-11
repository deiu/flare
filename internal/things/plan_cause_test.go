package things

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// TestTheRaiseNoteIsOwnedByTheModuleThatNeedsTheRaise checks the short plan
// form: the note "a needs b v1.3.0, so Flare moves b to v1.3.0" explains the
// go get command that names b, and the short form cuts a note only when
// none of its owners stays. With only b as the owner the note went when b was
// a list package, and the command that needs it stayed.
func TestTheRaiseNoteIsOwnedByTheModuleThatNeedsTheRaise(t *testing.T) {
	const repo = "/r/app"
	raised := func(f *finding.Finding) {
		bump("v1.3.0")(f)
		f.Fix.NeededBy, f.Fix.NeededByVersion = "example.com/a", "v1.2.0"
	}
	owners := func(s PlanStep) []string {
		for i, n := range s.Notes {
			if strings.Contains(n, "needs") && strings.Contains(n, "v1.3.0") {
				// A step with no owned note has no owner lists at all.
				if i >= len(s.NotePackages) {
					return nil
				}
				return s.NotePackages[i]
			}
		}
		t.Fatalf("notes = %q, want the raise note", s.Notes)
		return nil
	}
	t.Run("the cause is a row of the step", func(t *testing.T) {
		s := stepOf(t, planOf(t,
			fnd(dep(repo, "go.mod", "example.com/b", "v1.0.0", direct), "GO-1", feed.SeverityMedium, raised),
			fnd(dep(repo, "go.mod", "example.com/a", "v1.0.0", direct), "GO-2", feed.SeverityCritical, bump("v1.2.0")),
		)[0], StepUpdate)
		got := owners(s)
		if !slices.Contains(got, "example.com/b") || !slices.Contains(got, "example.com/a") {
			t.Errorf("owners = %q, want the raised module and the module that needs it", got)
		}
	})
	t.Run("the cause is not a row of the step, so the note is general", func(t *testing.T) {
		s := stepOf(t, planOf(t,
			fnd(dep(repo, "go.mod", "example.com/b", "v1.0.0", direct), "GO-1", feed.SeverityMedium, raised),
		)[0], StepUpdate)
		if got := owners(s); len(got) != 0 {
			t.Errorf("owners = %q, want none, because the cause is in no row of the step", got)
		}
	})
}

// TestAHolderThatARemoveStepRemovesGetsNoRefresh checks ruling R646: a plan
// must not say to remove a package and also to update it.
func TestAHolderThatARemoveStepRemovesGetsNoRefresh(t *testing.T) {
	const repo = "/r/app"
	d := inventory.DepInfo{DirectKnown: true, Chain: []string{"framework-core", "shortid"},
		Requirers: []inventory.Requirer{{Name: "framework-core", Version: "2.0.0", Range: "1.0.0"}}}
	folder := planOf(t,
		fnd(dep(repo, "package-lock.json", "shortid", "1.0.0", d), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
		fnd(dep(repo, "package-lock.json", "framework-core", "2.0.0", direct), "MAL-1", feed.SeverityCritical, malicious),
	)[0]
	for _, s := range folder.Steps {
		for _, c := range s.Commands {
			if strings.Contains(c, "framework-core") {
				t.Errorf("step %s has the command %q for a package that the plan removes", s.Kind, c)
			}
		}
	}
	_ = stepOf(t, folder, StepRemove)
}

// TestAPnpmStepWithThreeCommandsDoesNotSayBoth checks that the note of the
// split is true for any number of commands: two holders that Flare knows
// nothing about each get a command of their own, next to the indirect one.
func TestAPnpmStepWithThreeCommandsDoesNotSayBoth(t *testing.T) {
	const repo = "/r/app"
	held := func(name, holder string) finding.Finding {
		d := inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"top", holder, name},
			Requirers: []inventory.Requirer{{Name: holder, Version: "2.0.0", Range: "1.0.0"}}}
		return fnd(dep(repo, "pnpm-lock.yaml", name, "1.0.0", d), "CVE-"+name, feed.SeverityHigh, bump("1.0.5"))
	}
	free := fnd(dep(repo, "pnpm-lock.yaml", "free", "1.0.0", inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"top", "free"}}),
		"CVE-3", feed.SeverityHigh, bump("1.0.5"))
	s := stepOf(t, planOf(t, held("held-a", "holder-a"), held("held-b", "holder-b"), free)[0], StepRefresh)
	if len(s.Commands) != 3 {
		t.Fatalf("commands = %q, want three", s.Commands)
	}
	if !slices.Contains(s.Notes, PnpmSplitNote) || strings.Contains(PnpmSplitNote, "both") {
		t.Errorf("notes = %q, want the note of the split, and it must not name two commands", s.Notes)
	}
}
