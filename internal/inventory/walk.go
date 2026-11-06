package inventory

import (
	"io/fs"
	"path/filepath"
)

// skipDirs are folders that hold generated or vendored files. A lock file in
// one of them describes someone else's code, not the person's own project, and
// walking them is slow. A "testdata" folder holds test inputs (the go tool
// never builds it), so a lock file or Dockerfile there is data and nothing in
// it is installed: the owner chose to skip it on 2026-11-06, after the flare
// repo showed a malicious package and many plan folders from its test inputs.
var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "vendor": true, "dist": true, "testdata": true,
	"build": true, "target": true, ".venv": true, "venv": true,
	"__pycache__": true, ".next": true, ".cache": true, "Pods": true,
	"DerivedData": true, ".terraform": true, ".gradle": true,
}

// Walk calls fn for every regular file under each root. It never follows a
// symbolic link: a link is skipped, so a link loop ends and a link to a folder
// outside the root is not read. The default folders in skipDirs are skipped,
// and so are the folder names in skip. A root that is itself a link is
// resolved once, because the person chose it.
func Walk(roots []string, skip map[string]bool, fn func(path string, d fs.DirEntry) error) error {
	for _, root := range roots {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return err
		}
		err = filepath.WalkDir(resolved, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				// An unreadable folder must not stop the walk of the others.
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path != resolved && (skipDirs[d.Name()] || skip[d.Name()]) {
					return fs.SkipDir
				}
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
			return err
		}
	}
	return nil
}
