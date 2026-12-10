// Package lockfiles finds lock files in the folders the person chose and turns
// their pinned dependencies into inventory components. It reads files only; it
// never runs npm, pip or go (engine design, section 4). The parsing of each
// lock file is done by an OSV-Scalibr extractor; this package adds what
// Scalibr does not give: whether a dependency is direct, and the chain of
// packages that brings in a transitive one.
package lockfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	cpb "github.com/google/osv-scalibr/binary/proto/config_go_proto"
	"github.com/google/osv-scalibr/extractor"
	"github.com/google/osv-scalibr/extractor/filesystem"
	"github.com/google/osv-scalibr/extractor/filesystem/language/golang/gomod"
	"github.com/google/osv-scalibr/extractor/filesystem/language/javascript/packagelockjson"
	"github.com/google/osv-scalibr/extractor/filesystem/language/javascript/pnpmlock"
	"github.com/google/osv-scalibr/extractor/filesystem/language/javascript/yarnlock"
	"github.com/google/osv-scalibr/extractor/filesystem/language/python/pipfilelock"
	"github.com/google/osv-scalibr/extractor/filesystem/language/python/poetrylock"
	"github.com/google/osv-scalibr/extractor/filesystem/language/python/requirements"
	"github.com/google/osv-scalibr/extractor/filesystem/language/python/uvlock"
	"github.com/google/osv-scalibr/extractor/filesystem/osv"
	scalibrfs "github.com/google/osv-scalibr/fs"

	"github.com/deiu/flare/internal/inventory"
)

// KindLockfile is the Input kind of a lock file.
const KindLockfile = "lockfile"

// maxLockFileSize keeps one huge file from using the memory budget of the
// engine. A lock file above it is reported as not checked.
const maxLockFileSize = 64 << 20

// Result is what one scan of the lock files found.
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	// Errors names each file that could not be read and the problem. One bad
	// file never stops the scan.
	Errors []string
	// Inputs are the lock files that were read, for the cache of the next
	// scan. A lock file that gave an error line is not in it, so it is read
	// again, and its error shown again, in every scan.
	Inputs []inventory.Input
	// Unread holds the folders inside the chosen folders that the walk
	// could not list (ruling R292). They are in NotChecked or Errors too;
	// the engine adds them to its folders, so that it covers no path in
	// them.
	Unread inventory.Folders
}

// Format ids. Each id picks the extractor, the manifest file that is read for
// direct dependencies, and the ecosystem name in the feed.
const (
	fmtNPM          = "npm"
	fmtYarn         = "yarn"
	fmtPnpm         = "pnpm"
	fmtRequirements = "requirements"
	fmtPoetry       = "poetry"
	fmtUV           = "uv"
	fmtPipfile      = "pipfile"
	fmtGoMod        = "gomod"
)

type format struct {
	id    string
	eco   string
	match func(base string) bool
	ex    filesystem.Extractor
}

type scanner struct {
	formats []format
}

func named(names ...string) func(string) bool {
	return func(base string) bool { return slices.Contains(names, base) }
}

// formatSpec is the static part of a format: which file names it reads. globs
// lists the same names for the app's watch (WatchNames): a name with only `*`
// and literal characters, so that Go and macOS read it alike. match is the
// rule that the scan applies; the test of the names ties the two.
type formatSpec struct {
	id, eco string
	globs   []string
	match   func(string) bool
}

// exact is a format that reads the files with exactly these names.
func exact(id, eco string, names ...string) formatSpec {
	return formatSpec{id: id, eco: eco, globs: names, match: named(names...)}
}

var formatSpecs = []formatSpec{
	exact(fmtNPM, "npm", "package-lock.json", "npm-shrinkwrap.json"),
	exact(fmtYarn, "npm", "yarn.lock"),
	exact(fmtPnpm, "npm", "pnpm-lock.yaml"),
	{fmtRequirements, "PyPI", []string{"*requirements*.txt"}, func(b string) bool {
		return filepath.Ext(b) == ".txt" && strings.Contains(b, "requirements")
	}},
	exact(fmtPoetry, "PyPI", "poetry.lock"),
	exact(fmtUV, "PyPI", "uv.lock"),
	exact(fmtPipfile, "PyPI", "Pipfile.lock"),
	exact(fmtGoMod, "Go", "go.mod"),
}

// WatchNames returns the file names that the app watches in the chosen code
// folders, as globs of `*` and literal characters, sorted: the names of every
// lock file format, the lock files that Scan lists as not checked, and the
// manifests that it reads next to them. A glob may match more names than the
// scan reads, never fewer, so that a changed file is never missed; `.go`
// files are no part of it, and the daily scan covers the Go call check.
func WatchNames() []string {
	var out []string
	for _, f := range formatSpecs {
		out = append(out, f.globs...)
		if m := manifestFor(f.id); m != "" {
			out = append(out, m)
		}
	}
	out = append(out, slices.Collect(maps.Keys(unsupportedLockFiles))...)
	out = append(out, slices.Collect(maps.Keys(unreadLockFiles))...)
	slices.Sort(out)
	return slices.Compact(out)
}

