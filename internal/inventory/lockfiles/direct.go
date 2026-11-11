package lockfiles

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/deiu/flare/internal/inventory"
	"golang.org/x/mod/modfile"
	"gopkg.in/yaml.v3"
)

// depInfo says which dependencies of one lock file are direct, which are dev,
// and which do not come from the public registry. OSV-Scalibr does not give
// the first two, so they are read from the manifest next to the lock file and
// from the lock file graph. A zero depInfo means the manifest is missing:
// nothing is known, and the blast radius then assumes the worst.
type depInfo struct {
	known bool
	// all marks a format where every entry is direct (requirements.txt).
	all bool
	// names holds the direct names; for Go the value is false for an indirect
	// requirement.
	names map[string]bool
	// norm puts a name in the form of the keys of names (PyPI only).
	norm func(string) string
	// goMod marks a go.mod, where the "stdlib" entry is the toolchain.
	goMod bool
	// workspaces is true when the project has workspace members. A package
	// that the root manifest does not list may be a direct dependency of a
	// member, so it is unknown rather than transitive.
	workspaces bool
	// devSection holds the names (normalized) that a Pipfile lists under
	// [dev-packages] and not under [packages].
	devSection map[string]bool
	// localReplaced maps the folder path that the go.mod extractor reports (the
	// target of a replace directive that points at a local folder) to the
	// module that was required.
	localReplaced map[string]modRef
	// runtime holds "name@version" of every package that a runtime root
	// reaches. It is used only when graph is true.
	runtime map[string]bool
	graph   bool
	// chains maps "name@version" to the shortest chain from a direct
	// dependency, for a version that only a parent brings in. Such a version
	// is not direct, even when the root manifest lists another version of
	// the same name.
	chains map[string][]string
	// nonRegistry holds "name@version" of the npm packages that the lock file
	// says come from a path or a workspace. foreignPackages finds the other
	// sources that are not the public registry, for every format.
	nonRegistry map[string]bool
	// lockKeys maps "name@version" to the "packages" keys of its copies in an
	// npm lock file. A lock file with no "packages" map gives none.
	lockKeys map[string][]string
	// requirers maps "name@version" to the packages that ask for it in an npm
	// lock file.
	requirers map[string][]inventory.Requirer
	// importers maps "name@version" of each package that a pnpm importer
	// lists to the manifest of the first importer that lists it ("" for an
	// importer outside the lock folder). It is nil when the lock file has no
	// importers, and then names decides.
	importers map[string]string
	// directNames holds the names that a pnpm importer lists, or that the
	// root package.json lists when the lock file has no importers. A pnpm
	// refresh command must not mix these names with the others, because
	// pnpm 10 and 11.0 to 11.7 then update only the direct ones (agent dry
	// run 3, P3). It is nil for every other lock file.
	directNames map[string]bool
	// peerOf holds, for a pnpm package that is only an auto-installed peer,
	// the "name@version" of the packages that it is a peer of (pnpmPeerOnly).
	peerOf map[string][]string
	// overrides holds the usable entries of the "overrides" map of a pnpm
	// lock file, by key (pnpmOverrides). It is nil for every other lock file.
	overrides map[string]string
}

// modRef is a required Go module.
type modRef struct{ path, version string }

func (d depInfo) direct(name, version string) (direct, known bool) {
	if !d.known {
		return false, false
	}
	if d.all {
		return true, true
	}
	// A pnpm lock file lists every importer of the workspace in full, with
	// the version it resolved, so a version that no importer lists is known
	// not direct, even when an importer lists another version of the name
	// (ruling R435).
	if d.importers != nil {
		_, ok := d.importers[name+"@"+version]
		return ok, true
	}
	if d.goMod && name == "stdlib" {
		// The Go toolchain entry that the go.mod extractor adds for the go line.
		return true, true
	}
	if d.norm != nil {
		name = d.norm(name)
	}
	if d.names[name] {
		return true, true
	}
	if d.workspaces {
		return false, false
	}
	return false, true
}

// overridesOf gives the entries of the overrides map of a pnpm lock file whose
// key names the package, the entries with a range first (by range, so that the
// order is the same in every scan, because the component is hashed for the
// match cache) and the plain name last. Which one applies depends on the
// installed version, the fix and the directness, so finding decides it with
// its own range reader (ruling R643).
func (d depInfo) overridesOf(name string) []inventory.Override {
	var ranged, plain []inventory.Override
	for _, k := range slices.Sorted(maps.Keys(d.overrides)) {
		n, rng := splitOverrideKey(k)
		switch {
		case n != name:
		case rng == "":
			plain = append(plain, inventory.Override{Value: d.overrides[k]})
		default:
			ranged = append(ranged, inventory.Override{Range: rng, Value: d.overrides[k]})
		}
	}
	return append(ranged, plain...)
}

