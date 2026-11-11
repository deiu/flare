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

// pushInsteadOfBase and pushInsteadOfPrefixes make a push to any URL fail,
// also one that the agent types and that no remote names: git rewrites the
// start of the URL to the base, which no transport answers to.
const pushInsteadOfBase = "no-push://dry-run/"

var pushInsteadOfPrefixes = []string{"https://", "http://", "ssh://", "git@"}

// Note is a path with the reason it is listed: a repo that a copy could not
// reproduce, a link that a copy rewrote, a worktree that it dropped, or an
// alternate object store that it keeps.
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
	CodeLink       = "link_rewritten"
	CodeOutsideWT  = "worktree_outside_repo"
	CodeAlternate  = "alternate_outside_run"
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
	// snaps are the snapshots of the sources that were copied, in order.
	snaps []sourceSnapshot
}

// copyResult is what copying one source gave. Copy is empty when the copy was
// refused or removed; the source is still recorded for the isolation proof
// when its state was read.
type copyResult struct {
	Source, Copy, Head string
	HasState           bool
	// Removed are the worktrees that the copy dropped, Rewritten the links
	// that now point into the copy, Alternates the object stores outside
	// the run that a repo of the copy borrows from.
	Removed, Rewritten, Alternates []Note
	NotReproduced                  *Note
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
// run folder, links into the source moved to the copy, push settings that
// cannot work. It runs no git command in the source, and none that reads the
// index or the files of a copy.
func (c *copier) copyOne(source string) copyResult {
	res := copyResult{Source: source}
	src, code, why := c.check(source)
	if why != "" {
		res.NotReproduced = &Note{source, code, why}
		return res
	}
	res.Source = src
	res.Head, res.HasState = readHead(filepath.Join(src, ".git")), true

	name := filepath.Base(src)
	dst := filepath.Join(c.repos, name)
	for i := 2; c.used[dst]; i++ {
		dst = filepath.Join(c.repos, fmt.Sprintf("%s-%d", name, i))
	}
	c.used[dst] = true
	// The snapshot of the source comes before the copy, so that the proof
	// compares with the state that the copy was made from, and every source
	// that finish lists has one.
	c.snaps = append(c.snaps, takeSnapshot(src))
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
	var w walked
	if err == nil {
		w, err = c.walk(src, dst)
		res.Rewritten, res.Alternates = w.rewritten, w.alternates
	}
	if err == nil {
		err = c.gate(dst)
	}
	if err == nil {
		err = c.setPushConfig(w.configs)
	}
	if err != nil {
		_ = c.sb.removeAll(dst)
		res.Copy = ""
		res.Rewritten, res.Alternates = nil, nil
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

// walked is what walk found in a copy.
type walked struct {
	rewritten, alternates []Note
	// configs are the config files of every git repo in the copy (the top
	// repo, nested repos, submodules and the repos of worktrees), once each.
	configs []string
}

// walk checks the copy for pointers that leave the run folder and fixes what
// can be fixed. An absolute symbolic link that points into the source repo is
// rewritten to the same place in the copy, so that the copy does not reach
// back to the source; every other link stays as it is, because the agent's
// writes go through the sandbox, which resolves a link, and a removed link
// breaks a real setup (the bin/python of a virtual environment points out of
// the repo). A .git file, a gitdir file or a worktree setting that points
// outside makes the whole copy unsafe, so it is an error. An alternate object
// store outside the run is kept, because git only reads it, and recorded.
// node_modules is walked too, and the walk reads no file contents except the
// few git files. The objects folder of a git folder holds no links; it is
// skipped after its info/alternates file is read, which the walk would never
// see otherwise.
func (c *copier) walk(src, dst string) (walked, error) {
	var w walked
	seen := map[string]bool{}
	addConfig := func(cfg string) {
		if !seen[cfg] {
			seen[cfg] = true
			w.configs = append(w.configs, cfg)
		}
	}
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if nt := rewriteLink(target, src, dst); nt != target {
				if err := c.sb.check(p); err != nil {
					return err
				}
				if err := os.Remove(p); err != nil {
					return err
				}
				if err := os.Symlink(nt, p); err != nil {
					return err
				}
				rel, _ := filepath.Rel(dst, p)
				w.rewritten = append(w.rewritten, Note{rel, CodeLink, "the link to " + target + " points into the copy now"})
			}
		case d.IsDir() && d.Name() == "objects":
			if fi, err := os.Lstat(filepath.Join(filepath.Dir(p), "HEAD")); err == nil && fi.Mode().IsRegular() {
				notes, err := c.alternates(p)
				w.alternates = append(w.alternates, notes...)
				if err != nil {
					return err
				}
				return filepath.SkipDir
			}
		case d.IsDir() && d.Name() == ".git":
			addConfig(filepath.Join(p, "config"))
		case d.Type().IsRegular() && d.Name() == ".git":
			cfg, err := c.checkGitFile(p)
			if err != nil {
				return err
			}
			addConfig(cfg)
		case d.Type().IsRegular() && (d.Name() == "gitdir" || d.Name() == "config"):
			return c.checkGitAdmin(p)
		}
		return nil
	})
	return w, err
}

