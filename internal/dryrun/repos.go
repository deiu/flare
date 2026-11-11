package dryrun

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// pushURL is set as the push URL of every remote of a copy. No transport
// answers to it, so a push fails even when the agent ignores the rule.
const pushURL = "no-push://dry-run"

// Note is a path with the reason it is listed: a repo that a copy could not
// reproduce, or a link that was removed from a copy.
type Note struct {
	Path string `json:"path"`
	// Code says which rule made the note, so that a caller and a test need
	// not read the sentence in Reason.
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// The codes of a Note.
const (
	CodeUnreadable = "unreadable"
	CodeNotFolder  = "not_a_folder"
	CodeHome       = "home_or_above"
	CodeNested     = "contains_run_or_data"
	CodeNoRepo     = "not_a_repo_root"
	CodeWorktree   = "linked_worktree_checkout"
	CodeGit        = "git_cannot_read"
	CodeCopyFailed = "copy_failed"
	CodeUnsafe     = "copy_unsafe"
	CodeLink       = "link_removed"
	CodeOutsideWT  = "worktree_outside_repo"
)

// copier copies source repos into the repos folder of one run.
type copier struct {
	ctx  context.Context
	sb   sandbox
	home string
	// data is the real engine data folder, which no copy may contain or sit in.
	data  string
	repos string
	used  map[string]bool
	// clone is false after the first copy that had to fall back to a full
	// copy.
	clone bool
	warn  func(format string, args ...any)
}

// copyResult is what copying one source gave. Copy is empty when the copy was
// refused or removed; the source is still recorded for the isolation proof
// when its state was read.
type copyResult struct {
	Source, Copy  string
	State         repoState
	HasState      bool
	Removed       []Note
	NotReproduced *Note
}

// check refuses a source that must not be copied. It returns the resolved
// source, or the code and the reason.
func (c *copier) check(src string) (string, string, string) {
	r, err := filepath.EvalSymlinks(src)
	if err != nil {
		return "", CodeUnreadable, "the folder cannot be read"
	}
	src = r
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return "", CodeNotFolder, "it is not a folder"
	}
	switch {
	case inside(src, c.home):
		return "", CodeHome, "the repo is the home folder or above it"
	case inside(src, c.sb.dir) || inside(c.sb.dir, src):
		return "", CodeNested, "the repo and the run folder contain each other"
	case inside(src, c.data) || inside(c.data, src):
		return "", CodeNested, "the repo and the engine data folder contain each other"
	}
	gi, err := os.Lstat(filepath.Join(src, ".git"))
	if err != nil {
		return "", CodeNoRepo, "the folder has no .git entry (not the root of a repo)"
	}
	if !gi.IsDir() {
		return "", CodeWorktree, "a linked worktree outside the repo folder: its .git file points to the main repo, which is not in the copy"
	}
	return src, "", ""
}

// copyOne copies one source repo and makes the copy safe: pointers into the
// run folder, no link out of it, push URLs that cannot work.
func (c *copier) copyOne(source string) copyResult {
	res := copyResult{Source: source}
	src, code, why := c.check(source)
	if why != "" {
		res.NotReproduced = &Note{source, code, why}
		return res
	}
	res.Source = src
	st, err := stateOf(c.ctx, src)
	if err != nil {
		res.NotReproduced = &Note{src, CodeGit, "git cannot read the repo: " + err.Error()}
		return res
	}
	res.State, res.HasState = st, true

	name := filepath.Base(src)
	dst := filepath.Join(c.repos, name)
	for i := 2; c.used[dst]; i++ {
		dst = filepath.Join(c.repos, fmt.Sprintf("%s-%d", name, i))
	}
	c.used[dst] = true
	if err := c.sb.check(dst); err != nil {
		res.NotReproduced = &Note{src, CodeCopyFailed, err.Error()}
		return res
	}
	if err := c.cp(src, dst); err != nil {
		_ = c.sb.removeAll(dst)
		res.NotReproduced = &Note{src, CodeCopyFailed, "the copy failed: " + err.Error()}
		return res
	}
	res.Copy = dst

	notes, err := c.fixWorktrees(src, dst)
	res.Removed = append(res.Removed, notes...)
	if err == nil {
		var links []Note
		links, err = c.walk(dst)
		res.Removed = append(res.Removed, links...)
	}
	if err == nil {
		err = c.gate(dst)
	}
	if err == nil {
		err = c.setPushURLs(dst)
	}
	if err != nil {
		_ = c.sb.removeAll(dst)
		res.Copy = ""
		res.NotReproduced = &Note{src, CodeUnsafe, "the copy was removed: " + err.Error()}
	}
	return res
}