// splitOverrideKey splits a pnpm override key into the package name and the
// range, which is "" for a key that is the name only. A scoped name starts
// with "@", which is not the separator.
func splitOverrideKey(k string) (name, rng string) {
	i := strings.Index(k, "@")
	if i == 0 {
		i = strings.Index(k[1:], "@")
		if i >= 0 {
			i++
		}
	}
	if i < 0 {
		return k, ""
	}
	return k[:i], k[i+1:]
}

// maxOverrideBytes is the limit of a key or a value of an override that
// Flare keeps, the same as the limit of a parent range (ruling R617).
const maxOverrideBytes = 256

// pnpmOverrides reads the "overrides" map of a pnpm lock file. It leaves out
// a key with a parent selector ("a>b"), and a key or value that is empty, is
// over 256 bytes or has a character that is not printable: the lock file is
// data that Flare does not control, and the value goes into a sentence.
func pnpmOverrides(lock []byte) map[string]string {
	var doc struct {
		Overrides map[string]string `yaml:"overrides"`
	}
	if yaml.Unmarshal(lock, &doc) != nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range doc.Overrides {
		if k == "" || v == "" || hasParentSelector(k) || !overrideText(k) || !overrideText(v) {
			continue
		}
		out[k] = v
	}
	return out
}

// hasParentSelector says that an override key names a parent ("a>b"). A ">"
// is also part of a range ("uuid@>=8.0.0 <11.1.1", the form that Flare writes
// in its own snippet), where it follows "@", a space or "|", or is followed
// by "=".
func hasParentSelector(k string) bool {
	for i := 1; i < len(k); i++ {
		if k[i] == '>' && !strings.ContainsRune("@ |", rune(k[i-1])) && (i+1 == len(k) || k[i+1] != '=') {
			return true
		}
	}
	return false
}

