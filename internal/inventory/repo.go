package inventory

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// RepoOf returns the nearest folder with a .git entry, looking from the file's
// folder up through its parents (past the selected root, because a root may be
// a sub-folder of a repository), and the selected root when there is none. It
// only checks that .git exists and never reads inside it. The lock file scan
// and the Dockerfile scan share it, so a repo has one folder for both.
func RepoOf(path string, roots []string, memo map[string]string) string {
	dir := filepath.Dir(path)
	if got, ok := memo[dir]; ok {
		return got
	}
	repo := ""
	for _, r := range roots {
		if strings.HasPrefix(path, r+string(filepath.Separator)) && len(r) > len(repo) {
			repo = r
		}
	}
	for cur := dir; ; cur = filepath.Dir(cur) {
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			repo = cur
			break
		}
		if cur == filepath.Dir(cur) {
			break
		}
	}
	memo[dir] = repo
	return repo
}

// maxGitFileLine bounds the read of a .git file. Git writes one line,
// "gitdir: <path>", and a path on macOS is at most 1024 bytes, so a longer
// first line is not one that git wrote.
const maxGitFileLine = 4096

// GroupOf returns Location.Group for the file at path, whose repo RepoOf gave
// from the same chosen folders (ruling R436). The things group a repo's
// packages and base images in one thing, and Repo is wrong for that in two
// cases, where Repo must still stay as it is because it is part of the
// finding key:
//
//   - A linked Git worktree is a second working folder of one repo. Its
//     group is the working folder of the main repo, so that the worktree and
//     the main folder make one thing. memo keeps that answer per repo, so the
//     .git file of a repo is read once in a scan.
//   - The home folder kept in Git (dotfiles), or a repo above the home, holds
//     many projects that the person sees as separate. When such a repo is
//     above every chosen folder that holds the file, the group is the first
//     folder below the nearest chosen folder on the path of the file, or that
//     chosen folder for a file directly in it.
//
// It returns "" in every other case, and then the things use Repo. That
// includes a repo between the home and the chosen folder: the path alone
// cannot tell it from a home kept in Git, and it is most likely a real repo
// (a monorepo) whose sub-folder the person chose, which must stay one thing.
// home is the person's home folder, resolved like the chosen folders
// (Folders.Home); with "" the second case never applies.
func GroupOf(path, repo string, roots []string, home string, memo map[string]string) string {
	if repo == "" {
		return ""
	}
	main, ok := memo[repo]
	if !ok {
		main = worktreeMain(repo)
		memo[repo] = main
	}
	if main != "" {
		return main
	}
	if home == "" || (repo != home && !below(home, repo)) {
		return ""
	}
	root := ""
	for _, r := range roots {
		if !below(path, r) {
			continue
		}
		// A chosen folder that holds the file and is the repo or above it
		// means the person chose the whole repo, so the repo is the group.
		if !below(r, repo) {
			return ""
		}
		if len(r) > len(root) {
			root = r
		}
	}
	if root == "" {
		return ""
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return ""
	}
	first, _, nested := strings.Cut(rel, string(filepath.Separator))
	if !nested {
		return root
	}
	return filepath.Join(root, first)
}

// below says whether p is inside the folder dir and is not dir itself.
func below(p, dir string) bool {
	prefix := dir
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return len(p) > len(prefix) && strings.HasPrefix(p, prefix)
}

// worktreeMain returns the working folder of the main repo when the .git
// entry of repo is the file of a linked worktree, "gitdir:
// <main>/.git/worktrees/<name>", and "" otherwise. A submodule's .git file
// points into .git/modules of its parent and is a repo of its own, a bare
// repo has no working folder, and a main repo that is gone or cannot be
// resolved cannot be a group, so each gives "". The main folder is resolved
// like the chosen folders, so that the group of a worktree is the Repo that
// the scan gives the main repo's own files.
func worktreeMain(repo string) string {
	_, main := worktreeGitdir(repo)
	return main
}

