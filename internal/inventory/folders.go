package inventory

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Folders is what ResolveFolders made of the folders the person chose. The
// engine resolves the folders once for each scan and gives this one value to
// the scanners and to the rules that decide which stored findings the scan
// covered (ruling R290). Two resolves could disagree: a volume mounted
// between them would make the scan cover a folder that it never read, and
// delete the findings there as fixed. The engine adds the folders inside
// them that a walk could not list (With, ruling R292), so that those count
// as not read too.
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
	// Cloud holds each cloud folder in the home (iCloud Drive, or a folder
	// of ~/Library/CloudStorage) under a chosen folder that the walk does
	// not enter (SkipHomeData, ruling R293). Flare did not look inside it,
	// so the scan covers nothing in it, but it is no problem to fix, so it
	// does not make the area partial.
	Cloud []string
	// Errors holds one "path: message" line for each folder that could not
	// be opened for another reason. The line names the folder first, so
	// that the engine ties it to the things under that folder only.
	Errors []string
	// given holds each folder as the person gave it, made absolute.
	given []string
	// notRead holds every folder of Missing, Unreadable and Errors, and
	// causes holds the error of each, so that a folder can be filed again
	// in another Folders (With).
	notRead []string
	causes  []error
	err     error
	// skipPaths holds the folders that the walk does not enter from a
	// parent (SkipHomeData, ruling R293).
	skipPaths []string
	// home is the resolved home folder that SkipHomeData was given, or "".
	home string
	// skipWorktrees tells the walk not to enter a linked Git worktree below
	// a chosen folder (SkipWorktrees, ruling R659).
	skipWorktrees bool
	// Worktrees holds, in the Folders that a walk returns, each linked Git
	// worktree that the walk did not enter, in walk order, and none that is
	// a chosen folder itself. The code scan and the Dockerfile scan list
	// each as not checked.
	Worktrees []string
	// excluded holds the folders that the person excluded (Exclude, ruling
	// R843), resolved; excludes holds them and their copies under
	// dataVolume, which the walk skips.
	excluded, excludes []string
	// Excluded holds, in the Folders that a walk returns, each excluded
	// folder that the walk met and did not enter, in walk order, in its
	// resolved form (links resolved, never the copy under dataVolume), which
	// can differ from the form of the setting. The code scan and the Dockerfile scan list
	// each as not checked.
	Excluded []string
}

// Home returns the home folder that SkipHomeData was given, absolute and
// resolved like the chosen folders, or "" when it was not called. GroupOf
// needs it to tell the home kept in Git from another repo (ruling R436).
func (f Folders) Home() string { return f.home }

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