// cp copies a folder with `cp -cR`, an APFS clone that costs no space until a
// file changes. On a file system with no clones it copies in full and says so
// once.
func (c *copier) cp(src, dst string) error {
	if c.clone {
		out, err := exec.CommandContext(c.ctx, "cp", "-cR", src, dst).CombinedOutput()
		if err == nil {
			return nil
		}
		if err := c.sb.removeAll(dst); err != nil {
			return err
		}
		c.clone = false
		c.warn("cp -c failed (%s); copying in full, which uses disk space", strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(c.ctx, "cp", "-R", src, dst).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// fixWorktrees points every linked worktree that sits inside the copy at the
// copy, and drops the ones that do not. The clone holds the absolute paths of
// the source, so until this runs a git command in the copy could change the
// source repo. It writes the pointer files itself, before any git command
// reads them (`git worktree repair` follows the stale .git file of a
// worktree, so run first it could write into the source), and then asks git
// to confirm with `git worktree repair`.
func (c *copier) fixWorktrees(src, dst string) ([]Note, error) {
	var notes []Note
	admin := filepath.Join(dst, ".git", "worktrees")
	entries, err := os.ReadDir(admin)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var fixed []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(admin, e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "gitdir"))
		if err != nil {
			if err := c.sb.removeAll(dir); err != nil {
				return notes, err
			}
			notes = append(notes, Note{dir, CodeOutsideWT, "a linked worktree with no gitdir file was removed from the copy"})
			continue
		}
		wtGit := strings.TrimSpace(string(b))
		if !filepath.IsAbs(wtGit) {
			// Relative pointers stay valid in the copy when they stay inside it.
			if inside(c.sb.dir, filepath.Join(dir, wtGit)) {
				continue
			}
		} else if inside(src, wtGit) {
			newGit := filepath.Join(dst, strings.TrimPrefix(wtGit, src))
			if fi, err := os.Lstat(newGit); err == nil && fi.Mode().IsRegular() {
				if err := c.sb.writeFile(newGit, []byte("gitdir: "+dir+"\n"), 0o644); err != nil {
					return notes, err
				}
				if err := c.sb.writeFile(filepath.Join(dir, "gitdir"), []byte(newGit+"\n"), 0o644); err != nil {
					return notes, err
				}
				fixed = append(fixed, filepath.Dir(newGit))
				continue
			}
		}
		// A worktree outside the repo folder, or one that is gone: the copy
		// cannot hold it, and its entry would point out of the run folder.
		if err := c.sb.removeAll(dir); err != nil {
			return notes, err
		}
		notes = append(notes, Note{wtGit, CodeOutsideWT, "a linked worktree outside the repo folder is not in the copy"})
	}
	if len(fixed) > 0 {
		sort.Strings(fixed)
		if _, err := git(c.ctx, dst, append([]string{"worktree", "repair"}, fixed...)...); err != nil {
			return notes, err
		}
	}
	return notes, nil
}

// walk checks the copy for pointers and links that leave the run folder. A
// symbolic link whose target is outside it is removed and recorded, because a
// tool that writes through it would write outside. A .git file, a gitdir
// file, an alternates file or a worktree setting that points outside makes the
// whole copy unsafe, so it is an error. node_modules is walked too: a link in
// it that leaves the run folder is as dangerous as one anywhere else, and the
// walk reads no file contents except the few git files. Only .git/objects is
// skipped, which holds no links.
func (c *copier) walk(dst string) ([]Note, error) {
	var notes []Note
	objects := filepath.Join(dst, ".git", "objects")
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == objects {
			return filepath.SkipDir
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			abs := target
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(filepath.Dir(p), abs)
			}
			if !inside(c.sb.dir, abs) {
				if err := c.sb.check(p); err != nil {
					return err
				}
				if err := os.Remove(p); err != nil {
					return err
				}
				rel, _ := filepath.Rel(dst, p)
				notes = append(notes, Note{rel, CodeLink, "a link to " + target + " leaves the run folder and was removed"})
			}
		case d.Type().IsRegular() && d.Name() == ".git":
			return c.checkGitFile(p)
		case d.Type().IsRegular() && (d.Name() == "gitdir" || d.Name() == "alternates" || d.Name() == "config"):
			return c.checkGitAdmin(p)
		}
		return nil
	})
	return notes, err
}