func overrideText(s string) bool {
	return len(s) <= maxOverrideBytes && utf8.ValidString(s) &&
		!strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// nameDirect says whether a pnpm importer lists the name, at any version.
func (d depInfo) nameDirect(name string) bool { return d.directNames[name] }

// peerDirect gives the names among the "name@version" parents that an
// importer lists, sorted and with no repeat.
func (d depInfo) peerDirect(parents []string) []string {
	var out []string
	for _, p := range parents {
		if i := strings.LastIndex(p, "@"); i > 0 && d.directNames[p[:i]] && !slices.Contains(out, p[:i]) {
			out = append(out, p[:i])
		}
	}
	slices.Sort(out)
	return out
}

// dev says whether a package is reachable from no runtime root. It is false
// whenever the lock file cannot give the graph.
func (d depInfo) dev(name, version string) bool {
	return d.graph && !d.runtime[name+"@"+version]
}

// inDevSection says whether the manifest lists name only in its dev section.
func (d depInfo) inDevSection(name string) bool {
	return d.devSection[normalizePyPI(name)]
}

func (d depInfo) isNonRegistry(name, version string) bool {
	if d.norm != nil {
		name = d.norm(name)
	}
	return d.nonRegistry[name+"@"+version]
}

func loadDirect(id, lockName string, lock, manifest []byte) (depInfo, error) {
	switch id {
	case fmtNPM, fmtYarn, fmtPnpm:
		return loadNode(id, lock, manifest)
	case fmtRequirements:
		return depInfo{known: true, all: true}, nil
	case fmtPoetry, fmtUV:
		// The packages from git, a path or another index are found by
		// foreignPackages, which needs no manifest.
		return loadTOML(manifest, pyprojectNames)
	case fmtPipfile:
		d, err := loadTOML(manifest, pipfileNames)
		if err != nil {
			return d, err
		}
		d.devSection = pipfileDevSection(manifest)
		return d, nil
	case fmtGoMod:
		return loadGoMod(lockName, manifest)
	}
	return depInfo{}, nil
}

// loadNode reads package.json and the lock file of an npm, Yarn or pnpm
// project. A nil manifest means that there is no package.json; only a pnpm
// lock file with importers can say which packages are direct then, because
// it holds what each importer lists.
func loadNode(id string, lock, manifest []byte) (depInfo, error) {
	var pkg struct {
		Dependencies         map[string]json.RawMessage `json:"dependencies"`
		DevDependencies      map[string]json.RawMessage `json:"devDependencies"`
		OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
		Workspaces           json.RawMessage            `json:"workspaces"`
	}
	if manifest != nil {
		if err := json.Unmarshal(manifest, &pkg); err != nil {
			return depInfo{}, err
		}
	} else if id != fmtPnpm {
		return depInfo{}, nil
	}
	d := depInfo{known: true, names: map[string]bool{}}
	for _, m := range []map[string]json.RawMessage{pkg.Dependencies, pkg.OptionalDependencies, pkg.DevDependencies} {
		for n := range m {
			d.names[n] = true
		}
	}
	d.workspaces = len(pkg.Workspaces) > 0 && string(pkg.Workspaces) != "null" && string(pkg.Workspaces) != "[]"
	switch id {
	case fmtNPM:
		d.chains, d.nonRegistry, d.lockKeys, d.requirers = npmLockInfo(lock)
	case fmtPnpm:
		ids, count := pnpmImporters(lock)
		if count == 0 && manifest == nil {
			return depInfo{}, nil
		}
		d.importers = ids
		d.overrides = pnpmOverrides(lock)
		d.runtime, d.graph = pnpmRuntime(lock)
		// pnpm reads the members of a workspace from pnpm-workspace.yaml, never
		// from the "workspaces" field of package.json, and a lock file of a
		// workspace has one importer for each member, so the importers decide.
		d.workspaces = count > 1
		var imported map[string]bool
		d.chains, d.requirers, imported = pnpmGraph(lock)
		d.directNames = d.names
		if count > 0 {
			d.directNames = imported
		}
		d.peerOf = pnpmPeerOnly(lock, d.directNames)
	case fmtYarn:
		var roots []string
		for n, raw := range pkg.Dependencies {
			roots = append(roots, n+"@"+rawString(raw))
		}
		for n, raw := range pkg.OptionalDependencies {
			roots = append(roots, n+"@"+rawString(raw))
		}
		if !d.workspaces {
			d.runtime, d.graph = yarnRuntime(lock, roots)
		}
	}
	return d, nil
}

func rawString(r json.RawMessage) string {
	var s string
	_ = json.Unmarshal(r, &s)
	return s
}

type npmLockEntry struct {
	Name                 string            `json:"name"`
	Version              string            `json:"version"`
	Resolved             string            `json:"resolved"`
	Link                 bool              `json:"link"`
	Dependencies         map[string]string `json:"dependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
}

// npmLockInfo reads a lockfileVersion 2 or 3 lock file. It returns, first, the
// shortest chain of package names from a direct dependency to each installed
// package, found breadth first by resolving each dependency the way Node does
// (the nearest node_modules folder up the tree that has it). Second, the
// packages that are local: a "file:" source or a folder outside node_modules,
// such as a workspace member. Third, the "packages" keys of the copies of
// each package. Fourth, the packages that ask for each package (requirers). A
// lock file without a "packages" map (lockfileVersion 1) gives none of them.
func npmLockInfo(lock []byte) (chains map[string][]string, local map[string]bool, keys map[string][]string, requirers map[string][]inventory.Requirer) {
	var doc struct {
		Packages map[string]npmLockEntry `json:"packages"`
	}
	if json.Unmarshal(lock, &doc) != nil || len(doc.Packages) == 0 {
		return nil, nil, nil, nil
	}
	pk := doc.Packages
	local = map[string]bool{}
	keys = map[string][]string{}
	for key, e := range pk {
		if key == "" || e.Link {
			continue
		}
		if !strings.HasPrefix(key, "node_modules/") && !strings.Contains(key, "/node_modules/") || strings.HasPrefix(e.Resolved, "file:") {
			name := e.Name
			if name == "" {
				name = nodeName(key)
			}
			local[name+"@"+e.Version] = true
			continue
		}
		// An alias has the real name in "name", and the folder of the alias
		// as its key, so the key is what says where npm put the copy.
		name := e.Name
		if name == "" {
			name = nodeName(key)
		}
		id := name + "@" + e.Version
		keys[id] = append(keys[id], key)
	}
	for _, ks := range keys {
		sort.Strings(ks)
	}
	requirers = npmRequirers(pk, keys)
	root, ok := pk[""]
	if !ok {
		return nil, local, keys, requirers
	}
	chainOf := map[string][]string{}
	var queue []string
	visit := func(from, name string, parent []string) {
		key, ok := resolveNode(pk, from, name)
		if !ok {
			return
		}
		if _, done := chainOf[key]; done {
			return
		}
		chainOf[key] = append(append([]string(nil), parent...), name)
		queue = append(queue, key)
	}
	for _, deps := range []map[string]string{root.Dependencies, root.DevDependencies, root.OptionalDependencies} {
		for name := range deps {
			visit("", name, nil)
		}
	}
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		for _, deps := range []map[string]string{pk[key].Dependencies, pk[key].OptionalDependencies} {
			for name := range deps {
				visit(key, name, chainOf[key])
			}
		}
	}
	chains = map[string][]string{}
	atRoot := map[string]bool{}
	for key, chain := range chainOf {
		id := nodeName(key) + "@" + pk[key].Version
		if len(chain) < 2 {
			atRoot[id] = true
			continue
		}
		if old, ok := chains[id]; !ok || len(chain) < len(old) {
			chains[id] = chain
		}
	}
	// A version that the root manifest reaches itself has no chain, even when
	// a parent also has a copy of it, because the scan reads a chain as "a
	// parent brings this version in, so it is not direct".
	for id := range atRoot {
		delete(chains, id)
	}
	return chains, local, keys, requirers
}

// npmRequirers finds, for each package, the entries of the lock file whose
// "dependencies" or "optionalDependencies" resolve to one of its copies the
// way Node does (resolveNode, the rule that the chains use too). The project
// ("" key) counts with its "devDependencies" too, because npm installs them
// for the project. Three kinds of entries are left out, and each leaves out
// only a claim, so the fix command stays the refresh command that Flare gave
// before (doubt-means-not-sure):
//   - "devDependencies" of a package, which npm does not install;
//   - "peerDependencies", because a peer range is a claim of compatibility
//     that a person can set aside (--legacy-peer-deps, or an override), and
//     npm reports a peer conflict as an error that the person sees, not as
//     an update that silently does nothing;
//   - a workspace member or a linked folder, which has no version that a
//     person updates with a package name.
func npmRequirers(pk map[string]npmLockEntry, keys map[string][]string) map[string][]inventory.Requirer {
	// copyOf says which package id each key of a copy has, so that an alias
	// (a folder with another name than the package) is read right.
	copyOf := map[string]string{}
	for id, ks := range keys {
		for _, k := range ks {
			copyOf[k] = id
		}
	}
	out := map[string][]inventory.Requirer{}
	add := func(from string, r inventory.Requirer, deps ...map[string]string) {
		for _, m := range deps {
			for name, rng := range m {
				target, ok := resolveNode(pk, from, name)
				id, isCopy := copyOf[target]
				if !ok || !isCopy {
					continue
				}
				r.Range = rng
				if !slices.Contains(out[id], r) {
					out[id] = append(out[id], r)
				}
			}
		}
	}
	for key, e := range pk {
		switch {
		case key == "":
			add(key, inventory.Requirer{Root: true}, e.Dependencies, e.OptionalDependencies, e.DevDependencies)
		case e.Link:
		default:
			if _, isCopy := copyOf[key]; !isCopy {
				continue
			}
			name := e.Name
			if name == "" {
				name = nodeName(key)
			}
			add(key, inventory.Requirer{Name: name, Version: e.Version}, e.Dependencies, e.OptionalDependencies)
		}
	}
	for _, rs := range out {
		slices.SortFunc(rs, func(a, b inventory.Requirer) int {
			if a.Root != b.Root {
				if a.Root {
					return -1
				}
				return 1
			}
			return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Version, b.Version), strings.Compare(a.Range, b.Range))
		})
	}
	return out
}

// resolveNode finds the lock entry that a dependency of the package at key
// "from" resolves to, trying the nested node_modules first.
func resolveNode(pk map[string]npmLockEntry, from, name string) (string, bool) {
	for {
		cand := "node_modules/" + name
		if from != "" {
			cand = from + "/" + cand
		}
		if _, ok := pk[cand]; ok {
			return cand, true
		}
		if from == "" {
			return "", false
		}
		i := strings.LastIndex(from, "node_modules/")
		if i <= 0 {
			from = ""
		} else {
			from = strings.TrimSuffix(from[:i], "/")
		}
	}
}

func nodeName(key string) string {
	if i := strings.LastIndex(key, "node_modules/"); i >= 0 {
		return key[i+len("node_modules/"):]
	}
	return path.Base(key)
}

// pnpmDep reads an importer entry, which is a map with "version" in lockfile
// v9 and a plain string before.
type pnpmDep struct{ Version, Specifier string }

func (p *pnpmDep) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		p.Version = n.Value
		return nil
	}
	var m struct {
		Version   string `yaml:"version"`
		Specifier string `yaml:"specifier"`
	}
	if err := n.Decode(&m); err != nil {
		return err
	}
	p.Version, p.Specifier = m.Version, m.Specifier
	return nil
}

type pnpmLock struct {
	Importers map[string]struct {
		Dependencies         map[string]pnpmDep `yaml:"dependencies"`
		OptionalDependencies map[string]pnpmDep `yaml:"optionalDependencies"`
		DevDependencies      map[string]pnpmDep `yaml:"devDependencies"`
	} `yaml:"importers"`
	Snapshots map[string]struct {
		Dependencies         map[string]string `yaml:"dependencies"`
		OptionalDependencies map[string]string `yaml:"optionalDependencies"`
	} `yaml:"snapshots"`
	// Settings and Packages are read only for the peer check (pnpmPeerOnly).
	Settings struct {
		AutoInstallPeers bool `yaml:"autoInstallPeers"`
	} `yaml:"settings"`
	Packages map[string]struct {
		PeerDependencies     map[string]string `yaml:"peerDependencies"`
		PeerDependenciesMeta map[string]struct {
			Optional bool `yaml:"optional"`
		} `yaml:"peerDependenciesMeta"`
	} `yaml:"packages"`
}

// pnpmPeerOnly finds the packages of a pnpm lock file that are there only as
// auto-installed peers, and returns the "name@version" of the parents for
// each such "name@version" (agent dry run 2, P13, ruling R656). It is only
// what the lock file shows, and it needs all of: the setting
// "autoInstallPeers: true"; no importer lists the name (direct names; the
// peer is then not one that a project asked for); a parent whose snapshot
// lists the package; and, for each snapshot that lists it, a peer
// dependency of that package with the same name, not optional (pnpm
// installs no optional peer). A snapshot that lists the package as a plain
// dependency makes it a real dependency that an override moves, so then it
// is no peer, and any doubt gives no entry. An alias is never a peer.
func pnpmPeerOnly(lock []byte, direct map[string]bool) map[string][]string {
	var doc pnpmLock
	if yaml.Unmarshal(lock, &doc) != nil || len(doc.Importers) == 0 || !doc.Settings.AutoInstallPeers {
		return nil
	}
	parents := map[string][]string{}
	notPeer := map[string]bool{}
	for key, snap := range doc.Snapshots {
		if i := strings.Index(key, "("); i >= 0 {
			key = key[:i]
		}
		key = strings.Trim(key, "'")
		pname, pver, ok := cutLastAt(key)
		if !ok {
			continue
		}
		pkg := doc.Packages[key]
		for _, deps := range []map[string]string{snap.Dependencies, snap.OptionalDependencies} {
			for n, v := range deps {
				id, ok := pnpmID(n, v)
				if !ok {
					continue
				}
				_, isPeer := pkg.PeerDependencies[n]
				plain, _, _ := strings.Cut(v, "(")
				if !isPeer || pkg.PeerDependenciesMeta[n].Optional || id != n+"@"+plain {
					notPeer[id] = true
					continue
				}
				if parent := pname + "@" + pver; !slices.Contains(parents[id], parent) {
					parents[id] = append(parents[id], parent)
				}
			}
		}
	}
	out := map[string][]string{}
	for id, ps := range parents {
		name, _, _ := cutLastAt(id)
		if notPeer[id] || direct[name] {
			continue
		}
		slices.Sort(ps)
		out[id] = ps
	}
	return out
}

// pnpmImporters reads what each importer of a pnpm lock file lists in its
// dependencies, devDependencies and optionalDependencies, and returns the
// "name@version" of each listed package with the manifest of the first
// importer that lists it, and the number of importers. The root importer "."
// comes first and the others follow in sorted order: a map has no order, and
// the manifest must be the same in every scan, because the component is
// hashed for the match cache. The specifier of an entry is not kept: the
// version decides which package it is, and the fix plan reads the line of
// the package from the manifest itself (ruling R435). A lock file with no
// importers (an old single project file) or one that does not parse gives
// zero importers.
func pnpmImporters(lock []byte) (map[string]string, int) {
	var doc pnpmLock
	if yaml.Unmarshal(lock, &doc) != nil || len(doc.Importers) == 0 {
		return nil, 0
	}
	keys := make([]string, 0, len(doc.Importers))
	for k := range doc.Importers {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == ".":
			return -1
		case b == ".":
			return 1
		}
		return strings.Compare(a, b)
	})
	ids := map[string]string{}
	for _, k := range keys {
		imp := doc.Importers[k]
		manifest := path.Join(k, "package.json")
		// An importer outside the lock folder is not a file that the plan
		// should open next to the lock file; its packages are still direct.
		if !filepath.IsLocal(filepath.FromSlash(manifest)) {
			manifest = ""
		}
		for _, deps := range []map[string]pnpmDep{imp.Dependencies, imp.DevDependencies, imp.OptionalDependencies} {
			for n, v := range deps {
				id, ok := pnpmImporterID(n, v.Version)
				if !ok {
					continue
				}
				if _, seen := ids[id]; !seen {
					ids[id] = manifest
				}
			}
		}
	}
	return ids, len(keys)
}

// pnpmGraph reads the packages that ask for each package of a lockfile v9
// (the "snapshots" section lists the children of each instance by name and
// resolved version, never by range), the shortest chain from an importer to
// each indirect package, and the names that an importer lists. The importers
// count as the root, with the specifier that they write, and the parents as
// the packages of their snapshot keys with the peer suffix cut. A pnpm lock
// file has no range for a parent's own dependency, so Range is "" there and
// means "not known"; the engine may fill it from the parent's package.json
// on disk (agent dry run 3, P3). A dependency that is an alias
// ("strip-ansi-cjs: strip-ansi@6.0.1") gets the range "npm:strip-ansi@6.0.1",
// which no range reader takes for a version range, so it is never read as
// the range of the real name. A file with no snapshots gives no requirers and
// no chains.
func pnpmGraph(lock []byte) (chains map[string][]string, requirers map[string][]inventory.Requirer, names map[string]bool) {
	var doc pnpmLock
	names = map[string]bool{}
	if yaml.Unmarshal(lock, &doc) != nil || len(doc.Importers) == 0 {
		return nil, nil, names
	}
	requirers = map[string][]inventory.Requirer{}
	addReq := func(id string, r inventory.Requirer) {
		if !slices.Contains(requirers[id], r) {
			requirers[id] = append(requirers[id], r)
		}
	}
	chainOf := map[string][]string{}
	var queue []string
	impKeys := slices.Sorted(maps.Keys(doc.Importers))
	for _, k := range impKeys {
		imp := doc.Importers[k]
		for _, deps := range []map[string]pnpmDep{imp.Dependencies, imp.DevDependencies, imp.OptionalDependencies} {
			for _, n := range slices.Sorted(maps.Keys(deps)) {
				v := deps[n]
				id, ok := pnpmImporterID(n, v.Version)
				if !ok {
					continue
				}
				names[n] = true
				if real, _, ok := cutLastAt(id); ok {
					names[real] = true
				}
				addReq(id, inventory.Requirer{Root: true, Range: v.Specifier})
				if _, seen := chainOf[id]; !seen {
					chainOf[id] = []string{n}
					queue = append(queue, id)
				}
			}
		}
	}
	type edge struct{ child, via string }
	edges := map[string][]edge{}
	for key, snap := range doc.Snapshots {
		if i := strings.Index(key, "("); i >= 0 {
			key = key[:i]
		}
		key = strings.Trim(key, "'")
		pname, pver, ok := cutLastAt(key)
		if !ok {
			continue
		}
		for _, deps := range []map[string]string{snap.Dependencies, snap.OptionalDependencies} {
			for n, v := range deps {
				id, ok := pnpmID(n, v)
				if !ok {
					continue
				}
				rng := ""
				if v != "" && (v[0] < '0' || v[0] > '9') {
					rng = "npm:" + id
				}
				addReq(id, inventory.Requirer{Name: pname, Version: pver, Range: rng})
				edges[key] = append(edges[key], edge{id, n})
			}
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		es := edges[id]
		slices.SortFunc(es, func(a, b edge) int { return cmp.Or(strings.Compare(a.child, b.child), strings.Compare(a.via, b.via)) })
		for _, e := range es {
			if _, seen := chainOf[e.child]; !seen {
				chainOf[e.child] = append(slices.Clone(chainOf[id]), e.via)
				queue = append(queue, e.child)
			}
		}
	}
	chains = map[string][]string{}
	for id, chain := range chainOf {
		// A version that an importer lists starts the search with a chain of
		// one, so it is direct and has no chain (ruling R435).
		if len(chain) > 1 {
			chains[id] = chain
		}
	}
	for _, rs := range requirers {
		slices.SortFunc(rs, func(a, b inventory.Requirer) int {
			if a.Root != b.Root {
				if a.Root {
					return -1
				}
				return 1
			}
			return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Version, b.Version), strings.Compare(a.Range, b.Range))
		})
	}
	return chains, requirers, names
}

// cutLastAt splits "name@version" at the last "@" after the first character,
// so a scoped name keeps its own "@".
func cutLastAt(id string) (name, version string, ok bool) {
	i := strings.LastIndex(id, "@")
	if i <= 0 || i == len(id)-1 {
		return "", "", false
	}
	return id[:i], id[i+1:], true
}

// pnpmImporterID turns the version of an importer entry into the
// "name@version" that the pnpm extractor gives the package. It drops a peer
// suffix in both forms, "(react@18.0.0)" (lockfile v6 and later) and
// "_react@18.0.0" (v5), and reads a v5 alias, which is a package key such as
// "/lodash/4.17.21", as pnpmNameVersion does, so that the two agree. A link:
// or file: value is a workspace member or a folder, which is not a registry
// package, and gives false.
func pnpmImporterID(name, value string) (string, bool) {
	if strings.HasPrefix(value, "/") {
		n, v := pnpmNameVersion(value, false)
		if n == "" || v == "" {
			return "", false
		}
		return n + "@" + v, true
	}
	if value != "" && value[0] >= '0' && value[0] <= '9' {
		value, _, _ = strings.Cut(value, "_")
	}
	return pnpmID(name, value)
}

// pnpmID turns a dependency value of a lock file (for example
// "1.0.0(react@18.0.0)" or an alias "real@1.0.0") into "name@version". It
// returns false for link: and file: values.
func pnpmID(name, value string) (string, bool) {
	if i := strings.Index(value, "("); i >= 0 {
		value = value[:i]
	}
	if value == "" || strings.HasPrefix(value, "link:") || strings.HasPrefix(value, "file:") {
		return "", false
	}
	if value[0] >= '0' && value[0] <= '9' {
		return name + "@" + value, true
	}
	return value, true
}

// pnpmRuntime returns the "name@version" of every package that the runtime
// roots (dependencies and optionalDependencies of every importer) reach in a
// lockfile v9 graph. It reports false when the file has no such graph (an
// older format has no snapshots section), because then dev cannot be derived.
func pnpmRuntime(lock []byte) (map[string]bool, bool) {
	var doc pnpmLock
	if yaml.Unmarshal(lock, &doc) != nil || len(doc.Importers) == 0 || !pnpmV9(lock) {
		return nil, false
	}
	edges := map[string][]string{}
	for key, snap := range doc.Snapshots {
		if i := strings.Index(key, "("); i >= 0 {
			key = key[:i]
		}
		key = strings.Trim(key, "'")
		for _, deps := range []map[string]string{snap.Dependencies, snap.OptionalDependencies} {
			for n, v := range deps {
				if id, ok := pnpmID(n, v); ok {
					edges[key] = append(edges[key], id)
				}
			}
		}
	}
	reach := map[string]bool{}
	var queue []string
	push := func(id string) {
		if !reach[id] {
			reach[id] = true
			queue = append(queue, id)
		}
	}
	for _, imp := range doc.Importers {
		for _, deps := range []map[string]pnpmDep{imp.Dependencies, imp.OptionalDependencies} {
			for n, v := range deps {
				if id, ok := pnpmID(n, v.Version); ok {
					push(id)
				}
			}
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range edges[id] {
			push(next)
		}
	}
	return reach, true
}

var pnpmVersionRe = regexp.MustCompile(`(?m)^lockfileVersion:\s*['"]?(\d+)`)

func pnpmV9(lock []byte) bool {
	m := pnpmVersionRe.FindSubmatch(lock)
	return m != nil && len(m[1]) == 1 && m[1][0] >= '9'
}

// yarnRuntime reads a classic (v1) yarn.lock and returns the "name@version" of
// every package that the runtime roots reach. Each root is "name@range" as
// written in package.json. It reports false for the berry format, or when a
// runtime edge cannot be followed: a graph with a hole could call a runtime
// package dev, and a wrong dev flag lowers urgency.
func yarnRuntime(lock []byte, roots []string) (map[string]bool, bool) {
	if !strings.Contains(string(lock), "# yarn lockfile v1") {
		return nil, false
	}
	type entry struct {
		id   string
		deps []string
	}
	byKey := map[string]*entry{}
	var cur *entry
	section := ""
	for _, line := range strings.Split(string(lock), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case !strings.HasPrefix(line, " "):
			cur = &entry{}
			section = ""
			for _, k := range strings.Split(strings.TrimSuffix(line, ":"), ",") {
				byKey[strings.Trim(strings.TrimSpace(k), `"`)] = cur
			}
		case cur == nil:
		case strings.HasPrefix(line, "    "):
			if section == "dependencies" || section == "optionalDependencies" {
				f := strings.Fields(strings.TrimSpace(line))
				if len(f) == 2 {
					cur.deps = append(cur.deps, strings.Trim(f[0], `"`)+"@"+strings.Trim(f[1], `"`))
				}
			}
		default:
			t := strings.TrimSpace(line)
			if strings.HasSuffix(t, ":") {
				section = strings.TrimSuffix(t, ":")
			} else {
				section = ""
				if v, ok := strings.CutPrefix(t, "version "); ok {
					cur.id = strings.Trim(v, `"`)
				}
			}
		}
	}
	// The name of an entry comes from its header key, so build ids last.
	ids := map[*entry]string{}
	for k, e := range byKey {
		if e.id != "" {
			ids[e] = k[:strings.LastIndex(k, "@")] + "@" + e.id
		}
	}
	reach := map[string]bool{}
	seen := map[*entry]bool{}
	queue := append([]string(nil), roots...)
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		e, ok := byKey[k]
		if !ok || ids[e] == "" {
			return nil, false
		}
		if seen[e] {
			continue
		}
		seen[e] = true
		reach[ids[e]] = true
		queue = append(queue, e.deps...)
	}
	return reach, true
}

var nonNameRe = regexp.MustCompile(`[-_.]+`)

// normalizePyPI is the PEP 503 name form, so "Flask_Login" matches "flask-login".
func normalizePyPI(name string) string {
	return nonNameRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
}

var pep508NameRe = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)

