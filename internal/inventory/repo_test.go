package inventory

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGroupOfNamesTheFolderThatTheThingsGroupBy checks ruling R436. A linked
// Git worktree groups with the working folder of its main repo, wherever the
// worktree is, and only when the .git file has the shape of a worktree and the
// main repo is still there. The home folder kept in Git (or a repo above the
// home), when it is above every chosen folder that holds the file, groups
// each project folder below the nearest chosen folder on its own. Another
// repo above the chosen folder is a real repo whose sub-folder the person
// chose, and it stays one thing. Every other file has no group, and the
// things use its repo. The home is top/home in every row.
func TestGroupOfNamesTheFolderThatTheThingsGroupBy(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{
		"main/.git/worktrees", "home/repo.git/worktrees/bare", "home/.git", "home/dev/proj/sub/deep",
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(top, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitFiles := map[string]string{
		"main/.claude/worktrees/inside": "gitdir: " + filepath.Join(top, "main/.git/worktrees/inside") + "\n",
		"elsewhere/outside":             "gitdir: " + filepath.Join(top, "main/.git/worktrees/outside") + "\n",
		"elsewhere/relative":            "gitdir: ../../main/.git/worktrees/relative\n",
		"elsewhere/gone":                "gitdir: " + filepath.Join(top, "removed/.git/worktrees/gone") + "\n",
		"elsewhere/bare":                "gitdir: " + filepath.Join(top, "home/repo.git/worktrees/bare") + "\n",
		"main/sub":                      "gitdir: ../.git/modules/sub\n",
		"elsewhere/second":              "a first line that is not a gitdir line\ngitdir: " + filepath.Join(top, "main/.git/worktrees/second") + "\n",
		"elsewhere/shut":                "gitdir: " + filepath.Join(top, "main/.git/worktrees/shut") + "\n",
	}
	for d, body := range gitFiles {
		if err := os.MkdirAll(filepath.Join(top, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(top, d, ".git"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	shut := filepath.Join(top, "elsewhere/shut/.git")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o644) })
	if f, err := os.Open(shut); err == nil {
		f.Close()
		t.Fatal("the test needs a .git file that cannot be read, but it can be read (root user?)")
	}

	// The paths of a row are relative to top; "" for want means no group.
	tests := []struct {
		name, path, repo string
		roots            []string
		want             string
	}{
		{"a worktree inside the main folder", "main/.claude/worktrees/inside/package-lock.json", "main/.claude/worktrees/inside", []string{"main"}, "main"},
		{"a worktree outside the main folder", "elsewhere/outside/api/go.mod", "elsewhere/outside", []string{"elsewhere"}, "main"},
		{"a worktree with a relative gitdir", "elsewhere/relative/package-lock.json", "elsewhere/relative", []string{"elsewhere"}, "main"},
		{"a worktree whose main repo is gone", "elsewhere/gone/package-lock.json", "elsewhere/gone", []string{"elsewhere"}, ""},
		{"a worktree of a bare repo has no working folder", "elsewhere/bare/package-lock.json", "elsewhere/bare", []string{"elsewhere"}, ""},
		{"a submodule is its own repo", "main/sub/package-lock.json", "main/sub", []string{"main"}, ""},
		{"only the first line of a .git file counts", "elsewhere/second/package-lock.json", "elsewhere/second", []string{"elsewhere"}, ""},
		{"a .git file that cannot be read", "elsewhere/shut/package-lock.json", "elsewhere/shut", []string{"elsewhere"}, ""},
		{"the home repo above the chosen folder groups the first folder below it", "home/dev/proj/package-lock.json", "home", []string{"home/dev"}, "home/dev/proj"},
		{"a repo above the home folder groups like the home repo", "home/dev/proj/package-lock.json", ".", []string{"home/dev"}, "home/dev/proj"},
		{"a repo between home and the chosen folder keeps its repo", "home/dev/proj/sub/deep/go.mod", "home/dev/proj", []string{"home/dev/proj/sub"}, ""},
		{"a deep file under a repo above the chosen folder", "home/dev/proj/sub/deep/go.mod", "home", []string{"home/dev"}, "home/dev/proj"},
		{"a file directly in the chosen folder under a repo above it", "home/dev/package-lock.json", "home", []string{"home/dev"}, "home/dev"},
		{"nested chosen folders below the repo use the nearest", "home/dev/proj/sub/deep/go.mod", "home", []string{"home/dev", "home/dev/proj"}, "home/dev/proj/sub"},
		{"a chosen folder that holds the file is the repo itself", "home/dev/proj/package-lock.json", "home", []string{"home", "home/dev"}, ""},
		{"a repo that is the chosen folder", "home/dev/proj/package-lock.json", "home", []string{"home"}, ""},
		{"a repo below the chosen folder", "main/package-lock.json", "main", []string{"."}, ""},
	}
	abs := func(rel string) string {
		if rel == "" {
			return ""
		}
		return filepath.Join(top, rel)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var roots []string
			for _, r := range tt.roots {
				roots = append(roots, abs(r))
			}
			got := GroupOf(abs(tt.path), abs(tt.repo), roots, abs("home"), map[string]string{})
			if got != abs(tt.want) {
				t.Errorf("GroupOf = %q, want %q", got, abs(tt.want))
			}
		})
	}
}
