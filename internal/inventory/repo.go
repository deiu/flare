package inventory

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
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
//   - A repo above every chosen folder that holds the file, such as the home
//     folder kept in Git, holds many projects that the person sees as
//     separate. The group is the first folder below the nearest chosen folder
//     on the path of the file, or that chosen folder for a file directly in
//     it.
//
// It returns "" in every other case, and then the things use Repo.
func GroupOf(path, repo string, roots []string, memo map[string]string) string {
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
// <main>/.git/worktrees/<name>", and "" otherwise. Only the first line of the
// file is read, as git writes it. A submodule's .git file points into
// .git/modules of its parent and is a repo of its own, a bare repo has no
// working folder, and a main repo that is gone or cannot be resolved cannot
// be a group, so each gives "". The main folder is resolved like the chosen
// folders, so that the group of a worktree is the Repo that the scan gives
// the main repo's own files.
func worktreeMain(repo string) string {
	dotgit := filepath.Join(repo, ".git")
	if info, err := os.Lstat(dotgit); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(dotgit)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxGitFileLine)).ReadString('\n')
	if err != nil && (err != io.EOF || len(line) == maxGitFileLine) {
		return ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "gitdir:")
	if !ok {
		return ""
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(repo, gitdir)
	}
	worktrees := filepath.Dir(filepath.Clean(gitdir))
	mainGit := filepath.Dir(worktrees)
	if filepath.Base(worktrees) != "worktrees" || filepath.Base(mainGit) != ".git" {
		return ""
	}
	main, err := filepath.EvalSymlinks(filepath.Dir(mainGit))
	if err != nil {
		return ""
	}
	if info, err := os.Lstat(filepath.Join(main, ".git")); err != nil || !info.IsDir() {
		return ""
	}
	return main
}
