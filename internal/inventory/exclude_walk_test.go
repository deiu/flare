package inventory

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestTheWalkDoesNotEnterAnExcludedFolder checks ruling R843: the walk does
// not enter a folder that the person excluded and lists it once, also when
// its name is one that the walk skips (build) or when it is a linked
// worktree; a chosen folder wins over an exclusion, whether it is the
// excluded folder itself or lies inside one; and a folder given through a
// link is compared in its resolved form.
func TestTheWalkDoesNotEnterAnExcludedFolder(t *testing.T) {
	top := worktreeTree(t)
	main := filepath.Join(top, "main")
	wt := filepath.Join(main, ".claude/worktrees/x")
	for _, dir := range []string{"main/gen/inner", "main/build"} {
		if err := os.MkdirAll(filepath.Join(top, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"main/gen/lock.json", "main/gen/inner/lock.json", "main/build/lock.json"} {
		if err := os.WriteFile(filepath.Join(top, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gen, inner, build := filepath.Join(main, "gen"), filepath.Join(main, "gen/inner"), filepath.Join(main, "build")
	if err := os.Symlink(gen, filepath.Join(top, "gen-link")); err != nil {
		t.Fatal(err)
	}
	mainLocks := []string{filepath.Join(main, "lock.json"), filepath.Join(main, "sub/lock.json")}
	tests := []struct {
		name     string
		folders  Folders
		want     []string
		excluded []string
	}{
		{"an excluded folder is not entered", ResolveFolders([]string{main}).SkipWorktrees().Exclude([]string{gen}),
			mainLocks, []string{gen}},
		{"a link to it is resolved", ResolveFolders([]string{main}).SkipWorktrees().Exclude([]string{filepath.Join(top, "gen-link")}),
			mainLocks, []string{gen}},
		{"an excluded folder with a skipped name is listed", ResolveFolders([]string{main}).SkipWorktrees().Exclude([]string{build, gen}),
			mainLocks, []string{build, gen}},
		{"an excluded worktree is listed as excluded", ResolveFolders([]string{main}).SkipWorktrees().Exclude([]string{gen, wt}),
			mainLocks, []string{wt, gen}},
		{"a chosen folder inside an excluded one is read", ResolveFolders([]string{main, inner}).SkipWorktrees().Exclude([]string{gen}),
			append(slices.Clone(mainLocks), filepath.Join(inner, "lock.json")), []string{gen}},
		{"a chosen folder that is excluded is read", ResolveFolders([]string{gen}).Exclude([]string{gen}),
			[]string{filepath.Join(gen, "lock.json"), filepath.Join(inner, "lock.json")}, nil},
	}
	for _, tc := range tests {
		got, unread := walkedLocks(t, tc.folders)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: walked %v, want %v", tc.name, got, tc.want)
		}
		if !slices.Equal(unread.Excluded, tc.excluded) {
			t.Errorf("%s: excluded %v, want %v", tc.name, unread.Excluded, tc.excluded)
		}
	}
}

// TestTheWalkSkipsAnExcludedFolderReachedThroughTheDataVolume checks that a
// walk of / does not enter an excluded folder in the second view of the data
// volume either, and lists it in the form that the person chose.
func TestTheWalkSkipsAnExcludedFolderReachedThroughTheDataVolume(t *testing.T) {
	top := resolved(t, t.TempDir())
	proj, data := filepath.Join(top, "proj"), filepath.Join(top, "data")
	old := dataVolume
	dataVolume = data
	t.Cleanup(func() { dataVolume = old })
	for _, dir := range []string{proj, filepath.Join(data, proj)} {
		if err := os.MkdirAll(filepath.Join(dir, "gen"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "gen", "lock.json"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, unread := walkedLocks(t, ResolveFolders([]string{top}).Exclude([]string{filepath.Join(proj, "gen")}))
	if len(got) != 0 {
		t.Errorf("walked %v, want nothing in the excluded folder", got)
	}
	want := []string{filepath.Join(proj, "gen"), filepath.Join(proj, "gen")}
	if !slices.Equal(unread.Excluded, want) {
		t.Errorf("excluded %v, want %v", unread.Excluded, want)
	}
}

// TestInExcludedLetsTheDeepestFolderWin checks the rule that keeps the done
// rows of a thing in an excluded folder away (ruling R843): a path under an
// excluded folder is excluded unless a chosen folder at the same place or
// deeper holds it. An excluded folder that no chosen folder holds leaves
// nothing out, because the walk never comes to it.
func TestInExcludedLetsTheDeepestFolderWin(t *testing.T) {
	top := resolved(t, t.TempDir())
	a := filepath.Join(top, "a")
	for _, dir := range []string{"a/x/y", "a/z", "b"} {
		if err := os.MkdirAll(filepath.Join(top, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := ResolveFolders([]string{a, filepath.Join(a, "x/y"), filepath.Join(a, "z")}).Exclude([]string{filepath.Join(a, "x"), filepath.Join(a, "z"), filepath.Join(top, "b")})
	for path, want := range map[string]bool{
		filepath.Join(a, "lock.json"):        false,
		filepath.Join(a, "x"):                true,
		filepath.Join(a, "x/lock.json"):      true,
		filepath.Join(a, "x/y/lock.json"):    false,
		filepath.Join(a, "z/lock.json"):      false,
		filepath.Join(a, "xx/lock.json"):     false,
		filepath.Join(top, "b", "lock.json"): false,
	} {
		if got := f.InExcluded(path); got != want {
			t.Errorf("InExcluded(%s) = %v, want %v", path, got, want)
		}
	}
}