// checkGitFile checks the `gitdir:` line of a .git file.
func (c *copier) checkGitFile(p string) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return nil
	}
	target = strings.TrimSpace(target)
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(p), target)
	}
	if !inside(c.sb.dir, target) {
		return fmt.Errorf("the git file %s points outside the run folder", p)
	}
	return nil
}

// checkGitAdmin checks the files inside a .git folder that hold a path:
// gitdir (of a linked worktree), objects/info/alternates (one path a line)
// and the worktree setting of a config. Only a file that sits in a .git
// folder counts; a file called config elsewhere is not git's.
func (c *copier) checkGitAdmin(p string) error {
	if !strings.Contains(p, string(filepath.Separator)+".git"+string(filepath.Separator)) {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		var val string
		switch filepath.Base(p) {
		case "gitdir", "alternates":
			val = line
		case "config":
			k, v, ok := strings.Cut(line, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(k), "worktree") {
				continue
			}
			val = strings.Trim(strings.TrimSpace(v), `"`)
		}
		if val == "" || strings.HasPrefix(val, "#") {
			continue
		}
		if !filepath.IsAbs(val) {
			val = filepath.Join(filepath.Dir(p), val)
		}
		if !inside(c.sb.dir, val) {
			return fmt.Errorf("%s names a path outside the run folder", p)
		}
	}
	return sc.Err()
}

// gate asks git itself where the repo's git folders are, as the last check
// before the copy is changed: both must be inside the run folder.
func (c *copier) gate(dst string) error {
	out, err := git(c.ctx, dst, "rev-parse", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		return err
	}
	for _, l := range strings.Fields(out) {
		if !filepath.IsAbs(l) {
			l = filepath.Join(dst, l)
		}
		r, err := resolvePath(l)
		if err != nil {
			return err
		}
		if !inside(c.sb.dir, r) {
			return errors.New("git reports a git folder outside the run folder")
		}
	}
	return nil
}

// setPushURLs sets a push URL that cannot work on every remote of the copy.
func (c *copier) setPushURLs(dst string) error {
	out, err := git(c.ctx, dst, "remote")
	if err != nil {
		return err
	}
	for _, name := range strings.Fields(out) {
		if _, err := git(c.ctx, dst, "config", "remote."+name+".pushurl", pushURL); err != nil {
			return err
		}
	}
	return nil
}

// diffOf is what finish reports for one copy: the diff against HEAD and the
// status, which also lists new files.
func diffOf(ctx context.Context, dir string) (stat, status string, err error) {
	stat, err = git(ctx, dir, "diff", "--stat", "HEAD")
	if err != nil {
		// A repo with no commit has no HEAD to diff against.
		stat = ""
	}
	status, err = git(ctx, dir, "status", "--porcelain=v1")
	return strings.TrimSpace(stat), status, err
}
