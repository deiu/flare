package things

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// TestAWorktreeFolderThatDoesNotFoldIsLabelledWithItsBranch checks agent dry
// run 2, P6 (ruling R654): a folder of a linked worktree whose steps differ
// from the main tree stays in the plan, with the worktree flag, its branch
// and one note. The branch is in the words only, and the remove command is
// given only for folders that are safe in single quotes. A worktree that
// folds into the main folder, and a main folder, get no label.
func TestAWorktreeFolderThatDoesNotFoldIsLabelledWithItsBranch(t *testing.T) {
	const main = "/r/app"
	inTree := func(tree, branch string, detached bool, ver, fix string) finding.Finding {
		c := dep(tree, "package-lock.json", "left-pad", ver, direct)
		c.Location.Group = main
		c.Location.Branch = branch
		c.Location.Detached = detached
		return fnd(c, "CVE-"+ver, feed.SeverityCritical, bump(fix))
	}
	mainFinding := fnd(dep(main, "package-lock.json", "left-pad", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1"))
	tests := []struct {
		name     string
		tree     string
		branch   string
		detached bool
		wantIn   []string
		wantNot  []string
	}{
		{"a branch", "/r/wt", "feature/x", false, []string{"on branch feature/x", "Fix it on that branch"}, []string{"cannot read"}},
		{"a detached head", "/r/wt", "", true, []string{"with no branch checked out"}, []string{"on branch", "cannot read"}},
		{"a branch that Flare cannot read", "/r/wt", "", false, []string{"Flare cannot read the branch"}, []string{"on branch", "no branch checked out"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The other fix makes the steps differ, so the worktree does not fold.
			plan := planOf(t, mainFinding, inTree(tt.tree, tt.branch, tt.detached, "1.0.0", "1.0.2"))
			if len(plan) != 2 {
				t.Fatalf("%d folders, want the main folder and the worktree", len(plan))
			}
			if plan[0].Worktree || plan[0].WorktreeBranch != "" || plan[0].WorktreeNote != "" {
				t.Errorf("the main folder is labelled: %+v", plan[0])
			}
			w := plan[1]
			if !w.Worktree || w.WorktreeBranch != tt.branch {
				t.Errorf("worktree %v, branch %q; want true and %q", w.Worktree, w.WorktreeBranch, tt.branch)
			}
			for _, in := range tt.wantIn {
				if !strings.Contains(w.WorktreeNote, in) {
					t.Errorf("note %q lacks %q", w.WorktreeNote, in)
				}
			}
			for _, not := range tt.wantNot {
				if strings.Contains(w.WorktreeNote, not) {
					t.Errorf("note %q holds %q", w.WorktreeNote, not)
				}
			}
			// The note names no command and no path (git worktree remove
			// deletes ignored files, and the worktree may be in use).
			if strings.Contains(w.WorktreeNote, "/r/") || strings.Contains(w.WorktreeNote, "git -C") || strings.Contains(w.WorktreeNote, "'") {
				t.Errorf("the note names a path or a command: %q", w.WorktreeNote)
			}
			for _, s := range w.Steps {
				for _, c := range s.Commands {
					if tt.branch != "" && strings.Contains(c, tt.branch) {
						t.Errorf("the branch is in the command %q", c)
					}
				}
			}
		})
	}

	t.Run("a worktree that folds into the main folder has no label of its own", func(t *testing.T) {
		plan := planOf(t, mainFinding, inTree("/r/wt", "feature/x", false, "1.0.0", "1.0.1"))
		if len(plan) != 1 || plan[0].Worktree || !slices.Equal(plan[0].SameIn, []string{"/r/wt"}) {
			t.Errorf("plan %+v, want one unlabelled main folder with the worktree in same_in", plan)
		}
	})
}

// TestEveryPnpmUpdateStepSaysThatItWritesTheRanges checks agent dry run 2,
// P10 (ruling R655): pnpm update writes the new versions into package.json
// in a refresh step too, and pnpm has no option to stop it. Other tools get
// no such note.
func TestEveryPnpmUpdateStepSaysThatItWritesTheRanges(t *testing.T) {
	const repo = "/r/app"
	tests := []struct {
		name string
		fs   []finding.Finding
		kind string
		want bool
	}{
		{"a pnpm update step", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
		}, StepUpdate, true},
		{"a pnpm major step", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.0.0", direct), "CVE-1", feed.SeverityHigh, majorBump("2.0.0")),
		}, StepMajor, true},
		{"a pnpm refresh step", []finding.Finding{
			fnd(dep(repo, "pnpm-lock.yaml", "left-pad", "1.0.0", via("top", "left-pad")), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
		}, StepRefresh, true},
		{"an npm update step", []finding.Finding{
			fnd(dep(repo, "package-lock.json", "left-pad", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.1")),
		}, StepUpdate, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, tt.fs...)[0], tt.kind)
			if strings.Contains(PnpmRangesNote, "revert") {
				t.Errorf("the note gives revert advice, which breaks a frozen install: %q", PnpmRangesNote)
			}
			if got := slices.Contains(s.Notes, PnpmRangesNote); got != tt.want {
				t.Errorf("has the ranges note = %v, want %v; notes %q", got, tt.want, s.Notes)
			}
			if len(s.NotePackages) != 0 && len(s.NotePackages) != len(s.Notes) {
				t.Errorf("%d owner entries for %d notes", len(s.NotePackages), len(s.Notes))
			}
		})
	}
}

