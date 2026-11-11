package dryrun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrOutsideRun means a write path is not inside the run folder. Every write
// of this package goes through a sandbox method, so a bug in a path
// computation stops the command and never reaches a real repo or the real
// engine database.
var ErrOutsideRun = errors.New("dryrun: path is outside the run folder")

// sandbox is the run folder, with its symbolic links resolved. It is the one
// place that writes files for a run.
type sandbox struct{ dir string }

// inside reports whether p, cleaned, is dir itself or below it. The
// comparison is on whole path elements, so a sibling folder with the same
// prefix does not count.
func inside(dir, p string) bool {
	p = filepath.Clean(p)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// check refuses a path that is not absolute or not strictly below the run
// folder: nothing may write the run folder's own entry, only what is under it.
func (s sandbox) check(p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("%w: %q is not absolute", ErrOutsideRun, p)
	}
	if c := filepath.Clean(p); c == s.dir || !inside(s.dir, c) {
		return fmt.Errorf("%w: %q", ErrOutsideRun, p)
	}
	return nil
}

func (s sandbox) writeFile(p string, b []byte, mode os.FileMode) error {
	if err := s.check(p); err != nil {
		return err
	}
	return os.WriteFile(p, b, mode)
}

func (s sandbox) mkdirAll(p string) error {
	if err := s.check(p); err != nil {
		return err
	}
	return os.MkdirAll(p, 0o700)
}

// removeAll deletes p. os.RemoveAll never follows a symbolic link, so a link
// in a copy is removed and its target stays.
func (s sandbox) removeAll(p string) error {
	if err := s.check(p); err != nil {
		return err
	}
	return os.RemoveAll(p)
}

// resolvePath returns p with the symbolic links of its longest existing
// prefix resolved. The run root may not exist yet, and macOS temporary
// folders are links, so every comparison uses resolved paths.
func resolvePath(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}
