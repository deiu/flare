package inventory

import (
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
