// Package runtimes finds the language runtimes installed on the Mac (node,
// python and the Go standard library) from the folders of their managers. It
// reads files only; it never runs node, python or go (engine design, section
// 4). A runtime is a component of kind runtime, and Runtime.Manager says who
// installed it, because a Homebrew or Apple build can carry fixes that the
// upstream version number does not show (doubt-means-not-sure).
package runtimes

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"howett.net/plist"

	"github.com/deiu/flare/internal/inventory"
)

// KindRuntime is the Input kind of a runtime folder or file.
const KindRuntime = "runtime"

// RuntimeEcosystem is the feed ecosystem of node and python: the feed has no
// package ecosystem for them, so their upstream records use this one.
const RuntimeEcosystem = "Flare:runtime"

// Managers, as stored in Runtime.Manager.
const (
	managerNVM      = "nvm"
	managerPyenv    = "pyenv"
	managerASDF     = "asdf"
	managerHomebrew = "homebrew"
	managerOfficial = "official"
	managerApple    = "apple"
	// managerGoToolchain is a Go toolchain in the module cache
	// (<home>/go/pkg/mod/golang.org/toolchain@...). A go.mod or GOTOOLCHAIN
	// downloaded it, and nobody installed it, so its fix is to raise what
	// asks for it and remove its folder, not to update an install (rulings
	// R438 and R664). It was "goroot" before, which read as an installed Go.
	managerGoToolchain = inventory.ManagerGoToolchain
)

// Result is what one scan of the runtimes found.
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	// Errors names each folder or file that could not be read and the problem.
	// One bad entry never stops the scan.
	Errors []string
	// Inputs are the folders and files that were read, for the cache of the
	// next scan.
	Inputs []inventory.Input
}

// lang says how a runtime is named in the inventory. label is the name the
// person knows, for the not-checked list.
type lang struct {
	label, ecosystem, name string
}

var (
	nodeLang   = lang{"node", RuntimeEcosystem, "node"}
	pythonLang = lang{"python", RuntimeEcosystem, "python"}
	// The Go standard library is matched against Go records, not the runtime
	// ecosystem, because Go advisories name it as the package "stdlib".
	goLang = lang{"go", "Go", "stdlib"}
)

// versionRe is what the engine accepts as a runtime version. A folder such as
// "3.13-dev", "miniconda3-latest" or "ref:main" has no version to compare.
var versionRe = regexp.MustCompile(`^\d+(\.\d+)*((a|b|rc)\d+)?$`)

// brewRevisionRe is the "_1" that Homebrew adds to a version when it rebuilds
// the same upstream version. The runtime is still the upstream version.
var brewRevisionRe = regexp.MustCompile(`_\d+$`)

// toolchainRe takes the platform ("darwin-arm64") off a Go toolchain folder
// name.
var toolchainRe = regexp.MustCompile(`^(.+)\.[a-z]+-[a-z0-9]+$`)

// scanner holds what one scan needs, so each source stays a short call.
type scanner struct {
	cache inventory.Cache
	res   *Result
}

// Scan reads the runtimes under root ("/" on a real Mac) and home (the
// person's home folder). A nil cache means everything is read again.
func Scan(root, home string, cache inventory.Cache) (Result, error) {
	var res Result
	s := &scanner{cache: cache, res: &res}

	s.versionDirs(filepath.Join(home, ".nvm", "versions", "node"), nodeLang, managerNVM, "",
		func(n string) string { return strings.TrimPrefix(n, "v") })
	// The asdf node plugin is called nodejs by default, but a person can add it
	// under the name node.
	s.versionDirs(filepath.Join(home, ".asdf", "installs", "nodejs"), nodeLang, managerASDF, "", identity)
	s.versionDirs(filepath.Join(home, ".asdf", "installs", "node"), nodeLang, managerASDF, "", identity)
	s.homebrew(root, nodeLang, func(n string) bool { return n == "node" || strings.HasPrefix(n, "node@") })
	include := filepath.Join(root, "usr", "local", "include")
	s.file(filepath.Join(include, "node", "node_version.h"), nodeLang, managerOfficial, nodeHeaderVersion,
		include, filepath.Join(include, "node"))

	s.versionDirs(filepath.Join(home, ".pyenv", "versions"), pythonLang, managerPyenv, "", identity)
	s.versionDirs(filepath.Join(home, ".asdf", "installs", "python"), pythonLang, managerASDF, "", identity)
	s.homebrew(root, pythonLang, func(n string) bool { return strings.HasPrefix(n, "python@") })
	s.framework(filepath.Join(root, "Library", "Frameworks", "Python.framework", "Versions"), managerOfficial)
	s.framework(filepath.Join(root, "Library", "Developer", "CommandLineTools", "Library", "Frameworks", "Python3.framework", "Versions"), managerApple)

	s.file(filepath.Join(root, "usr", "local", "go", "VERSION"), goLang, managerOfficial, goVersionFile)
	s.versionDirs(filepath.Join(home, ".asdf", "installs", "golang"), goLang, managerASDF, "", identity)
	s.homebrew(root, goLang, func(n string) bool { return n == "go" || strings.HasPrefix(n, "go@") })
	s.versionDirs(ToolchainFolder(home), goLang, managerGoToolchain, "toolchain@v0.0.1-go", toolchainVersion)

	return res, nil
}