func newScanner() (*scanner, error) {
	type ctor func(*cpb.PluginConfig) (filesystem.Extractor, error)
	ctors := map[string]ctor{
		fmtNPM: packagelockjson.New, fmtYarn: yarnlock.New, fmtPnpm: pnpmlock.New,
		fmtRequirements: requirements.New, fmtPoetry: poetrylock.New, fmtUV: uvlock.New,
		fmtPipfile: pipfilelock.New, fmtGoMod: gomod.New,
	}
	s := &scanner{}
	for _, d := range formatSpecs {
		newEx, ok := ctors[d.id]
		if !ok {
			return nil, fmt.Errorf("lockfiles: no extractor for the %s format", d.id)
		}
		ex, err := newEx(&cpb.PluginConfig{})
		if err != nil {
			return nil, fmt.Errorf("lockfiles: build the %s extractor: %w", d.id, err)
		}
		s.formats = append(s.formats, format{id: d.id, eco: d.eco, match: d.match, ex: ex})
	}
	return s, nil
}

// unsupportedLockFiles are lock files of ecosystems that the feed does not
// cover. They are listed as not checked so that silence never reads as safe.
var unsupportedLockFiles = map[string]bool{
	"Cargo.lock": true, "Gemfile.lock": true, "composer.lock": true,
	"pom.xml": true, "gradle.lockfile": true, "buildscript-gradle.lockfile": true,
}

// unreadLockFiles are lock files of an ecosystem in the feed, in a format
// that Flare does not read yet. They are listed as not checked too.
var unreadLockFiles = map[string]bool{"bun.lock": true, "bun.lockb": true}

// Scan finds the lock files under the folders that were read and returns
// their dependencies. A nil cache means no cache. The engine resolves the
// folders once and gives the same value to its coverage rules (ruling R290).
func Scan(ctx context.Context, folders inventory.Folders, cache inventory.Cache) (Result, error) {
	s, err := newScanner()
	if err != nil {
		return Result{}, err
	}
	return s.scan(ctx, folders, cache)
}

type fileAPI struct {
	path string
	info fs.FileInfo
}

func (f fileAPI) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f fileAPI) Path() string               { return f.path }

func (s *scanner) scan(ctx context.Context, folders inventory.Folders, cache inventory.Cache) (Result, error) {
	var res Result
	if err := folders.Err(); err != nil {
		return res, err
	}
	// A folder that is gone or cannot be read is not checked, and the scan
	// reads the others (ruling R290). The engine keeps the stored findings
	// under it, because the folder is not among the folders it covered.
	res.NotChecked = append(res.NotChecked, folders.NotChecked(inventory.KindPackage)...)
	res.Errors = append(res.Errors, folders.Errors...)
	resolved := folders.Resolved
	repos, groups, branches := map[string]string{}, map[string]string{}, map[string]string{}

	unread, err := folders.Walk(nil, func(path string, d fs.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := d.Name()
		if unsupportedLockFiles[base] {
			res.NotChecked = append(res.NotChecked, inventory.NotChecked{
				Kind: inventory.KindPackage, Name: base, Location: path,
				Reason: inventory.ReasonEcosystemNotInFeed,
			})
			return nil
		}
		if unreadLockFiles[base] {
			res.NotChecked = append(res.NotChecked, inventory.NotChecked{
				Kind: inventory.KindPackage, Name: base, Location: path,
				Reason: inventory.ReasonFormatNotSupported,
			})
			return nil
		}
		var f *format
		for i := range s.formats {
			if s.formats[i].match(base) {
				f = &s.formats[i]
				break
			}
		}
		if f == nil {
			return nil
		}
		repo := inventory.RepoOf(path, resolved, repos)
		group := inventory.GroupOf(path, repo, resolved, folders.Home(), groups)
		var branch string
		var detached bool
		if group != "" {
			branch, detached = inventory.WorktreeBranch(repo, branches)
		}
		s.scanFile(ctx, f, path, d, repo, group, branch, detached, cache, &res)
		return nil
	})
	// A folder inside a chosen folder that the walk could not list is not
	// checked like a chosen folder that was not read (ruling R292).
	res.NotChecked = append(res.NotChecked, unread.NotChecked(inventory.KindPackage)...)
	// A linked worktree that the walk did not enter is listed here and in the
	// Dockerfile scan, so that each area alone lists it. The engine keeps one
	// entry for each folder, so the person sees it once (ruling R659).
	res.NotChecked = append(res.NotChecked, inventory.WorktreeNotChecked(unread.Worktrees, inventory.KindPackage)...)
	// An excluded folder is listed the same way (ruling R843).
	res.NotChecked = append(res.NotChecked, inventory.ExcludedNotChecked(unread.Excluded, inventory.KindPackage)...)
	res.Errors = append(res.Errors, unread.Errors...)
	res.Unread = unread
	return res, err
}

