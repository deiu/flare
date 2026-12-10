package inventory

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// skipDirs are folders that hold generated or vendored files. A lock file in
// one of them describes someone else's code, not the person's own project, and
// walking them is slow. A "testdata" folder holds test inputs (the go tool
// never builds it), so a lock file or Dockerfile there is data and nothing in
// it is installed: the owner chose to skip it on 2026-11-06, after the flare
// repo showed a malicious package and many plan folders from its test inputs.
// The dependency caches (".cargo" and ".rustup", the pnpm store, and
// "managed_components" of the ESP-IDF component manager) hold downloaded
// code of other projects, whose lock files gave things that the person
// cannot fix (ruling R434). Like every name here, they are skipped at any
// depth, not only in the home folder: the dry run found a ".cargo/registry"
// inside a project.
var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "vendor": true, "dist": true, "testdata": true,
	"build": true, "target": true, ".venv": true, "venv": true,
	"__pycache__": true, ".next": true, ".cache": true, "Pods": true,
	"DerivedData": true, ".terraform": true, ".gradle": true,
	".cargo": true, ".rustup": true, ".pnpm-store": true, "managed_components": true,
}

// SkipDirNames returns the folder names that the walk skips at any depth, sorted:
// the keys of skipDirs. The app reads them from the engine, so that its file
// watch ignores what the walk ignores, with no copy of the list.
func SkipDirNames() []string {
	return slices.Sorted(maps.Keys(skipDirs))
}

// Walk calls fn for every regular file under each root. It never follows a
// symbolic link: a link is skipped, so a link loop ends and a link to a folder
// outside the root is not read. The default folders in skipDirs are skipped,
// and so are the folder names in skip. The roots must be resolved already
// (ResolveFolders resolves the chosen folders once, and a chosen link there),
// so that a root is never resolved a second time to another place. Each
// distinct root is walked once, and a root inside another root is walked on
// its own and not entered from the outer one, so no file reaches fn twice.
//
// It returns the folders that it could not list, sorted like ResolveFolders
// sorts the chosen folders (ruling R292). A folder that it skips by name is
// never opened, so it is never in that list. A folder inside a root that is
// gone when the walk comes to it was deleted during the walk (a cache, app
// data), so nothing in it is installed and it is skipped with no word. When
// no root could be read, the error is ErrNoFolder, as in ResolveFolders.
func Walk(roots []string, skip map[string]bool, fn func(path string, d fs.DirEntry) error) (Folders, error) {
	return walk(roots, skip, nil, nil, false, fn, nil)
}