// Chosen returns each chosen folder of a ResolveFolders result once, in the
// form its stored rows have: resolved when it was read, else where its files
// were (gone, no permission, or another problem). The proof that nothing in
// the chosen folders uses an image needs the folders that were not read too,
// because a file there can still use one, so such a folder blocks the proof
// (ruling R574). A cloud folder that
// SkipHomeData added is no chosen folder, so it is left out. Call it before
// With, which adds the folders that a walk met inside the chosen ones.
func (f Folders) Chosen() []string {
	out := slices.Clone(f.Resolved)
	for _, p := range f.notRead {
		if !slices.Contains(f.Cloud, p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// NotChecked returns the not checked entries of the folders that were not
// read for a reason the person can act on, with kind as their kind: the
// lock file scan and the Dockerfile scan each list them.
func (f Folders) NotChecked(kind Kind) []NotChecked {
	var out []NotChecked
	for _, l := range []struct {
		paths  []string
		reason string
	}{{f.Missing, ReasonFolderNotFound}, {f.Unreadable, ReasonFolderNotReadable}, {f.Cloud, ReasonCloudFolderNotWalked}} {
		for _, p := range l.paths {
			out = append(out, NotChecked{Kind: kind, Name: filepath.Base(p), Location: p, Reason: l.reason})
		}
	}
	return out
}

// ResolveFolders sorts the chosen folders by what it found (ruling R290).
// One folder that is gone or cannot be read must not stop the scan of the
// others. A folder counts as read only when it can be listed, so that a
// folder that Flare may not open is not checked with its reason before any
// scanner runs, and Err fails the area when no folder can be listed. The
// walk checks each folder again (ruling R292), because access can change
// during the scan.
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
		out.notReadAt(lastKnown(written, 0), err)
		problems = append(problems, err.Error())
	}
	if len(out.Resolved) == 0 && len(roots) > 0 {
		out.err = fmt.Errorf("%w: %s", ErrNoFolder, strings.Join(problems, "; "))
	}
	return out
}

// notReadAt files a folder that could not be listed by its error: gone,
// no permission (a mode, or macOS privacy, which gives EPERM), or another
// problem, which gives an error line that names the folder first. The
// chosen folders and the folders that a walk meets inside them follow the
// same rule (rulings R290 and R292). A folder that is listed already is not
// listed again.
func (f *Folders) notReadAt(where string, err error) {
	if slices.Contains(f.notRead, where) {
		return
	}
	switch {
	case errors.Is(err, errCloudFolder):
		f.Cloud = append(f.Cloud, where)
	case errors.Is(err, fs.ErrNotExist):
		f.Missing = append(f.Missing, where)
	case errors.Is(err, fs.ErrPermission):
		f.Unreadable = append(f.Unreadable, where)
	default:
		f.Errors = append(f.Errors, fmt.Sprintf("%s: cannot open the folder: %v", where, err))
	}
	f.notRead = append(f.notRead, where)
	f.causes = append(f.causes, err)
}

// Walk walks the folders that were read (inventory.Walk) and returns the
// folders inside them that the walk could not list (ruling R292). A folder
// that f already lists as not read (a chosen folder inside another chosen
// folder) is left out, so that the scan lists it once.
func (f Folders) Walk(skip map[string]bool, fn func(path string, d fs.DirEntry) error) (Folders, error) {
	return f.WalkNoting(skip, fn, nil)
}

// WalkNoting is Walk that also gives skipped each folder that the walk skips
// by name, and never one that it skips by path (the app data, the trash and
// the cloud folders of the home, ruling R293), which Flare reads only when
// the person chooses it. The Dockerfile scan lists the names in those
// folders (FindName), because a Dockerfile there may use an image.
func (f Folders) WalkNoting(skip map[string]bool, fn func(path string, d fs.DirEntry) error, skipped func(dir string)) (Folders, error) {
	walked, err := walk(f.Resolved, skip, f.skipPaths, f.excludes, f.skipWorktrees, fn, skipped)
	var out Folders
	out.Worktrees = walked.Worktrees
	out.Excluded = walked.Excluded
	for i, p := range walked.notRead {
		if !slices.Contains(f.notRead, p) {
			out.notReadAt(p, walked.causes[i])
		}
	}
	return out, err
}

// SkipWorktrees returns f with its walk told not to enter a linked Git
// worktree below a chosen folder (ruling R659). A chosen folder that is a
// linked worktree is still read, because the person chose it. The engine
// calls it unless the setting "scan worktrees" is on.
func (f Folders) SkipWorktrees() Folders {
	f.skipWorktrees = true
	return f
}

// WorktreeNotChecked returns the not checked entries of the linked worktrees
// that the walk did not enter, with kind as their kind. Each folder is
// listed once, whatever the number of walks that met it.
func WorktreeNotChecked(worktrees []string, kind Kind) []NotChecked {
	var out []NotChecked
	for _, p := range slices.Compact(slices.Sorted(slices.Values(worktrees))) {
		out = append(out, NotChecked{Kind: kind, Name: filepath.Base(p), Location: p, Reason: ReasonLinkedWorktree})
	}
	return out
}

// Exclude returns f with its walk told not to enter the folders that the
// person excluded in Settings (ruling R843). Each folder is made absolute and
// resolved like the chosen folders, because the walk compares the paths that
// it gives, which are resolved; a folder that cannot be resolved (it is gone)
// is kept as written, and the walk cannot meet it. Each one is also skipped
// under dataVolume, because a walk of / comes to it there a second time. A
// chosen folder is still read in full from its own root, also when it is an
// excluded folder or lies inside one: the walk checks the roots first.
func (f Folders) Exclude(folders []string) Folders {
	out := f
	out.excluded, out.excludes = nil, nil
	for _, p := range folders {
		p = resolveForWalk(p)
		if slices.Contains(out.excluded, p) {
			continue
		}
		out.excluded = append(out.excluded, p)
		out.excludes = append(out.excludes, p)
		if !strings.HasPrefix(p, dataVolume+string(filepath.Separator)) {
			out.excludes = append(out.excludes, filepath.Join(dataVolume, p))
		}
	}
	return out
}

// ExcludePaths returns the excluded folders that Exclude was given, resolved,
// in their order, without the copies under dataVolume: the app's file watch
// reads paths with no such prefix (R588). It is nil before Exclude.
func (f Folders) ExcludePaths() []string {
	return slices.Clone(f.excluded)
}

// InExcluded says whether the walk left path out because the person
// excluded a folder that holds it: the deepest excluded folder that holds
// path (or is it) is deeper than every chosen folder that holds it. A chosen
// folder inside an excluded one is read from its own root, so a path there
// is not excluded; on a tie the chosen folder wins, as in the walk. A path
// that no chosen folder holds is not excluded either: the walk never came to
// it, so the exclusion did not leave it out.
func (f Folders) InExcluded(path string) bool {
	depth := -1
	for _, e := range f.excludes {
		if underAnyFolder(path, []string{e}) && len(e) > depth {
			depth = len(e)
		}
	}
	if depth < 0 {
		return false
	}
	held := false
	for _, r := range f.Resolved {
		if !underAnyFolder(path, []string{r}) {
			continue
		}
		if len(r) >= depth {
			return false
		}
		held = true
	}
	return held
}

// HoldsExcluded says whether dir is an excluded folder or holds one. The
// Dockerfile scan asks it before it lists the names in a folder that the
// walk skips by name, because Flare must not look inside an excluded folder
// in any way.
func (f Folders) HoldsExcluded(dir string) bool {
	return slices.ContainsFunc(f.excludes, func(e string) bool { return underAnyFolder(e, []string{dir}) })
}

// Within returns the folders of a walk of root alone, with the exclusions of
// f. The Dockerfile scan reads a skipped worktree this way, and an excluded
// folder inside it must stay unread there too.
func (f Folders) Within(root string) Folders {
	return Folders{Resolved: []string{root}, excluded: f.excluded, excludes: f.excludes}
}

// ExcludedNotChecked returns the not checked entries of the excluded folders
// that the walk did not enter, with kind as their kind. Each folder is listed
// once, whatever the number of walks that met it.
func ExcludedNotChecked(excluded []string, kind Kind) []NotChecked {
	var out []NotChecked
	for _, p := range slices.Compact(slices.Sorted(slices.Values(excluded))) {
		out = append(out, NotChecked{Kind: kind, Name: filepath.Base(p), Location: p, Reason: ReasonExcludedFolder})
	}
	return out
}

// resolveForWalk makes a folder absolute and resolves its links, as the
// walk gives paths, or keeps it absolute and clean when it cannot be
// resolved.
func resolveForWalk(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// homeData names the folders in the home that hold app data (Library) and
// deleted files (.Trash), not the person's code.
var homeData = []string{"Library", ".Trash"}

// dataVolume is where macOS shows the data volume a second time, so that a
// walk of / comes to the home there too. Tests set it to a temp folder.
var dataVolume = "/System/Volumes/Data"

// errCloudFolder files a cloud folder that the walk does not enter as
// Cloud in notReadAt.
var errCloudFolder = errors.New("cloud folder not walked")

// SkipHomeData returns f with its walk told not to enter home/Library and
// home/.Trash when it comes to them from a chosen folder above them, such
// as the home itself (ruling R293). They hold app data and deleted files,
// not the person's code. Walking them gave one not checked entry for each
// folder there that macOS privacy protects (Mail, Messages, the containers
// of other apps), cost walk time, and could make macOS ask the person to
// let Flare access the data of other apps. The skip is by exact path, so a
// project folder named Library is read, and a chosen folder inside them is
// read, because the person chose it on purpose. The same folders under
// dataVolume are skipped too, because a walk of / reaches the home there.
//
// The cloud folders in Library (iCloud Drive and each folder of
// CloudStorage) hold the person's own files, but the walk does not enter
// them either, because reading there can download files and make macOS ask
// for access. Each one under a folder that the scan reads goes to Cloud and
// to the folders that were not read, so that its stored findings stay
// (doubt-means-not-sure). A cloud folder that the person chose is read.
//
// The home is made absolute and resolved like the chosen folders, because
// the walk gives resolved paths. The engine gives the home of its options,
// so that tests use a fake home.
func (f Folders) SkipHomeData(home string) Folders {
	if abs, err := filepath.Abs(home); err == nil {
		home = abs
	}
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	} else {
		home = filepath.Clean(home)
	}
	out := f
	out.home = home
	out.skipPaths = nil
	for _, name := range homeData {
		out.skipPaths = append(out.skipPaths, filepath.Join(home, name), filepath.Join(dataVolume, home, name))
	}
	out.Cloud = slices.Clone(f.Cloud)
	out.notRead = slices.Clone(f.notRead)
	out.causes = slices.Clone(f.causes)
	for _, c := range cloudFolders(home) {
		out.skipPaths = append(out.skipPaths, c)
		// A cloud folder that the person chose is a root of the walk and
		// is read. One that no folder of the scan holds is no concern of
		// this scan. A chosen folder inside one is read, and Covers lets
		// that deeper folder win, so the rest of the cloud folder stays
		// not covered.
		if slices.Contains(f.Resolved, c) || !underAnyFolder(c, f.Resolved) {
			continue
		}
		out.notReadAt(c, errCloudFolder)
	}
	return out
}

// SkipPaths returns the exact paths that the walk does not enter from a
// parent, set by SkipHomeData: home/Library, home/.Trash, then the cloud
// folders, in that order. The copies of the first two under dataVolume are
// left out: the app's file watch reads a path with no such prefix (R588), so
// the copies would only use up its few exclusion slots. It is nil before
// SkipHomeData.
func (f Folders) SkipPaths() []string {
	var out []string
	for _, p := range f.skipPaths {
		if !strings.HasPrefix(p, dataVolume+string(filepath.Separator)) {
			out = append(out, p)
		}
	}
	return out
}

// cloudFolders returns the cloud folders of the home that exist: iCloud
// Drive and each folder in Library/CloudStorage. It reads no deeper than
// the list of CloudStorage, so it downloads nothing. When that list cannot
// be read for a reason other than its absence, CloudStorage itself stands
// for the folders in it.
func cloudFolders(home string) []string {
	var out []string
	icloud := filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs")
	if _, err := os.Lstat(icloud); !errors.Is(err, fs.ErrNotExist) {
		out = append(out, icloud)
	}
	storage := filepath.Join(home, "Library", "CloudStorage")
	entries, err := os.ReadDir(storage)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		out = append(out, storage)
	default:
		for _, e := range entries {
			// A link is never walked, so only a folder needs the skip.
			if e.IsDir() {
				out = append(out, filepath.Join(storage, e.Name()))
			}
		}
	}
	return out
}

// With returns f with the folders that the walks could not list added, so
// that the coverage rules, the cleanup and the things step treat them like
// chosen folders that were not read (ruling R292). A folder in both is kept
// once. The given folders and Err stay those of f.
func (f Folders) With(walked Folders) Folders {
	out := f
	out.Missing = slices.Clone(f.Missing)
	out.Cloud = slices.Clone(f.Cloud)
	out.Unreadable = slices.Clone(f.Unreadable)
	out.Errors = slices.Clone(f.Errors)
	out.notRead = slices.Clone(f.notRead)
	out.causes = slices.Clone(f.causes)
	for i, p := range walked.notRead {
		out.notReadAt(p, walked.causes[i])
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