func (s *scanner) scanFile(ctx context.Context, f *format, path string, d fs.DirEntry, repo, group, branch string, detached bool, cache inventory.Cache, res *Result) {
	notChecked := func(reason string) {
		res.NotChecked = append(res.NotChecked, inventory.NotChecked{
			Kind: inventory.KindPackage, Name: d.Name(), Location: path, Reason: reason,
		})
	}
	info, err := d.Info()
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: cannot read file info: %v", path, err))
		return
	}
	if info.Size() > maxLockFileSize {
		notChecked(inventory.ReasonUnparsed)
		return
	}
	if !f.ex.FileRequired(fileAPI{path: path, info: info}) {
		// The extractor has its own limits (file size, node_modules); a file
		// it declines is still shown, never dropped without a word.
		notChecked(inventory.ReasonUnparsed)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: cannot read file: %v", path, err))
		return
	}
	dir := filepath.Dir(path)
	manifestName := manifestFor(f.id)
	var manifest []byte
	manifestErr := error(nil)
	switch {
	case f.id == fmtGoMod:
		manifest = data
	case manifestName != "":
		manifest, manifestErr = os.ReadFile(filepath.Join(dir, manifestName))
		if os.IsNotExist(manifestErr) {
			manifest, manifestErr = nil, nil
			manifestName = ""
		}
	}
	fp := fingerprint(d.Name(), repo, group, branch, detached, data, manifestName, manifest)

	if cache != nil {
		if in, ok := cache.Get(path, fp); ok {
			res.Components = append(res.Components, in.Components...)
			res.NotChecked = append(res.NotChecked, in.NotChecked...)
			res.Inputs = append(res.Inputs, in)
			return
		}
	}

	errorsBefore := len(res.Errors)
	inv, err := f.ex.Extract(ctx, &filesystem.ScanInput{
		FS:     scalibrfs.DirFS(dir),
		Path:   d.Name(),
		Root:   dir,
		Info:   info,
		Reader: bytes.NewReader(data),
	})
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: cannot parse the lock file: %v", path, err))
		return
	}

	// A pnpm lock file is read even with no package.json next to it: its
	// importers list what each project asks for (ruling R435). loadNode gets
	// a nil manifest then, which os.ReadFile never returns for a file.
	hasManifest := manifestName != "" || f.id == fmtGoMod || f.id == fmtRequirements || f.id == fmtPnpm
	var di depInfo
	if manifestErr != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: cannot read %s: %v", path, manifestName, manifestErr))
	} else if hasManifest {
		var perr error
		di, perr = loadDirect(f.id, d.Name(), data, manifest)
		if perr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: cannot parse %s: %v", path, manifestName, perr))
			di = depInfo{}
		}
	}

	lockRel, err := filepath.Rel(repo, path)
	if err != nil {
		lockRel = path
	}
	foreign := foreignPackages(f.id, data)
	yarn := ""
	if f.id == fmtYarn {
		yarn = inventory.YarnBerry
		if yarnClassic(data) {
			yarn = inventory.YarnClassic
		}
	}
	seen := map[string]bool{}
	var comps []inventory.Component
	var unchecked []inventory.NotChecked
	skip := func(pkg *extractor.Package, reason string) {
		unchecked = append(unchecked, inventory.NotChecked{
			Kind: inventory.KindPackage, Name: pkg.Name, Version: pkg.Version,
			Location: path, Reason: reason,
		})
	}
	for _, pkg := range inv.Packages {
		if pkg.Name == "" {
			continue
		}
		if notFromRegistry(pkg, di) || foreign[foreignKey(f.eco, pkg)] {
			// A git commit, a folder or a workspace member has a version number
			// that says nothing about the code; matching it against registry
			// advisories would be a guess (docs/conventions/doubt-means-not-sure.md).
			// A package from a private registry is another package with the
			// same name (ruling R43).
			name, version := pkg.Name, pkg.Version
			if ref, ok := di.localReplaced[name]; ok {
				name, version = ref.path, ref.version
			} else if version == "" && pkg.SourceCode != nil {
				version = pkg.SourceCode.Commit
			}
			unchecked = append(unchecked, inventory.NotChecked{
				Kind: inventory.KindPackage, Name: name, Version: version,
				Location: path, Reason: inventory.ReasonNotFromRegistry,
			})
			continue
		}
		if !pinned(pkg) {
			// A range such as "requests>=2" is not an installed version, and a
			// guess would risk a false alarm.
			skip(pkg, inventory.ReasonUnparsed)
			continue
		}
		key := pkg.Name + "@" + pkg.Version
		if seen[key] {
			continue
		}
		seen[key] = true
		direct, known := di.direct(pkg.Name, pkg.Version)
		dev := hasDevGroup(pkg) || di.dev(pkg.Name, pkg.Version)
		// The manifest lists names, not versions: a nested copy of a direct
		// name, which a parent brings in, is not direct. Its fix must not set
		// the version of the root entry.
		chain := di.chains[key]
		if len(chain) > 0 {
			direct = false
		}
		comps = append(comps, inventory.Component{
			Kind:      inventory.KindPackage,
			Ecosystem: f.eco,
			Name:      pkg.Name,
			Version:   pkg.Version,
			Location:  inventory.Location{Path: path, Repo: repo, Group: group, Branch: branch, Detached: detached},
			Dep: &inventory.DepInfo{
				LockFile: lockRel, Direct: direct, DirectKnown: known, Dev: dev, Chain: chain, Yarn: yarn,
				Workspace: di.workspaces, DevSection: di.inDevSection(pkg.Name), Manifest: di.importers[key],
				LockKeys: di.lockKeys[key], Requirers: di.requirers[key], NameDirect: di.nameDirect(pkg.Name),
				Overrides: di.overridesOf(pkg.Name), PeerOf: di.peerOf[key], PeerDirect: di.peerDirect(di.peerOf[key]),
			},
		})
	}
	slices.SortFunc(comps, func(a, b inventory.Component) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Version, b.Version)
	})
	res.Components = append(res.Components, comps...)
	res.NotChecked = append(res.NotChecked, unchecked...)
	// A cached input brings back its components but no error line. A lock
	// file whose manifest could not be read must keep its error, or the area
	// would count as clean and the scan could delete stored findings it
	// never checked (ruling R21).
	if len(res.Errors) > errorsBefore {
		return
	}
	res.Inputs = append(res.Inputs, inventory.Input{
		Path: path, Kind: KindLockfile, Fingerprint: fp, Components: comps, NotChecked: unchecked,
	})
}

