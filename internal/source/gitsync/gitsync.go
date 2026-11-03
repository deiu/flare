// Package gitsync keeps a shallow clone of a Git repository and reports which
// files changed since the last sync.
package gitsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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
// ".json" files under subdir that changed. A missing, broken or foreign clone
// (not a repository rooted at dir, or one whose origin is not url) is
// replaced by a new shallow clone and reported with Full set. Symbolic links
// are never reported.
func Sync(ctx context.Context, url, dir, subdir string) (Changes, error) {
	if strings.Trim(subdir, "/") == "" {
		return Changes{}, errors.New("gitsync: empty subdir")
	}
	subdir = strings.Trim(subdir, "/")
	if !isClone(ctx, url, dir) {
		return clone(ctx, url, dir, subdir)
	}
	if _, err := runGit(ctx, dir, "fetch", "--depth", "1", "origin", "HEAD"); err != nil {
		return Changes{}, redact(err)
	}
	out, err := runGit(ctx, dir, "diff", "--name-status", "-z", "HEAD", "FETCH_HEAD", "--", subdir)
	if err != nil {
		return Changes{}, redact(err)
	}
	ch, err := parseNameStatus(out, subdir)
	if err != nil {
		return Changes{}, err
	}
	if _, err := runGit(ctx, dir, "reset", "--hard", "FETCH_HEAD"); err != nil {
		return Changes{}, redact(err)
	}
	ch.Changed = slices.DeleteFunc(ch.Changed, func(rel string) bool {
		fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
		return err != nil || !fi.Mode().IsRegular()
	})
	return ch, nil
}

// isClone reports whether dir is the root of a clone of url. A directory that
// only sits inside another work tree is not a clone: running reset there would
// touch the parent repository.
func isClone(ctx context.Context, url, dir string) bool {
	if fi, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || !fi.IsDir() {
		return false
	}
	top, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	want, err1 := filepath.EvalSymlinks(dir)
	got, err2 := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
	if err1 != nil || err2 != nil || want != got {
		return false
	}
	origin, err := runGit(ctx, dir, "remote", "get-url", "origin")
	return err == nil && strings.TrimSpace(string(origin)) == url
}

func clone(ctx context.Context, url, dir, subdir string) (Changes, error) {
	if err := os.RemoveAll(dir); err != nil {
		return Changes{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return Changes{}, err
	}
	if _, err := runGit(ctx, "", "clone", "--depth", "1", "--quiet", "--", url, dir); err != nil {
		_ = os.RemoveAll(dir) // do not leave a half clone behind
		return Changes{}, redact(err)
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
		if d.IsDir() || !d.Type().IsRegular() || !strings.HasSuffix(p, ".json") {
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

var credentials = regexp.MustCompile(`://[^/@\s]*@`)

// redact removes "user:pass@" from URLs in an error message.
func redact(err error) error {
	return errors.New(credentials.ReplaceAllString(err.Error(), "://***@"))
}

// redirecting lists the variables that make Git work on another repository.
var redirecting = []string{
	"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_OBJECT_DIRECTORY=",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES=", "GIT_COMMON_DIR=", "GIT_NAMESPACE=",
	"GIT_PREFIX=", "GIT_CEILING_DIRECTORIES=", "GIT_DISCOVERY_ACROSS_FILESYSTEM=",
}

// lowSpeed makes a network command fail when the transfer stays below 1000
// bytes per second for 60 seconds, so a stalled transfer cannot hold the run
// lock for hours.
var lowSpeed = []string{"-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=60"}

// gitArgs returns the full Git argument list: hooks off, the low-speed limit
// for network commands (clone and fetch), then -C dir when dir is not empty.
func gitArgs(dir string, args []string) []string {
	full := []string{"-c", "core.hooksPath=/dev/null"}
	if len(args) > 0 && (args[0] == "clone" || args[0] == "fetch") {
		full = append(full, lowSpeed...)
	}
	if dir != "" {
		full = append(full, "-C", dir)
	}
	return append(full, args...)
}

// runGit runs one Git command, in dir when dir is not empty, without prompts
// or hooks, and returns its stdout.
func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", gitArgs(dir, args)...)
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return slices.ContainsFunc(redirecting, func(p string) bool { return strings.HasPrefix(kv, p) })
	})
	cmd.Env = append(env, "GIT_TERMINAL_PROMPT=0")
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
