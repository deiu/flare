package inventory

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Folders is what ResolveFolders made of the folders the person chose. The
// engine resolves the folders once for each scan and gives this one value to
// the scanners and to the rules that decide which stored findings the scan
// covered (ruling R290). Two resolves could disagree: a volume mounted
// between them would make the scan cover a folder that it never read, and
// delete the findings there as fixed.
type Folders struct {
	// Resolved holds each folder that the scans read, absolute and with
	// its links resolved, because the scanners store resolved paths.
	Resolved []string
	// Missing holds each folder that does not exist now (an unplugged
	// volume, a deleted project). Its path is where its files were: the
	// parts of the path that still exist are resolved, and a link whose
	// target is gone is followed to that target, so that the path matches
	// the stored paths of its findings and repos.
	Missing []string
	// Unreadable holds each folder that exists but that Flare has no
	// permission to read (chmod, or a folder that macOS privacy protects
	// when Flare has no access to it), resolved like Missing.
	Unreadable []string
	// Errors holds one "path: message" line for each folder that could not
	// be opened for another reason. The line names the folder first, so
	// that the engine ties it to the things under that folder only.
	Errors []string
	// given holds each folder as the person gave it, made absolute.
	given []string
	// notRead holds every folder of Missing, Unreadable and Errors.
	notRead []string
	err     error
}

// ErrNoFolder says that none of the chosen folders could be read, so the
// scan of the area read nothing at all.
var ErrNoFolder = errors.New("no chosen folder could be read")

// Err is ErrNoFolder, with the problem of each folder, when folders were
// given and none could be read; else nil. The area then fails as a whole,
// as it did before ruling R290, because a scan that read no folder did not
// run (ruling R73).
func (f Folders) Err() error { return f.err }

// Covers says whether a scan that read these folders looked at path: the
// deepest chosen folder that holds it (or is it) was read. A gone folder
// inside a folder that was read (/a and /a/sub) is not covered, because
// Flare did not look at it; a read folder inside one that could not be
// listed (/c and /c/b) is covered. On a tie the folder that was not read
// wins (doubt-means-not-sure).
func (f Folders) Covers(path string) bool {
	depth, read := -1, false
	for _, d := range f.Resolved {
		if underAnyFolder(path, []string{d}) && len(d) > depth {
			depth, read = len(d), true
		}
	}
	for _, d := range f.notRead {
		if underAnyFolder(path, []string{d}) && len(d) >= depth {
			depth, read = len(d), false
		}
	}
	return read
}

// All returns every form of every chosen folder: as it was given, resolved,
// and where the files of a folder that was not read were. A path under none
// of them is under no chosen folder, so the person removed its folder.
func (f Folders) All() []string {
	out := append([]string{}, f.given...)
	out = append(out, f.Resolved...)
	return append(out, f.notRead...)
}

// NotChecked returns the not checked entries of the folders that were not
// read for a reason the person can act on, with kind as their kind: the
// lock file scan and the Dockerfile scan each list them.
func (f Folders) NotChecked(kind Kind) []NotChecked {
	var out []NotChecked
	for _, l := range []struct {
		paths  []string
		reason string
	}{{f.Missing, ReasonFolderNotFound}, {f.Unreadable, ReasonFolderNotReadable}} {
		for _, p := range l.paths {
			out = append(out, NotChecked{Kind: kind, Name: filepath.Base(p), Location: p, Reason: l.reason})
		}
	}
	return out
}

// ResolveFolders sorts the chosen folders by what it found (ruling R290).
// One folder that is gone or cannot be read must not stop the scan of the
// others. A folder counts as read only when it can be listed: the walk of a
// folder that it cannot list skips it with no word, which would make every
// finding stored under it look fixed.
func ResolveFolders(roots []string) Folders {
	var out Folders
	var problems []string
	for _, r := range roots {
		written, err := filepath.Abs(r)
		if err != nil {
			written = r
		}
		out.given = append(out.given, written)
		resolved, err := filepath.EvalSymlinks(written)
		if err == nil {
			err = canList(resolved)
		}
		if err == nil {
			out.Resolved = append(out.Resolved, resolved)
			continue
		}
		where := lastKnown(written, 0)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			out.Missing = append(out.Missing, where)
		case errors.Is(err, fs.ErrPermission):
			out.Unreadable = append(out.Unreadable, where)
		default:
			out.Errors = append(out.Errors, fmt.Sprintf("%s: cannot open the folder: %v", where, err))
		}
		out.notRead = append(out.notRead, where)
		problems = append(problems, err.Error())
	}
	if len(out.Resolved) == 0 && len(roots) > 0 {
		out.err = fmt.Errorf("%w: %s", ErrNoFolder, strings.Join(problems, "; "))
	}
	return out
}

// canList opens a folder and reads one name from it. An empty folder is
// fine; a folder that the process may not read gives a permission error.
func canList(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err := d.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// maxLinks stops lastKnown on a loop of links.
const maxLinks = 40

// lastKnown returns where the files of a folder that cannot be resolved
// were: each part of the path that exists is resolved, a link is followed
// also when its target is gone, and the parts after the first one that does
// not exist are kept as they are.
func lastKnown(path string, links int) string {
	sep := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(filepath.Clean(path), sep), sep)
	cur := sep
	for i, p := range parts {
		next := filepath.Join(cur, p)
		info, err := os.Lstat(next)
		if err != nil {
			return filepath.Join(append([]string{next}, parts[i+1:]...)...)
		}
		if info.Mode()&fs.ModeSymlink != 0 && links < maxLinks {
			target, err := os.Readlink(next)
			if err != nil {
				return filepath.Join(append([]string{next}, parts[i+1:]...)...)
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(cur, target)
			}
			next = lastKnown(target, links+1)
		}
		cur = next
	}
	return cur
}

// underAnyFolder says whether path is one of the folders or inside one.
func underAnyFolder(path string, folders []string) bool {
	for _, f := range folders {
		if path == f || strings.HasPrefix(path, strings.TrimSuffix(f, string(filepath.Separator))+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