// TestAPeerThatPnpmInstalledGetsANoteThatAnOverrideMayNotMoveIt checks
// agent dry run 2, P13 (ruling R656): a refreshed pnpm package that the lock
// file shows only as an auto-installed peer gets a note that names the
// parents and the package.json to change. Another pnpm package, and a peer
// in an npm project, get none.
func TestAPeerThatPnpmInstalledGetsANoteThatAnOverrideMayNotMoveIt(t *testing.T) {
	const repo = "/r/app"
	peer := inventory.DepInfo{DirectKnown: true, Chain: []string{"widget", "swiper"}, PeerOf: []string{"gizmo@3.0.6", "widget@1.0.0"}, PeerDirect: []string{"widget"}}
	noteOf := func(s PlanStep) string {
		for _, n := range s.Notes {
			if strings.HasPrefix(n, "pnpm installed ") {
				return n
			}
		}
		return ""
	}
	got := noteOf(stepOf(t, planOf(t,
		fnd(dep(repo, "pnpm-lock.yaml", "swiper", "11.2.10", peer), "CVE-1", feed.SeverityHigh, bump("12.1.2")),
	)[0], StepRefresh))
	want := "pnpm installed swiper as a peer of gizmo and widget. An override may not move it. Add swiper at 12.1.2 or later to the package.json of the project that lists widget."
	if got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	// No importer lists a parent: the project is not known.
	indirectParents := peer
	indirectParents.PeerDirect = nil
	got = noteOf(stepOf(t, planOf(t,
		fnd(dep(repo, "pnpm-lock.yaml", "swiper", "11.2.10", indirectParents), "CVE-1", feed.SeverityHigh, bump("12.1.2")),
	)[0], StepRefresh))
	if !strings.HasSuffix(got, "to the package.json of your project.") {
		t.Errorf("note with no direct parent = %q, want it to say your project", got)
	}
	for _, other := range []finding.Finding{
		fnd(dep(repo, "pnpm-lock.yaml", "swiper", "11.2.10", via("widget", "swiper")), "CVE-1", feed.SeverityHigh, bump("12.1.2")),
		fnd(dep(repo, "package-lock.json", "swiper", "11.2.10", peer), "CVE-1", feed.SeverityHigh, bump("12.1.2")),
	} {
		if n := noteOf(stepOf(t, planOf(t, other)[0], StepRefresh)); n != "" {
			t.Errorf("%s got the peer note %q", other.Component.Dep.LockFile, n)
		}
	}
}
