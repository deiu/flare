// Package gitsync keeps a shallow clone of a Git repository and reports which
// files changed since the last sync.
package gitsync

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Changes lists the JSON files that changed in one sync. Paths are relative to
// the repository root and use forward slashes.
type Changes struct {
	Full    bool // the repository was cloned afresh; Changed holds every file
	Changed []string
	Deleted []string
}

// Sync clones url into dir, or updates an existing clone, and returns the
// ".json" files under subdir that changed. A missing or broken clone is
// replaced by a new shallow clone and reported with Full set.
func Sync(ctx context.Context, url, dir, subdir string) (Changes, error) {
	if _, err := runGit(ctx, "-C", dir, "rev-parse", "--git-dir"); err != nil {
		return clone(ctx, url, dir, subdir)
	}
	if _, err := runGit(ctx, "-C", dir, "fetch", "--depth", "1", "origin", "HEAD"); err != nil {
		return Changes{}, err
	}
	out, err := runGit(ctx, "-C", dir, "diff", "--name-status", "-z", "HEAD", "FETCH_HEAD", "--", subdir)
	if err != nil {
		return Changes{}, err
	}
	ch, err := parseNameStatus(out, subdir)
	if err != nil {
		return Changes{}, err
	}
	if _, err := runGit(ctx, "-C", dir, "reset", "--hard", "FETCH_HEAD"); err != nil {
		return Changes{}, err
	}
	return ch, nil
}

func clone(ctx context.Context, url, dir, subdir string) (Changes, error) {
	if err := os.RemoveAll(dir); err != nil {
		return Changes{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return Changes{}, err
	}
	if _, err := runGit(ctx, "clone", "--depth", "1", "--quiet", url, dir); err != nil {
		_ = os.RemoveAll(dir) // do not leave a half clone behind
		return Changes{}, err
	}
	ch := Changes{Full: true}
	root := filepath.Join(dir, filepath.FromSlash(subdir))
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root && os.IsNotExist(err) {
				return filepath.SkipDir // no such folder: nothing to report
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".json") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		ch.Changed = append(ch.Changed, filepath.ToSlash(rel))
		return nil
	})
	return ch, err
}

// parseNameStatus reads the NUL-separated output of git diff --name-status -z.
// A and M are changed, D is deleted, a rename is a deleted old path plus a
// changed new path, and any other code is changed.
func parseNameStatus(out []byte, subdir string) (Changes, error) {
	var ch Changes
	fields := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(fields) == 1 && fields[0] == "" {
		return ch, nil
	}
	want := func(p string) bool {
		return strings.HasSuffix(p, ".json") && (subdir == "" || strings.HasPrefix(p, strings.TrimSuffix(subdir, "/")+"/"))
	}
	for i := 0; i < len(fields); {
		code := fields[i]
		if code == "" {
			return Changes{}, fmt.Errorf("git diff: unexpected output")
		}
		n := 1
		if code[0] == 'R' || code[0] == 'C' {
			n = 2
		}
		if i+n >= len(fields) {
			return Changes{}, fmt.Errorf("git diff: truncated output")
		}
		paths := fields[i+1 : i+1+n]
		i += 1 + n
		switch code[0] {
		case 'D':
			if want(paths[0]) {
				ch.Deleted = append(ch.Deleted, paths[0])
			}
		case 'R':
			if want(paths[0]) {
				ch.Deleted = append(ch.Deleted, paths[0])
			}
			if want(paths[1]) {
				ch.Changed = append(ch.Changed, paths[1])
			}
		default: // A, M, C (the copy target is the last path) and the rest
			if p := paths[len(paths)-1]; want(p) {
				ch.Changed = append(ch.Changed, p)
			}
		}
	}
	return ch, nil
}

// runGit runs one Git command without prompts or hooks and returns its stdout.
func runGit(ctx context.Context, args ...string) ([]byte, error) {
	full := append([]string{"-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
