package engine

import (
	"io"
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
	index   int    // the match in ms
	file    string // the go.mod of the project, as the scan stored it
	module  string
	version string // without the "v" unless the feed had it
	vPrefix bool   // the fix version of the feed had a "v"
	own     string // the lowest version that fixes the flaw
	raised  bool
	// has lists the records that affect the raised version with proof, from
	// the check that the pass makes before it raises.
	has []string
	// cause is the target whose version needs the raised version. The note
	// is built from its final version, after the pass is done.
	cause *goTarget
}

// recordSource gives the records of one package; edb.DB is one.
type recordSource interface {
	RecordsFor(ecosystem, name string) ([]feed.Record, error)
}

// applyGoRequires raises the target of each Go module that a go.mod
// requirement of another fix target needs at a higher version. See above.
//
// The raised version is checked against the records of its module with
// match.ProvenAt, as the walk of R614 checks a version. A malicious record
// at the raised version stops the raise, so the notes of R642 stay. Any other
// record does not, because go get cannot work without the raise, and the
// records go in the note. The pass follows the matches, not the findings that
// are shown: marks and tiers are applied to findings later, so a hidden flaw
// can still raise a module.
func applyGoRequires(recs recordSource, ms []match.Match, modCache string) {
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
	records := map[string][]feed.Record{}
	recordsOf := func(name string) ([]feed.Record, bool) {
		if r, ok := records[name]; ok {
			return r, r != nil
		}
		r, err := recs.RecordsFor("Go", name)
		if err != nil || r == nil {
			r = nil
		}
		records[name] = r
		return r, r != nil
	}
	for round := 0; round < maxRequireRounds; round++ {
		moved := false
		for _, a := range ts {
			for _, req := range requiresOf(modCache, a.module, a.version, cache) {
				want := strings.TrimPrefix(req.Version, "v")
				for _, b := range ts {
					if b.file != a.file || b.module != req.Path || !raises(b, want) {
						continue
					}
					var has []string
					if r, ok := recordsOf(b.module); ok {
						var malicious bool
						if has, malicious = match.ProvenAt(ms[b.index].Component, r, want); malicious {
							continue
						}
					}
					b.version = want
					if b.vPrefix {
						b.version = "v" + want
					}
					b.raised, b.has, b.cause = true, has, a
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}
	for _, t := range ts {
		if !t.raised {
			continue
		}
		by := finalCause(modCache, ts, t, cache)
		// A copy, because the stored target is shared with the match cache.
		nt := &match.Target{From: t.own, Version: t.version}
		if old := ms[t.index].Target; old != nil && old.From == t.own {
			c := *old
			nt = &c
		}
		// What the walk found about its own version says nothing about the
		// raised one, so only the versions that it left stay; the records of
		// the raised version replace what the walk still had.
		nt.Version, nt.StillHas, nt.Blocked = t.version, t.has, nil
		nt.NeededBy, nt.NeededByVersion = by.module, by.version
		ms[t.index].Target = nt
	}
}

// finalCause gives the target whose final version needs the final version of
// t, so that the note names versions that the fix really has. A target that
// raised t can be raised itself in a later round, and a requirement is then
// read again from its new go.mod; when none of the final versions needs it,
// the one that raised it stands.
func finalCause(modCache string, ts []*goTarget, t *goTarget, cache map[module.Version][]module.Version) *goTarget {
	for _, a := range ts {
		if a.file != t.file {
			continue
		}
		for _, req := range requiresOf(modCache, a.module, a.version, cache) {
			if req.Path == t.module && strings.TrimPrefix(req.Version, "v") == strings.TrimPrefix(t.version, "v") {
				return a
			}
		}
	}
	return t.cause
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
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxGoModFile+1))
	if err != nil || len(data) > maxGoModFile {
		return nil
	}
	mf, err := modfile.ParseLax(file, data, nil)
	if err != nil {
		return nil
	}
	reqs := make([]module.Version, 0, len(mf.Require))
	for _, r := range mf.Require {
		reqs = append(reqs, r.Mod)
	}
	return reqs
}
