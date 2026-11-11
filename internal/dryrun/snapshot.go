package dryrun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxListed caps every list of paths that a proof names.
const maxListed = 20

// maxFiles caps the list of changed files of one copy in summary.json.
const maxFiles = 50

// sourceSnapshot is the state of one source repo folder: a short hash of the
// metadata of every entry under it (type, size, mode, modified time and link
// target), by path relative to the folder, the whole tree including .git and
// node_modules. The proof compares two of them; the hash keeps the file
// small, and the path lets the comparison name what changed.
type sourceSnapshot struct {
	Path    string            `json:"path"`
	Count   int               `json:"count"`
	Entries map[string]string `json:"entries"`
}

// sourcesFile is sources.json. It lives in the run folder, outside the
// folder of the agent, because the agent must not be able to change what the
// proof compares with.
type sourcesFile struct {
	Sources []sourceSnapshot `json:"sources"`
}

// entryHash describes one entry. A directory has no size, because that
// changes with the file system and not with the content.
func entryHash(fi fs.FileInfo, target string) string {
	size := fi.Size()
	if fi.IsDir() {
		size = 0
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s", fi.Mode().Type(), size, fi.Mode().Perm(), fi.ModTime().UnixNano(), target)))
	return hex.EncodeToString(h[:8])
}

// takeSnapshot walks root without following a link and hashes each entry. An
// entry that cannot be read is recorded as such, so that the same problem in
// both snapshots is no difference, and a new problem is one.
func takeSnapshot(root string) sourceSnapshot {
	s := sourceSnapshot{Path: root, Entries: map[string]string{}}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		if err != nil {
			s.Entries[rel] = "unreadable"
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			s.Entries[rel] = "unreadable"
			return nil
		}
		target := ""
		if fi.Mode()&fs.ModeSymlink != 0 {
			target, _ = os.Readlink(p)
		}
		s.Entries[rel] = entryHash(fi, target)
		return nil
	})
	s.Count = len(s.Entries)
	return s
}

// SourceChange is what differs in one source repo folder between prepare and
// finish. Paths holds at most maxListed of them, sorted.
type SourceChange struct {
	Path    string   `json:"path"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Changed int      `json:"changed"`
	Paths   []string `json:"paths"`
}

// compareSnapshots returns the difference of two snapshots of one folder, or
// nil when they are equal.
func compareSnapshots(before, after sourceSnapshot) *SourceChange {
	c := SourceChange{Path: before.Path}
	var paths []string
	for p, h := range before.Entries {
		switch ah, ok := after.Entries[p]; {
		case !ok:
			c.Removed++
			paths = append(paths, "removed: "+p)
		case ah != h:
			c.Changed++
			paths = append(paths, "changed: "+p)
		}
	}
	for p := range after.Entries {
		if _, ok := before.Entries[p]; !ok {
			c.Added++
			paths = append(paths, "added: "+p)
		}
	}
	if c.Added+c.Removed+c.Changed == 0 {
		return nil
	}
	sort.Strings(paths)
	if len(paths) > maxListed {
		paths = paths[:maxListed]
	}
	c.Paths = paths
	return &c
}

func writeSources(sb sandbox, snaps []sourceSnapshot) error {
	b, err := json.Marshal(sourcesFile{Sources: snaps})
	if err != nil {
		return err
	}
	return sb.writeFile(filepath.Join(sb.dir, "sources.json"), b, 0o600)
}

func readSources(run string) ([]sourceSnapshot, error) {
	b, err := os.ReadFile(filepath.Join(run, "sources.json"))
	if err != nil {
		return nil, err
	}
	var f sourcesFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	return f.Sources, nil
}

// bulkNames are the folders (and a .git entry of any kind) whose content a
// copy comparison counts and never lists: dependency installs, caches and
// the git folder, where one install changes thousands of files.
var bulkNames = map[string]bool{
	"node_modules": true, ".git": true, ".venv": true, "venv": true,
	"__pycache__": true, ".tox": true, "target": true, ".gradle": true,
}

// bulkOf returns the first path element of rel that is a bulk name, or "".
func bulkOf(rel string) string {
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if bulkNames[part] {
			return part
		}
	}
	return ""
}

// FileChange is one file of a copy that differs from its source.
type FileChange struct {
	Path   string `json:"path"`
	Change string `json:"change"` // added, removed or changed
}

// BulkCount counts the changes under the bulk folders of one name.
type BulkCount struct {
	Name    string `json:"name"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Changed int    `json:"changed"`
}

// treeEntry is one entry of a folder, for the comparison of a copy.
type treeEntry struct {
	path   string
	info   fs.FileInfo
	target string
}

