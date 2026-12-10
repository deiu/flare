// Package watch builds the list of what the Flare app watches for file
// events: the folders of the app and Homebrew scans, the chosen code folders,
// what is left out of them, and the names that count. Every part comes from
// the scanners' own lists, so that the app and the scans share one list and
// the app keeps no copy (R586). The list is read from the engine at run time.
package watch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/homebrew"
	"github.com/deiu/flare/internal/inventory/lockfiles"
	"github.com/deiu/flare/internal/inventory/macapps"
)

// List is what the app watches. A list is never null in its JSON: an empty
// one is [].
type List struct {
	// AppFolders are the folders of the app and Homebrew scans that exist
	// now, resolved: an app or a tool that is added there is news.
	AppFolders []string `json:"app_folders"`
	// CodeFolders are the chosen code folders that can be read, resolved.
	CodeFolders []string `json:"code_folders"`
	// Exclude are the paths inside a code folder that the walk does not
	// enter and that the engine itself writes to, in the order that the app
	// gives to FSEvents (which takes only the first 8): the engine data
	// folder, home/Library, home/.Trash, the cloud folders, then the
	// folders that the person excluded (ruling R843).
	Exclude []string `json:"exclude"`
	// SkipNames are the folder names that the walk skips at any depth.
	SkipNames []string `json:"skip_names"`
	// CodeNames are the file names that count, as globs of `*` and literal
	// characters only (R587).
	CodeNames []string `json:"code_names"`
	// DataFolder is the engine data folder, resolved. A write there is the
	// engine's own and never news.
	DataFolder string `json:"data_folder"`
}

// Build makes the list for a Mac with this home folder and filesystem root
// (both are set only by tests), the engine data folder dataDir and the
// stored code folders and excluded folders. It reads folder names and
// nothing inside any file.
func Build(home, root, dataDir string, folders, excluded []string) List {
	l := List{
		AppFolders:  []string{},
		CodeFolders: []string{},
		Exclude:     []string{},
		SkipNames:   inventory.SkipDirNames(),
		DataFolder:  resolve(dataDir),
	}
	appDirs := append(macapps.Folders(root, home), homebrew.Folders(root)...)
	for _, d := range appDirs {
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			continue
		}
		r, err := filepath.EvalSymlinks(d)
		if err != nil {
			continue
		}
		if !slices.Contains(l.AppFolders, r) {
			l.AppFolders = append(l.AppFolders, r)
		}
	}

	resolved := inventory.ResolveFolders(folders).SkipHomeData(home).Exclude(excluded)
	l.CodeFolders = append(l.CodeFolders, resolved.Resolved...)
	// A path counts as excluded only inside a code folder, and not as the
	// code folder itself: a chosen folder inside Library or in a cloud
	// folder is read on purpose, and its parent is no exclusion (R293).
	// The person's excluded folders come last, so that the first 8, which
	// FSEvents takes, still hold the data folder and Library (R586, R843);
	// the app's classify applies them all. They are resolved as the walk
	// compares them.
	// An excluded folder that is a code folder too is read from its own
	// root, so it is no exclusion either.
	for _, p := range slices.Concat([]string{l.DataFolder}, resolved.SkipPaths(), resolved.ExcludePaths()) {
		if p != "" && insideOne(p, l.CodeFolders) && !slices.Contains(l.CodeFolders, p) && !slices.Contains(l.Exclude, p) {
			l.Exclude = append(l.Exclude, p)
		}
	}

	names := append(lockfiles.WatchNames(), docker.WatchNames()...)
	slices.Sort(names)
	l.CodeNames = slices.Compact(names)
	return l
}

// insideOne says whether path lies strictly below one of the folders.
func insideOne(path string, folders []string) bool {
	for _, f := range folders {
		if strings.HasPrefix(path, strings.TrimSuffix(f, string(filepath.Separator))+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// resolve makes a folder absolute and resolves its links. A folder that does
// not exist yet (a data folder before the first scan) is resolved up to its
// first part that exists, as the scans store paths.
func resolve(dir string) string {
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	rest := ""
	for cur := abs; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(cur) == cur {
			return abs
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}
