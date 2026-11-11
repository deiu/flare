package engine

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/match"
)

// go get refuses a command that names two modules when the fix version of one
// requires the other at a higher version than the command names, and it
// changes nothing (dry run 2, P1, ruling R641). The go.mod file of that fix
// version is in the module cache of this Mac when the module was downloaded
// before; its require lines say which version of the other module it needs.
// applyGoRequires moves the target of that other module up to it, so that the
// plan command and the single action of the module both name a version that
// go get accepts.
//
// It runs on every scan and outside the match cache, as applyParentRanges
// does, because the module cache changes while the cached match does not. It
// reads only require lines, from a regular file of at most maxGoModFile bytes,
// on a copy of the target. A file that is missing or cannot be read changes
// nothing: the target stays the one that the match step made, and the notes
// of the plan and the action say what to do (R642).

// maxGoModFile is the largest go.mod of a module cache that is read.
const maxGoModFile = 1 << 20

// maxRequireRounds ends the repeat of the pass. A raise can make another
// module need more, so the pass repeats until nothing moves; a cycle of
// modules that each need more of the other would never end otherwise.
const maxRequireRounds = 10

// goModCache is the module cache of this Mac: GOMODCACHE, else the default
// place under the home folder.
func goModCache(home string) string {
	if c := os.Getenv("GOMODCACHE"); c != "" {
		return c
	}
	if home != "" {
		return filepath.Join(home, "go", "pkg", "mod")
	}
	return ""
}

// goTarget is the fix of one Go match while the pass runs.
type goTarget struct {
	index    int    // the match in ms
	file     string // the go.mod of the project, as the scan stored it
	module   string
	version  string // without the "v"
	vPrefix  bool   // the fix version of the feed had a "v"
	own      string // the lowest version that fixes the flaw
	neededBy string
	neededAt string
}

// applyGoRequires raises the target of each Go module that a go.mod
// requirement of another fix target needs at a higher version. See above.
func applyGoRequires(ms []match.Match, modCache string) {
	if modCache == "" {
		return
	}
	var ts []*goTarget
	for i, m := range ms {
		if t := goTargetOf(i, m); t != nil {
			ts = append(ts, t)
		}
	}
	if len(ts) < 2 {
		return
	}
	cache := map[module.Version][]module.Version{}
	for round := 0; round < maxRequireRounds; round++ {
		moved := false
		for _, a := range ts {
			for _, req := range requiresOf(modCache, a.module, a.version, cache) {
				want := strings.TrimPrefix(req.Version, "v")
				for _, b := range ts {
					if b.file != a.file || b.module != req.Path || !raises(b, want) {
						continue
					}
					b.version = want
					if b.vPrefix {
						b.version = "v" + want
					}
					b.neededBy, b.neededAt = a.module, a.version
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}
	for _, t := range ts {
		if t.neededBy == "" {
			continue
		}
		// A copy, because the stored target is shared with the match cache.
		nt := &match.Target{From: t.own, Version: t.version, NeededBy: t.neededBy, NeededByVersion: t.neededAt}
		if old := ms[t.index].Target; old != nil && old.From == t.own {
			c := *old
			// What the walk found about its own version says nothing about
			// the raised one, so only the versions that it left stay.
			c.Version, c.StillHas, c.Blocked = t.version, nil, nil
			c.NeededBy, c.NeededByVersion = nt.NeededBy, nt.NeededByVersion
			nt = &c
		}
		ms[t.index].Target = nt
	}
}

// goTargetOf is the fix of a match of a Go module of a go.mod file, or nil
// when the match has none that go get could set: no fix, an unknown one, a
// standard library or a toolchain, a name that is not a module path, or a
// version that is not valid semver.
func goTargetOf(i int, m match.Match) *goTarget {
	c := m.Component
	if c.Ecosystem != "Go" || c.Dep == nil || filepath.Base(c.Dep.LockFile) != "go.mod" ||
		module.CheckPath(c.Name) != nil || m.Record.Kind != feed.KindVuln {
		return nil
	}
	fix := finding.FixOf(m)
	if fix.NoFix || fix.Unknown || fix.Version == "" || !semver.IsValid("v"+strings.TrimPrefix(fix.Version, "v")) {
		return nil
	}
	return &goTarget{
		index: i, file: c.Location.Repo + "\x00" + c.Dep.LockFile, module: c.Name,
		version: fix.Version, vPrefix: strings.HasPrefix(fix.Version, "v"), own: fix.OwnVersion(),
	}
}

// raises says that want is a valid version above the target of b, in the same
// major version. A requirement in another major version would change the line
// of the fix (R453), so it is left to the notes.
func raises(b *goTarget, want string) bool {
	w, cur := "v"+want, "v"+strings.TrimPrefix(b.version, "v")
	return semver.IsValid(w) && semver.Compare(w, cur) > 0 && semver.Major(w) == semver.Major(cur)
}

// requiresOf reads the require lines of the go.mod of one version of a module
// from the module cache download folder, or nil when it cannot be read.
func requiresOf(modCache, path, version string, cache map[module.Version][]module.Version) []module.Version {
	key := module.Version{Path: path, Version: version}
	if reqs, ok := cache[key]; ok {
		return reqs
	}
	reqs := readRequires(modCache, path, "v"+strings.TrimPrefix(version, "v"))
	cache[key] = reqs
	return reqs
}

func readRequires(modCache, path, version string) []module.Version {
	ep, err := module.EscapePath(path)
	if err != nil {
		return nil
	}
	ev, err := module.EscapeVersion(version)
	if err != nil {
		return nil
	}
	file := filepath.Join(modCache, "cache", "download", filepath.FromSlash(ep), "@v", ev+".mod")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxGoModFile {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil || len(data) > maxGoModFile {
		return nil
	}
	f, err := modfile.ParseLax(file, data, nil)
	if err != nil {
		return nil
	}
	reqs := make([]module.Version, 0, len(f.Require))
	for _, r := range f.Require {
		reqs = append(reqs, r.Mod)
	}
	return reqs
}
