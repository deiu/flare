package lockfiles

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"golang.org/x/mod/modfile"
)

// depInfo says which dependencies of one lock file are direct. OSV-Scalibr
// does not give this, so it is read from the manifest next to the lock file.
// A zero depInfo means the manifest is missing: nothing is known, and the
// blast radius then assumes the worst.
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
	// devOnly holds names that the manifest lists only as dev dependencies.
	devOnly   map[string]bool
	deriveDev bool
	// chains maps "name@version" to the shortest chain from a direct dependency.
	chains map[string][]string
}

func (d depInfo) direct(name string) (direct, known bool) {
	if !d.known {
		return false, false
	}
	if d.all {
		return true, true
	}
	if d.goMod && name == "stdlib" {
		// The Go toolchain entry that the go.mod extractor adds for the go line.
		return true, true
	}
	if d.norm != nil {
		name = d.norm(name)
	}
	return d.names[name], true
}

// devFromManifest is used for yarn and pnpm v9, whose lock files do not mark
// dev packages: a name only in devDependencies is dev. An extractor that gave
// groups is trusted instead, because a package that is also a runtime
// dependency of another package has no dev group and must stay runtime.
func (d depInfo) devFromManifest(name string, groups []string) bool {
	return d.deriveDev && len(groups) == 0 && d.devOnly[name]
}

var pnpmVersionRe = regexp.MustCompile(`(?m)^lockfileVersion:\s*['"]?(\d+)`)

func loadDirect(id, lockName string, lock, manifest []byte) (depInfo, error) {
	switch id {
	case fmtNPM, fmtYarn, fmtPnpm:
		return loadNode(id, lockName, lock, manifest)
	case fmtRequirements:
		return depInfo{known: true, all: true}, nil
	case fmtPoetry, fmtUV:
		return loadTOML(manifest, pyprojectNames)
	case fmtPipfile:
		return loadTOML(manifest, pipfileNames)
	case fmtGoMod:
		return loadGoMod(lockName, manifest)
	}
	return depInfo{}, nil
}

func loadNode(id, lockName string, lock, manifest []byte) (depInfo, error) {
	var pkg struct {
		Dependencies         map[string]json.RawMessage `json:"dependencies"`
		DevDependencies      map[string]json.RawMessage `json:"devDependencies"`
		OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(manifest, &pkg); err != nil {
		return depInfo{}, err
	}
	d := depInfo{known: true, names: map[string]bool{}, devOnly: map[string]bool{}}
	for n := range pkg.Dependencies {
		d.names[n] = true
	}
	for n := range pkg.OptionalDependencies {
		d.names[n] = true
	}
	for n := range pkg.DevDependencies {
		if !d.names[n] {
			d.devOnly[n] = true
		}
	}
	for n := range pkg.DevDependencies {
		d.names[n] = true
	}
	switch id {
	case fmtYarn:
		d.deriveDev = true
	case fmtPnpm:
		// Before lockfile v9 the extractor gives dev groups itself.
		m := pnpmVersionRe.FindSubmatch(lock)
		v := 0
		if m != nil {
			v, _ = strconv.Atoi(string(m[1]))
		}
		d.deriveDev = v >= 9
	case fmtNPM:
		d.chains = npmChains(lock)
	}
	return d, nil
}

type npmLockEntry struct {
	Version              string            `json:"version"`
	Dependencies         map[string]string `json:"dependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
}

// npmChains returns, for lockfileVersion 2 and 3, the shortest chain of
// package names from a direct dependency to each installed package. It walks
// the "packages" map breadth first, resolving each dependency the way Node
// does: the nearest node_modules folder up the tree that has it. A lock file
// without a "packages" map (version 1) gives no chains.
func npmChains(lock []byte) map[string][]string {
	var doc struct {
		Packages map[string]npmLockEntry `json:"packages"`
	}
	if json.Unmarshal(lock, &doc) != nil || len(doc.Packages) == 0 {
		return nil
	}
	pk := doc.Packages
	root, ok := pk[""]
	if !ok {
		return nil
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
		chain := append(append([]string(nil), parent...), name)
		chainOf[key] = chain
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
	out := map[string][]string{}
	for key, chain := range chainOf {
		if len(chain) < 2 {
			continue
		}
		id := nodeName(key) + "@" + pk[key].Version
		if old, ok := out[id]; !ok || len(chain) < len(old) {
			out[id] = chain
		}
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
	return key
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

func loadGoMod(name string, data []byte) (depInfo, error) {
	f, err := modfile.ParseLax(name, data, nil)
	if err != nil {
		return depInfo{}, fmt.Errorf("go.mod: %w", err)
	}
	d := depInfo{known: true, goMod: true, names: map[string]bool{}}
	for _, r := range f.Require {
		d.names[r.Mod.Path] = !r.Indirect
	}
	return d, nil
}