// alternates reads the objects/info/alternates file of one objects folder.
// A path that is inside the run folder is fine; one outside it is recorded
// and kept.
func (c *copier) alternates(objects string) ([]Note, error) {
	f, err := os.Open(filepath.Join(objects, "info", "alternates"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var notes []Note
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !filepath.IsAbs(line) {
			line = filepath.Join(objects, line)
		}
		if !inside(c.sb.dir, filepath.Clean(line)) {
			notes = append(notes, Note{line, CodeAlternate, "the repo borrows objects from a folder outside the run; git only reads it, so it is kept"})
		}
	}
	return notes, sc.Err()
}

// checkGitFile checks the `gitdir:` line of a .git file, which must point
// inside the run folder, and returns the config file of the repo it names (in
// the common git folder, which a worktree's own folder names in `commondir`).
func (c *copier) checkGitFile(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return "", fmt.Errorf("the git file %s has no gitdir line", p)
	}
	target = strings.TrimSpace(target)
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(p), target)
	}
	if !inside(c.sb.dir, filepath.Clean(target)) {
		return "", fmt.Errorf("the git file %s points outside the run folder", p)
	}
	common := target
	if cb, err := os.ReadFile(filepath.Join(target, "commondir")); err == nil {
		common = strings.TrimSpace(string(cb))
		if !filepath.IsAbs(common) {
			common = filepath.Join(target, common)
		}
		if !inside(c.sb.dir, filepath.Clean(common)) {
			return "", fmt.Errorf("the commondir of %s points outside the run folder", target)
		}
	}
	return filepath.Join(filepath.Clean(common), "config"), nil
}

// checkGitAdmin checks the files inside a .git folder that hold a path:
// gitdir (of a linked worktree) and the worktree setting of a config. The
// alternates file is read by alternates. Only a file that sits in a .git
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
		case "gitdir":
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

// setPushConfig makes a push fail in every git repo of the copy, whatever
// URL it names: each remote gets a push URL that no transport answers to, and
// the start of every https, http, ssh and scp-like URL is rewritten for pushes
// to the same dead base. It edits each config file with `git config --file`,
// which starts no repo logic and no program of the repo, and refuses a config
// that is not a plain file in the run folder.
func (c *copier) setPushConfig(configs []string) error {
	for _, cfg := range configs {
		fi, err := os.Lstat(cfg)
		if err != nil {
			// A repo with no config file has no remote to change, and the
			// push rewrite below needs the file, so make it.
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		} else if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a plain file", cfg)
		}
		if err := c.sb.check(cfg); err != nil {
			return err
		}
		out, err := c.gitConfig(cfg, "--get-regexp", `^remote\..*\.url$`)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(out, "\n") {
			key, _, ok := strings.Cut(strings.TrimSpace(line), " ")
			if !ok {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
			if _, err := c.gitConfig(cfg, "remote."+name+".pushurl", pushURL); err != nil {
				return err
			}
		}
		key := "url." + pushInsteadOfBase + ".pushInsteadOf"
		if _, err := c.gitConfig(cfg, "--unset-all", key); err != nil {
			return err
		}
		for _, prefix := range pushInsteadOfPrefixes {
			if _, err := c.gitConfig(cfg, "--add", key, prefix); err != nil {
				return err
			}
		}
	}
	return nil
}

// gitConfig runs `git config --file cfg args...` from the run folder. Exit
// code 1 (a --get-regexp with no match) and 5 (an --unset-all of a key that
// is not set) are an empty answer, not an error.
func (c *copier) gitConfig(cfg string, args ...string) (string, error) {
	out, err := git(c.ctx, c.sb.dir, append([]string{"config", "--file", cfg}, args...)...)
	var ee *exec.ExitError
	if errors.As(err, &ee) && (ee.ExitCode() == 1 || ee.ExitCode() == 5) {
		return "", nil
	}
	return out, err
}