func listTree(root string) map[string]treeEntry {
	m := map[string]treeEntry{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || err != nil {
			if err != nil && d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		e := treeEntry{path: p, info: fi}
		if fi.Mode()&fs.ModeSymlink != 0 {
			e.target, _ = os.Readlink(p)
		}
		m[rel] = e
		return nil
	})
	return m
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// sameContent reports whether two regular files hold the same bytes.
func sameContent(a, b string) bool {
	ha, err1 := fileHash(a)
	hb, err2 := fileHash(b)
	return err1 == nil && err2 == nil && ha == hb
}

// RepoDiff is the change of one copy against its source, made in Go from the
// two folders and with no git command: git would run the programs of the
// repo's config, and a copy is a place where the agent could have set one.
// A file counts as changed when its size, its type, its mode or its content
// differs. For a file in a bulk folder a size and a modified time that are
// equal count as the same (a clone keeps the modified time, and a write moves
// it), because hashing every file of node_modules is not worth the time.
// Links are compared after the rewrite of prepare (rewriteLink). The .git
// folder is a bulk folder, so its count holds the few changes that prepare
// itself makes there (the push settings, the paths of worktrees).
type RepoDiff struct {
	Copy    string       `json:"copy"`
	Source  string       `json:"source"`
	Added   int          `json:"added"`
	Removed int          `json:"removed"`
	Changed int          `json:"changed"`
	Files   []FileChange `json:"files"`
	Bulk    []BulkCount  `json:"bulk"`
}

// diffCopy compares the copy dst with its source folder src (resolved, as
// baseline.json holds it).
func diffCopy(src, dst string) RepoDiff {
	d := RepoDiff{Copy: dst, Source: src, Files: []FileChange{}, Bulk: []BulkCount{}}
	before, after := listTree(src), listTree(dst)
	bulk := map[string]*BulkCount{}
	note := func(rel, change string) {
		if name := bulkOf(rel); name != "" {
			b := bulk[name]
			if b == nil {
				b = &BulkCount{Name: name}
				bulk[name] = b
			}
			switch change {
			case "added":
				b.Added++
			case "removed":
				b.Removed++
			default:
				b.Changed++
			}
			return
		}
		switch change {
		case "added":
			d.Added++
		case "removed":
			d.Removed++
		default:
			d.Changed++
		}
		d.Files = append(d.Files, FileChange{Path: rel, Change: change})
	}
	for rel, b := range before {
		a, ok := after[rel]
		switch {
		case !ok:
			note(rel, "removed")
		case !sameEntry(rel, b, a, src, dst):
			note(rel, "changed")
		}
	}
	for rel := range after {
		if _, ok := before[rel]; !ok {
			note(rel, "added")
		}
	}
	sort.Slice(d.Files, func(i, j int) bool { return d.Files[i].Path < d.Files[j].Path })
	if len(d.Files) > maxFiles {
		d.Files = d.Files[:maxFiles]
	}
	for _, b := range bulk {
		d.Bulk = append(d.Bulk, *b)
	}
	sort.Slice(d.Bulk, func(i, j int) bool { return d.Bulk[i].Name < d.Bulk[j].Name })
	return d
}

func sameEntry(rel string, b, a treeEntry, src, dst string) bool {
	if b.info.Mode().Type() != a.info.Mode().Type() {
		return false
	}
	switch {
	case a.info.Mode()&fs.ModeSymlink != 0:
		return a.target == rewriteLink(b.target, src, dst)
	case !a.info.Mode().IsRegular():
		return true // a folder or a special file: only its existence counts
	}
	if a.info.Size() != b.info.Size() || a.info.Mode().Perm() != b.info.Mode().Perm() {
		return false
	}
	if bulkOf(rel) != "" && a.info.ModTime().Equal(b.info.ModTime()) {
		return true
	}
	return sameContent(b.path, a.path)
}

// rewriteLink returns the target that a link of the source has in the copy.
// An absolute target inside the source folder src moves to the same place
// in the copy dst; every other target stays. The folder of the target is
// resolved first, because the macOS temporary folders are links, so that
// /var/x and /private/var/x are one place; the last element is not resolved,
// so a link to a link stays a link to that link.
func rewriteLink(target, src, dst string) string {
	if !filepath.IsAbs(target) {
		return target
	}
	dir, err := resolvePath(filepath.Dir(target))
	if err != nil {
		return target
	}
	full := filepath.Join(dir, filepath.Base(target))
	if !inside(src, full) {
		return target
	}
	return filepath.Join(dst, strings.TrimPrefix(full, src))
}