func loadTOML(manifest []byte, names func(map[string]any) []string) (depInfo, error) {
	var doc map[string]any
	if _, err := toml.Decode(string(manifest), &doc); err != nil {
		return depInfo{}, err
	}
	d := depInfo{known: true, names: map[string]bool{}, norm: normalizePyPI}
	for _, n := range names(doc) {
		d.names[normalizePyPI(n)] = true
	}
	d.workspaces = asMap(asMap(asMap(doc["tool"])["uv"])["workspace"]) != nil
	return d, nil
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func keys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func requirementNames(v any) []string {
	var out []string
	for _, e := range asList(v) {
		if s, ok := e.(string); ok {
			if m := pep508NameRe.FindStringSubmatch(s); m != nil {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// pyprojectNames lists every dependency name that a pyproject.toml declares:
// PEP 621 dependencies and extras, PEP 735 groups, Poetry dependencies and
// groups, and uv dev dependencies. Any of them makes the package direct.
func pyprojectNames(doc map[string]any) []string {
	var out []string
	project := asMap(doc["project"])
	out = append(out, requirementNames(project["dependencies"])...)
	for _, extra := range asMap(project["optional-dependencies"]) {
		out = append(out, requirementNames(extra)...)
	}
	for _, group := range asMap(doc["dependency-groups"]) {
		out = append(out, requirementNames(group)...)
	}
	tool := asMap(doc["tool"])
	poetry := asMap(tool["poetry"])
	for _, n := range keys(asMap(poetry["dependencies"])) {
		if n != "python" {
			out = append(out, n)
		}
	}
	out = append(out, keys(asMap(poetry["dev-dependencies"]))...)
	for _, g := range asMap(poetry["group"]) {
		out = append(out, keys(asMap(asMap(g)["dependencies"]))...)
	}
	out = append(out, requirementNames(asMap(tool["uv"])["dev-dependencies"])...)
	return out
}

func pipfileNames(doc map[string]any) []string {
	return append(keys(asMap(doc["packages"])), keys(asMap(doc["dev-packages"]))...)
}

// pipfileDevSection returns the normalized names that a Pipfile lists under
// [dev-packages] and not under [packages]. loadTOML has already parsed the
// file, so a parse error here cannot happen.
func pipfileDevSection(manifest []byte) map[string]bool {
	var doc map[string]any
	if _, err := toml.Decode(string(manifest), &doc); err != nil {
		return nil
	}
	runtime := map[string]bool{}
	for _, n := range keys(asMap(doc["packages"])) {
		runtime[normalizePyPI(n)] = true
	}
	out := map[string]bool{}
	for _, n := range keys(asMap(doc["dev-packages"])) {
		if n := normalizePyPI(n); !runtime[n] {
			out[n] = true
		}
	}
	return out
}

// loadGoMod reads the requirements and the replace directives. The go.mod
// extractor reports a replaced module under the name and version of its
// replacement, so the replacement inherits the directness of the module it
// replaces. A module replaced by a local folder has no version to check; the
// extractor reports it under the folder path, which maps back to the module
// that was required.
func loadGoMod(name string, data []byte) (depInfo, error) {
	f, err := modfile.Parse(name, data, nil)
	if err != nil {
		// ParseLax ignores replace directives, so it is only a fallback for a
		// file that the strict parser rejects.
		f, err = modfile.ParseLax(name, data, nil)
	}
	if err != nil {
		return depInfo{}, fmt.Errorf("go.mod: %w", err)
	}
	d := depInfo{known: true, goMod: true, names: map[string]bool{}, localReplaced: map[string]modRef{}}
	versions := map[string]string{}
	for _, r := range f.Require {
		d.names[r.Mod.Path] = !r.Indirect
		versions[r.Mod.Path] = r.Mod.Version
	}
	for _, r := range f.Replace {
		if r.New.Version == "" {
			d.localReplaced[r.New.Path] = modRef{r.Old.Path, versions[r.Old.Path]}
		} else if direct, ok := d.names[r.Old.Path]; ok {
			d.names[r.New.Path] = direct
		}
	}
	return d, nil
}
