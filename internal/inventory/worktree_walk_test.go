package inventory

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// worktreeTree makes a main repo with a linked worktree inside it, a
// submodule-like folder whose .git file points into .git/modules, and one
// lock file name in each, and returns the resolved top folder.
func worktreeTree(t *testing.T) string {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		"main/.git/worktrees/x", "main/.git/modules/sub", "main/.claude/worktrees/x", "main/sub",
	} {
		if err := os.MkdirAll(filepath.Join(top, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"main/.claude/worktrees/x/.git":      "gitdir: " + filepath.Join(top, "main/.git/worktrees/x") + "\n",
		"main/sub/.git":                      "gitdir: ../.git/modules/sub\n",
		"main/lock.json":                     "",
		"main/.claude/worktrees/x/lock.json": "",
		"main/sub/lock.json":                 "",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(top, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return top
}

func walkedLocks(t *testing.T, f Folders) ([]string, Folders) {
	t.Helper()
	var got []string
	unread, err := f.Walk(nil, func(path string, d fs.DirEntry) error {
		if d.Name() == "lock.json" {
			got = append(got, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got, unread
}

// TestTheWalkSkipsALinkedWorktreeWhenToldTo checks ruling R659: with the skip
// on, the walk does not enter a linked worktree below a chosen folder and
// lists it once, a submodule (a .git file that is no worktree link) is still
// walked, a chosen worktree is read, and with the skip off every folder is
// walked as before.
func TestTheWalkSkipsALinkedWorktreeWhenToldTo(t *testing.T) {
	top := worktreeTree(t)
	main := filepath.Join(top, "main")
	wt := filepath.Join(main, ".claude/worktrees/x")
	mainLocks := []string{filepath.Join(main, "lock.json"), filepath.Join(main, "sub/lock.json")}
	all := append(slices.Clone(mainLocks), filepath.Join(wt, "lock.json"))
	slices.Sort(all)
	tests := []struct {
		name      string
		folders   Folders
		want      []string
		worktrees []string
	}{
		{"skip on", ResolveFolders([]string{main}).SkipWorktrees(), mainLocks, []string{wt}},
		{"skip off", ResolveFolders([]string{main}), all, nil},
		{"a chosen worktree is read", ResolveFolders([]string{wt}).SkipWorktrees(), []string{filepath.Join(wt, "lock.json")}, nil},
		{"a chosen worktree inside a chosen main is read once and not listed", ResolveFolders([]string{main, wt}).SkipWorktrees(),
			[]string{filepath.Join(main, "lock.json"), filepath.Join(main, "sub/lock.json"), filepath.Join(wt, "lock.json")}, nil},
	}
	for _, tc := range tests {
		got, unread := walkedLocks(t, tc.folders)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: walked %v, want %v", tc.name, got, tc.want)
		}
		if !slices.Equal(unread.Worktrees, tc.worktrees) {
			t.Errorf("%s: skipped worktrees %v, want %v", tc.name, unread.Worktrees, tc.worktrees)
		}
	}
}

// TestWorktreeNotCheckedListsEachFolderOnce checks that the entries carry the
// reason linked_worktree and that a folder that two walks met is one entry.
func TestWorktreeNotCheckedListsEachFolderOnce(t *testing.T) {
	got := WorktreeNotChecked([]string{"/a/wt", "/b/other", "/a/wt"}, KindPackage)
	want := []NotChecked{
		{Kind: KindPackage, Name: "wt", Location: "/a/wt", Reason: ReasonLinkedWorktree},
		{Kind: KindPackage, Name: "other", Location: "/b/other", Reason: ReasonLinkedWorktree},
	}
	if !slices.Equal(got, want) {
		t.Errorf("entries = %+v, want %+v", got, want)
	}
}

// TestAChosenFolderInsideASkippedWorktreeIsStillRead checks ruling R659: the
// worktree is skipped for the rest of it and listed once, but a folder inside
// it that the person chose is read from its own root.
func TestAChosenFolderInsideASkippedWorktreeIsStillRead(t *testing.T) {
	top := worktreeTree(t)
	main := filepath.Join(top, "main")
	wt := filepath.Join(main, ".claude/worktrees/x")
	sub := filepath.Join(wt, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "lock.json"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, unread := walkedLocks(t, ResolveFolders([]string{main, sub}).SkipWorktrees())
	want := []string{filepath.Join(main, "lock.json"), filepath.Join(main, "sub/lock.json"), filepath.Join(sub, "lock.json")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("walked %v, want %v", got, want)
	}
	if !slices.Equal(unread.Worktrees, []string{wt}) {
		t.Errorf("skipped worktrees %v, want %s once", unread.Worktrees, wt)
	}
}