func identity(n string) string { return n }

// ToolchainFolder is the folder of the module cache whose toolchain@...
// folders the scan reads as Go toolchains. It is the default cache of the
// home folder, not GOMODCACHE, because the scan reads the home folder only.
// The engine gives it to finding.ApplyGoToolchains, which builds the command
// that removes a toolchain only for a folder directly in it (R664).
func ToolchainFolder(home string) string {
	return filepath.Join(home, "go", "pkg", "mod", "golang.org")
}

// toolchainVersion turns "1.22.3.darwin-arm64" into "1.22.3".
func toolchainVersion(n string) string {
	if m := toolchainRe.FindStringSubmatch(n); m != nil {
		return m[1]
	}
	return n
}

// homebrew reads the Cellar folders of the formulae that match, under both
// Homebrew prefixes. Each formula folder is one input.
func (s *scanner) homebrew(root string, l lang, match func(formula string) bool) {
	for _, prefix := range []string{"opt/homebrew", "usr/local"} {
		cellar := filepath.Join(root, filepath.FromSlash(prefix), "Cellar")
		entries, err := os.ReadDir(cellar)
		if err != nil {
			s.readError(cellar, err)
			continue
		}
		for _, e := range entries {
			if e.IsDir() && match(e.Name()) {
				s.versionDirs(filepath.Join(cellar, e.Name()), l, managerHomebrew, "",
					func(n string) string { return brewRevisionRe.ReplaceAllString(n, "") })
			}
		}
	}
}

// versionDirs reads a folder whose subfolders are named after versions. Only
// names that start with prefix are considered, and version turns a folder
// name into the version. Each such folder is one component, or one not-checked
// entry when its name is not a version.
func (s *scanner) versionDirs(dir string, l lang, manager, prefix string, version func(string) string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.readError(dir, err)
		return
	}
	h := sha256.New()
	var folders []fs.DirEntry
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			s.res.Errors = append(s.res.Errors, fmt.Sprintf("%s: %v", filepath.Join(dir, e.Name()), err))
			continue
		}
		fmt.Fprintf(h, "%s\x00%d\x00", e.Name(), info.ModTime().UnixNano())
		folders = append(folders, e)
	}
	s.input(dir, hex.EncodeToString(h.Sum(nil)), func() inventory.Input {
		in := inventory.Input{Path: dir, Kind: KindRuntime}
		for _, e := range folders {
			path := filepath.Join(dir, e.Name())
			// A link is never followed: asdf can link a version to a folder
			// elsewhere, and what it points to is not read, so it is said.
			if !e.IsDir() {
				in.NotChecked = append(in.NotChecked, notChecked(l, e.Name(), path))
				continue
			}
			v := version(strings.TrimPrefix(e.Name(), prefix))
			if !versionRe.MatchString(v) {
				in.NotChecked = append(in.NotChecked, notChecked(l, e.Name(), path))
				continue
			}
			in.Components = append(in.Components, component(l, v, manager, path))
		}
		return in
	})
}

// framework reads the versions of a macOS Python framework. Each version
// folder is one input, read from its Info.plist, because the folder name is
// only the major and minor version.
func (s *scanner) framework(versions, manager string) {
	entries, err := os.ReadDir(versions)
	if err != nil {
		s.readError(versions, err)
		return
	}
	for _, e := range entries {
		// "Current" is a link to one of the real version folders, so reading it
		// would count that version twice.
		if !e.IsDir() {
			continue
		}
		s.file(filepath.Join(versions, e.Name(), "Resources", "Info.plist"), pythonLang, manager, plistVersion)
	}
}

