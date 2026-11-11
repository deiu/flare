package engine

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// A pnpm lock file lists the children of each package by name and resolved
// version only, so the range that a parent asks for is not in it. The range
// is in the parent's own package.json, which pnpm keeps under
// node_modules/.pnpm when the project is installed on this Mac. A parent whose
// range allows no version at or above the fix holds the package, and the
// refresh command would do nothing (agent dry run 3, P3).
//
// The read happens on every scan, outside the lock file scan cache and the
// match cache, as applyInstalled does for the same reason: the node_modules
// folder can come and go while the lock file bytes, and so the cached
// component, stay the same. A cached range would be a wrong command when a
// person installs or removes dependencies. Only the matches of indirect pnpm
// packages read anything, and each parent file is read once for a scan.

// maxParentManifest is the largest package.json of a parent that is read.
const maxParentManifest = 1 << 20

var (
	pnpmNamePartRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]*$`)
	pnpmScopeRe    = regexp.MustCompile(`^@[A-Za-z0-9][A-Za-z0-9._~-]*$`)
	pnpmVersionRe  = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]*$`)
)

// applyParentRanges fills the empty range of the parents of the indirect pnpm
// packages of ms from the package.json of each parent on disk. A range that
// cannot be read safely stays "", which means not known, so the refresh
// command stays (doubt-means-not-sure). The component gets its own DepInfo
// and requirer list, because the ones it has are shared with the scan cache.
func applyParentRanges(ms []match.Match) {
	entries := map[string][]string{}
	type key struct{ folder, parent, version, child string }
	read := map[key]string{}
	for i := range ms {
		c := ms[i].Component
		if c.Dep == nil || filepath.Base(c.Dep.LockFile) != "pnpm-lock.yaml" || c.Location.Path == "" || c.Dep.Direct && c.Dep.DirectKnown {
			continue
		}
		folder := filepath.Dir(c.Location.Path)
		var rs []inventory.Requirer
		for j, r := range c.Dep.Requirers {
			if r.Root || r.Name == "" || r.Range != "" {
				continue
			}
			k := key{folder, r.Name, r.Version, c.Name}
			rng, done := read[k]
			if !done {
				rng = parentRange(folder, r, c.Name, entries)
				read[k] = rng
			}
			if rng == "" {
				continue
			}
			if rs == nil {
				rs = slices.Clone(c.Dep.Requirers)
			}
			rs[j].Range = rng
		}
		if rs == nil {
			continue
		}
		dep := *c.Dep
		dep.Requirers = rs
		ms[i].Component.Dep = &dep
	}
}

// parentRange returns the range that the package.json of the parent in
// folder declares for child, or "" when it cannot be read or says nothing.
// A name or version of the lock file that is not a plain one is never put in
// a path, because the lock file is data that Flare does not control. pnpm
// names the folder of an instance with a peer suffix "<name>@<version>_<peers>",
// and every instance of one version has the same package.json, so the first
// that can be read stands for all.
func parentRange(folder string, parent inventory.Requirer, child string, entries map[string][]string) string {
	if !safePnpmName(parent.Name) || !safePnpmName(child) || !pnpmVersionRe.MatchString(parent.Version) {
		return ""
	}
	store := filepath.Join(folder, "node_modules", ".pnpm")
	base := strings.ReplaceAll(parent.Name, "/", "+") + "@" + parent.Version
	cands := []string{base}
	list, ok := entries[store]
	if !ok {
		if des, err := os.ReadDir(store); err == nil {
			for _, d := range des {
				list = append(list, d.Name())
			}
		}
		entries[store] = list
	}
	variants := 0
	for _, n := range list {
		if strings.HasPrefix(n, base+"_") && variants < 5 {
			cands = append(cands, n)
			variants++
		}
	}
	for _, cand := range cands {
		file := filepath.Join(store, cand, "node_modules", filepath.FromSlash(parent.Name), "package.json")
		if rng, ok := rangeIn(file, child); ok {
			return rng
		}
	}
	return ""
}

// rangeIn reads the range of child from the dependencies or
// optionalDependencies of a package.json. It refuses a file that is not a
// regular file or is larger than maxParentManifest, and a range that is not
// a short printable string. An empty range is "*", as in npm and pnpm.
func rangeIn(file, child string) (string, bool) {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxParentManifest {
		return "", false
	}
	f, err := os.Open(file)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxParentManifest+1))
	if err != nil || len(b) > maxParentManifest {
		return "", false
	}
	var doc struct {
		Dependencies         map[string]json.RawMessage `json:"dependencies"`
		OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return "", false
	}
	for _, deps := range []map[string]json.RawMessage{doc.Dependencies, doc.OptionalDependencies} {
		raw, ok := deps[child]
		if !ok {
			continue
		}
		var rng string
		if json.Unmarshal(raw, &rng) != nil || len(rng) > 256 || !utf8.ValidString(rng) ||
			strings.ContainsFunc(rng, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return "", false
		}
		if strings.TrimSpace(rng) == "" {
			rng = "*"
		}
		return rng, true
	}
	return "", false
}

// safePnpmName says that a package name is a plain name or a plain scope and
// name, so it can be a part of a path under node_modules.
func safePnpmName(name string) bool {
	scope, rest, scoped := strings.Cut(name, "/")
	if !scoped {
		return pnpmNamePartRe.MatchString(name)
	}
	return pnpmScopeRe.MatchString(scope) && pnpmNamePartRe.MatchString(rest)
}
