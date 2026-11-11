package inventory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorktreeBranchReadsTheHeadOfALinkedWorktree checks agent dry run 2,
// P6 (ruling R654): the branch comes from the HEAD file of the worktree's
// admin folder, and only for a linked worktree whose HEAD names a plain
// branch. A detached HEAD gives the detached flag. A main tree, a name with a
// control character or a space, a name that is too long and a HEAD that is
// missing or odd all give "" with no flag, so that the plan can tell a
// detached HEAD from a branch that Flare cannot read.
func TestWorktreeBranchReadsTheHeadOfALinkedWorktree(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(top, "main", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// worktree makes a linked worktree "name" with the given HEAD content;
	// head "" writes no HEAD file.
	worktree := func(name, head string) string {
		admin := filepath.Join(top, "main", ".git", "worktrees", name)
		if err := os.MkdirAll(admin, 0o755); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(top, "trees", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+admin+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if head != "" {
			if err := os.WriteFile(filepath.Join(admin, "HEAD"), []byte(head), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	tests := []struct {
		name     string
		repo     string
		want     string
		detached bool
	}{
		{"a branch", worktree("a", "ref: refs/heads/feature/agent-cancel\n"), "feature/agent-cancel", false},
		{"a detached head", worktree("b", "0123456789abcdef0123456789abcdef01234567\n"), "", true},
		{"a head that is neither a branch nor a commit", worktree("g", "garbage\n"), "", false},
		{"a space in the name", worktree("h", "ref: refs/heads/a b\n"), "", false},
		{"a ref that is not a branch", worktree("c", "ref: refs/remotes/origin/x\n"), "", false},
		{"a control character", worktree("d", "ref: refs/heads/a\x1b[2Jb\n"), "", false},
		{"a name that is too long", worktree("e", "ref: refs/heads/"+strings.Repeat("x", 257)+"\n"), "", false},
		{"no HEAD file", worktree("f", ""), "", false},
		{"the main tree", filepath.Join(top, "main"), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, det := WorktreeBranch(tt.repo, map[string]string{}); got != tt.want || det != tt.detached {
				t.Errorf("WorktreeBranch = %q, %v; want %q, %v", got, det, tt.want, tt.detached)
			}
		})
	}
}