// walk is Walk that also skips the folders at the exact paths in skipPaths
// (Folders.SkipHomeData, ruling R293). Like a folder skipped by name, such
// a folder is skipped only when the walk comes to it from a parent, so a
// root at one of these paths is read, because the person chose it on
// purpose; and it is never opened, so it is never listed as not read.
// skipped, when it is not nil, is given each folder that the walk skips by
// name (skipDirs or skip), but not one that it skips by path: the Dockerfile
// scan must know where a file that it did not read can be.
//
// With noWorktrees the walk does not enter a linked Git worktree that it
// comes to from a parent (IsLinkedWorktree; ruling R659). A root that is one
// is read, because the person chose it, and so is a folder that is a root
// and is also met below another root: it is read once, from its own root.
// Any root met below another root is read that way, whatever its name.
// Each other skipped worktree is in the Worktrees of the Folders that walk
// returns. It is not given to skipped, because the Dockerfile scan reads its
// Dockerfiles for the use of images itself.
//
// The walk does not enter a folder at an exact path in excludes, which the
// person excluded (Folders.Exclude, ruling R843), when it comes to it from a
// parent. Each one goes to the Excluded of the Folders that walk returns, in
// the form that the person's setting names (without the dataVolume prefix
// of a copy), and never to skipped: Flare must not look inside it in any
// way, so the Dockerfile scan must not list its names. This check comes
// before the skip by name and the worktree check, so an excluded folder
// named build, or one that is a worktree, is listed as excluded.
func walk(roots []string, skip map[string]bool, skipPaths, excludes []string, noWorktrees bool, fn func(path string, d fs.DirEntry) error, skipped func(dir string)) (Folders, error) {
	var unread Folders
	anyRead := false
	// Each distinct root is walked once, and the walk of one root does not
	// enter a folder that is another root: that root is walked on its own,
	// in full. Without this, a chosen folder inside another chosen folder
	// sent every file under it to fn twice.
	var distinct []string
	for _, r := range roots {
		if !slices.Contains(distinct, r) {
			distinct = append(distinct, r)
		}
	}
	roots = distinct
	for _, root := range roots {
		read := true
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if path != root && errors.Is(err, fs.ErrNotExist) {
					return fs.SkipDir
				}
				// A folder that cannot be listed must not stop the walk of
				// the others, but Flare did not look inside it, so it is
				// listed: without that, the findings stored under it would
				// look fixed (doubt-means-not-sure). WalkDir gives a folder
				// here after fn saw it, so a folder skipped by name never
				// comes here. A root that is gone comes here with no entry.
				unread.notReadAt(path, err)
				read = read && path != root
				return fs.SkipDir
			}
			if d.IsDir() {
				if path == root {
					return nil
				}
				// This comes before every skip rule: the person chose this
				// folder, so it is read in full from its own root whatever
				// its name or place, and the outer walk must not report it
				// as skipped (the Docker proof reads that report, R573).
				if slices.Contains(roots, path) {
					return fs.SkipDir
				}
				if slices.Contains(excludes, path) {
					shown := path
					if plain := strings.TrimPrefix(path, dataVolume); plain != path && slices.Contains(excludes, plain) {
						shown = plain
					}
					unread.Excluded = append(unread.Excluded, shown)
					return fs.SkipDir
				}
				if slices.Contains(skipPaths, path) {
					return fs.SkipDir
				}
				if skipDirs[d.Name()] || skip[d.Name()] {
					if skipped != nil {
						skipped(path)
					}
					return fs.SkipDir
				}
				if noWorktrees && IsLinkedWorktree(path) {
					unread.Worktrees = append(unread.Worktrees, path)
					return fs.SkipDir
				}
				return nil
			}
			// A root that is a file or a link now was replaced during the
			// scan, so it was not read.
			if path == root {
				unread.notReadAt(path, errNotAFolder)
				read = false
				return nil
			}
			// WalkDir does not follow links and reports them with the link type,
			// so this check is what keeps a link out of fn.
			if !d.Type().IsRegular() {
				return nil
			}
			return fn(path, d)
		})
		if err != nil {
			return unread, err
		}
		anyRead = anyRead || read
	}
	if len(roots) > 0 && !anyRead {
		return unread, fmt.Errorf("%w: %s", ErrNoFolder, strings.Join(unread.notRead, ", "))
	}
	return unread, nil
}

// errNotAFolder files a root that is no longer a folder as an error line.
var errNotAFolder = errors.New("not a folder")

// FindName lists the files under dir by name only, and returns the first
// regular file whose name match accepts, or "" when there is none. It opens
// no file and never follows a link, like Walk, so a link to a folder outside
// dir is not listed. The Dockerfile scan calls it for a folder that the walk
// skips by name (build, vendor, node_modules): it does not read the files
// there, but it must know whether one of them could use an image (this
// narrows rulings R559 and R573). A folder under dir that is gone when the
// listing comes to it was deleted during the scan, as in Walk, and dir
// itself gone gives "". Any other folder that cannot be listed is an error,
// because a file in it could match.
func FindName(dir string, match func(name string) bool) (string, error) {
	found := ""
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				if path == dir {
					return fs.SkipAll
				}
				return fs.SkipDir
			}
			return err
		}
		if !d.IsDir() && d.Type().IsRegular() && match(d.Name()) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}