// IsLinkedWorktree says whether dir is the working folder of a linked Git
// worktree: its .git entry is a regular file "gitdir: <main>/.git/worktrees/
// <name>" of a main repo that is still there. A submodule, whose .git file
// points into .git/modules, a plain repo, and a worktree whose main repo is
// gone are not (ruling R659). It reads one small file and never follows a
// link.
func IsLinkedWorktree(dir string) bool {
	admin, _ := worktreeGitdir(dir)
	return admin != ""
}

// worktreeGitdir reads the .git file of repo, and returns the admin folder
// of the linked worktree ("<main>/.git/worktrees/<name>") with the resolved
// working folder of the main repo, or two empty strings when repo is no
// linked worktree of a main repo that is still there. Only the first line of
// the file is read, as git writes it.
func worktreeGitdir(repo string) (admin, main string) {
	dotgit := filepath.Join(repo, ".git")
	if info, err := os.Lstat(dotgit); err != nil || !info.Mode().IsRegular() {
		return "", ""
	}
	f, err := os.Open(dotgit)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxGitFileLine)).ReadString('\n')
	if err != nil && (err != io.EOF || len(line) == maxGitFileLine) {
		return "", ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "gitdir:")
	if !ok {
		return "", ""
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(repo, gitdir)
	}
	gitdir = filepath.Clean(gitdir)
	worktrees := filepath.Dir(gitdir)
	mainGit := filepath.Dir(worktrees)
	if filepath.Base(worktrees) != "worktrees" || filepath.Base(mainGit) != ".git" {
		return "", ""
	}
	main, err = filepath.EvalSymlinks(filepath.Dir(mainGit))
	if err != nil {
		return "", ""
	}
	if info, err := os.Lstat(filepath.Join(main, ".git")); err != nil || !info.IsDir() {
		return "", ""
	}
	return gitdir, main
}

// maxBranchName bounds a branch name that the scan keeps. Git allows 255
// bytes in one path part, and the name only goes into a sentence.
const maxBranchName = 256

// detachedMark is how the memo of WorktreeBranch keeps a detached HEAD.
const detachedMark = "\x00detached"

// WorktreeBranch returns the branch that a linked Git worktree has checked
// out, read from the HEAD file of its admin folder ("ref: refs/heads/<name>"),
// and whether the HEAD is detached (a bare commit ID of 40 or 64 hex digits).
// It gives "" and false when repo is no linked worktree, and also when Flare
// cannot tell: the file cannot be read, has another form, or the name is not
// a plain printable name with no space and at most 256 bytes. The caller must
// not read that as a detached HEAD (agent dry run 2, P6, ruling R654). It is
// a label for the plan and never part of a finding key or of a command. memo
// keeps the answer for each repo, like GroupOf.
func WorktreeBranch(repo string, memo map[string]string) (branch string, detached bool) {
	got, ok := memo[repo]
	if !ok {
		if admin, _ := worktreeGitdir(repo); admin != "" {
			got = readBranch(filepath.Join(admin, "HEAD"))
		}
		memo[repo] = got
	}
	if got == detachedMark {
		return "", true
	}
	return got, false
}

func readBranch(head string) string {
	if info, err := os.Lstat(head); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(head)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxGitFileLine)).ReadString('\n')
	if err != nil && (err != io.EOF || len(line) == maxGitFileLine) {
		return ""
	}
	line = strings.TrimRight(line, "\r\n")
	if isCommitID(line) {
		return detachedMark
	}
	name, ok := strings.CutPrefix(line, "ref: refs/heads/")
	if !ok || name == "" || len(name) > maxBranchName || !utf8.ValidString(name) {
		return ""
	}
	for _, r := range name {
		// A git ref name has no space, and IsPrint lets one through.
		if !unicode.IsPrint(r) || unicode.IsSpace(r) {
			return ""
		}
	}
	return name
}

// isCommitID says whether s is a full object ID, which is what a detached
// HEAD holds.
func isCommitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