// file reads one file that holds a version. A file that is missing is not a
// problem; a file that is there but gives no version is reported. guards are
// the folders above the file that must not be links: on an Intel Mac Homebrew
// links /usr/local/include/node into the Cellar, and reading through that link
// would call a Homebrew node "official" (and certain). A link into a Cellar is
// left to the Cellar scan, which gives the same node with manager homebrew;
// any other link is not followed and is reported.
func (s *scanner) file(path string, l lang, manager string, parse func(path string) (string, error), guards ...string) {
	info, err := os.Lstat(path)
	if err != nil {
		s.readError(path, err)
		return
	}
	for _, g := range append(guards, path) {
		gi, err := os.Lstat(g)
		if err != nil || gi.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		target, _ := os.Readlink(g)
		if !strings.Contains(filepath.ToSlash(target), "/Cellar/") {
			s.add(inventory.Input{
				Path: path, Kind: KindRuntime, Fingerprint: "runtime:link:" + target,
				NotChecked: []inventory.NotChecked{notChecked(l, "", path)},
			})
		}
		return
	}
	fp := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
	s.input(path, fp, func() inventory.Input {
		in := inventory.Input{Path: path, Kind: KindRuntime}
		v, err := parse(path)
		if err != nil || !versionRe.MatchString(v) {
			in.NotChecked = append(in.NotChecked, notChecked(l, v, path))
			return in
		}
		in.Components = append(in.Components, component(l, v, manager, path))
		return in
	})
}

// input adds the stored input when the cache has it for this fingerprint, and
// reads the input with build otherwise.
func (s *scanner) input(path, fp string, build func() inventory.Input) {
	// The kind leads the fingerprint so that a Homebrew input of the same path
	// is never taken for this one in the cache.
	fp = KindRuntime + ":" + fp
	if s.cache != nil {
		if in, ok := s.cache.Get(path, fp); ok {
			s.add(in)
			return
		}
	}
	in := build()
	in.Fingerprint = fp
	s.add(in)
}

func (s *scanner) add(in inventory.Input) {
	s.res.Components = append(s.res.Components, in.Components...)
	s.res.NotChecked = append(s.res.NotChecked, in.NotChecked...)
	s.res.Inputs = append(s.res.Inputs, in)
}

// readError records a read problem, unless the folder is simply not there:
// most Macs have no nvm, pyenv or asdf.
func (s *scanner) readError(path string, err error) {
	if !errors.Is(err, fs.ErrNotExist) {
		s.res.Errors = append(s.res.Errors, fmt.Sprintf("%s: %v", path, err))
	}
}

func component(l lang, version, manager, path string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindRuntime, Ecosystem: l.ecosystem, Name: l.name, Version: version,
		SourceID: l.label, Location: inventory.Location{Path: path},
		Runtime: &inventory.RuntimeInfo{Manager: manager},
	}
}

func notChecked(l lang, version, path string) inventory.NotChecked {
	return inventory.NotChecked{
		Kind: inventory.KindRuntime, Name: l.label, Version: version, Location: path,
		Reason: inventory.ReasonUnparsed,
	}
}

// plistVersion reads the full version from a framework Info.plist. The file is
// XML or binary; the plist package reads both.
func plistVersion(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var info struct {
		Short string `plist:"CFBundleShortVersionString"`
		Build string `plist:"CFBundleVersion"`
	}
	if _, err := plist.Unmarshal(data, &info); err != nil {
		return "", err
	}
	if info.Short != "" {
		return info.Short, nil
	}
	return info.Build, nil
}

var nodeDefineRe = regexp.MustCompile(`^#define\s+NODE_(MAJOR|MINOR|PATCH)_VERSION\s+(\d+)\s*$`)

// nodeHeaderVersion reads node_version.h, which the official node installer
// puts under /usr/local/include. All three numbers must be there.
func nodeHeaderVersion(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	parts := map[string]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if m := nodeDefineRe.FindStringSubmatch(strings.TrimSpace(sc.Text())); m != nil {
			parts[m[1]], _ = strconv.Atoi(m[2])
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if len(parts) != 3 {
		return "", errors.New("node_version.h has no full version")
	}
	return fmt.Sprintf("%d.%d.%d", parts["MAJOR"], parts["MINOR"], parts["PATCH"]), nil
}

// goVersionFile reads /usr/local/go/VERSION: the first line is "go1.22.3".
func goVersionFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(strings.SplitN(string(data), "\n", 2)[0])
	if len(fields) == 0 {
		return "", errors.New("empty VERSION file")
	}
	return strings.TrimPrefix(fields[0], "go"), nil
}