// pinned says whether a package has an exact version. Only the requirements
// extractor can give a range, and it says so in the comparator.
func pinned(pkg *extractor.Package) bool {
	if pkg.Version == "" {
		return false
	}
	if m, ok := pkg.Metadata.(*requirements.Metadata); ok {
		return m.VersionComparator == "" || m.VersionComparator == "==" || m.VersionComparator == "==="
	}
	return true
}

// notFromRegistry says whether a package comes from git, a folder or a
// workspace instead of the public registry, or is a Go module that a replace
// directive points at a local folder.
func notFromRegistry(pkg *extractor.Package, di depInfo) bool {
	if pkg.SourceCode != nil && pkg.SourceCode.Commit != "" {
		return true
	}
	if _, ok := di.localReplaced[pkg.Name]; ok {
		return true
	}
	return di.isNonRegistry(pkg.Name, pkg.Version)
}

// foreignKey is the key of a package in the result of foreignPackages.
func foreignKey(eco string, pkg *extractor.Package) string {
	name := pkg.Name
	if eco == "PyPI" {
		name = normalizePyPI(name)
	}
	return name + "@" + pkg.Version
}

func groupsOf(pkg *extractor.Package) []string {
	if g, ok := pkg.Metadata.(osv.DepGroups); ok {
		return g.DepGroups()
	}
	return nil
}

func hasDevGroup(pkg *extractor.Package) bool {
	return slices.Contains(groupsOf(pkg), "dev")
}

// manifestFor names the file next to a lock file that lists the direct
// dependencies.
func manifestFor(id string) string {
	switch id {
	case fmtNPM, fmtYarn, fmtPnpm:
		return "package.json"
	case fmtPoetry, fmtUV:
		return "pyproject.toml"
	case fmtPipfile:
		return "Pipfile"
	}
	return ""
}

// fingerprint covers the lock file and its manifest, because the direct and
// dev flags come from the manifest, and the repo path, because a moved root or
// a new .git changes the stored locations: each must read the input again.
// It covers the group too (ruling R436): the group of a project under a repo
// above the chosen folder changes with the chosen folders while the repo and
// the bytes stay the same. The branch of a linked worktree changes with a
// checkout while the lock file stays (ruling R654).
func fingerprint(lockName, repo, group, branch string, detached bool, lock []byte, manifestName string, manifest []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%t\x00%d\x00", lockName, repo, group, branch, detached, len(lock))
	h.Write(lock)
	fmt.Fprintf(h, "\x00%s\x00%d\x00", manifestName, len(manifest))
	h.Write(manifest)
	return hex.EncodeToString(h.Sum(nil))
}
